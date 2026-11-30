package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func lastReply(t *testing.T, ctx context.Context, f agentIntegrationFixture) string {
	t.Helper()
	var text string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT COALESCE((SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND NOT payload_json ? 'review_request_id' ORDER BY created_at DESC,id DESC LIMIT 1),'')`, f.chatID).Scan(&text))
	return text
}

func recordCall(id, arguments string) gateway.ToolCall {
	return gateway.ToolCall{CallID: id, Name: "record_transaction", Arguments: json.RawMessage(arguments)}
}

const kopiRecordArgs = `{"type":"EXPENSE","amount_idr":"26500","merchant":"Kopi Kenangan","category_slug":"makan","description":null,"note":null,"date_reference":"TODAY","date_provenance":"USER_STATED","explicit_date":null,"local_time":"15.00","ambiguous":false,"confidence":0.95,"category_confidence":0.9}`

func seedCategory(t *testing.T, ctx context.Context, f agentIntegrationFixture, slug, name string) string {
	t.Helper()
	var id string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, f.householdID, name, slug).Scan(&id))
	return id
}

func TestRecordTurnIsOneModelCallWithADeterministicDetailedReply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-record")
	seedCategory(t, ctx, f, "makan", "Makan & Minum")
	model := &capturingGateway{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", kopiRecordArgs)}}}}
	sourceID, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "kopi kenangan 26.500 jam 15.00", 0)
	mustAgentTest(t, err)
	if len(model.requests) != 1 {
		t.Fatalf("a fully known mutation needs one model call, got %d", len(model.requests))
	}
	reply := lastReply(t, ctx, f)
	for _, want := range []string{"✅", "Kopi Kenangan", "Rp26.500", "Makan & Minum", "15:00"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("reply %q is missing %q", reply, want)
		}
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='ASSISTANT' AND message_text=$2`, sourceID, reply); n != 1 {
		t.Fatalf("the reply must be stored once as the ASSISTANT turn, got %d", n)
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM transaction t JOIN merchant m ON m.id=t.merchant_id WHERE t.household_id=$1 AND m.normalized_name='Kopi Kenangan'`, f.householdID); n != 1 {
		t.Fatalf("the typed merchant was not resolved to a merchant row (%d)", n)
	}
}

func TestNeedsReviewReplyPointsAtTheCardBelow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-review-reply")
	args := strings.Replace(kopiRecordArgs, `"category_slug":"makan"`, `"category_slug":null`, 1)
	model := &capturingGateway{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", args)}}}}
	_, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "kopi kenangan 26.500", 0)
	mustAgentTest(t, err)
	var reply string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Kucatat dulu%'`, f.chatID).Scan(&reply))
	if strings.Contains(reply, "Kotak Tinjauan") || !strings.Contains(reply, "kartu di bawah") || strings.Contains(reply, "✅") {
		t.Fatalf("needs-review reply = %q", reply)
	}
}

func TestMemoryKeepsFailuresAndSkipsBookkeepingRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-memory")
	p := NewProcessor(f.pool, nil)
	state := *f.state
	mustAgentTest(t, p.finishAgentFailure(ctx, &state, "Aku belum bisa memproses permintaan ini.", "UNSAFE_TOOL_CALL"))
	for index := 0; index < 8; index++ {
		mustAgentTest(t, p.persistTurn(ctx, f.householdID, "", f.update, "TOOL", "Agent transaction references.", "agent_transaction_refs", map[string]any{"transaction_refs": []string{"x"}}))
	}
	for index := 0; index < 4; index++ {
		mustAgentTest(t, p.persistTurn(ctx, f.householdID, "", f.update, "USER", fmt.Sprintf("pertanyaan %d", index), "", nil))
		mustAgentTest(t, p.persistTurn(ctx, f.householdID, "", f.update, "TOOL", "", "query_spending", map[string]any{"net_expense_idr": "1000"}))
		mustAgentTest(t, p.persistTurn(ctx, f.householdID, "", f.update, "ASSISTANT", fmt.Sprintf("jawaban %d", index), "", nil))
	}
	turns, err := p.recentConversation(ctx, f.householdID, f.chatID, "00000000-0000-4000-8000-000000000001")
	mustAgentTest(t, err)
	whole, failures := 0, 0
	for _, turn := range turns {
		if turn.Tool == "agent_transaction_refs" {
			t.Fatal("a bookkeeping ref row reached model memory")
		}
		if turn.Role == "USER" && !turn.Compacted {
			whole++
		}
		if turn.Failure == "UNSAFE_TOOL_CALL" {
			failures++
		}
	}
	if whole != verbatimExchanges || failures != 1 {
		t.Fatalf("whole user exchanges=%d (want %d), failure turns=%d (want 1): %+v", whole, verbatimExchanges, failures, turns)
	}
}

func TestGatewayOutageDefersTheMessageAndRecoversNormally(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-defer")
	seedCategory(t, ctx, f, "makan", "Makan & Minum")
	down := &capturingGateway{err: &gateway.UnavailableError{Err: errors.New("dial tcp: connection refused")}}
	sourceID, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, down), "kopi kenangan 26.500", 0)
	if !IsGatewayDeferral(err) || !IsGatewayUnavailable(err) {
		t.Fatalf("an outage must defer the message, got %v", err)
	}
	if permanent := TextFailurePolicy(err, 5); IsGatewayDeferral(permanent) == false {
		t.Fatalf("a deferral must never become terminal by attempts: %v", permanent)
	}
	mustAgentTest(t, func() error {
		err := NewProcessor(f.pool, down).ProcessAgent(ctx, sourceID)
		if !IsGatewayDeferral(err) {
			return fmt.Errorf("second attempt: %v", err)
		}
		return nil
	}())
	if n := countRows(t, ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID); n != 0 {
		t.Fatalf("an outage recorded %d transactions", n)
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2`, f.chatID, gatewayDeferredMessage); n != 1 {
		t.Fatalf("the saved notice must be sent exactly once, got %d", n)
	}
	var status string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, sourceID).Scan(&status))
	if status != "RECEIVED" {
		t.Fatalf("a deferred message stays unprocessed, got %s", status)
	}
	up := &capturingGateway{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", kopiRecordArgs)}}}}
	mustAgentTest(t, NewProcessor(f.pool, up).ProcessAgent(ctx, sourceID))
	if n := countRows(t, ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1 AND counterparty_name='Kopi Kenangan' AND status='CONFIRMED'`, f.householdID); n != 1 {
		t.Fatal("the recovered message was not recorded through the agent")
	}
	if reply := lastReply(t, ctx, f); !strings.Contains(reply, "Tersimpan: Kopi Kenangan") {
		t.Fatalf("recovered reply = %q", reply)
	}
	turns, err := NewProcessor(f.pool, nil).recentConversation(ctx, f.householdID, f.chatID, "00000000-0000-4000-8000-000000000002")
	mustAgentTest(t, err)
	for _, turn := range turns {
		if turn.Tool == gatewayDeferredTool {
			t.Fatal("the deferral bookkeeping row reached model memory")
		}
	}
}

func TestGatewayOutageGivesUpAfterADay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-defer-giveup")
	down := &capturingGateway{err: &gateway.StatusError{StatusCode: 503}}
	p := NewProcessor(f.pool, down)
	sourceID, err := runEvidenceTurn(t, ctx, f, p, "kopi 25rb", 0)
	if !IsGatewayDeferral(err) {
		t.Fatalf("first attempt must defer, got %v", err)
	}
	_, err = f.pool.Exec(ctx, `UPDATE source_event SET received_at=now()-interval '25 hours' WHERE id=$1`, sourceID)
	mustAgentTest(t, err)
	err = p.ProcessAgent(ctx, sourceID)
	var permanent interface{ Permanent() bool }
	if IsGatewayDeferral(err) || !errors.As(TextFailurePolicy(err, 1), &permanent) || !permanent.Permanent() {
		t.Fatalf("after a day the message must fail terminally, got %v", err)
	}
	mustAgentTest(t, p.HandleTerminalTextFailure(ctx, sourceID, err))
	var status string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, sourceID).Scan(&status))
	if reply := lastReply(t, ctx, f); status != "FAILED" || reply != terminalTextUnavailableMessage || !strings.Contains(reply, "kirim ulang") {
		t.Fatalf("give-up: status=%s reply=%q", status, reply)
	}
}

func TestGatewayOutageWithABoundCardCreatesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-defer-card")
	seedCategory(t, ctx, f, "makan", "Makan")
	reviewID, transactionID := createAgentTransactionReview(t, ctx, f, "36500", 611)
	down := &capturingGateway{err: &gateway.UnavailableError{Err: errors.New("connection refused")}}
	for _, replyTo := range []int64{0, 611} {
		if _, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, down), "makan", replyTo); !IsGatewayDeferral(err) {
			t.Fatalf("replyTo=%d: a bound answer must wait for the gateway, got %v", replyTo, err)
		}
	}
	var reviewStatus, transactionStatus string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT r.status,t.status FROM review_request r JOIN transaction t ON t.id=r.transaction_id WHERE r.id=$1 AND t.id=$2`, reviewID, transactionID).Scan(&reviewStatus, &transactionStatus))
	if reviewStatus != "OPEN" || transactionStatus != "NEEDS_REVIEW" || countRows(t, ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID) != 1 {
		t.Fatalf("an outage touched the bound review: review=%s transaction=%s", reviewStatus, transactionStatus)
	}
}

func TestUnservablePeriodsAreRecoverableReadResults(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-periods")
	p := NewProcessor(f.pool, nil)
	for _, tc := range []struct {
		args   map[string]any
		status string
	}{
		{map[string]any{"period": "CURRENT_CYCLE"}, "CYCLE_UNAVAILABLE"},
		{map[string]any{"period": "CUSTOM", "from_date": "2020-01-01", "to_date": "2026-01-01"}, "RANGE_OUT_OF_BOUNDS"},
		{map[string]any{"period": "CUSTOM", "from_date": "kemarin", "to_date": "2026-01-01"}, "INVALID_RANGE"},
	} {
		result, err := p.executeAgentRead(ctx, f.state, gateway.ToolCall{Name: "query_spending"}, tc.args, "fixture")
		if err != nil || result.Status != tc.status || result.Facts["next_step"] == nil {
			t.Fatalf("%v: status=%s err=%v facts=%v", tc.args, result.Status, err, result.Facts)
		}
	}
}

func TestValidateCreateCoversDateAndTimeRules(t *testing.T) {
	base := createArgs{Type: "EXPENSE", Amount: "1000"}
	ok := base
	ok.LocalTime = strPtr("15.00")
	if err := validateCreate(ok); err != nil {
		t.Fatalf("15.00 is a valid local time: %v", err)
	}
	for name, mutate := range map[string]func(*createArgs){
		"bad local time":       func(a *createArgs) { a.LocalTime = strPtr("jam tiga") },
		"missing provenance":   func(a *createArgs) { a.DateReference = "TODAY" },
		"explicit without day": func(a *createArgs) { a.DateReference, a.DateProvenance = "EXPLICIT", strPtr("USER_STATED") },
		"bad explicit date": func(a *createArgs) {
			a.DateReference, a.DateProvenance, a.ExplicitDate = "EXPLICIT", strPtr("USER_STATED"), strPtr("3 Okt")
		},
	} {
		args := base
		mutate(&args)
		if err := validateCreate(args); err == nil {
			t.Fatalf("%s must be rejected by validateCreate", name)
		}
	}
}

func TestCorrectionsChangeAmountOnlyForSelfEnteredTransactions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-correct")
	var selfTx, bankTx, bankSource string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now(),'Warung Ibu',$2,now()) RETURNING id`, f.householdID, f.userID).Scan(&selfTx))
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_TEXT')`, selfTx, f.sourceID)
	mustAgentTest(t, err)
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',90000,'IDR',now(),'Toko Bank',$2,now()) RETURNING id`, f.householdID, f.userID).Scan(&bankTx))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, f.householdID, fmt.Sprintf("bank-%d", testsupport.UniqueStamp()), []byte("bank")).Scan(&bankSource))
	_, err = f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'BANK_EMAIL')`, bankTx, bankSource)
	mustAgentTest(t, err)
	p := NewProcessor(f.pool, nil)

	refused, _, err := p.agentStageCorrection(ctx, f.state, gateway.ToolCall{}, map[string]any{"search_text": "Toko Bank", "period": "TODAY", "amount_idr": "95000"})
	mustAgentTest(t, err)
	if refused.Status != "SOURCE_EVIDENCE_FIXES_AMOUNT" || countRows(t, ctx, f, `SELECT count(*) FROM telegram_pending_action WHERE transaction_id=$1`, bankTx) != 0 {
		t.Fatalf("a bank-backed amount change must be refused before staging: %#v", refused)
	}

	staged, _, err := p.agentStageCorrection(ctx, f.state, gateway.ToolCall{}, map[string]any{"search_text": "Warung Ibu", "period": "TODAY", "amount_idr": "27000", "merchant": "Warung Bu Siti"})
	mustAgentTest(t, err)
	if staged.Status != "PENDING_CONFIRMATION" || staged.confirmationToken == "" {
		t.Fatalf("self-entered correction was not staged: %#v", staged)
	}
	var minutes float64
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at-now())/60 FROM telegram_pending_action WHERE transaction_id=$1 AND status='PENDING'`, selfTx).Scan(&minutes))
	if minutes < 29 || minutes > 31 {
		t.Fatalf("pending correction must wait 30 minutes, got %.1f", minutes)
	}
	if reply := lastReply(t, ctx, f); !strings.Contains(reply, "nominal → Rp27.000") || !strings.Contains(reply, "merchant → Warung Bu Siti") {
		t.Fatalf("staged correction reply = %q", reply)
	}
	handled, err := p.processPendingEdit(ctx, f.householdID, f.update, f.sourceID, true, staged.confirmationToken)
	mustAgentTest(t, err)
	var amount, merchant string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT amount::text,counterparty_name FROM transaction WHERE id=$1`, selfTx).Scan(&amount, &merchant))
	if !handled || amount != "27000" || merchant != "Warung Bu Siti" {
		t.Fatalf("confirmed correction: handled=%v amount=%s merchant=%s", handled, amount, merchant)
	}
	var before, after string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT before_json->>'amount',after_json->>'amount' FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, selfTx).Scan(&before, &after))
	if before != "25000" || after != "27000" {
		t.Fatalf("audit before/after = %s/%s", before, after)
	}

	var categoryID, categoryTx string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Sementara','sementara-correct') RETURNING id`, f.householdID).Scan(&categoryID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,'IDR',now(),'Toko Kategori',$2,now()) RETURNING id`, f.householdID, f.userID).Scan(&categoryTx))
	staleCategory, _, err := p.agentStageCorrection(ctx, f.state, gateway.ToolCall{}, map[string]any{"search_text": "Toko Kategori", "period": "TODAY", "category_slug": "sementara-correct"})
	mustAgentTest(t, err)
	if staleCategory.Status != "PENDING_CONFIRMATION" {
		t.Fatalf("category correction was not staged: %#v", staleCategory)
	}
	_, err = f.pool.Exec(ctx, `UPDATE category SET active=false WHERE id=$1`, categoryID)
	mustAgentTest(t, err)
	repliesBefore := countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, f.chatID)
	_, err = p.processPendingEdit(ctx, f.householdID, f.update, f.sourceID, true, staleCategory.confirmationToken)
	mustAgentTest(t, err)
	var pendingStatus string
	var storedCategory *string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_action WHERE transaction_id=$1`, categoryTx).Scan(&pendingStatus))
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, categoryTx).Scan(&storedCategory))
	if pendingStatus != "CANCELLED" || storedCategory != nil || countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, f.chatID) != repliesBefore+1 {
		t.Fatalf("a category deactivated before Ya must cancel the correction with a reply: pending=%s category=%v", pendingStatus, storedCategory)
	}

	var refundTx string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'REFUND','CONFIRMED',10000,'IDR',now(),'Toko Retur',$2,now()) RETURNING id`, f.householdID, f.userID).Scan(&refundTx))
	refund, _, err := p.agentStageCorrection(ctx, f.state, gateway.ToolCall{}, map[string]any{"search_text": "Toko Retur", "period": "TODAY", "description": "Retur barang"})
	mustAgentTest(t, err)
	if refund.Status != "PENDING_CONFIRMATION" {
		t.Fatalf("a refund description correction was not staged: %#v", refund)
	}
	_, err = p.processPendingEdit(ctx, f.householdID, f.update, f.sourceID, true, refund.confirmationToken)
	mustAgentTest(t, err)
	var description string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT COALESCE(description,'') FROM transaction WHERE id=$1`, refundTx).Scan(&description))
	if description != "Retur barang" {
		t.Fatalf("a confirmed refund correction was dropped: description=%q", description)
	}
}

func TestPendingBatchDoesNotSwallowAnUnrelatedQuestion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-batch-unrelated")
	_, err := f.pool.Exec(ctx, `INSERT INTO telegram_pending_batch(household_id,telegram_user_id,telegram_chat_id,source_event_id,items_json,status) VALUES($1,$2,$2,$3,'[{"Type":"EXPENSE","Amount":"1000","Merchant":"A","CategorySlug":"","Description":"","Note":"","TransactionAt":"2026-11-01T10:00:00+07:00"}]'::jsonb,'PENDING')`, f.householdID, f.chatID, f.sourceID)
	mustAgentTest(t, err)
	model := &capturingGateway{script: []gateway.AgentResponse{{Text: "Pengeluaran bulan ini Rp0."}}}
	_, err = runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "berapa pengeluaran bulan ini?", 0)
	mustAgentTest(t, err)
	tools := model.toolNames(0)
	if !tools["pending_batch_decision"] || !tools["record_transaction"] || tools["confirm_pending_batch"] || tools["update_pending_batch"] {
		t.Fatalf("pending-batch turn catalog = %v", tools)
	}
	if lastReply(t, ctx, f) != "Pengeluaran bulan ini Rp0." || countRows(t, ctx, f, `SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND status='PENDING'`, f.householdID) != 1 {
		t.Fatal("the unrelated question was not answered or the batch was touched")
	}
}

func TestExplicitReplyToANonWorkflowMessageIsAnOrdinaryTurn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-reply-general")
	model := &capturingGateway{}
	_, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "kopi 20rb", 777)
	mustAgentTest(t, err)
	if turn := model.turnContext(t, 0); turn["workflow_scope"] != string(agentWorkflowGeneral) || !model.toolNames(0)["record_transaction"] {
		t.Fatalf("reply to a plain bot message: scope=%v tools=%v", turn["workflow_scope"], model.toolNames(0))
	}

	reviewID, _ := createAgentTransactionReview(t, ctx, f, "36500", 888)
	_, err = f.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reviewID)
	mustAgentTest(t, err)
	model = &capturingGateway{}
	_, err = runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "makan", 888)
	mustAgentTest(t, err)
	if len(model.requests) != 0 || lastReply(t, ctx, f) != closedCardReply {
		t.Fatalf("reply to a closed card: model calls=%d reply=%q", len(model.requests), lastReply(t, ctx, f))
	}
}

func TestTypedAnswersBindToCardsOnlyByDeterministicRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-cards")
	seedCategory(t, ctx, f, "makan", "Makan")
	first, firstTx := createAgentTransactionReview(t, ctx, f, "36500", 501)

	model := &capturingGateway{}
	_, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "kopi 20rb", 0)
	mustAgentTest(t, err)
	if len(model.requests) != 0 || countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2`, f.chatID, answerOrNewQuestion) != 1 {
		t.Fatalf("an amount text beside a waiting card must ask answer-or-new without calling the model (calls=%d)", len(model.requests))
	}
	model = &capturingGateway{}
	_, err = runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "masukin ke makan aja", 0)
	mustAgentTest(t, err)
	requireBoundToCard(t, model)

	second, _ := createAgentTransactionReview(t, ctx, f, "70000", 502)
	model = &capturingGateway{}
	_, err = runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "makan", 0)
	mustAgentTest(t, err)
	if len(model.requests) != 0 {
		t.Fatal("an answer fitting two cards must not reach the model")
	}
	var markup string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT payload_json->'reply_markup'::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Untuk yang mana%' ORDER BY created_at DESC LIMIT 1`, f.chatID).Scan(&markup))
	var token string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT o.token::text FROM telegram_pending_card_choice_option o JOIN telegram_pending_card_choice c ON c.id=o.choice_id WHERE c.household_id=$1 AND o.review_request_id=$2`, f.householdID, first).Scan(&token))
	if !strings.Contains(markup, callbackPendingCardPrefix+token) || !strings.Contains(markup, "Rp36.500") || !strings.Contains(markup, "Rp70.000") {
		t.Fatalf("pick buttons = %s", markup)
	}
	requireCategoryStep(t, ctx, f, first)
	requireCategoryStep(t, ctx, f, second)
	tap := f.update
	tap.Message.MessageID = 9999
	mustAgentTest(t, func() error {
		_, err := NewProcessor(f.pool, nil).processCardChoiceCallback(ctx, f.sourceID, f.householdID, tap, callbackPendingCardPrefix+token)
		return err
	}())
	var status, slug string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, firstTx).Scan(&status, &slug))
	if status != "CONFIRMED" || slug != "makan" {
		t.Fatalf("the picked card was not resolved: status=%s category=%s", status, slug)
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM review_request WHERE id=$1 AND status='OPEN'`, second); n != 1 {
		t.Fatal("the other card must stay open")
	}

	_, err = f.pool.Exec(ctx, `UPDATE review_request SET expires_at=now()-interval '1 minute' WHERE id=$1`, second)
	mustAgentTest(t, err)
	cards, err := NewProcessor(f.pool, nil).loadLiveReviewCards(ctx, f.householdID, f.chatID)
	mustAgentTest(t, err)
	if len(cards) != 0 {
		t.Fatalf("expired cards must not count, got %d", len(cards))
	}
}

func TestCardChoiceClaimIsAtomicWithItsApply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-card-claim")
	seedCategory(t, ctx, f, "makan", "Makan")
	first, firstTx := createAgentTransactionReview(t, ctx, f, "36500", 601)
	second, _ := createAgentTransactionReview(t, ctx, f, "70000", 602)
	requireCategoryStep(t, ctx, f, first)
	requireCategoryStep(t, ctx, f, second)
	_, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, &capturingGateway{}), "makan", 0)
	mustAgentTest(t, err)
	var choice, token string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT c.id::text,o.token::text FROM telegram_pending_card_choice_option o JOIN telegram_pending_card_choice c ON c.id=o.choice_id WHERE c.household_id=$1 AND o.review_request_id=$2`, f.householdID, first).Scan(&choice, &token))
	tap := f.update
	tap.Message.MessageID = 9999
	p := NewProcessor(f.pool, nil)
	p.cardChoiceFault = func() error { return errors.New("injected fault") }
	if _, err := p.processCardChoiceCallback(ctx, f.sourceID, f.householdID, tap, callbackPendingCardPrefix+token); err == nil {
		t.Fatal("injected fault was not returned")
	}
	if got := countRows(t, ctx, f, `SELECT count(*) FROM telegram_pending_card_choice WHERE id=$1 AND status='PENDING'`, choice); got != 1 {
		t.Fatalf("after injected fault the choice is not PENDING")
	}
	var status, slug string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, firstTx).Scan(&status, &slug))
	if status != "NEEDS_REVIEW" || slug != "" {
		t.Fatalf("fault applied the choice: status=%s category=%s", status, slug)
	}
	p.cardChoiceFault = nil
	mustAgentTest(t, func() error {
		_, err := p.processCardChoiceCallback(ctx, f.sourceID, f.householdID, tap, callbackPendingCardPrefix+token)
		return err
	}())
	if got := countRows(t, ctx, f, `SELECT count(*) FROM telegram_pending_card_choice WHERE id=$1 AND status='RESOLVED'`, choice); got != 1 {
		t.Fatalf("retry did not resolve the choice")
	}
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, firstTx).Scan(&status, &slug))
	if status != "CONFIRMED" || slug != "makan" {
		t.Fatalf("retry did not apply: status=%s category=%s", status, slug)
	}
	mustAgentTest(t, func() error {
		_, err := p.processCardChoiceCallback(ctx, f.sourceID, f.householdID, tap, callbackPendingCardPrefix+token)
		return err
	}())
	if got := countRows(t, ctx, f, `SELECT count(*) FROM telegram_pending_card_choice WHERE id=$1 AND status='RESOLVED'`, choice); got != 1 {
		t.Fatalf("second tap reopened the choice")
	}
}

func TestRetryOfACommittedTurnReSendsTheLostAnswerOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-recover")
	seedCategory(t, ctx, f, "makan", "Makan & Minum")
	model := &capturingGateway{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", kopiRecordArgs)}}}}
	p := NewProcessor(f.pool, model)
	sourceID, err := runEvidenceTurn(t, ctx, f, p, "kopi kenangan 26.500", 0)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `DELETE FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Tersimpan%'`, f.chatID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `DELETE FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='ASSISTANT'`, sourceID)
	mustAgentTest(t, err)
	for attempt := 0; attempt < 2; attempt++ {
		mustAgentTest(t, p.ProcessAgent(ctx, sourceID))
	}
	if len(model.requests) != 1 {
		t.Fatal("recovery must not call the model again")
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Tersimpan: Kopi Kenangan%'`, f.chatID); n != 1 {
		t.Fatalf("the lost answer must be re-sent exactly once, got %d", n)
	}
}

func TestBatchLaneFollowsTheSingleEntryRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-batch")
	seedCategory(t, ctx, f, "makan", "Makan")
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,'IDR',now()-interval '2 days','Bakso Pak Kumis',$2,now())`, f.householdID, f.userID)
	mustAgentTest(t, err)
	item := func(amount, merchant, category string) map[string]any {
		var slug any
		if category != "" {
			slug = category
		}
		return map[string]any{"type": "EXPENSE", "amount_idr": amount, "merchant": merchant, "category_slug": slug, "description": nil, "note": nil,
			"date_reference": "TODAY", "date_provenance": "USER_STATED", "explicit_date": nil, "local_time": "12:00", "ambiguous": false, "confidence": 1.0, "category_confidence": 1.0}
	}
	p := NewProcessor(f.pool, nil)
	staged, _, err := p.agentStageBatch(ctx, f.state, gateway.ToolCall{Name: "record_transaction_batch"}, map[string]any{"items": []any{
		item("20000", "Warteg", "makan"), item("15000", "Bakso Pak Kumis", "makan"), item("8000", "Fotokopi", ""),
	}})
	mustAgentTest(t, err)
	if reply := lastReply(t, ctx, f); !strings.Contains(reply, "Mirip yang sudah tercatat") || !strings.Contains(reply, "kategori belum ada") {
		t.Fatalf("staged list must show the duplicate and the missing category: %q", reply)
	}
	state := *f.state
	confirmed, _, err := p.agentFinalizePendingBatch(ctx, &state, gateway.ToolCall{Name: "pending_batch_decision"}, true, nil)
	mustAgentTest(t, err)
	if confirmed.Mutation["recorded"] != 2 || confirmed.Mutation["needs_review"] != 1 {
		t.Fatalf("batch outcome = %#v (staged %#v)", confirmed.Mutation, staged.Mutation)
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM transaction t JOIN review_request r ON r.transaction_id=t.id WHERE t.household_id=$1 AND t.counterparty_name='Fotokopi' AND t.status='NEEDS_REVIEW'`, f.householdID); n != 1 {
		t.Fatal("the category-less item must be recorded for review with a card")
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM transaction WHERE household_id=$1 AND counterparty_name='Warteg' AND merchant_id IS NOT NULL`, f.householdID); n != 1 {
		t.Fatal("batch merchants must be resolved to merchant rows")
	}
	if reply := lastReply(t, ctx, f); !strings.Contains(reply, "2 transaksi tersimpan") || !strings.Contains(reply, "1 lagi belum punya kategori") {
		t.Fatalf("batch outcome reply = %q", reply)
	}
}

func TestCycleResidualAuditStatementIsTyped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-42p18")
	tx, err := f.pool.Begin(ctx)
	mustAgentTest(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SAVEPOINT old_statement`)
	mustAgentTest(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id,after_json) VALUES($1,'TELEGRAM',$2,$3,'cycle_residual_case',$4,jsonb_build_object('residualIdr',$5,'agent_sprint',1))`, f.householdID, f.userID, "CYCLE_RESIDUAL_LEAVE_UNALLOCATED", f.sourceID, "125000")
	if err == nil || !strings.Contains(err.Error(), "42P18") {
		t.Fatalf("the untyped statement should reproduce 42P18, got %v", err)
	}
	_, err = tx.Exec(ctx, `ROLLBACK TO SAVEPOINT old_statement`)
	mustAgentTest(t, err)
	if _, err := tx.Exec(ctx, cycleResidualAuditSQL, f.householdID, f.userID, "CYCLE_RESIDUAL_LEAVE_UNALLOCATED", f.sourceID, "125000"); err != nil {
		t.Fatalf("typed residual audit failed: %v", err)
	}
}

func TestRepeatedReadsRunOnceAndTheLastPhaseAnswers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-reads")
	read := gateway.ToolCall{Name: "query_spending", Arguments: json.RawMessage(`{"period":"THIS_MONTH","from_date":null,"to_date":null}`)}
	model := &capturingGateway{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
		if len(request.Tools) == 0 {
			return gateway.AgentResponse{Text: "Totalnya Rp0 sejauh ini."}
		}
		read.CallID = fmt.Sprintf("read-%d", call)
		return gateway.AgentResponse{ResponseID: fmt.Sprintf("resp-%d", call), ToolCalls: []gateway.ToolCall{read}}
	}}
	sourceID, err := runEvidenceTurn(t, ctx, f, NewProcessor(f.pool, model), "pengeluaran bulan ini berapa", 0)
	mustAgentTest(t, err)
	if len(model.requests) != defaultAgentLimits.MaxModelPhases || len(model.requests[len(model.requests)-1].Tools) != 0 {
		t.Fatalf("the last phase must be offered no tools; calls=%d", len(model.requests))
	}
	if lastReply(t, ctx, f) != "Totalnya Rp0 sejauh ini." {
		t.Fatalf("final-phase answer was not sent: %q", lastReply(t, ctx, f))
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='TOOL' AND tool_name='query_spending'`, sourceID); n != 1 {
		t.Fatalf("an identical repeated read must run once, stored %d times", n)
	}
}

func TestRecentTransactionsPreferTheMembersOwnEntries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-recent")
	var otherUser string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Other','unused') RETURNING id`, fmt.Sprintf("other-%d@example.test", testsupport.UniqueStamp())).Scan(&otherUser))
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,created_at,confirmed_at) VALUES
		($1,'EXPENSE','CONFIRMED',1000,'IDR',now(),'mine',$2,now()-interval '5 minutes',now()),
		($1,'EXPENSE','CONFIRMED',2000,'IDR',now(),'theirs',$3,now(),now())`, f.householdID, f.userID, otherUser)
	mustAgentTest(t, err)
	recent, err := NewProcessor(f.pool, nil).recentAgentTransactions(ctx, f.householdID, f.sourceID, f.update)
	mustAgentTest(t, err)
	if len(recent) != 2 || recent[0]["entered_by_you"] != true || recent[1]["entered_by_you"] != false {
		t.Fatalf("recent transactions = %+v", recent)
	}
}

func TestAmbiguousCorrectionMerchantDoesNotApply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, "loop-ambiguous-merchant")
	var shortMerchant, longMerchant string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'AMBIGUOUS SHORT') RETURNING id`, f.householdID).Scan(&shortMerchant))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'AMBIGUOUS LONG') RETURNING id`, f.householdID).Scan(&longMerchant))
	long := "1128 5635 31"
	_, err := f.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'PAYEE DUP',$2),($1,$3,$4)`, f.householdID, shortMerchant, "PAYEE DUP BANK MANDIRI 1128 5635 31", longMerchant)
	mustAgentTest(t, err)
	var transactionID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now(),'Old Payee',$2,now()) RETURNING id`, f.householdID, f.userID).Scan(&transactionID))
	_, err = f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_TEXT')`, transactionID, f.sourceID)
	mustAgentTest(t, err)
	p := NewProcessor(f.pool, nil)
	staged, _, err := p.agentStageCorrection(ctx, f.state, gateway.ToolCall{}, map[string]any{"search_text": "Old Payee", "period": "TODAY", "merchant": long})
	mustAgentTest(t, err)
	if staged.Status != "PENDING_CONFIRMATION" || staged.confirmationToken == "" {
		t.Fatalf("ambiguous merchant correction was not staged: %#v", staged)
	}
	var actionID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT id::text FROM telegram_pending_action WHERE transaction_id=$1 AND status='PENDING'`, transactionID).Scan(&actionID))
	tx, err := f.pool.Begin(ctx)
	mustAgentTest(t, err)
	defer tx.Rollback(ctx)
	outcome, err := applyPendingCorrectionTx(ctx, tx, f.householdID, actionID, f.chatID)
	mustAgentTest(t, err)
	if outcome.Blocked != "UNUSABLE_MERCHANT" || outcome.Refused || outcome.Voided {
		t.Fatalf("unusable merchant correction outcome=%+v", outcome)
	}
	mustAgentTest(t, tx.Commit(ctx))
	var merchantID *string
	var counterparty, pendingStatus string
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT merchant_id::text,counterparty_name FROM transaction WHERE id=$1`, transactionID).Scan(&merchantID, &counterparty))
	mustAgentTest(t, f.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_action WHERE id=$1`, actionID).Scan(&pendingStatus))
	if merchantID != nil || counterparty != "Old Payee" || pendingStatus != "CANCELLED" {
		t.Fatalf("ambiguous correction changed the transaction: merchant=%v counterparty=%s pending=%s", merchantID, counterparty, pendingStatus)
	}
	if n := countRows(t, ctx, f, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transactionID); n != 0 {
		t.Fatalf("ambiguous correction wrote %d EDIT_TRANSACTION audit rows", n)
	}
}

func TestProgressNoticeNamesWhatTheTurnIsDoing(t *testing.T) {
	if progressNoticeFor(activityRecording) == progressNoticeFor(activityAnalyzing) || strings.Contains(progressNoticeFor(activityRecording), "analisis") || strings.Contains(progressNoticeFor(activityThinking), "analisis") {
		t.Fatal("a recording or thinking turn must not be described as an analysis")
	}
	for _, text := range []string{progressNoticeMessage, progressNoticeRecording, progressNoticeThinking} {
		if !strings.Contains(text, "menyusul") {
			t.Fatalf("every notice says the answer is coming: %q", text)
		}
	}
}
