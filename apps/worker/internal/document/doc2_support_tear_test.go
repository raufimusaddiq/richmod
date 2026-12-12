package document

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type doc2App struct {
	*doc1App
}

func doc2Open(ctx tearhost.Ctx, label string) (*doc2App, error) {
	app, err := doc1Open(ctx, label)
	if err != nil {
		return nil, err
	}
	return &doc2App{app}, nil
}

func doc2Eq(name string, observed, expected any) error {
	return tearhost.ExpectEqual(name, observed, expected)
}

func doc2OK(name string, cond bool) error {
	if !cond {
		return tearhost.Assert(name, "expected true")
	}
	return nil
}

func doc2CaseDef(id string, cases []string, run func(*doc2App, string) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		NewState: func() any { return &struct{}{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			return doc2Open(ctx, id)
		},
		Close: func(app any) error {
			app.(*doc2App).pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			out = append(out, tearhost.Exact(map[string]any{"op": "all"}, 8))
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			app := w.App.(*doc2App)
			if in.Op == "all" {
				for _, c := range cases {
					if err := run(app, c); err != nil {
						return nil, fmt.Errorf("case %s: %w", c, err)
					}
				}
			} else if err := run(app, in.Case); err != nil {
				return nil, fmt.Errorf("case %s: %w", in.Case, err)
			}
			b, _ := json.Marshal(map[string]any{"op": in.Op, "case": in.Case})
			return b, nil
		},
	}
}

func doc2DatabaseURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

type doc2Receipt struct {
	householdID, sourceID, documentID string
	categoryID, categorySlug          string
}

func (a *doc2App) seedReceipt(label string) (*doc2Receipt, error) {
	ctx := a.ctx
	f := &doc2Receipt{categorySlug: "groceries"}
	var err error
	if f.householdID, err = a.household(label); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id`, f.householdID).Scan(&f.categoryID); err != nil {
		return nil, err
	}
	ext := a.unique("receipt-autoconfirm")
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.householdID, ext, []byte(ext)).Scan(&f.sourceID); err != nil {
		return nil, err
	}
	var attachmentID string
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.householdID, []byte(a.unique("receipt-hash")), a.unique("test/receipt")+".jpg").Scan(&attachmentID); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','RECEIPT') RETURNING id`, f.householdID, f.sourceID, attachmentID).Scan(&f.documentID); err != nil {
		return nil, err
	}
	var userID string
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Recipient','test-only-hash') RETURNING id`, a.unique("receipt")+"@example.test").Scan(&userID); err != nil {
		return nil, err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role,active,deactivated_at) VALUES($1,$2,'MEMBER',false,now())`, f.householdID, userID); err != nil {
		return nil, err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.trial.Stamp%1000000000+atomic.AddInt64(&a.heading, 1)%1000000, f.householdID, userID); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *doc2Receipt) count(a *doc2App, query string, args ...any) (int, error) {
	var n int
	err := a.pool.QueryRow(a.ctx, query, args...).Scan(&n)
	return n, err
}

func (f *doc2Receipt) exec(a *doc2App, query string, args ...any) error {
	_, err := a.pool.Exec(a.ctx, query, args...)
	return err
}

func doc2ReceiptTime() time.Time {
	return time.Date(2026, 9, 23, 13, 45, 0, 0, time.FixedZone("WIB", 7*3600))
}

func (f *doc2Receipt) categories() []categoryOption {
	return []categoryOption{{ID: f.categoryID, Slug: f.categorySlug}}
}

func (a *doc2App) persistReceipt(f *doc2Receipt, value receiptExtraction, validation receiptValidation, categories []categoryOption) error {
	return (&Processor{pool: a.pool}).persistReceipt(a.ctx, f.documentID, f.householdID, f.sourceID, value, "test-model", validation, categories)
}

func (a *doc2App) seedLaneTransaction(f *doc2Receipt, status, evidenceType, merchant string, at time.Time) (string, string, error) {
	ctx := a.ctx
	var merchantID *string
	if merchant != "" {
		var id string
		if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id::text`, f.householdID, merchant).Scan(&id); err != nil {
			return "", "", err
		}
		merchantID = &id
	}
	var source, transaction string
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),$2) RETURNING id::text`, f.householdID, map[string]string{"CONFIRMED": "PROCESSED", "NEEDS_REVIEW": "NEEDS_REVIEW"}[status]).Scan(&source); err != nil {
		return "", "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE',$2,57500,'IDR',$3,$4,CASE WHEN $2='CONFIRMED' THEN now() END) RETURNING id::text`, f.householdID, status, at, merchantID).Scan(&transaction); err != nil {
		return "", "", err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence) VALUES($1,$2,$3,.95)`, transaction, source, evidenceType); err != nil {
		return "", "", err
	}
	if status == "NEEDS_REVIEW" {
		if _, err := a.pool.Exec(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","knownFacts":{},"missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, f.householdID, transaction); err != nil {
			return "", "", err
		}
	}
	return transaction, source, nil
}

func (a *doc2App) seedWaitingCycle(f *doc2Receipt) (string, error) {
	ctx := a.ctx
	var user, salarySource, salaryEventSource, start, end, caseID string
	if err := a.pool.QueryRow(ctx, `SELECT user_id::text FROM telegram_identity WHERE household_id=$1 LIMIT 1`, f.householdID).Scan(&user); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',gen_random_uuid()::text,now(),decode(md5(random()::text),'hex'),'PROCESSED') RETURNING id::text`, f.householdID).Scan(&salaryEventSource); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Test','test',true) RETURNING id::text`, f.householdID, user).Scan(&salarySource); err != nil {
		return "", err
	}
	for _, row := range []struct {
		date string
		into *string
	}{{"2026-09-01", &start}, {"2026-10-01", &end}} {
		var transaction string
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'GENERAL',now()) RETURNING id::text`, f.householdID, row.date).Scan(&transaction); err != nil {
			return "", err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id::text`, salarySource, f.householdID, row.date, transaction, salaryEventSource).Scan(row.into); err != nil {
			return "", err
		}
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-09-01','2026-10-01',1000000,0,0,1000000) RETURNING id::text`, f.householdID, start, end).Scan(&caseID); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision,resolved_at,resolution_action) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','RESOLVED','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{},"missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}'::jsonb,now(),'TRANSACTION_MISSING')`, f.householdID, caseID); err != nil {
		return "", err
	}
	return caseID, nil
}

func (a *doc2App) seedIdentityCandidate(f *doc1Fixture, metadata string, at time.Time) (string, error) {
	ctx := a.ctx
	var transactionID, proposalID string
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',$2,'Synthetic Store',now()) RETURNING id`, f.householdID, at).Scan(&transactionID); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,$3,'EXPENSE',7500,'IDR',$4,'Synthetic Store',.95,'ACCEPTED',$5::jsonb) RETURNING id`, f.householdID, f.sourceID, transactionID, at, metadata).Scan(&proposalID); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.95,jsonb_build_object('proposal_id',$3::uuid))`, transactionID, f.sourceID, proposalID); err != nil {
		return "", err
	}
	return transactionID, nil
}

func (a *doc2App) persistScreenshot(f *doc1Fixture, rows []validatedScreenshotRow) error {
	return (&Processor{pool: a.pool}).persistScreenshot(a.ctx, f.documentID, f.householdID, f.sourceID, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", rows)
}

type doc2ClassificationGateway struct {
	call    gateway.ToolCall
	options gateway.NativeToolOptions
}

func (g *doc2ClassificationGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, options ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if len(tools) != 1 || tools[0].Name != "classify_financial_document" {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected document tools")
	}
	if len(options) == 1 {
		g.options = options[0]
	}
	return g.call, gateway.Metadata{Model: "vision-model"}, nil
}

type doc2WealthObservationGateway struct {
	call     gateway.ToolCall
	required bool
}

func (g *doc2WealthObservationGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, options ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if len(tools) != 1 || tools[0].Name != "extract_wealth_observation" {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected wealth observation tool")
	}
	g.required = len(options) == 1 && options[0].Required
	return g.call, gateway.Metadata{}, nil
}

type doc2InvalidPayslipGateway struct{ calls int }

func (g *doc2InvalidPayslipGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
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

type doc2RepairCapture struct {
	prompt string
	tools  []gateway.ToolDefinition
}

func (c *doc2RepairCapture) NativeToolCall(_ context.Context, _ string, prompt string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	c.prompt, c.tools = prompt, tools
	return gateway.ToolCall{Name: "repair_transaction_fields", Arguments: json.RawMessage(`{"fields":{"transactions":[]}}`)}, gateway.Metadata{Model: "repair"}, nil
}

func doc2IncidentRow(at string) screenshotRow {
	return screenshotRow{
		Direction: "OUT", Amount: ptr("72001"), Currency: "IDR", TransactionAt: &at,
		Merchant: "Toko Contoh", Description: "Pembayaran berhasil", Confidence: .99,
		TransactionTimePrecision: "TIME",
		TransactionIdentifiers: []screenshotIdentifier{
			{"REFERENCE_NUMBER", "631703300775"},
			{"REFERENCE_NUMBER", "1u4lajs36358"},
			{"TRANSACTION_ID", "20261113111212800100166754139288035"},
			{"ORDER_ID", "ORD-20261113-1"},
		},
	}
}

func doc2MustJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func doc2Pool() (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(doc2DatabaseURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 2
	return pgxpool.NewWithConfig(context.Background(), cfg)
}
