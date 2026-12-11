package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
)

type tg6TypingFx struct {
	household  string
	documentID string
	sourceID   string
	chat       int64
	calls      func() []int64
	processor  *Processor
	ctx        context.Context
	servers    []*httptest.Server
}

func tg6NewTyping(sourceType string, chat int64) *tg6TypingFx {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		tg6Dief("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool := tg6Pool()
	var mu sync.Mutex
	var received []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ChatID int64  `json:"chat_id"`
			Action string `json:"action"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Path == "/bottoken/sendChatAction" && body.Action == "typing" {
			mu.Lock()
			received = append(received, body.ChatID)
			mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	bot := NewBot("token")
	bot.base = server.URL
	processor := NewProcessor(pool, nil)
	processor.SetBot(bot)
	processor.documentTyping.interval = 20 * time.Millisecond
	stamp := testsupport.UniqueStamp()
	f := &tg6TypingFx{chat: chat, processor: processor, ctx: ctx, servers: []*httptest.Server{server}}
	f.calls = func() []int64 {
		mu.Lock()
		defer mu.Unlock()
		return append([]int64(nil), received...)
	}
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Typing %d", stamp)).Scan(&f.household))
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_chat_id) VALUES($1,$2,$3,now(),$4,'RECEIVED',NULLIF($5::bigint,0)) RETURNING id`, f.household, sourceType, fmt.Sprintf("typing:%d", stamp), []byte(fmt.Sprintf("typing-%d", stamp)), chat).Scan(&f.sourceID))
	var attachmentID string
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.household, []byte(fmt.Sprintf("hash-%d", stamp)), fmt.Sprintf("test/%d.jpg", stamp)).Scan(&attachmentID))
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, f.household, f.sourceID, attachmentID).Scan(&f.documentID))
	return f
}

func (f *tg6TypingFx) tg6Close() {
	for _, s := range f.servers {
		s.Close()
	}
}

func (f *tg6TypingFx) tg6Wait(n int) []int64 {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := f.calls(); len(got) >= n {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	return f.calls()
}

func (f *tg6TypingFx) tg6Payloads() map[string]json.RawMessage {
	return map[string]json.RawMessage{
		"FETCH_TELEGRAM_IMAGE":           json.RawMessage(fmt.Sprintf(`{"source_event_id":%q,"file_id":"f","user_id":"u","telegram_user_id":1}`, f.sourceID)),
		"PROCESS_DOCUMENT":               json.RawMessage(fmt.Sprintf(`{"document_id":%q}`, f.documentID)),
		"PROCESS_PAYSLIP":                json.RawMessage(fmt.Sprintf(`{"document_id":%q}`, f.documentID)),
		"PROCESS_RECEIPT":                json.RawMessage(fmt.Sprintf(`{"document_id":%q}`, f.documentID)),
		"PROCESS_TRANSACTION_SCREENSHOT": json.RawMessage(fmt.Sprintf(`{"document_id":%q}`, f.documentID)),
	}
}

func tg6TypingCase(name string) error {
	return tg6Recover(func() error {
		switch name {
		case "types-in-source-chat":
			chat := testsupport.UniqueStamp()
			f := tg6NewTyping("TELEGRAM_IMAGE", chat)
			defer f.tg6Close()
			for jobType, payload := range f.tg6Payloads() {
				before := len(f.calls())
				stop := f.processor.StartDocumentTyping(f.ctx, jobType, f.household, payload)
				got := f.tg6Wait(before + 1)
				if len(got) <= before || got[len(got)-1] != chat {
					return fmt.Errorf("%s: typing not sent to the source chat: %v", jobType, got)
				}
				stop()
				time.Sleep(60 * time.Millisecond)
				settled := len(f.calls())
				time.Sleep(120 * time.Millisecond)
				if len(f.calls()) != settled {
					return fmt.Errorf("%s: typing continued after the job returned", jobType)
				}
			}
			f2 := tg6NewTyping("TELEGRAM_IMAGE", chat)
			defer f2.tg6Close()
			f2.processor.documentTyping.interval = time.Hour
			before := len(f2.calls())
			payload := f2.tg6Payloads()["PROCESS_DOCUMENT"]
			stopA := f2.processor.StartDocumentTyping(f2.ctx, "PROCESS_DOCUMENT", f2.household, payload)
			stopB := f2.processor.StartDocumentTyping(f2.ctx, "PROCESS_DOCUMENT", f2.household, payload)
			defer stopA()
			defer stopB()
			f2.tg6Wait(before + 1)
			time.Sleep(100 * time.Millisecond)
			if sent := len(f2.calls()) - before; sent != 1 {
				return fmt.Errorf("parallel pages sent %d indicators to one chat, want 1", sent)
			}
			return nil
		case "no-typing-non-telegram":
			f := tg6NewTyping("WEB_IMAGE", 0)
			defer f.tg6Close()
			for jobType, payload := range f.tg6Payloads() {
				stop := f.processor.StartDocumentTyping(f.ctx, jobType, f.household, payload)
				time.Sleep(60 * time.Millisecond)
				stop()
			}
			other := tg6NewTyping("TELEGRAM_IMAGE", testsupport.UniqueStamp())
			defer other.tg6Close()
			stop := other.processor.StartDocumentTyping(other.ctx, "PROCESS_DOCUMENT", f.household, other.tg6Payloads()["PROCESS_DOCUMENT"])
			stop()
			if got := append(f.calls(), other.calls()...); len(got) != 0 {
				return fmt.Errorf("typing sent for a document that is not a Telegram chat in this household: %v", got)
			}
			return nil
		}
		return fmt.Errorf("unknown typing case %q", name)
	})
}

func tg6ImageGeneric() error {
	ctx := context.Background()
	pool := tg6Pool()
	stamp := testsupport.UniqueStamp()
	var householdID, userID, sourceID string
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Worker image %d", stamp)).Scan(&householdID))
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Image Worker','unused') RETURNING id`, fmt.Sprintf("worker-image-%d@example.test", stamp)).Scan(&userID))
	telegramUserID := stamp%7_000_000_000_000 + 13
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
	tg6Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, telegramUserID, householdID, userID)
	tg6Chk(err)
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'RECEIVED') RETURNING id`, householdID, fmt.Sprintf("telegram:update:%d", stamp), []byte("unique-payload")).Scan(&sourceID))
	_, err = pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,'{}')`, sourceID)
	tg6Chk(err)
	raw := tg6PNG()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("file_id") != "" {
			_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"file_path":"documents/image.png","file_size":%d}}`, len(raw))))
			return
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	bot := NewBot("test-token")
	bot.base = server.URL
	bot.http = server.Client()
	dir, err := os.MkdirTemp("", "tg6img-*")
	tg6Chk(err)
	storage, err := blob.NewLocal(dir)
	tg6Chk(err)
	processor := NewImageProcessorWithStorage(pool, bot, storage)
	payload := ImagePayload{SourceEventID: sourceID, FileID: "file-id", FileName: "image.png", MIMEType: "image/png", Caption: "receipt", TelegramUserID: telegramUserID, UserID: userID}
	tg6Chk(processor.Process(ctx, payload))
	tg6Chk(processor.Process(ctx, payload))
	var documents, jobs, audits int
	var status string
	tg6Chk(pool.QueryRow(ctx, `SELECT processing_status,(SELECT count(*) FROM document WHERE source_event_id=$1),(SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id' IN(SELECT id::text FROM document WHERE source_event_id=$1)),(SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='UPLOAD_DOCUMENT') FROM source_event WHERE id=$1`, sourceID).Scan(&status, &documents, &jobs, &audits))
	if status != "PROCESSING" || documents != 1 || jobs != 1 || audits != 1 {
		return fmt.Errorf("status=%s documents=%d jobs=%d audits=%d", status, documents, jobs, audits)
	}
	return nil
}

func tg6ImageAlbum() error {
	ctx := context.Background()
	pool := tg6Pool()
	stamp := testsupport.UniqueStamp()
	var householdID, userID string
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Worker album %d", stamp)).Scan(&householdID))
	tg6Chk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Album Worker','unused') RETURNING id`, fmt.Sprintf("worker-album-%d@example.test", stamp)).Scan(&userID))
	telegramUserID := stamp%7_000_000_000_000 + 17
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, householdID, userID)
	tg6Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, telegramUserID, householdID, userID)
	tg6Chk(err)
	raw := tg6PNG()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("file_id") != "" {
			_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"file_path":"documents/image.png","file_size":%d}}`, len(raw))))
			return
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	bot := NewBot("test-token")
	bot.base = server.URL
	bot.http = server.Client()
	dir, err := os.MkdirTemp("", "tg6album-*")
	tg6Chk(err)
	storage, err := blob.NewLocal(dir)
	tg6Chk(err)
	processor := NewImageProcessorWithStorage(pool, bot, storage)
	group := fmt.Sprintf("album-%d", stamp)
	process := func(messageID int64) string {
		var sourceID string
		tg6Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_media_group_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id`, householdID, fmt.Sprintf("telegram:album:%d:%d", stamp, messageID), []byte(fmt.Sprintf("album-%d-%d", stamp, messageID)), messageID, group).Scan(&sourceID))
		_, err := pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,'{}')`, sourceID)
		tg6Chk(err)
		payload := ImagePayload{SourceEventID: sourceID, FileID: "file-id", FileName: "image.png", MIMEType: "image/png", TelegramUserID: telegramUserID, UserID: userID, MediaGroupID: group, MessageID: messageID}
		tg6Chk(processor.Process(ctx, payload))
		return sourceID
	}
	arrival := []int64{9000, 5000, 7000}
	bySource := map[string]int64{}
	for _, messageID := range arrival {
		bySource[process(messageID)] = messageID
	}
	rows, err := pool.Query(ctx, `SELECT dp.page_index,s.telegram_message_id FROM document_page dp JOIN source_event s ON s.id=dp.source_event_id WHERE s.telegram_media_group_id=$1 ORDER BY dp.page_index`, group)
	tg6Chk(err)
	var indexes, messages []int64
	for rows.Next() {
		var index, message int64
		tg6Chk(rows.Scan(&index, &message))
		indexes, messages = append(indexes, index), append(messages, message)
	}
	rows.Close()
	if fmt.Sprint(indexes) != "[0 1 2]" || fmt.Sprint(messages) != "[5000 7000 9000]" {
		return fmt.Errorf("page indexes=%v messages=%v", indexes, messages)
	}
	var overflow string
	for extra := int64(1); extra <= int64(MaxAlbumPages); extra++ {
		overflow = process(10_000 + extra)
	}
	var pages int
	var status string
	tg6Chk(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM document_page dp JOIN source_event s ON s.id=dp.source_event_id WHERE s.telegram_media_group_id=$1),processing_status FROM source_event WHERE id=$2`, group, overflow).Scan(&pages, &status))
	if pages != MaxAlbumPages || status != "IGNORED" {
		return fmt.Errorf("pages=%d overflow source status=%s", pages, status)
	}
	return nil
}

func tg6ImageCase(name string) error {
	return tg6Recover(func() error {
		switch name {
		case "generic-doc-idempotent":
			return tg6ImageGeneric()
		case "album-sequence-cap":
			return tg6ImageAlbum()
		}
		return fmt.Errorf("unknown image case %q", name)
	})
}
