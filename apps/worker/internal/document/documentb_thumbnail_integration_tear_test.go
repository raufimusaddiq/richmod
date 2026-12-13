package document

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	workerTelegram "github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(dbThumbDef())
	RegisterTear(dbIntegrationDef())
}

type dbThumbAction struct {
	Op        string `json:"op"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Garbage   bool   `json:"garbage"`
	PreThumb  bool   `json:"preThumb"`
	Mode      int    `json:"mode"`
	Repeats   int    `json:"repeats"`
	ChatID    int64  `json:"chatId"`
	MsgID     int64  `json:"msgId"`
	WithAttach bool  `json:"withAttach"`
}

type dbThumbReply struct {
	Op        string `json:"op"`
	Err       string `json:"err,omitempty"`
	Seen      bool   `json:"seen"`
	ThumbW    int    `json:"thumbW"`
	ThumbH    int    `json:"thumbH"`
	Kept      bool   `json:"kept"`
	None      bool   `json:"none"`
	OtherThumb bool  `json:"otherThumb"`
	BackfillOK bool  `json:"backfillOK"`
	DocStatus string `json:"docStatus,omitempty"`
	SrcStatus string `json:"srcStatus,omitempty"`
	Reviews   int    `json:"reviews"`
	Audits    int    `json:"audits"`
	FailedActs int   `json:"failedActs"`
	Replies   int    `json:"replies"`
	Invalid   int    `json:"invalid"`
	Conversations int `json:"conversations"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type dbThumbGW struct {
	storage   *blob.Store
	thumbRef  string
	seenThumb bool
}

func (g *dbThumbGW) NativeToolCall(ctx context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if _, err := g.storage.Read(ctx, g.thumbRef); err == nil {
		g.seenThumb = true
	}
	return gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(`{"document_type":"OTHER_FINANCIAL_DOCUMENT","confidence":0.9,"reason":"test"}`)}, gateway.Metadata{Model: "vision-model"}, nil
}

func dbThumbPNG(w, h int) []byte {
	value := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			value.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 5), B: uint8((x * y) % 251), A: 255})
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, value)
	return out.Bytes()
}

func (a *dbXLApp) seedThumb(raw []byte) (string, string, string, error) {
	stamp := a.unique("thumbnail")
	var hh string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, "Thumbnail doc "+stamp).Scan(&hh); err != nil {
		return "", "", "", err
	}
	var sourceID, attachID, docID string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'WEB_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, hh, stamp, []byte(stamp)).Scan(&sourceID); err != nil {
		return "", "", "", err
	}
	ref := fmt.Sprintf("test/thumbnail-%s.png", stamp)
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',$3,600,900,$4) RETURNING id`, hh, []byte("thash-"+stamp), len(raw), ref).Scan(&attachID); err != nil {
		return "", "", "", err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, hh, sourceID, attachID).Scan(&docID); err != nil {
		return "", "", "", err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) VALUES($1,$2,$3,0)`, docID, sourceID, attachID); err != nil {
		return "", "", "", err
	}
	return hh, docID, ref, nil
}

func dbTempStorage() (*blob.Store, string, error) {
	root, err := os.MkdirTemp("", "db-thumb")
	if err != nil {
		return nil, "", err
	}
	storage, err := blob.NewLocal(filepath.Join(root, "documents"))
	if err != nil {
		return nil, root, err
	}
	return storage, root, nil
}

func dbThumbDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-thumbnail",
			Description: "generated thumbnail dims/garbage/preexisting drive Process and household backfill; aspect oracle from source dims",
			MaxSteps:    6,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &dbXLState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			pool, trial, heading, err := dbXLPools(ctx)
			if err != nil {
				return nil, err
			}
			return &dbXLApp{ctx: context.Background(), pool: pool, trial: trial, heading: heading}, nil
		},
		Close: func(app any) error {
			app.(*dbXLApp).pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			mk := func(op string, weight int, extra ...tearhost.GenField) tearhost.Choice {
				fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst(op)}}
				fs = append(fs, extra...)
				return tearhost.Generated(op, tearhost.GObject(fs...), weight)
			}
			f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
			return []tearhost.Choice{
				mk("thumb", 5,
					f("width", tearhost.GElement(600, 400, 200, 100, 800, 150)),
					f("height", tearhost.GElement(900, 300, 200, 100, 200, 400)),
					f("garbage", tearhost.GBool()),
					f("preThumb", tearhost.GBool()),
					f("mode", tearhost.GInt(0, 1))),
				mk("integ", 2,
					f("repeats", tearhost.GElement(1, 2, 3)),
					f("chatId", tearhost.GElement(int64(719809965), int64(12345))),
					f("msgId", tearhost.GElement(int64(117), int64(42))),
					f("withAttach", tearhost.GBool())),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbThumbAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*dbXLApp)
			app.mu.Lock()
			defer app.mu.Unlock()
			var r dbThumbReply
			if a.Op == "thumb" {
				r = dbThumbDo(app, a)
			} else {
				r = dbIntegDo(app, a)
			}
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var a dbThumbAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r dbThumbReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			if a.Op == "thumb" {
				return dbThumbJudge(a, r)
			}
			return dbIntegJudge(a, r)
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbThumbExpected(w, h int) (int, int) {
	tw, th := w, h
	if w >= h {
		tw = min(w, 200)
		th = max(1, int(math.Round(float64(h)*float64(tw)/float64(w))))
	} else {
		th = min(h, 200)
		tw = max(1, int(math.Round(float64(w)*float64(th)/float64(h))))
	}
	return tw, th
}

func dbThumbJudge(a dbThumbAction, r dbThumbReply) error {
	eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
	if a.Garbage {
		if a.PreThumb {
			if err := eq("thumbnail-garbage-preexisting-kept", r.Kept, true); err != nil {
				return err
			}
		} else if err := eq("thumbnail-garbage-none", r.None, true); err != nil {
			return err
		}
		return eq("thumbnail-garbage-still-extracted", r.DocStatus, "EXTRACTED")
	}
	if a.Mode == 1 {
		ew, eh := dbThumbExpected(a.Width, a.Height)
		if a.PreThumb {
			if err := eq("thumbnail-backfill-keeps-existing", r.Kept, true); err != nil {
				return err
			}
		} else {
			if err := eq("thumbnail-backfill-writes-width", r.ThumbW, ew); err != nil {
				return err
			}
			if err := eq("thumbnail-backfill-writes-height", r.ThumbH, eh); err != nil {
				return err
			}
		}
		if err := eq("thumbnail-backfill-scoped", r.OtherThumb, false); err != nil {
			return err
		}
		return eq("thumbnail-backfill-own-household", r.BackfillOK, true)
	}
	if err := eq("thumbnail-before-gateway", r.Seen, true); err != nil {
		return err
	}
	if a.PreThumb {
		return eq("thumbnail-keeps-existing", r.Kept, true)
	}
	ew, eh := dbThumbExpected(a.Width, a.Height)
	if err := eq("thumbnail-aspect-width", r.ThumbW, ew); err != nil {
		return err
	}
	return eq("thumbnail-aspect-height", r.ThumbH, eh)
}

func dbThumbDo(app *dbXLApp, a dbThumbAction) dbThumbReply {
	r := dbThumbReply{Op: a.Op, Width: a.Width, Height: a.Height}
	ctx := app.ctx
	storage, root, terr := dbTempStorage()
	if terr != nil {
		r.Err = terr.Error()
		return r
	}
	defer os.RemoveAll(root)
	var raw []byte
	if a.Garbage {
		raw = []byte("not an image")
	} else {
		raw = dbThumbPNG(a.Width, a.Height)
	}
	hh, docID, ref, err := app.seedThumb(raw)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, hh)
	if err := storage.Put(ctx, ref, raw, "image/png"); err != nil {
		r.Err = err.Error()
		return r
	}
	if a.PreThumb {
		if err := storage.Put(ctx, ref+".thumb.jpg", []byte("existing"), "image/jpeg"); err != nil {
			r.Err = err.Error()
			return r
		}
	}
	if a.Mode == 1 && !a.Garbage {
		otherHH, _, otherRef, err := app.seedThumb(raw)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, otherHH)
		if err := storage.Put(ctx, otherRef, raw, "image/png"); err != nil {
			r.Err = err.Error()
			return r
		}
		processor := &Processor{pool: app.pool, storage: storage}
		if err := processor.BackfillThumbnails(ctx, hh); err != nil {
			r.Err = err.Error()
			return r
		}
		thumb, _ := storage.Read(ctx, ref+".thumb.jpg")
		r.Kept = string(thumb) == "existing"
		if cfg, _, derr := image.DecodeConfig(bytes.NewReader(thumb)); derr == nil {
			r.ThumbW, r.ThumbH = cfg.Width, cfg.Height
		}
		_, oerr := storage.Read(ctx, otherRef+".thumb.jpg")
		r.OtherThumb = oerr == nil
		if err := processor.BackfillThumbnails(ctx, otherHH); err != nil {
			r.Err = err.Error()
			return r
		}
		_, berr := storage.Read(ctx, otherRef+".thumb.jpg")
		r.BackfillOK = berr == nil
		return r
	}
	gw := &dbThumbGW{storage: storage, thumbRef: ref + ".thumb.jpg"}
	if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, docID); err != nil {
		r.Err = err.Error()
		return r
	}
	r.Seen = gw.seenThumb
	if a.Garbage {
		thumbNow, _ := storage.Read(ctx, ref+".thumb.jpg")
		r.Kept = string(thumbNow) == "existing"
		_, rerr := storage.Read(ctx, ref+".thumb.jpg")
		r.None = rerr != nil
		_ = app.pool.QueryRow(ctx, `SELECT status FROM document WHERE id=$1`, docID).Scan(&r.DocStatus)
		return r
	}
	thumb, _ := storage.Read(ctx, ref+".thumb.jpg")
	r.Kept = string(thumb) == "existing"
	cfg, _, derr := image.DecodeConfig(bytes.NewReader(thumb))
	if derr == nil {
		r.ThumbW, r.ThumbH = cfg.Width, cfg.Height
	}
	return r
}

func dbIntegrationDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-integration",
			Description: "parameterized terminal failure repeats stay single-audit/single-action; projection repeats stay one conversation",
			MaxSteps:    6,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &dbXLState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			pool, trial, heading, err := dbXLPools(ctx)
			if err != nil {
				return nil, err
			}
			return &dbXLApp{ctx: context.Background(), pool: pool, trial: trial, heading: heading}, nil
		},
		Close: func(app any) error {
			app.(*dbXLApp).pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			mk := func(weight int, extra ...tearhost.GenField) tearhost.Choice {
				fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst("integ")}}
				fs = append(fs, extra...)
				return tearhost.Generated("integ", tearhost.GObject(fs...), weight)
			}
			f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
			return []tearhost.Choice{
				mk(3,
					f("repeats", tearhost.GElement(1, 2, 2, 3)),
					f("chatId", tearhost.GElement(int64(719809965), int64(12345))),
					f("msgId", tearhost.GElement(int64(117), int64(42))),
					f("withAttach", tearhost.GBool())),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbThumbAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*dbXLApp)
			app.mu.Lock()
			defer app.mu.Unlock()
			r := dbIntegDo(app, a)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: func(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var a dbThumbAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r dbThumbReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			return dbIntegJudge(a, r)
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbIntegJudge(a dbThumbAction, r dbThumbReply) error {
	eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
	if err := eq("integration-terminal-doc-failed", r.DocStatus, "FAILED"); err != nil {
		return err
	}
	if err := eq("integration-terminal-source-failed", r.SrcStatus, "FAILED"); err != nil {
		return err
	}
	if err := eq("integration-terminal-no-replies", r.Replies, 0); err != nil {
		return err
	}
	if err := eq("integration-terminal-one-audit", r.Audits, 1); err != nil {
		return err
	}
	if err := eq("integration-terminal-one-failed-action", r.FailedActs, 1); err != nil {
		return err
	}
	if err := eq("integration-invalid-extraction-kept", r.Invalid, 1); err != nil {
		return err
	}
	if err := eq("integration-invalid-no-reviews", r.Reviews, 0); err != nil {
		return err
	}
	return eq("integration-projection-one-conversation", r.Conversations, 1)
}

func dbIntegDo(app *dbXLApp, a dbThumbAction) dbThumbReply {
	r := dbThumbReply{Op: a.Op}
	ctx := app.ctx
	n := a.Repeats
	if n < 1 {
		n = 1
	}
	chatID := a.ChatID
	if chatID == 0 {
		chatID = 719809965
	}
	msgID := a.MsgID
	if msgID == 0 {
		msgID = 117
	}
	{
		hh, err := app.householdXL("Document failure")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		var sourceID, attachID, docID string
		ext := app.unique("telegram:document-failure")
		if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING',$4) RETURNING id`, hh, ext, []byte(ext), app.trial.Stamp).Scan(&sourceID); err != nil {
			r.Err = err.Error()
			return r
		}
		payload := fmt.Sprintf(`{"message":{"chat":{"id":%d}}}`, chatID)
		if _, err := app.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, sourceID, payload); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, hh, []byte(app.unique("hash")), app.unique("test")+".jpg").Scan(&attachID); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := app.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, hh, sourceID, attachID).Scan(&docID); err != nil {
			r.Err = err.Error()
			return r
		}
		processor := &Processor{pool: app.pool}
		for i := 0; i < n; i++ {
			if err := processor.HandleTerminalFailure(ctx, docID, fmt.Errorf("LLM gateway returned no native tool call")); err != nil {
				r.Err = err.Error()
				return r
			}
		}
		if err := processor.persistInvalidDocumentExtraction(ctx, docID, sourceID, "RECEIPT", map[string]any{"total": "unknown"}, .2, "stub", fmt.Errorf("schema repair failed")); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,
			(SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'reply_to_message_id'=$2),
			(SELECT count(*) FROM audit_log WHERE entity_id=s.id AND action='DOCUMENT_CLASSIFICATION_FAILED')
			FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, docID, fmt.Sprint(app.trial.Stamp)).Scan(&r.DocStatus, &r.SrcStatus, &r.Replies, &r.Audits)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND integration_type='SOURCE_PROCESSING' AND action_type='SOURCE_FAILED' AND dedupe_key=$2::text`, hh, sourceID).Scan(&r.FailedActs)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM document_extraction WHERE document_id=$1 AND NOT validated`, docID).Scan(&r.Invalid)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1`, docID).Scan(&r.Reviews)
	}
	{
		hh, err := app.householdXL("Wealth prompt")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		var sourceID string
		ext := app.unique("telegram:wealth-prompt")
		if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW',$4) RETURNING id`, hh, ext, []byte(ext), msgID).Scan(&sourceID); err != nil {
			r.Err = err.Error()
			return r
		}
		payload := fmt.Sprintf(`{"message":{"chat":{"id":%d}}}`, chatID)
		if _, err := app.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, sourceID, payload); err != nil {
			r.Err = err.Error()
			return r
		}
		var itemID string
		if err := app.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','PENDING_SEND','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"],"decisionClass":"EVIDENCE_GAP"}'::jsonb) RETURNING id`, hh, sourceID).Scan(&itemID); err != nil {
			r.Err = err.Error()
			return r
		}
		for attempt := 0; attempt < n; attempt++ {
			tx, terr := app.pool.Begin(ctx)
			if terr != nil {
				r.Err = terr.Error()
				return r
			}
			if terr := workerTelegram.ProjectReviewItem(ctx, tx, hh, itemID, msgID, "", chatID); terr != nil {
				tx.Rollback(ctx)
				r.Err = terr.Error()
				return r
			}
			if cerr := tx.Commit(ctx); cerr != nil {
				r.Err = cerr.Error()
				return r
			}
		}
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_conversation c JOIN review_request r ON r.id=c.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE ri.id=$1`, itemID).Scan(&r.Conversations)
	}
	return r
}
