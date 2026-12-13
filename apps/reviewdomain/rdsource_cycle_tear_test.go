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
func (a *rscApp) query(sql string, args ...any) string {
	var v string
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&v); err != nil {
		panic(err)
	}
	return v
}
func (a *rscApp) count(sql string, args ...any) int {
	var v int
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&v); err != nil {
		panic(err)
	}
	return v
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
func init() { RegisterTear(rscSourceDef(), rscCycleDef()) }

type rscFailedSeed struct {
	SourceID  string `json:"sourceID"`
	Status    string `json:"status"`
	JobStatus string `json:"jobStatus"`
}
type rscSweepState struct {
	Seeds []rscFailedSeed `json:"seeds"`
	Swept bool            `json:"swept"`
}
type rscSrcAction struct {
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
	Kind  string `json:"kind"`
}
type rscSrcReply struct {
	Op    string `json:"op"`
	Count int    `json:"count"`
	Err   string `json:"err,omitempty"`
}

func rscSourceDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "rd-source-cycle-source", Description: "source lifecycle laws, tx lifecycle, album fanout, failed sweep", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &rscSweepState{} },
		Open:     rscOpen,
		Close:    rscClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*rscApp)
			n := a.count(`SELECT count(*) FROM source_event WHERE household_id=$1`, a.household)
			b, _ := json.Marshal(map[string]any{"sources": n})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*rscSweepState)
			var out []tearhost.Choice
			out = append(out, tearhost.Generated("refresh-facts", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("refresh-facts")},
				tearhost.GenField{Name: "src0", Gen: tearhost.GInt(0, 5)}, tearhost.GenField{Name: "doc0", Gen: tearhost.GInt(0, 4)},
				tearhost.GenField{Name: "pend0", Gen: tearhost.GBool()}, tearhost.GenField{Name: "acc0", Gen: tearhost.GBool()}, tearhost.GenField{Name: "rej0", Gen: tearhost.GBool()},
				tearhost.GenField{Name: "src1", Gen: tearhost.GInt(0, 5)}, tearhost.GenField{Name: "doc1", Gen: tearhost.GInt(0, 4)},
				tearhost.GenField{Name: "pend1", Gen: tearhost.GBool()}, tearhost.GenField{Name: "acc1", Gen: tearhost.GBool()}, tearhost.GenField{Name: "rej1", Gen: tearhost.GBool()},
			), 3))
			out = append(out, tearhost.Generated("refresh-mode", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("refresh-mode")},
				tearhost.GenField{Name: "kind", Gen: tearhost.GElement("foreign", "tx-active", "tx-inactive", "album", "mark-ignored", "concurrent-refresh")},
			), 2))
			if st.Swept {
				out = append(out,
					tearhost.Generated("sweep-again", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep-again")}), 2),
					tearhost.Generated("ignore-failed", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("ignore-failed")}, tearhost.GenField{Name: "which", Gen: tearhost.GInt(0, 5)},
					), 2))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rscSourceRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out[0], nil
		},
		Round: rscSourceRound,
		Check: rscSourceCheck,
	}
}

var rscSrcStatuses = []string{"RECEIVED", "PROCESSING", "PROCESSED", "NEEDS_REVIEW", "IGNORED", "FAILED"}
var rscDocStatuses = []string{"RECEIVED", "CLASSIFIED", "EXTRACTED", "NEEDS_REVIEW", "FAILED"}

func rscSourceRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rscApp)
	st := w.State.(*rscSweepState)
	acts := make([]rscSrcAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]rscSrcReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = rscSourceDo(a, st, acts[i], i == 0)
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func (a *rscApp) seedSourceDoc(srcStatus, docStatus string, pend, acc, rej bool, hh string) (string, string) {
	stamp := a.stamp()
	srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,$4) RETURNING id`, hh, "ext-"+stamp, []byte("payload-"+stamp), srcStatus)
	att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, hh, []byte("content-"+stamp), "storage-"+stamp)
	docID := a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,$4) RETURNING id`, hh, srcID, att, docStatus)
	if pend {
		a.exec(`INSERT INTO review_item(household_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,'DOCUMENT_CLASSIFICATION','OPEN','{"reasonCode":"DOCUMENT_CLASSIFICATION","allowedActions":["IGNORE"]}'::jsonb)`, hh, srcID, docID)
	}
	if acc {
		txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,'IDR',now(),'Fixture',now()) RETURNING id`, hh)
		a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT')`, txID, srcID)
	}
	if rej {
		a.exec(`INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status) VALUES($1,$2,'EXPENSE',1000,now(),0.5,'REJECTED')`, hh, srcID)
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

func rscAssertSettled(srcBefore, docBefore, gotSrc, gotDoc string, pend, acc bool) {
	if gotSrc != "NEEDS_REVIEW" && gotSrc != "PROCESSED" && gotSrc != "IGNORED" && gotSrc != "FAILED" {
		panic(tearhost.Assert("source-always-settled", fmt.Sprintf("before=%s pend=%v acc=%v got=%s", srcBefore, pend, acc, gotSrc)))
	}
	if pend && gotSrc != "NEEDS_REVIEW" && !(srcBefore == "FAILED" && !acc) {
		panic(tearhost.Assert("pending-needs-review", fmt.Sprintf("before=%s got=%s", srcBefore, gotSrc)))
	}
	if acc && (gotSrc == "FAILED" || gotSrc == "IGNORED") {
		panic(tearhost.Assert("accepted-never-failed-or-ignored", fmt.Sprintf("got=%s", gotSrc)))
	}
	if srcBefore == "FAILED" && !acc && gotSrc != "FAILED" {
		panic(tearhost.Assert("failed-sticky", fmt.Sprintf("got=%s", gotSrc)))
	}
	if srcBefore == "IGNORED" && !pend && !acc && gotSrc != "IGNORED" {
		panic(tearhost.Assert("ignored-sticky", fmt.Sprintf("got=%s", gotSrc)))
	}
	if (docBefore == "NEEDS_REVIEW" || docBefore == "EXTRACTED") && docBefore != "" {
		want := "EXTRACTED"
		if pend {
			want = "NEEDS_REVIEW"
		}
		if gotDoc != want {
			panic(tearhost.Assert("document-follows-pending", fmt.Sprintf("docBefore=%s pend=%v got=%s want=%s", docBefore, pend, gotDoc, want)))
		}
	}
	if gotSrc == "IGNORED" && gotDoc == "NEEDS_REVIEW" && (docBefore == "NEEDS_REVIEW" || docBefore == "EXTRACTED") {
		panic(tearhost.Assert("ignored-source-not-review-doc", "ignored with review doc"))
	}
}

func rscSourceDo(a *rscApp, st *rscSweepState, act rscSrcAction, first bool) rscSrcReply {
	switch act.Op {
	case "refresh-facts":
		type spec struct {
			src, doc       int
			pend, acc, rej bool
		}
		specs := []spec{{act.Src0, act.Doc0, act.Pend0, act.Acc0, act.Rej0}, {act.Src1, act.Doc1, act.Pend1, act.Acc1, act.Rej1}}
		var mu sync.Mutex
		var firstErr error
		var wg sync.WaitGroup
		for _, sp := range specs {
			wg.Add(1)
			go func(sp spec) {
				defer wg.Done()
				defer func() {
					if r := recover(); r != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = fmt.Errorf("%v", r)
							if f, ok := r.(*tearhost.Failure); ok {
								firstErr = f
							}
						}
						mu.Unlock()
					}
				}()
				srcStatus := rscSrcStatuses[sp.src%len(rscSrcStatuses)]
				docStatus := rscDocStatuses[sp.doc%len(rscDocStatuses)]
				srcID, docID := a.seedSourceDoc(srcStatus, docStatus, sp.pend, sp.acc, sp.rej, a.household)
				if err := a.refreshInTx(a.household, srcID); err != nil {
					panic(err)
				}
				gotSrc := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
				gotDoc := a.query(`SELECT status FROM document WHERE id=$1`, docID)
				rscAssertSettled(srcStatus, docStatus, gotSrc, gotDoc, sp.pend, sp.acc)
				if err := a.refreshInTx(a.household, srcID); err != nil {
					panic(err)
				}
				got2 := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
				gotDoc2 := a.query(`SELECT status FROM document WHERE id=$1`, docID)
				if got2 != gotSrc || gotDoc2 != gotDoc {
					panic(tearhost.Assert("refresh-idempotent", fmt.Sprintf("%s/%s -> %s/%s", gotSrc, gotDoc, got2, gotDoc2)))
				}
			}(sp)
		}
		wg.Wait()
		if firstErr != nil {
			panic(firstErr)
		}
		if first {
			a.mu.Lock()
			if !st.Swept {
				seed := func(name, status, jobStatus string) rscFailedSeed {
					id := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,$4) RETURNING id`, a.household, name+"-"+a.stamp(), []byte(name+a.stamp()), status)
					if jobStatus != "" {
						a.exec(`INSERT INTO job(type,payload_json,status) VALUES('PROCESS_DOCUMENT',jsonb_build_object('source_event_id',$1::text),$2)`, id, jobStatus)
					}
					return rscFailedSeed{SourceID: id, Status: status, JobStatus: jobStatus}
				}
				st.Seeds = []rscFailedSeed{
					seed("stuck", "RECEIVED", "FAILED"),
					seed("failed", "FAILED", ""),
					seed("retrying", "RECEIVED", "PENDING"),
					seed("fresh", "RECEIVED", ""),
					seed("done", "PROCESSED", "FAILED"),
					seed("proc", "PROCESSED", ""),
				}
				n, err := SweepFailedSources(a.ctx, a.pool, 1000)
				if err != nil {
					a.mu.Unlock()
					panic(err)
				}
				st.Swept = true
				a.mu.Unlock()
				return rscSrcReply{Op: act.Op, Count: n}
			}
			a.mu.Unlock()
		}
		return rscSrcReply{Op: act.Op}
	case "refresh-mode":
		rscRefreshMode(a, act.Kind)
		return rscSrcReply{Op: act.Op}
	case "sweep-again":
		n, err := SweepFailedSources(a.ctx, a.pool, 1000)
		if err != nil {
			return rscSrcReply{Op: act.Op, Err: err.Error()}
		}
		return rscSrcReply{Op: act.Op, Count: n}
	case "ignore-failed":
		a.mu.Lock()
		seeds := append([]rscFailedSeed(nil), st.Seeds...)
		a.mu.Unlock()
		if len(seeds) == 0 || act.Which < 0 || act.Which >= len(seeds) {
			return rscSrcReply{Op: act.Op}
		}
		sd := seeds[act.Which]
		wantChanged := sd.Status != "PROCESSED"
		kinds := []struct {
			hh     string
			action string
		}{{a.household, "same"}, {a.foreignHH, "foreign"}}
		for _, k := range kinds {
			tx, err := a.pool.Begin(a.ctx)
			if err != nil {
				return rscSrcReply{Op: act.Op, Err: err.Error()}
			}
			changed, err := IgnoreFailedSource(a.ctx, tx, k.hh, sd.SourceID)
			if err != nil {
				tx.Rollback(a.ctx)
				return rscSrcReply{Op: act.Op, Err: err.Error()}
			}
			if err := tx.Commit(a.ctx); err != nil {
				return rscSrcReply{Op: act.Op, Err: err.Error()}
			}
			want := wantChanged && k.action == "same"
			if changed && !want {
				panic(tearhost.Assert("ignore-failed-contract", fmt.Sprintf("seed=%s %s changed=%v want=%v", sd.Status, k.action, changed, want)))
			}
			if want {
				var cur string
				_ = a.pool.QueryRow(a.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, sd.SourceID).Scan(&cur)
				if cur != "IGNORED" {
					panic(tearhost.Assert("ignore-failed-contract", fmt.Sprintf("seed=%s cur=%s changed=%v", sd.Status, cur, changed)))
				}
			}
		}
		return rscSrcReply{Op: act.Op, Count: 1}
	}
	return rscSrcReply{Op: act.Op}
}

func rscRefreshMode(a *rscApp, kind string) {
	switch kind {
	case "foreign":
		srcID, _ := a.seedSourceDoc("NEEDS_REVIEW", "NEEDS_REVIEW", true, false, false, a.household)
		if err := a.refreshInTx(a.foreignHH, srcID); err != nil {
			panic(err)
		}
		if got := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID); got != "NEEDS_REVIEW" {
			panic(tearhost.Assert("foreign-refresh-isolated", fmt.Sprintf("got=%s", got)))
		}
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			panic(err)
		}
		defer tx.Rollback(a.ctx)
		if err := RefreshTransactionLifecycle(a.ctx, tx, a.foreignHH, "00000000-0000-0000-0000-000000000001"); err != nil {
			panic(err)
		}
		if err := tx.Commit(a.ctx); err != nil {
			panic(err)
		}
	case "tx-active", "tx-inactive":
		srcID, _ := a.seedSourceDoc("PROCESSING", "NEEDS_REVIEW", false, false, false, a.household)
		txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,'IDR',now(),now()) RETURNING id`, a.household)
		meta := "{}"
		if kind == "tx-inactive" {
			meta = `{"link_status":"SUPERSEDED"}`
		}
		a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',$3::jsonb)`, txID, srcID, meta)
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			panic(err)
		}
		defer tx.Rollback(a.ctx)
		if err := RefreshTransactionLifecycle(a.ctx, tx, a.household, txID); err != nil {
			panic(err)
		}
		if err := tx.Commit(a.ctx); err != nil {
			panic(err)
		}
		got := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
		if kind == "tx-active" {
			if got != "PROCESSED" {
				panic(tearhost.Assert("tx-lifecycle-refreshes-source", fmt.Sprintf("got=%s", got)))
			}
		} else {
			if got != "PROCESSING" {
				panic(tearhost.Assert("tx-lifecycle-skips-inactive-evidence", fmt.Sprintf("got=%s", got)))
			}
		}
	case "album":
		srcID, docID := a.seedSourceDoc("NEEDS_REVIEW", "NEEDS_REVIEW", false, false, false, a.household)
		stamp := a.stamp()
		sib := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.household, "ext-"+stamp, []byte("payload-"+stamp))
		att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, a.household, []byte("c-"+stamp), "s-"+stamp)
		a.exec(`INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) VALUES($1,$2,$3,1)`, docID, sib, att)
		a.exec(`INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'DOCUMENT_CLASSIFICATION','OPEN','{"reasonCode":"DOCUMENT_CLASSIFICATION","allowedActions":["IGNORE"]}'::jsonb)`, a.household, sib)
		if err := a.refreshInTx(a.household, srcID); err != nil {
			panic(err)
		}
		gotMain := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
		gotSib := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, sib)
		if gotMain != "NEEDS_REVIEW" || gotSib != "NEEDS_REVIEW" {
			panic(tearhost.Assert("album-fanout-settles-siblings", fmt.Sprintf("main=%s sib=%s", gotMain, gotSib)))
		}
	case "concurrent-refresh":
		n := int(rscCounter.Add(1))
		srcStatus := rscSrcStatuses[n%len(rscSrcStatuses)]
		docStatus := rscDocStatuses[n%len(rscDocStatuses)]
		pend := n%2 == 0
		acc := n%3 == 0
		srcID, docID := a.seedSourceDoc(srcStatus, docStatus, pend, acc, false, a.household)
		var wg2 sync.WaitGroup
		errs := make([]error, 2)
		for i := 0; i < 2; i++ {
			wg2.Add(1)
			go func(i int) {
				defer wg2.Done()
				errs[i] = a.refreshInTx(a.household, srcID)
			}(i)
		}
		wg2.Wait()
		for _, e := range errs {
			if e != nil {
				panic(e)
			}
		}
		gotSrc := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
		gotDoc := a.query(`SELECT status FROM document WHERE id=$1`, docID)
		rscAssertSettled(srcStatus, docStatus, gotSrc, gotDoc, pend, acc)
		if err := a.refreshInTx(a.household, srcID); err != nil {
			panic(err)
		}
		got2 := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
		gotDoc2 := a.query(`SELECT status FROM document WHERE id=$1`, docID)
		if got2 != gotSrc || gotDoc2 != gotDoc {
			panic(tearhost.Assert("refresh-idempotent", fmt.Sprintf("concurrent %s/%s -> %s/%s", gotSrc, gotDoc, got2, gotDoc2)))
		}
	case "mark-ignored":
		srcID, _ := a.seedSourceDoc("FAILED", "CLASSIFIED", false, true, false, a.household)
		tx, err := a.pool.Begin(a.ctx)
		if err != nil {
			panic(err)
		}
		defer tx.Rollback(a.ctx)
		if err := MarkSourceIgnored(a.ctx, tx, a.household, srcID); err != nil {
			panic(err)
		}
		if err := tx.Commit(a.ctx); err != nil {
			panic(err)
		}
		got := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
		if got != "PROCESSED" {
			panic(tearhost.Assert("mark-ignored-rederived-by-accepted", fmt.Sprintf("got=%s want PROCESSED", got)))
		}
		src2, _ := a.seedSourceDoc("FAILED", "CLASSIFIED", true, false, false, a.household)
		tx2, err := a.pool.Begin(a.ctx)
		if err != nil {
			panic(err)
		}
		defer tx2.Rollback(a.ctx)
		if err := MarkSourceIgnored(a.ctx, tx2, a.household, src2); err != nil {
			panic(err)
		}
		if err := tx2.Commit(a.ctx); err != nil {
			panic(err)
		}
		got2 := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, src2)
		if got2 != "NEEDS_REVIEW" {
			panic(tearhost.Assert("mark-ignored-rederived-by-pending", fmt.Sprintf("got=%s want NEEDS_REVIEW", got2)))
		}
	}
}

func rscSourceCheck(w *tearhost.World) error {
	a := w.App.(*rscApp)
	st := w.State.(*rscSweepState)
	a.mu.Lock()
	seeds := append([]rscFailedSeed(nil), st.Seeds...)
	swept := st.Swept
	a.mu.Unlock()
	if !swept {
		return nil
	}
	for _, sd := range seeds {
		got := a.count(`SELECT count(*) FROM integration_action WHERE household_id=$1 AND action_type=$2 AND dedupe_key=$3`, a.household, FailedSourceActionType, sd.SourceID)
		var want int
		if sd.Status == "FAILED" || (sd.Status == "RECEIVED" && sd.JobStatus == "FAILED") {
			want = 1
		}
		if got != want {
			return tearhost.Assert("sweep-one-item-per-stuck", fmt.Sprintf("source %s status=%s job=%s items=%d want=%d", sd.SourceID, sd.Status, sd.JobStatus, got, want))
		}
		if got == 1 {
			title := a.query(`SELECT title FROM integration_action WHERE household_id=$1 AND action_type=$2 AND dedupe_key=$3`, a.household, FailedSourceActionType, sd.SourceID)
			desc := a.query(`SELECT description FROM integration_action WHERE household_id=$1 AND action_type=$2 AND dedupe_key=$3`, a.household, FailedSourceActionType, sd.SourceID)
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
	return nil
}

type rscCycleState struct {
	Seeded          bool     `json:"seeded"`
	CaseID          string   `json:"caseID"`
	ItemID          string   `json:"itemID"`
	SourceID        string   `json:"sourceID"`
	SalarySrc       string   `json:"salarySrc"`
	StartEv         string   `json:"startEv"`
	EndEv           string   `json:"endEv"`
	WealthIDs       []string `json:"wealthIDs"`
	ExpIncome       int64    `json:"expIncome"`
	ExpExpense      int64    `json:"expExpense"`
	ExpSavings      int64    `json:"expSavings"`
	AccountID       string   `json:"accountID"`
	WealthAcct      string   `json:"wealthAcct"`
	AllocDone       bool     `json:"allocDone"`
	PayPropID       string   `json:"payPropID"`
	PaySrcID        string   `json:"paySrcID"`
	PayDocID        string   `json:"payDocID"`
	PayCanonTx      string   `json:"payCanonTx"`
	AllocResidual   string   `json:"allocResidual"`
	SharedFEBuilt   bool     `json:"sharedFEBuilt"`
	SharedObsID     string   `json:"sharedObsID"`
	SharedWealthID  string   `json:"sharedWealthID"`
	SharedItemID    string   `json:"sharedItemID"`
	SharedWinnerObs string   `json:"sharedWinnerObs"`
	WinAction       string   `json:"winAction"`
	WinRecorded     bool     `json:"winRecorded"`
}

type rscRoundFlags struct {
	soloAlloc   bool
	soloRecord  bool
	soloMutator bool
	soloShared  bool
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
	VoidFirst bool   `json:"voidFirst"`
	Period    string `json:"period"`
	Eligible  bool   `json:"eligible"`
	When      string `json:"when"`
	Event     string `json:"event"`
	Choice    string `json:"choice"`
	Shared    bool   `json:"shared"`
	FEObs     string `json:"feObs"`
	FEWealth  string `json:"feWealth"`
}

type rscCycleReply struct {
	Op       string `json:"op"`
	Outcome  string `json:"outcome,omitempty"`
	Err      string `json:"err,omitempty"`
	Residual string `json:"residual,omitempty"`
}

func rscCycleDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "rd-source-cycle-cycle", Description: "cycle basis/alloc, salary, payslip, FE wealth intents", MaxSteps: 16, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &rscCycleState{} },
		Open:     rscOpen,
		Close:    rscClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*rscApp)
			n := a.count(`SELECT count(*) FROM source_event WHERE household_id=$1`, a.household)
			b, _ := json.Marshal(map[string]any{"sources": n})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("basis-tx", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("basis-tx")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("INCOME", "EXPENSE", "REFUND", "TRANSFER")},
					tearhost.GenField{Name: "purpose", Gen: tearhost.GElement("GENERAL", "SAVINGS_TRANSFER", "DEBT_PRINCIPAL_PAYMENT", "INTERNAL_TRANSFER")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("CONFIRMED", "VOIDED", "NEEDS_REVIEW", "PENDING")},
					tearhost.GenField{Name: "phase", Gen: tearhost.GElement("before", "start", "inside", "end", "after")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement("1", "20", "50", "100")},
				), 3),
				tearhost.Generated("allocate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("allocate")},
					tearhost.GenField{Name: "a0", Gen: tearhost.GElement("0", "1", "30", "70", "100", "EXACT", "UNDER")},
					tearhost.GenField{Name: "a1", Gen: tearhost.GElement("0", "30", "70")},
					tearhost.GenField{Name: "same", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "action", Gen: tearhost.GElement("ALLOCATE_RETAINED_BALANCE", "LEAVE_UNALLOCATED")},
				), 3),
				tearhost.Generated("record-salary", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("record-salary")},
					tearhost.GenField{Name: "primary", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "employer", Gen: tearhost.GElement("Acme", "acme", " Beta ")},
					tearhost.GenField{Name: "voidFirst", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "period", Gen: tearhost.GElement("2026-01", "2026-02", "2026-04")},
				), 2),
				tearhost.Generated("mark-salary", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("mark-salary")}, tearhost.GenField{Name: "eligible", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("void-close", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("void-close")}, tearhost.GenField{Name: "kind", Gen: tearhost.GElement("bound", "unbound")},
				), 1),
				tearhost.Generated("cycle-missing", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("cycle-missing")}), 1),
				tearhost.Generated("refresh-open", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("refresh-open")}, tearhost.GenField{Name: "when", Gen: tearhost.GElement("inside", "outside")},
				), 1),
				tearhost.Generated("fe-step", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fe-step")},
					tearhost.GenField{Name: "shared", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "event", Gen: tearhost.GElement("wealth-resolve", "wealth-dismiss", "fe-ignore", "fe-resolve-full", "fe-resolve-partial")},
					tearhost.GenField{Name: "feObs", Gen: tearhost.GElement("PENDING", "REVIEW", "APPLIED", "IGNORED")},
					tearhost.GenField{Name: "feWealth", Gen: tearhost.GElement("PENDING", "ACCEPTED", "DISMISSED", "NONE")},
				), 2),
				tearhost.Generated("payslip-finalize", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("payslip-finalize")}), 2),
				tearhost.Generated("payslip-share", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("payslip-share")},
					tearhost.GenField{Name: "choice", Gen: tearhost.GElement("PRIMARY_SALARY", "HOUSEHOLD_POLICY", "ORDINARY_INCOME")},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rscCycleRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out[0], nil
		},
		Round: rscCycleRound,
		Check: rscCycleCheck,
	}
}

func rscCycleRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rscApp)
	st := w.State.(*rscCycleState)
	a.mu.Lock()
	if !st.Seeded {
		rscSeedCycleLocked(a, st)
	}
	a.mu.Unlock()
	acts := make([]rscCycleAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	allocN, recN, mutN, sharedN := 0, 0, 0, 0
	for _, act := range acts {
		switch act.Op {
		case "allocate":
			allocN++
			mutN++
		case "record-salary":
			recN++
		case "void-close", "cycle-missing", "refresh-open":
			mutN++
		case "fe-step":
			if act.Shared {
				sharedN++
			}
		}
	}
	flags := rscRoundFlags{soloAlloc: allocN == 1, soloRecord: recN == 1, soloMutator: mutN == 1, soloShared: sharedN == 1}
	replies := make([]rscCycleReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = rscCycleDo(a, st, acts[i], flags)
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

func rscCycleDo(a *rscApp, st *rscCycleState, act rscCycleAction, flags rscRoundFlags) (rep rscCycleReply) {
	defer func() {
		if r := recover(); r != nil {
			if f, ok := r.(*tearhost.Failure); ok {
				panic(f)
			}
			rep = rscCycleReply{Op: act.Op, Err: fmt.Sprint(r)}
		}
	}()
	switch act.Op {
	case "basis-tx":
		rscInsertBasisTx(a, st, act)
		return rscCycleReply{Op: act.Op, Outcome: "inserted"}
	case "allocate":
		return rscAllocateStep(a, st, act, flags.soloAlloc)
	case "record-salary":
		rscRecordSalaryStep(a, st, act, flags.soloRecord)
		return rscCycleReply{Op: act.Op, Outcome: "recorded"}
	case "mark-salary":
		rscMarkSalaryStep(a, st, act.Eligible)
		return rscCycleReply{Op: act.Op, Outcome: "marked"}
	case "void-close":
		rscVoidCloseStep(a, st, act.Kind == "bound", flags.soloMutator)
		return rscCycleReply{Op: act.Op, Outcome: "closed"}
	case "cycle-missing":
		rscCycleMissingStep(a, st, flags.soloMutator)
		return rscCycleReply{Op: act.Op, Outcome: "missing"}
	case "refresh-open":
		rscRefreshOpenStep(a, st, act.When == "inside", flags.soloMutator)
		return rscCycleReply{Op: act.Op, Outcome: "refreshed"}
	case "fe-step":
		return rscFEStep(a, st, act, flags.soloShared)
	case "payslip-finalize":
		return rscPayslipStep(a, st, "ORDINARY_INCOME")
	case "payslip-share":
		return rscPayslipShareStep(a, st, act.Choice)
	}
	return rscCycleReply{Op: act.Op}
}

func rscSeedCycleLocked(a *rscApp, st *rscCycleState) {
	st.SourceID = a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "cyc-"+a.stamp(), []byte("cyc-"+a.stamp()))
	st.SalarySrc = a.qid(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Acme','acme',true) RETURNING id`, a.household, a.user)
	mkEv := func(period, payDate string) string {
		txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',$2::date,'GENERAL',now()) RETURNING id`, a.household, payDate)
		return a.qid(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$4::date,1000000,$5,'CONFIRMED',$6) RETURNING id`, st.SalarySrc, a.household, period+"-01", payDate, txID, st.SourceID)
	}
	st.StartEv = mkEv("2025-11", "2025-11-05")
	st.EndEv = mkEv("2026-03", "2026-03-05")
	st.CaseID = a.qid(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',1,0,0,1) RETURNING id`, a.household, st.StartEv, st.EndEv)
	st.ItemID = a.qid(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{},"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb) RETURNING id`, a.household, st.CaseID)
	for _, n := range []string{"First", "Second"} {
		st.WealthIDs = append(st.WealthIDs, a.qid(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','BANK','SAVINGS') RETURNING id`, a.household, n+"-"+a.stamp()))
	}
	a.exec(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'IDR','2026-01-15T12:00:00+07:00','GENERAL','2026-01-15T12:00:00+07:00')`, a.household)
	st.ExpIncome = 1
	st.AccountID = a.qid(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Model bank','BANK','FULL_LEDGER') RETURNING id`, a.household)
	st.WealthAcct = st.WealthIDs[0]
	st.Seeded = true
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
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,related_wealth_account_id,confirmed_at,voided_at) VALUES($1,$2,$3,$4::numeric,$5::timestamptz,$6,$7,$8::timestamptz,CASE WHEN $3='VOIDED' THEN $5::timestamptz END)`, a.household, kind, status, amt, at, purpose, related, confirmed); err != nil {
		panic(err)
	}
	if status != "CONFIRMED" || !rscInWindow(phase) {
		return
	}
	var n int64
	fmt.Sscan(amt, &n)
	a.mu.Lock()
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
	a.mu.Unlock()
}

func rscAllocateStep(a *rscApp, st *rscCycleState, act rscCycleAction, solo bool) rscCycleReply {
	a.mu.Lock()
	if act.A0 == "EXACT" || act.A0 == "UNDER" {
		var bi, be, bs, br string
		if err := a.pool.QueryRow(a.ctx, cycleBasisSQL, st.CaseID, a.household).Scan(new(string), new(string), new(string), new(string), &bi, &be, &bs, &br); err != nil {
			panic(err)
		}
		if act.A0 == "EXACT" {
			act.A0 = br
			act.A1 = ""
		} else {
			var n int64
			fmt.Sscan(br, &n)
			if n <= 100 {
				a.exec(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',100,'IDR','2026-01-15T12:00:00+07:00','GENERAL','2026-01-15T12:00:00+07:00')`, a.household)
				st.ExpIncome += 100
				n += 100
				if err := a.pool.QueryRow(a.ctx, cycleBasisSQL, st.CaseID, a.household).Scan(new(string), new(string), new(string), new(string), &bi, &be, &bs, &br); err != nil {
					panic(err)
				}
				fmt.Sscan(br, &n)
			}
			act.A0 = fmt.Sprint(n - 1)
			act.A1 = ""
		}
		a.exec(`UPDATE cycle_residual_case SET basis_income_idr=$2,basis_expense_idr=$3,basis_savings_idr=$4,basis_residual_idr=$5 WHERE id=$1 AND $5::numeric>0`, st.CaseID, bi, be, bs, br)
	}
	allocs := []CycleAllocation{}
	wealthIDs := append([]string(nil), st.WealthIDs...)
	caseID, itemID := st.CaseID, st.ItemID
	a.mu.Unlock()
	w0 := wealthIDs[0]
	w1 := w0
	if !act.Same && len(wealthIDs) > 1 {
		w1 = wealthIDs[1]
	}
	if act.A0 != "" {
		allocs = append(allocs, CycleAllocation{WealthAccountID: w0, AmountIDR: act.A0})
	}
	if act.A1 != "" || act.Same {
		allocs = append(allocs, CycleAllocation{WealthAccountID: w1, AmountIDR: act.A1})
	}
	action := act.Action
	if action == "" {
		action = "ALLOCATE_RETAINED_BALANCE"
	}
	beforeRows := a.count(`SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, caseID)
	beforeItem := a.query(`SELECT status FROM review_item WHERE id=$1`, itemID)
	beforeItemFull := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, itemID)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	res, err := ApplyCycleResidual(a.ctx, tx, CycleResidualCommand{HouseholdID: a.household, CaseID: caseID, ReviewItemID: itemID, ActorUserID: a.user, Action: action, Allocations: allocs})
	if err != nil {
		tx.Rollback(a.ctx)
		afterRows := a.count(`SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, caseID)
		afterItem := a.query(`SELECT status FROM review_item WHERE id=$1`, itemID)
		if solo && afterRows != beforeRows {
			panic(tearhost.Assert("refused-allocate-writes-nothing", fmt.Sprintf("rows %d->%d err=%v", beforeRows, afterRows, err)))
		}
		validationErrs := []error{ErrCycleAllocationsRequired, ErrCycleAllocationInvalid, ErrCycleAllocationDuplicate, ErrCycleAllocationMismatch, ErrCycleWealthAccountInvalid}
		isValidation := false
		for _, ve := range validationErrs {
			if errors.Is(err, ve) {
				isValidation = true
			}
		}
		if solo && isValidation && afterItem != beforeItem {
			panic(tearhost.Assert("refused-allocate-keeps-item-status", fmt.Sprintf("item %s->%s err=%v", beforeItem, afterItem, err)))
		}
		if solo && beforeItem != "OPEN" && beforeItem != "PENDING_SEND" {
			if !errors.Is(err, ErrCycleCaseNotFound) && res.Outcome != CycleStaleRefreshed && res.Outcome != CycleStaleNotApplicable && !isValidation && !errors.Is(err, ErrCycleAllocationsRequired) {
				panic(tearhost.Assert("allocate-on-resolved-refused", fmt.Sprintf("before=%s err=%v outcome=%s", beforeItemFull, err, res.Outcome)))
			}
			afterFull := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, itemID)
			if afterFull != beforeItemFull {
				panic(tearhost.Assert("allocate-on-resolved-refused", fmt.Sprintf("item %s->%s err=%v", beforeItemFull, afterFull, err)))
			}
		}
		return rscCycleReply{Op: act.Op, Err: err.Error(), Outcome: string(res.Outcome)}
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	if solo && beforeItem != "OPEN" && beforeItem != "PENDING_SEND" && res.Outcome == CycleResolved {
		panic(tearhost.Assert("allocate-on-resolved-refused", fmt.Sprintf("before=%s outcome=%s action=%s", beforeItemFull, res.Outcome, action)))
	}
	if res.Outcome == CycleStaleRefreshed && solo {
		rows := a.count(`SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, caseID)
		if rows != beforeRows {
			panic(tearhost.Assert("stale-refreshed-writes-no-allocations", fmt.Sprintf("rows %d->%d", beforeRows, rows)))
		}
		item := a.query(`SELECT status FROM review_item WHERE id=$1`, itemID)
		if beforeItem == "OPEN" && item != "OPEN" {
			panic(tearhost.Assert("stale-refreshed-keeps-item-open", fmt.Sprintf("item=%s", item)))
		}
		stored := a.query(`SELECT basis_residual_idr::text FROM cycle_residual_case WHERE id=$1`, caseID)
		if stored != res.Residual {
			panic(tearhost.Assert("stale-refreshed-updates-stored-basis", fmt.Sprintf("stored=%s residual=%s", stored, res.Residual)))
		}
		var factsResid string
		if err := a.pool.QueryRow(a.ctx, `SELECT COALESCE(decision#>>'{knownFacts,residual_idr}','') FROM review_item WHERE id=$1`, itemID).Scan(&factsResid); err != nil {
			panic(err)
		}
		if beforeItem == "OPEN" && factsResid != res.Residual {
			panic(tearhost.Assert("stale-refreshed-updates-known-facts", fmt.Sprintf("facts=%s residual=%s", factsResid, res.Residual)))
		}
	}
	if res.Outcome == CycleStaleNotApplicable && solo {
		item := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, itemID)
		if beforeItem == "OPEN" && item != "RESOLVED|NO_LONGER_APPLICABLE" {
			panic(tearhost.Assert("stale-not-applicable-resolves-item", item))
		}
	}
	if res.Outcome == CycleStaleRefreshed || res.Outcome == CycleStaleNotApplicable {
		if res.Outcome == CycleStaleNotApplicable {
			a.mu.Lock()
			if !st.WinRecorded {
				st.WinAction = "NO_LONGER_APPLICABLE"
				st.WinRecorded = true
			}
			a.mu.Unlock()
		}
		return rscCycleReply{Op: act.Op, Outcome: string(res.Outcome), Residual: res.Residual}
	}
	if res.Outcome == CycleResolved && action == "ALLOCATE_RETAINED_BALANCE" {
		sum := a.query(`SELECT COALESCE(sum(amount_idr),0)::text FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, caseID)
		if sum != res.Residual {
			panic(tearhost.Assert("allocate-sum-equals-residual", fmt.Sprintf("sum=%s residual=%s", sum, res.Residual)))
		}
		a.mu.Lock()
		if st.AllocDone {
			a.mu.Unlock()
			panic(tearhost.Assert("allocate-exactly-once", "second successful allocate"))
		}
		st.AllocDone = true
		st.AllocResidual = res.Residual
		a.mu.Unlock()
	}
	if res.Outcome == CycleResolved {
		a.mu.Lock()
		if !st.WinRecorded {
			st.WinAction = action
			st.WinRecorded = true
		} else if st.WinAction != action {
			a.mu.Unlock()
			panic(tearhost.Assert("resolution-action-stable", fmt.Sprintf("winner %s then %s", st.WinAction, action)))
		}
		a.mu.Unlock()
	}
	_ = beforeRows
	return rscCycleReply{Op: act.Op, Outcome: string(res.Outcome), Residual: res.Residual}
}

func rscRecordSalaryStep(a *rscApp, st *rscCycleState, act rscCycleAction, solo bool) {
	emp := act.Employer
	if emp == "" {
		emp = "Acme"
	}
	per := act.Period
	if per == "" {
		per = "2026-04"
	}
	txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR','2026-04-03','GENERAL',now()) RETURNING id`, a.household)
	a.mu.Lock()
	if act.VoidFirst {
		a.exec(`UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL WHERE id IN (SELECT se.transaction_id FROM salary_event se JOIN salary_source ss ON ss.id=se.salary_source_id WHERE se.household_id=$1 AND ss.normalized_employer=$2 AND se.payroll_period=to_date($3,'YYYY-MM'))`, a.household, strings.ToLower(strings.TrimSpace(emp)), per)
		a.exec(`UPDATE salary_event SET status='VOIDED' WHERE household_id=$1 AND payroll_period=to_date($2,'YYYY-MM') AND salary_source_id IN (SELECT id FROM salary_source WHERE household_id=$1 AND normalized_employer=$3)`, a.household, per, strings.ToLower(strings.TrimSpace(emp)))
	}
	srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "sal-"+a.stamp(), []byte("sal-"+a.stamp()))
	var prevTx, prevNet string
	var prevExists bool
	var prevRevision int
	if err := a.pool.QueryRow(a.ctx, `SELECT se.transaction_id::text,se.net_pay::text,se.revision FROM salary_event se JOIN salary_source ss ON ss.id=se.salary_source_id WHERE se.household_id=$1 AND ss.normalized_employer=$2 AND se.payroll_period=to_date($3,'YYYY-MM')`, a.household, strings.ToLower(strings.TrimSpace(emp)), per).Scan(&prevTx, &prevNet, &prevRevision); err == nil {
		prevExists = true
	}
	a.mu.Unlock()
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	res, err := RecordSalaryEvent(a.ctx, tx, SalaryCommand{HouseholdID: a.household, UserID: a.user, Employer: emp, Period: per, PayDate: "2026-04-03", NetPay: "1000000", Transaction: txID, SourceEvent: srcID, MakePrimary: act.Primary})
	if err != nil {
		panic(err)
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	prim := a.count(`SELECT count(*) FROM salary_source WHERE household_id=$1 AND active AND is_primary`, a.household)
	if prim > 1 {
		panic(tearhost.Assert("one-primary-source", fmt.Sprintf("primaries=%d", prim)))
	}
	norm := strings.ToLower(strings.TrimSpace(emp))
	cnt := a.count(`SELECT count(*) FROM salary_source WHERE household_id=$1 AND normalized_employer=$2 AND active`, a.household, norm)
	if cnt != 1 {
		panic(tearhost.Assert("one-source-per-normalized-employer", fmt.Sprintf("employer=%q norm=%q cnt=%d", emp, norm, cnt)))
	}
	if !solo {
		return
	}
	if res.SalaryEventID != "" {
		evCnt := a.count(`SELECT count(*) FROM salary_event WHERE salary_source_id=$1 AND payroll_period=to_date($2,'YYYY-MM')`, res.SalarySourceID, per)
		if evCnt != 1 {
			panic(tearhost.Assert("one-event-per-source-period", fmt.Sprintf("cnt=%d", evCnt)))
		}
		if prevExists && !act.VoidFirst {
			curTx := a.query(`SELECT transaction_id::text FROM salary_event WHERE id=$1`, res.SalaryEventID)
			if curTx != prevTx {
				panic(tearhost.Assert("confirmed-event-never-overwritten", fmt.Sprintf("prev=%s cur=%s", prevTx, curTx)))
			}
		}
		if prevExists && act.VoidFirst && res.SalaryEventRevision != prevRevision+1 {
			panic(tearhost.Assert("voided-repoint-advances-revision", fmt.Sprintf("prev=%d got=%d", prevRevision, res.SalaryEventRevision)))
		}
	} else if prevExists && !act.VoidFirst {
		curTx := a.query(`SELECT transaction_id::text FROM salary_event se JOIN salary_source ss ON ss.id=se.salary_source_id WHERE se.household_id=$1 AND ss.normalized_employer=$2 AND se.payroll_period=to_date($3,'YYYY-MM')`, a.household, strings.ToLower(strings.TrimSpace(emp)), per)
		if curTx != prevTx {
			panic(tearhost.Assert("confirmed-event-never-overwritten", fmt.Sprintf("prev=%s cur=%s empty-result", prevTx, curTx)))
		}
	}
}

func rscMarkSalaryStep(a *rscApp, st *rscCycleState, eligible bool) {
	typ := "INCOME"
	if !eligible {
		typ = "EXPENSE"
	}
	txID := a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,purpose,confirmed_at) VALUES($1,$2,'CONFIRMED',500000,'IDR','2026-03-10','Acme','GENERAL',now()) RETURNING id`, a.household, typ)
	att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, a.household, []byte("att-"+a.stamp()), "storage-"+a.stamp())
	srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, "pay-"+a.stamp(), []byte("pay-"+a.stamp()))
	docID := a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','EXTRACTED') RETURNING id`, a.household, srcID, att)
	a.exec(`INSERT INTO document_extraction(document_id,stage,schema_version,output_json,confidence,validated) VALUES($1,'PAYSLIP','1','{"period":"2026-01"}',0.9,true)`, docID)
	a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'PAYSLIP_IMAGE',jsonb_build_object('document_id',$3::uuid))`, txID, srcID, docID)
	can, err := CanMarkPayslipIncomeAsSalary(a.ctx, a.pool, a.household, txID)
	if err != nil {
		panic(err)
	}
	jobsBefore := a.count(`SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1`, a.household)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	res, merr := MarkPayslipIncomeAsSalary(a.ctx, tx, MarkSalaryCommand{HouseholdID: a.household, UserID: a.user, TransactionID: txID})
	if eligible {
		if can && merr != nil && !errors.Is(merr, ErrSalaryMarkConflict) {
			panic(tearhost.Assert("mark-eligible-succeeds", fmt.Sprintf("can=%v err=%v", can, merr)))
		}
		if can != (merr == nil || errors.Is(merr, ErrSalaryMarkConflict)) {
			panic(tearhost.Assert("canmark-agrees-with-mark", fmt.Sprintf("can=%v merr=%v", can, merr)))
		}
	} else {
		if can {
			panic(tearhost.Assert("mark-ineligible-canmark-false", "EXPENSE canMark true"))
		}
		if merr == nil {
			panic(tearhost.Assert("mark-ineligible-refused", "EXPENSE marked"))
		}
	}
	if merr == nil {
		if err := tx.Commit(a.ctx); err != nil {
			panic(err)
		}
		cnt := a.count(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, txID)
		if cnt != 1 {
			panic(tearhost.Assert("mark-creates-one-event", fmt.Sprintf("cnt=%d", cnt)))
		}
		jobsAfter := a.count(`SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1`, a.household)
		if res.Primary {
			jc := a.count(`SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'end_salary_event_id'=$1`, res.SalaryEventID)
			if jc != 1 {
				panic(tearhost.Assert("primary-mark-enqueues-cycle-job", fmt.Sprintf("event=%s jobs=%d", res.SalaryEventID, jc)))
			}
		} else {
			if jobsAfter != jobsBefore {
				panic(tearhost.Assert("nonprimary-mark-no-cycle-job", fmt.Sprintf("%d->%d", jobsBefore, jobsAfter)))
			}
		}
	} else {
		tx.Rollback(a.ctx)
	}
}

func rscVoidCloseStep(a *rscApp, st *rscCycleState, bound bool, solo bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	targetTx := ""
	if bound {
		targetTx = a.query(`SELECT transaction_id::text FROM salary_event WHERE id=$1`, st.EndEv)
	} else {
		targetTx = a.qid(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'IDR','2026-03-20','GENERAL',now()) RETURNING id`, a.household)
	}
	before := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, st.ItemID)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	if err := CloseCyclesForVoidedSalary(a.ctx, tx, a.household, targetTx, a.user); err != nil {
		panic(err)
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	after := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, st.ItemID)
	if after == "RESOLVED|NO_LONGER_APPLICABLE" && !st.WinRecorded {
		st.WinAction = "NO_LONGER_APPLICABLE"
		st.WinRecorded = true
	}
	if !solo {
		return
	}
	if bound && before == "OPEN|" {
		if after != "RESOLVED|NO_LONGER_APPLICABLE" {
			panic(tearhost.Assert("void-close-resolves-bound-item", fmt.Sprintf("after=%s", after)))
		}
		reason := a.query(`SELECT COALESCE(resolution_values->>'reason','') FROM review_item WHERE id=$1`, st.ItemID)
		if reason != "SALARY_VOIDED" {
			panic(tearhost.Assert("void-close-reason-salary-voided", reason))
		}
	} else if bound && before != "OPEN|" && after != before {
		panic(tearhost.Assert("void-close-keeps-resolved-case", fmt.Sprintf("before=%s after=%s", before, after)))
	} else if !bound && after != before {
		panic(tearhost.Assert("void-close-leaves-unbound-unchanged", fmt.Sprintf("before=%s after=%s", before, after)))
	}
}

func rscCycleMissingStep(a *rscApp, st *rscCycleState, solo bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	before := a.query(`SELECT status FROM review_item WHERE id=$1`, st.ItemID)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	res, err := MarkCycleTransactionMissing(a.ctx, tx, CycleResidualCommand{HouseholdID: a.household, CaseID: st.CaseID, ReviewItemID: st.ItemID, ActorUserID: a.user, Action: "TRANSACTION_MISSING"})
	if err != nil {
		tx.Rollback(a.ctx)
		if before == "OPEN" && !errors.Is(err, ErrCycleCaseNotFound) {
			panic(tearhost.Assert("mark-missing-refused-only-when-not-open", fmt.Sprintf("before=%s err=%v", before, err)))
		}
		if before == "OPEN" {
			panic(tearhost.Assert("mark-missing-open-must-succeed", err.Error()))
		}
		return
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	if res.Outcome == CycleResolved && !st.WinRecorded {
		st.WinAction = "TRANSACTION_MISSING"
		st.WinRecorded = true
	}
	if !solo {
		return
	}
	if res.Outcome != CycleResolved {
		panic(tearhost.Assert("mark-missing-resolves", string(res.Outcome)))
	}
	item := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, st.ItemID)
	if item != "RESOLVED|TRANSACTION_MISSING" {
		panic(tearhost.Assert("mark-missing-records-action", item))
	}
}

func rscRefreshOpenStep(a *rscApp, st *rscCycleState, inside bool, _ bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	at := time.Date(2026, 1, 15, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	if !inside {
		at = time.Date(2026, 3, 1, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	}
	beforeOpen := a.count(`SELECT count(*) FROM review_item WHERE cycle_residual_case_id=$1 AND status IN ('OPEN','PENDING_SEND')`, st.CaseID)
	beforeItem := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, st.ItemID)
	beforeBasis := a.query(`SELECT basis_residual_idr::text FROM cycle_residual_case WHERE id=$1`, st.CaseID)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	if err := RefreshOpenCycleResiduals(a.ctx, tx, a.household, at, a.user); err != nil {
		panic(err)
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	afterOpen := a.count(`SELECT count(*) FROM review_item WHERE cycle_residual_case_id=$1 AND status IN ('OPEN','PENDING_SEND')`, st.CaseID)
	if cur := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, st.ItemID); cur == "RESOLVED|NO_LONGER_APPLICABLE" && !st.WinRecorded {
		st.WinAction = "NO_LONGER_APPLICABLE"
		st.WinRecorded = true
	}
	if afterOpen > 1 {
		panic(tearhost.Assert("refresh-reopen-at-most-one-open", fmt.Sprintf("before=%d after=%d", beforeOpen, afterOpen)))
	}
	latestAction := a.query(`SELECT COALESCE((SELECT resolution_action FROM review_item WHERE cycle_residual_case_id=$1 ORDER BY resolved_at DESC NULLS LAST,created_at DESC LIMIT 1),'')`, st.CaseID)
	if inside && latestAction == "TRANSACTION_MISSING" {
		var resid int64
		var residStr string
		_ = a.pool.QueryRow(a.ctx, cycleBasisSQL, st.CaseID, a.household).Scan(new(string), new(string), new(string), new(string), new(string), new(string), new(string), &residStr)
		fmt.Sscan(residStr, &resid)
		if resid > 0 && afterOpen != 1 {
			panic(tearhost.Assert("refresh-reopens-missing-case-once", fmt.Sprintf("residual=%d open=%d", resid, afterOpen)))
		}
	}
	if !inside {
		if afterOpen != beforeOpen {
			panic(tearhost.Assert("refresh-outside-window-changes-nothing", fmt.Sprintf("before=%d after=%d", beforeOpen, afterOpen)))
		}
		afterItem := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, st.ItemID)
		if afterItem != beforeItem {
			panic(tearhost.Assert("refresh-outside-window-changes-nothing", fmt.Sprintf("item %s->%s", beforeItem, afterItem)))
		}
		afterBasis := a.query(`SELECT basis_residual_idr::text FROM cycle_residual_case WHERE id=$1`, st.CaseID)
		if afterBasis != beforeBasis {
			panic(tearhost.Assert("refresh-outside-window-changes-nothing", fmt.Sprintf("basis %s->%s", beforeBasis, afterBasis)))
		}
	}
}

func rscBuildFE(a *rscApp, st *rscCycleState, obsStatus, wealthStatus string) (obsID, wealthID, itemID, srcID string) {
	srcID = a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.household, "fe-"+a.stamp())
	obsID = a.qid(`INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'WEALTH_VALUE','{"funding_account_hint":"Model bank","provider_account_hint":"Savings","amount_idr":"1000","occurred_at":"2026-03-02T10:00:00+07:00","movement_type":"WITHDRAWAL"}',$3) RETURNING id`, a.household, srcID, obsStatus)
	if wealthStatus != "NONE" && wealthStatus != "" {
		wealthID = a.qid(`INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'Model','Savings',1000,'2026-03-02',$3,$4) RETURNING id`, a.household, st.WealthAcct, obsID, wealthStatus)
	}
	if obsStatus == "REVIEW" {
		itemID = a.qid(`INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,'FINANCIAL_EMAIL_RESOLUTION','OPEN','{"version":1,"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"]}'::jsonb) RETURNING id`, a.household, obsID)
	} else if obsStatus == "APPLIED" || obsStatus == "IGNORED" {
		itemID = a.qid(`INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision,resolved_at) VALUES($1,$2,'FINANCIAL_EMAIL_RESOLUTION','RESOLVED','{"version":1,"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"]}'::jsonb,now()) RETURNING id`, a.household, obsID)
	}
	return obsID, wealthID, itemID, srcID
}

func rscFEStep(a *rscApp, st *rscCycleState, act rscCycleAction, soloShared bool) rscCycleReply {
	strict := !act.Shared || soloShared
	if act.FEWealth == "DISMISSED" && act.FEObs == "APPLIED" {
		return rscCycleReply{Op: "fe-step", Outcome: "skipped-inconsistent-seed"}
	}
	event := act.Event
	if event == "" {
		event = "fe-ignore"
	}
	obsStatus := act.FEObs
	wealthStatus := act.FEWealth
	if obsStatus == "" {
		obsStatus = "REVIEW"
	}
	if wealthStatus == "" {
		wealthStatus = "PENDING"
	}
	shared := act.Shared
	var obsID, wealthID, itemID, srcID string
	if shared {
		a.mu.Lock()
		if !st.SharedFEBuilt {
			o, w, it, s := rscBuildFE(a, st, "REVIEW", "PENDING")
			st.SharedObsID, st.SharedWealthID, st.SharedItemID = o, w, it
			_ = s
			st.SharedFEBuilt = true
		}
		obsID, wealthID, itemID = st.SharedObsID, st.SharedWealthID, st.SharedItemID
		a.mu.Unlock()
		srcID = a.query(`SELECT source_event_id::text FROM financial_email_observation WHERE id=$1`, obsID)
		obsStatus = a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
		wealthStatus = a.query(`SELECT status FROM wealth_observation WHERE id=$1`, wealthID)
	} else {
		obsID, wealthID, itemID, srcID = rscBuildFE(a, st, obsStatus, wealthStatus)
	}
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	var ferr error
	switch event {
	case "wealth-resolve":
		if wealthID == "" {
			return rscCycleReply{Op: "fe-step", Outcome: obsStatus}
		}
		ferr = ResolveWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: wealthID, WealthAccountID: st.WealthAcct, ActorUserID: a.user})
	case "wealth-dismiss":
		if wealthID == "" {
			return rscCycleReply{Op: "fe-step", Outcome: obsStatus}
		}
		ferr = DismissWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: wealthID, IgnoreFinancialEmail: true})
	case "fe-ignore":
		if itemID == "" {
			return rscCycleReply{Op: "fe-step", Outcome: obsStatus}
		}
		_, ferr = ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: obsID, ReviewItemID: itemID, ActorUserID: a.user, Ignore: true})
	case "fe-resolve-full":
		if itemID == "" {
			return rscCycleReply{Op: "fe-step", Outcome: obsStatus}
		}
		_, ferr = ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: obsID, ReviewItemID: itemID, AccountID: st.AccountID, WealthAccountID: st.WealthAcct, ActorUserID: a.user})
	case "fe-resolve-partial":
		if itemID == "" {
			return rscCycleReply{Op: "fe-step", Outcome: obsStatus}
		}
		_, ferr = ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: obsID, ReviewItemID: itemID, AccountID: st.AccountID, ActorUserID: a.user})
	}
	terminal := obsStatus == "APPLIED" || obsStatus == "IGNORED"
	if ferr != nil {
		tx.Rollback(a.ctx)
		if !strict {
			got := a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
			if got != obsStatus && got != "APPLIED" && got != "IGNORED" && got != "PENDING" {
				panic(tearhost.Assert("shared-fe-loser-terminal-or-snapshot", fmt.Sprintf("event=%s %s->%s err=%v", event, obsStatus, got, ferr)))
			}
			if errors.Is(ferr, ErrFinancialObservationUnavailable) || errors.Is(ferr, ErrWealthObservationNotFound) {
				return rscCycleReply{Op: "fe-step", Outcome: got, Err: ferr.Error()}
			}
			return rscCycleReply{Op: "fe-step", Err: ferr.Error()}
		}
		if terminal && (event == "fe-resolve-full" || event == "fe-ignore" || event == "fe-resolve-partial") {
			if !errors.Is(ferr, ErrFinancialObservationUnavailable) {
				panic(tearhost.Assert("fe-terminal-refused", fmt.Sprintf("event=%s err=%v", event, ferr)))
			}
			got := a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
			if got != obsStatus {
				panic(tearhost.Assert("fe-terminal-absorbing", fmt.Sprintf("%s->%s", obsStatus, got)))
			}
			return rscCycleReply{Op: "fe-step", Outcome: got, Err: ferr.Error()}
		}
		if event == "fe-resolve-partial" && obsStatus == "REVIEW" {
			_ = tx.Commit(a.ctx)
			got := a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
			if got != "REVIEW" {
				panic(tearhost.Assert("fe-partial-stays-review", got))
			}
			item := a.query(`SELECT status FROM review_item WHERE id=$1`, itemID)
			if item != "OPEN" {
				panic(tearhost.Assert("fe-partial-item-stays-open", item))
			}
			acct := a.query(`SELECT COALESCE(resolved_account_id::text,'') FROM financial_email_observation WHERE id=$1`, obsID)
			if acct != st.AccountID {
				panic(tearhost.Assert("fe-partial-stores-account", fmt.Sprintf("acct=%q want=%s", acct, st.AccountID)))
			}
			mf := a.query(`SELECT COALESCE(decision->'missingFacts'::text,'null') FROM review_item WHERE id=$1`, itemID)
			if mf != `["wealth_account"]` {
				panic(tearhost.Assert("fe-partial-missing-wealth-fact", mf))
			}
			return rscCycleReply{Op: "fe-step", Outcome: got, Err: ferr.Error()}
		}
		{
			gotObs := a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
			if gotObs != obsStatus {
				panic(tearhost.Assert("fe-error-leaves-observation-unchanged", fmt.Sprintf("event=%s %s->%s err=%v", event, obsStatus, gotObs, ferr)))
			}
			if wealthID != "" {
				ws := a.query(`SELECT status FROM wealth_observation WHERE id=$1`, wealthID)
				if ws != wealthStatus {
					panic(tearhost.Assert("fe-error-leaves-wealth-unchanged", fmt.Sprintf("event=%s %s->%s err=%v", event, wealthStatus, ws, ferr)))
				}
			}
		}
		return rscCycleReply{Op: "fe-step", Err: ferr.Error()}
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	got := a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
	if shared && (got == "APPLIED" || got == "IGNORED") {
		a.mu.Lock()
		if st.SharedWinnerObs == "" {
			st.SharedWinnerObs = got
			a.mu.Unlock()
		} else {
			prev := st.SharedWinnerObs
			a.mu.Unlock()
			if prev != got {
				panic(tearhost.Assert("shared-fe-terminal-winner", fmt.Sprintf("winner %s then %s event=%s", prev, got, event)))
			}
		}
	}
	if terminal && strict && got != obsStatus {
		panic(tearhost.Assert("fe-terminal-absorbing", fmt.Sprintf("event=%s %s->%s", event, obsStatus, got)))
	}
	if !strict {
		return rscCycleReply{Op: "fe-step", Outcome: got}
	}
	switch event {
	case "wealth-resolve":
		if obsStatus == "REVIEW" && got != "APPLIED" {
			panic(tearhost.Assert("wealth-resolve-applies-fe", got))
		}
		if wealthStatus == "DISMISSED" {
			panic(tearhost.Assert("wealth-resolve-dismissed-unreachable", "dismissed wealth resolved"))
		}
	case "wealth-dismiss":
		if obsStatus == "REVIEW" && got != "IGNORED" {
			panic(tearhost.Assert("wealth-dismiss-ignores-fe", got))
		}
		if wealthID != "" && obsStatus != "APPLIED" {
			ws := a.query(`SELECT status FROM wealth_observation WHERE id=$1`, wealthID)
			if ws == "DISMISSED" && got == "APPLIED" {
				panic(tearhost.Assert("dismissed-wealth-never-applied", "dismissed->APPLIED"))
			}
		}
	case "fe-ignore":
		if obsStatus == "REVIEW" {
			if got != "IGNORED" {
				panic(tearhost.Assert("fe-ignore-terminal-ignored", got))
			}
			item := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, itemID)
			if item != "RESOLVED|IGNORE" {
				panic(tearhost.Assert("fe-ignore-resolves-item", item))
			}
			src := a.query(`SELECT processing_status FROM source_event WHERE id=$1`, srcID)
			pendingOther := a.count(`SELECT count(*) FROM financial_email_observation WHERE source_event_id=$1 AND id<>$2 AND status IN ('PENDING','REVIEW')`, srcID, obsID)
			if pendingOther == 0 && src == "NEEDS_REVIEW" {
				panic(tearhost.Assert("fe-ignore-settles-source", fmt.Sprintf("src=%s wealth=%s", src, wealthStatus)))
			}
			if wealthStatus == "ACCEPTED" || wealthStatus == "APPLIED" {
				if src != "PROCESSED" {
					panic(tearhost.Assert("fe-ignore-accepted-sibling-processed", src))
				}
			} else if pendingOther == 0 && src != "IGNORED" {
				panic(tearhost.Assert("fe-ignore-settles-source-ignored", src))
			}
		}
	case "fe-resolve-full":
		if obsStatus == "REVIEW" {
			if got != "PENDING" {
				panic(tearhost.Assert("fe-resolve-full-pending", got))
			}
			item := a.query(`SELECT status||'|'||COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, itemID)
			if item != "RESOLVED|SET_FINANCIAL_EMAIL_ENTITIES" {
				panic(tearhost.Assert("fe-resolve-full-resolves-item", item))
			}
			jobs := a.count(`SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=$1`, srcID)
			if jobs < 1 {
				panic(tearhost.Assert("fe-resolve-full-enqueues-job", fmt.Sprintf("jobs=%d", jobs)))
			}
		}
	case "fe-resolve-partial":
		if obsStatus == "REVIEW" {
			if got != "REVIEW" {
				panic(tearhost.Assert("fe-partial-stays-review", got))
			}
			item := a.query(`SELECT status FROM review_item WHERE id=$1`, itemID)
			if item != "OPEN" {
				panic(tearhost.Assert("fe-partial-item-stays-open", item))
			}
			acct := a.query(`SELECT COALESCE(resolved_account_id::text,'') FROM financial_email_observation WHERE id=$1`, obsID)
			if acct != st.AccountID {
				panic(tearhost.Assert("fe-partial-stores-account", acct))
			}
			mf := a.query(`SELECT COALESCE(decision->'missingFacts'::text,'null') FROM review_item WHERE id=$1`, itemID)
			if mf != `["wealth_account"]` {
				panic(tearhost.Assert("fe-partial-missing-wealth-fact", mf))
			}
		}
	}
	return rscCycleReply{Op: "fe-step", Outcome: got}
}

func rscPayslipStep(a *rscApp, st *rscCycleState, choice string) rscCycleReply {
	srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.household, "fin-"+a.stamp(), []byte("fin-"+a.stamp()))
	att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, a.household, []byte("att-"+a.stamp()), "storage-"+a.stamp())
	docID := a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, a.household, srcID, att)
	propID := a.qid(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,counterparty_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,'primary','INCOME',700000,'IDR','2026-03-20T10:00:00+07:00','AcmeCargo',0.9,'NEEDS_REVIEW',jsonb_build_object('period','2026-03','document_id',$3::uuid)) RETURNING id`, a.household, srcID, docID)
	beforeTx := a.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND counterparty_name='AcmeCargo'`, a.household)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	res, ferr := FinalizePayslip(a.ctx, tx, PayslipFinalization{HouseholdID: a.household, UserID: a.user, ProposalID: propID, SourceEventID: srcID, DocumentID: docID, Choice: choice})
	if ferr != nil {
		tx.Rollback(a.ctx)
		afterTx := a.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND counterparty_name='AcmeCargo'`, a.household)
		if afterTx != beforeTx {
			panic(tearhost.Assert("refused-finalize-creates-no-tx", fmt.Sprintf("%d->%d err=%v", beforeTx, afterTx, ferr)))
		}
		return rscCycleReply{Op: "payslip-finalize", Err: ferr.Error()}
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	if res.TransactionID == "" {
		panic(tearhost.Assert("payslip-finalize-creates-tx", "empty"))
	}
	cnt := a.count(`SELECT count(*) FROM transaction WHERE id=$1 AND type='INCOME' AND status='CONFIRMED'`, res.TransactionID)
	if cnt != 1 {
		panic(tearhost.Assert("payslip-finalize-confirmed-income", fmt.Sprintf("cnt=%d", cnt)))
	}
	if choice == "ORDINARY_INCOME" {
		scnt := a.count(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, res.TransactionID)
		if scnt != 0 {
			panic(tearhost.Assert("ordinary-income-no-salary", fmt.Sprintf("%d", scnt)))
		}
	} else {
		scnt := a.count(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, res.TransactionID)
		if scnt != 1 {
			panic(tearhost.Assert("salary-choice-binds-salary-event", fmt.Sprintf("choice=%s cnt=%d", choice, scnt)))
		}
	}
	return rscCycleReply{Op: "payslip-finalize", Outcome: res.Choice}
}

func rscPayslipShareStep(a *rscApp, st *rscCycleState, choice string) rscCycleReply {
	if choice == "" {
		choice = "ORDINARY_INCOME"
	}
	a.mu.Lock()
	if st.PayPropID == "" {
		srcID := a.qid(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.household, "fin-"+a.stamp(), []byte("fin-"+a.stamp()))
		att := a.qid(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, a.household, []byte("att-"+a.stamp()), "storage-"+a.stamp())
		docID := a.qid(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, a.household, srcID, att)
		st.PayPropID = a.qid(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,counterparty_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,'primary','INCOME',700000,'IDR','2026-03-20T10:00:00+07:00','AcmeCargo',0.9,'NEEDS_REVIEW',jsonb_build_object('period','2026-03','document_id',$3::uuid)) RETURNING id`, a.household, srcID, docID)
		st.PaySrcID = srcID
		st.PayDocID = docID
	}
	propID, srcID, docID := st.PayPropID, st.PaySrcID, st.PayDocID
	a.mu.Unlock()
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		panic(err)
	}
	defer tx.Rollback(a.ctx)
	res, ferr := FinalizePayslip(a.ctx, tx, PayslipFinalization{HouseholdID: a.household, UserID: a.user, ProposalID: propID, SourceEventID: srcID, DocumentID: docID, Choice: choice})
	if ferr != nil {
		tx.Rollback(a.ctx)
		a.mu.Lock()
		evCnt := a.count(`SELECT count(DISTINCT te.transaction_id) FROM transaction_evidence te WHERE te.source_event_id=$1 AND te.evidence_type='PAYSLIP_IMAGE'`, srcID)
		a.mu.Unlock()
		if evCnt > 1 {
			panic(tearhost.Assert("shared-finalize-at-most-one-tx", fmt.Sprintf("evidence txs=%d err=%v", evCnt, ferr)))
		}
		return rscCycleReply{Op: "payslip-share", Err: ferr.Error()}
	}
	if err := tx.Commit(a.ctx); err != nil {
		panic(err)
	}
	evCnt := a.count(`SELECT count(DISTINCT te.transaction_id) FROM transaction_evidence te WHERE te.source_event_id=$1 AND te.evidence_type='PAYSLIP_IMAGE'`, srcID)
	if evCnt > 1 {
		panic(tearhost.Assert("shared-finalize-at-most-one-tx", fmt.Sprintf("evidence txs=%d", evCnt)))
	}
	sevCnt := a.count(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, res.TransactionID)
	if sevCnt > 1 {
		panic(tearhost.Assert("shared-finalize-at-most-one-salary-event", fmt.Sprintf("cnt=%d", sevCnt)))
	}
	a.mu.Lock()
	if st.PayCanonTx == "" {
		st.PayCanonTx = res.TransactionID
	} else if st.PayCanonTx != res.TransactionID {
		canon := st.PayCanonTx
		a.mu.Unlock()
		panic(tearhost.Assert("shared-finalize-one-canonical-tx", fmt.Sprintf("canon=%s got=%s", canon, res.TransactionID)))
	}
	a.mu.Unlock()
	return rscCycleReply{Op: "payslip-share", Outcome: res.Choice}
}

func rscCycleCheck(w *tearhost.World) error {
	a := w.App.(*rscApp)
	a.mu.Lock()
	st := w.State.(*rscCycleState)
	snap := *st
	a.mu.Unlock()
	if !snap.Seeded || snap.CaseID == "" {
		return nil
	}
	var income, expense, savings, residual string
	if err := a.pool.QueryRow(a.ctx, cycleBasisSQL, snap.CaseID, a.household).Scan(new(string), new(string), new(string), new(string), &income, &expense, &savings, &residual); err != nil {
		return err
	}
	st2 := w.State.(*rscCycleState)
	a.mu.Lock()
	ei, ee, es := st2.ExpIncome, st2.ExpExpense, st2.ExpSavings
	a.mu.Unlock()
	if income != fmt.Sprint(ei) || expense != fmt.Sprint(ee) || savings != fmt.Sprint(es) || residual != fmt.Sprint(ei-ee-es) {
		return tearhost.Assert("cycle-basis-exact", fmt.Sprintf("got=%s,%s,%s,%s want=%d,%d,%d,%d", income, expense, savings, residual, ei, ee, es, ei-ee-es))
	}
	allocCount := a.count(`SELECT count(*) FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, snap.CaseID)
	if allocCount > 0 {
		sum := a.query(`SELECT COALESCE(sum(amount_idr),0)::text FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, snap.CaseID)
		var itemStatus string
		if err := a.pool.QueryRow(a.ctx, `SELECT status FROM review_item WHERE id=$1`, snap.ItemID).Scan(&itemStatus); err != nil {
			return err
		}
		if itemStatus != "RESOLVED" {
			return tearhost.Assert("allocation-only-when-resolved", fmt.Sprintf("alloc=%s item=%s residual=%s", sum, itemStatus, residual))
		}
	}
	prim := a.count(`SELECT count(*) FROM salary_source WHERE household_id=$1 AND active AND is_primary`, a.household)
	if prim > 1 {
		return tearhost.Assert("one-primary-source", fmt.Sprintf("%d", prim))
	}
	reviewNoItem := a.count(`SELECT count(*) FROM financial_email_observation fe WHERE fe.household_id=$1 AND fe.status='REVIEW' AND NOT EXISTS(SELECT 1 FROM review_item ri WHERE ri.financial_email_observation_id=fe.id AND ri.status IN ('OPEN','PENDING_SEND'))`, a.household)
	if reviewNoItem > 0 {
		return tearhost.Assert("fe-review-has-live-item", fmt.Sprintf("reviewNoItem=%d", reviewNoItem))
	}
	if snap.AllocDone {
		if allocCount == 0 {
			return tearhost.Assert("allocation-only-when-resolved", "AllocDone but no allocation rows")
		}
		allocSum := a.query(`SELECT COALESCE(sum(amount_idr),0)::text FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, snap.CaseID)
		if allocSum != snap.AllocResidual {
			return tearhost.Assert("allocate-sum-equals-residual", fmt.Sprintf("sum=%s want=%s", allocSum, snap.AllocResidual))
		}
	}
	if snap.WinRecorded {
		storedAction := a.query(`SELECT COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, snap.ItemID)
		if storedAction != snap.WinAction {
			return tearhost.Assert("resolution-action-stable", fmt.Sprintf("winner=%s stored=%s", snap.WinAction, storedAction))
		}
		if allocCount > 0 && snap.WinAction != "ALLOCATE_RETAINED_BALANCE" {
			return tearhost.Assert("allocation-only-when-allocate-wins", fmt.Sprintf("winner=%s allocRows=%d", snap.WinAction, allocCount))
		}
	}
	if n := a.count(`SELECT count(*) FROM (SELECT 1 FROM salary_event se JOIN salary_source ss ON ss.id=se.salary_source_id WHERE se.household_id=$1 GROUP BY se.salary_source_id,se.payroll_period HAVING count(*)>1) g`, a.household); n > 0 {
		return tearhost.Assert("one-event-per-source-period", fmt.Sprintf("dup groups=%d", n))
	}
	if n := a.count(`SELECT count(*) FROM (SELECT 1 FROM salary_source WHERE household_id=$1 AND active GROUP BY normalized_employer HAVING count(*)>1) g`, a.household); n > 0 {
		return tearhost.Assert("one-source-per-normalized-employer", fmt.Sprintf("dup groups=%d", n))
	}
	if snap.SharedFEBuilt {
		obs := a.query(`SELECT status FROM financial_email_observation WHERE id=$1`, snap.SharedObsID)
		wst := a.query(`SELECT status FROM wealth_observation WHERE id=$1`, snap.SharedWealthID)
		if wst == "DISMISSED" && obs == "APPLIED" {
			return tearhost.Assert("dismissed-wealth-never-applied", "shared DISMISSED+APPLIED")
		}
		if wst == "ACCEPTED" && obs == "IGNORED" {
			itemStatus := a.query(`SELECT status FROM review_item WHERE id=$1`, snap.SharedItemID)
			if itemStatus == "OPEN" {
				return tearhost.Assert("shared-fe-terminal-winner", fmt.Sprintf("wealth=%s obs=%s FE item still OPEN (dismiss-origin IGNORED pairs with ACCEPTED)", wst, obs))
			}
		}
		if obs == "APPLIED" || obs == "IGNORED" {
			a.mu.Lock()
			prev := st2.SharedWinnerObs
			if prev == "" {
				st2.SharedWinnerObs = obs
				a.mu.Unlock()
			} else {
				a.mu.Unlock()
				if prev != obs {
					return tearhost.Assert("shared-fe-terminal-winner", fmt.Sprintf("winner changed %s->%s", prev, obs))
				}
			}
		}
	}
	return nil
}
