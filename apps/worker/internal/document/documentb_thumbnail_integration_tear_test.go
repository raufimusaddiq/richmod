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
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	workerTelegram "github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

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

func dbThumbnailDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-thumbnail",
			Description: "thumbnail written before gateway with aspect preserved, existing kept, undecodable best-effort, household-scoped backfill",
			MaxSteps:    4,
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
				fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst("thumb")}}
				fs = append(fs, extra...)
				return tearhost.Generated("thumb", tearhost.GObject(fs...), weight)
			}
			f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
			return []tearhost.Choice{
				mk(3, f("scen", tearhost.GElement("before", "keeps", "garbage", "backfill"))),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbXLAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*dbXLApp)
			app.mu.Lock()
			defer app.mu.Unlock()
			r := dbThumbDo(app, a)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: func(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var a dbXLAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r dbXLReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
			switch a.Scen {
			case "before":
				if err := eq("thumbnail-before-gateway", r.ThumbSeen, true); err != nil {
					return err
				}
				if err := eq("thumbnail-aspect-width", r.ThumbW, 133); err != nil {
					return err
				}
				return eq("thumbnail-aspect-height", r.ThumbH, 200)
			case "keeps":
				return eq("thumbnail-keeps-existing", r.ThumbKept, true)
			case "garbage":
				if err := eq("thumbnail-garbage-none", r.ThumbNone, true); err != nil {
					return err
				}
				return eq("thumbnail-garbage-still-extracted", r.DocStatus, "EXTRACTED")
			case "backfill":
				if err := eq("thumbnail-backfill-keeps-existing", r.ThumbKept, true); err != nil {
					return err
				}
				if err := eq("thumbnail-backfill-scoped", r.OtherThumb, false); err != nil {
					return err
				}
				return eq("thumbnail-backfill-own-household", r.BackfillOK, true)
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbThumbDo(app *dbXLApp, a dbXLAction) dbXLReply {
	r := dbXLReply{Op: a.Op, Scen: a.Scen}
	ctx := app.ctx
	switch a.Scen {
	case "before":
		storage, root, terr := dbTempStorage()
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		raw := dbThumbPNG(600, 900)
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
		gw := &dbThumbGW{storage: storage, thumbRef: ref + ".thumb.jpg"}
		if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, docID); err != nil {
			r.Err = err.Error()
			return r
		}
		r.ThumbSeen = gw.seenThumb
		thumb, err := storage.Read(ctx, ref+".thumb.jpg")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		cfg, _, derr := image.DecodeConfig(bytes.NewReader(thumb))
		if derr != nil {
			r.Err = derr.Error()
			return r
		}
		r.ThumbW, r.ThumbH = cfg.Width, cfg.Height
		return r
	case "keeps":
		storage, root, terr := dbTempStorage()
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		raw := dbThumbPNG(600, 900)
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
		if err := storage.Put(ctx, ref+".thumb.jpg", []byte("existing"), "image/jpeg"); err != nil {
			r.Err = err.Error()
			return r
		}
		gw := &dbThumbGW{storage: storage, thumbRef: ref + ".thumb.jpg"}
		if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, docID); err != nil {
			r.Err = err.Error()
			return r
		}
		thumb, _ := storage.Read(ctx, ref+".thumb.jpg")
		r.ThumbKept = string(thumb) == "existing"
		return r
	case "garbage":
		storage, root, terr := dbTempStorage()
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		hh, docID, ref, err := app.seedThumb([]byte("not an image"))
		if err != nil {
			r.Err = err.Error()
			return r
		}
		defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, hh)
		if err := storage.Put(ctx, ref, []byte("not an image"), "image/png"); err != nil {
			r.Err = err.Error()
			return r
		}
		gw := &dbThumbGW{storage: storage, thumbRef: ref + ".thumb.jpg"}
		if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).Process(ctx, docID); err != nil {
			r.Err = err.Error()
			return r
		}
		_, rerr := storage.Read(ctx, ref+".thumb.jpg")
		r.ThumbNone = rerr != nil
		_ = app.pool.QueryRow(ctx, `SELECT status FROM document WHERE id=$1`, docID).Scan(&r.DocStatus)
		return r
	case "backfill":
		storage, root, terr := dbTempStorage()
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		raw := dbThumbPNG(600, 900)
		hh, _, ref, err := app.seedThumb(raw)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, hh)
		otherHH, _, otherRef, err := app.seedThumb(raw)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		defer app.pool.Exec(ctx, `DELETE FROM household WHERE id=$1`, otherHH)
		if err := storage.Put(ctx, ref, raw, "image/png"); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := storage.Put(ctx, otherRef, raw, "image/png"); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := storage.Put(ctx, ref+".thumb.jpg", []byte("existing"), "image/jpeg"); err != nil {
			r.Err = err.Error()
			return r
		}
		processor := &Processor{pool: app.pool, storage: storage}
		if err := processor.BackfillThumbnails(ctx, hh); err != nil {
			r.Err = err.Error()
			return r
		}
		thumb, _ := storage.Read(ctx, ref+".thumb.jpg")
		r.ThumbKept = string(thumb) == "existing"
		_, oerr := storage.Read(ctx, otherRef+".thumb.jpg")
		r.OtherThumb = oerr == nil
		if err := processor.BackfillThumbnails(ctx, otherHH); err != nil {
			r.Err = err.Error()
			return r
		}
		r.BackfillOK = true
		if _, err := storage.Read(ctx, otherRef+".thumb.jpg"); err != nil {
			r.BackfillOK = false
		}
		return r
	}
	return r
}

func dbIntegrationDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-integration",
			Description: "terminal telegram failure is infrastructure-only and idempotent; telegram review projection idempotent",
			MaxSteps:    4,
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
				mk(3, f("scen", tearhost.GElement("terminal", "project"))),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbXLAction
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
			var a dbXLAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r dbXLReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
			switch a.Scen {
			case "terminal":
				if err := eq("integration-terminal-doc-failed", r.DocStatus, "FAILED"); err != nil {
					return err
				}
				if err := eq("integration-terminal-source-failed", r.SourceStatus, "FAILED"); err != nil {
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
				if err := eq("integration-invalid-extraction-kept", r.InvalidX, 1); err != nil {
					return err
				}
				return eq("integration-invalid-no-reviews", r.Reviews, 0)
			case "project":
				return eq("integration-projection-one-conversation", r.Conversations, 1)
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbIntegDo(app *dbXLApp, a dbXLAction) dbXLReply {
	r := dbXLReply{Op: a.Op, Scen: a.Scen}
	ctx := app.ctx
	switch a.Scen {
	case "terminal":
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
		if _, err := app.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,'{"message":{"chat":{"id":719809965}}}')`, sourceID); err != nil {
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
		if err := processor.HandleTerminalFailure(ctx, docID, fmt.Errorf("LLM gateway returned no native tool call")); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := processor.HandleTerminalFailure(ctx, docID, fmt.Errorf("duplicate terminal callback")); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := processor.persistInvalidDocumentExtraction(ctx, docID, sourceID, "RECEIPT", map[string]any{"total": "unknown"}, .2, "stub", fmt.Errorf("schema repair failed")); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = app.pool.QueryRow(ctx, `SELECT d.status,s.processing_status,
			(SELECT count(*) FROM review_item WHERE document_id=d.id AND status='OPEN'),
			(SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'reply_to_message_id'=$2),
			(SELECT count(*) FROM audit_log WHERE entity_id=s.id AND action='DOCUMENT_CLASSIFICATION_FAILED')
			FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, docID, fmt.Sprint(app.trial.Stamp)).Scan(&r.DocStatus, &r.SourceStatus, &r.Reviews, &r.Replies, &r.Audits)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND integration_type='SOURCE_PROCESSING' AND action_type='SOURCE_FAILED' AND dedupe_key=$2::text`, hh, sourceID).Scan(&r.FailedActs)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM document_extraction WHERE document_id=$1 AND NOT validated`, docID).Scan(&r.InvalidX)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1`, docID).Scan(&r.Reviews)
		_ = strings.Contains("", "")
		return r
	case "project":
		hh, err := app.householdXL("Wealth prompt")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		var sourceID string
		ext := app.unique("telegram:wealth-prompt")
		if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW',117) RETURNING id`, hh, ext, []byte(ext)).Scan(&sourceID); err != nil {
			r.Err = err.Error()
			return r
		}
		if _, err := app.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,'{"message":{"chat":{"id":719809965}}}')`, sourceID); err != nil {
			r.Err = err.Error()
			return r
		}
		var itemID string
		if err := app.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','PENDING_SEND','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"],"decisionClass":"EVIDENCE_GAP"}'::jsonb) RETURNING id`, hh, sourceID).Scan(&itemID); err != nil {
			r.Err = err.Error()
			return r
		}
		for attempt := 0; attempt < 2; attempt++ {
			tx, terr := app.pool.Begin(ctx)
			if terr != nil {
				r.Err = terr.Error()
				return r
			}
			if terr := workerTelegram.ProjectReviewItem(ctx, tx, hh, itemID, 117, "", 719809965); terr != nil {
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
		return r
	}
	return r
}
