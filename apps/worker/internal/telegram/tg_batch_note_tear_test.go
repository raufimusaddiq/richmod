package telegram

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tgBatchAct struct {
	Op    string `json:"op"`
	Items int    `json:"items"`
	Note  string `json:"note"`
	Mode  string `json:"mode"`
}

type tgBatchItem struct {
	Amount string
	Note   string
}

type tgBatchApp struct {
	app      *tgRestApp
	stageSeq atomic.Int64
	opMu     sync.Mutex
	mu       sync.Mutex
	token    string
	items    []tgBatchItem
	staged   int
	known    bool
}

func tgBatchOpen(tearhost.Ctx) (any, error) {
	app, err := tgRestNewApp("batch")
	if err != nil {
		return nil, err
	}
	tgRestMust(app.exec(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan')`, app.household))
	return &tgBatchApp{app: app}, nil
}

func tgBatchChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("stage", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("stage")},
			tearhost.GenField{Name: "items", Gen: tearhost.GInt(1, 3)},
			tearhost.GenField{Name: "note", Gen: tearhost.GElement("catatan makan siang", "note-2", "nota kantor")},
			tearhost.GenField{Name: "mode", Gen: tearhost.GConst("confirm")},
		), 4),
		tearhost.Generated("confirm", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("confirm")},
			tearhost.GenField{Name: "items", Gen: tearhost.GInt(0, 2)},
			tearhost.GenField{Name: "note", Gen: tearhost.GConst("")},
			tearhost.GenField{Name: "mode", Gen: tearhost.GElement("confirm", "confirm", "cancel")},
		), 4),
	}, nil
}

func (a *tgBatchApp) stage(act tgBatchAct) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	app := a.app
	message := app.nextMessage()
	source := app.seedSource(app.chat, message, "TELEGRAM_TEXT", tgRestText(app.chat, message, 0, "catat beberapa transaksi"), "")
	update := tgRestText(app.chat, message, 0, "catat beberapa transaksi")
	state := &agentState{SourceEventID: source, HouseholdID: app.household, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}
	raw := make([]any, 0, act.Items)
	items := make([]tgBatchItem, 0, act.Items)
	batch := a.stageSeq.Add(1)
	for index := 0; index < act.Items; index++ {
		amount := fmt.Sprint(15000 + index*2500)
		note := fmt.Sprintf("%s %d-%d", act.Note, batch, index+1)
		items = append(items, tgBatchItem{Amount: amount, Note: note})
		raw = append(raw, map[string]any{
			"type": "EXPENSE", "amount_idr": amount, "merchant": "Warung Batch", "category_slug": "makan",
			"description": "makan siang", "note": note, "date_reference": "TODAY", "date_provenance": "USER_STATED", "confidence": 1.0,
		})
	}
	before := app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, app.household)
	result, _, err := app.p.agentStageBatch(app.ctx, state, gateway.ToolCall{CallID: "batch", Name: "record_transaction_batch"}, map[string]any{"items": raw})
	tgRestMust(err)
	tgRestRequire("batch-token-issued", result.confirmationToken != "", "the batch was staged without a confirmation token")
	tgRestRequire("batch-nothing-recorded", app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, app.household) == before, "staging recorded a transaction")
	tgRestRequire("batch-staged-count", app.num(`SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND status='PENDING'`, app.household) == 1, "the batch row is missing")
	staged := a.pendingNotes()
	tgRestRequire("batch-note-staged", len(staged) == len(items), "the staged batch holds %d items, want %d", len(staged), len(items))
	for _, item := range items {
		found := 0
		for _, note := range staged {
			if note == item.Note {
				found++
			}
		}
		tgRestRequire("batch-note-staged-once", found == 1, "the staged note %q appears %d times", item.Note, found)
	}
	a.mu.Lock()
	a.token = result.confirmationToken
	a.items = items
	a.staged = act.Items
	a.known = true
	a.mu.Unlock()
}

func (a *tgBatchApp) pendingNotes() []string {
	app := a.app
	rows, err := app.pool.Query(app.ctx, `SELECT COALESCE(item->>'Note','') FROM telegram_pending_batch b, jsonb_array_elements(b.items_json) AS item WHERE b.household_id=$1 AND b.status='PENDING' ORDER BY item->>'Note'`, app.household)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var note string
		if rows.Scan(&note) == nil {
			out = append(out, note)
		}
	}
	return out
}

func (a *tgBatchApp) confirm(mode string) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	app := a.app
	a.mu.Lock()
	token, items, staged, known := a.token, append([]tgBatchItem(nil), a.items...), a.staged, a.known
	a.mu.Unlock()
	if !known {
		return
	}
	if app.num(`SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND status='PENDING'`, app.household) == 0 {
		return
	}
	message := app.nextMessage()
	update := tgRestText(app.chat, message, 0, "ya")
	source := app.seedSource(app.chat, message, "TELEGRAM_TEXT", update, "")
	before := app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, app.household)
	handled, err := app.p.processPendingBatch(app.ctx, app.household, update, source, mode == "confirm", token)
	tgRestMust(err)
	tgRestRequire("batch-confirm-handled", handled, "a pending confirmation was not handled")
	after := app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, app.household)
	if mode == "cancel" {
		tgRestRequire("batch-cancel-records-nothing", after == before, "a cancelled batch recorded %d transactions", after-before)
		tgRestRequire("batch-cancel-status", app.str(`SELECT status FROM telegram_pending_batch WHERE household_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, app.household) == "CANCELLED", "a cancelled batch is not CANCELLED")
	} else {
		tgRestRequire("batch-confirm-records-each", after-before == staged, "a confirmed batch recorded %d transactions, want %d (before=%d after=%d)", after-before, staged, before, after)
		for _, item := range items {
			tgRestRequire("batch-note-preserved", app.num(`SELECT count(*) FROM transaction WHERE household_id=$1 AND note=$2 AND amount=$3::numeric`, app.household, item.Note, item.Amount) == 1, "note %q / amount %s did not reach the transaction (before=%d after=%d staged=%d rows=%s)", item.Note, item.Amount, before, after, staged, a.txDump())
		}
		tgRestRequire("batch-confirm-status", app.str(`SELECT status FROM telegram_pending_batch WHERE household_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1`, app.household) == "CONFIRMED", "a confirmed batch is not CONFIRMED")
	}
	again, err := app.p.processPendingBatch(app.ctx, app.household, update, source, mode == "confirm", token)
	tgRestMust(err)
	tgRestRequire("batch-replay-inert", !again, "a replayed confirmation was handled again")
	tgRestRequire("batch-replay-records-nothing", app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, app.household) == after, "a replayed confirmation recorded another transaction")
}

func tgBatchDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-batch-note",
			Description: "a staged batch records nothing until the user confirms it, keeps every item note and exact amount, and a confirmation can never be applied twice",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open:    tgBatchOpen,
		Choices: tgBatchChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgBatchAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tgBatchApp)
			switch act.Op {
			case "stage":
				app.stage(act)
			case "confirm":
				app.confirm(act.Mode)
			}
			return tearhost.Raw(`{"ok":true}`), nil
		},
		Check: func(w *tearhost.World) error {
			app := w.App.(*tgBatchApp)
			if app.num(`SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND status='PENDING'`, app.app.household) > 1 {
				return tearhost.Assert("batch-one-pending", "more than one batch is pending for one chat")
			}
			return nil
		},
	}
}

func init() { RegisterTear(tgBatchDef()) }

func (a *tgBatchApp) num(sql string, args ...any) int { return a.app.num(sql, args...) }

func (a *tgBatchApp) txDump() string {
	return a.app.str(`SELECT COALESCE(string_agg(amount::text||'/'||COALESCE(note,'')||'/'||status,' | ' ORDER BY created_at),'') FROM transaction WHERE household_id=$1`, a.app.household)
}
