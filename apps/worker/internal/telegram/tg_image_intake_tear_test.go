package telegram

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"sync"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
)

func tgImgPNG() []byte {
	var out bytes.Buffer
	tgRestMust(png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 3, 2))))
	return out.Bytes()
}

func tgImgJPEG() []byte {
	var out bytes.Buffer
	tgRestMust(jpeg.Encode(&out, image.NewRGBA(image.Rect(0, 0, 3, 2)), &jpeg.Options{Quality: 80}))
	return out.Bytes()
}

func tgImgOversize() []byte {
	raw := tgImgPNG()
	binary.BigEndian.PutUint32(raw[16:20], 5001)
	binary.BigEndian.PutUint32(raw[20:24], 5000)
	return raw
}

type tgImageAct struct {
	Op     string `json:"op"`
	Kind   string `json:"kind"`
	Group  string `json:"group"`
	Sender string `json:"sender"`
}

type tgImageApp struct {
	app     *tgRestApp
	fake    *tgRestBot
	storage *blob.Store
	dir     string
	proc    *ImageProcessor
	typing  *DocumentTyping
	mu      sync.Mutex
	last    string
}

func tgImageBody(kind string) []byte {
	switch kind {
	case "jpeg":
		return tgImgJPEG()
	case "oversize":
		return tgImgOversize()
	}
	return tgImgPNG()
}

func tgImageOpen(tearhost.Ctx) (any, error) {
	app, err := tgRestNewApp("image")
	if err != nil {
		return nil, err
	}
	fake := tgRestNewBot()
	dir, err := os.MkdirTemp("", "tg-image-*")
	if err != nil {
		fake.close()
		return nil, err
	}
	storage, err := blob.NewLocal(dir)
	if err != nil {
		fake.close()
		os.RemoveAll(dir)
		return nil, err
	}
	tgRestMust(app.exec(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'WEB_IMAGE',$2,now(),$3,'RECEIVED')`, app.household, fmt.Sprintf("web-%d", app.stamp), []byte(fmt.Sprint(app.stamp))))
	return &tgImageApp{app: app, fake: fake, storage: storage, dir: dir, proc: NewImageProcessorWithStorage(app.pool, fake.bot, storage)}, nil
}

func tgImageClose(v any) error {
	a := v.(*tgImageApp)
	a.fake.close()
	os.RemoveAll(a.dir)
	return nil
}

func tgImageChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("upload", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("upload")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("png", "png", "jpeg", "mismatch", "bad", "oversize")},
			tearhost.GenField{Name: "group", Gen: tearhost.GElement("none", "none", "album")},
			tearhost.GenField{Name: "sender", Gen: tearhost.GElement("owner", "owner", "owner", "owner", "stranger")},
		), 8),
		tearhost.Exact(map[string]any{"op": "replay", "kind": "last", "group": "none", "sender": "owner"}, 2),
		tearhost.Generated("typing", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("typing")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("fetch", "fetch", "document", "payslip", "receipt", "screenshot", "unknown", "web")},
			tearhost.GenField{Name: "group", Gen: tearhost.GConst("none")},
			tearhost.GenField{Name: "sender", Gen: tearhost.GConst("owner")},
		), 3),
	}, nil
}

func (a *tgImageApp) upload(act tgImageAct) {
	app := a.app
	chat := app.chat
	if act.Sender == "stranger" {
		chat = app.stamp + 2
	}
	message := app.nextMessage()
	group := ""
	if act.Group == "album" {
		group = fmt.Sprintf("album-%d", app.stamp)
	}
	source := app.seedSource(chat, message, "TELEGRAM_IMAGE", map[string]any{}, group)
	name, media := "image.png", "image/png"
	body := tgImageBody(act.Kind)
	switch act.Kind {
	case "jpeg":
		name, media = "image.jpg", "image/jpeg"
	case "mismatch":
		name, media = "image.jpg", "image/jpeg"
	case "bad":
		body, name, media = []byte("this is not an image"), "image.png", "image/png"
	}
	a.fake.mu.Lock()
	a.fake.fileBody = body
	a.fake.mu.Unlock()
	payload := ImagePayload{SourceEventID: source, FileID: "file", FileName: name, MIMEType: media, Caption: "struk", TelegramUserID: chat, UserID: app.user, MediaGroupID: group, MessageID: message}
	err := a.proc.Process(app.ctx, payload)
	a.mu.Lock()
	a.last = source
	a.mu.Unlock()
	if act.Sender == "stranger" {
		status := app.sourceStatus(source)
		tgRestRequire("image-stranger-ignored", status == "IGNORED", "a stranger upload ended %q", status)
		tgRestRequire("image-stranger-no-document", app.num(`SELECT count(*) FROM document WHERE source_event_id=$1`, source) == 0, "a stranger upload wrote a document")
		tgRestRequire("image-stranger-no-audit", app.num(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2 AND action='UPLOAD_DOCUMENT'`, app.household, source) == 0, "a stranger upload was audited")
		return
	}
	if act.Kind == "bad" || act.Kind == "mismatch" || act.Kind == "oversize" {
		tgRestRequire("image-unusable-rejected", err != nil, "%s was accepted", act.Kind)
		tgRestRequire("image-unusable-writes-nothing", app.num(`SELECT count(*) FROM document WHERE source_event_id=$1`, source) == 0, "%s wrote a document", act.Kind)
		tgRestRequire("image-unusable-no-queue", app.num(`SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id' IN(SELECT id::text FROM document WHERE source_event_id=$1)`, source) == 0, "%s queued processing", act.Kind)
		return
	}
	tgRestMust(err)
	status := app.sourceStatus(source)
	tgRestRequire("image-source-processing", status == "PROCESSING", "an accepted upload ended %q", status)
	tgRestRequire("image-audited-once", app.num(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2 AND action='UPLOAD_DOCUMENT'`, app.household, source) == 1, "an upload was not audited once")
	if act.Group == "none" {
		tgRestRequire("image-document-once", app.num(`SELECT count(*) FROM document WHERE source_event_id=$1`, source) == 1, "an upload wrote %d documents", app.num(`SELECT count(*) FROM document WHERE source_event_id=$1`, source))
	} else {
		tgRestRequire("image-album-page-bound", app.num(`SELECT count(*) FROM document_page WHERE source_event_id=$1`, source) == 1, "an album page was not attached to its document")
	}
	tgRestRequire("image-page-per-source", app.num(`SELECT count(*) FROM document_page dp JOIN document d ON d.id=dp.document_id WHERE d.source_event_id=$1`, source) <= 1, "an upload wrote several pages")
	a.runReplay(source)
}

func (a *tgImageApp) runReplay(source string) {
	app := a.app
	document := app.str(`SELECT COALESCE((SELECT id::text FROM document WHERE source_event_id=$1),'')`, source)
	if document == "" {
		return
	}
	var pageCount, jobs, audits int
	tgRestMust(app.pool.QueryRow(app.ctx, `SELECT (SELECT count(*) FROM document_page WHERE document_id=$1),(SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1::text),(SELECT count(*) FROM audit_log WHERE action='UPLOAD_DOCUMENT' AND entity_id=$2)`, document, source).Scan(&pageCount, &jobs, &audits))
	var media, name string
	media, name = "image/png", "image.png"
	payload := ImagePayload{SourceEventID: source, FileID: "file", FileName: name, MIMEType: media, TelegramUserID: app.chat, UserID: app.user}
	tgRestMust(a.proc.Process(app.ctx, payload))
	var pageCount2, jobs2, audits2 int
	tgRestMust(app.pool.QueryRow(app.ctx, `SELECT (SELECT count(*) FROM document_page WHERE document_id=$1),(SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1::text),(SELECT count(*) FROM audit_log WHERE action='UPLOAD_DOCUMENT' AND entity_id=$2)`, document, source).Scan(&pageCount2, &jobs2, &audits2))
	tgRestRequire("image-replay-no-page", pageCount2 == pageCount, "a replayed upload added a page")
	tgRestRequire("image-replay-no-job", jobs2 == jobs, "a replayed upload queued processing again")
	tgRestRequire("image-replay-no-audit", audits2 == audits, "a replayed upload was audited again")
}

func (a *tgImageApp) typingCheck(kind string) {
	app := a.app
	source := app.str(`SELECT COALESCE((SELECT id::text FROM source_event WHERE household_id=$1 AND source_type='TELEGRAM_IMAGE' AND telegram_chat_id=$2 LIMIT 1),'')`, app.household, app.chat)
	web := app.str(`SELECT COALESCE((SELECT id::text FROM source_event WHERE household_id=$1 AND source_type='TELEGRAM_IMAGE' AND telegram_chat_id IS NULL LIMIT 1),'')`, app.household)
	document := app.str(`SELECT COALESCE((SELECT id::text FROM document WHERE household_id=$1 LIMIT 1),'')`, app.household)
	typing := NewDocumentTyping(app.pool, a.fake.bot)
	fetchPayload, _ := json.Marshal(ImagePayload{SourceEventID: source, FileID: "f", UserID: app.user, TelegramUserID: app.chat})
	docPayload, _ := json.Marshal(map[string]string{"document_id": document})
	var chat int64
	switch kind {
	case "fetch":
		if source == "" {
			return
		}
		chat = typing.chatFor(app.ctx, "FETCH_TELEGRAM_IMAGE", app.household, fetchPayload)
		tgRestRequire("typing-fetch-chat", chat == app.chat, "fetch typing went to chat %d", chat)
		chat = typing.chatFor(app.ctx, "FETCH_TELEGRAM_IMAGE", app.household, []byte(`{"source_event_id":"00000000-0000-0000-0000-000000000000","file_id":"f","user_id":"u","telegram_user_id":1}`))
		tgRestRequire("typing-fetch-unknown", chat == 0, "fetch typing for an unknown source went to chat %d", chat)
		chat = typing.chatFor(app.ctx, "FETCH_TELEGRAM_IMAGE", app.str(`SELECT id::text FROM household WHERE id<>$1 LIMIT 1`, app.household), fetchPayload)
		tgRestRequire("typing-fetch-other-household", chat == 0, "fetch typing crossed the household to chat %d", chat)
	case "document", "payslip", "receipt", "screenshot":
		if document == "" {
			return
		}
		job := map[string]string{"document": "PROCESS_DOCUMENT", "payslip": "PROCESS_PAYSLIP", "receipt": "PROCESS_RECEIPT", "screenshot": "PROCESS_TRANSACTION_SCREENSHOT"}[kind]
		chat = typing.chatFor(app.ctx, job, app.household, docPayload)
		tgRestRequire("typing-document-chat", chat == app.chat, "%s typing went to chat %d", job, chat)
	case "unknown":
		chat = typing.chatFor(app.ctx, "PROCESS_REPORT", app.household, docPayload)
		tgRestRequire("typing-unknown-job", chat == 0, "an unknown job type typed into chat %d", chat)
	case "web":
		if web == "" {
			return
		}
		chat = typing.chatFor(app.ctx, "FETCH_TELEGRAM_IMAGE", app.household, []byte(fmt.Sprintf(`{"source_event_id":%q,"file_id":"f","user_id":"u","telegram_user_id":1}`, web)))
		tgRestRequire("typing-web-source", chat == 0, "a non-Telegram upload typed into chat %d", chat)
	}
}

func (a *tgImageApp) typingHold() {
	app := a.app
	typing := NewDocumentTyping(app.pool, a.fake.bot)
	typing.interval = time.Hour
	a.fake.reset()
	stopA := typing.hold(app.ctx, app.chat)
	deadline := time.Now().Add(2 * time.Second)
	for a.fake.count("sendChatAction") < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	tgRestRequire("typing-first-indicator", a.fake.count("sendChatAction") == 1, "the first holder sent %d indicators", a.fake.count("sendChatAction"))
	stopB := typing.hold(app.ctx, app.chat)
	stopB()
	time.Sleep(100 * time.Millisecond)
	tgRestRequire("typing-second-holder-quiet", a.fake.count("sendChatAction") == 1, "a second holder sent another indicator")
	stopA()
	time.Sleep(100 * time.Millisecond)
	tgRestRequire("typing-stopped", a.fake.count("sendChatAction") == 1, "typing continued after release")
}

func (a *tgImageApp) check() error {
	app := a.app
	rows, err := app.pool.Query(app.ctx, `SELECT s.id::text,s.processing_status,(SELECT count(*) FROM document d WHERE d.source_event_id=s.id),(SELECT count(*) FROM document_page dp WHERE dp.source_event_id=s.id) FROM source_event s WHERE s.household_id=$1 AND s.source_type='TELEGRAM_IMAGE'`, app.household)
	if err != nil {
		return err
	}
	type imageSource struct {
		id, status string
		documents  int
		pages      int
	}
	var sources []imageSource
	for rows.Next() {
		var s imageSource
		if err := rows.Scan(&s.id, &s.status, &s.documents, &s.pages); err != nil {
			rows.Close()
			return err
		}
		sources = append(sources, s)
	}
	rows.Close()
	for _, s := range sources {
		stored := s.documents > 0 || s.pages > 0
		if stored && s.status != "PROCESSING" {
			return tearhost.Assert("image-document-implies-processing", fmt.Sprintf("source %s is stored but is %s", s.id, s.status))
		}
		if !stored && s.status == "PROCESSING" {
			return tearhost.Assert("image-processing-implies-document", fmt.Sprintf("source %s claims processing without a document", s.id))
		}
		if s.status == "IGNORED" && stored {
			return tearhost.Assert("image-ignored-writes-nothing", fmt.Sprintf("an ignored upload wrote %d documents and %d pages", s.documents, s.pages))
		}
		if s.status == "PROCESSING" {
			if app.num(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2 AND action='UPLOAD_DOCUMENT'`, app.household, s.id) != 1 {
				return tearhost.Assert("image-audit-per-source", fmt.Sprintf("source %s does not have exactly one upload audit", s.id))
			}
		}
	}
	documentRows, err := app.pool.Query(app.ctx, `SELECT d.id::text,(SELECT count(*) FROM document_page dp WHERE dp.document_id=d.id),(SELECT count(*) FROM job j WHERE j.type='PROCESS_DOCUMENT' AND j.payload_json->>'document_id'=d.id::text) FROM document d WHERE d.household_id=$1`, app.household)
	if err != nil {
		return err
	}
	type albumDoc struct {
		id    string
		pages int
		jobs  int
	}
	var docs []albumDoc
	for documentRows.Next() {
		var d albumDoc
		if err := documentRows.Scan(&d.id, &d.pages, &d.jobs); err != nil {
			documentRows.Close()
			return err
		}
		docs = append(docs, d)
	}
	documentRows.Close()
	for _, d := range docs {
		if d.jobs != 1 {
			return tearhost.Assert("image-one-processing-job", fmt.Sprintf("document %s has %d processing jobs", d.id, d.jobs))
		}
		if d.pages > MaxAlbumPages {
			return tearhost.Assert("image-album-cap", fmt.Sprintf("document %s holds %d pages", d.id, d.pages))
		}
		if indexes := app.str(`SELECT COALESCE(string_agg(page_index::text,',' ORDER BY page_index),'') FROM document_page WHERE document_id=$1`, d.id); indexes != "" {
			want := ""
			for i := 0; i < d.pages; i++ {
				if i > 0 {
					want += ","
				}
				want += fmt.Sprint(i)
			}
			if indexes != want {
				return tearhost.Assert("image-pages-contiguous", fmt.Sprintf("document %s pages %s, want %s", d.id, indexes, want))
			}
		}
	}
	if dup := app.num(`SELECT count(*) FROM (SELECT household_id,content_hash FROM attachment WHERE household_id=$1 GROUP BY 1,2 HAVING count(*)>1) x`, app.household); dup != 0 {
		return tearhost.Assert("image-content-dedupe", fmt.Sprintf("%d content hashes were stored twice", dup))
	}
	return nil
}

func tgImageDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-image-intake",
			Description: "image and document intake: usable photos become one document, one processing job and one audit; unusable, foreign and replayed uploads write nothing; album pages are capped and ordered; typing follows the source chat",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open:    tgImageOpen,
		Close:   tgImageClose,
		Choices: tgImageChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgImageAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tgImageApp)
			switch act.Op {
			case "upload":
				app.upload(act)
			case "typing":
				if act.Kind == "fetch" {
					app.typingHold()
				}
				app.typingCheck(act.Kind)
			case "replay":
				app.mu.Lock()
				last := app.last
				app.mu.Unlock()
				if last != "" {
					app.runReplay(last)
				}
			}
			return tearhost.Raw(`{"ok":true}`), nil
		},
		Check: func(w *tearhost.World) error { return w.App.(*tgImageApp).check() },
	}
}

func init() { RegisterTear(tgImageDef()) }
