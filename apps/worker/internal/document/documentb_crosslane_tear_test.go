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
)

func init() {
	RegisterTear(dbCrosslaneDef())
	RegisterTear(dbThumbnailDef())
	RegisterTear(dbIntegrationDef())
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
	Op      string `json:"op"`
	Scen    string `json:"scen"`
	WithDate bool  `json:"withDate"`
	Offset  int    `json:"offset"`
}

type dbXLReply struct {
	Op          string `json:"op"`
	Scen        string `json:"scen"`
	Err         string `json:"err,omitempty"`
	Blocked     bool   `json:"blocked"`
	Transactions int   `json:"transactions"`
	Evidence    int    `json:"evidence"`
	ExistingEv  int    `json:"existingEv"`
	SourceStatus string `json:"sourceStatus,omitempty"`
	DocStatus   string `json:"docStatus,omitempty"`
	ReviewType  string `json:"reviewType,omitempty"`
	NamedPrior  bool   `json:"namedPrior"`
	CandSeen    bool   `json:"candSeen"`
	PendingNamed bool  `json:"pendingNamed"`
	ExistingStatus string `json:"existingStatus,omitempty"`
	FollowType  string `json:"followType,omitempty"`
	Missing     []string `json:"missing,omitempty"`
	Residual    string `json:"residual,omitempty"`
	ThumbSeen   bool   `json:"thumbSeen"`
	ThumbW      int    `json:"thumbW"`
	ThumbH      int    `json:"thumbH"`
	ThumbKept   bool   `json:"thumbKept"`
	ThumbNone   bool   `json:"thumbNone"`
	BackfillOK  bool   `json:"backfillOK"`
	OtherThumb  bool   `json:"otherThumb"`
	SmokeScore  float64 `json:"smokeScore"`
	SmokeLinked bool   `json:"smokeLinked"`
	Audits      int    `json:"audits"`
	FailedActs  int    `json:"failedActs"`
	Replies     int    `json:"replies"`
	InvalidX    int    `json:"invalidX"`
	Reviews       int    `json:"reviews"`
	Conversations int  `json:"conversations"`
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
			Description: "receipt links evidence across bank/screenshot lanes, ambiguous lane asks, concurrent lane lock, dateless duplicate, residual reopen, recheck",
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
			mk := func(weight int, op string, extra ...tearhost.GenField) tearhost.Choice {
				fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst(op)}}
				fs = append(fs, extra...)
				return tearhost.Generated(op, tearhost.GObject(fs...), weight)
			}
			f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
			return []tearhost.Choice{
				mk(3, "lane",
					f("scen", tearhost.GElement("bank-review", "bank-confirmed", "shot-review", "ambiguous")),
					f("withDate", tearhost.GConst(true)),
					f("offset", tearhost.GInt(-40, -5))),
				mk(2, "dateless",
					f("scen", tearhost.GConst("dateless")),
					f("withDate", tearhost.GConst(false)),
					f("offset", tearhost.GInt(-30, -10))),
				mk(2, "race",
					f("scen", tearhost.GConst("race")),
					f("withDate", tearhost.GConst(true)),
					f("offset", tearhost.GConst(-5))),
				mk(1, "matcher",
					f("scen", tearhost.GConst("matcher")),
					f("withDate", tearhost.GConst(true)),
					f("offset", tearhost.GConst(-10))),
				mk(1, "singleconn",
					f("scen", tearhost.GConst("singleconn")),
					f("withDate", tearhost.GConst(true)),
					f("offset", tearhost.GConst(0))),
				mk(1, "residual",
					f("scen", tearhost.GConst("residual")),
					f("withDate", tearhost.GConst(true)),
					f("offset", tearhost.GConst(0))),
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

func dbXLJudge(a dbXLAction, r dbXLReply) error {
	eq := func(name string, got, want any) error { return tearhost.ExpectEqual(name, got, want) }
	switch a.Op {
	case "lane":
		switch a.Scen {
		case "bank-review":
			if err := eq("crosslane-bank-review-tx", r.Transactions, 1); err != nil {
				return err
			}
			if err := eq("crosslane-bank-review-evidence", r.Evidence, 2); err != nil {
				return err
			}
			return eq("crosslane-bank-review-source", r.SourceStatus, "NEEDS_REVIEW")
		case "bank-confirmed":
			if err := eq("crosslane-bank-confirmed-tx", r.Transactions, 1); err != nil {
				return err
			}
			if err := eq("crosslane-bank-confirmed-evidence", r.Evidence, 2); err != nil {
				return err
			}
			return eq("crosslane-bank-confirmed-source", r.SourceStatus, "PROCESSED")
		case "shot-review":
			if err := eq("crosslane-shot-review-tx", r.Transactions, 1); err != nil {
				return err
			}
			if err := eq("crosslane-shot-review-evidence", r.Evidence, 2); err != nil {
				return err
			}
			return eq("crosslane-shot-review-source", r.SourceStatus, "NEEDS_REVIEW")
		case "ambiguous":
			if err := eq("crosslane-ambiguous-review-type", r.ReviewType, "POSSIBLE_DUPLICATE"); err != nil {
				return err
			}
			return eq("crosslane-ambiguous-names-prior", r.NamedPrior, true)
		}
	case "dateless":
		if err := eq("crosslane-dateless-no-link-tx", r.Transactions, 2); err != nil {
			return err
		}
		if err := eq("crosslane-dateless-prior-evidence", r.ExistingEv, 1); err != nil {
			return err
		}
		if err := eq("crosslane-dateless-prior-confirmed", r.ExistingStatus, "CONFIRMED"); err != nil {
			return err
		}
		if err := eq("crosslane-dateless-review-type", r.ReviewType, "POSSIBLE_DUPLICATE"); err != nil {
			return err
		}
		if err := eq("crosslane-dateless-followup-type", r.FollowType, "MISSING_TRANSACTION_DATE"); err != nil {
			return err
		}
		return eq("crosslane-dateless-missing-date", r.Missing, []string{"transaction_at"})
	case "race":
		if err := eq("crosslane-race-blocked-on-lock", r.Blocked, true); err != nil {
			return err
		}
		if err := eq("crosslane-race-single-tx", r.Transactions, 1); err != nil {
			return err
		}
		return eq("crosslane-race-two-evidence", r.Evidence, 2)
	case "matcher":
		if err := eq("crosslane-matcher-sees-review", r.CandSeen, true); err != nil {
			return err
		}
		return eq("crosslane-matcher-pending-named", r.PendingNamed, true)
	case "singleconn":
		return eq("crosslane-singleconn-no-deadlock", r.Err, "")
	case "residual":
		return eq("crosslane-residual-reopened", r.Residual, "942500")
	}
	return nil
}

type dbXLFixture struct {
	HH, Source, Document, CatID, User string
	CatSlug                             string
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

func (a *dbXLApp) householdXL(label string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, a.unique(label)).Scan(&id)
	return id, err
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

func (a *dbXLApp) seedWaitingCycleXL(f *dbXLFixture) (string, error) {
	var user, salarySource, evSource, start, end, caseID string
	if err := a.pool.QueryRow(a.ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1 LIMIT 1`, f.HH).Scan(&user); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),'PROCESSED') RETURNING id::text`, f.HH).Scan(&evSource); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Test','test',true) RETURNING id::text`, f.HH, user).Scan(&salarySource); err != nil {
		return "", err
	}
	for _, row := range []struct {
		date string
		into *string
	}{{"2026-09-01", &start}, {"2026-10-01", &end}} {
		var transaction string
		if err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'GENERAL',now()) RETURNING id::text`, f.HH, row.date).Scan(&transaction); err != nil {
			return "", err
		}
		if err := a.pool.QueryRow(a.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id::text`, salarySource, f.HH, row.date, transaction, evSource).Scan(row.into); err != nil {
			return "", err
		}
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-09-01','2026-10-01',1000000,0,0,1000000) RETURNING id::text`, f.HH, start, end).Scan(&caseID); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision,resolved_at,resolution_action) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','RESOLVED','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{},"missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb,now(),'TRANSACTION_MISSING')`, f.HH, caseID); err != nil {
		return "", err
	}
	return caseID, nil
}

func dbXLDo(a *dbXLApp, act dbXLAction) dbXLReply {
	r := dbXLReply{Op: act.Op, Scen: act.Scen}
	ctx := a.ctx
	proc := &Processor{pool: a.pool}
	persist := func(f *dbXLFixture, merchant, total string, validation receiptValidation) error {
		slug := f.CatSlug
		value := receiptExtraction{Merchant: merchant, Total: total, Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
		return proc.persistReceipt(ctx, f.Document, f.HH, f.Source, value, "test-model", validation, []categoryOption{{ID: f.CatID, Slug: f.CatSlug}})
	}
	switch act.Op {
	case "lane":
		type tc struct{ status, evidence, merchant, want string }
		cases := map[string]tc{
			"bank-review":   {"NEEDS_REVIEW", "BANK_EMAIL", "QRIS ALFAMART SUDIRMAN", "NEEDS_REVIEW"},
			"bank-confirmed": {"CONFIRMED", "BANK_EMAIL", "QRIS ALFAMART SUDIRMAN", "PROCESSED"},
			"shot-review":   {"NEEDS_REVIEW", "TRANSACTION_SCREENSHOT", "Alfamart", "NEEDS_REVIEW"},
		}
		if act.Scen == "ambiguous" {
			f, err := a.seedReceiptXL("Cross-lane ambiguous")
			if err != nil {
				r.Err = err.Error()
				return r
			}
			existing, err := a.seedLaneXL(f, "NEEDS_REVIEW", "BANK_EMAIL", "", dbXLReceiptTime().Add(-30*time.Minute), "57500")
			if err != nil {
				r.Err = err.Error()
				return r
			}
			if err := persist(f, "Alfamart", "57500", receiptValidation{TransactionAt: dbXLReceiptTime(), DateKnown: true}); err != nil {
				r.Err = err.Error()
				return r
			}
			_ = a.pool.QueryRow(ctx, `SELECT ri.review_type,ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $2 FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND ri.status='OPEN' AND t.id<>$2::uuid`, f.HH, existing).Scan(&r.ReviewType, &r.NamedPrior)
			return r
		}
		c := cases[act.Scen]
		f, err := a.seedReceiptXL("Cross-lane")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		existing, err := a.seedLaneXL(f, c.status, c.evidence, c.merchant, dbXLReceiptTime().Add(time.Duration(act.Offset)*time.Minute), "57500")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		if err := persist(f, "Alfamart", "57500", receiptValidation{TransactionAt: dbXLReceiptTime(), DateKnown: true}); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2),(SELECT processing_status FROM source_event WHERE id=$3)`, f.HH, existing, f.Source).Scan(&r.Transactions, &r.Evidence, &r.SourceStatus)
		return r
	case "dateless":
		f, err := a.seedReceiptXL("Dateless receipt")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		existing, err := a.seedLaneXL(f, "CONFIRMED", "BANK_EMAIL", "QRIS ALFAMART SUDIRMAN", dbXLReceiptTime().Add(time.Duration(act.Offset)*time.Minute), "85000")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		if err := persist(f, "Alfamart", "85000", receiptValidation{TransactionAt: dbXLReceiptTime()}); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2),(SELECT status FROM transaction WHERE id=$2),(SELECT review_type FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status='OPEN')`, f.HH, existing).Scan(&r.Transactions, &r.ExistingEv, &r.ExistingStatus, &r.ReviewType)
		var txID, reviewID string
		_ = a.pool.QueryRow(ctx, `SELECT t.id::text,ri.id::text FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id WHERE ri.household_id=$1 AND t.id<>$2::uuid AND ri.status='OPEN'`, f.HH, existing).Scan(&txID, &reviewID)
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
		if err := reviewdomain.LockLedgerEvent(ctx, bank, f.HH, "57500"); err != nil {
			r.Err = err.Error()
			return r
		}
		var bankTx string
		if err := bank.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,'IDR',$2,$3,now()) RETURNING id::text`, f.HH, dbXLReceiptTime().Add(-5*time.Minute), merchantID).Scan(&bankTx); err != nil {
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
			value := receiptExtraction{Merchant: "Alfamart", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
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
		_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$2)`, f.HH, bankTx).Scan(&r.Transactions, &r.Evidence)
		return r
	case "matcher":
		f, err := a.seedReceiptXL("Cross-lane matcher")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		existing, err := a.seedLaneXL(f, "NEEDS_REVIEW", "RECEIPT_IMAGE", "Alfamart", dbXLReceiptTime().Add(-10*time.Minute), "57500")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("57500"), Merchant: "Alfamart"}, Type: "EXPENSE", TransactionAt: dbXLReceiptTime(), DateKnown: true}
		matches, err := proc.findScreenshotMatches(ctx, f.HH, row)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.CandSeen = slices.ContainsFunc(matches, func(c matchCandidate) bool { return c.ID == existing && c.Status == "NEEDS_REVIEW" })
		r.PendingNamed = slices.Contains(pendingCandidateIDs(matches), existing)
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
		row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("12500"), Merchant: "Warung", Confidence: .4}, Type: "EXPENSE", TransactionAt: dbXLReceiptTime(), DateKnown: true}
		if err := (&Processor{pool: pool, rowAutoConfirmOff: true}).persistScreenshot(runCtx, f.Document, f.HH, f.Source, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", []validatedScreenshotRow{row}); err != nil {
			r.Err = err.Error()
			return r
		}
		return r
	case "residual":
		f, err := a.seedReceiptXL("Receipt reopens residual")
		if err != nil {
			r.Err = err.Error()
			return r
		}
		caseID, err := a.seedWaitingCycleXL(f)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		if err := persist(f, "Indomaret", "57500", receiptValidation{TransactionAt: dbXLReceiptTime(), DateKnown: true}); err != nil {
			r.Err = err.Error()
			return r
		}
		_ = a.pool.QueryRow(ctx, `SELECT decision->'knownFacts'->>'residual_idr' FROM review_item WHERE cycle_residual_case_id=$1 AND status='OPEN'`, caseID).Scan(&r.Residual)
		return r
	}
	return r
}
