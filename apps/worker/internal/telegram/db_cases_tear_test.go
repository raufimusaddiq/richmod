package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/analyticscore"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tg1AnalyticalGateway struct {
	responses []gateway.AgentResponse
	requests  []gateway.AgentRequest
}

func (g *tg1AnalyticalGateway) AgentTurn(_ context.Context, _ string, req gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.requests = append(g.requests, req)
	i := len(g.requests) - 1
	if i >= len(g.responses) {
		return gateway.AgentResponse{}, fmt.Errorf("unexpected analytical phase")
	}
	return g.responses[i], nil
}

type tg1DBOp struct {
	Op  string `json:"op"`
	Idx int    `json:"idx"`
}

func tg1MustPool() (*pgxpool.Pool, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	return pgxpool.New(context.Background(), url)
}

func tg1AnalyticsCase(index int) error {
	questions := []struct {
		question  string
		reads     []string
		dependent string
	}{
		{"bulan ini paling naik di mana?", []string{"get_cycle_overview", "get_cycle_changes"}, "get_merchant_drivers"},
		{"kenapa expense cycle ini lebih besar?", []string{"get_cycle_overview", "get_cycle_changes"}, "get_supporting_transactions"},
		{"dibanding 3 cycle terakhir gimana?", []string{"get_cycle_overview", "get_cycle_changes"}, "get_category_drivers"},
		{"surplus cycle ini larinya ke mana?", []string{"get_cycle_overview", "get_savings_reconciliation"}, ""},
		{"net worth naik karena cashflow atau valuasi?", []string{"get_cycle_overview", "get_wealth_reconciliation", "get_cycle_data_quality"}, ""},
	}
	tc := questions[index]
	return tg1Recover(func() error {
		ctx := context.Background()
		f := tg1FixtureMust(fmt.Sprintf("analytics-%d", index))
		defer f.pool.Close()
		var salary, category, merchant string
		tg1Must(f.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture salary','fixture salary',true) RETURNING id`, f.householdID, f.userID).Scan(&salary))
		tg1Must(f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, f.householdID).Scan(&category))
		tg1Must(f.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Fixture cafe') RETURNING id`, f.householdID).Scan(&merchant))
		for i, date := range []string{"2026-05-01", "2026-06-01", "2026-07-01", "2026-08-01", "2026-09-01"} {
			var income string
			tg1Must(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now()) RETURNING id`, f.householdID, date).Scan(&income))
			_, err := f.pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,10000000,$4,'CONFIRMED',$5)`, salary, f.householdID, date, income, f.sourceID)
			tg1Must(err)
			if i < 4 {
				_, err = f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,category_id,merchant_id) VALUES($1,'EXPENSE','CONFIRMED',$2::numeric,($3::date::timestamp AT TIME ZONE 'Asia/Jakarta')+interval '4 days',now(),$4,$5)`, f.householdID, []string{"1350000", "1500000", "700000", "1400000"}[i], date, category, merchant)
				tg1Must(err)
			}
		}
		state := f.state
		state.ModelPhases = 0
		state.Now = time.Date(2026, 9, 10, 12, 0, 0, 0, jakartaLocation())
		state.Tools = AgentFinanceTools(nil, false, false)
		state.TurnContext = map[string]any{"user_message": tc.question}
		model := &tg1AnalyticalGateway{}
		first := gateway.AgentResponse{ResponseID: "first"}
		for i, name := range tc.reads {
			first.ToolCalls = append(first.ToolCalls, gateway.ToolCall{CallID: fmt.Sprintf("first-%d", i), Name: name, Arguments: json.RawMessage(`{"cycle_start":"2026-08-01"}`)})
		}
		model.responses = append(model.responses, first)
		if tc.dependent != "" {
			model.responses = append(model.responses, gateway.AgentResponse{ResponseID: "dependent", ToolCalls: []gateway.ToolCall{{CallID: "dependent", Name: tc.dependent, Arguments: json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`)}}})
		}
		message := "Pengeluaran cycle Rp1.400.000. Bandingkan data pendukung sebelum membahasnya."
		model.responses = append(model.responses, gateway.AgentResponse{Text: message})
		p := NewProcessor(f.pool, nil)
		tg1Must(p.runAgentLoop(ctx, model, state))
		if state.SideEffects != 0 || len(model.requests) != len(model.responses) {
			return fmt.Errorf("side effects=%d phases=%d", state.SideEffects, len(model.requests))
		}
		facts, err := analyticscore.Load(ctx, f.pool, f.householdID, "2026-08-01", state.Now)
		tg1Must(err)
		if state.History[0].Facts["facts_version"] != facts.Version {
			return fmt.Errorf("Telegram forked fact engine")
		}
		cash := state.History[0].Facts["cashflow"]
		raw, err := json.Marshal(cash)
		tg1Must(err)
		canonical, err := json.Marshal(facts.Cashflow)
		tg1Must(err)
		if string(raw) != string(canonical) {
			var rawValue, canonicalValue any
			tg1Must(json.Unmarshal(raw, &rawValue))
			tg1Must(json.Unmarshal(canonical, &canonicalValue))
			if fmt.Sprint(rawValue) != fmt.Sprint(canonicalValue) {
				return fmt.Errorf("Telegram cashflow differs: %s vs %s", raw, canonical)
			}
		}
		for i, req := range model.requests {
			for _, tool := range req.Tools {
				if tool.Name == "render_cycle_commentary" {
					return fmt.Errorf("Telegram response protocol changed")
				}
			}
			if i > 0 && len(req.ToolOutputs) == 0 {
				return fmt.Errorf("native dependent continuation missing")
			}
			payload, err := json.Marshal(req)
			tg1Must(err)
			for _, id := range []string{f.householdID, f.userID, salary, category, merchant} {
				if strings.Contains(string(payload), id) {
					return fmt.Errorf("canonical ID reached Telegram model")
				}
			}
		}
		var reply string
		tg1Must(f.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'chat_id'=$1 ORDER BY created_at DESC LIMIT 1`, fmt.Sprint(f.chatID)).Scan(&reply))
		if reply != message {
			return fmt.Errorf("natural reply altered: %q", reply)
		}
		var count int
		tg1Must(f.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&count))
		if count != 9 {
			return fmt.Errorf("analytical turn mutated ledger: %d", count)
		}
		return nil
	})
}

func tg1SeedDuplicateE(ctx context.Context, pool *pgxpool.Pool, stamp int64) (household, userID string, chatID int64, sourceID, duplicateID, targetID, reviewID, dupItemID string, err error) {
	chatID = stamp
	err = pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg duplicate %d", stamp)).Scan(&household)
	if err != nil {
		return
	}
	err = pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("tg-duplicate-%d@example.test", stamp)).Scan(&userID)
	if err != nil {
		return
	}
	if _, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, userID); err != nil {
		return
	}
	if _, err = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1::bigint,$2,$3)`, stamp, household, userID); err != nil {
		return
	}
	if _, err = pool.Exec(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Utama','BANK','FULL_LEDGER')`, household); err != nil {
		return
	}
	err = pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, household, fmt.Sprintf("dup-%d", stamp), []byte(fmt.Sprintf("dup-%d", stamp))).Scan(&sourceID)
	if err != nil {
		return
	}
	at := tg1Now()
	err = pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name) VALUES($1,'EXPENSE','NEEDS_REVIEW',57500,'IDR',$2,'Indomaret') RETURNING id`, household, at).Scan(&duplicateID)
	if err != nil {
		return
	}
	err = pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,'IDR',$2,'Indomaret',now()) RETURNING id`, household, at.Add(-30*time.Minute)).Scan(&targetID)
	if err != nil {
		return
	}
	if _, err = pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'RECEIPT_IMAGE','{}')`, duplicateID, sourceID); err != nil {
		return
	}
	decision := fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"missingFacts":["duplicate_relationship"]}`)
	err = pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, household, duplicateID, decision).Scan(&dupItemID)
	if err != nil {
		return
	}
	err = pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE','OPEN',$4::bigint) RETURNING id`, household, dupItemID, duplicateID, chatID).Scan(&reviewID)
	if err != nil {
		return
	}
	if _, err = pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, reviewID); err != nil {
		return
	}
	return
}

func tg1Now() time.Time { return time.Now() }

func tg1SeedTelegramRawE(pool *pgxpool.Pool, householdID, kind string, payload map[string]any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	var sourceID string
	if err := pool.QueryRow(context.Background(), "INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'RECEIVED') RETURNING id", householdID, kind, fmt.Sprintf("%s-%d", kind, testsupport.UniqueStamp()), raw).Scan(&sourceID); err != nil {
		return "", err
	}
	if _, err := pool.Exec(context.Background(), "INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)", sourceID, string(raw)); err != nil {
		return "", err
	}
	return sourceID, nil
}

func tg1IgnoreCase(name string, pool *pgxpool.Pool) error {
	ctx := context.Background()
	stamp := testsupport.UniqueStamp()
	household, user, chat, _, transaction, _, request, item, err := tg1SeedDuplicateE(ctx, pool, stamp)
	if err != nil {
		return err
	}
	var bankSource string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, household, fmt.Sprintf("ignore-%d", stamp), []byte(fmt.Sprintf("ignore-%d", stamp))).Scan(&bankSource); err != nil {
		return err
	}
	if name != "transaction" {
		if _, err = pool.Exec(ctx, `UPDATE review_item SET transaction_id=NULL,source_event_id=$2,review_type='UNKNOWN_BANK_TEMPLATE',decision='{"version":1,"reasonCode":"UNKNOWN_BANK_TEMPLATE","allowedActions":["COMPLETE_BANK_FACTS","IGNORE"]}'::jsonb WHERE id=$1`, item, bankSource); err != nil {
			return err
		}
		if _, err = pool.Exec(ctx, `UPDATE review_request SET transaction_id=NULL,review_type='UNKNOWN_BANK_TEMPLATE' WHERE id=$1`, request); err != nil {
			return err
		}
	}
	if _, err = pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,769)`, request, chat); err != nil {
		return err
	}
	actor, message, callbackHousehold := chat, int64(769), household
	switch name {
	case "wrong_message":
		message++
	case "unauthorized_actor":
		actor++
	case "inactive_member":
		if _, err = pool.Exec(ctx, `UPDATE household_member SET active=false WHERE household_id=$1 AND user_id=$2`, household, user); err != nil {
			return err
		}
	case "cross_household":
		if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES('Other ignore household') RETURNING id`).Scan(&callbackHousehold); err != nil {
			return err
		}
	case "disallowed_action":
		if _, err = pool.Exec(ctx, `UPDATE review_item SET decision='{"version":1,"reasonCode":"UNKNOWN_BANK_TEMPLATE","allowedActions":["COMPLETE_BANK_FACTS"]}'::jsonb WHERE id=$1`, item); err != nil {
			return err
		}
	}
	data := "review:ignore"
	if name == "bank_foreign_tap" {
		data = "review:confirm"
	}
	callback := func() (string, error) {
		return tg1SeedTelegramRawE(pool, callbackHousehold, "TELEGRAM_CALLBACK", map[string]any{"callback_query": map[string]any{
			"id": fmt.Sprint(testsupport.UniqueStamp()), "data": data, "from": map[string]any{"id": actor},
			"message": map[string]any{"message_id": message, "chat": map[string]any{"id": chat}},
		}})
	}
	processor := NewProcessor(pool, nil)
	for attempt := 0; attempt < 2; attempt++ {
		cb, err := callback()
		if err != nil {
			return err
		}
		if err := processor.Process(ctx, cb); err != nil {
			return err
		}
	}
	var itemStatus, sourceStatus, transactionStatus, requestStatus, conversationStatus string
	var audits int
	if err := pool.QueryRow(ctx, `SELECT ri.status,s.processing_status,t.status,r.status,c.state,(SELECT count(*) FROM audit_log WHERE entity_id=ri.id AND action='RESOLVE_REVIEW') FROM review_item ri JOIN source_event s ON s.id=$2 JOIN transaction t ON t.id=$3 JOIN review_request r ON r.id=$4 JOIN review_conversation c ON c.review_request_id=r.id WHERE ri.id=$1`, item, bankSource, transaction, request).Scan(&itemStatus, &sourceStatus, &transactionStatus, &requestStatus, &conversationStatus, &audits); err != nil {
		return err
	}
	switch name {
	case "bank":
		if itemStatus != "RESOLVED" || sourceStatus != "IGNORED" || requestStatus != "RESOLVED" || conversationStatus != "RESOLVED" || audits != 1 || transactionStatus != "NEEDS_REVIEW" {
			return fmt.Errorf("item=%s source=%s request=%s conversation=%s audits=%d transaction=%s", itemStatus, sourceStatus, requestStatus, conversationStatus, audits, transactionStatus)
		}
	case "transaction":
		if itemStatus != "RESOLVED" || transactionStatus != "VOIDED" || conversationStatus != "RESOLVED" {
			return fmt.Errorf("item=%s transaction=%s conversation=%s", itemStatus, transactionStatus, conversationStatus)
		}
	default:
		if itemStatus != "OPEN" || sourceStatus != "NEEDS_REVIEW" || requestStatus != "OPEN" || transactionStatus != "NEEDS_REVIEW" || audits != 0 {
			return fmt.Errorf("invalid callback mutated item=%s source=%s request=%s transaction=%s audits=%d", itemStatus, sourceStatus, requestStatus, transactionStatus, audits)
		}
	}
	return nil
}

func tg1CandidateCase() error {
	return tg1Recover(func() error {
		ctx := context.Background()
		f, transaction, _, request := tg1SeedAttributionE("UNCLASSIFIED", "TRANSFER_CLASSIFICATION", false)
		defer f.pool.Close()
		var account string
		tg1Must(f.pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Synthetic asset','ASSET','GOLD','OTHER') RETURNING id`, f.householdID).Scan(&account))
		p := NewProcessor(f.pool, nil)
		tg1Must(p.BindReviewMessage(ctx, request, f.chatID, 99, ""))
		tap, err := json.Marshal(tg1CallbackUpdate(f.chatID, 99, "review:asset"))
		tg1Must(err)
		src := tg1SeedSourceE(ctx, f, "asset-step", tap)
		tg1Must(p.Process(ctx, src))
		tg1TypedReplyE(ctx, f, p, request, "Synthetic asset", true)
		var status, kind, relationship string
		var missingDate bool
		tg1Must(f.pool.QueryRow(ctx, `SELECT t.status,t.type,ri.decision->'knownFacts'->>'relationship_choice',ri.decision->'missingFacts' ? 'transaction_at' FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1`, transaction).Scan(&status, &kind, &relationship, &missingDate))
		if status != "NEEDS_REVIEW" || kind != "TRANSFER" || relationship != "ASSET_PURCHASE" || !missingDate {
			return fmt.Errorf("typed partial: status=%s type=%s relationship=%s missingDate=%v", status, kind, relationship, missingDate)
		}
		f.update.Message.Text = "2026-10-03"
		f.update.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{99}
		raw, err := json.Marshal(f.update)
		tg1Must(err)
		source := tg1SeedSourceE(ctx, f, "typed-asset-date", raw)
		_, err = f.pool.Exec(ctx, `UPDATE source_event SET source_type='TELEGRAM_TEXT' WHERE id=$1`, source)
		tg1Must(err)
		p = NewProcessor(f.pool, &tg1TypedGateway{})
		tg1Must(p.ProcessAgent(ctx, source))
		var selected string
		tg1Must(f.pool.QueryRow(ctx, `SELECT status,related_wealth_account_id::text FROM transaction WHERE id=$1`, transaction).Scan(&status, &selected))
		if status != "CONFIRMED" || selected != account {
			return fmt.Errorf("typed completion: status=%s accountMatches=%v", status, selected == account)
		}
		return nil
	})
}

type tg1TypedGateway struct{ calls int }

func (g *tg1TypedGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("a typed review reply must use the conversational agent")
}
func (g *tg1TypedGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	return gateway.AgentResponse{Text: "Sudah dicatat."}, nil
}

func tg1CallbackUpdate(chatID, messageID int64, data string) telegramUpdate {
	update := telegramUpdate{}
	update.Message.Chat.ID = chatID
	update.Message.From.ID = chatID
	update.Message.MessageID = messageID
	update.CallbackQuery = &telegramCallbackQuery{ID: "cb", Data: data}
	update.CallbackQuery.From.ID = chatID
	update.CallbackQuery.Message.Chat.ID = chatID
	update.CallbackQuery.Message.MessageID = messageID
	return update
}

func tg1TypedReplyE(ctx context.Context, f tg1Fixture, p *Processor, reviewID, text string, reply bool) {
	tg1Must(p.BindReviewMessage(ctx, reviewID, f.chatID, 99, ""))
	f.update.Message.Text = text
	if reply {
		f.update.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{99}
	}
	raw, err := json.Marshal(f.update)
	tg1Must(err)
	_, err = f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, f.sourceID, string(raw))
	tg1Must(err)
	tg1Must(p.ProcessAgent(ctx, f.sourceID))
}

func tg1SeedAttributionE(kind, reason string, dateKnown bool) (tg1Fixture, string, string, string) {
	ctx := context.Background()
	f := tg1FixtureMust("audit-attribution")
	var transaction, proposal, request string
	tg1Must(f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,$2,'NEEDS_REVIEW',100,'2026-10-01T00:00:00+07:00') RETURNING id`, f.householdID, kind).Scan(&transaction))
	tg1Must(f.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,$3,100,'2026-10-01T00:00:00+07:00',.9,'NEEDS_REVIEW',jsonb_build_object('date_known',$4::boolean)) RETURNING id`, f.householdID, f.sourceID, kind, dateKnown).Scan(&proposal))
	_, err := f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::uuid))`, transaction, f.sourceID, proposal)
	tg1Must(err)
	decision, _ := reviewdec.Preset(reason, "transaction", transaction)
	tx, err := f.pool.Begin(ctx)
	tg1Must(err)
	tg1Must(EnqueueReviewRequest(ctx, tx, transaction, reason, f.chatID, 0, "Synthetic review", decision))
	tg1Must(tx.Commit(ctx))
	tg1Must(f.pool.QueryRow(ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, transaction).Scan(&request))
	tg1Must(NewProcessor(f.pool, nil).BindReviewMessage(ctx, request, f.chatID, 99, ""))
	return f, transaction, proposal, request
}

func tg1DBDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "tg1-db-cases", MaxSteps: 10, Hosts: []string{"app"}},
		NewState: func() any { return &tg1State{} },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			var ch []tearhost.Choice
			for i := 0; i < 5; i++ {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "analytics", "idx": i}, 1))
			}
			for i, n := range []string{"bank", "bank_foreign_tap", "transaction", "wrong_message", "unauthorized_actor", "inactive_member", "cross_household", "disallowed_action"} {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "ignore", "idx": 100 + i, "case": n}, 1))
			}
			ch = append(ch, tearhost.Exact(map[string]any{"op": "candidate"}, 1))
			ch = append(ch, tearhost.Exact(map[string]any{"op": "chunk", "idx": 0}, 8))
			ch = append(ch, tearhost.Exact(map[string]any{"op": "chunk", "idx": 1}, 8))
			ch = append(ch, tearhost.Exact(map[string]any{"op": "chunk", "idx": 2}, 8))
			return ch, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op struct {
				Op   string `json:"op"`
				Idx  int    `json:"idx"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			runOne := func(o struct {
				Op   string `json:"op"`
				Idx  int    `json:"idx"`
				Case string `json:"case"`
			}) error {
				switch o.Op {
				case "analytics":
					return tg1AnalyticsCase(o.Idx)
				case "ignore":
					pool, err := tg1MustPool()
					if err != nil {
						return err
					}
					defer pool.Close()
					return tg1IgnoreCase(o.Case, pool)
				case "candidate":
					return tg1CandidateCase()
				}
				return fmt.Errorf("unknown db op %q", o.Op)
			}
			if op.Op == "chunk" {
				type dbOp = struct {
					Op   string `json:"op"`
					Idx  int    `json:"idx"`
					Case string `json:"case"`
				}
				var batch []dbOp
				switch op.Idx {
				case 0:
					batch = []dbOp{{Op: "analytics", Idx: 0}, {Op: "analytics", Idx: 1}}
				case 1:
					batch = []dbOp{{Op: "analytics", Idx: 3}, {Op: "candidate"}}
				default:
					pool, err := tg1MustPool()
					if err != nil {
						return nil, err
					}
					defer pool.Close()
					for _, n := range []string{"bank", "transaction"} {
						if err := tg1IgnoreCase(n, pool); err != nil {
							return nil, err
						}
					}
					b, _ := json.Marshal(map[string]any{"op": "chunk", "idx": 2})
					return b, nil
				}
				for _, o := range batch {
					if err := runOne(o); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "chunk", "idx": op.Idx})
				return b, nil
			}
			if err := runOne(op); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": op.Op, "idx": op.Idx, "case": op.Case})
			return b, nil
		},
	}
}

func init() { RegisterTear(tg1DBDef()) }

var _ = testing.T{}
