package document

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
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
	RegisterTear(dbCrosslaneDef())
}

type dbXLCand struct {
	ID     string  `json:"id"`
	Score  float64 `json:"score"`
	Status string  `json:"status"`
}

type dbXLApp struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	trial   testsupport.Trial
	heading int64
	mu      sync.Mutex
}

type dbXLState struct {
	N int `json:"n"`
}

type dbXLAction struct {
	Op            string  `json:"op"`
	PriorStatus   string  `json:"priorStatus"`
	PriorEvidence string  `json:"priorEvidence"`
	MerchantMode  int     `json:"merchantMode"`
	OffsetMin     int     `json:"offsetMin"`
	HasDate       bool    `json:"hasDate"`
	Amount        string  `json:"amount"`
	RowMerchant   string  `json:"rowMerchant"`
	RowHours      float64 `json:"rowHours"`
	WithPrior     bool    `json:"withPrior"`
	ShotMode      int     `json:"shotMode"`
	RunnerMode    int     `json:"runnerMode"`
	CycleBasis    string  `json:"cycleBasis"`
}

type dbXLReply struct {
	Op             string     `json:"op"`
	Err            string     `json:"err,omitempty"`
	Blocked        bool       `json:"blocked"`
	Transactions   int        `json:"transactions"`
	Evidence       int        `json:"evidence"`
	ExistingEv     int        `json:"existingEv"`
	SourceStatus   string     `json:"sourceStatus,omitempty"`
	DocStatus      string     `json:"docStatus,omitempty"`
	ReviewType     string     `json:"reviewType,omitempty"`
	NamedPrior     bool       `json:"namedPrior"`
	PriorID        string     `json:"priorId,omitempty"`
	PendingNamed   bool       `json:"pendingNamed"`
	ExistingStatus string     `json:"existingStatus,omitempty"`
	FollowType     string     `json:"followType,omitempty"`
	Missing        []string   `json:"missing,omitempty"`
	Score          float64    `json:"score"`
	ClassErr       bool       `json:"classErr"`
	ClassRows      int        `json:"classRows"`
	DocClass       string     `json:"docClass,omitempty"`
	TravErr        bool       `json:"travErr"`
	Strong         bool       `json:"strong"`
	CandCount      int        `json:"candCount"`
	ObsCands       []dbXLCand `json:"obsCands"`
	Linked         string     `json:"linked,omitempty"`
	Residual       string     `json:"residual,omitempty"`
	CandStatus     string     `json:"candStatus,omitempty"`
}

func (a *dbXLApp) unique(prefix string) string {
	n := atomic.AddInt64(&a.heading, 1)
	return fmt.Sprintf("%s-%d-%d", prefix, n, time.Now().UnixNano())
}

func dbXLDBURL() string {
	if u := os.Getenv("TEST_DATABASE_URL"); u != "" {
		return u
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func dbXLPools(ctx tearhost.Ctx) (*pgxpool.Pool, testsupport.Trial, int64, error) {
	cfg, err := pgxpool.ParseConfig(dbXLDBURL())
	if err != nil {
		return nil, testsupport.Trial{}, 0, err
	}
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, testsupport.Trial{}, 0, err
	}
	trial := testsupport.NewTrial(ctx, "documentb-crosslane")
	return pool, trial, trial.Stamp, nil
}

func dbCrosslaneDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-crosslane",
			Description: "generated cross-lane receipt linking by score bands, ambiguous asks, dateless no-link, concurrent lock, screenshot matcher negatives",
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
			amountG := tearhost.GElement("57500", "85000", "12500", "99999")
			return []tearhost.Choice{
				mk("lane", 3,
					f("priorStatus", tearhost.GElement("CONFIRMED", "NEEDS_REVIEW")),
					f("priorEvidence", tearhost.GElement("BANK_EMAIL", "TRANSACTION_SCREENSHOT", "RECEIPT_IMAGE")),
					f("merchantMode", tearhost.GInt(0, 2)),
					f("offsetMin", tearhost.GElement(-5, -10, -20, -30, -90, -1500, -4325)),
					f("hasDate", tearhost.GBool()),
					f("runnerMode", tearhost.GElement(0, 0, 1, 2)),
					f("amount", amountG)),
				mk("shotmatch", 3,
					f("rowMerchant", tearhost.GElement("Alfamart", "Alfamart", "Other Merchant", "")),
					f("rowHours", tearhost.GElement(0.25, 1.0, 5.4, 12.0, 80.0)),
					f("withPrior", tearhost.GBool()),
					f("priorStatus", tearhost.GElement("CONFIRMED", "NEEDS_REVIEW")),
					f("shotMode", tearhost.GElement(0, 1, 2)),
					f("amount", amountG)),
				mk("resid", 2,
					f("amount", amountG),
					f("cycleBasis", tearhost.GElement("1000000", "2000000")),
					f("priorStatus", tearhost.GElement("", "CONFIRMED", "NEEDS_REVIEW"))),
				mk("race", 1,
					f("amount", tearhost.GElement("57500", "85000")),
					f("offsetMin", tearhost.GConst(-5))),
				mk("singleconn", 1,
					f("amount", tearhost.GConst("12500"))),
				mk("processgate", 20,
					f("rowMerchant", tearhost.GElement("RECEIPT", "EXECUTABLE", "PAYSLIP")),
					f("rowHours", tearhost.GElement(1.5, 1.5, 0.98, -0.1, 0.0))),
				mk("trav", 1,
					f("offsetMin", tearhost.GConst(0))),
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
			r := dbXLDo(app, a)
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
			return dbXLJudge(a, r)
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbXLStrongRule(cands []dbXLCand) (dbXLCand, bool) {
	if len(cands) > 10 {
		return dbXLCand{}, false
	}
	var strong dbXLCand
	found := false
	for _, c := range cands {
		if c.Score >= 0.90 {
			if found {
				return dbXLCand{}, false
			}
			strong = c
			found = true
		}
	}
	if !found {
		return dbXLCand{}, false
	}
	for _, c := range cands {
		if c.ID != strong.ID && c.Score > 0.80 {
			return dbXLCand{}, false
		}
	}
	return strong, true
}

func dbXLJudge(a dbXLAction, r dbXLReply) error {
	eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
	switch a.Op {
	case "lane":
		for _, c := range r.ObsCands {
			if c.Score <= 0 || c.Score > 1 {
				return tearhost.Assert("crosslane-observed-score-range", fmt.Sprint(c.Score))
			}
		}
		seedCount := 1
		if a.RunnerMode != 0 {
			seedCount = 2
		}
		strongCand, ruleStrong := dbXLStrongRule(r.ObsCands)
		wantStrong := ruleStrong && a.HasDate
		surfaced := len(r.ObsCands) > 0
		if wantStrong {
			if err := eq("crosslane-strong-rule-link", r.Transactions, seedCount); err != nil {
				return err
			}
			if err := eq("crosslane-strong-rule-target", r.Linked, strongCand.ID); err != nil {
				return err
			}
			if err := eq("crosslane-prior-linked-evidence", r.Evidence, 2); err != nil {
				return err
			}
			wantSrc := "NEEDS_REVIEW"
			if strongCand.Status == "CONFIRMED" {
				wantSrc = "PROCESSED"
			}
			return eq("crosslane-prior-linked-source", r.SourceStatus, wantSrc)
		}
		if err := eq("crosslane-observed-weak-tx", r.Transactions, seedCount+1); err != nil {
			return err
		}
		if err := eq("crosslane-weak-prior-evidence-kept", r.ExistingEv, 1); err != nil {
			return err
		}
		if surfaced {
			if err := eq("crosslane-weak-review-type", r.ReviewType, "POSSIBLE_DUPLICATE"); err != nil {
				return err
			}
			priorSurfaced := false
			for _, c := range r.ObsCands {
				if c.ID == r.PriorID {
					priorSurfaced = true
				}
			}
			if a.PriorStatus == "NEEDS_REVIEW" && priorSurfaced {
				if err := eq("crosslane-named-prior", r.NamedPrior, true); err != nil {
					return err
				}
			}
		} else if !a.HasDate {
			if err := eq("crosslane-dateless-review-type", r.ReviewType, "MISSING_TRANSACTION_DATE"); err != nil {
				return err
			}
			if err := eq("crosslane-dateless-followup-type", r.FollowType, "MISSING_TRANSACTION_DATE"); err != nil {
				return err
			}
			if err := eq("crosslane-dateless-missing-date", r.Missing, []string{"transaction_at"}); err != nil {
				return err
			}
		}
		return nil
	case "resid":
		basis := int64(1000000)
		if a.CycleBasis == "2000000" {
			basis = 2000000
		}
		amt := int64(0)
		fmt.Sscan(a.Amount, &amt)
		priorInCycle := int64(0)
		if a.PriorStatus == "CONFIRMED" {
			priorInCycle = amt
		}
		return eq("crosslane-residual-reopened", r.Residual, fmt.Sprint(basis-amt-priorInCycle))
	case "shotmatch":
		if !a.WithPrior {
			return eq("crosslane-shotmatch-noprior-candidates", r.CandCount, 0)
		}
		if a.ShotMode == 2 {
			if err := eq("crosslane-shotmatch-identity-score", r.Score, float64(1)); err != nil {
				return err
			}
			return eq("crosslane-shotmatch-identity-link", r.Strong, true)
		}
		if err := eq("crosslane-shotmatch-no-strong-link", r.Strong, false); err != nil {
			return err
		}
		if r.CandCount > 0 {
			if err := eq("crosslane-shotmatch-score-below-strong", r.Score < 0.90, true); err != nil {
				return err
			}
		}
		if a.PriorStatus == "NEEDS_REVIEW" && r.CandCount > 0 {
			if err := eq("crosslane-shotmatch-needs-review-status", r.CandStatus, "NEEDS_REVIEW"); err != nil {
				return err
			}
			return eq("crosslane-shotmatch-pending-named", r.PendingNamed, true)
		}
		return nil
	case "race":
		if err := eq("crosslane-race-blocked-on-lock", r.Blocked, true); err != nil {
			return err
		}
		if err := eq("crosslane-race-single-tx", r.Transactions, 1); err != nil {
			return err
		}
		return eq("crosslane-race-two-evidence", r.Evidence, 2)
	case "processgate":
		if r.Err != "" && a.RowHours >= 0 && a.RowHours <= 1 && (a.RowMerchant == "RECEIPT" || a.RowMerchant == "PAYSLIP") {
			return tearhost.Assert("processor-process-unexpected-error", r.Err)
		}
		allowed := a.RowMerchant == "RECEIPT" || a.RowMerchant == "PAYSLIP"
		confOK := a.RowHours >= 0 && a.RowHours <= 1
		wantErr := !(allowed && confOK)
		if err := eq("processor-process-classify-gate", r.ClassErr, wantErr); err != nil {
			return err
		}
		if wantErr {
			return eq("processor-process-no-classification-row", r.ClassRows, 0)
		}
		if err := eq("processor-process-classified-rows", r.ClassRows, 1); err != nil {
			return err
		}
		return eq("processor-process-doc-type", r.DocClass, a.RowMerchant)
	case "trav":
		return eq("processor-traversal-rejected", r.TravErr, true)
	case "singleconn":
		return eq("crosslane-singleconn-no-deadlock", r.Err, "")
	}
	return nil
}

type dbXLFixture struct {
	HH, Source, Document, CatID, User string
	CatSlug                           string
}

func (a *dbXLApp) householdXL(label string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, a.unique(label)).Scan(&id)
	return id, err
}

func (a *dbXLApp) seedReceiptXL(label string) (*dbXLFixture, error) {
	f := &dbXLFixture{CatSlug: "groceries"}
	var err error
	if f.HH, err = a.householdXL(label); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id`, f.HH).Scan(&f.CatID); err != nil {
		return nil, err
	}
	ext := a.unique("receipt-xl")
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.HH, ext, []byte(ext)).Scan(&f.Source); err != nil {
		return nil, err
	}
	var attach string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.HH, []byte(a.unique("hash")), a.unique("test/receipt-xl")+".jpg").Scan(&attach); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','RECEIPT') RETURNING id`, f.HH, f.Source, attach).Scan(&f.Document); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Recipient','test-only-hash') RETURNING id`, a.unique("receipt-xl")+"@example.test").Scan(&f.User); err != nil {
		return nil, err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO household_member(household_id,user_id,role,active,deactivated_at) VALUES($1,$2,'MEMBER',false,now())`, f.HH, f.User); err != nil {
		return nil, err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.trial.Stamp%1000000000+atomic.AddInt64(&a.heading, 1)%1000000, f.HH, f.User); err != nil {
		return nil, err
	}
	return f, nil
}

func dbXLReceiptTime() time.Time {
	return time.Date(2026, 9, 23, 13, 45, 0, 0, time.FixedZone("WIB", 7*3600))
}

func (a *dbXLApp) seedLaneXL(f *dbXLFixture, status, evidenceType, merchant string, at time.Time, amount string) (string, error) {
	var merchantID *string
	if merchant != "" {
		var id string
		if err := a.pool.QueryRow(a.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id::text`, f.HH, merchant).Scan(&id); err != nil {
			return "", err
		}
		merchantID = &id
	}
	var source, tx string
	proc := map[string]string{"CONFIRMED": "PROCESSED", "NEEDS_REVIEW": "NEEDS_REVIEW"}[status]
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),$2) RETURNING id::text`, f.HH, proc).Scan(&source); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE',$2,$3,'IDR',$4,$5,CASE WHEN $2='CONFIRMED' THEN now() END) RETURNING id::text`, f.HH, status, amount, at, merchantID).Scan(&tx); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence) VALUES($1,$2,$3,.95)`, tx, source, evidenceType); err != nil {
		return "", err
	}
	if status == "NEEDS_REVIEW" {
		if _, err := a.pool.Exec(a.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","knownFacts":{},"missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, f.HH, tx); err != nil {
			return "", err
		}
	}
	return tx, nil
}

type dbGateGW struct {
	docType string
	conf    float64
}

func (g *dbGateGW) NativeToolCall(_ context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	args := fmt.Sprintf(`{"document_type":%q,"confidence":%v,"reason":"test"}`, g.docType, g.conf)
	return gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(args)}, gateway.Metadata{Model: "vision-model"}, nil
}

func (a *dbXLApp) seedWaitingCycleXL(f *dbXLFixture, basis string) (string, error) {
	ctx := a.ctx
	if basis == "" {
		basis = "1000000"
	}
	var user, salarySource, evSource, start, end, caseID string
	if err := a.pool.QueryRow(ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1 LIMIT 1`, f.HH).Scan(&user); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),'PROCESSED') RETURNING id::text`, f.HH).Scan(&evSource); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Test','test',true) RETURNING id::text`, f.HH, user).Scan(&salarySource); err != nil {
		return "", err
	}
	for _, row := range []struct {
		date string
		into *string
	}{{"2026-09-01", &start}, {"2026-10-01", &end}} {
		var transaction string
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2::numeric,$3::date,'GENERAL',now()) RETURNING id::text`, f.HH, basis, row.date).Scan(&transaction); err != nil {
			return "", err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,$4::numeric,'IDR',$5,'CONFIRMED',$6) RETURNING id::text`, salarySource, f.HH, row.date, basis, transaction, evSource).Scan(row.into); err != nil {
			return "", err
		}
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-09-01','2026-10-01',$4::numeric,0,0,$4::numeric) RETURNING id::text`, f.HH, start, end, basis).Scan(&caseID); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision,resolved_at,resolution_action) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','RESOLVED','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{},"missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb,now(),'TRANSACTION_MISSING')`, f.HH, caseID); err != nil {
		return "", err
	}
	return caseID, nil
}

func dbXLDo(a *dbXLApp, act dbXLAction) dbXLReply {
	r := dbXLReply{Op: act.Op}
	ctx := a.ctx
	proc := &Processor{pool: a.pool}
	persist := func(f *dbXLFixture, merchant, total string, validation receiptValidation) error {
		slug := f.CatSlug
		value := receiptExtraction{Merchant: merchant, Total: total, Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
		return proc.persistReceipt(ctx, f.Document, f.HH, f.Source, value, "test-model", validation, []categoryOption{{ID: f.CatID, Slug: f.CatSlug}})
	}
	switch act.Op {
	case "lane":
		priorMerchant := map[int]string{0: "QRIS ALFAMART SUDIRMAN", 1: "Warung Lainnya", 2: ""}[act.MerchantMode]
		f, err := a.seedReceiptXL("Cross-lane")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		existing, err := a.seedLaneXL(f, act.PriorStatus, act.PriorEvidence, priorMerchant, dbXLReceiptTime().Add(time.Duration(act.OffsetMin)*time.Minute), act.Amount)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		if act.RunnerMode != 0 {
			runnerMerchant := "Kedai Runner"
			if act.RunnerMode == 2 {
				runnerMerchant = "QRIS ALFAMART"
			}
			if _, err := a.seedLaneXL(f, "CONFIRMED", "BANK_EMAIL", runnerMerchant, dbXLReceiptTime().Add(-10*time.Minute), act.Amount); err != nil {
				r.Err = err.Error()
				return r
			}
		}
		cands, ferr := proc.findMatches(ctx, f.HH, f.Source, "EXPENSE", act.Amount, dbXLReceiptTime(), "Alfamart")
		if ferr != nil {
			r.Err = ferr.Error()
			return r
		}
		for _, c := range cands {
			r.ObsCands = append(r.ObsCands, dbXLCand{ID: c.ID, Score: c.Score, Status: c.Status})
		}
		if err := persist(f, "Alfamart", act.Amount, receiptValidation{TransactionAt: dbXLReceiptTime(), DateKnown: act.HasDate}); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1 AND type='EXPENSE'),COALESCE((SELECT transaction_id::text FROM transaction_evidence WHERE source_event_id=$2 LIMIT 1),''),(SELECT processing_status FROM source_event WHERE id=$2),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$3)`, f.HH, f.Source, existing).Scan(&r.Transactions, &r.Linked, &r.SourceStatus, &r.ExistingEv)
		r.PriorID = existing
		if r.Linked != "" {
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, r.Linked).Scan(&r.Evidence)
		}
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE((SELECT review_type FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY ri.created_at DESC LIMIT 1),'')`, f.HH, existing).Scan(&r.ReviewType)
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE((SELECT (ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $2::text) FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY ri.created_at DESC LIMIT 1),false)`, f.HH, existing).Scan(&r.NamedPrior)
		if !act.HasDate {
			var txID, reviewID string
			_ = a.pool.QueryRow(ctx, `SELECT t.id::text,ri.id::text FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY ri.created_at DESC LIMIT 1`, f.HH, existing).Scan(&txID, &reviewID)
			if reviewID != "" {
				tx, terr := a.pool.Begin(ctx)
				if terr != nil {
					r.Err = terr.Error()
					return r
				}
				defer tx.Rollback(ctx)
				if _, cerr := reviewdomain.ConfirmTransactionReview(ctx, tx, reviewdomain.ConfirmCommand{HouseholdID: f.HH, TransactionID: txID, ReviewItemID: reviewID, Action: "CONFIRM_REVIEW", ResolveReview: true}); cerr != nil {
					var missing *reviewdomain.ErrMissingFacts
					if !errors.As(cerr, &missing) || len(missing.Facts) != 1 || missing.Facts[0] != "transaction_at" {
						r.Err = "confirm:" + cerr.Error()
						return r
					}
				} else {
					r.Err = "dateless confirmed"
					return r
				}
				if cerr := tx.Commit(ctx); cerr != nil {
					r.Err = cerr.Error()
					return r
				}
				_ = a.pool.QueryRow(ctx, `SELECT ri.review_type,ARRAY(SELECT jsonb_array_elements_text(ri.decision->'missingFacts')) FROM review_item ri WHERE ri.id=$1`, reviewID).Scan(&r.FollowType, &r.Missing)
			}
		}
		return r
	case "resid":
		f, err := a.seedReceiptXL("Cross-lane residual")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		if act.PriorStatus != "" {
			if _, err := a.seedLaneXL(f, act.PriorStatus, "BANK_EMAIL", "Warung Lainnya", dbXLReceiptTime().Add(-1500*time.Minute), act.Amount); err != nil {
				r.Err = err.Error()
				return r
			}
		}
		caseID, err := a.seedWaitingCycleXL(f, act.CycleBasis)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		if err := persist(f, "Alfamart", act.Amount, receiptValidation{TransactionAt: dbXLReceiptTime(), DateKnown: true}); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE(decision->'knownFacts'->>'residual_idr','') FROM review_item WHERE cycle_residual_case_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, caseID).Scan(&r.Residual)
		return r
	case "shotmatch":
		if !act.WithPrior {
			f, serr := a.seedReceiptXL("Shotmatch noprior")
			if serr != nil {
				r.Err = serr.Error()
				return r
			}
			matches, merr := proc.findScreenshotMatches(ctx, f.HH, validatedScreenshotRow{Value: screenshotRow{Amount: ptr(act.Amount), Merchant: "Calorie Snacks & Desserts"}, Type: "EXPENSE", TransactionAt: dbXLReceiptTime(), DateKnown: true})
			if merr != nil {
				r.Err = merr.Error()
				return r
			}
			r.CandCount = len(matches)
			return r
		}
		f, err := a.seedReceiptXL("Shotmatch")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		merchantInside := "Calorie Snacks & Desserts"
		if act.ShotMode == 1 {
			merchantInside = act.RowMerchant
			if merchantInside == "" {
				merchantInside = "Calorie Snacks & Desserts"
			}
		}
		var merchantID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) ON CONFLICT(household_id,(lower(regexp_replace(btrim(normalized_name), '[[:space:]]+', ' ', 'g')))) DO UPDATE SET normalized_name=EXCLUDED.normalized_name RETURNING id::text`, f.HH, merchantInside).Scan(&merchantID)
		earlier := time.Now().Add(-time.Duration(act.RowHours * float64(time.Hour)))
		var id string
		priorStatus := act.PriorStatus
		if priorStatus == "" {
			priorStatus = "CONFIRMED"
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,description,confirmed_at) VALUES($1,'EXPENSE',$2,$3,'IDR',$4,$5,'Calorie Snacks & Desserts',CASE WHEN $2='CONFIRMED' THEN now() END) RETURNING id::text`, f.HH, priorStatus, act.Amount, earlier, merchantID).Scan(&id); err != nil {
			r.Err = err.Error()
			return r
		}
		var identifiers []screenshotIdentifier
		if act.ShotMode == 2 {
			identifiers = []screenshotIdentifier{{Kind: "TRANSACTION_ID", Value: "TRX-1"}}
			meta := `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"TRX-1"}],"date_known":true}`
			var proposalID string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,'shotmatch','EXPENSE',$3::numeric,'IDR',$4,'Calorie Snacks & Desserts',.95,'ACCEPTED',$5::jsonb) RETURNING id::text`, f.HH, f.Source, act.Amount, earlier, meta).Scan(&proposalID); err != nil {
				r.Err = err.Error()
				return r
			}
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.95,jsonb_build_object('proposal_id',$3::uuid))`, id, f.Source, proposalID); err != nil {
				r.Err = err.Error()
				return r
			}
		}
		row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr(act.Amount), Merchant: "Calorie Snacks & Desserts", TransactionIdentifiers: identifiers}, Type: "EXPENSE", TransactionAt: time.Now(), DateKnown: true}
		matches, err := proc.findScreenshotMatches(ctx, f.HH, row)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.CandCount = len(matches)
		r.PendingNamed = slices.Contains(pendingCandidateIDs(matches), id)
		for _, c := range matches {
			if c.ID == id {
				r.Score = c.Score
				r.CandStatus = c.Status
				if c.Score >= 0.90 {
					r.Strong = true
				}
			}
		}
		return r
	case "race":
		f, err := a.seedReceiptXL("Cross-lane race")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		var bankSource, merchantID string
		if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),'PROCESSED') RETURNING id::text`, f.HH).Scan(&bankSource); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'QRIS ALFAMART') RETURNING id::text`, f.HH).Scan(&merchantID); err != nil {
			r.Err = err.Error()
			return r
		}
		bank, err := a.pool.Begin(ctx)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		defer bank.Rollback(ctx)
		if err := reviewdomain.LockLedgerEvent(ctx, bank, f.HH, act.Amount); err != nil {
			r.Err = err.Error()
			return r
		}
		var bankTx string
		if err := bank.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2::numeric,'IDR',$3,$4,now()) RETURNING id::text`, f.HH, act.Amount, dbXLReceiptTime().Add(-5*time.Minute), merchantID).Scan(&bankTx); err != nil {
			r.Err = err.Error()
			return r
		}
		if _, err := bank.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence) VALUES($1,$2,'BANK_EMAIL',.95)`, bankTx, bankSource); err != nil {
			r.Err = err.Error()
			return r
		}
		done := make(chan error, 1)
		go func() {
			slug := f.CatSlug
			value := receiptExtraction{Merchant: "Alfamart", Total: act.Amount, Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
			done <- proc.persistReceipt(ctx, f.Document, f.HH, f.Source, value, "test-model", receiptValidation{TransactionAt: dbXLReceiptTime(), DateKnown: true}, []categoryOption{{ID: f.CatID, Slug: f.CatSlug}})
		}()
		cfg, cerr := pgxpool.ParseConfig(dbXLDBURL())
		if cerr != nil {
			r.Err = cerr.Error()
			return r
		}
		cfg.MaxConns = 1
		watch, werr := pgxpool.NewWithConfig(context.Background(), cfg)
		if werr != nil {
			r.Err = werr.Error()
			return r
		}
		defer watch.Close()
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		bankPID := int32(bank.Conn().PgConn().PID())
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		waiting := false
		for !waiting {
			if err := watch.QueryRow(waitCtx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND wait_event='advisory' AND $1=ANY(pg_blocking_pids(pid)))`, bankPID).Scan(&waiting); err != nil {
				r.Err = err.Error()
				return r
			}
			if waiting {
				break
			}
			select {
			case err := <-done:
				r.Err = fmt.Sprintf("finished before bank commit: %v", err)
				return r
			case <-waitCtx.Done():
				r.Err = "waiter not found"
				return r
			case <-ticker.C:
			}
		}
		r.Blocked = waiting
		if err := bank.Commit(ctx); err != nil {
			r.Err = err.Error()
			return r
		}
		if err := <-done; err != nil {
			r.Err = err.Error()
			return r
		}
		_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1 AND type='EXPENSE'),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2)`, f.HH, bankTx).Scan(&r.Transactions, &r.Evidence)
		return r
	case "processgate":
		f, err := a.seedReceiptXL("Process gate")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		root, terr := os.MkdirTemp("", "dbprocgate")
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		storageRoot := root + "/documents"
		store, serr := blob.NewLocal(storageRoot)
		if serr != nil {
			r.Err = serr.Error()
			return r
		}
		if err := os.WriteFile(root+"/outside-secret", []byte("secret"), 0o600); err != nil {
			r.Err = err.Error()
			return r
		}
		var ref string
		_ = a.pool.QueryRow(ctx, `SELECT a.storage_ref FROM attachment a JOIN document d ON d.attachment_id=a.id WHERE d.id=$1`, f.Document).Scan(&ref)
		if err := store.Put(ctx, ref, []byte("img"), "image/jpeg"); err != nil {
			r.Err = err.Error()
			return r
		}
		gw := &dbGateGW{docType: act.RowMerchant, conf: act.RowHours}
		perr := (&Processor{pool: a.pool, gateway: gw, storage: store}).Process(ctx, f.Document)
		r.ClassErr = perr != nil
		if perr != nil {
			r.Err = perr.Error()
		}
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM document_extraction WHERE document_id=$1 AND stage='CLASSIFICATION'`, f.Document).Scan(&r.ClassRows)
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE(document_type,'') FROM document WHERE id=$1`, f.Document).Scan(&r.DocClass)
		return r
	case "trav":
		root, terr := os.MkdirTemp("", "dbtrav")
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		defer os.RemoveAll(root)
		store, serr := blob.NewLocal(root + "/documents")
		if serr != nil {
			r.Err = serr.Error()
			return r
		}
		outside := root + "/outside-secret"
		if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
			r.Err = err.Error()
			return r
		}
		proc2 := &Processor{storage: store}
		_, rerr := proc2.readDocument(ctx, "../outside-secret")
		r.TravErr = rerr != nil
		return r
	case "singleconn":
		f, err := a.seedReceiptXL("Cross-lane single connection")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		cfg, cerr := pgxpool.ParseConfig(dbXLDBURL())
		if cerr != nil {
			r.Err = cerr.Error()
			return r
		}
		cfg.MaxConns = 1
		pool, perr := pgxpool.NewWithConfig(context.Background(), cfg)
		if perr != nil {
			r.Err = perr.Error()
			return r
		}
		defer pool.Close()
		runCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr(act.Amount), Merchant: "Warung", Confidence: .4}, Type: "EXPENSE", TransactionAt: dbXLReceiptTime(), DateKnown: true}
		if err := (&Processor{pool: pool, rowAutoConfirmOff: true}).persistScreenshot(runCtx, f.Document, f.HH, f.Source, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", []validatedScreenshotRow{row}); err != nil {
			r.Err = err.Error()
			return r
		}
		return r
	}
	return r
}
