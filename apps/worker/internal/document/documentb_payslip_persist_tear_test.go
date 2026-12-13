package document

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(dbPayslipPersistDef())
}

type dbPPApp struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	trial   testsupport.Trial
	heading int64
	mu      sync.Mutex
}

type dbPPState struct {
	N int `json:"n"`
}

type dbPPAction struct {
	Op      string `json:"op"`
	Scen    string `json:"scen"`
	Resolve string `json:"resolve"`
	NetEq   bool   `json:"netEq"`
}

type dbPPReply struct {
	Op         string   `json:"op"`
	Scen       string   `json:"scen"`
	Err        string   `json:"err,omitempty"`
	Reviews    int      `json:"reviews"`
	Incomes    int      `json:"incomes"`
	Events     int      `json:"events"`
	Jobs       int      `json:"jobs"`
	DocStatus  string   `json:"docStatus,omitempty"`
	SrcStatus  string   `json:"srcStatus,omitempty"`
	KnownAmt   string   `json:"knownAmt,omitempty"`
	KnownMerch string   `json:"knownMerch,omitempty"`
	KnownPer   string   `json:"knownPer,omitempty"`
	KnownDate  bool     `json:"knownDate"`
	Why        string   `json:"why,omitempty"`
	Actions    []string `json:"actions,omitempty"`
	Invalid    int      `json:"invalid"`
	GWCalls    int      `json:"gwCalls"`
}

func (a *dbPPApp) unique(prefix string) string {
	n := atomic.AddInt64(&a.heading, 1)
	return fmt.Sprintf("%s-%d-%d", prefix, n, time.Now().UnixNano())
}

func (a *dbPPApp) household(label string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, a.unique(label)).Scan(&id)
	return id, err
}

func (a *dbPPApp) user(hh string) (string, error) {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','test-only-hash') RETURNING id`, a.unique("dbpp")+"@example.test").Scan(&id); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hh, id); err != nil {
		return "", err
	}
	return id, nil
}

type dbPPDoc struct {
	HH, User, Source, Document, PrimaryID string
}

func (a *dbPPApp) seedDoc(withPrimary bool, employer string) (*dbPPDoc, error) {
	f := &dbPPDoc{}
	var err error
	if f.HH, err = a.household("Payslip persist"); err != nil {
		return nil, err
	}
	if f.User, err = a.user(f.HH); err != nil {
		return nil, err
	}
	if withPrimary {
		if err := a.pool.QueryRow(a.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,$3,$4,true) RETURNING id::text`, f.HH, f.User, employer, strings.ToLower(employer)).Scan(&f.PrimaryID); err != nil {
			return nil, err
		}
	}
	ext := a.unique("payslip")
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.HH, ext, []byte(ext)).Scan(&f.Source); err != nil {
		return nil, err
	}
	var attach string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.HH, []byte(a.unique("hash")), a.unique("test/payslip")+".jpg").Scan(&attach); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','PAYSLIP') RETURNING id`, f.HH, f.Source, attach).Scan(&f.Document); err != nil {
		return nil, err
	}
	return f, nil
}

func (a *dbPPApp) counts(f *dbPPDoc) dbPPReply {
	r := dbPPReply{}
	if err := a.pool.QueryRow(a.ctx, `SELECT
		(SELECT count(*) FROM review_item WHERE document_id=$2::uuid AND status IN ('OPEN','PENDING_SEND')),
		(SELECT count(*) FROM transaction WHERE household_id=$1::uuid AND type='INCOME' AND status='CONFIRMED'),
		(SELECT count(*) FROM salary_event WHERE household_id=$1::uuid AND status='CONFIRMED'),
		(SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1::text)`,
		f.HH, f.Document).Scan(&r.Reviews, &r.Incomes, &r.Events, &r.Jobs); err != nil {
		r.Err = err.Error()
	}
	_ = a.pool.QueryRow(a.ctx, `SELECT d.status,s.processing_status FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, f.Document).Scan(&r.DocStatus, &r.SrcStatus)
	return r
}

type dbPPInvalidGW struct{ calls int }

func (g *dbPPInvalidGW) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.calls++
	if len(tools) != 1 {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected payslip tools")
	}
	switch tools[0].Name {
	case "extract_payslip":
		return gateway.ToolCall{Name: tools[0].Name, Arguments: json.RawMessage(`{"period":"2026-09","employer":"Employer","gross_pay":null,"allowances":[],"deductions":[],"other_components":[],"net_pay":"invalid","currency":"IDR","pay_date":null,"confidence":0.3}`)}, gateway.Metadata{Model: "test-model"}, nil
	case "repair_payslip_fields":
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("repair unavailable")
	default:
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected payslip tool: %s", tools[0].Name)
	}
}

func dbPayslipPersistDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-payslip-persist",
			Description: "payslip persist: primary/no-primary, quality-only, held arithmetic, uncheckable salary match, conflicting event, invalid machine output",
			MaxSteps:    6,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &dbPPState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			cfg, err := pgxpool.ParseConfig(url)
			if err != nil {
				return nil, err
			}
			cfg.MaxConns = 4
			pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
			if err != nil {
				return nil, err
			}
			trial := testsupport.NewTrial(ctx, "documentb-payslip-persist")
			return &dbPPApp{ctx: context.Background(), pool: pool, trial: trial, heading: trial.Stamp}, nil
		},
		Close: func(app any) error {
			app.(*dbPPApp).pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			mk := func(weight int, extra ...tearhost.GenField) tearhost.Choice {
				fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst("persist")}}
				fs = append(fs, extra...)
				return tearhost.Generated("persist", tearhost.GObject(fs...), weight)
			}
			f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
			return []tearhost.Choice{
				mk(3, f("scen", tearhost.GElement("first", "quality", "held", "conflict", "invalid")),
					f("resolve", tearhost.GElement("none", "resolve")),
					f("netEq", tearhost.GBool())),
				mk(2, f("scen", tearhost.GElement("uncheckable")),
					f("resolve", tearhost.GConst("none")),
					f("netEq", tearhost.GBool())),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbPPAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*dbPPApp)
			app.mu.Lock()
			defer app.mu.Unlock()
			r := dbPPDo(app, a)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: func(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var a dbPPAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r dbPPReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			return dbPPJudge(a, r)
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbPPJudge(a dbPPAction, r dbPPReply) error {
	eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
	switch a.Scen {
	case "first":
		if a.Resolve == "none" {
			if err := eq("payslip-first-held-review", r.Reviews, 1); err != nil {
				return err
			}
			if err := eq("payslip-first-no-income", r.Incomes, 0); err != nil {
				return err
			}
			if err := eq("payslip-first-known-amount", r.KnownAmt, "16000000"); err != nil {
				return err
			}
			if err := eq("payslip-first-known-merchant", r.KnownMerch, "Employer"); err != nil {
				return err
			}
			if err := eq("payslip-first-known-period", r.KnownPer, "2026-09"); err != nil {
				return err
			}
			if err := eq("payslip-first-known-date", r.KnownDate, true); err != nil {
				return err
			}
			return nil
		}
		if err := eq("payslip-first-resolved-reviews", r.Reviews, 0); err != nil {
			return err
		}
		if err := eq("payslip-first-resolved-income", r.Incomes, 1); err != nil {
			return err
		}
		if err := eq("payslip-first-resolved-event", r.Events, 1); err != nil {
			return err
		}
		return eq("payslip-first-cycle-job", r.Jobs, 1)
	case "quality":
		if err := eq("payslip-quality-no-review", r.Reviews, 0); err != nil {
			return err
		}
		if err := eq("payslip-quality-income", r.Incomes, 1); err != nil {
			return err
		}
		return eq("payslip-quality-event", r.Events, 1)
	case "held":
		if a.Resolve == "none" {
			if err := eq("payslip-held-review", r.Reviews, 1); err != nil {
				return err
			}
			found := false
			for _, x := range r.Actions {
				if x == "HOUSEHOLD_POLICY" {
					found = true
				}
			}
			return eq("payslip-held-offers-policy", found, true)
		}
		if err := eq("payslip-held-resolved-event", r.Events, 1); err != nil {
			return err
		}
		return eq("payslip-held-cycle-job", r.Jobs, 1)
	case "uncheckable":
		if a.NetEq {
			if err := eq("payslip-uncheckable-match-no-review", r.Reviews, 0); err != nil {
				return err
			}
			if err := eq("payslip-uncheckable-match-event", r.Events, 1); err != nil {
				return err
			}
			return nil
		}
		if err := eq("payslip-uncheckable-diff-review", r.Reviews, 1); err != nil {
			return err
		}
		if err := eq("payslip-uncheckable-diff-noevent", r.Events, 0); err != nil {
			return err
		}
		return eq("payslip-uncheckable-why", r.Why, "the payslip's layout cannot be checked arithmetically and its net pay differs from the last recorded salary")
	case "conflict":
		if err := eq("payslip-conflict-review", r.Reviews, 1); err != nil {
			return err
		}
		if err := eq("payslip-conflict-single-income", r.Incomes, 1); err != nil {
			return err
		}
		return eq("payslip-conflict-doc-review", r.DocStatus, "NEEDS_REVIEW")
	case "invalid":
		if err := eq("payslip-invalid-doc-failed", r.DocStatus, "FAILED"); err != nil {
			return err
		}
		if err := eq("payslip-invalid-source-failed", r.SrcStatus, "FAILED"); err != nil {
			return err
		}
		if err := eq("payslip-invalid-no-review", r.Reviews, 0); err != nil {
			return err
		}
		if err := eq("payslip-invalid-extraction-kept", r.Invalid, 1); err != nil {
			return err
		}
		return eq("payslip-invalid-repair-attempted", r.GWCalls, 2)
	}
	return nil
}

func dbPPDo(app *dbPPApp, a dbPPAction) dbPPReply {
	r := dbPPReply{Op: a.Op, Scen: a.Scen}
	ctx := app.ctx
	proc := &Processor{pool: app.pool}
	switch a.Scen {
	case "first":
		f, err := app.seedDoc(false, "Employer")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		date := "2026-09-25"
		slip := payslipExtraction{Period: "2026-09", Employer: "Employer", NetPay: "16000000", Currency: "IDR", PayDate: &date, Confidence: .21}
		at, per, arith, verr := validatePayslip(slip, dbReceived)
		if verr != nil || arith {
			r.Err = "validate"
			return r
		}
		if err := proc.persistPayslip(ctx, f.Document, f.HH, f.Source, slip, "test-model", at, per.Format("2006-01"), true, arith); err != nil {
			r.Err = err.Error()
			return r
		}
		r = app.counts(f)
		r.Op, r.Scen = a.Op, a.Scen
		var itemID, proposalID string
		_ = app.pool.QueryRow(ctx, `SELECT id::text,proposal_id::text,decision->'knownFacts'->>'amount_idr',decision->'knownFacts'->>'merchant',decision->'knownFacts'->>'payroll_period',(decision->'knownFacts'->>'transaction_at' IS NOT NULL AND decision->'knownFacts'->>'transaction_at'<>'') FROM review_item WHERE document_id=$1`, f.Document).Scan(&itemID, &proposalID, &r.KnownAmt, &r.KnownMerch, &r.KnownPer, &r.KnownDate)
		if a.Resolve == "resolve" {
			tx, terr := app.pool.Begin(ctx)
			if terr != nil {
				r.Err = terr.Error()
				return r
			}
			defer tx.Rollback(ctx)
			if _, rerr := reviewdomain.ResolvePayslipProposal(ctx, tx, reviewdomain.PayslipCommand{HouseholdID: f.HH, UserID: f.User, ReviewItemID: itemID, ProposalID: proposalID, SourceEventID: f.Source, DocumentID: f.Document, Action: "PRIMARY_SALARY", Choice: "PRIMARY_SALARY"}); rerr != nil {
				r.Err = rerr.Error()
				return r
			}
			if cerr := tx.Commit(ctx); cerr != nil {
				r.Err = cerr.Error()
				return r
			}
			r = app.counts(f)
			r.Op, r.Scen = a.Op, a.Scen
		}
		return r
	case "quality":
		f, err := app.seedDoc(true, "Existing")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		date := "2026-09-25"
		slip := payslipExtraction{Period: "2026-09", Employer: "Employer", NetPay: "16000000", Currency: "IDR", PayDate: &date, Confidence: .21}
		at, per, arith, verr := validatePayslip(slip, dbReceived)
		if verr != nil || arith {
			r.Err = "validate"
			return r
		}
		if err := proc.persistPayslip(ctx, f.Document, f.HH, f.Source, slip, "test-model", at, per.Format("2006-01"), true, arith); err != nil {
			r.Err = err.Error()
			return r
		}
		r = app.counts(f)
		r.Op, r.Scen = a.Op, a.Scen
		return r
	case "held":
		f, err := app.seedDoc(true, "PT Contoh")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		date, gross := "2026-09-25", "10000000"
		slip := payslipExtraction{Period: "2026-09", Employer: "PT Contoh", GrossPay: &gross, NetPay: "8500000", Currency: "IDR", PayDate: &date, Confidence: .97}
		at, per, arith, verr := validatePayslip(slip, dbReceived)
		if verr != nil || arith {
			r.Err = "validate"
			return r
		}
		if err := proc.persistPayslip(ctx, f.Document, f.HH, f.Source, slip, "test-model", at, per.Format("2006-01"), false, arith); err != nil {
			r.Err = err.Error()
			return r
		}
		r = app.counts(f)
		r.Op, r.Scen = a.Op, a.Scen
		var itemID, proposalID string
		_ = app.pool.QueryRow(ctx, `SELECT id::text,proposal_id::text,ARRAY(SELECT jsonb_array_elements_text(decision->'allowedActions')) FROM review_item WHERE document_id=$1`, f.Document).Scan(&itemID, &proposalID, &r.Actions)
		if a.Resolve == "resolve" {
			tx, terr := app.pool.Begin(ctx)
			if terr != nil {
				r.Err = terr.Error()
				return r
			}
			defer tx.Rollback(ctx)
			if _, rerr := reviewdomain.ResolvePayslipProposal(ctx, tx, reviewdomain.PayslipCommand{HouseholdID: f.HH, UserID: f.User, ReviewItemID: itemID, ProposalID: proposalID, SourceEventID: f.Source, DocumentID: f.Document, Action: "HOUSEHOLD_POLICY", Choice: "HOUSEHOLD_POLICY"}); rerr != nil {
				r.Err = rerr.Error()
				return r
			}
			if cerr := tx.Commit(ctx); cerr != nil {
				r.Err = cerr.Error()
				return r
			}
			r = app.counts(f)
			r.Op, r.Scen = a.Op, a.Scen
			var ev int
			_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM salary_event WHERE household_id=$1 AND salary_source_id=$2::uuid AND payroll_period='2026-09-01' AND status='CONFIRMED'`, f.HH, f.PrimaryID).Scan(&ev)
			r.Events = ev
		}
		return r
	case "uncheckable":
		f, err := app.seedDoc(true, "PT Contoh")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		var prevTx string
		if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,'IDR','2026-08-25 12:00+07',now()) RETURNING id::text`, f.HH).Scan(&prevTx); err != nil {
			r.Err = err.Error()
			return r
		}
		if _, err := app.pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,'2026-08-01','2026-08-25',8500000,'IDR',$3,'CONFIRMED',$4)`, f.PrimaryID, f.HH, prevTx, f.Source); err != nil {
			r.Err = err.Error()
			return r
		}
		date, gross := "2026-09-25", "10000000"
		net := "8600000"
		if a.NetEq {
			net = "8500000"
		}
		slip := payslipExtraction{Period: "2026-09", Employer: "PT  Contoh", GrossPay: &gross, OtherComponents: []moneyLine{{Name: "Saldo dompet", Amount: "400000"}}, NetPay: net, Currency: "IDR", PayDate: &date, Confidence: .97}
		at, per, arith, verr := validatePayslip(slip, dbReceived)
		if verr != nil || arith {
			r.Err = "validate"
			return r
		}
		if err := proc.persistPayslip(ctx, f.Document, f.HH, f.Source, slip, "test-model", at, per.Format("2006-01"), payslipAutoConfirmable(slip, arith), arith); err != nil {
			r.Err = err.Error()
			return r
		}
		r = app.counts(f)
		r.Op, r.Scen = a.Op, a.Scen
		var ev int
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM salary_event WHERE household_id=$1 AND salary_source_id=$2::uuid AND payroll_period='2026-09-01' AND status='CONFIRMED'`, f.HH, f.PrimaryID).Scan(&ev)
		r.Events = ev
		_ = app.pool.QueryRow(ctx, `SELECT COALESCE((SELECT decision->>'whyNotAutoConfirm' FROM review_item WHERE document_id=$1::uuid),'')`, f.Document).Scan(&r.Why)
		return r
	case "conflict":
		f, err := app.seedDoc(true, "Existing")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		date := "2026-09-25"
		first := payslipExtraction{Period: "2026-09", Employer: "Employer", NetPay: "16000000", Currency: "IDR", PayDate: &date, Confidence: .9}
		at, per, arith, verr := validatePayslip(first, dbReceived)
		if verr != nil {
			r.Err = verr.Error()
			return r
		}
		if err := proc.persistPayslip(ctx, f.Document, f.HH, f.Source, first, "test-model", at, per.Format("2006-01"), true, arith); err != nil {
			r.Err = err.Error()
			return r
		}
		ext2 := app.unique("payslip-conflict")
		var src2, att2, doc2 string
		if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.HH, ext2, []byte(ext2)).Scan(&src2); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.HH, []byte(app.unique("hash")), app.unique("test/payslip-conflict")+".jpg").Scan(&att2); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := app.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','PAYSLIP') RETURNING id`, f.HH, src2, att2).Scan(&doc2); err != nil {
			r.Err = err.Error()
			return r
		}
		conflicting := first
		conflicting.NetPay = "17000000"
		if err := proc.persistPayslip(ctx, doc2, f.HH, src2, conflicting, "test-model", at, per.Format("2006-01"), true, arith); err != nil {
			r.Err = err.Error()
			return r
		}
		r = app.counts(f)
		r.Op, r.Scen = a.Op, a.Scen
		_ = app.pool.QueryRow(ctx, `SELECT status FROM document WHERE id=$1`, doc2).Scan(&r.DocStatus)
		var rev2 int
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1 AND status IN ('OPEN','PENDING_SEND')`, doc2).Scan(&rev2)
		r.Reviews = rev2
		return r
	case "invalid":
		f, err := app.seedDoc(false, "Employer")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		root, terr := os.MkdirTemp("", "dbpp-payslip")
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		storage, serr := blob.NewLocal(root + "/documents")
		if serr != nil {
			r.Err = serr.Error()
			return r
		}
		var ref string
		_ = app.pool.QueryRow(ctx, `SELECT a.storage_ref FROM attachment a JOIN document d ON d.attachment_id=a.id WHERE d.id=$1`, f.Document).Scan(&ref)
		if err := storage.Put(ctx, ref, []byte("img"), "image/jpeg"); err != nil {
			r.Err = err.Error()
			return r
		}
		gw := &dbPPInvalidGW{}
		if err := (&Processor{pool: app.pool, gateway: gw, storage: storage}).ProcessPayslip(ctx, f.Document); err != nil {
			r.Err = err.Error()
			return r
		}
		r.GWCalls = gw.calls
		r = app.counts(f)
		r.Op, r.Scen = a.Op, a.Scen
		r.GWCalls = gw.calls
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM document_extraction WHERE document_id=$1 AND NOT validated`, f.Document).Scan(&r.Invalid)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1`, f.Document).Scan(&r.Reviews)
		return r
	}
	return r
}
