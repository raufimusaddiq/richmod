package bankemail

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	workerTelegram "github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

func init() { RegisterTear(bankDBDef()) }

type beDBApp struct {
	pool               *pgxpool.Pool
	household          string
	foreign            string
	user               string
	account            string
	listenerID         string
	inactiveListenerID string
	category           string
	category2          string
	stamp              int64
	bg                 context.Context
	mu                 sync.Mutex
	srcSeq             int
	serialMu           sync.Mutex
}

type beDBState struct{}

type beDBAction struct {
	Op       string `json:"op"`
	Mode     int    `json:"mode"`
	Same     bool   `json:"same"`
	Raw      string `json:"raw"`
	Merchant string `json:"merchant"`
	Mismatch bool   `json:"mismatch"`
	Inactive bool   `json:"inactive"`
	Review   bool   `json:"review"`
	Chat     bool   `json:"chat"`
	Foreign  bool   `json:"foreign"`
}

type beDBReply struct {
	Op         string         `json:"op"`
	Src        string         `json:"src,omitempty"`
	Status     string         `json:"status,omitempty"`
	Calls      int            `json:"calls,omitempty"`
	Replay     int            `json:"replay,omitempty"`
	Reviews    int            `json:"reviews,omitempty"`
	Notices    int            `json:"notices,omitempty"`
	Actor      string         `json:"actor,omitempty"`
	Audit      bool           `json:"audit,omitempty"`
	Err        string         `json:"err,omitempty"`
	Evidence   int            `json:"evidence,omitempty"`
	Props      int            `json:"props,omitempty"`
	Txs        int            `json:"txs,omitempty"`
	TxStatus   string         `json:"txStatus,omitempty"`
	ReviewType string         `json:"reviewType,omitempty"`
	TxType     string         `json:"txType,omitempty"`
	Nums       map[string]int `json:"nums,omitempty"`
}

func bankDBDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "bankemail-db", Description: "process evidence gate, replay once, shared-source race, persist notice-once, complete actor, failure dedupe, merchant identity, cross-lane link", MaxSteps: 10, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &beDBState{} },
		Open:     beDBOpen,
		Close: func(app any) error {
			app.(*beDBApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			mk := func(op string) tearhost.Choice {
				return tearhost.Generated(op, tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst(op)},
					tearhost.GenField{Name: "mode", Gen: tearhost.GInt(0, 7)},
					tearhost.GenField{Name: "same", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "raw", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("", "bad", "mismatch", "shifted")}, tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst("own")})},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("", "Warung", "QRIS ALFAMART SUDIRMAN")},
					tearhost.GenField{Name: "inactive", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "review", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "chat", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "mismatch", Gen: tearhost.GBool()},
				), 1)
			}
			return []tearhost.Choice{mk("process"), mk("race"), mk("persist"), mk("merchant-resolve"), mk("incomplete-review"), mk("schema-failure"), mk("terminal-failure"), mk("complete"), mk("link"), mk("continuation"), mk("project"), mk("complete-projection"), mk("after-continuation")}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := beDBRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: beDBRound,
		Check: beDBCheck,
	}
}

func beDBOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "bankemail-db")
	stamp := testsupport.UniqueStamp()
	a := &beDBApp{pool: pool, stamp: stamp, bg: bg}
	q := func(sql string, args ...any) (string, error) {
		var id string
		e := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, e
	}
	if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
		return fail(err)
	}
	if a.foreign, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign"); err != nil {
		return fail(err)
	}
	if a.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, stamp)); err != nil {
		return fail(err)
	}
	if _, err = pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return fail(err)
	}
	if _, err = pool.Exec(bg, `INSERT INTO telegram_identity(household_id,user_id,telegram_user_id,active) VALUES($1,$2,$3,true)`, a.household, a.user, stamp); err != nil {
		return fail(err)
	}
	if a.account, err = q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Rekening','BANK','FULL_LEDGER') RETURNING id`, a.household); err != nil {
		return fail(err)
	}
	if a.listenerID, err = q(`INSERT INTO bank_email_listener(household_id,bank_name,sender_address,account_id,created_by_user_id) VALUES($1,'Synthetic Bank',$2,$3,$4) RETURNING id`, a.household, fmt.Sprintf("bank-%d@test.invalid", stamp), a.account, a.user); err != nil {
		return fail(err)
	}
	if _, err = pool.Exec(bg, `INSERT INTO known_account(household_id,user_id,institution,display_name,match_hint,relationship) VALUES($1,$2,'Synthetic Bank','Tabungan','1234','OWN_ACCOUNT')`, a.household, a.user); err != nil {
		return fail(err)
	}
	if a.inactiveListenerID, err = q(`INSERT INTO bank_email_listener(household_id,bank_name,sender_address,account_id,created_by_user_id,active) VALUES($1,'Synthetic Bank',$2,$3,$4,false) RETURNING id`, a.household, fmt.Sprintf("inactive-%d@test.invalid", stamp), a.account, a.user); err != nil {
		return fail(err)
	}
	if a.category, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Food',$2) RETURNING id`, a.household, fmt.Sprintf("food-%d", stamp)); err != nil {
		return fail(err)
	}
	if a.category2, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Other',$2) RETURNING id`, a.household, fmt.Sprintf("other-%d", stamp)); err != nil {
		return fail(err)
	}
	merch := func(hh, name string) (string, error) {
		return q(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, hh, name)
	}
	shortID, err := merch(a.household, "PAYEE SHORT")
	if err != nil {
		return fail(err)
	}
	if _, err = merch(a.household, "DIGITS TARGET"); err != nil {
		return fail(err)
	}
	longID, err := merch(a.household, "PAYEE LONG")
	if err != nil {
		return fail(err)
	}
	sariID, err := merch(a.household, "SARI")
	if err != nil {
		return fail(err)
	}
	alias := func(hh, raw, mid, cat string) error {
		_, e := pool.Exec(bg, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) VALUES($1,$2,$3,NULLIF($4,'')::uuid,true,true)`, hh, raw, mid, cat)
		return e
	}
	if err = alias(a.household, "JOHN DOE", shortID, a.category); err != nil {
		return fail(err)
	}
	if err = alias(a.household, "JOHN DOE BANK MANDIRI 1128 5635 31", longID, a.category2); err != nil {
		return fail(err)
	}
	if err = alias(a.household, "SARI", sariID, a.category); err != nil {
		return fail(err)
	}
	if err = alias(a.household, "PAYEE DUPX", shortID, a.category); err != nil {
		return fail(err)
	}
	foreignCat, err := q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Foreign',$2) RETURNING id`, a.foreign, fmt.Sprintf("foreign-%d", stamp))
	if err != nil {
		return fail(err)
	}
	foreignID, err := merch(a.foreign, "OTHER PAYEE")
	if err != nil {
		return fail(err)
	}
	if err = alias(a.foreign, "JANE DOE", foreignID, foreignCat); err != nil {
		return fail(err)
	}
	return a, nil
}

func timeFixedWIB() *time.Location { return time.FixedZone("WIB", 7*60*60) }

func (a *beDBApp) newSource(receivedAt time.Time) (string, error) {
	return a.newSourceFor(receivedAt, a.listenerID)
}

func (a *beDBApp) newSourceFor(receivedAt time.Time, listenerID string) (string, error) {
	a.mu.Lock()
	a.srcSeq++
	n := a.srcSeq
	a.mu.Unlock()
	var id string
	err := a.pool.QueryRow(a.bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,$3,$4,'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("bank-%d-%d", a.stamp, n), receivedAt, []byte(fmt.Sprintf("bank-%d-%d", a.stamp, n))).Scan(&id)
	if err != nil {
		return "", err
	}
	_, err = a.pool.Exec(a.bg, `INSERT INTO bank_email_event(source_event_id,listener_id,observed_sender,message_id,subject,body) VALUES($1,$2,'notifikasi@bank.test',$3,'Notifikasi',$4)`, id, listenerID, fmt.Sprintf("msg-%d-%d", a.stamp, n), "Bayar Rp54.000 di Warung")
	return id, err
}

func (a *beDBApp) noticeCountFor(src string) int {
	var n int
	_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text' LIKE $1 AND NOT payload_json ? 'review_request_id'`, "%"+src[:13]+"%").Scan(&n)
	return n
}

func (a *beDBApp) countsFor(src string) (txs, props, ev int) {
	_ = a.pool.QueryRow(a.bg, `SELECT (SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1),(SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1)`, src).Scan(&props, &ev)
	_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)`, a.household, src).Scan(&txs)
	return
}

func beDBRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*beDBApp)
	st := w.State.(*beDBState)
	acts := make([]beDBAction, len(raws))
	for i, r := range raws {
		if err := json.Unmarshal(r, &acts[i]); err != nil {
			return nil, err
		}
	}
	sharedN := 0
	for _, act := range acts {
		if act.Op == "continuation" || act.Op == "project" || act.Op == "complete-projection" || act.Op == "after-continuation" {
			sharedN++
		}
	}
	solo := len(acts) == 1 && sharedN == 1
	replies := make([]beDBReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = beDBDo(a, acts[i], solo)
		}(i)
	}
	wg.Wait()
	for i := range acts {
		if err := beDBJudge(a, st, acts[i], replies[i], solo); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

type beCountingGW struct {
	raw   string
	calls int
	err   error
}

func (g *beCountingGW) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.calls++
	if g.err != nil {
		return gateway.ToolCall{}, gateway.Metadata{}, g.err
	}
	return gateway.ToolCall{Name: "emit_bank_transaction", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

func beDBDo(a *beDBApp, act beDBAction, soloFlags ...bool) beDBReply {
	ctx := a.bg
	proc := &Processor{pool: a.pool}
	if act.Op == "continuation" || act.Op == "project" || act.Op == "complete-projection" || act.Op == "after-continuation" {
		a.serialMu.Lock()
		defer a.serialMu.Unlock()
	}
	fresh := func() string {
		s, _ := a.newSource(time.Date(2026, 9, 7, 10, 1, 0, 0, timeFixedWIB()))
		return s
	}
	switch act.Op {
	case "race":
		src := fresh()
		raw := `{"kind":"TRANSACTION","direction":"OUTGOING","channel":"QR","amount_idr":"54000","transaction_at":"2026-09-07T10:00:00+07:00","merchant":"Warung","counterparty":null,"reference":null,"description":null,"missing_fields":[],"confidence":0.9}`
		g := &beCountingGW{raw: raw}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i := range 2 {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				errs[i] = NewProcessor(a.pool, NewExtractor(g)).Process(ctx, Payload{SourceEventID: src})
			}(i)
		}
		close(start)
		wg.Wait()
		var status string
		_ = a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&status)
		_, props, ev := a.countsFor(src)
		rep := beDBReply{Op: act.Op, Src: src, Status: status, Calls: g.calls, Props: props, Evidence: ev}
		for _, e := range errs {
			if e != nil {
				rep.Err = e.Error()
				break
			}
		}
		return rep
	case "process":
		var src string
		if act.Inactive {
			src, _ = a.newSourceFor(time.Date(2026, 9, 7, 10, 1, 0, 0, timeFixedWIB()), a.inactiveListenerID)
		} else if act.Same {
			src = fresh()
		} else {
			src = fresh()
		}
		raw := `{"kind":"TRANSACTION","direction":"OUTGOING","channel":"QR","amount_idr":"54000","transaction_at":"2026-09-07T10:00:00+07:00","merchant":"Warung","counterparty":null,"reference":null,"description":null,"missing_fields":[],"confidence":0.9}`
		switch act.Raw {
		case "own":
			raw = `{"kind":"TRANSACTION","direction":"OUTGOING","channel":"TRANSFER","amount_idr":"54000","transaction_at":"2026-09-07T10:00:00+07:00","merchant":null,"counterparty":"Tujuan 1234","reference":null,"description":null,"missing_fields":[],"confidence":0.9}`
		case "mismatch":
			raw = `{"kind":"TRANSACTION","direction":"OUTGOING","channel":"TRANSFER","amount_idr":"125000000","transaction_at":"2026-09-07T10:00:00+07:00","merchant":null,"counterparty":"Tujuan 1234","reference":null,"description":null,"missing_fields":[],"confidence":0.9}`
		case "shifted":
			raw = `{"kind":"TRANSACTION","direction":"OUTGOING","channel":"TRANSFER","amount_idr":"54000","transaction_at":"2026-09-07T23:30:00Z","merchant":null,"counterparty":"Tujuan 1234","reference":null,"description":null,"missing_fields":[],"confidence":0.9}`
		case "bad":
			raw = `{"kind":"TRANSACTION","direction":"OUTGOING","channel":"QR","amount_idr":"bad","transaction_at":null,"merchant":null,"counterparty":null,"reference":null,"description":null,"missing_fields":[],"confidence":0.9}`
		}
		g := &beCountingGW{raw: raw}
		err := NewProcessor(a.pool, NewExtractor(g)).Process(ctx, Payload{SourceEventID: src})
		var status string
		_ = a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&status)
		var reviews int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE source_event_id=$1`, src).Scan(&reviews)
		_, props, ev := a.countsFor(src)
		first := g.calls
		replayCalls := 0
		if first > 0 && !act.Inactive {
			before := g.calls
			_ = NewProcessor(a.pool, NewExtractor(g)).Process(ctx, Payload{SourceEventID: src})
			replayCalls = g.calls - before
		}
		var txStatus, txType string
		_ = a.pool.QueryRow(ctx, `SELECT t.status,t.type FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id WHERE e.source_event_id=$1 ORDER BY t.created_at DESC LIMIT 1`, src).Scan(&txStatus, &txType)
		rep := beDBReply{Op: act.Op, Src: src, Status: status, Calls: first, Replay: replayCalls, Reviews: reviews, Props: props, Evidence: ev, TxStatus: txStatus, TxType: txType}
		if err != nil {
			rep.Err = err.Error()
		}
		return rep
	case "persist":
		src := fresh()
		listener := Listener{ID: a.listenerID, HouseholdID: a.household, AccountID: a.account, TrackingPolicy: "SPENDING_ONLY", Active: true}
		if act.Mismatch {
			listener.HouseholdID = a.foreign
		}
		amount, merchant, desc := "54000", "Warung", fmt.Sprintf("Persist fixture %s", src[:13])
		at := time.Date(2026, 9, 7, 10, 0, 0, 0, time.FixedZone("WIB", 7*60*60))
		extraction := Extraction{Kind: "TRANSACTION", AmountIDR: &amount, Merchant: &merchant, Description: &desc, TransactionAt: &at, Confidence: 0.95}
		result := PolicyResult{Type: "EXPENSE", Status: "CONFIRMED", AutoConfirm: true, CategoryID: a.category}
		if act.Review {
			result.Status, result.AutoConfirm, result.ReviewType = "NEEDS_REVIEW", false, "AMBIGUOUS_CATEGORY"
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,$2,'native_tool','1','{}','VALID') ON CONFLICT(source_event_id) DO NOTHING`, src, a.listenerID); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "seed extraction: " + err.Error()}
		}
		err := proc.persist(ctx, listener, src, extraction, result, "")
		r := beDBReply{Op: act.Op, Src: src}
		if err != nil {
			r.Err = err.Error()
		}
		if err == nil && !act.Mismatch {
			var wg sync.WaitGroup
			errs := make([]error, 2)
			for i := range 2 {
				wg.Add(1)
				go func(i int) { defer wg.Done(); errs[i] = proc.persist(ctx, listener, src, extraction, result, "") }(i)
			}
			wg.Wait()
			_ = proc.persist(ctx, listener, src, extraction, result, "")
		}
		txs, props, ev := a.countsFor(src)
		r.Txs, r.Props, r.Evidence = txs, props, ev
		r.Notices = a.noticeCountFor(src)
		_ = a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&r.Status)
		if act.Mismatch {
			var ownFK, foreignEv int
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1`, src).Scan(&ownFK)
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)`, a.foreign, src).Scan(&foreignEv)
			r.Evidence = ownFK + foreignEv
			if err == nil {
				r.Err = "mismatch persist unexpectedly succeeded"
			}
		}
		return r
	case "merchant-resolve":
		cases := []string{
			"JOHN DOE BANK SYARIAH INDONESIA 1128 5635 31",
			"JOHN DOE BANK MANDIRI 1128 5635 31",
			"1128 5635 31",
			"JANE DOE BANK BCA 1128 5635 31",
			"  john   doe  ",
			"   ",
			"SARI PERMATA",
			"PAYEE DUPX",
		}
		raw := cases[act.Mode%len(cases)]
		mem, err := loadMerchantMemory(ctx, a.pool, a.household, raw)
		if err != nil {
			return beDBReply{Op: act.Op, Err: err.Error()}
		}
		tx, err := a.pool.Begin(ctx)
		if err != nil {
			return beDBReply{Op: act.Op, Err: err.Error()}
		}
		defer tx.Rollback(ctx)
		id, rerr := resolveMerchantID(ctx, tx, a.household, raw)
		needsReview, nerr := reviewdomainMerchantLink(ctx, tx, a.household, raw)
		if rerr != nil && !isMerchantProblem(rerr) {
			return beDBReply{Op: act.Op, Err: rerr.Error()}
		}
		if nerr != nil && !isMerchantProblem(nerr) {
			return beDBReply{Op: act.Op, Err: nerr.Error()}
		}
		var merchantCount int
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM merchant WHERE household_id=$1`, a.household).Scan(&merchantCount)
		r := beDBReply{Op: act.Op, Status: fmt.Sprintf("%s|%s|%v|%d", mem.MerchantID, id, needsReview, merchantCount)}
		switch act.Mode % 8 {
		case 0:
			if mem.MerchantID == "" || id == "" {
				r.Err = "bank suffix should resolve"
			}
		case 1:
			if mem.CategoryID == "" {
				r.Err = "exact alias should win"
			}
		case 2:
			if id != "" || mem.MerchantID != "" || mem.CategoryID != "" {
				r.Err = "digits-only linked"
			}
		case 3:
			if mem.MerchantID != "" {
				r.Err = "cross-household leaked"
			}
		case 4:
			if mem.MerchantID == "" || id == "" {
				r.Err = "case/spacing insensitive should resolve"
			}
		case 5:
			if id != "" || mem.MerchantID != "" {
				r.Err = "empty-normalized linked"
			}
		case 6:
			if id != "" && mem.MerchantID != "" {
				r.Err = "institution remnant linked to short merchant"
			}
		case 7:
			if needsReview {
				r.Err = "single alias hit should not need merchant review"
			}
			if id == "" {
				r.Err = "single alias hit should resolve"
			}
		}
		return r
	case "incomplete-review":
		src := fresh()
		err := proc.reviewIncompleteExtraction(ctx, a.household, src, ToolSchemaVersion, "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", partialDecision(a.household, src, Extraction{}, "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", []string{"amount"}, "test"))
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		_ = proc.reviewIncompleteExtraction(ctx, a.household, src, ToolSchemaVersion, "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", partialDecision(a.household, src, Extraction{}, "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", []string{"amount"}, "test"))
		var rt, status string
		var rawDec []byte
		_ = a.pool.QueryRow(ctx, `SELECT review_type,status,decision FROM review_item WHERE source_event_id=$1 AND review_type='DOCUMENT_EXTRACTION_LOW_CONFIDENCE'`, src).Scan(&rt, &status, &rawDec)
		var dec reviewdec.Decision
		_ = json.Unmarshal(rawDec, &dec)
		var n int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE source_event_id=$1 AND review_type='DOCUMENT_EXTRACTION_LOW_CONFIDENCE'`, src).Scan(&n)
		r := beDBReply{Op: act.Op, Src: src, Status: rt + "/" + status + "/" + dec.ReasonCode + "/" + dec.Subject.ID, Reviews: n}
		if dec.Subject.ID != src || dec.ReasonCode != "DOCUMENT_EXTRACTION_LOW_CONFIDENCE" || len(dec.MissingFacts) == 0 {
			r.Err = fmt.Sprintf("stored decision incomplete %+v subject=%s", dec, src)
		}
		return r
	case "schema-failure":
		src := fresh()
		err := proc.persistExtractionFailure(ctx, src, a.listenerID, "stub", "INVALID", "REPAIR")
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		_ = proc.persistExtractionFailure(ctx, src, a.listenerID, "stub", "INVALID", "REPAIR")
		var status string
		var reviews, actions int
		var reason string
		_ = a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&status)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE source_event_id=$1`, src).Scan(&reviews)
		_ = a.pool.QueryRow(ctx, `SELECT count(*),COALESCE(max(metadata_json->>'reason'),'') FROM integration_action WHERE household_id=$1 AND integration_type='SOURCE_PROCESSING' AND action_type='SOURCE_FAILED' AND status='OPEN' AND dedupe_key=$2`, a.household, src).Scan(&actions, &reason)
		if status != "FAILED" || reviews != 0 || actions != 1 || reason != "INVALID" {
			return beDBReply{Op: act.Op, Src: src, Status: status, Reviews: reviews, Err: fmt.Sprintf("status=%s reviews=%d actions=%d reason=%s", status, reviews, actions, reason)}
		}
		return beDBReply{Op: act.Op, Src: src, Status: status}
	case "terminal-failure":
		src := fresh()
		_ = proc.persistExtractionFailure(ctx, src, a.listenerID, "stub", "TRANSPORT_FAILED", "RETRY")
		var before int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.household, src).Scan(&before)
		tx, err := a.pool.Begin(ctx)
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		termErr := proc.TerminalFailureTx(ctx, tx, src)
		_ = tx.Commit(ctx)
		if termErr != nil {
			return beDBReply{Op: act.Op, Src: src, Err: termErr.Error()}
		}
		var after int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.household, src).Scan(&after)
		var status string
		_ = a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&status)
		if before != 0 || after != 1 {
			return beDBReply{Op: act.Op, Src: src, Status: status, Err: fmt.Sprintf("retryable announced early before=%d after=%d", before, after)}
		}
		tx2, _ := a.pool.Begin(ctx)
		_ = proc.TerminalFailureTx(ctx, tx2, src)
		_ = tx2.Commit(ctx)
		var again int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.household, src).Scan(&again)
		if again != 1 {
			return beDBReply{Op: act.Op, Src: src, Status: status, Err: "terminal replay duplicated"}
		}
		return beDBReply{Op: act.Op, Src: src, Status: status}
	case "complete":
		src := fresh()
		if _, err := a.pool.Exec(ctx, `INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,$2,'native_tool','1','{}','VALID') ON CONFLICT(source_event_id) DO NOTHING`, src, a.listenerID); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "seed extraction: " + err.Error()}
		}
		if act.Mode == 7 {
			if err := proc.reviewIncompleteExtraction(ctx, a.household, src, ToolSchemaVersion, "UNKNOWN_BANK_TEMPLATE", partialDecision(a.household, src, Extraction{}, "UNKNOWN_BANK_TEMPLATE", []string{"amount"}, "test")); err != nil {
				return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
			}
			var closedID string
			_ = a.pool.QueryRow(ctx, `SELECT id FROM review_item WHERE source_event_id=$1 ORDER BY created_at DESC LIMIT 1`, src).Scan(&closedID)
			_, _ = a.pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='IGNORE' WHERE id=$1`, closedID)
			amount, at := "54000", "2026-09-07T10:00:00+07:00"
			payload := Payload{SourceEventID: src, ReviewID: closedID, AmountIDR: &amount, TransactionAt: &at, UserID: a.user}
			_ = proc.Complete(ctx, payload)
			var props int
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1`, src).Scan(&props)
			var txCount int
			_, _, evCount := a.countsFor(src)
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1`, src).Scan(&txCount)
			r := beDBReply{Op: act.Op, Src: src, Status: "closed", Props: props, Evidence: evCount + txCount}
			if props != 0 {
				r.Err = fmt.Sprintf("closed review created proposal props=%d", props)
			}
			return r
		}
		err := proc.reviewIncompleteExtraction(ctx, a.household, src, ToolSchemaVersion, "UNKNOWN_BANK_TEMPLATE", partialDecision(a.household, src, Extraction{}, "UNKNOWN_BANK_TEMPLATE", []string{"amount", "transaction_at"}, "test"))
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		var itemID string
		_ = a.pool.QueryRow(ctx, `SELECT id FROM review_item WHERE source_event_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		amount, at := "54000", "2026-09-07T10:00:00+07:00"
		payload := Payload{SourceEventID: src, ReviewID: itemID, AmountIDR: &amount, TransactionAt: &at, UserID: a.user}
		if act.Chat {
			payload.TelegramChatID = a.stamp
		}
		beforeNotices := a.noticeCountFor(src)
		if err = proc.Complete(ctx, payload); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		_ = proc.Complete(ctx, payload)
		var itemStatus, resolution string
		var proposals, txs2 int
		var actor string
		_ = a.pool.QueryRow(ctx, `SELECT status,resolution_action FROM review_item WHERE id=$1`, itemID).Scan(&itemStatus, &resolution)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1`, src).Scan(&proposals)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)`, a.household, src).Scan(&txs2)
		var auditCount int
		_ = a.pool.QueryRow(ctx, `SELECT count(*),COALESCE(max(actor_type),'') FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW' AND after_json->>'action'='COMPLETE_BANK_FACTS'`, itemID).Scan(&auditCount, &actor)
		auditPresent := auditCount > 0
		afterNotices := a.noticeCountFor(src)
		r := beDBReply{Op: act.Op, Src: src, Status: itemStatus + "/" + resolution, Props: proposals, Txs: txs2, Actor: actor, Audit: auditPresent}
		if itemStatus != "RESOLVED" || proposals != 1 || txs2 != 1 {
			r.Err = fmt.Sprintf("complete status=%s proposals=%d txs=%d", itemStatus, proposals, txs2)
		}
		wantActor := "USER"
		if act.Chat {
			wantActor = "TELEGRAM"
		}
		if !auditPresent || actor != wantActor {
			r.Err = fmt.Sprintf("complete audit present=%v actor=%q want %q chat=%v", auditPresent, actor, wantActor, act.Chat)
		}
		if afterNotices != beforeNotices {
			r.Err = fmt.Sprintf("complete sent loose notice before=%d after=%d", beforeNotices, afterNotices)
		}
		return r
	case "link":
		src := fresh()
		at := time.Date(2026, 9, 7, 10, 0, 0, 0, time.FixedZone("WIB", 7*60*60))
		listener := Listener{ID: a.listenerID, HouseholdID: a.household, AccountID: a.account, TrackingPolicy: "SPENDING_ONLY", Active: true}
		if _, err := a.pool.Exec(ctx, `INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,$2,'native_tool','1','{}','VALID') ON CONFLICT(source_event_id) DO NOTHING`, src, a.listenerID); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "seed extraction: " + err.Error()}
		}
		hh := a.household
		if act.Foreign {
			hh = a.foreign
		}
		var otherSrc, existing string
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, hh, fmt.Sprintf("link-%d-%s", a.stamp, src[:8]), []byte(src)).Scan(&otherSrc)
		var merchantID *string
		merchant := act.Merchant
		if merchant == "" {
			merchant = "QRIS ALFAMART " + src[:8]
		}
		if act.Mode%3 != 2 {
			var mid string
			if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, hh, merchant).Scan(&mid); err == nil {
				merchantID = &mid
			} else {
				var eid string
				if e2 := a.pool.QueryRow(ctx, `SELECT id::text FROM merchant WHERE household_id=$1 AND lower(normalized_name)=lower($2) LIMIT 1`, hh, merchant).Scan(&eid); e2 == nil {
					merchantID = &eid
				}
			}
		}
		offset := time.Duration(act.Mode%2) * 30 * time.Minute
		if act.Mode%3 == 2 {
			offset = 20 * time.Minute
		}
		linkAmount := 54000 + int64(src[0])*131 + int64(src[1])*17 + int64(act.Mode)
		linkAmountStr := fmt.Sprintf("%d", linkAmount)
		catForTx := a.category
		if act.Foreign {
			var fc string
			if err := a.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'ForeignLink',$2) RETURNING id`, hh, fmt.Sprintf("flink-%d-%s", a.stamp, src[:8])).Scan(&fc); err != nil {
				return beDBReply{Op: act.Op, Src: src, Err: "seed foreign category: " + err.Error()}
			}
			catForTx = fc
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$5,'IDR',$2,$3,$4,now()) RETURNING id`, hh, at.Add(-offset), merchantID, catForTx, linkAmount).Scan(&existing); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "seed existing tx: " + err.Error()}
		}
		_, _ = a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence) VALUES($1,$2,'RECEIPT_IMAGE',.9)`, existing, otherSrc)
		amount, merchName, desc := linkAmountStr, merchant, "Belanja"
		extraction := Extraction{Kind: "TRANSACTION", AmountIDR: &amount, Merchant: &merchName, Description: &desc, TransactionAt: &at, Confidence: 0.95}
		result := PolicyResult{Type: "EXPENSE", Status: "CONFIRMED", AutoConfirm: true, CategoryID: a.category}
		err := proc.persist(ctx, listener, src, extraction, result, "")
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		var txCount int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND amount=$2`, a.household, linkAmount).Scan(&txCount)
		var propStatus string
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE(max(proposal_status),'') FROM transaction_proposal WHERE source_event_id=$1`, src).Scan(&propStatus)
		var linked bool
		_ = a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2 AND evidence_type='BANK_EMAIL')`, existing, src).Scan(&linked)
		var reviewType, srcTxStatus string
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE((SELECT ri.review_type FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id JOIN transaction_evidence e ON e.transaction_id=t.id WHERE e.source_event_id=$1 AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY ri.created_at DESC LIMIT 1),'')`, src).Scan(&reviewType)
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE((SELECT t.status FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id WHERE e.source_event_id=$1 ORDER BY t.created_at DESC LIMIT 1),'')`, src).Scan(&srcTxStatus)
		r := beDBReply{Op: act.Op, Src: src, Status: propStatus, Txs: txCount, ReviewType: reviewType, TxStatus: srcTxStatus}
		if linked {
			r.Status = "LINKED"
		}
		if act.Foreign {
			if linked {
				r.Status = "LINKED"
			}
			return r
		}
		return r
	case "after-continuation":
		chat := a.seedBankCardChat()
		src, itemID, reqID, err := a.seedBankCardFor(true, chat)
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		var tx2, otherSrc string
		_ = a.pool.QueryRow(ctx, "INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now()) RETURNING id", a.household).Scan(&tx2)
		_ = a.pool.QueryRow(ctx, "INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id", a.household, fmt.Sprintf("aftercont-%d-%s", a.stamp, src[:8]), []byte(src)).Scan(&otherSrc)
		_, _ = a.pool.Exec(ctx, "INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')", tx2, otherSrc)
		tx, terr := a.pool.Begin(ctx)
		if terr != nil {
			return beDBReply{Op: act.Op, Src: src, Err: terr.Error()}
		}
		if err := workerTelegram.EnqueueReviewRequest(ctx, tx, tx2, "UNKNOWN_PURPOSE", chat, 0, "Perlu ditinjau"); err != nil {
			_ = tx.Rollback(ctx)
			return beDBReply{Op: act.Op, Src: src, Err: "enqueue queued card: " + err.Error()}
		}
		if err := tx.Commit(ctx); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		var liveB, waitB int
		_ = a.pool.QueryRow(ctx, "SELECT review_card_live_count($1)", chat).Scan(&liveB)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'", chat).Scan(&waitB)
		var nextReq string
		_ = a.pool.QueryRow(ctx, "SELECT r.id::text FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status='QUEUED' ORDER BY rr.created_at LIMIT 1", chat).Scan(&nextReq)
		sendsBefore := a.countChatJobs("SEND_TELEGRAM_MESSAGE", chat, reqID)
		amount, at := "54000", "2026-09-07T10:00:00+07:00"
		payload := Payload{SourceEventID: src, ReviewID: itemID, AmountIDR: &amount, TransactionAt: &at, TelegramChatID: chat}
		if err := proc.Complete(ctx, payload); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "complete first card: " + err.Error()}
		}
		var live, waiting, txs, nextPend, nextSends, oldResolved int
		_ = a.pool.QueryRow(ctx, "SELECT review_card_live_count($1)", chat).Scan(&live)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'", chat).Scan(&waiting)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM review_request_recipient WHERE review_request_id=$1 AND delivery_status='PENDING'", nextReq).Scan(&nextPend)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1", nextReq).Scan(&nextSends)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM review_request WHERE id=$1 AND status='RESOLVED'", reqID).Scan(&oldResolved)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)", a.household, src).Scan(&txs)
		sendsAfter := a.countChatJobs("SEND_TELEGRAM_MESSAGE", chat, reqID)
		nums := map[string]int{"beforeLive": liveB, "beforeWait": waitB, "live": live, "wait": waiting, "nextPend": nextPend, "nextSends": nextSends, "oldRes": oldResolved, "sendsDelta": sendsAfter - sendsBefore, "txs": txs}
		return beDBReply{Op: act.Op, Src: src, Status: fmt.Sprintf("beforeLive=%d beforeWait=%d live=%d wait=%d nextPend=%d nextSends=%d oldRes=%d sends=%d->%d txs=%d", liveB, waitB, live, waiting, nextPend, nextSends, oldResolved, sendsBefore, sendsAfter, txs), Txs: txs, Nums: nums}
	case "continuation":
		chat := a.seedBankCardChat()
		src, itemID, reqID, err := a.seedBankCardFor(act.Mode%4 == 3, chat)
		if err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		if act.Foreign {
			var tx2 string
			_ = a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now()) RETURNING id`, a.household).Scan(&tx2)
			var otherSrc string
			_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, fmt.Sprintf("cont-%d-%s", a.stamp, src[:8]), []byte(src)).Scan(&otherSrc)
			_, _ = a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, tx2, otherSrc)
			tx, terr := a.pool.Begin(ctx)
			if terr != nil {
				return beDBReply{Op: act.Op, Src: src, Err: terr.Error()}
			}
			if err := workerTelegram.EnqueueReviewRequest(ctx, tx, tx2, "UNKNOWN_PURPOSE", chat, 0, "Perlu ditinjau"); err != nil {
				_ = tx.Rollback(ctx)
				return beDBReply{Op: act.Op, Src: src, Err: "enqueue second card: " + err.Error()}
			}
			if err := tx.Commit(ctx); err != nil {
				return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
			}
		}
		var contReqID string
		var waitBefore, liveBefore int
		_ = a.pool.QueryRow(ctx, "SELECT review_card_live_count($1)", chat).Scan(&liveBefore)
		_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'", chat).Scan(&waitBefore)
		_ = a.pool.QueryRow(ctx, "SELECT r.id::text FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status='QUEUED' ORDER BY rr.created_at LIMIT 1", chat).Scan(&contReqID)
		contSendsBefore := 0
		if contReqID != "" {
			_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1", contReqID).Scan(&contSendsBefore)
		}
		var editsAtChatBefore int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, chat).Scan(&editsAtChatBefore)
		editsBefore := a.countSrcCardEdits(src)
		sendsBefore := a.countChatJobs("SEND_TELEGRAM_MESSAGE", chat, reqID)
		proc := &Processor{pool: a.pool}
		amount, at := "54000", "2026-09-07T10:00:00+07:00"
		payload := Payload{SourceEventID: src, ReviewID: itemID, AmountIDR: &amount, TransactionAt: &at, TelegramChatID: chat}
		if err := proc.Complete(ctx, payload); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "complete: " + err.Error()}
		}
		if err := proc.Complete(ctx, payload); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "complete replay: " + err.Error()}
		}
		var live, waiting, retirePending, txs int
		_ = a.pool.QueryRow(ctx, `SELECT review_card_live_count($1)`, chat).Scan(&live)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'`, chat).Scan(&waiting)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND status='PENDING' AND payload_json->>'review_request_id'=$1`, reqID).Scan(&retirePending)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)`, a.household, src).Scan(&txs)
		edits := a.countSrcCardEdits(src) - editsBefore
		var deltaEdits int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, chat).Scan(&deltaEdits)
		deltaEdits -= editsAtChatBefore
		if deltaEdits > edits {
			edits = deltaEdits
		}
		var editText string
		_ = a.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$2) OR transaction_id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)) ORDER BY created_at DESC,id DESC LIMIT 1`, chat, src).Scan(&editText)
		var dbgSent, dbgReqs int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request_recipient WHERE review_request_id=$1 AND delivery_status='SENT' AND telegram_message_id IS NOT NULL`, reqID).Scan(&dbgSent)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$1)`, src).Scan(&dbgReqs)
		var dbgRecips string
		_ = a.pool.QueryRow(ctx, `SELECT string_agg(telegram_chat_id||':'||delivery_status||':'||COALESCE(telegram_message_id::text,'null'),',') FROM review_request_recipient WHERE review_request_id=$1`, reqID).Scan(&dbgRecips)
		_ = dbgSent
		_ = dbgReqs
		sendsAfter := a.countChatJobs("SEND_TELEGRAM_MESSAGE", chat, reqID)
		nums := map[string]int{"live": live, "wait": waiting, "liveBefore": liveBefore, "waitBefore": waitBefore, "edits": edits, "sendsDelta": sendsAfter - sendsBefore, "contSendsBefore": contSendsBefore}
		if contReqID != "" {
			var cs, cp int
			_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1", contReqID).Scan(&cs)
			_ = a.pool.QueryRow(ctx, "SELECT count(*) FROM review_request_recipient WHERE review_request_id=$1 AND delivery_status='PENDING'", contReqID).Scan(&cp)
			nums["contSends"] = cs
			nums["contPend"] = cp
		}
		return beDBReply{Op: act.Op, Src: src, Status: fmt.Sprintf("live=%d wait=%d edits=%d retire=%d txs=%d sends=%d->%d sent=%d reqs=%d recips=%s text=%q", live, waiting, edits, retirePending, txs, sendsBefore, sendsAfter, dbgSent, dbgReqs, dbgRecips, editText), Txs: txs, Evidence: edits, Nums: nums}
	case "project":
		src := fresh()
		jt := "UNKNOWN_BANK_TEMPLATE"
		if act.Mode%2 == 1 {
			jt = "DOCUMENT_EXTRACTION_LOW_CONFIDENCE"
		}
		for i := 0; i < 2; i++ {
			if err := proc.reviewIncompleteExtraction(ctx, a.household, src, ToolSchemaVersion, jt, partialDecision(a.household, src, Extraction{}, jt, []string{"amount"}, "test")); err != nil {
				return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
			}
		}
		var reqs, recips, sends int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$1)`, src).Scan(&reqs)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$1)`, src).Scan(&recips)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$1))`, src).Scan(&sends)
		var inbox, dead int
		_ = a.pool.QueryRow(ctx, `SELECT count(*),(SELECT count(*) FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$1)) FROM review_item WHERE source_event_id=$1`, src).Scan(&inbox, &dead)
		var itemID string
		_ = a.pool.QueryRow(ctx, `SELECT id FROM review_item WHERE source_event_id=$1 ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		if itemID != "" {
			_, _ = a.pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='IGNORE' WHERE id=$1`, itemID)
			_, _ = a.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE review_item_id=$1`, itemID)
			tx, terr := a.pool.Begin(ctx)
			if terr == nil {
				_ = workerTelegram.ProjectReviewItem(ctx, tx, a.household, itemID, 0, "", 0)
				_ = tx.Commit(ctx)
			}
		}
		var afterReqs int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request WHERE review_item_id=$1`, itemID).Scan(&afterReqs)
		var afterRecips, afterSends int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.review_item_id=$1`, itemID).Scan(&afterRecips)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, itemID).Scan(&afterSends)
		return beDBReply{Op: act.Op, Src: src, Status: fmt.Sprintf("type=%s reqs=%d recips=%d sends=%d inbox=%d dead=%d after=%d afterRecips=%d afterSends=%d", jt, reqs, recips, sends, inbox, dead, afterReqs, afterRecips, afterSends), Reviews: inbox, Nums: map[string]int{"reqs": reqs, "recips": recips, "sends": sends, "inbox": inbox, "dead": dead, "after": afterReqs, "afterRecips": afterRecips, "afterSends": afterSends}}
	case "complete-projection":
		src := fresh()
		if _, err := a.pool.Exec(ctx, `INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,$2,'native_tool','1','{}','VALID') ON CONFLICT(source_event_id) DO NOTHING`, src, a.listenerID); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "seed extraction: " + err.Error()}
		}
		if err := proc.reviewIncompleteExtraction(ctx, a.household, src, ToolSchemaVersion, "UNKNOWN_BANK_TEMPLATE", partialDecision(a.household, src, Extraction{}, "UNKNOWN_BANK_TEMPLATE", []string{"amount", "transaction_at"}, "test")); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		var itemID, reqID string
		_ = a.pool.QueryRow(ctx, `SELECT id FROM review_item WHERE source_event_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		_ = a.pool.QueryRow(ctx, `SELECT id::text FROM review_request WHERE review_item_id=$1 ORDER BY created_at DESC LIMIT 1`, itemID).Scan(&reqID)
		if reqID == "" {
			return beDBReply{Op: act.Op, Src: src, Err: "no request seeded"}
		}
		txr, terr := a.pool.Begin(ctx)
		if terr != nil {
			return beDBReply{Op: act.Op, Src: src, Err: terr.Error()}
		}
		if _, err := txr.Exec(ctx, `UPDATE review_request_recipient SET telegram_message_id=NULL,delivery_status='SENT' WHERE review_request_id=$1`, reqID); err != nil {
			_ = txr.Rollback(ctx)
			return beDBReply{Op: act.Op, Src: src, Err: err.Error()}
		}
		_ = txr.Commit(ctx)
		var recipID string
		_ = a.pool.QueryRow(ctx, `SELECT id::text FROM review_request_recipient WHERE review_request_id=$1 LIMIT 1`, reqID).Scan(&recipID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,payload_json) VALUES('RETIRE_TELEGRAM_REVIEW_CARD',jsonb_build_object('review_request_id',$1::text,'recipient_id',$2::text,'chat_id',$3::bigint,'message_id',51,'status','RESOLVED')) ON CONFLICT DO NOTHING`, reqID, recipID, a.stamp)
		amount, at := "54000", "2026-09-07T10:00:00+07:00"
		payload := Payload{SourceEventID: src, ReviewID: itemID, AmountIDR: &amount, TransactionAt: &at, TelegramChatID: a.stamp}
		var noticesBefore int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::text=$1 AND NOT payload_json ? 'review_request_id'`, fmt.Sprint(a.stamp)).Scan(&noticesBefore)
		if err := proc.Complete(ctx, payload); err != nil {
			return beDBReply{Op: act.Op, Src: src, Err: "complete: " + err.Error()}
		}
		_ = proc.Complete(ctx, payload)
		var itemStatus, reqStatus, convState, resolution string
		var retirements, notices int
		_ = a.pool.QueryRow(ctx, `SELECT (SELECT status FROM review_item WHERE id=$1),(SELECT status FROM review_request WHERE id=$2),(SELECT state FROM review_conversation WHERE review_request_id=$2),(SELECT resolution_action FROM review_item WHERE id=$1)`, itemID, reqID).Scan(&itemStatus, &reqStatus, &convState, &resolution)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1`, reqID).Scan(&retirements)
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::text=$1 AND NOT payload_json ? 'review_request_id'`, fmt.Sprint(a.stamp)).Scan(&notices)
		notices -= noticesBefore
		return beDBReply{Op: act.Op, Src: src, Status: fmt.Sprintf("item=%s req=%s conv=%s res=%s retire=%d noticesForStamp=%d", itemStatus, reqStatus, convState, resolution, retirements, notices), Reviews: retirements}
	}
	return beDBReply{Op: act.Op}
}

func (a *beDBApp) countReqEdits(reqID string) int {
	n := 0
	_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1`, reqID).Scan(&n)
	return n
}

func (a *beDBApp) countSrcCardEdits(src string) int {
	n := 0
	_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM job j JOIN review_request r ON r.id::text=j.payload_json->>'review_request_id' WHERE j.type='EDIT_TELEGRAM_MESSAGE' AND (r.review_item_id IN (SELECT id FROM review_item WHERE source_event_id=$1) OR r.transaction_id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$1))`, src).Scan(&n)
	return n
}

func (a *beDBApp) countChatJobs(kind string, chat int64, reqID string) int {
	var n int
	_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM job WHERE type=$1 AND (payload_json->>'chat_id')::bigint=$2`, kind, chat).Scan(&n)
	return n
}

func (a *beDBApp) seedBankCardChat() int64 {
	a.mu.Lock()
	a.srcSeq++
	n := int64(a.srcSeq)
	a.mu.Unlock()
	chat := a.stamp + 1000000 + n
	_, _ = a.pool.Exec(a.bg, `UPDATE telegram_identity SET telegram_user_id=$3 WHERE household_id=$1 AND user_id=$2`, a.household, a.user, chat)
	return chat
}

func (a *beDBApp) seedBankCard(remembered bool) (string, string, string, error) {
	return a.seedBankCardFor(remembered, a.stamp)
}

func (a *beDBApp) seedBankCardFor(remembered bool, chat int64) (string, string, string, error) {
	ctx := a.bg
	src, err := a.newSource(time.Date(2026, 9, 7, 10, 1, 0, 0, time.FixedZone("WIB", 7*60*60)))
	if err != nil {
		return "", "", "", err
	}
	merchant := "Warung Contoh"
	if remembered {
		merchant = "Contoh Teringat"
		var mid string
		if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, a.household, merchant).Scan(&mid); err != nil {
			_ = a.pool.QueryRow(ctx, `SELECT id::text FROM merchant WHERE household_id=$1 AND lower(normalized_name)=lower($2) LIMIT 1`, a.household, merchant).Scan(&mid)
		}
		if mid != "" {
			_, _ = a.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) SELECT $1,$2,$3::uuid,$4::uuid,true,true ON CONFLICT DO NOTHING`, a.household, merchant, mid, a.category)
		}
	}
	extraction, _ := json.Marshal(map[string]any{"kind": "TRANSACTION", "direction": "OUTGOING", "channel": "QR", "amount_idr": nil, "transaction_at": nil, "merchant": merchant, "counterparty": nil, "reference": nil, "description": nil, "missing_fields": []string{"amount_idr", "transaction_at"}, "confidence": 0.9})
	if _, err := a.pool.Exec(ctx, `INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,$2,'native_tool',1,$3::jsonb,'VALID') ON CONFLICT(source_event_id) DO NOTHING`, src, a.listenerID, string(extraction)); err != nil {
		return src, "", "", err
	}
	decision, _ := reviewdec.Preset("UNKNOWN_BANK_TEMPLATE", "source_event", src)
	encoded, _ := decision.JSON()
	var itemID string
	if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_BANK_TEMPLATE','OPEN',$3::jsonb) RETURNING id`, a.household, src, string(encoded)).Scan(&itemID); err != nil {
		return src, "", "", err
	}
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return src, itemID, "", err
	}
	defer tx.Rollback(ctx)
	if err := workerTelegram.ProjectReviewItem(ctx, tx, a.household, itemID, 0, "", chat); err != nil {
		return src, itemID, "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return src, itemID, "", err
	}
	var reqID string
	_ = a.pool.QueryRow(ctx, `SELECT id::text FROM review_request WHERE review_item_id=$1 ORDER BY created_at DESC LIMIT 1`, itemID).Scan(&reqID)
	if reqID == "" {
		return src, itemID, "", fmt.Errorf("no request projected")
	}
	msgID := int64(90000) + a.stamp%100000 + int64(len(src))
	_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id,delivered_text) SELECT $2,r.id,rr.id,$3,$4,'Nominal' FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE r.id=$1 ON CONFLICT DO NOTHING`, reqID, a.household, chat, msgID)
	_, _ = a.pool.Exec(ctx, `UPDATE review_request_recipient SET telegram_message_id=$2,delivery_status='SENT' WHERE review_request_id=$1 AND telegram_chat_id=$3`, reqID, msgID, chat)
	return src, itemID, reqID, nil
}

func isMerchantProblem(err error) bool { return reviewdomain.IsMerchantLinkProblem(err) }

func reviewdomainMerchantLink(ctx context.Context, tx pgx.Tx, hh, raw string) (bool, error) {
	return reviewdomain.MerchantLinkNeedsReview(ctx, tx, hh, raw)
}

func beDBJudge(a *beDBApp, st *beDBState, act beDBAction, r beDBReply, solo bool) error {
	if act.Op == "continuation" {
		if r.Err != "" {
			if solo {
				return tearhost.Assert("db-continuation-ok", r.Err+" "+r.Status)
			}
			return nil
		}
		if !solo {
			return nil
		}
		if r.Txs != 1 {
			return tearhost.Assert("db-continuation-one-tx", r.Status)
		}
		if r.Evidence == 0 {
			return tearhost.Assert("db-continuation-edits-in-place", r.Status)
		}
		if act.Foreign {
			n := r.Nums
			if n["liveBefore"] < 1 || n["waitBefore"] < 1 {
				return tearhost.Assert("db-continuation-one-live-card", r.Status)
			}
			released := n["wait"] == 0 && n["contPend"] == 1 && n["contSends"] == n["contSendsBefore"]+1
			stillWaiting := n["wait"] == 1 && n["contPend"] == 0
			demoted := n["wait"] == n["waitBefore"] && n["contSends"] == n["contSendsBefore"]
			if n["live"] != 1 {
				return tearhost.Assert("db-continuation-one-live-card", r.Status)
			}
			if !released && !stillWaiting && !demoted {
				return tearhost.Assert("db-continuation-displaced-accounted", r.Status)
			}
			if n["live"]+n["wait"] > 3 {
				return tearhost.Assert("db-continuation-card-conservation", r.Status)
			}
			if n["contSends"] > n["contSendsBefore"]+1 {
				return tearhost.Assert("db-continuation-displaced-accounted", r.Status)
			}
		}
		if strings.Contains(r.Status, "retire=") && !strings.Contains(r.Status, "retire=0") {
			return tearhost.Assert("db-continuation-no-pending-retire", r.Status)
		}
		return nil
	}
	if act.Op == "project" {
		if !solo {
			return nil
		}
		if r.Err != "" {
			return tearhost.Assert("db-project-ok", r.Err)
		}
		if strings.Contains(r.Status, "type=UNKNOWN_BANK_TEMPLATE") {
			if r.Nums["reqs"] != 1 || r.Nums["recips"] != 1 || r.Nums["sends"] > 1 {
				return tearhost.Assert("db-project-household-one-each", r.Status)
			}
			if r.Nums["sends"] == 0 && r.Nums["recips"] != 1 {
				return tearhost.Assert("db-project-household-one-each", r.Status)
			}
			if r.Nums["sends"] == 0 && r.Nums["afterSends"] != 0 {
				return tearhost.Assert("db-project-resolved-not-reprojected", r.Status)
			}
			if r.Nums["after"] != 1 || r.Nums["afterRecips"] != r.Nums["recips"] || r.Nums["afterSends"] != r.Nums["sends"] {
				return tearhost.Assert("db-project-resolved-not-reprojected", r.Status)
			}
		}
		if strings.Contains(r.Status, "type=DOCUMENT_EXTRACTION_LOW_CONFIDENCE") {
			if !strings.Contains(r.Status, "inbox=1") || !strings.Contains(r.Status, "dead=0") {
				return tearhost.Assert("db-project-incomplete-inbox-no-dead-card", r.Status)
			}
		}
		return nil
	}
	if act.Op == "after-continuation" {
		if !solo {
			return nil
		}
		if r.Err != "" {
			return tearhost.Assert("db-after-continuation-ok", r.Err+" "+r.Status)
		}
		n := r.Nums
		if n["beforeLive"] < 1 || n["beforeWait"] < 1 {
			return tearhost.Assert("db-after-continuation-seeded-queued", r.Status)
		}
		if n["oldRes"] != 1 || n["txs"] != 1 {
			return tearhost.Assert("db-after-continuation-first-closes", r.Status)
		}
		if n["nextPend"] != 1 || n["live"] != 1 || n["wait"] > n["beforeWait"] {
			return tearhost.Assert("db-after-continuation-next-becomes-live", r.Status)
		}
		if n["nextSends"] != 1 || n["sendsDelta"] != 1 {
			return tearhost.Assert("db-after-continuation-next-delivered-once", r.Status)
		}
		return nil
	}
	if act.Op == "complete-projection" {
		if !solo {
			return nil
		}
		if r.Err != "" {
			return tearhost.Assert("db-complete-projection-ok", r.Err)
		}
		if !strings.Contains(r.Status, "item=RESOLVED") || !strings.Contains(r.Status, "req=RESOLVED") || !strings.Contains(r.Status, "conv=RESOLVED") {
			return tearhost.Assert("db-complete-resolves-projection", r.Status)
		}
		if !strings.Contains(r.Status, "res=COMPLETE_BANK_FACTS") {
			return tearhost.Assert("db-complete-resolution-action", r.Status)
		}
		if r.Reviews != 1 {
			return tearhost.Assert("db-complete-retire-once", r.Status)
		}
		if !strings.Contains(r.Status, "noticesForStamp=0") {
			return tearhost.Assert("db-complete-no-loose-notice", r.Status)
		}
		return nil
	}
	if act.Op == "persist" && act.Mismatch {
		if r.Err == "" {
			return tearhost.Assert("db-persist-mismatch-errors", "mismatch persist succeeded")
		}
		if !strings.Contains(r.Err, "household mismatch") {
			return tearhost.Assert("db-persist-mismatch-errors", r.Err)
		}
		if r.Src != "" {
			var ev, props, txOwn, txForeign int
			_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1`, r.Src).Scan(&ev)
			_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1`, r.Src).Scan(&props)
			_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)`, a.household, r.Src).Scan(&txOwn)
			_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)`, a.foreign, r.Src).Scan(&txForeign)
			if ev != 0 || props != 0 || txOwn != 0 || txForeign != 0 {
				return tearhost.Assert("db-persist-mismatch-no-writes", fmt.Sprintf("ev=%d props=%d own=%d foreign=%d src=%s", ev, props, txOwn, txForeign, r.Src))
			}
		}
		return nil
	}
	if act.Op == "process" && act.Inactive {
		if r.Err != "" {
			return tearhost.Assert("db-inactive-listener", fmt.Sprintf("err=%s status=%s calls=%d", r.Err, r.Status, r.Calls))
		}
		if r.Calls != 0 || r.Status != "IGNORED" {
			return tearhost.Assert("db-inactive-listener", fmt.Sprintf("status=%s calls=%d", r.Status, r.Calls))
		}
		return nil
	}
	if r.Err != "" {
		name := "db-" + act.Op + "-ok"
		if act.Op == "merchant-resolve" {
			return tearhost.Assert("db-merchant-identity", fmt.Sprintf("mode=%d err=%s", act.Mode, r.Err))
		}
		if act.Op == "process" && act.Same {
			return tearhost.Assert("db-process-shared-source-once", fmt.Sprintf("err=%s status=%s", r.Err, r.Status))
		}
		if act.Op == "race" {
			return tearhost.Assert("db-process-shared-source-once", fmt.Sprintf("err=%s status=%s calls=%d props=%d", r.Err, r.Status, r.Calls, r.Props))
		}
		if act.Op == "link" && act.Mode%3 == 2 && !act.Foreign {
			return tearhost.Assert("db-link-weak-possible-duplicate", fmt.Sprintf("err=%s status=%s review=%s tx=%s txs=%d", r.Err, r.Status, r.ReviewType, r.TxStatus, r.Txs))
		}
		if act.Op == "link" && act.Mode%3 != 2 && !act.Foreign {
			return tearhost.Assert("db-link-strong-links", fmt.Sprintf("err=%s status=%s txs=%d", r.Err, r.Status, r.Txs))
		}
		return tearhost.Assert(name, fmt.Sprintf("op=%s err=%s status=%s src=%s", act.Op, r.Err, r.Status, r.Src))
	}
	switch act.Op {
	case "race":
		txs, _, _ := a.countsFor(r.Src)
		if r.Props != 1 || txs != 1 {
			return tearhost.Assert("db-process-shared-source-once", fmt.Sprintf("props=%d txs=%d ev=%d calls=%d status=%s", r.Props, txs, r.Evidence, r.Calls, r.Status))
		}
	case "process":
		if act.Inactive {
			return nil
		}
		if act.Raw == "bad" && !act.Same {
			var srcStatus string
			var revCount, actCount int
			var reason string
			if r.Src != "" {
				_ = a.pool.QueryRow(a.bg, `SELECT processing_status FROM source_event WHERE id=$1`, r.Src).Scan(&srcStatus)
				_ = a.pool.QueryRow(a.bg, `SELECT count(*) FROM review_item WHERE source_event_id=$1`, r.Src).Scan(&revCount)
				_ = a.pool.QueryRow(a.bg, `SELECT count(*),COALESCE(max(metadata_json->>'reason'),'') FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.household, r.Src).Scan(&actCount, &reason)
			}
			if r.Calls != 2 || srcStatus != "FAILED" || revCount != 0 || actCount != 1 || reason != "INVALID" {
				return tearhost.Assert("db-process-schema-failure", fmt.Sprintf("calls=%d srcStatus=%s reviews=%d actions=%d reason=%s errSrc=%s", r.Calls, srcStatus, revCount, actCount, reason, r.Src))
			}
			return nil
		}
		if act.Raw == "own" && !act.Same {
			if r.TxStatus != "CONFIRMED" || r.TxType != "TRANSFER" {
				return tearhost.Assert("db-evidence-gate-supported-confirms", fmt.Sprintf("src=%s txStatus=%q txType=%q status=%q err=%s", r.Src, r.TxStatus, r.TxType, r.Status, r.Err))
			}
			return nil
		}
		if (act.Raw == "mismatch" || act.Raw == "shifted") && !act.Same {
			var status, reviewType string
			if r.Src != "" {
				_ = a.pool.QueryRow(a.bg, `SELECT t.status FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id WHERE e.source_event_id=$1 ORDER BY t.created_at DESC LIMIT 1`, r.Src).Scan(&status)
				_ = a.pool.QueryRow(a.bg, `SELECT COALESCE((SELECT ri.review_type FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id JOIN transaction_evidence e ON e.transaction_id=t.id WHERE e.source_event_id=$1 AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY ri.created_at DESC LIMIT 1),'')`, r.Src).Scan(&reviewType)
			}
			if status == "" {
				return tearhost.Assert("db-evidence-gate-reviews", fmt.Sprintf("src=%s status=%q", r.Src, status))
			}
			if status != "NEEDS_REVIEW" {
				return tearhost.Assert("db-evidence-gate-reviews", fmt.Sprintf("src=%s status=%q", r.Src, status))
			}
			if reviewType != "DOCUMENT_EXTRACTION_LOW_CONFIDENCE" {
				return tearhost.Assert("db-evidence-gate-review-reason", fmt.Sprintf("src=%s review=%q want DOCUMENT_EXTRACTION_LOW_CONFIDENCE", r.Src, reviewType))
			}
		}
		if act.Raw != "bad" && r.Replay != 0 {
			return tearhost.Assert("db-process-replay-once", fmt.Sprintf("replayCalls=%d raw=%s", r.Replay, act.Raw))
		}
		if act.Same && r.Props > 1 {
			return tearhost.Assert("db-process-shared-source-once", fmt.Sprintf("props=%d", r.Props))
		}
	case "persist":
		if !act.Review && r.Txs != 1 {
			return tearhost.Assert("db-persist-exactly-one", fmt.Sprintf("txs=%d props=%d ev=%d", r.Txs, r.Props, r.Evidence))
		}
		if !act.Review && !act.Mismatch && r.Evidence == 1 && r.Notices == 0 {
			return tearhost.Assert("db-persist-notice-once", "auto-confirm sent no notice")
		}
		if !act.Review && !act.Mismatch && r.Notices > 1 {
			return tearhost.Assert("db-persist-notice-once", fmt.Sprintf("notices=%d want exactly 1 recipient", r.Notices))
		}
		if act.Review && r.Notices > 0 {
			return tearhost.Assert("db-persist-review-no-notice", fmt.Sprintf("notices=%d", r.Notices))
		}
	case "complete":
		if act.Mode == 7 {
			if r.Props != 0 {
				return tearhost.Assert("db-complete-closed-no-write", fmt.Sprintf("props=%d", r.Props))
			}
			return nil
		}
		if r.Props != 1 || r.Txs != 1 {
			return tearhost.Assert("db-complete-once", fmt.Sprintf("props=%d txs=%d", r.Props, r.Txs))
		}
		wantActor := "USER"
		if act.Chat {
			wantActor = "TELEGRAM"
		}
		if !r.Audit || r.Actor != wantActor {
			return tearhost.Assert("db-complete-actor", fmt.Sprintf("audit=%v actor=%q want %q", r.Audit, r.Actor, wantActor))
		}
	case "link":
		if act.Foreign && r.Status == "LINKED" {
			return tearhost.Assert("db-link-foreign-never-links", r.Status)
		}
		if !act.Foreign && act.Mode%3 != 2 {
			if r.Status != "LINKED" && r.Status != "MERGED" {
				return tearhost.Assert("db-link-strong-links", fmt.Sprintf("status=%s txs=%d", r.Status, r.Txs))
			}
			if r.Txs != 1 {
				return tearhost.Assert("db-link-strong-no-duplicate", fmt.Sprintf("txs=%d status=%s", r.Txs, r.Status))
			}
		}
		if !act.Foreign && act.Mode%3 == 2 {
			if r.Status == "MERGED" || r.Status == "LINKED" || r.ReviewType != "POSSIBLE_DUPLICATE" || r.TxStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("db-link-weak-possible-duplicate", fmt.Sprintf("status=%s review=%s tx=%s txs=%d", r.Status, r.ReviewType, r.TxStatus, r.Txs))
			}
		}
	}
	return nil
}

func beDBCheck(w *tearhost.World) error {
	a := w.App.(*beDBApp)
	ctx := a.bg
	var leak int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id IN (SELECT id FROM source_event WHERE household_id=$2))`, a.foreign, a.household).Scan(&leak)
	if leak != 0 {
		return tearhost.Assert("db-household-isolation", fmt.Sprintf("leak=%d", leak))
	}
	return nil
}
