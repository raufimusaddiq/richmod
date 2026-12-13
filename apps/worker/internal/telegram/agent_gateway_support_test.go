package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type ir04AgentGateway struct {
	calls     int
	category  string
	dateRef   string
	localTime string
	amount    string
	merchant  string
}

func (g *ir04AgentGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, errors.New("complex path must use the conversational agent")
}

func (g *ir04AgentGateway) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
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
		encoded, _ := json.Marshal(args)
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
