package telegram

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
)

const maxTelegramImageBytes int64 = 10 << 20

const (
	MaxAlbumPages       = 10
	MaxAlbumBytes int64 = 32 << 20
)

const pageSequenceShift = 1_000_000_000

type ImagePayload struct {
	SourceEventID  string `json:"source_event_id"`
	FileID         string `json:"file_id"`
	FileName       string `json:"file_name"`
	MIMEType       string `json:"mime_type"`
	Caption        string `json:"caption"`
	TelegramUserID int64  `json:"telegram_user_id"`
	UserID         string `json:"user_id"`
	MediaGroupID   string `json:"media_group_id"`
	MessageID      int64  `json:"message_id"`
}

type ImageProcessor struct {
	pool    *pgxpool.Pool
	bot     *Bot
	storage *blob.Store
}

func NewImageProcessorWithStorage(pool *pgxpool.Pool, bot *Bot, storage *blob.Store) *ImageProcessor {
	return &ImageProcessor{pool: pool, bot: bot, storage: storage}
}

func DecodeImagePayload(raw json.RawMessage) (ImagePayload, error) {
	var p ImagePayload
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || p.SourceEventID == "" || p.FileID == "" || p.UserID == "" || p.TelegramUserID == 0 {
		return ImagePayload{}, fmt.Errorf("invalid Telegram image job payload")
	}
	return p, nil
}

func (p *ImageProcessor) Process(ctx context.Context, input ImagePayload) error {
	var householdID, status string
	if err := p.pool.QueryRow(ctx, `SELECT household_id,processing_status FROM source_event WHERE id=$1 AND source_type='TELEGRAM_IMAGE'`, input.SourceEventID).Scan(&householdID, &status); err != nil {
		return fmt.Errorf("load Telegram image source: %w", err)
	}
	if status == "PROCESSING" || status == "PROCESSED" || status == "NEEDS_REVIEW" || status == "IGNORED" {
		return nil
	}
	if authorized, err := telegramMemberAuthorized(ctx, p.pool, input.TelegramUserID, householdID); err != nil {
		return fmt.Errorf("re-check Telegram sender: %w", err)
	} else if !authorized {
		return ignoreUnauthorizedSender(ctx, p.pool, input.SourceEventID)
	}
	raw, pathName, err := p.bot.Download(ctx, input.FileID, maxTelegramImageBytes)
	if err != nil {
		return err
	}
	filename := input.FileName
	if filename == "" {
		filename = filepath.Base(pathName)
	}
	normalized, media, width, height, extension, err := normalizeTelegramImage(raw, filename)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(normalized)
	storageRef, err := p.storage.Ref(householdID, extension)
	if err == nil {
		err = p.storage.Put(ctx, storageRef, normalized, media)
	}
	if err != nil {
		return fmt.Errorf("store Telegram image: %w", err)
	}
	removeNew := true
	defer func() {
		if removeNew {
			_ = p.storage.Delete(context.Background(), storageRef)
		}
	}()
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if input.MediaGroupID != "" {
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, householdID+":"+input.MediaGroupID); err != nil {
			return err
		}
	}
	var attachmentID, actualRef string
	if err = tx.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(household_id,content_hash) DO UPDATE SET content_hash=excluded.content_hash RETURNING id,storage_ref`, householdID, digest[:], media, len(normalized), width, height, storageRef).Scan(&attachmentID, &actualRef); err != nil {
		return err
	}
	var documentID string
	if input.MediaGroupID != "" {
		err = tx.QueryRow(ctx, `SELECT d.id FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.household_id=$1 AND s.telegram_media_group_id=$2 ORDER BY d.created_at,d.id LIMIT 1`, householdID, input.MediaGroupID).Scan(&documentID)
	}
	if errors.Is(err, pgx.ErrNoRows) || input.MediaGroupID == "" {
		err = tx.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') ON CONFLICT(source_event_id) DO UPDATE SET source_event_id=excluded.source_event_id RETURNING id`, householdID, input.SourceEventID, attachmentID).Scan(&documentID)
	}
	if err != nil {
		return err
	}
	pageIndex := 0
	if input.MediaGroupID != "" {
		var pages int
		var pageBytes int64
		var alreadyPage bool
		if err = tx.QueryRow(ctx, `SELECT count(*),COALESCE(sum(a.byte_size),0),COALESCE(bool_or(dp.source_event_id=$2),false),COALESCE(MAX(dp.page_index)+1,0) FROM document_page dp JOIN attachment a ON a.id=dp.attachment_id WHERE dp.document_id=$1`, documentID, input.SourceEventID).Scan(&pages, &pageBytes, &alreadyPage, &pageIndex); err != nil {
			return err
		}
		if !alreadyPage && albumPageOverflow(pages, pageBytes, int64(len(normalized))) {
			return p.rejectAlbumOverflow(ctx, tx, householdID, input.SourceEventID, documentID)
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, documentID, input.SourceEventID, attachmentID, pageIndex); err != nil {
		return err
	}
	if input.MediaGroupID != "" {
		if err = sequenceAlbumPages(ctx, tx, documentID); err != nil {
			return err
		}
	}
	metadata, _ := json.Marshal(map[string]any{"media_type": media, "byte_size": len(normalized), "width": width, "height": height, "caption": input.Caption, "telegram_user_id": input.TelegramUserID})
	if _, err = tx.Exec(ctx, `UPDATE source_event_payload SET payload_json=payload_json || $2::jsonb WHERE source_event_id=$1`, input.SourceEventID, string(metadata)); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO job(type,payload_json,run_after,max_attempts) SELECT 'PROCESS_DOCUMENT',jsonb_build_object('document_id',$1::uuid),CASE WHEN $2<>'' THEN now()+interval '5 seconds' ELSE now() END,5 WHERE NOT EXISTS(SELECT 1 FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1::text AND status IN ('PENDING','RUNNING'))`, documentID, input.MediaGroupID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE source_event SET processing_status='PROCESSING',parser_name='telegram-image-v1',parser_version='1' WHERE id=$1`, input.SourceEventID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id,after_json) VALUES($1,'TELEGRAM',$2,'UPLOAD_DOCUMENT','source_event',$3,jsonb_build_object('document_id',$4::uuid,'media_type',$5::text,'byte_size',$6::bigint))`, householdID, input.UserID, input.SourceEventID, documentID, media, len(normalized)); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	if actualRef == storageRef {
		removeNew = false
	}
	return nil
}

func sequenceAlbumPages(ctx context.Context, tx pgx.Tx, documentID string) error {
	if _, err := tx.Exec(ctx, `UPDATE document_page SET page_index=page_index+$2 WHERE document_id=$1 AND page_index<$2`, documentID, pageSequenceShift); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE document_page dp SET page_index=ordered.position FROM (
		SELECT p.id,(row_number() OVER (ORDER BY COALESCE(s.telegram_message_id,0),p.created_at,p.id)-1)::integer AS position
		FROM document_page p JOIN source_event s ON s.id=p.source_event_id WHERE p.document_id=$1
	) ordered WHERE dp.id=ordered.id`, documentID)
	return err
}

func albumPageOverflow(pages int, pageBytes, size int64) bool {
	return pages >= MaxAlbumPages || pageBytes+size > MaxAlbumBytes
}

func (p *ImageProcessor) rejectAlbumOverflow(ctx context.Context, tx pgx.Tx, householdID, sourceEventID, documentID string) error {
	if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		return err
	}
	if _, err := p.pool.Exec(ctx, `UPDATE source_event SET processing_status='IGNORED',parser_name=COALESCE(parser_name,'telegram-image-v1'),parser_version=COALESCE(parser_version,'1') WHERE id=$1 AND processing_status IN ('RECEIVED','PROCESSING')`, sourceEventID); err != nil {
		return err
	}
	_, err := p.pool.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,action,entity_type,entity_id,after_json) VALUES($1,'WORKER','REJECT_ALBUM_PAGE_LIMIT','source_event',$2,jsonb_build_object('document_id',$3::uuid,'max_pages',$4::integer,'max_bytes',$5::bigint))`, householdID, sourceEventID, documentID, MaxAlbumPages, MaxAlbumBytes)
	return err
}

func normalizeTelegramImage(raw []byte, filename string) ([]byte, string, int, int, string, error) {
	media := http.DetectContentType(raw)
	extension := strings.ToLower(filepath.Ext(filename))
	if !((media == "image/jpeg" && (extension == ".jpg" || extension == ".jpeg")) || (media == "image/png" && extension == ".png")) {
		return nil, "", 0, 0, "", fmt.Errorf("only matching JPEG or PNG Telegram images are supported")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 10000 || config.Height > 10000 || int64(config.Width)*int64(config.Height) > 24_000_000 {
		return nil, "", 0, 0, "", fmt.Errorf("Telegram image dimensions are invalid")
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", 0, 0, "", fmt.Errorf("Telegram image content is invalid")
	}
	var output bytes.Buffer
	if media == "image/jpeg" {
		err = jpeg.Encode(&output, decoded, &jpeg.Options{Quality: 90})
		extension = ".jpg"
	} else {
		err = png.Encode(&output, decoded)
	}
	if err != nil || output.Len() > int(maxTelegramImageBytes) {
		return nil, "", 0, 0, "", fmt.Errorf("unable to normalize Telegram image")
	}
	return output.Bytes(), media, config.Width, config.Height, extension, nil
}
