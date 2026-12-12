package document

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type doc2ThumbnailGateway struct {
	storage   *blob.Store
	thumbRef  string
	seenThumb bool
}

func (g *doc2ThumbnailGateway) NativeToolCall(ctx context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if _, err := g.storage.Read(ctx, g.thumbRef); err == nil {
		g.seenThumb = true
	}
	return gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(`{"document_type":"OTHER_FINANCIAL_DOCUMENT","confidence":0.9,"reason":"test"}`)}, gateway.Metadata{Model: "vision-model"}, nil
}

func doc2ThumbnailPNG(width, height int) []byte {
	value := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			value.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 5), B: uint8((x * y) % 251), A: 255})
		}
	}
	var output bytes.Buffer
	_ = png.Encode(&output, value)
	return output.Bytes()
}

func doc2SeedThumbnail(app *doc2App, ctx context.Context, pool *pgxpool.Pool, storage *blob.Store, raw []byte) (householdID, documentID, ref string, err error) {
	stamp := app.unique("thumbnail")
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, "Thumbnail doc "+stamp).Scan(&householdID); err != nil {
		return "", "", "", err
	}
	var sourceID, attachmentID string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'WEB_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, householdID, stamp, []byte(stamp)).Scan(&sourceID); err != nil {
		return "", "", "", err
	}
	ref = fmt.Sprintf("test/thumbnail-%s.png", stamp)
	if err := pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',$3,600,900,$4) RETURNING id`, householdID, []byte("thash-"+stamp), len(raw), ref).Scan(&attachmentID); err != nil {
		return "", "", "", err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, householdID, sourceID, attachmentID).Scan(&documentID); err != nil {
		return "", "", "", err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) VALUES($1,$2,$3,0)`, documentID, sourceID, attachmentID); err != nil {
		return "", "", "", err
	}
	if err := storage.Put(ctx, ref, raw, "image/png"); err != nil {
		return "", "", "", err
	}
	return householdID, documentID, ref, nil
}

func doc2TempStorage() (*blob.Store, string, error) {
	root, err := os.MkdirTemp("", "doc2-thumb")
	if err != nil {
		return nil, "", err
	}
	storage, err := blob.NewLocal(filepath.Join(root, "documents"))
	if err != nil {
		return nil, root, err
	}
	return storage, root, nil
}

func init() {
	RegisterTear(doc2CaseDef("doc2-thumbnail", []string{
		"writes-thumbnail-before-gateway",
		"keeps-existing-thumbnail",
		"undecodable-image-does-not-fail",
		"backfill-skips-existing-and-scopes-household",
	}, func(app *doc2App, c string) error {
		ctx := app.ctx
		switch c {
		case "writes-thumbnail-before-gateway":
			storage, root, err := doc2TempStorage()
			if err != nil {
				return err
			}
			defer os.RemoveAll(root)
			householdID, documentID, ref, err := doc2SeedThumbnail(app, ctx, app.pool, storage, doc2ThumbnailPNG(600, 900))
			if err != nil {
				return err
			}
			defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, householdID)
			gw := &doc2ThumbnailGateway{storage: storage, thumbRef: ref + ".thumb.jpg"}
			if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, documentID); err != nil {
				return err
			}
			if !gw.seenThumb {
				return tearhost.Assert("thumbnail written before gateway", "not seen")
			}
			thumb, err := storage.Read(ctx, ref+".thumb.jpg")
			if err != nil {
				return err
			}
			config, _, err := image.DecodeConfig(bytes.NewReader(thumb))
			if err != nil {
				return err
			}
			if config.Width != 133 || config.Height != 200 {
				return tearhost.Mismatch("thumbnail aspect", "133x200", fmt.Sprintf("%dx%d", config.Width, config.Height))
			}
			return nil
		case "keeps-existing-thumbnail":
			storage, root, err := doc2TempStorage()
			if err != nil {
				return err
			}
			defer os.RemoveAll(root)
			householdID, documentID, ref, err := doc2SeedThumbnail(app, ctx, app.pool, storage, doc2ThumbnailPNG(600, 900))
			if err != nil {
				return err
			}
			defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, householdID)
			if err := storage.Put(ctx, ref+".thumb.jpg", []byte("existing"), "image/jpeg"); err != nil {
				return err
			}
			gw := &doc2ThumbnailGateway{storage: storage, thumbRef: ref + ".thumb.jpg"}
			if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, documentID); err != nil {
				return err
			}
			thumb, err := storage.Read(ctx, ref+".thumb.jpg")
			if err != nil || string(thumb) != "existing" {
				return tearhost.Mismatch("existing thumbnail kept", "existing", string(thumb))
			}
			return nil
		case "undecodable-image-does-not-fail":
			storage, root, err := doc2TempStorage()
			if err != nil {
				return err
			}
			defer os.RemoveAll(root)
			householdID, documentID, ref, err := doc2SeedThumbnail(app, ctx, app.pool, storage, []byte("not an image"))
			if err != nil {
				return err
			}
			defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, householdID)
			gw := &doc2ThumbnailGateway{storage: storage, thumbRef: ref + ".thumb.jpg"}
			if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, documentID); err != nil {
				return err
			}
			if _, err := storage.Read(ctx, ref+".thumb.jpg"); err == nil {
				return tearhost.Assert("undecodable produced no thumbnail", "produced")
			}
			var status string
			if err := app.pool.QueryRow(ctx, `SELECT status FROM document WHERE id=$1`, documentID).Scan(&status); err != nil {
				return err
			}
			return doc2Eq("document status", status, "EXTRACTED")
		case "backfill-skips-existing-and-scopes-household":
			storage, root, err := doc2TempStorage()
			if err != nil {
				return err
			}
			defer os.RemoveAll(root)
			householdID, _, ref, err := doc2SeedThumbnail(app, ctx, app.pool, storage, doc2ThumbnailPNG(600, 900))
			if err != nil {
				return err
			}
			defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, householdID)
			otherHouseholdID, _, otherRef, err := doc2SeedThumbnail(app, ctx, app.pool, storage, doc2ThumbnailPNG(600, 900))
			if err != nil {
				return err
			}
			defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, otherHouseholdID)
			if err := storage.Put(ctx, ref+".thumb.jpg", []byte("existing"), "image/jpeg"); err != nil {
				return err
			}
			processor := &Processor{pool: app.pool, storage: storage}
			if err := processor.BackfillThumbnails(ctx, householdID); err != nil {
				return err
			}
			if thumb, err := storage.Read(ctx, ref+".thumb.jpg"); err != nil || string(thumb) != "existing" {
				return tearhost.Mismatch("backfill keeps existing", "existing", string(thumb))
			}
			if _, err := storage.Read(ctx, otherRef+".thumb.jpg"); err == nil {
				return tearhost.Assert("backfill stays in household", "crossed")
			}
			if err := processor.BackfillThumbnails(ctx, otherHouseholdID); err != nil {
				return err
			}
			if _, err := storage.Read(ctx, otherRef+".thumb.jpg"); err != nil {
				return err
			}
			return nil
		}
		return nil
	}))

	RegisterTear(doc2CaseDef("doc2-screenshot-match", []string{"different-printed-time-creates-separate-transaction"}, func(app *doc2App, c string) error {
		ctx := app.ctx
		householdID, err := app.household("Screenshot time")
		if err != nil {
			return err
		}
		processor := &Processor{pool: app.pool}
		for _, tt := range []struct {
			name     string
			hours    float64
			merchant string
			linked   bool
		}{
			{"same merchant near time requires identity", 0.25, "Calorie Snacks & Desserts", false},
			{"same merchant different time links nothing", 5.4, "Calorie Snacks & Desserts", false},
			{"different merchant 12h links nothing", 12, "Other Merchant", false},
		} {
			var merchantID string
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) ON CONFLICT(household_id,(lower(regexp_replace(btrim(normalized_name), '[[:space:]]+', ' ', 'g')))) DO UPDATE SET normalized_name=EXCLUDED.normalized_name RETURNING id::text`, householdID, tt.merchant).Scan(&merchantID); err != nil {
				return err
			}
			var id string
			if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',now() - make_interval(secs => $2::float8),$3,'Calorie Snacks & Desserts',now()) RETURNING id::text`, householdID, tt.hours*3600, merchantID).Scan(&id); err != nil {
				return err
			}
			row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("7500"), Merchant: "Calorie Snacks & Desserts"}, Type: "EXPENSE", TransactionAt: time.Now(), DateKnown: true}
			matches, err := processor.findScreenshotMatches(ctx, householdID, row)
			if err != nil {
				return err
			}
			linked := false
			for _, candidate := range matches {
				linked = linked || candidate.ID == id && candidate.Score >= .90
			}
			if linked != tt.linked {
				return tearhost.Mismatch(tt.name, tt.linked, linked)
			}
			if _, err := app.pool.Exec(ctx, `DELETE FROM transaction WHERE id=$1`, id); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `DELETE FROM merchant WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM transaction t WHERE t.merchant_id=merchant.id)`, merchantID); err != nil {
				return err
			}
		}
		return nil
	}))
}
