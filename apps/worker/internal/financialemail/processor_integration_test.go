package financialemail

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type integrationGateway struct {
	raw   string
	calls int
}

func (g *integrationGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.calls++
	return gateway.ToolCall{Name: "emit_financial_email_observations", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

func TestFinancialEmailProviderReferenceIsIdempotent(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, account, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	_ = h
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-07T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"reference-1","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	p := NewProcessor(pool, &integrationGateway{raw: raw})
	if err := p.Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var count int
	var typ, purpose, status, observedStatus, gotAccount, gotWealth string
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("transactions=%d", count)
	}
	if err := pool.QueryRow(ctx, `SELECT type,purpose,status,account_id::text,related_wealth_account_id::text FROM transaction WHERE household_id=$1`, h).Scan(&typ, &purpose, &status, &gotAccount, &gotWealth); err != nil {
		t.Fatal(err)
	}
	if typ != "TRANSFER" || purpose != "INVESTMENT_CONTRIBUTION" || status != "CONFIRMED" || gotAccount != account || gotWealth != wealth {
		t.Fatalf("transaction=%s/%s/%s account=%s wealth=%s", typ, purpose, status, gotAccount, gotWealth)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&observedStatus); err != nil {
		t.Fatal(err)
	}
	if observedStatus != "APPLIED" {
		t.Fatalf("observation=%s", observedStatus)
	}

	var financialSource string
	if err := pool.QueryRow(ctx, `SELECT financial_source_id::text FROM financial_email_event WHERE source_event_id=$1`, source).Scan(&financialSource); err != nil {
		t.Fatal(err)
	}
	retry := seedFinancialEmailFor(t, ctx, pool, h, financialSource)
	retryRaw := strings.Replace(raw, `"reference-1"`, `" Reference-1 "`, 1)
	if err := NewProcessor(pool, &integrationGateway{raw: retryRaw}).Process(ctx, Payload{SourceEventID: retry}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("reference retry transactions=%d", count)
	}
}

func TestFinancialEmailPreviewUsesProductionPlanWithoutMutation(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, user, account, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var financialSource, existing, preview string
	if err := pool.QueryRow(ctx, `SELECT financial_source_id::text FROM financial_email_event WHERE source_event_id=$1`, source).Scan(&financialSource); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at,purpose,related_wealth_account_id,confirmed_at) VALUES($1,$2,'TRANSFER','CONFIRMED',3000000,'2026-09-08T10:00:00+07:00','INVESTMENT_CONTRIBUTION',$3,now()) RETURNING id`, household, account, wealth).Scan(&existing); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'FINANCIAL_EMAIL','{"provider_reference":"reference-1"}')`, existing, source); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'test','body',$3 FROM financial_email_source WHERE id=$2 RETURNING id`, household, financialSource, user).Scan(&preview); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:05:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":" Reference-1 ","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).ProcessPreview(ctx, PreviewPayload{PreviewID: preview}); err != nil {
		t.Fatal(err)
	}
	var resolution string
	var transactions, observations, reviews int
	if err := pool.QueryRow(ctx, `SELECT result_json->'observations'->0->>'resolution' FROM financial_email_preview WHERE id=$1`, preview).Scan(&resolution); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM financial_email_observation WHERE source_event_id=$2),(SELECT count(*) FROM review_item WHERE household_id=$1)`, household, source).Scan(&transactions, &observations, &reviews); err != nil {
		t.Fatal(err)
	}
	if resolution != "REUSE_EXISTING_TRANSFER" || transactions != 1 || observations != 0 || reviews != 0 || existing == "" {
		t.Fatalf("resolution=%s transactions=%d observations=%d reviews=%d", resolution, transactions, observations, reviews)
	}
	productionSource := seedFinancialEmailFor(t, ctx, pool, household, financialSource)
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: productionSource}); err != nil {
		t.Fatal(err)
	}
	var productionTransaction string
	if err := pool.QueryRow(ctx, `SELECT transaction_id::text FROM financial_email_observation WHERE source_event_id=$1`, productionSource).Scan(&productionTransaction); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, household).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if productionTransaction != existing || transactions != 1 {
		t.Fatalf("production transaction=%s existing=%s transactions=%d", productionTransaction, existing, transactions)
	}
}

func TestFinancialEmailWithdrawalClearsCanonicalWealthRelation(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, user, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var financialSource, preview string
	if err := pool.QueryRow(ctx, `SELECT financial_source_id::text FROM financial_email_event WHERE source_event_id=$1`, source).Scan(&financialSource); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'test','body',$3 FROM financial_email_source WHERE id=$2 RETURNING id`, household, financialSource, user).Scan(&preview); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"WITHDRAWAL","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"Example Provider","provider_reference":"withdrawal-1","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).ProcessPreview(ctx, PreviewPayload{PreviewID: preview}); err != nil {
		t.Fatal(err)
	}
	var purpose string
	var wealth *string
	if err := pool.QueryRow(ctx, `SELECT result_json->'observations'->0->>'purpose',result_json->'observations'->0->>'wealthAccountId' FROM financial_email_preview WHERE id=$1`, preview).Scan(&purpose, &wealth); err != nil {
		t.Fatal(err)
	}
	if purpose != "INTERNAL_TRANSFER" || wealth != nil {
		t.Fatalf("preview purpose=%s wealth=%v", purpose, wealth)
	}
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var count int
	var typ, status, observed string
	var related *string
	if err := pool.QueryRow(ctx, `SELECT type,purpose,status,related_wealth_account_id::text FROM transaction WHERE household_id=$1`, household).Scan(&typ, &purpose, &status, &related); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*),(SELECT status FROM financial_email_observation WHERE source_event_id=$1) FROM transaction WHERE household_id=$2`, source, household).Scan(&count, &observed); err != nil {
		t.Fatal(err)
	}
	if count != 1 || typ != "TRANSFER" || purpose != "INTERNAL_TRANSFER" || status != "CONFIRMED" || related != nil || observed != "APPLIED" {
		t.Fatalf("count=%d transaction=%s/%s/%s related=%v observation=%s", count, typ, purpose, status, related, observed)
	}
}

func TestFinancialEmailMultipleObservationsKeepIndependentReviewBindings(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, account, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	for _, amount := range []string{"100", "200"} {
		if _, err := pool.Exec(ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at,purpose) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',$3,'2026-09-07T10:00:00+07:00','GENERAL')`, h, account, amount); err != nil {
			t.Fatal(err)
		}
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"100","occurred_at":"2026-09-07T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":null,"account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99},{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"200","occurred_at":"2026-09-07T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":null,"account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var observations, cases, reviews, missingBinding int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&observations); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transfer_reconciliation_case WHERE financial_email_observation_id IN (SELECT id FROM financial_email_observation WHERE source_event_id=$1)`, source).Scan(&cases); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE financial_email_observation_id IS NULL) FROM review_item WHERE financial_email_observation_id IN (SELECT id FROM financial_email_observation WHERE source_event_id=$1)`, source).Scan(&reviews, &missingBinding); err != nil {
		t.Fatal(err)
	}
	if observations != 2 || cases != 2 || reviews != 2 || missingBinding != 0 {
		t.Fatalf("observations=%d cases=%d reviews=%d missing=%d", observations, cases, reviews, missingBinding)
	}
}

func TestFinancialEmailZeroObservationExtractionIsIdempotent(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	g := &integrationGateway{raw: `{"observations":[]}`}
	p := NewProcessor(pool, g)
	if err := p.Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	if err := p.Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var observations, transactions, wealth, reviews, count int
	var extractionStatus string
	if err := pool.QueryRow(ctx, `SELECT extraction_status,observation_count FROM financial_email_event WHERE source_event_id=$1`, source).Scan(&extractionStatus, &count); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&observations); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM wealth_observation WHERE household_id=$1`, h).Scan(&wealth); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE household_id=$1`, h).Scan(&reviews); err != nil {
		t.Fatal(err)
	}
	if g.calls != 1 || extractionStatus != "SUCCEEDED" || count != 0 || observations != 0 || transactions != 0 || wealth != 0 || reviews != 0 {
		t.Fatalf("calls=%d extraction=%s/%d observations=%d transactions=%d wealth=%d reviews=%d", g.calls, extractionStatus, count, observations, transactions, wealth, reviews)
	}
}

func TestFinancialEmailMixedObservationReprocessingIsIdempotent(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, account, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Unresolved funding","provider_account_hint":"","provider_reference":"mixed-1","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99},{"kind":"WEALTH_VALUE","movement_type":null,"amount_idr":null,"occurred_at":null,"funding_account_hint":null,"provider_account_hint":null,"provider_reference":null,"account_hint":"","value_idr":"42700000","observed_date":"2026-09-08","confidence":0.99}]}`
	p := NewProcessor(pool, &integrationGateway{raw: raw})
	if err := p.Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var cashObservation string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM financial_email_observation WHERE source_event_id=$1 AND ordinal=0 AND status='REVIEW'`, source).Scan(&cashObservation); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE financial_email_observation SET resolved_account_id=$2,resolved_wealth_account_id=$3,status='PENDING' WHERE id=$1`, cashObservation, account, wealth); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE financial_email_observation SET facts_json=facts_json-'funding_account_hint' WHERE id=$1`, cashObservation); err != nil {
		t.Fatal(err)
	}
	if err := p.Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var wealthChildren, wealthReviews, transactions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM wealth_observation WHERE financial_email_observation_id=(SELECT id FROM financial_email_observation WHERE source_event_id=$1 AND ordinal=1)`, source).Scan(&wealthChildren); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE financial_email_observation_id=(SELECT id FROM financial_email_observation WHERE source_event_id=$1 AND ordinal=1) AND review_type='WEALTH_OBSERVATION_CONFIRMATION'`, source).Scan(&wealthReviews); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	var wealthStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM wealth_observation WHERE financial_email_observation_id=(SELECT id FROM financial_email_observation WHERE source_event_id=$1 AND ordinal=1)`, source).Scan(&wealthStatus); err != nil {
		t.Fatal(err)
	}
	var wealthObservationStatus string
	if err := pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE source_event_id=$1 AND ordinal=1`, source).Scan(&wealthObservationStatus); err != nil {
		t.Fatal(err)
	}
	if wealthChildren != 1 || wealthReviews != 0 || transactions != 1 {
		t.Fatalf("wealth children=%d reviews=%d transactions=%d", wealthChildren, wealthReviews, transactions)
	}
	if wealthStatus != "ACCEPTED" || wealthObservationStatus != "APPLIED" {
		t.Fatalf("wealth observation status=%s financial observation status=%s, want ACCEPTED/APPLIED", wealthStatus, wealthObservationStatus)
	}
}

func TestSelectedAccountConflictingSourceHintFailsClosed(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, account, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var other string
	if err := pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Other Bank','BANK','SPENDING_ONLY') RETURNING id`, household).Scan(&other); err != nil {
		t.Fatal(err)
	}
	at, amount, movement, hint := "2026-09-08T10:00:00+07:00", "3000000", "CONTRIBUTION", "Other Bank"
	v := observation{Kind: "CASH_MOVEMENT", MovementType: &movement, AmountIDR: &amount, OccurredAt: &at, FundingAccountHint: &hint, Confidence: .99}
	var observationID string
	if err := pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status,resolved_account_id,resolved_wealth_account_id) VALUES($1,$2,0,'CASH_MOVEMENT','{}','PENDING',$3,$4) RETURNING id`, household, source, account, wealth).Scan(&observationID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	processor := &Processor{pool: pool}
	plan, err := processor.planCash(ctx, tx, household, "", observationID, wealth, true, account, wealth, v)
	if err != nil || plan.review != "FINANCIAL_EMAIL_RESOLUTION" || plan.account != account || plan.accountConflictHint != hint {
		t.Fatalf("different known source account must conflict: plan=%+v err=%v", plan, err)
	}
	if err := processor.resolutionReview(ctx, tx, household, source, observationID, plan.account, wealth, plan.missingEntities, plan.accountConflictHint); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	var reviewID string
	if err := pool.QueryRow(ctx, `SELECT id,decision FROM review_item WHERE financial_email_observation_id=$1 AND review_type='FINANCIAL_EMAIL_RESOLUTION'`, observationID).Scan(&reviewID, &raw); err != nil {
		t.Fatal(err)
	}
	var decision reviewdec.Decision
	if err := json.Unmarshal(raw, &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Consequence != reviewdec.IndependentEvidenceConflict || decision.KnownFacts["funding_account"] != account || len(decision.Conflicting["funding_account"]) != 2 {
		t.Fatalf("source hint conflict must retain canonical account and both evidence values: %+v", decision)
	}
	if _, err := pool.Exec(ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='SET_FINANCIAL_EMAIL_ENTITIES' WHERE id=$1`, reviewID); err != nil {
		t.Fatal(err)
	}
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx)
	plan, err = processor.planCash(ctx, tx2, household, "", observationID, wealth, true, account, wealth, v)
	if err != nil || plan.review != "" || plan.purpose != "INVESTMENT_CONTRIBUTION" {
		t.Fatalf("resolved conflict must progress without re-asking: plan=%+v err=%v", plan, err)
	}
}

func TestFinancialEmailProviderReferenceSemanticConflictsRequireReview(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, _, wealthA, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var financialSource string
	if err := pool.QueryRow(ctx, `SELECT financial_source_id::text FROM financial_email_event WHERE source_event_id=$1`, source).Scan(&financialSource); err != nil {
		t.Fatal(err)
	}
	contribution := func(ref string) string {
		return `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"` + ref + `","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	}
	if err := NewProcessor(pool, &integrationGateway{raw: contribution("semantic-purpose")}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	purposeConflict := seedFinancialEmailFor(t, ctx, pool, h, financialSource)
	assetPurchase := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"ASSET_PURCHASE","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"semantic-purpose","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: assetPurchase}).Process(ctx, Payload{SourceEventID: purposeConflict}); err != nil {
		t.Fatal(err)
	}
	var wealthB string
	if err := pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Investasi kedua','Provider','ASSET','BROKERAGE','INVESTMENT') RETURNING id`, h).Scan(&wealthB); err != nil {
		t.Fatal(err)
	}
	wealthSource := seedFinancialEmailFor(t, ctx, pool, h, financialSource)
	if err := NewProcessor(pool, &integrationGateway{raw: contribution("semantic-wealth")}).Process(ctx, Payload{SourceEventID: wealthSource}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE financial_email_source SET default_wealth_account_id=$2 WHERE id=$1`, financialSource, wealthB); err != nil {
		t.Fatal(err)
	}
	wealthConflict := seedFinancialEmailFor(t, ctx, pool, h, financialSource)
	if err := NewProcessor(pool, &integrationGateway{raw: contribution("semantic-wealth")}).Process(ctx, Payload{SourceEventID: wealthConflict}); err != nil {
		t.Fatal(err)
	}
	var transactions, conflicts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE review_type='CONFLICTING_EVIDENCE' AND financial_email_observation_id IN (SELECT id FROM financial_email_observation WHERE source_event_id IN ($1,$2))`, purposeConflict, wealthConflict).Scan(&conflicts); err != nil {
		t.Fatal(err)
	}
	if transactions != 1 || conflicts != 2 || wealthA == wealthB {
		t.Fatalf("transactions=%d conflicts=%d wealthA=%s wealthB=%s", transactions, conflicts, wealthA, wealthB)
	}
}

func TestFinancialEmailReusesCompatibleBankTransaction(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, account, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var transaction string
	if err := pool.QueryRow(ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at,purpose,related_wealth_account_id,confirmed_at) VALUES($1,$2,'TRANSFER','CONFIRMED',3000000,'2026-09-08T10:00:00+07:00','INVESTMENT_CONTRIBUTION',$3,now()) RETURNING id`, h, account, wealth).Scan(&transaction); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"bank-match-1","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var transactions, evidence int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2 AND evidence_type='FINANCIAL_EMAIL'`, transaction, source).Scan(&evidence); err != nil {
		t.Fatal(err)
	}
	if transactions != 1 || evidence != 1 {
		t.Fatalf("transactions=%d provider evidence=%d", transactions, evidence)
	}
}

func TestFinancialEmailDisabledQueuedSourceStopsWithoutRetry(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	if _, err := pool.Exec(ctx, `UPDATE financial_email_source SET status='DISABLED' WHERE id=(SELECT financial_source_id FROM financial_email_event WHERE source_event_id=$1)`, source); err != nil {
		t.Fatal(err)
	}
	g := &integrationGateway{raw: `{"observations":[]}`}
	if err := NewProcessor(pool, g).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var status string
	var observations, transactions int
	if err := pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&observations); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, h).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if status != "IGNORED" || g.calls != 0 || observations != 0 || transactions != 0 {
		t.Fatalf("status=%s calls=%d observations=%d transactions=%d", status, g.calls, observations, transactions)
	}
}

func TestFinancialEmailInactiveConfiguredDefaultFailsClosed(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, _, wealthA, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	if _, err = pool.Exec(ctx, `UPDATE wealth_account SET active=false WHERE id=$1`, wealthA); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'RDN B','ASSET','MUTUAL_FUND','INVESTMENT')`, household); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago","provider_account_hint":"RDN B","provider_reference":"inactive-default","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err = NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var transactions int
	var status string
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, household).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if transactions != 0 || status != "REVIEW" {
		t.Fatalf("transactions=%d observation=%s", transactions, status)
	}
}

func TestFinancialEmailWithoutConfiguredDefaultUsesUniqueHint(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, _, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	if _, err = pool.Exec(ctx, `UPDATE financial_email_source SET default_wealth_account_id=NULL WHERE id=(SELECT financial_source_id FROM financial_email_event WHERE source_event_id=$1)`, source); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago","provider_account_hint":"Investasi","provider_reference":"no-default","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err = NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var count int
	var related string
	if err = pool.QueryRow(ctx, `SELECT count(*),COALESCE(min(related_wealth_account_id::text),'') FROM transaction WHERE household_id=$1`, household).Scan(&count, &related); err != nil {
		t.Fatal(err)
	}
	if count != 1 || related != wealth {
		t.Fatalf("transactions=%d wealth=%s want=%s", count, related, wealth)
	}
}

func TestFinancialEmailWhitespaceZeroRequiresReview(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":" 0 ","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago","provider_account_hint":"Investasi","provider_reference":"zero","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err = NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var transactions int
	var status string
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, household).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if transactions != 0 || status != "REVIEW" {
		t.Fatalf("transactions=%d observation=%s", transactions, status)
	}
}

func seedFinancialEmail(t *testing.T, ctx context.Context, pool *pgxpool.Pool, stamp int64, status string) (household, user, account, wealth, source string) {
	t.Helper()
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("financial email %d", stamp)).Scan(&household); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, fmt.Sprintf("financial-%d@test.invalid", stamp)).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Bank Jago','BANK','SPENDING_ONLY') RETURNING id`, household).Scan(&account); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Investasi','Provider','ASSET','BROKERAGE','INVESTMENT') RETURNING id`, household).Scan(&wealth); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,'Jago','jago','SYSTEM')`, household, account)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,'Jago Autodebit','jago autodebit','SYSTEM')`, household, account); err != nil {
		t.Fatal(err)
	}
	var financialSource string
	if err = pool.QueryRow(ctx, `INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Example Provider',$2,ARRAY['CASH_MOVEMENT','WEALTH_VALUE'],$3,$4,$5) RETURNING id`, household, fmt.Sprintf("provider-%d@test.invalid", stamp), wealth, status, user).Scan(&financialSource); err != nil {
		t.Fatal(err)
	}
	source = seedFinancialEmailFor(t, ctx, pool, household, financialSource)
	return
}

func seedFinancialEmailFor(t *testing.T, ctx context.Context, pool *pgxpool.Pool, household, financialSource string) string {
	t.Helper()
	var source string
	id := fmt.Sprintf("financial-event-%d", testsupport.UniqueStamp())
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'RECEIVED') RETURNING id`, household, id, []byte(id)).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO financial_email_event(source_event_id,financial_source_id,observed_sender,message_id,subject,body) VALUES($1,$2,'provider@test.invalid',$3,'test','Transaksi Rp3.000.000,00 Rp1.500.000,00 Rp100,00 Rp200,00')`, source, financialSource, id); err != nil {
		t.Fatal(err)
	}
	return source
}

func TestResolutionReviewPersistsTheResolvedEntity(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	stamp := testsupport.UniqueStamp()
	var household, account, wealth string
	if err = pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("resolution-%d", stamp)).Scan(&household); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Bank Jago','BANK','FULL_LEDGER') RETURNING id`, household).Scan(&account); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Bibit Growth','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, household).Scan(&wealth); err != nil {
		t.Fatal(err)
	}
	var source, observation string
	if err = pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, household, fmt.Sprintf("res-%d", stamp), []byte(fmt.Sprintf("res-%d", stamp))).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'CASH_MOVEMENT','{}'::jsonb,'PENDING') RETURNING id`, household, source).Scan(&observation); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err = (&Processor{pool: pool}).resolutionReview(ctx, tx, household, source, observation, account, "", nil, ""); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var resolvedAccount *string
	if err = pool.QueryRow(ctx, `SELECT resolved_account_id::text FROM financial_email_observation WHERE id=$1`, observation).Scan(&resolvedAccount); err != nil {
		t.Fatal(err)
	}
	if resolvedAccount == nil || *resolvedAccount != account {
		t.Fatalf("the resolved funding account must be persisted for the Inbox: %v", resolvedAccount)
	}
	var raw []byte
	if err = pool.QueryRow(ctx, `SELECT decision FROM review_item WHERE financial_email_observation_id=$1`, observation).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var decision reviewdec.Decision
	if err = json.Unmarshal(raw, &decision); err != nil {
		t.Fatal(err)
	}
	if len(decision.MissingFacts) != 1 || decision.MissingFacts[0] != "wealth_account" {
		t.Fatalf("only the unresolved entity may be requested: %v", decision.MissingFacts)
	}
}

func TestFinancialEmailTerminalFailureFinalizesSourceAndPreview(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, user, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var previewID string
	if err := pool.QueryRow(ctx, `INSERT INTO financial_email_preview(household_id,financial_source_id,subject,body,status,created_by_user_id,source_config_version)
		SELECT $1,e.financial_source_id,'s','b','PROCESSING',$3,fs.config_version FROM financial_email_event e JOIN financial_email_source fs ON fs.id=e.financial_source_id WHERE e.source_event_id=$2 RETURNING id`, h, source, user).Scan(&previewID); err != nil {
		t.Fatal(err)
	}
	p := NewProcessor(pool, &integrationGateway{raw: `{"observations":[]}`})
	for i := 0; i < 2; i++ {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.TerminalFailureTx(ctx, tx, source); err != nil {
			t.Fatal(err)
		}
		if err := p.TerminalPreviewFailureTx(ctx, tx, previewID, nil); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var status, preview string
	var actions int
	if err := pool.QueryRow(ctx, `SELECT s.processing_status,(SELECT status FROM financial_email_preview WHERE id=$2),(SELECT count(*) FROM integration_action WHERE household_id=s.household_id AND dedupe_key=s.id::text) FROM source_event s WHERE s.id=$1`, source, previewID).Scan(&status, &preview, &actions); err != nil {
		t.Fatal(err)
	}
	if status != "FAILED" || preview != "FAILED" || actions != 1 {
		t.Fatalf("source=%s preview=%s actions=%d, want FAILED/FAILED/1", status, preview, actions)
	}
}

func TestCashMovementSerializesOnLedgerEventLock(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, account, wealth, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	at, amount, movement := "2026-09-09T10:00:00+07:00", "4100000", "CONTRIBUTION"
	v := observation{Kind: "CASH_MOVEMENT", MovementType: &movement, AmountIDR: &amount, OccurredAt: &at, Confidence: .99}
	var observationID string
	if err := pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status,resolved_account_id,resolved_wealth_account_id) VALUES($1,$2,0,'CASH_MOVEMENT','{}','PENDING',$3,$4) RETURNING id`, household, source, account, wealth).Scan(&observationID); err != nil {
		t.Fatal(err)
	}
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(ctx)
	if err := reviewdomain.LockLedgerEvent(ctx, holder, household, amount); err != nil {
		t.Fatal(err)
	}
	blocked, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocked.Rollback(ctx)
	waitCtx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	processor := &Processor{pool: pool}
	if err := processor.cash(waitCtx, blocked, household, source, "", observationID, wealth, true, v, emailEvidence{}); err == nil {
		t.Fatal("cash movement must wait for the ledger event lock before planning a transfer")
	}
}

func TestFinancialEmailMalformedObservedDateRoutesToReviewInsteadOfFailing(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	raw := `{"observations":[{"kind":"WEALTH_VALUE","movement_type":null,"amount_idr":null,"occurred_at":null,"funding_account_hint":null,"provider_account_hint":null,"provider_reference":null,"account_hint":"Investasi","value_idr":"5000000","observed_date":"kemarin","confidence":0.9}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatalf("a malformed observed_date must not fail the job: %v", err)
	}
	var status string
	var wealthObservations, reviews int
	if err := pool.QueryRow(ctx, `SELECT o.status,(SELECT count(*) FROM wealth_observation w WHERE w.financial_email_observation_id=o.id),(SELECT count(*) FROM review_item r WHERE r.financial_email_observation_id=o.id AND r.status IN ('OPEN','PENDING_SEND')) FROM financial_email_observation o WHERE o.source_event_id=$1`, source).Scan(&status, &wealthObservations, &reviews); err != nil {
		t.Fatal(err)
	}
	if status != "REVIEW" || wealthObservations != 0 || reviews != 1 {
		t.Fatalf("status=%s wealthObservations=%d reviews=%d", status, wealthObservations, reviews)
	}
}

func TestFinancialEmailConflictReviewAdvertisesOnlyExecutableActions(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	h, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	var financialSource string
	if err := pool.QueryRow(ctx, `SELECT financial_source_id::text FROM financial_email_event WHERE source_event_id=$1`, source).Scan(&financialSource); err != nil {
		t.Fatal(err)
	}
	contribution := func(movement string) string {
		return `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"` + movement + `","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"actions-ref","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	}
	if err := NewProcessor(pool, &integrationGateway{raw: contribution("CONTRIBUTION")}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	conflict := seedFinancialEmailFor(t, ctx, pool, h, financialSource)
	if err := NewProcessor(pool, &integrationGateway{raw: contribution("ASSET_PURCHASE")}).Process(ctx, Payload{SourceEventID: conflict}); err != nil {
		t.Fatal(err)
	}
	var actions []string
	if err := pool.QueryRow(ctx, `SELECT ARRAY(SELECT jsonb_array_elements_text(decision->'allowedActions')) FROM review_item WHERE review_type='CONFLICTING_EVIDENCE' AND financial_email_observation_id IN (SELECT id FROM financial_email_observation WHERE source_event_id=$1)`, conflict).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || actions[0] != "IGNORE" {
		t.Fatalf("allowed actions = %v, want only the executable IGNORE", actions)
	}
}

func TestFinancialEmailWithdrawalNeedsNoWealthBinding(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	if _, err := pool.Exec(ctx, `UPDATE financial_email_source SET default_wealth_account_id=NULL WHERE id=(SELECT financial_source_id FROM financial_email_event WHERE source_event_id=$1)`, source); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE wealth_account SET active=false WHERE household_id=$1`, household); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"WITHDRAWAL","amount_idr":"1500000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"Unknown Fund","provider_reference":"no-wealth","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err := NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var purpose, observed string
	if err := pool.QueryRow(ctx, `SELECT t.purpose,o.status FROM financial_email_observation o JOIN transaction t ON t.id=o.transaction_id WHERE o.source_event_id=$1`, source).Scan(&purpose, &observed); err != nil {
		t.Fatalf("a withdrawal without a wealth account must still record the transfer: %v", err)
	}
	if purpose != "INTERNAL_TRANSFER" || observed != "APPLIED" {
		t.Fatalf("purpose=%s observation=%s", purpose, observed)
	}
}

func TestFinancialEmailUnsupportedModelFactsRequireReview(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	if _, err = pool.Exec(ctx, `UPDATE source_event SET received_at='2026-09-08T10:00:00+07:00' WHERE id=$1`, source); err != nil {
		t.Fatal(err)
	}
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"300000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"amount-mismatch","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99},{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"1500000","occurred_at":"2026-09-08T12:00:00+07:00","funding_account_hint":"Jago Autodebit","provider_account_hint":"","provider_reference":"late-time","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err = NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var transactions, reviews int
	var statuses string
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, household).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*),string_agg(status,',' ORDER BY ordinal) FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&reviews, &statuses); err != nil {
		t.Fatal(err)
	}
	var reviewItems int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE financial_email_observation_id IN (SELECT id FROM financial_email_observation WHERE source_event_id=$1)`, source).Scan(&reviewItems); err != nil {
		t.Fatal(err)
	}
	if transactions != 0 || reviews != 2 || statuses != "REVIEW,REVIEW" || reviewItems != 2 {
		t.Fatalf("transactions=%d observations=%d statuses=%s reviews=%d", transactions, reviews, statuses, reviewItems)
	}
}

func TestFinancialEmailWordOnlyAccountHintRequiresReview(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	household, _, _, _, source := seedFinancialEmail(t, ctx, pool, testsupport.UniqueStamp(), "ACTIVE")
	raw := `{"observations":[{"kind":"CASH_MOVEMENT","movement_type":"CONTRIBUTION","amount_idr":"3000000","occurred_at":"2026-09-08T10:00:00+07:00","funding_account_hint":"Bank Jago ****5678","provider_account_hint":"","provider_reference":"word-only","account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.99}]}`
	if err = NewProcessor(pool, &integrationGateway{raw: raw}).Process(ctx, Payload{SourceEventID: source}); err != nil {
		t.Fatal(err)
	}
	var transactions int
	var status, reviewType string
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, household).Scan(&transactions); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE source_event_id=$1`, source).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT review_type FROM review_item WHERE financial_email_observation_id=(SELECT id FROM financial_email_observation WHERE source_event_id=$1)`, source).Scan(&reviewType); err != nil {
		t.Fatal(err)
	}
	if transactions != 0 || status != "REVIEW" || reviewType != "FINANCIAL_EMAIL_RESOLUTION" {
		t.Fatalf("transactions=%d observation=%s review=%s", transactions, status, reviewType)
	}
}
