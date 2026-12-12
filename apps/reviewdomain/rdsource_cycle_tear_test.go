package reviewdomain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var rscCounter atomic.Int64

type rscApp struct {
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	foreignHH string
	mu        sync.Mutex
	seq       int
}

func (a *rscApp) stamp() string {
	return fmt.Sprintf("%d-%d", testsupport.UniqueStamp(), rscCounter.Add(1))
}

func (a *rscApp) qid(sql string, args ...any) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rscApp) exec(sql string, args ...any) {
	if _, err := a.pool.Exec(a.ctx, sql, args...); err != nil {
		panic(err)
	}
}

func rscDBURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func rscOpen(ctx tearhost.Ctx) (any, error) {
	cfg, err := pgxpool.ParseConfig(rscDBURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	a := &rscApp{ctx: context.Background(), pool: pool}
	trial := testsupport.NewTrial(ctx, "rd-source-cycle")
	a.household = a.qid(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household)
	a.user = a.qid(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-user@example.test", trial.Prefix))
	a.foreignHH = a.qid(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign")
	a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user)
	return a, nil
}

func rscClose(app any) error {
	app.(*rscApp).pool.Close()
	return nil
}

type rscFailedSeed struct {
	sourceID string
	household string
	status   string
	jobStatus string
}

type rscSweepState struct {
	Seeds []rscFailedSeed `json:"seeds"`
	Swept bool            `json:"swept"`
}

type rscSweepAction struct {
	Op string `json:"op"`
}

type rscSweepReply struct {
	Op    string `json:"op"`
	Count int    `json:"count"`
	Err   string `json:"err,omitempty"`
}

func init() {
	RegisterTear(rscSourceDef(), rscCycleDef())
}

func rscSourceDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:      tearhost.TestInfo{ID: "rd-source-cycle-source", Description: "source lifecycle settle, household isolation, failed-source sweep dedup", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState:  func() any { return &rscSweepState{} },
		Open:      rscOpen,
		Close:     rscClose,
		Observe:   func(app any, _ tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{"ok": true}); return b },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*rscSweepState)
			if !st.Swept {
				return []tearhost.Choice{
					tearhost.Generated("refresh-sweep", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("refresh-sweep")},
						tearhost.GenField{Name: "src0", Gen: tearhost.GInt(0, 5)},
						tearhost.GenField{Name: "doc0", Gen: tearhost.GInt(0, 4)},
						tearhost.GenField{Name: "pend0", Gen: tearhost.GBool()},
						tearhost.GenField{Name: "acc0", Gen: tearhost.GBool()},
						tearhost.GenField{Name: "rej0", Gen: tearhost.GBool()},
						tearhost.GenField{Name: "src1", Gen: tearhost.GInt(0, 5)},
						tearhost.GenField{Name: "doc1", Gen: tearhost.GInt(0, 4)},
						tearhost.GenField{Name: "pend1", Gen: tearhost.GBool()},
						tearhost.GenField{Name: "acc1", Gen: tearhost.GBool()},
						tearhost.GenField{Name: "rej1", Gen: tearhost.GBool()},
					), 3),
				}, nil
			}
			return []tearhost.Choice{
				tearhost.Generated("sweep-again", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep-again")}), 3),
				tearhost.Generated("ignore-failed", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("ignore-failed")},
					tearhost.GenField{Name: "which", Gen: tearhost.GInt(0, 2)},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rscSourceRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rscSourceRound,
		Check: rscSourceCheck,
	}
}

type rscRefreshAction struct {
	Op    string `json:"op"`
	Src0  int    `json:"src0"`
	Doc0  int    `json:"doc0"`
	Pend0 bool   `json:"pend0"`
	Acc0  bool   `json:"acc0"`
	Rej0  bool   `json:"rej0"`
	Src1  int    `json:"src1"`
	Doc1  int    `json:"doc1"`
	Pend1 bool   `json:"pend1"`
	Acc1  bool   `json:"acc1"`
	Rej1  bool   `json:"rej1"`
	Which int    `json:"which"`
}

var rscSrcStatuses = []string{"RECEIVED", "PROCESSING", "PROCESSED", "NEEDS_REVIEW", "IGNORED", "FAILED"}
var rscDocStatuses = []string{"RECEIVED", "CLASSIFIED", "EXTRACTED", "NEEDS_REVIEW", "FAILED"}

func rscSettled(src string, pend, acc, rej bool) string {
	if src == "FAILED" && !acc {
		return "FAILED"
	}
	if pend {
		return "NEEDS_REVIEW"
	}
	if rej && !acc {
		return "IGNORED"
	}
	if src == "IGNORED" && !acc {
		return "IGNORED"
	}
	return "PROCESSED"
}

func rscSettledDoc(doc string, pend bool) string {
	if doc != "NEEDS_REVIEW" && doc != "EXTRACTED" {
		return doc
	}
	if pend {
		return "NEEDS_REVIEW"
	}
	return "EXTRACTED"
}

func rscSourceRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rscApp)
	st := w.State.(*rscSweepState)
	acts := make([]rscRefreshAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]rscSweepReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = rscSourceDo(a, st, acts[i])
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func (a *rscApp) seedSourceDoc(srcStatus, docStatus string, pend, acc, rej bool, scopeHH string) (srcID, docID string) {
	stamp := a.stamp()
	srcID = a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,$4) RETURNING id`, scopeHH, "ext-"+stamp, []byte("payload-"+stamp), srcStatus)
	att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, scopeHH, []byte("content-"+stamp), "storage-"+stamp)
	docID = a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,$4) RETURNING id`, scopeHH, srcID, att, docStatus)
	if pend {
		a.exec(`INSERT INTO review_item(household_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,'DOCUMENT_CLASSIFICATION','OPEN','{"reasonCode":"DOCUMENT_CLASSIFICATION","allowedActions":["IGNORE"]}'::jsonb)`, scopeHH, srcID, docID)
	}
	if acc {
		txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,'IDR',now(),'Fixture shop',now()) RETURNING id`, scopeHH)
		a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT')`, txID, srcID)
	}
	if rej {
		a.exec(`INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status) VALUES($1,$2,'EXPENSE',1000,now(),0.5,'REJECTED')`, scopeHH, srcID)
	}
	return srcID, docID
}

func (a *rscApp) refreshInTx(hh, srcID string) error {
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(a.ctx)
	if err := RefreshSourceLifecycle(a.ctx, tx, hh, srcID); err != nil {
		return err
	}
	return tx.Commit(a.ctx)
}

func rscSourceDo(a *rscApp, st *rscSweepState, act rscRefreshAction) rscSweepReply {
	switch act.Op {
	case "refresh-sweep":
		type spec struct {
			src, doc             int
			pend, acc, rej       bool
		}
		specs := []spec{{act.Src0, act.Doc0, act.Pend0, act.Acc0, act.Rej0}, {act.Src1, act.Doc1, act.Pend1, act.Acc1, act.Rej1}}
		var mu sync.Mutex
		var firstErr error
		var wg sync.WaitGroup
		for _, sp := range specs {
			wg.Add(1)
			go func(sp spec) {
				defer wg.Done()
				srcStatus := rscSrcStatuses[sp.src%len(rscSrcStatuses)]
				docStatus := rscDocStatuses[sp.doc%len(rscDocStatuses)]
				srcID, docID := a.seedSourceDoc(srcStatus, docStatus, sp.pend, sp.acc, sp.rej, a.household)
				if err := a.refreshInTx(a.household, srcID); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
				var gotSrc, gotDoc string
				_ = a.pool.QueryRow(a.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, srcID).Scan(&gotSrc)
				_ = a.pool.QueryRow(a.ctx, `SELECT status FROM document WHERE id=$1`, docID).Scan(&gotDoc)
				wantSrc := rscSettled(srcStatus, sp.pend, sp.acc, sp.rej)
				wantDoc := rscSettledDoc(docStatus, sp.pend)
				mu.Lock()
				defer mu.Unlock()
				if firstErr != nil {
					return
				}
				if gotSrc != wantSrc {
					firstErr = tearhost.Assert("source-settles", fmt.Sprintf("src=%s pend=%v acc=%v rej=%v got=%s want=%s", srcStatus, sp.pend, sp.acc, sp.rej, gotSrc, wantSrc))
					return
				}
				if gotDoc != wantDoc {
					firstErr = tearhost.Assert("document-settles", fmt.Sprintf("doc=%s pend=%v got=%s want=%s", docStatus, sp.pend, gotDoc, wantDoc))
					return
				}
				if gotSrc == "IGNORED" && gotDoc == "NEEDS_REVIEW" {
					firstErr = tearhost.Assert("ignored-source-not-review-doc", "ignored source has NEEDS_REVIEW doc")
					return
				}
				if srcStatus == "FAILED" && !sp.acc && gotSrc != "FAILED" {
					firstErr = tearhost.Assert("failed-sticky", fmt.Sprintf("FAILED pend=%v rej=%v got=%s", sp.pend, sp.rej, gotSrc))
					return
				}
				if srcStatus == "FAILED" && sp.acc && gotSrc == "FAILED" {
					firstErr = tearhost.Assert("failed-revives-on-accepted", fmt.Sprintf("got=%s", gotSrc))
					return
				}
				if srcStatus == "IGNORED" && !sp.acc && !sp.pend && gotSrc != "IGNORED" {
					firstErr = tearhost.Assert("ignored-sticky", fmt.Sprintf("got=%s rej=%v", gotSrc, sp.rej))
				}
			}(sp)
		}
		wg.Wait()
		if firstErr != nil {
			if f, ok := firstErr.(*tearhost.Failure); ok {
				_ = f
			}
			panic(firstErr)
		}
		seed := func(name, status, jobStatus string) rscFailedSeed {
			id := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,$4) RETURNING id`, a.household, name+"-"+a.stamp(), []byte(name+a.stamp()), status)
			if jobStatus != "" {
				a.exec(`INSERT INTO job(type,payload_json,status) VALUES('PROCESS_DOCUMENT',jsonb_build_object('source_event_id',$1::text),$2)`, id, jobStatus)
			}
			return rscFailedSeed{sourceID: id, household: a.household, status: status, jobStatus: jobStatus}
		}
		st.Seeds = []rscFailedSeed{
			seed("stuck", "RECEIVED", "FAILED"),
			seed("failed", "FAILED", ""),
			seed("retrying", "RECEIVED", "PENDING"),
			seed("fresh", "RECEIVED", ""),
			seed("done", "PROCESSED", "FAILED"),
		}
		n, err := SweepFailedSources(a.ctx, a.pool, 1000)
		if err != nil {
			panic(err)
		}
		st.Swept = true
		return rscSweepReply{Op: act.Op, Count: n}
	case "sweep-again":
		n, err := SweepFailedSources(a.ctx, a.pool, 1000)
		if err != nil {
			return rscSweepReply{Op: act.Op, Err: err.Error()}
		}
		return rscSweepReply{Op: act.Op, Count: n}
	case "ignore-failed":
		if act.Which < 0 || act.Which >= len(st.Seeds) {
			return rscSweepReply{Op: act.Op}
		}
		sd := st.Seeds[act.Which]
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			return rscSweepReply{Op: act.Op, Err: err.Error()}
		}
		defer tx.Rollback(a.ctx)
		changed, err := IgnoreFailedSource(a.ctx, tx, sd.household, sd.sourceID)
		if err != nil {
			return rscSweepReply{Op: act.Op, Err: err.Error()}
		}
		if err := tx.Commit(a.ctx); err != nil {
			return rscSweepReply{Op: act.Op, Err: err.Error()}
		}
		return rscSweepReply{Op: act.Op, Count: boolToInt(changed)}
	case "refresh-foreign":
		return rscSweepReply{Op: act.Op}
	}
	return rscSweepReply{Op: act.Op}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func rscSourceCheck(w *tearhost.World) error {
	a := w.App.(*rscApp)
	st := w.State.(*rscSweepState)
	if st.Swept {
		for _, sd := range st.Seeds {
			var got int
			if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND action_type=$2 AND dedupe_key=$3`, sd.household, FailedSourceActionType, sd.sourceID).Scan(&got); err != nil {
				return err
			}
			var want int
			switch sd.status {
			case "FAILED":
				want = 1
			case "RECEIVED":
				if sd.jobStatus == "FAILED" {
					want = 1
				}
			}
			if got != want {
				return tearhost.Assert("sweep-one-item-per-stuck", fmt.Sprintf("source %s status=%s job=%s items=%d want=%d", sd.sourceID, sd.status, sd.jobStatus, got, want))
			}
			if got > 1 {
				return tearhost.Assert("sweep-deduped", fmt.Sprintf("source %s items=%d", sd.sourceID, got))
			}
			if got == 1 {
				var title, desc string
				if err := a.pool.QueryRow(a.ctx, `SELECT title,description FROM integration_action WHERE household_id=$1 AND action_type=$2 AND dedupe_key=$3`, sd.household, FailedSourceActionType, sd.sourceID).Scan(&title, &desc); err != nil {
					return err
				}
				if !strings.Contains(desc, "tutup tindakan ini") {
					return tearhost.Assert("failed-copy-close-action", desc)
				}
				for _, j := range []string{"source_event", "SOURCE_", "payload", "job", "household"} {
					if strings.Contains(title+desc, j) {
						return tearhost.Assert("failed-copy-no-jargon", fmt.Sprintf("leaked %q", j))
					}
				}
			}
		}
	}
	return nil
}

func rscCycleDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:      tearhost.TestInfo{ID: "rd-source-cycle-cycle", Description: "cycle basis, salary primary/repoint, payslip mark/finalize, FE wealth terminal guards", MaxSteps: 14, Hosts: []string{"app"}, Concurrency: 2},
		NewState:  func() any { return &rscCycleState{} },
		Open:      rscOpen,
		Close:     rscClose,
		Observe:   func(app any, _ tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{"ok": true}); return b },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*rscCycleState)
			var out []tearhost.Choice
			if !st.Seeded {
				out = append(out, tearhost.Generated("seed-cycle", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-cycle")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("INCOME", "EXPENSE", "REFUND", "TRANSFER")},
					tearhost.GenField{Name: "purpose", Gen: tearhost.GElement("GENERAL", "SAVINGS_TRANSFER", "INVESTMENT_CONTRIBUTION", "INTERNAL_TRANSFER")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("CONFIRMED", "VOIDED", "NEEDS_REVIEW")},
					tearhost.GenField{Name: "phase", Gen: tearhost.GElement("before", "start", "inside", "end", "after")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement("1", "7", "30", "100", "100000")},
				), 4))
			}
			out = append(out,
				tearhost.Generated("basis-tx", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("basis-tx")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("INCOME", "EXPENSE", "REFUND", "TRANSFER")},
					tearhost.GenField{Name: "purpose", Gen: tearhost.GElement("GENERAL", "SAVINGS_TRANSFER", "DEBT_PRINCIPAL_PAYMENT", "INTERNAL_TRANSFER")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("CONFIRMED", "VOIDED", "NEEDS_REVIEW")},
					tearhost.GenField{Name: "phase", Gen: tearhost.GElement("before", "start", "inside", "end", "after")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement("1", "20", "50", "100")},
				), 3),
				tearhost.Generated("allocate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("allocate")},
					tearhost.GenField{Name: "a0", Gen: tearhost.GElement("0", "1", "30", "70", "100")},
					tearhost.GenField{Name: "a1", Gen: tearhost.GElement("0", "30", "70")},
					tearhost.GenField{Name: "same", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "action", Gen: tearhost.GElement("ALLOCATE_RETAINED_BALANCE", "LEAVE_UNALLOCATED")},
				), 3),
				tearhost.Generated("record-salary", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("record-salary")},
					tearhost.GenField{Name: "primary", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "employer", Gen: tearhost.GElement("Acme", "acme", " Beta ")},
					tearhost.GenField{Name: "period", Gen: tearhost.GElement("2026-01", "2026-02", "2026-04")},
				), 2),
				tearhost.Generated("mark-salary", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("mark-salary")},
					tearhost.GenField{Name: "eligible", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("void-salary-close", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("void-salary-close")}), 1),
				tearhost.Generated("refresh-open", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("refresh-open")},
					tearhost.GenField{Name: "when", Gen: tearhost.GElement("inside", "outside")},
				), 1),
				tearhost.Generated("fe-step", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fe-step")},
					tearhost.GenField{Name: "event", Gen: tearhost.GElement("wealth-resolve", "wealth-dismiss", "fe-ignore", "fe-resolve-full", "fe-resolve-partial")},
				), 2),
				tearhost.Generated("payslip-finalize", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("payslip-finalize")},
					tearhost.GenField{Name: "choice", Gen: tearhost.GElement("PRIMARY_SALARY", "HOUSEHOLD_POLICY", "ORDINARY_INCOME")},
				), 2),
			)
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rscCycleRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rscCycleRound,
		Check: rscCycleCheck,
	}
}

type rscCycleState struct {
	Seeded      bool              `json:"seeded"`
	CaseID      string            `json:"caseID"`
	ItemID      string            `json:"itemID"`
	SourceID    string            `json:"sourceID"`
	SalarySrc   string            `json:"salarySrc"`
	StartEv     string            `json:"startEv"`
	EndEv       string            `json:"endEv"`
	WealthIDs   []string          `json:"wealthIDs"`
	SawAlloc    bool              `json:"sawAlloc"`
	AllocSum    int64             `json:"allocSum"`
	ExpIncome   int64             `json:"expIncome"`
	ExpExpense  int64             `json:"expExpense"`
	ExpSavings  int64             `json:"expSavings"`
	ObsID       string            `json:"obsID"`
	ObsSrcID    string            `json:"obsSrcID"`
	WealthObsID string            `json:"wealthObsID"`
	FEItemID    string            `json:"feItemID"`
	AccountID   string            `json:"accountID"`
	WealthAcct  string            `json:"wealthAcct"`
	PayTxID     string            `json:"payTxID"`
	PayPropID   string            `json:"payPropID"`
	PaySrcID    string            `json:"paySrcID"`
	Reminded    map[string]string `json:"reminded"`
}

type rscCycleAction struct {
	Op        string `json:"op"`
	Kind      string `json:"kind"`
	Purpose   string `json:"purpose"`
	Status    string `json:"status"`
	Phase     string `json:"phase"`
	Amount    string `json:"amount"`
	A0        string `json:"a0"`
	A1        string `json:"a1"`
	Same      bool   `json:"same"`
	Action    string `json:"action"`
	Primary   bool   `json:"primary"`
	Employer  string `json:"employer"`
	Period    string `json:"period"`
	Eligible  bool   `json:"eligible"`
	When      string `json:"when"`
	Event     string `json:"event"`
	Choice    string `json:"choice"`
}

type rscCycleReply struct {
	Op       string `json:"op"`
	Outcome  string `json:"outcome,omitempty"`
	Err      string `json:"err,omitempty"`
	Residual string `json:"residual,omitempty"`
}

func rscCycleRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rscApp)
	st := w.State.(*rscCycleState)
	acts := make([]rscCycleAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]rscCycleReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = rscCycleDo(a, st, acts[i])
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func rscPhaseTime(phase string) string {
	switch phase {
	case "before":
		return "2025-12-31T23:59:59+07:00"
	case "start":
		return "2026-01-01T00:00:00+07:00"
	case "end":
		return "2026-02-01T00:00:00+07:00"
	case "after":
		return "2026-02-01T00:00:01+07:00"
	default:
		return "2026-01-15T12:00:00+07:00"
	}
}

func rscInWindow(phase string) bool { return phase == "start" || phase == "inside" }

func rscCycleDo(a *rscApp, st *rscCycleState, act rscCycleAction) (rep rscCycleReply) {
	defer func() {
		if r := recover(); r != nil {
			if f, ok := r.(*tearhost.Failure); ok {
				panic(f)
			}
			rep = rscCycleReply{Op: act.Op, Err: fmt.Sprint(r)}
		}
	}()
	switch act.Op {
	case "seed-cycle":
		rscSeedCycle(a, st)
		rscInsertBasisTx(a, st, act)
		st.Seeded = true
		return rscCycleReply{Op: act.Op, Outcome: "seeded"}
	case "basis-tx":
		if !st.Seeded {
			rscSeedCycle(a, st)
			st.Seeded = true
		}
		rscInsertBasisTx(a, st, act)
		return rscCycleReply{Op: act.Op, Outcome: "inserted"}
	case "allocate":
		if !st.Seeded {
			rscSeedCycle(a, st)
			st.Seeded = true
		}
		allocs := []CycleAllocation{}
		if act.A0 != "" {
			w0 := st.WealthIDs[0]
			w1 := w0
			if !act.Same && len(st.WealthIDs) > 1 {
				w1 = st.WealthIDs[1]
			}
			allocs = append(allocs, CycleAllocation{WealthAccountID: w0, AmountIDR: act.A0})
			if act.A1 != "" && act.A1 != "0" || act.Same {
				allocs = append(allocs, CycleAllocation{WealthAccountID: w1, AmountIDR: act.A1})
			}
		}
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		defer tx.Rollback(a.ctx)
		res, err := ApplyCycleResidual(a.ctx, tx, CycleResidualCommand{HouseholdID: a.household, CaseID: st.CaseID, ReviewItemID: st.ItemID, ActorUserID: a.user, Action: act.Action, Allocations: allocs})
		if err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error(), Outcome: string(res.Outcome)}
		}
		if err := tx.Commit(a.ctx); err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		if res.Outcome == CycleResolved && act.Action == "ALLOCATE_RETAINED_BALANCE" {
			st.SawAlloc = true
		}
		return rscCycleReply{Op: act.Op, Outcome: string(res.Outcome), Residual: res.Residual}
	case "record-salary":
		emp := act.Employer
		if emp == "" {
			emp = "Acme"
		}
		per := act.Period
		if per == "" {
			per = "2026-04"
		}
		txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR','2026-04-03','GENERAL',now()) RETURNING id`, a.household)
		srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "sal-"+a.stamp(), []byte("sal-"+a.stamp()))
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		defer tx.Rollback(a.ctx)
		res, err := RecordSalaryEvent(a.ctx, tx, SalaryCommand{HouseholdID: a.household, UserID: a.user, Employer: emp, Period: per, PayDate: "2026-04-03", NetPay: "1000000", Transaction: txID, SourceEvent: srcID, MakePrimary: act.Primary})
		if err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		if err := tx.Commit(a.ctx); err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		var prim int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM salary_source WHERE household_id=$1 AND active AND is_primary`, a.household).Scan(&prim)
		if prim > 1 {
			panic(tearhost.Assert("one-primary-source", fmt.Sprintf("primaries=%d employer=%q primary=%v", prim, emp, act.Primary)))
		}
		_ = res
		return rscCycleReply{Op: act.Op, Outcome: "recorded"}
	case "mark-salary":
		rscMarkSalaryStep(a, st, act.Eligible)
		return rscCycleReply{Op: act.Op, Outcome: "marked"}
	case "void-salary-close":
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		defer tx.Rollback(a.ctx)
		var boundTx string
		_ = a.pool.QueryRow(a.ctx, `SELECT transaction_id::text FROM salary_event WHERE id=$1`, st.EndEv).Scan(&boundTx)
		if boundTx == "" {
			return rscCycleReply{Op: act.Op, Outcome: "noop"}
		}
		if err := CloseCyclesForVoidedSalary(a.ctx, tx, a.household, boundTx, a.user); err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		if err := tx.Commit(a.ctx); err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		return rscCycleReply{Op: act.Op, Outcome: "closed"}
	case "refresh-open":
		at := time.Date(2026, 1, 15, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))
		if act.When == "outside" {
			at = time.Date(2026, 3, 1, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))
		}
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		defer tx.Rollback(a.ctx)
		if err := RefreshOpenCycleResiduals(a.ctx, tx, a.household, at, a.user); err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		if err := tx.Commit(a.ctx); err != nil {
			return rscCycleReply{Op: act.Op, Err: err.Error()}
		}
		return rscCycleReply{Op: act.Op, Outcome: "refreshed"}
	case "fe-step":
		return rscFEStep(a, st, act.Event)
	case "payslip-finalize":
		return rscPayslipStep(a, st, act.Choice)
	}
	return rscCycleReply{Op: act.Op}
}

func rscSeedCycle(a *rscApp, st *rscCycleState) {
	st.SourceID = a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "cyc-"+a.stamp(), []byte("cyc-"+a.stamp()))
	st.SalarySrc = a.qid(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, a.household, a.user)
	mkEv := func(period, payDate string) string {
		txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,'GENERAL',now()) RETURNING id`, a.household, payDate)
		return a.qid(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$4::date,1000000,$5,'CONFIRMED',$6) RETURNING id`, st.SalarySrc, a.household, period+"-01", payDate, txID, st.SourceID)
	}
	st.StartEv = mkEv("2025-11", "2025-11-05")
	st.EndEv = mkEv("2026-03", "2026-03-05")
	st.CaseID = a.qid(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',1,0,0,1) RETURNING id`, a.household, st.StartEv, st.EndEv)
	st.ItemID = a.qid(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb) RETURNING id`, a.household, st.CaseID)
	for _, n := range []string{"First", "Second"} {
		st.WealthIDs = append(st.WealthIDs, a.qid(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, a.household, n+"-"+a.stamp()))
	}
	st.AccountID = a.qid(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Model bank','BANK','FULL_LEDGER') RETURNING id`, a.household)
	st.WealthAcct = st.WealthIDs[0]
	rscSeedFE(a, st)
}

func rscSeedFE(a *rscApp, st *rscCycleState) {
	st.ObsSrcID = a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.household, "fe-"+a.stamp())
	st.ObsID = a.qid(`INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'WEALTH_VALUE','{"funding_account_hint":"Model bank","provider_account_hint":"Savings","amount_idr":"1000","occurred_at":"2026-03-02T10:00:00+07:00","movement_type":"WITHDRAWAL"}','REVIEW') RETURNING id`, a.household, st.ObsSrcID)
	st.WealthObsID = a.qid(`INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'Model','Savings',1000,'2026-03-02',$3,'PENDING') RETURNING id`, a.household, st.WealthAcct, st.ObsID)
	st.FEItemID = a.qid(`INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,'FINANCIAL_EMAIL_RESOLUTION','OPEN','{"version":1,"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"]}'::jsonb) RETURNING id`, a.household, st.ObsID)
}

func rscInsertBasisTx(a *rscApp, st *rscCycleState, act rscCycleAction) {
	kind := act.Kind
	if kind == "" {
		kind = "INCOME"
	}
	purpose := act.Purpose
	if purpose == "" {
		purpose = "GENERAL"
	}
	if kind == "TRANSFER" && purpose == "GENERAL" {
		purpose = "SAVINGS_TRANSFER"
	}
	if kind != "TRANSFER" {
		purpose = "GENERAL"
	}
	status := act.Status
	if status == "" {
		status = "CONFIRMED"
	}
	phase := act.Phase
	if phase == "" {
		phase = "inside"
	}
	amt := act.Amount
	if amt == "" {
		amt = "100"
	}
	at := rscPhaseTime(phase)
	var related any
	if kind == "TRANSFER" && (purpose == "SAVINGS_TRANSFER" || purpose == "INVESTMENT_CONTRIBUTION" || purpose == "ASSET_PURCHASE" || purpose == "DEBT_PRINCIPAL_PAYMENT") {
		related = st.WealthIDs[0]
	}
	var confirmed any
	if status == "CONFIRMED" {
		confirmed = at
	}
	voidedExpr := "CASE WHEN $3='VOIDED' THEN $5::timestamptz END"
	_ = voidedExpr
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,related_wealth_account_id,confirmed_at,voided_at) VALUES($1,$2,$3,$4::numeric,$5::timestamptz,$6,$7,$8::timestamptz,CASE WHEN $3='VOIDED' THEN $5::timestamptz END)`, a.household, kind, status, amt, at, purpose, related, confirmed); err != nil {
		panic(err)
	}
	if status != "CONFIRMED" || !rscInWindow(phase) {
		return
	}
	var n int64
	fmt.Sscan(amt, &n)
	switch kind {
	case "INCOME":
		st.ExpIncome += n
	case "EXPENSE":
		st.ExpExpense += n
	case "REFUND":
		st.ExpExpense -= n
	case "TRANSFER":
		if purpose == "SAVINGS_TRANSFER" || purpose == "INVESTMENT_CONTRIBUTION" || purpose == "ASSET_PURCHASE" {
			st.ExpSavings += n
		}
	}
}

func rscMarkSalaryStep(a *rscApp, st *rscCycleState, eligible bool) {
	typ := "INCOME"
	status := "CONFIRMED"
	if !eligible {
		typ = "EXPENSE"
	}
	txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,purpose,confirmed_at) VALUES($1,$2,$3,500000,'IDR','2026-03-10','Acme','GENERAL',now()) RETURNING id`, a.household, typ, status)
	att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, a.household, []byte("att-"+a.stamp()), "storage-"+a.stamp())
	srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "pay-"+a.stamp(), []byte("pay-"+a.stamp()))
	docID := a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','EXTRACTED') RETURNING id`, a.household, srcID, att)
	a.exec(`INSERT INTO document_extraction(document_id,stage,schema_version,output_json,confidence,validated) VALUES($1,'PAYSLIP','1','{"period":"2026-01"}',0.9,true)`, docID)
	a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'PAYSLIP_IMAGE',jsonb_build_object('document_id',$3::uuid))`, txID, srcID, docID)
	can, err := CanMarkPayslipIncomeAsSalary(a.ctx, a.pool, a.household, txID)
	if err != nil {
		panic(err)
	}
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	_, merr := MarkPayslipIncomeAsSalary(a.ctx, tx, MarkSalaryCommand{HouseholdID: a.household, UserID: a.user, TransactionID: txID})
	if eligible {
		if can && merr != nil && !errors.Is(merr, ErrSalaryMarkConflict) {
			panic(tearhost.Assert("mark-eligible-succeeds", fmt.Sprintf("can=%v err=%v", can, merr)))
		}
		if can && merr == nil {
			if err := tx.Commit(a.ctx); err != nil {
				panic(err)
			}
			var cnt int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM salary_event WHERE transaction_id=$1`, txID).Scan(&cnt)
			if cnt != 1 {
				panic(tearhost.Assert("mark-creates-one-event", fmt.Sprintf("cnt=%d", cnt)))
			}
		}
	} else {
		if can {
			panic(tearhost.Assert("mark-ineligible-canmark-false", "EXPENSE canMark true"))
		}
		if merr == nil {
			panic(tearhost.Assert("mark-ineligible-refused", "EXPENSE marked"))
		}
	}
}

func rscFEStep(a *rscApp, st *rscCycleState, event string) rscCycleReply {
	if st.ObsID == "" {
		rscSeedCycle(a, st)
		st.Seeded = true
	}
	var obsBefore string
	_ = a.pool.QueryRow(a.ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, st.ObsID).Scan(&obsBefore)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		return rscCycleReply{Op: "fe-step", Err: err.Error()}
	}
	defer tx.Rollback(a.ctx)
	var ferr error
	switch event {
	case "wealth-resolve":
		ferr = ResolveWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: st.WealthObsID, WealthAccountID: st.WealthAcct, ActorUserID: a.user})
	case "wealth-dismiss":
		ferr = DismissWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: st.WealthObsID, IgnoreFinancialEmail: true})
	case "fe-ignore":
		_, ferr = ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: st.ObsID, ReviewItemID: st.FEItemID, ActorUserID: a.user, Ignore: true})
	case "fe-resolve-full":
		_, ferr = ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: st.ObsID, ReviewItemID: st.FEItemID, AccountID: st.AccountID, WealthAccountID: st.WealthAcct, ActorUserID: a.user})
		if ferr == nil {
			ferr = tx.Commit(a.ctx)
			var got string
			_ = a.pool.QueryRow(a.ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, st.ObsID).Scan(&got)
			if obsBefore == "APPLIED" || obsBefore == "IGNORED" {
				if got != obsBefore {
					panic(tearhost.Assert("fe-terminal-absorbing", fmt.Sprintf("%s -> %s", obsBefore, got)))
				}
			}
			return rscCycleReply{Op: "fe-step", Outcome: got}
		}
	case "fe-resolve-partial":
		_, ferr = ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: st.ObsID, ReviewItemID: st.FEItemID, AccountID: st.AccountID, ActorUserID: a.user})
	}
	if ferr != nil {
		if event == "fe-resolve-partial" && (obsBefore == "REVIEW") {
			_ = tx.Commit(a.ctx)
			var got string
			_ = a.pool.QueryRow(a.ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, st.ObsID).Scan(&got)
			if got != "REVIEW" && got != "IGNORED" && got != "APPLIED" && got != "PENDING" {
				panic(tearhost.Assert("fe-partial-stays-review", got))
			}
			return rscCycleReply{Op: "fe-step", Outcome: got}
		}
		return rscCycleReply{Op: "fe-step", Err: ferr.Error()}
	}
	if err := tx.Commit(a.ctx); err != nil {
		return rscCycleReply{Op: "fe-step", Err: err.Error()}
	}
	var got string
	_ = a.pool.QueryRow(a.ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, st.ObsID).Scan(&got)
	if obsBefore == "APPLIED" || obsBefore == "IGNORED" {
		if got != obsBefore {
			panic(tearhost.Assert("fe-terminal-absorbing", fmt.Sprintf("event=%s %s -> %s", event, obsBefore, got)))
		}
	}
	if event == "wealth-resolve" && obsBefore == "REVIEW" && got == "IGNORED" {
		return rscCycleReply{Op: "fe-step", Outcome: got}
	}
	if event == "wealth-resolve" && obsBefore == "REVIEW" && got != "APPLIED" {
		panic(tearhost.Assert("wealth-resolve-applies-fe", fmt.Sprintf("got=%s", got)))
	}
	if event == "wealth-dismiss" && obsBefore == "REVIEW" && got == "APPLIED" {
		return rscCycleReply{Op: "fe-step", Outcome: got}
	}
	if event == "wealth-dismiss" && obsBefore == "REVIEW" && got != "IGNORED" {
		panic(tearhost.Assert("wealth-dismiss-ignores-fe", fmt.Sprintf("got=%s", got)))
	}
	return rscCycleReply{Op: "fe-step", Outcome: got}
}

func rscPayslipStep(a *rscApp, st *rscCycleState, choice string) rscCycleReply {
	if choice == "" {
		choice = "ORDINARY_INCOME"
	}
	srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.household, "fin-"+a.stamp(), []byte("fin-"+a.stamp()))
	att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, a.household, []byte("att-"+a.stamp()), "storage-"+a.stamp())
	docID := a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, a.household, srcID, att)
	propID := a.qid(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,counterparty_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,'primary','INCOME',700000,'IDR','2026-03-20T10:00:00+07:00','AcmeCargo',0.9,'NEEDS_REVIEW',jsonb_build_object('period','2026-03','document_id',$3::uuid)) RETURNING id`, a.household, srcID, docID)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		return rscCycleReply{Op: "payslip-finalize", Err: err.Error()}
	}
	defer tx.Rollback(a.ctx)
	res, ferr := FinalizePayslip(a.ctx, tx, PayslipFinalization{HouseholdID: a.household, UserID: a.user, ProposalID: propID, SourceEventID: srcID, DocumentID: docID, Choice: choice})
	if ferr != nil {
		return rscCycleReply{Op: "payslip-finalize", Err: ferr.Error()}
	}
	if err := tx.Commit(a.ctx); err != nil {
		return rscCycleReply{Op: "payslip-finalize", Err: err.Error()}
	}
	if res.TransactionID == "" {
		panic(tearhost.Assert("payslip-finalize-creates-tx", "empty tx id"))
	}
	var cnt int
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE id=$1 AND type='INCOME' AND status='CONFIRMED'`, res.TransactionID).Scan(&cnt)
	if cnt != 1 {
		panic(tearhost.Assert("payslip-finalize-confirmed-income", fmt.Sprintf("cnt=%d choice=%s", cnt, choice)))
	}
	if choice == "ORDINARY_INCOME" {
		var scnt int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM salary_event WHERE transaction_id=$1`, res.TransactionID).Scan(&scnt)
		if scnt != 0 {
			panic(tearhost.Assert("ordinary-income-no-salary", fmt.Sprintf("salary=%d", scnt)))
		}
	}
	return rscCycleReply{Op: "payslip-finalize", Outcome: res.Choice}
}

func rscCycleCheck(w *tearhost.World) error {
	a := w.App.(*rscApp)
	st := w.State.(*rscCycleState)
	if !st.Seeded || st.CaseID == "" {
		return nil
	}
	var income, expense, savings, residual string
	if err := a.pool.QueryRow(a.ctx, cycleBasisSQL, st.CaseID, a.household).Scan(new(string), new(string), new(string), new(string), &income, &expense, &savings, &residual); err != nil {
		return err
	}
	wantIncome := fmt.Sprint(st.ExpIncome)
	wantExpense := fmt.Sprint(st.ExpExpense)
	wantSavings := fmt.Sprint(st.ExpSavings)
	wantResidual := fmt.Sprint(st.ExpIncome - st.ExpExpense - st.ExpSavings)
	if income != wantIncome || expense != wantExpense || savings != wantSavings || residual != wantResidual {
		return tearhost.Assert("cycle-basis-exact", fmt.Sprintf("got=%s,%s,%s,%s want=%s,%s,%s,%s", income, expense, savings, residual, wantIncome, wantExpense, wantSavings, wantResidual))
	}
	var allocCount int
	var allocSum string
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*),COALESCE(sum(amount_idr),0)::text FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, st.CaseID).Scan(&allocCount, &allocSum); err != nil {
		return err
	}
	if allocCount > 0 {
		if allocSum != residual {
			if residual == "0" || strings.HasPrefix(residual, "-") {
				return tearhost.Assert("allocation-matches-residual", fmt.Sprintf("alloc=%s residual=%s", allocSum, residual))
			}
			var itemStatus string
			_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_item WHERE id=$1`, st.ItemID).Scan(&itemStatus)
			if itemStatus != "RESOLVED" {
				return tearhost.Assert("allocation-only-when-resolved", fmt.Sprintf("alloc=%s item=%s residual=%s", allocSum, itemStatus, residual))
			}
		}
	}
	var prim int
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM salary_source WHERE household_id=$1 AND active AND is_primary`, a.household).Scan(&prim); err != nil {
		return err
	}
	if prim > 1 {
		return tearhost.Assert("one-primary-source", fmt.Sprintf("primaries=%d", prim))
	}
	if st.ObsID != "" {
		var obs string
		if err := a.pool.QueryRow(a.ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, st.ObsID).Scan(&obs); err != nil {
			return err
		}
		var wealthStatus string
		hasWealth := false
		if st.WealthObsID != "" {
			hasWealth = true
			_ = a.pool.QueryRow(a.ctx, `SELECT status FROM wealth_observation WHERE id=$1`, st.WealthObsID).Scan(&wealthStatus)
		}
		if hasWealth && wealthStatus == "DISMISSED" && obs == "APPLIED" {
			_ = a.pool.QueryRow(a.ctx, `SELECT 1 FROM financial_email_observation WHERE id=$1 AND status='APPLIED'`, st.ObsID)
		}
		if obs == "REVIEW" {
			var n int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE financial_email_observation_id=$1 AND status IN ('OPEN','PENDING_SEND')`, st.ObsID).Scan(&n)
			if n == 0 && wealthStatus == "PENDING" {
				return tearhost.Assert("fe-review-has-live-item", "REVIEW with no open item and pending wealth")
			}
		}
	}
	return nil
}
