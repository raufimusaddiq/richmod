package telegram

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tgDisputeAct struct {
	Op string `json:"op"`
}

type tgDisputeApp struct {
	app        *tgRestApp
	fake       *tgRestBot
	original   string
	document   string
	staged     string
	request    string
	card       int64
	mergeArmed bool
	before     tgDisputeSnapshot
	mu         sync.Mutex
	sources    []string
}

type tgDisputeSnapshot struct {
	Status   string
	Category string
	Merchant string
	Amount   string
	Evidence int
}

func tgDisputeOpen(tearhost.Ctx) (any, error) {
	app, err := tgRestNewApp("dispute")
	if err != nil {
		return nil, err
	}
	fake := tgRestNewBot()
	a := &tgDisputeApp{app: app, fake: fake}
	tgRestMust(app.exec(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan')`, app.household))
	tgRestMust(app.exec(`INSERT INTO category(household_id,name,slug) VALUES($1,'Transportasi','transportasi')`, app.household))
	makan := app.str(`SELECT id::text FROM category WHERE household_id=$1 AND slug='makan'`, app.household)
	message := app.nextMessage()
	source := app.seedSource(app.chat, message, "TELEGRAM_IMAGE", map[string]any{"caption": "bukti transfer"}, "")
	var attachment string
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',10,1,1,$3) RETURNING id`, app.household, []byte(fmt.Sprint(app.stamp)), fmt.Sprintf("dispute/%d.png", app.stamp)).Scan(&attachment))
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'TRANSACTION_HISTORY_SCREENSHOT','NEEDS_REVIEW') RETURNING id`, app.household, source, attachment).Scan(&a.document))
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',125000,'IDR',now()-interval '2 days',$2,now()) RETURNING id`, app.household, makan).Scan(&a.original))
	var proposal string
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,merchant_raw,category_candidate_id,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'EXPENSE',125000,'IDR',now()-interval '2 days','Mirota',$3::uuid,'belanja',.9,'MERGED',jsonb_build_object('document_id',$4::text,'matched_transaction_id',$5::text,'date_known',true)) RETURNING id`, app.household, source, makan, a.document, a.original).Scan(&proposal))
	tgRestMust(app.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.9,jsonb_build_object('proposal_id',$3::text,'document_id',$4::text))`, a.original, source, proposal, a.document))
	tgRestMust(app.p.BindEvidenceMessage(app.ctx, app.chat, message, a.document))
	tgRestMust(app.pool.QueryRow(app.ctx, `SELECT COALESCE(c.name,''),COALESCE(t.merchant_id::text,''),t.amount::text,t.status,(SELECT count(*) FROM transaction_evidence WHERE transaction_id=t.id) FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, a.original).Scan(&a.before.Category, &a.before.Merchant, &a.before.Amount, &a.before.Status, &a.before.Evidence))
	update := tgRestText(app.chat, app.nextMessage(), message, "tapi ini transaksi baru")
	disputeSource := app.seedSource(app.chat, update.Message.MessageID, "TELEGRAM_TEXT", update, "")
	state := &agentState{SourceEventID: disputeSource, HouseholdID: app.household, Update: update, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}
	result, _, err := app.p.agentDisputeEvidenceLink(app.ctx, state, gateway.ToolCall{CallID: "dispute", Name: "dispute_evidence_link"})
	tgRestMust(err)
	tgRestRequire("dispute-staged", result.Status == "EVIDENCE_DISPUTE_STAGED", "the dispute was not staged: %q", result.Status)
	tgRestMust(app.pool.QueryRow(app.ctx, `SELECT id::text FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, app.household).Scan(&a.staged))
	tgRestMust(app.pool.QueryRow(app.ctx, `SELECT id::text FROM review_request WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND')`, a.staged).Scan(&a.request))
	a.deliver()
	return a, nil
}

func tgDisputeClose(v any) error {
	v.(*tgDisputeApp).fake.close()
	return nil
}

func (a *tgDisputeApp) deliver() {
	app := a.app
	if queued, ok := app.pendingSend(a.request, app.chat); ok {
		a.fake.reset()
		tgRestMust(app.p.DeliverSend(app.ctx, a.fake.bot, queued.JobID, app.household, queued.Payload))
		app.exec(`UPDATE job SET status='SUCCEEDED',finished_at=now() WHERE id=$1`, queued.JobID)
	}
	a.card = int64(app.num(`SELECT COALESCE(max(telegram_message_id),0) FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, a.request, app.chat))
}

func (a *tgDisputeApp) stagedStatus() string {
	return a.app.str(`SELECT status FROM transaction WHERE id=$1`, a.staged)
}

func (a *tgDisputeApp) audits(action string) int {
	return a.app.num(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action=$2`, a.staged, action)
}

func (a *tgDisputeApp) originalSnapshot() tgDisputeSnapshot {
	var snap tgDisputeSnapshot
	tgRestMust(a.app.pool.QueryRow(a.app.ctx, `SELECT COALESCE(c.name,''),COALESCE(t.merchant_id::text,''),t.amount::text,t.status,(SELECT count(*) FROM transaction_evidence WHERE transaction_id=t.id) FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, a.original).Scan(&snap.Category, &snap.Merchant, &snap.Amount, &snap.Status, &snap.Evidence))
	return snap
}

func (a *tgDisputeApp) processTap(chat, message int64, data string) string {
	app := a.app
	update := tgRestTap(chat, message, data, "Screenshot transaksi yang berbeda?")
	source := app.seedSource(chat, message, "TELEGRAM_CALLBACK", update, "")
	tgRestMust(app.p.Process(app.ctx, source))
	a.mu.Lock()
	a.sources = append(a.sources, source)
	a.mu.Unlock()
	return source
}

func (a *tgDisputeApp) run(op string) {
	app := a.app
	switch op {
	case "merge-target":
		if a.stagedStatus() != "NEEDS_REVIEW" {
			return
		}
		var duplicate string
		tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,voided_at) VALUES($1,'EXPENSE','VOIDED',125000,now(),now()) RETURNING id`, app.household).Scan(&duplicate))
		tgRestMust(app.exec(`INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, app.household, duplicate, a.staged, app.user))
		a.processTap(app.chat, a.card, callbackDisputeReject)
		a.mergeArmed = true
		tgRestRequire("dispute-merge-target-refused", a.stagedStatus() == "NEEDS_REVIEW", "a merge target was voided: %s", a.stagedStatus())
		tgRestRequire("dispute-merge-target-copy", strings.Contains(app.str(`SELECT COALESCE(string_agg(payload_json->>'text',' | '),'') FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=$1`, app.chat), "tujuan penggabungan yang masih aktif"), "the refusal copy is missing")
		tgRestRequire("dispute-merge-target-no-void", a.audits("REJECT_EVIDENCE_DISPUTE") == 0, "a refused merge-target rejection audited a void")
		return
	case "foreign":
		if a.stagedStatus() != "NEEDS_REVIEW" {
			return
		}
		other := a.strangerChat()
		before := a.audits("CONFIRM_EVIDENCE_DISPUTE") + a.audits("REJECT_EVIDENCE_DISPUTE")
		a.processTap(other, a.card, callbackDisputeConfirm)
		tgRestRequire("dispute-foreign-unchanged", a.stagedStatus() == "NEEDS_REVIEW" && a.audits("CONFIRM_EVIDENCE_DISPUTE")+a.audits("REJECT_EVIDENCE_DISPUTE") == before, "a foreign tap changed the dispute")
		return
	case "wrong-message":
		if a.stagedStatus() != "NEEDS_REVIEW" {
			return
		}
		before := a.audits("CONFIRM_EVIDENCE_DISPUTE") + a.audits("REJECT_EVIDENCE_DISPUTE")
		a.processTap(app.chat, a.card+1000, callbackDisputeConfirm)
		tgRestRequire("dispute-wrong-message-unchanged", a.stagedStatus() == "NEEDS_REVIEW" && a.audits("CONFIRM_EVIDENCE_DISPUTE")+a.audits("REJECT_EVIDENCE_DISPUTE") == before, "a tap on another message resolved the dispute")
		return
	case "confirm", "reject":
		if a.stagedStatus() != "NEEDS_REVIEW" {
			return
		}
		confirm := op == "confirm"
		data := callbackDisputeReject
		if confirm {
			data = callbackDisputeConfirm
		}
		source := a.processTap(app.chat, a.card, data)
		if confirm {
			tgRestRequire("dispute-confirm-records", a.stagedStatus() == "CONFIRMED", "confirming the dispute left the new transaction %s", a.stagedStatus())
			tgRestRequire("dispute-confirm-once", a.audits("CONFIRM_EVIDENCE_DISPUTE") == 1, "confirming the dispute audited %d times", a.audits("CONFIRM_EVIDENCE_DISPUTE"))
			tgRestRequire("dispute-confirm-supersedes", app.num(`SELECT count(*) FROM transaction_evidence WHERE metadata_json->>'document_id'=$1 AND metadata_json->>'link_status'='SUPERSEDED'`, a.document) == 1, "the old evidence was not superseded once")
			tgRestRequire("dispute-confirm-one-active-link", app.num(`SELECT count(*) FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE e.metadata_json->>'document_id'=$1 AND t.status<>'VOIDED' AND COALESCE(e.metadata_json->>'link_status','ACTIVE')='ACTIVE'`, a.document) == 1, "the screenshot does not have exactly one active link")
			tgRestRequire("dispute-confirm-copies-facts", app.str(`SELECT COALESCE(c.name,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, a.staged) == a.before.Category, "the new transaction lost the category")
			tgRestRequire("dispute-confirm-keeps-original", a.originalSnapshot() == a.before, "the original transaction changed: %+v -> %+v", a.before, a.originalSnapshot())
		} else if a.mergeArmed {
			tgRestRequire("dispute-reject-refused-for-merge-target", a.stagedStatus() == "NEEDS_REVIEW", "rejecting an armed merge target left the new transaction %s", a.stagedStatus())
			tgRestRequire("dispute-reject-refusal-copy", strings.Contains(app.str(`SELECT COALESCE(string_agg(payload_json->>'text',' | '),'') FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=$1`, app.chat), "tujuan penggabungan yang masih aktif"), "the refusal copy is missing")
			return
		} else {
			tgRestRequire("dispute-reject-voids", a.stagedStatus() == "VOIDED", "rejecting the dispute left the new transaction %s", a.stagedStatus())
			tgRestRequire("dispute-reject-once", a.audits("REJECT_EVIDENCE_DISPUTE") == 1, "rejecting the dispute audited %d times", a.audits("REJECT_EVIDENCE_DISPUTE"))
			tgRestRequire("dispute-reject-keeps-original", a.originalSnapshot() == a.before, "the original transaction changed: %+v -> %+v", a.before, a.originalSnapshot())
		}
		tgRestRequire("dispute-source-settled", app.sourceStatus(source) == "PROCESSED", "the tap source ended %s", app.sourceStatus(source))
		before := a.audits("CONFIRM_EVIDENCE_DISPUTE") + a.audits("REJECT_EVIDENCE_DISPUTE")
		tgRestMust(app.p.Process(app.ctx, source))
		tgRestRequire("dispute-replay-inert", a.audits("CONFIRM_EVIDENCE_DISPUTE")+a.audits("REJECT_EVIDENCE_DISPUTE") == before, "a replayed dispute tap settled again")
	}
}

func (a *tgDisputeApp) strangerChat() int64 {
	app := a.app
	chat := app.stamp + 7
	if app.num(`SELECT count(*) FROM telegram_identity WHERE telegram_user_id=$1`, chat) == 0 {
		var user string
		tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Lain','unused') RETURNING id`, fmt.Sprintf("dispute-stranger-%d@example.test", app.stamp)).Scan(&user))
		var household string
		tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("lain %d", app.stamp)).Scan(&household))
		tgRestMust(app.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user))
		tgRestMust(app.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, household, user))
	}
	return chat
}

func tgDisputeDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-evidence-dispute",
			Description: "a disputed merged screenshot settles through its own buttons only: confirm records one new transaction and supersedes the old link, reject voids the staged row, and foreign, stale or merge-target taps change nothing",
			MaxSteps:    8,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open:  tgDisputeOpen,
		Close: tgDisputeClose,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "confirm"}, 3),
				tearhost.Exact(map[string]any{"op": "reject"}, 3),
				tearhost.Exact(map[string]any{"op": "foreign"}, 2),
				tearhost.Exact(map[string]any{"op": "wrong-message"}, 2),
				tearhost.Exact(map[string]any{"op": "merge-target"}, 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgDisputeAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			w.App.(*tgDisputeApp).run(act.Op)
			return tearhost.Raw(`{"ok":true}`), nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*tgDisputeApp)
			snap := a.originalSnapshot()
			if snap != a.before {
				return tearhost.Assert("dispute-original-never-changes", fmt.Sprintf("original sinks: %+v -> %+v", a.before, snap))
			}
			status := a.stagedStatus()
			if status != "NEEDS_REVIEW" && status != "CONFIRMED" && status != "VOIDED" {
				return tearhost.Assert("dispute-staged-status", fmt.Sprintf("the staged transaction is %s", status))
			}
			if a.audits("CONFIRM_EVIDENCE_DISPUTE") > 1 || a.audits("REJECT_EVIDENCE_DISPUTE") > 1 {
				return tearhost.Assert("dispute-one-audit", "the dispute was settled more than once")
			}
			return nil
		},
	}
}

func init() { RegisterTear(tgDisputeDef()) }
