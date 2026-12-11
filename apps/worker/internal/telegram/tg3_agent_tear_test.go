package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tg3PrdGateway struct{}

func (tg3PrdGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, nil
}

func (tg3PrdGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	for _, tool := range request.Tools {
		if tool.Name == "record_transaction" {
			args := json.RawMessage(`{"type":"EXPENSE","amount_idr":"5000","merchant":"Gorengan","category_slug":"food-drink","description":"jajan gorengan","note":null,"date_reference":"TODAY","date_provenance":"USER_STATED","explicit_date":null,"local_time":null,"ambiguous":false,"confidence":0.99,"category_confidence":0.99}`)
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "prd-expense", Name: "record_transaction", Arguments: args}}}, nil
		}
	}
	return gateway.AgentResponse{Text: "Recorded."}, nil
}

type tg3IR04Gateway struct {
	calls     int
	category  string
	dateRef   string
	localTime string
	amount    string
	merchant  string
}

func (g *tg3IR04Gateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, errors.New("complex path must use the conversational agent")
}

func (g *tg3IR04Gateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.calls++
	for _, tool := range request.Tools {
		if tool.Name != "record_transaction" {
			continue
		}
		args := map[string]any{
			"type": "EXPENSE", "amount_idr": g.amount, "merchant": g.merchant,
			"category_slug": g.category, "description": g.merchant, "note": nil,
			"date_reference": g.dateRef, "date_provenance": "USER_STATED", "explicit_date": nil, "local_time": g.localTime,
			"ambiguous": false, "confidence": 0.91, "category_confidence": 0.91,
		}
		encoded, merr := json.Marshal(args)
		if merr != nil {
			return gateway.AgentResponse{}, merr
		}
		return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "ir04-record", Name: "record_transaction", Arguments: encoded}}}, nil
	}
	return gateway.AgentResponse{}, errors.New("record_transaction was not exposed")
}

func tg3AgentSetup(f *tg3Fixture, label string) (srcID string, upd telegramUpdate, state *agentState, err error) {
	srcID, err = tg3Row(f.ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("tg3-%s-%d", label, f.stamp), []byte(fmt.Sprintf("tg3-%s-%d", label, f.stamp)))
	if err != nil {
		return "", upd, nil, err
	}
	upd.Message.MessageID = 1
	upd.Message.From.ID = f.chatA
	upd.Message.Chat.ID = f.chatA
	state = &agentState{SourceEventID: srcID, HouseholdID: f.householdID, Update: upd, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}
	return srcID, upd, state, nil
}

func tg3AcceptanceCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	switch name {
	case "catalog-fresh-household":
		tools, scope := applyAgentWorkflowToolPolicy(agentFinanceTools(nil, false, false), telegramUpdate{}, nil)
		if scope != agentWorkflowGeneral {
			return fmt.Errorf("scope=%s, want general agent workflow", scope)
		}
		for _, n := range []string{"record_transaction", "record_transfer", "search_transactions", "propose_transaction_correction"} {
			if !agentToolAvailable(tools, n) {
				return fmt.Errorf("ordinary turn omitted agent tool %s", n)
			}
		}
		for _, n := range []string{"ask_clarification", "finance_help", "finance_out_of_scope", "confirm_pending_action", "cancel_pending_action", "pending_batch_decision", "propose_asset_purchase"} {
			if agentToolAvailable(tools, n) {
				return fmt.Errorf("ordinary turn exposed terminal tool %s", n)
			}
		}
		synthetic := []gateway.ToolDefinition{
			{Name: "record_transaction"}, {Name: "confirm_pending_action"}, {Name: "cancel_pending_action"},
			{Name: "pending_batch_decision"}, {Name: "propose_asset_purchase"}, {Name: "search_transactions"},
		}
		filtered, fscope := applyAgentWorkflowToolPolicy(synthetic, telegramUpdate{}, nil)
		if fscope != agentWorkflowGeneral {
			return fmt.Errorf("synthetic scope=%s", fscope)
		}
		for _, n := range []string{"confirm_pending_action", "cancel_pending_action", "pending_batch_decision", "propose_asset_purchase"} {
			if agentToolAvailable(filtered, n) {
				return fmt.Errorf("general scope exposed workflow-bound tool %s", n)
			}
		}
		if !agentToolAvailable(filtered, "record_transaction") || !agentToolAvailable(filtered, "search_transactions") {
			return fmt.Errorf("general scope dropped ordinary tools: %+v", filtered)
		}
		return nil
	case "t1-simple-expense":
		var catID string
		if err := f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-drink') RETURNING id`, f.householdID).Scan(&catID); err != nil {
			return err
		}
		srcID, _, _, err := tg3AgentSetup(f, "t1")
		if err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,jsonb_build_object('message',jsonb_build_object('message_id',1,'text','jajan gorengan 5k','from',jsonb_build_object('id',$2::bigint),'chat',jsonb_build_object('id',$2::bigint))))`, srcID, f.chatA); err != nil {
			return err
		}
		p := NewProcessor(f.pool, tg3PrdGateway{})
		p.now = func() time.Time { return time.Date(2026, 9, 24, 12, 0, 0, 0, jakartaLocation()) }
		if err := p.ProcessAgent(ctx, srcID); err != nil {
			return err
		}
		var status, gotCat, srcSt, desc string
		var reviews int
		if err := f.pool.QueryRow(ctx, `SELECT t.status,t.category_id::text,s.processing_status,COALESCE(t.description,''),(SELECT count(*) FROM review_request WHERE transaction_id=t.id) FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id JOIN source_event s ON s.id=e.source_event_id WHERE t.household_id=$1 AND t.amount=5000 AND t.type='EXPENSE'`, f.householdID).Scan(&status, &gotCat, &srcSt, &desc, &reviews); err != nil {
			return err
		}
		if status != "CONFIRMED" || gotCat != catID || srcSt != "PROCESSED" || reviews != 0 || desc == "" {
			return fmt.Errorf("status=%s category=%s source=%s reviews=%d description=%q", status, gotCat, srcSt, reviews, desc)
		}
		return nil
	case "complex-clear":
		return tg3IR04Run(f, "food-drink", "CONFIRMED", nil)
	case "category-residual":
		return tg3IR04Run(f, "", "NEEDS_REVIEW", []string{"category"})
	case "t2-new-expense-keeps-review":
		var catID string
		if err := f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-drink') RETURNING id`, f.householdID).Scan(&catID); err != nil {
			return err
		}
		srcID, upd, _, err := tg3AgentSetup(f, "t2")
		if err != nil {
			return err
		}
		reviewID, oldTx, err := tg3CreateReview(f, srcID, upd, "70000", 101)
		if err != nil {
			return err
		}
		upd.Message.Text = "jajan gorengan 5k"
		payload, err := json.Marshal(upd)
		if err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, srcID, payload); err != nil {
			return err
		}
		processor := NewProcessor(f.pool, tg3PrdGateway{})
		processor.now = func() time.Time { return time.Date(2026, 9, 24, 12, 0, 0, 0, jakartaLocation()) }
		if err := processor.ProcessAgent(ctx, srcID); err != nil {
			return err
		}
		if err := tg3ChooseInteraction(f, processor, upd, answerOrNewQuestion, callbackInteractionNew); err != nil {
			return err
		}
		if err := processor.ProcessAgent(ctx, srcID); err != nil {
			return err
		}
		var confirmed, newNeeds, oldNeeds, itemOpen, reqOpen int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE type='EXPENSE' AND status='CONFIRMED' AND amount=5000),count(*) FILTER(WHERE type='EXPENSE' AND status='NEEDS_REVIEW' AND amount=5000),count(*) FILTER(WHERE id=$2 AND status='NEEDS_REVIEW') FROM transaction WHERE household_id=$1`, f.householdID, oldTx).Scan(&confirmed, &newNeeds, &oldNeeds); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM review_item i JOIN review_request r ON r.review_item_id=i.id WHERE r.id=$1 AND i.status='OPEN'`, reviewID).Scan(&itemOpen); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM review_request WHERE id=$1 AND status='OPEN'`, reviewID).Scan(&reqOpen); err != nil {
			return err
		}
		if confirmed != 1 || newNeeds != 0 || oldNeeds != 1 || itemOpen != 1 || reqOpen != 1 {
			return fmt.Errorf("confirmed_new=%d new_needs=%d existing_needs=%d review_item_open=%d request_open=%d", confirmed, newNeeds, oldNeeds, itemOpen, reqOpen)
		}
		return nil
	case "t3-exact-reply":
		var catID string
		if err := f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-drink') RETURNING id`, f.householdID).Scan(&catID); err != nil {
			return err
		}
		srcID, upd, _, err := tg3AgentSetup(f, "t3")
		if err != nil {
			return err
		}
		firstReview, firstTx, err := tg3CreateReview(f, srcID, upd, "70000", 101)
		if err != nil {
			return err
		}
		_, secondTx, err := tg3CreateReview(f, srcID, upd, "90000", 202)
		if err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{missingFacts}','["category"]'::jsonb) WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, firstReview); err != nil {
			return err
		}
		upd.Message.Text = "makanan"
		upd.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{MessageID: 101}
		payload, err := json.Marshal(upd)
		if err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, srcID, payload); err != nil {
			return err
		}
		model := &scriptedPicker{script: []string{"food-drink"}}
		processor := NewProcessor(f.pool, model)
		if err := processor.ProcessAgent(ctx, srcID); err != nil {
			return err
		}
		if model.agentCalls != 0 {
			return fmt.Errorf("assistant ran for typed answer to a card: %d model calls", model.agentCalls)
		}
		var firstSt, secondSt, gotCat, reviewSt string
		if err := f.pool.QueryRow(ctx, `SELECT status,category_id::text FROM transaction WHERE id=$1`, firstTx).Scan(&firstSt, &gotCat); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, secondTx).Scan(&secondSt); err != nil {
			return err
		}
		if err := f.pool.QueryRow(ctx, `SELECT i.status FROM review_item i JOIN review_request r ON r.review_item_id=i.id WHERE r.id=$1`, firstReview).Scan(&reviewSt); err != nil {
			return err
		}
		if firstSt != "CONFIRMED" || gotCat != catID || secondSt != "NEEDS_REVIEW" || reviewSt != "RESOLVED" {
			return fmt.Errorf("first=%s/%s second=%s review=%s", firstSt, gotCat, secondSt, reviewSt)
		}
		return nil
	}
	return fmt.Errorf("unknown acceptance case %q", name)
}

func tg3CreateReview(f *tg3Fixture, srcID string, upd telegramUpdate, amount string, messageID int64) (string, string, error) {
	ctx := f.ctx
	var txID, itemID, reviewID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',$2,'IDR',now(),'binding test',$3) RETURNING id`, f.householdID, amount, f.userA).Scan(&txID); err != nil {
		return "", "", err
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.householdID, txID).Scan(&itemID); err != nil {
		return "", "", err
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, f.householdID, itemID, txID, f.chatA).Scan(&reviewID); err != nil {
		return "", "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reviewID); err != nil {
		return "", "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reviewID, f.chatA, messageID); err != nil {
		return "", "", err
	}
	return reviewID, txID, nil
}

func tg3ChooseInteraction(f *tg3Fixture, p *Processor, upd telegramUpdate, question, data string) error {
	ctx := f.ctx
	var jobID string
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2 ORDER BY created_at DESC LIMIT 1`, f.chatA, question).Scan(&jobID); err != nil {
		return err
	}
	questionID := f.stamp%100000 + 30000
	if _, err := f.pool.Exec(ctx, `INSERT INTO telegram_outbound_delivery(job_id,household_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4)`, jobID, f.householdID, f.chatA, questionID); err != nil {
		return err
	}
	cb := callbackUpdate(f.chatA, questionID, data)
	raw, err := json.Marshal(cb)
	if err != nil {
		return err
	}
	cid, err := tg3Row(ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("tg3-choice-%d", time.Now().UnixNano()), raw)
	if err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, cid, string(raw)); err != nil {
		return err
	}
	return p.Process(ctx, cid)
}

func tg3IR04Run(f *tg3Fixture, categorySlug, wantStatus string, wantResidual []string) error {
	ctx := f.ctx
	srcID, upd, _, err := tg3AgentSetup(f, "ir04")
	if err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Food & Drink','food-drink')`, f.householdID); err != nil {
		return err
	}
	upd.Message.MessageID = 77
	upd.Message.Text = "I paid 25k for lunch today"
	payload, err := json.Marshal(upd)
	if err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, srcID, payload); err != nil {
		return err
	}
	agent := &tg3IR04Gateway{amount: "25000", merchant: "Warung", category: categorySlug, dateRef: "TODAY", localTime: "12:30"}
	p := NewProcessor(f.pool, agent)
	p.now = func() time.Time { return time.Date(2026, 9, 24, 12, 0, 0, 0, jakartaLocation()) }
	if err := p.ProcessAgent(ctx, srcID); err != nil {
		return err
	}
	if agent.calls != 1 {
		return fmt.Errorf("call budget: generative=%d (want 1)", agent.calls)
	}
	var status, gotCat, srcSt, reviewType string
	var residual []string
	if err := f.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,''),s.processing_status,COALESCE((SELECT r.review_type FROM review_request r WHERE r.transaction_id=t.id),'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id JOIN transaction_evidence e ON e.transaction_id=t.id JOIN source_event s ON s.id=e.source_event_id WHERE e.source_event_id=$1`, srcID).Scan(&status, &gotCat, &srcSt, &reviewType); err != nil {
		return err
	}
	if err := f.pool.QueryRow(ctx, `SELECT COALESCE(ARRAY(SELECT jsonb_array_elements_text(CASE WHEN jsonb_typeof(metadata_json->'residual_dimensions')='array' THEN metadata_json->'residual_dimensions' ELSE '[]'::jsonb END)),'{}') FROM transaction_proposal WHERE source_event_id=$1`, srcID).Scan(&residual); err != nil {
		return err
	}
	wantCat, wantSrc, wantRev := "food-drink", "PROCESSED", ""
	if wantStatus == "NEEDS_REVIEW" {
		wantCat, wantSrc, wantRev = "", "NEEDS_REVIEW", "AMBIGUOUS_CATEGORY"
	}
	if status != wantStatus || gotCat != wantCat || srcSt != wantSrc || reviewType != wantRev {
		return fmt.Errorf("canonical transaction: status=%s category=%q source=%s review=%q; want %s/%q/%s/%q", status, gotCat, srcSt, reviewType, wantStatus, wantCat, wantSrc, wantRev)
	}
	if !tg3EqStrSlice(residual, wantResidual) {
		return fmt.Errorf("residual dimensions=%v want %v", residual, wantResidual)
	}
	return nil
}

func tg3DecisionCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	enqueue := func(txID, reviewType string) error {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if err := EnqueueReviewRequest(ctx, tx, txID, reviewType, f.chatA, 0, "message"); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	readDecision := func(txID string) (struct {
		ReasonCode      string         `json:"reasonCode"`
		KnownFacts      map[string]any `json:"knownFacts"`
		MissingFacts    []string       `json:"missingFacts"`
		InteractionMode string         `json:"interactionMode"`
		AllowedActions  []string       `json:"allowedActions"`
	}, error) {
		var raw string
		var d struct {
			ReasonCode      string         `json:"reasonCode"`
			KnownFacts      map[string]any `json:"knownFacts"`
			MissingFacts    []string       `json:"missingFacts"`
			InteractionMode string         `json:"interactionMode"`
			AllowedActions  []string       `json:"allowedActions"`
		}
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(decision::text,'') FROM review_item WHERE transaction_id=$1`, txID).Scan(&raw); err != nil {
			return d, err
		}
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			return d, fmt.Errorf("stored decision must be valid JSON: %v (%s)", err, raw)
		}
		return d, nil
	}
	newTx := func() (string, error) {
		return tg3Row(ctx, f.pool, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',54000,now()) RETURNING id`, f.householdID)
	}
	switch name {
	case "category-decision":
		txID, err := newTx()
		if err != nil {
			return err
		}
		if err := enqueue(txID, "AMBIGUOUS_CATEGORY"); err != nil {
			return err
		}
		d, err := readDecision(txID)
		if err != nil {
			return err
		}
		if d.ReasonCode != "AMBIGUOUS_CATEGORY" {
			return fmt.Errorf("reason code=%q", d.ReasonCode)
		}
		if d.InteractionMode != "SINGLE_FIELD" {
			return fmt.Errorf("category is single missing field, mode=%q", d.InteractionMode)
		}
		if d.KnownFacts["amount_idr"] != "54000" {
			return fmt.Errorf("known amount must travel with review: %v", d.KnownFacts)
		}
		if len(d.MissingFacts) != 1 || d.MissingFacts[0] != "category" {
			return fmt.Errorf("category review must ask only for category: %v", d.MissingFacts)
		}
		if d.InteractionMode == "" || len(d.AllowedActions) == 0 {
			return fmt.Errorf("decision must name mode and allowed actions: %+v", d)
		}
		if len(d.AllowedActions) != 2 || d.AllowedActions[0] != "CONFIRM_REVIEW" || d.AllowedActions[1] != "IGNORE" {
			return fmt.Errorf("category review actions=%v want shared accept/ignore contract", d.AllowedActions)
		}
		dupTx, err := newTx()
		if err != nil {
			return err
		}
		if err := enqueue(dupTx, "POSSIBLE_DUPLICATE"); err != nil {
			return err
		}
		d2, err := readDecision(dupTx)
		if err != nil {
			return err
		}
		if d2.ReasonCode != "POSSIBLE_DUPLICATE" || len(d2.MissingFacts) != 1 || d2.MissingFacts[0] != "duplicate_relationship" || d2.InteractionMode != "BOUNDED_CHOICE" {
			return fmt.Errorf("duplicate review contract incomplete: %+v", d2)
		}
		want := []string{"MERGE_EXISTING", "CONFIRM_REVIEW", "IGNORE"}
		if len(d2.AllowedActions) != len(want) {
			return fmt.Errorf("duplicate review actions=%v", d2.AllowedActions)
		}
		for i, a := range want {
			if d2.AllowedActions[i] != a {
				return fmt.Errorf("duplicate review actions=%v want=%v", d2.AllowedActions, want)
			}
		}
		return nil
	case "singlefield-decision":
		txID, err := newTx()
		if err != nil {
			return err
		}
		if err := enqueue(txID, "UNKNOWN_PURPOSE"); err != nil {
			return err
		}
		d, err := readDecision(txID)
		if err != nil {
			return err
		}
		if d.ReasonCode != "UNKNOWN_PURPOSE" || len(d.MissingFacts) != 1 || d.MissingFacts[0] != "transaction_semantics" || d.InteractionMode != "SINGLE_FIELD" {
			return fmt.Errorf("single-field decision=%+v", d)
		}
		if len(d.AllowedActions) != 2 || d.AllowedActions[0] != "CONFIRM_REVIEW" || d.AllowedActions[1] != "IGNORE" {
			return fmt.Errorf("single-field actions=%v", d.AllowedActions)
		}
		return nil
	}
	return fmt.Errorf("unknown decision case %q", name)
}

func tg3PendingCase(f *tg3Fixture, name string) error {
	if name == "batch-edit-rotates" {
		return tg3PendingBatchEdit(f)
	}
	parts := strings.SplitN(name, "/", 2)
	if len(parts) != 2 {
		return fmt.Errorf("unknown pending case %q", name)
	}
	kind, choice := parts[0], parts[1]
	ctx := f.ctx
	p := NewProcessor(f.pool, nil)
	_, upd, state, err := tg3AgentSetup(f, fmt.Sprintf("pending-%s-%s-%d", kind, choice, time.Now().UnixNano()))
	if err != nil {
		return err
	}
	stage := func(label string) (agentToolResult, error) {
		var result agentToolResult
		var err error
		st := &agentState{SourceEventID: state.SourceEventID, HouseholdID: f.householdID, Update: upd, Now: time.Now().In(jakartaLocation()), ModelPhases: 1}
		if kind == "action" {
			if _, err = f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,'IDR',now(),$2,now())`, f.householdID, label); err != nil {
				return result, err
			}
			result, _, err = p.agentStageCorrection(ctx, st, gateway.ToolCall{}, map[string]any{"search_text": label, "description": "corrected-" + label, "period": "TODAY"})
		} else {
			result, _, err = p.agentStageBatch(ctx, st, gateway.ToolCall{}, map[string]any{"items": []any{map[string]any{
				"type": "INCOME", "amount_idr": "1000", "description": label,
				"date_reference": "TODAY", "date_provenance": "USER_STATED", "confidence": 1.0,
			}}})
		}
		if err != nil {
			return result, err
		}
		if result.Status != "PENDING_CONFIRMATION" || result.confirmationToken == "" {
			return result, fmt.Errorf("staging did not return revision: %+v", result)
		}
		return result, nil
	}
	a, err := stage("synthetic-a")
	if err != nil {
		return err
	}
	table := "telegram_pending_" + kind
	rowA, err := tg3Row(ctx, f.pool, `SELECT id FROM `+table+` WHERE household_id=$1 AND status='PENDING'`, f.householdID)
	if err != nil {
		return err
	}
	b, err := stage("synthetic-b")
	if err != nil {
		return err
	}
	rowB, err := tg3Row(ctx, f.pool, `SELECT id FROM `+table+` WHERE household_id=$1 AND status='PENDING'`, f.householdID)
	if err != nil {
		return err
	}
	if rowA != rowB || a.confirmationToken == b.confirmationToken {
		return fmt.Errorf("UPSERT must rotate revision even when row ID unchanged")
	}
	prefix := "pending:" + kind + ":"
	for _, stale := range []string{prefix + "yes:" + a.confirmationToken, prefix + "no:" + a.confirmationToken, prefix + "yes", prefix + "no"} {
		handled, err := p.processPendingConfirmCallback(ctx, state.SourceEventID, f.householdID, upd, stale)
		if err != nil {
			return err
		}
		if !handled {
			return fmt.Errorf("stale callback escaped deterministic handler")
		}
	}
	status, err := tg3Row(ctx, f.pool, `SELECT status FROM `+table+` WHERE id=$1`, rowB)
	if err != nil {
		return err
	}
	changed, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM audit_log WHERE household_id=$1`, f.householdID)
	if err != nil {
		return err
	}
	if status != "PENDING" || changed != 0 {
		return fmt.Errorf("stale callback changed current work: status=%s audits=%d", status, changed)
	}
	for _, invalid := range []string{"household", "user", "chat", "expired"} {
		hh, u := f.householdID, upd
		switch invalid {
		case "household":
			hh = "00000000-0000-0000-0000-000000000000"
		case "user":
			u.Message.From.ID++
		case "chat":
			u.Message.Chat.ID++
		case "expired":
			if _, err := f.pool.Exec(ctx, `UPDATE `+table+` SET expires_at=now()-interval '1 second' WHERE id=$1`, rowB); err != nil {
				return err
			}
		}
		var handled bool
		var err error
		if kind == "action" {
			handled, err = p.processPendingEdit(ctx, hh, u, state.SourceEventID, true, b.confirmationToken)
		} else {
			handled, err = p.processPendingBatch(ctx, hh, u, state.SourceEventID, true, b.confirmationToken)
		}
		if err != nil {
			return err
		}
		if handled {
			return fmt.Errorf("%s token was authorized", invalid)
		}
	}
	if _, err := f.pool.Exec(ctx, `UPDATE `+table+` SET expires_at=now()+interval '5 minutes' WHERE id=$1`, rowB); err != nil {
		return err
	}
	for i := 0; i < 2; i++ {
		if _, err := p.processPendingConfirmCallback(ctx, state.SourceEventID, f.householdID, upd, prefix+choice+":"+b.confirmationToken); err != nil {
			return err
		}
	}
	status, err = tg3Row(ctx, f.pool, `SELECT status FROM `+table+` WHERE id=$1`, rowB)
	if err != nil {
		return err
	}
	want := "CANCELLED"
	if choice == "yes" {
		want = "CONFIRMED"
	}
	if status != want {
		return fmt.Errorf("current revision status=%s want=%s", status, want)
	}
	var total, correctedA, postedB, audits int
	if err := f.pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE description='corrected-synthetic-a'),count(*) FILTER(WHERE description IN ('corrected-synthetic-b','synthetic-b')) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&total, &correctedA, &postedB); err != nil {
		return err
	}
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1`, f.householdID).Scan(&audits); err != nil {
		return err
	}
	wantTotal, wantAudits := 0, 0
	if kind == "action" {
		wantTotal = 2
	}
	if choice == "yes" {
		wantAudits = 1
		if kind == "batch" {
			wantTotal = 1
		}
	}
	if total != wantTotal || correctedA != 0 || audits != wantAudits || (choice == "yes" && postedB != 1) {
		return fmt.Errorf("wrong target or replay: total=%d correctedA=%d postedB=%d audits=%d", total, correctedA, postedB, audits)
	}
	return nil
}

func tg3PendingBatchEdit(f *tg3Fixture) error {
	ctx := f.ctx
	p := NewProcessor(f.pool, nil)
	_, upd, state, err := tg3AgentSetup(f, "batch-edit")
	if err != nil {
		return err
	}
	staged, _, err := p.agentStageBatch(ctx, state, gateway.ToolCall{}, map[string]any{"items": []any{map[string]any{
		"type": "INCOME", "amount_idr": "1000", "description": "synthetic-original",
		"date_reference": "TODAY", "date_provenance": "USER_STATED", "confidence": 1.0,
	}}})
	if err != nil {
		return err
	}
	description := "synthetic-patched"
	edited, _, err := p.agentFinalizePendingBatch(ctx, state, gateway.ToolCall{}, false, &pendingBatchPatch{Index: 0, Description: &description})
	if err != nil {
		return err
	}
	if edited.Status != "UPDATED" || edited.confirmationToken == "" || edited.confirmationToken == staged.confirmationToken || agentPendingMarkup([]agentToolResult{edited}) == nil {
		return fmt.Errorf("batch edit must rotate and render new revision")
	}
	for _, confirm := range []bool{true, false} {
		handled, err := p.processPendingBatch(ctx, f.householdID, upd, state.SourceEventID, confirm, staged.confirmationToken)
		if err != nil {
			return err
		}
		if handled {
			return fmt.Errorf("pre-edit button authorized edited facts")
		}
	}
	handled, err := p.processPendingBatch(ctx, f.householdID, upd, state.SourceEventID, true, edited.confirmationToken)
	if err != nil {
		return err
	}
	if !handled {
		return fmt.Errorf("new revision did not authorize its batch")
	}
	var total int
	var got string
	if err := f.pool.QueryRow(ctx, `SELECT count(*),min(description) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&total, &got); err != nil {
		return err
	}
	if total != 1 || got != description {
		return fmt.Errorf("posted batch total=%d description=%s", total, got)
	}
	return nil
}

func init() {
	tearTests = append(tearTests, tg3DBDef("tg3-acceptance", []string{
		"catalog-fresh-household", "t1-simple-expense", "complex-clear", "category-residual", "t2-new-expense-keeps-review", "t3-exact-reply",
	}, tg3AcceptanceCase))
	tearTests = append(tearTests, tg3DBDef("tg3-review-decision", []string{
		"category-decision", "singlefield-decision",
	}, tg3DecisionCase))
	tearTests = append(tearTests, tg3DBDef("tg3-pending-revision", []string{
		"action/yes", "action/no", "batch/yes", "batch/no", "batch-edit-rotates",
	}, tg3PendingCase))
}
