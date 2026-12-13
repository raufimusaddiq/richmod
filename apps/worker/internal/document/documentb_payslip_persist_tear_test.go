package document

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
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
	Op          string  `json:"op"`
	HasPrimary  bool    `json:"hasPrimary"`
	Conf        float64 `json:"conf"`
	HasDate     bool    `json:"hasDate"`
	GrossKind   int     `json:"grossKind"`
	OtherKind   int     `json:"otherKind"`
	NetDelta    int64   `json:"netDelta"`
	PrevNetEq   bool    `json:"prevNetEq"`
	ResolveKind int     `json:"resolveKind"`
	InvalidOut  bool    `json:"invalidOut"`
	SecondKind  int     `json:"secondKind"`
}

type dbPPReply struct {
	Op           string   `json:"op"`
	Err          string   `json:"err,omitempty"`
	Reviews      int      `json:"reviews"`
	Incomes      int      `json:"incomes"`
	Events       int      `json:"events"`
	Jobs         int      `json:"jobs"`
	DocStatus    string   `json:"docStatus,omitempty"`
	SrcStatus    string   `json:"srcStatus,omitempty"`
	KnownAmt     string   `json:"knownAmt,omitempty"`
	KnownMerch   string   `json:"knownMerch,omitempty"`
	KnownPer     string   `json:"knownPer,omitempty"`
	KnownDate    bool     `json:"knownDate"`
	KnownDateStr string   `json:"knownDateStr,omitempty"`
	Why          string   `json:"why,omitempty"`
	Actions      []string `json:"actions,omitempty"`
	ReviewType   string   `json:"reviewType,omitempty"`
	Invalid      int      `json:"invalid"`
	GWCalls      int      `json:"gwCalls"`
	Resolved     bool     `json:"resolved"`
	NetPay       string   `json:"netPay,omitempty"`
	Employer     string   `json:"employer,omitempty"`
	Period       string   `json:"period,omitempty"`
	SecondDoc    string   `json:"secondDoc,omitempty"`
	Conflict     bool     `json:"conflict"`
	DupLink      bool     `json:"dupLink"`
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
	HH, User, Source, Document, PrimaryID, SecondDocument, SecondSource string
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
			Description: "generated payslip persist: primary/conf/date/arithmetic bands decide review vs salary record; held reviews resolve on primary",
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
				mk(5,
					f("hasPrimary", tearhost.GBool()),
					f("conf", tearhost.GElement(0.97, 0.97, 0.9, 0.85, 0.84, 0.5, 0.21)),
					f("hasDate", tearhost.GBool()),
					f("grossKind", tearhost.GInt(0, 2)),
					f("otherKind", tearhost.GInt(0, 1)),
					f("netDelta", tearhost.GElement(int64(0), int64(0), int64(500000), int64(-500000))),
					f("prevNetEq", tearhost.GBool()),
					f("resolveKind", tearhost.GInt(0, 1)),
					f("invalidOut", tearhost.GElement(false, false, false, true)),
					f("secondKind", tearhost.GElement(0, 0, 0, 1, 2, 3))),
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

func dbPPNet(base int64, delta int64) string {
	n := big.NewInt(base)
	n.Add(n, big.NewInt(delta))
	return n.String()
}

func dbPPExpect(a dbPPAction, net string) (auto bool, checkable bool) {
	confOK := a.Conf >= 0.85
	grossPresent := a.GrossKind != 0
	checkable = grossPresent && a.OtherKind == 0
	arithOK := checkable && a.NetDelta == 0
	auto = a.HasDate && confOK && (!grossPresent || arithOK)
	if !auto && a.HasDate && confOK && grossPresent && !checkable && a.PrevNetEq && a.NetDelta == 0 {
		auto = true
	}
	_ = net
	return auto, checkable
}

func dbPPJudge(a dbPPAction, r dbPPReply) error {
	eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
	if a.InvalidOut {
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
		if err := eq("payslip-invalid-repair-attempted", r.GWCalls, 2); err != nil {
			return err
		}
		return eq("payslip-invalid-no-income", r.Incomes, 0)
	}
	auto, checkable := dbPPExpect(a, r.NetPay)
	wantReview := !a.HasPrimary || !a.HasDate || !auto
	if a.ResolveKind == 0 {
		wantReviews := boolToInt(wantReview)
		if a.SecondKind != 0 && a.HasPrimary && a.HasDate && !wantReview && r.Conflict {
			wantReviews = 1
		}
		if err := eq("payslip-persist-review-gate", r.Reviews, wantReviews); err != nil {
			return err
		}
		wantIncome := 0
		wantEvents := 0
		if !wantReview && a.HasPrimary {
			wantIncome = 1
			wantEvents = 1
		}
		if err := eq("payslip-persist-income-count", r.Incomes, wantIncome); err != nil {
			return err
		}
		if err := eq("payslip-persist-event-count", r.Events, wantEvents); err != nil {
			return err
		}
		if a.SecondKind != 0 && a.ResolveKind == 0 && a.HasPrimary && a.HasDate && !wantReview {
			wantConflict := a.SecondKind == 2 || a.SecondKind == 3
			if err := eq("payslip-conflict-routes-to-review", r.Conflict, wantConflict); err != nil {
				return err
			}
			if err := eq("payslip-conflict-single-income", r.Incomes, 1); err != nil {
				return err
			}
			if wantConflict {
				if err := eq("payslip-conflict-second-review", r.Reviews, 1); err != nil {
					return err
				}
				if err := eq("payslip-conflict-doc-needs-review", r.DocStatus, "NEEDS_REVIEW"); err != nil {
					return err
				}
			} else {
				if err := eq("payslip-dedup-linked-evidence", r.DupLink, true); err != nil {
					return err
				}
				if err := eq("payslip-dedup-doc-extracted", r.DocStatus, "EXTRACTED"); err != nil {
					return err
				}
			}
		}
		if !wantReview && a.HasPrimary && a.SecondKind == 0 {
			if err := eq("payslip-autoconfirm-cycle-job", r.Jobs, 1); err != nil {
				return err
			}
		}
		if wantReview {
			if err := eq("payslip-persist-known-amount", r.KnownAmt, r.NetPay); err != nil {
				return err
			}
			if err := eq("payslip-persist-known-merchant", r.KnownMerch, r.Employer); err != nil {
				return err
			}
			if err := eq("payslip-persist-known-period", r.KnownPer, r.Period); err != nil {
				return err
			}
			if err := eq("payslip-persist-known-date", r.KnownDate, a.HasDate); err != nil {
				return err
			}
			wantType := "PAYSLIP_CONFIRMATION"
			if !a.HasDate {
				wantType = "MISSING_PAY_DATE"
			}
			if err := eq("payslip-persist-review-type", r.ReviewType, wantType); err != nil {
				return err
			}
			wantDoc := "NEEDS_REVIEW"
			if err := eq("payslip-persist-doc-review", r.DocStatus, wantDoc); err != nil {
				return err
			}
			if !a.HasDate && !a.HasPrimary {
				found := false
				for _, x := range r.Actions {
					if x == "PRIMARY_SALARY" {
						found = true
					}
				}
				if err := eq("payslip-persist-first-offers-primary", found, true); err != nil {
					return err
				}
			}
			if a.HasPrimary && a.HasDate && !auto && checkable && a.NetDelta != 0 {
				found := false
				for _, x := range r.Actions {
					if x == "HOUSEHOLD_POLICY" {
						found = true
					}
				}
				if err := eq("payslip-persist-held-offers-policy", found, true); err != nil {
					return err
				}
			}
			if a.HasPrimary && a.HasDate && !auto && !checkable && a.GrossKind != 0 && !a.PrevNetEq && a.Conf >= 0.85 {
				if err := eq("payslip-persist-uncheckable-why", r.Why, "the payslip's layout cannot be checked arithmetically and its net pay differs from the last recorded salary"); err != nil {
					return err
				}
			}
		} else {
			if err := eq("payslip-persist-doc-extracted-events", r.Events, 1); err != nil {
				return err
			}
		}
		return nil
	}
	if !wantReview || !a.HasDate {
		if err := eq("payslip-resolve-unresolvable-kept", r.Resolved, false); err != nil {
			return err
		}
		if wantReview {
			if err := eq("payslip-resolve-unresolvable-review", r.Reviews, 1); err != nil {
				return err
			}
			return nil
		}
		if err := eq("payslip-resolve-nothing-to-resolve", r.Resolved, false); err != nil {
			return err
		}
		return eq("payslip-resolve-auto-income", r.Incomes, 1)
	}
	if err := eq("payslip-resolve-clears-review", r.Reviews, 0); err != nil {
		return err
	}
	if err := eq("payslip-resolve-income", r.Incomes, 1); err != nil {
		return err
	}
	if err := eq("payslip-resolve-event", r.Events, 1); err != nil {
		return err
	}
	return eq("payslip-resolve-cycle-job", r.Jobs, 1)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (a *dbPPApp) persistSecondSlip(ctx context.Context, proc *Processor, f *dbPPDoc, first payslipExtraction, firstAt time.Time, act dbPPAction) (conflict bool, dup bool, err error) {
	second := first
	switch act.SecondKind {
	case 2:
		second.NetPay = dbPPNet(8500000, act.NetDelta+1000000)
	case 3:
		d := "2026-09-26"
		second.PayDate = &d
	}
	ext := a.unique("payslip-second")
	var src2, att2, doc2 string
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.HH, ext, []byte(ext)).Scan(&src2); err != nil {
		return false, false, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.HH, []byte(a.unique("hash")), a.unique("test/payslip-second")+".jpg").Scan(&att2); err != nil {
		return false, false, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','PAYSLIP') RETURNING id`, f.HH, src2, att2).Scan(&doc2); err != nil {
		return false, false, err
	}
	f.SecondDocument, f.SecondSource = doc2, src2
	at2, per2, arith2, verr := validatePayslip(second, dbReceived)
	if verr != nil {
		return false, false, verr
	}
	auto2 := payslipAutoConfirmable(second, arith2)
	if err := proc.persistPayslip(ctx, doc2, f.HH, src2, second, "test-model", at2, per2.Format("2006-01"), auto2, arith2); err != nil {
		return false, false, err
	}
	var rev2 int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1 AND status IN ('OPEN','PENDING_SEND')`, doc2).Scan(&rev2)
	var dupEv int
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1`, src2).Scan(&dupEv)
	return rev2 > 0, dupEv > 0 && rev2 == 0, nil
}

func dbPPDo(app *dbPPApp, a dbPPAction) dbPPReply {
	r := dbPPReply{Op: a.Op}
	ctx := app.ctx
	proc := &Processor{pool: app.pool}
	employer := "PT Contoh"
	slip := payslipExtraction{
		Period:     "2026-09",
		Employer:   employer,
		NetPay:     dbPPNet(8500000, a.NetDelta),
		Currency:   "IDR",
		Confidence: a.Conf,
	}
	if a.HasDate {
		d := "2026-09-25"
		slip.PayDate = &d
	}
	gross := "8500000"
	if a.GrossKind != 0 {
		slip.GrossPay = &gross
	}
	if a.OtherKind == 1 {
		slip.OtherComponents = []moneyLine{{Name: "Saldo dompet", Amount: "400000"}}
	}
	r.NetPay, r.Employer, r.Period = slip.NetPay, slip.Employer, slip.Period
	if a.InvalidOut {
		f, err := app.seedDoc(a.HasPrimary, employer)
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
		_ = (&Processor{pool: app.pool, gateway: gw, storage: storage}).ProcessPayslip(ctx, f.Document)
		r.GWCalls = gw.calls
		r = app.counts(f)
		r.Op = a.Op
		r.GWCalls = gw.calls
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM document_extraction WHERE document_id=$1 AND NOT validated`, f.Document).Scan(&r.Invalid)
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1`, f.Document).Scan(&r.Reviews)
		return r
	}
	f, err := app.seedDoc(a.HasPrimary, employer)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	if a.PrevNetEq && a.HasPrimary {
		var prevTx string
		if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,'IDR','2026-08-25 12:00+07',now()) RETURNING id::text`, f.HH).Scan(&prevTx); err != nil {
			r.Err = err.Error()
			return r
		}
		if _, err := app.pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,'2026-08-01','2026-08-25',8500000,'IDR',$3,'CONFIRMED',$4)`, f.PrimaryID, f.HH, prevTx, f.Source); err != nil {
			r.Err = err.Error()
			return r
		}
	}
	at, per, arith, verr := validatePayslip(slip, dbReceived)
	if verr != nil {
		r.Err = verr.Error()
		return r
	}
	autoConfirm := payslipAutoConfirmable(slip, arith)
	if err := proc.persistPayslip(ctx, f.Document, f.HH, f.Source, slip, "test-model", at, per.Format("2006-01"), autoConfirm, arith); err != nil {
		r.Err = err.Error()
		return r
	}
	r = app.counts(f)
	r.Op, r.NetPay, r.Employer, r.Period = a.Op, slip.NetPay, slip.Employer, slip.Period
	if a.PrevNetEq && a.HasPrimary {
		if r.Events > 0 {
			r.Events--
		}
		if r.Incomes > 0 {
			r.Incomes--
		}
	}
	var itemID, proposalID string
	_ = app.pool.QueryRow(ctx, `SELECT id::text,proposal_id::text,COALESCE(decision->'knownFacts'->>'amount_idr',''),COALESCE(decision->'knownFacts'->>'merchant',''),COALESCE(decision->'knownFacts'->>'payroll_period',''),(COALESCE(decision->'knownFacts'->>'transaction_at','')<>''),COALESCE(decision->'knownFacts'->>'transaction_at',''),review_type,COALESCE(decision->>'whyNotAutoConfirm',''),ARRAY(SELECT jsonb_array_elements_text(decision->'allowedActions')) FROM review_item WHERE document_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, f.Document).Scan(&itemID, &proposalID, &r.KnownAmt, &r.KnownMerch, &r.KnownPer, &r.KnownDate, &r.KnownDateStr, &r.ReviewType, &r.Why, &r.Actions)
	if itemID != "" && a.ResolveKind == 1 && a.HasDate {
		actions := map[string]bool{}
		for _, x := range r.Actions {
			actions[x] = true
		}
		action := ""
		switch {
		case !a.HasPrimary && a.HasDate && actions["PRIMARY_SALARY"]:
			action = "PRIMARY_SALARY"
		case a.HasPrimary && actions["HOUSEHOLD_POLICY"]:
			action = "HOUSEHOLD_POLICY"
		default:
			action = ""
		}
		tx2, terr := app.pool.Begin(ctx)
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer tx2.Rollback(ctx)
		if _, rerr := reviewdomain.ResolvePayslipProposal(ctx, tx2, reviewdomain.PayslipCommand{HouseholdID: f.HH, UserID: f.User, ReviewItemID: itemID, ProposalID: proposalID, SourceEventID: f.Source, DocumentID: f.Document, Action: action, Choice: action}); rerr != nil {
			r.Err = rerr.Error()
			return r
		}
		if cerr := tx2.Commit(ctx); cerr != nil {
			r.Err = cerr.Error()
			return r
		}
		r.Resolved = true
		r = app.counts(f)
		r.Op, r.NetPay, r.Employer, r.Period, r.Resolved = a.Op, slip.NetPay, slip.Employer, slip.Period, true
		if a.PrevNetEq && a.HasPrimary {
			if r.Events > 0 {
				r.Events--
			}
			if r.Incomes > 0 {
				r.Incomes--
			}
		}
	}
	if a.SecondKind != 0 && a.ResolveKind == 0 && a.HasPrimary && a.HasDate && !a.InvalidOut && r.Incomes >= 1 {
		conflict, dup, serr := app.persistSecondSlip(ctx, proc, f, slip, at, a)
		if serr != nil {
			r.Err = serr.Error()
			return r
		}
		r.Conflict = conflict
		r.DupLink = dup
		r.SecondDoc = f.SecondDocument
		c := app.counts(f)
		r.Incomes = c.Incomes
		if a.PrevNetEq && a.HasPrimary && r.Incomes > 0 {
			r.Incomes--
		}
		var rev2 int
		_ = app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE document_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.SecondDocument).Scan(&rev2)
		if conflict {
			r.Reviews = rev2
		}
		_ = app.pool.QueryRow(ctx, `SELECT status FROM document WHERE id=$1`, f.SecondDocument).Scan(&r.DocStatus)
	}
	return r
}
