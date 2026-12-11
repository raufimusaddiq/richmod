package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type agentWealthReviewFixture struct {
	observationID, reviewID, itemID string
}

func createAgentWealthReviewForChat(t *testing.T, ctx context.Context, f agentIntegrationFixture, chatID, messageID int64) agentWealthReviewFixture {
	t.Helper()
	var observationID, itemID, reviewID string
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO wealth_observation(household_id,institution,account_hint,observed_value_idr,status) VALUES($1,'Test Bank','Investasi',5000000,'PENDING') RETURNING id`, f.householdID).Scan(&observationID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN','{"version":1,"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, observationID).Scan(&itemID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,review_type,status,telegram_chat_id) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN',$3) RETURNING id`, f.householdID, itemID, chatID).Scan(&reviewID))
	_, err := f.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, reviewID)
	mustAgentTest(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reviewID, chatID, messageID)
	mustAgentTest(t, err)
	return agentWealthReviewFixture{observationID: observationID, reviewID: reviewID, itemID: itemID}
}

type assetPurchaseScene struct {
	f         agentIntegrationFixture
	p         *Processor
	created   agentWealthReviewFixture
	binding   *agentReviewBinding
	accountID string
	wealthID  string
}

func newAssetPurchaseScene(t *testing.T, label string, messageID int64) assetPurchaseScene {
	t.Helper()
	ctx := context.Background()
	f := newAgentIntegrationFixture(t, label)
	scene := assetPurchaseScene{f: f, p: NewProcessor(f.pool, nil)}
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Jago','BANK','FULL_LEDGER') RETURNING id`, f.householdID).Scan(&scene.accountID))
	mustAgentTest(t, f.pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Bibit','Bibit','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, f.householdID).Scan(&scene.wealthID))
	scene.created = createAgentWealthReviewForChat(t, ctx, f, f.chatID, messageID)
	binding, err := scene.p.exactAgentReviewBinding(ctx, f.householdID, f.chatID, messageID)
	mustAgentTest(t, err)
	if binding == nil || binding.TargetID != scene.created.observationID {
		t.Fatalf("binding=%#v", binding)
	}
	scene.binding = binding
	return scene
}

func (s assetPurchaseScene) state() *agentState {
	state := *s.f.state
	state.ReviewBinding = s.binding
	state.Now = time.Now().In(jakartaLocation())
	state.Update.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: s.binding.TelegramMessageID}
	return &state
}

func (s assetPurchaseScene) propose(t *testing.T, state *agentState) agentToolResult {
	t.Helper()
	args := map[string]any{"source_account_hint": "Jago", "wealth_account_hint": "Bibit", "date_reference": "TODAY", "explicit_date": nil, "local_time": "09:30"}
	result, _, err := s.p.agentProposeAssetPurchase(context.Background(), state, gateway.ToolCall{CallID: "asset-purchase", Name: toolProposeAssetPurchase}, args)
	mustAgentTest(t, err)
	return result
}

func (s assetPurchaseScene) confirm(t *testing.T, yes bool, token string) bool {
	t.Helper()
	handled, err := s.p.processPendingAssetPurchase(context.Background(), s.f.householdID, s.f.update, s.f.sourceID, yes, token)
	mustAgentTest(t, err)
	return handled
}

func (s assetPurchaseScene) wantUntouched(t *testing.T) {
	t.Helper()
	var transactions int
	var observation, review string
	mustAgentTest(t, s.f.pool.QueryRow(context.Background(), `SELECT count(*) FROM transaction WHERE household_id=$1 AND purpose='ASSET_PURCHASE'`, s.f.householdID).Scan(&transactions))
	mustAgentTest(t, s.f.pool.QueryRow(context.Background(), `SELECT wo.status,r.status FROM wealth_observation wo,review_request r WHERE wo.id=$1 AND r.id=$2`, s.created.observationID, s.created.reviewID).Scan(&observation, &review))
	if transactions != 0 || observation != "PENDING" || review != "OPEN" {
		t.Fatalf("asset purchase leaked: transactions=%d observation=%s review=%s", transactions, observation, review)
	}
}

func (s assetPurchaseScene) insertTransferAtProposalTime(t *testing.T, transactionType, status string) {
	t.Helper()
	ctx := context.Background()
	var at string
	mustAgentTest(t, s.f.pool.QueryRow(ctx, `SELECT context_json->'asset_purchase'->>'transaction_at' FROM review_conversation WHERE review_request_id=$1`, s.created.reviewID).Scan(&at))
	_, err := s.f.pool.Exec(ctx, `INSERT INTO transaction(household_id,account_id,type,status,amount,currency,transaction_at,created_by_user_id) VALUES($1,$2,$3,$4,5000000,'IDR',$5::timestamptz,$6)`, s.f.householdID, s.accountID, transactionType, status, at, s.f.userID)
	mustAgentTest(t, err)
}
