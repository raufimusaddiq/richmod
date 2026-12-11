package telegram

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tg4DBAction struct {
	Op   string `json:"op"`
	Case string `json:"case"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

type tg4DBState struct {
	Last string `json:"last"`
}

func tg4DBNewState() any { return &tg4DBState{} }

func tg4DBDef(id string, cases []string, run func(*tg4PoolApp, string) error) tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, MaxSteps: 2, Hosts: []string{"app"}},
		NewState: tg4DBNewState,
		Open: func(ctx tearhost.Ctx) (any, error) {
			return tg4OpenPoolCtx(ctx)
		},
		Close: func(app any) error {
			a := app.(*tg4PoolApp)
			if a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+8)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			for from := 0; from < len(cases); from += 2 {
				to := from + 2
				if to > len(cases) {
					to = len(cases)
				}
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "from": from, "to": to}, 2))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tg4DBAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*tg4PoolApp)
			st := w.State.(*tg4DBState)
			if a.Op == "chunk" {
				for _, c := range cases[a.From:a.To] {
					if err := run(app, c); err != nil {
						return nil, err
					}
				}
				st.Last = "chunk"
				b, _ := json.Marshal(map[string]any{"ok": true, "from": a.From, "to": a.To})
				return b, nil
			}
			if err := run(app, a.Case); err != nil {
				return nil, err
			}
			st.Last = a.Case
			b, _ := json.Marshal(map[string]any{"case": a.Case})
			return b, nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func tg4NewEnvOn(poolApp *tg4PoolApp) (*tg4Env, error) {
	return tg4NewEnv(poolApp.ctx, tg4TrialFor(poolApp, "tg4-loop"))
}

func tg4LoopCase(app *tg4PoolApp, c string) error {
	ctx := app.ctx
	switch c {
	case "TestRecordTurnIsOneModelCallWithADeterministicDetailedReply":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan & Minum"); err != nil {
			return err
		}
		model := &tg4Capturing{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", kopiRecordArgs)}}}}
		sourceID, err := e.runTurn(NewProcessor(e.pool, model), "kopi kenangan 26.500 jam 15.00", 0)
		if err != nil {
			return err
		}
		if err := tg4Fail("one_call", len(model.requests), 1); err != nil {
			return err
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		for _, want := range []string{"✅", "Kopi Kenangan", "Rp26.500", "Makan & Minum", "15:00"} {
			if err := tg4Contains("reply_"+want, reply, want); err != nil {
				return err
			}
		}
		n, err := e.count(`SELECT count(*) FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='ASSISTANT' AND message_text=$2`, sourceID, reply)
		if err != nil {
			return err
		}
		if err := tg4Fail("assistant_stored_once", n, 1); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM transaction t JOIN merchant m ON m.id=t.merchant_id WHERE t.household_id=$1 AND m.normalized_name='Kopi Kenangan'`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("merchant_resolved", n, 1)
	case "TestNeedsReviewReplyPointsAtTheCardBelow":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		args := strings.Replace(kopiRecordArgs, `"category_slug":"makan"`, `"category_slug":null`, 1)
		model := &tg4Capturing{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", args)}}}}
		if _, err := e.runTurn(NewProcessor(e.pool, model), "kopi kenangan 26.500", 0); err != nil {
			return err
		}
		var reply string
		if err := e.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Kucatat dulu%'`, e.chatID).Scan(&reply); err != nil {
			return err
		}
		if err := tg4NotContains("no_inbox", reply, "Kotak Tinjauan"); err != nil {
			return err
		}
		if err := tg4Contains("points_below", reply, "kartu di bawah"); err != nil {
			return err
		}
		return tg4NotContains("no_check", reply, "✅")
	case "TestMemoryKeepsFailuresAndSkipsBookkeepingRows":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		p := NewProcessor(e.pool, nil)
		state := *e.state
		if err := p.finishAgentFailure(ctx, &state, "Aku belum bisa memproses permintaan ini.", "UNSAFE_TOOL_CALL"); err != nil {
			return err
		}
		for i := 0; i < 8; i++ {
			if err := p.persistTurn(ctx, e.householdID, "", e.update, "TOOL", "Agent transaction references.", "agent_transaction_refs", map[string]any{"transaction_refs": []string{"x"}}); err != nil {
				return err
			}
		}
		for i := 0; i < 4; i++ {
			if err := p.persistTurn(ctx, e.householdID, "", e.update, "USER", fmt.Sprintf("pertanyaan %d", i), "", nil); err != nil {
				return err
			}
			if err := p.persistTurn(ctx, e.householdID, "", e.update, "TOOL", "", "query_spending", map[string]any{"net_expense_idr": "1000"}); err != nil {
				return err
			}
			if err := p.persistTurn(ctx, e.householdID, "", e.update, "ASSISTANT", fmt.Sprintf("jawaban %d", i), "", nil); err != nil {
				return err
			}
		}
		turns, err := p.recentConversation(ctx, e.householdID, e.chatID, "00000000-0000-4000-8000-000000000001")
		if err != nil {
			return err
		}
		whole, failures := 0, 0
		for _, turn := range turns {
			if turn.Tool == "agent_transaction_refs" {
				return tearhost.Assert("bookkeeping_leaked", "agent_transaction_refs in memory")
			}
			if turn.Role == "USER" && !turn.Compacted {
				whole++
			}
			if turn.Failure == "UNSAFE_TOOL_CALL" {
				failures++
			}
		}
		if err := tg4Fail("whole_exchanges", whole, verbatimExchanges); err != nil {
			return err
		}
		return tg4Fail("failures_kept", failures, 1)
	case "TestGatewayOutageDefersTheMessageAndRecoversNormally":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan & Minum"); err != nil {
			return err
		}
		down := &tg4Capturing{err: &gateway.UnavailableError{Err: errors.New("dial tcp: connection refused")}}
		sourceID, err := e.runTurn(NewProcessor(e.pool, down), "kopi kenangan 26.500", 0)
		if !IsGatewayDeferral(err) || !IsGatewayUnavailable(err) {
			return tearhost.Assert("outage_defers", fmt.Sprint(err))
		}
		if perm := TextFailurePolicy(err, 5); !IsGatewayDeferral(perm) {
			return tearhost.Assert("deferral_never_terminal", fmt.Sprint(perm))
		}
		if err := NewProcessor(e.pool, down).ProcessAgent(ctx, sourceID); !IsGatewayDeferral(err) {
			return tearhost.Assert("second_attempt_defers", fmt.Sprint(err))
		}
		n, err := e.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, e.householdID)
		if err != nil {
			return err
		}
		if err := tg4Fail("outage_no_tx", n, 0); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2`, e.chatID, gatewayDeferredMessage)
		if err != nil {
			return err
		}
		if err := tg4Fail("notice_once", n, 1); err != nil {
			return err
		}
		status, err := e.scan1(`SELECT processing_status FROM source_event WHERE id=$1`, sourceID)
		if err != nil {
			return err
		}
		if err := tg4Fail("stays_received", status, "RECEIVED"); err != nil {
			return err
		}
		up := &tg4Capturing{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", kopiRecordArgs)}}}}
		if err := NewProcessor(e.pool, up).ProcessAgent(ctx, sourceID); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND counterparty_name='Kopi Kenangan' AND status='CONFIRMED'`, e.householdID)
		if err != nil {
			return err
		}
		if err := tg4Fail("recovered_recorded", n, 1); err != nil {
			return err
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Contains("recovered_reply", reply, "Tersimpan: Kopi Kenangan"); err != nil {
			return err
		}
		turns, err := NewProcessor(e.pool, nil).recentConversation(ctx, e.householdID, e.chatID, "00000000-0000-4000-8000-000000000002")
		if err != nil {
			return err
		}
		for _, turn := range turns {
			if turn.Tool == gatewayDeferredTool {
				return tearhost.Assert("deferral_bookkeeping", "deferral tool in memory")
			}
		}
		return nil
	case "TestGatewayOutageGivesUpAfterADay":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		down := &tg4Capturing{err: &gateway.StatusError{StatusCode: 503}}
		p := NewProcessor(e.pool, down)
		sourceID, err := e.runTurn(p, "kopi 25rb", 0)
		if !IsGatewayDeferral(err) {
			return tearhost.Assert("first_defers", fmt.Sprint(err))
		}
		if _, err := e.pool.Exec(ctx, `UPDATE source_event SET received_at=now()-interval '25 hours' WHERE id=$1`, sourceID); err != nil {
			return err
		}
		err = p.ProcessAgent(ctx, sourceID)
		var perm interface{ Permanent() bool }
		if IsGatewayDeferral(err) || !errors.As(TextFailurePolicy(err, 1), &perm) || !perm.Permanent() {
			return tearhost.Assert("giveup_terminal", fmt.Sprint(err))
		}
		if err := p.HandleTerminalTextFailure(ctx, sourceID, err); err != nil {
			return err
		}
		status, err := e.scan1(`SELECT processing_status FROM source_event WHERE id=$1`, sourceID)
		if err != nil {
			return err
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Fail("giveup_status", status, "FAILED"); err != nil {
			return err
		}
		if err := tg4Fail("giveup_reply", reply, terminalTextUnavailableMessage); err != nil {
			return err
		}
		return tg4Contains("giveup_kirim_ulang", reply, "kirim ulang")
	case "TestGatewayOutageWithABoundCardCreatesNothing":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan"); err != nil {
			return err
		}
		reviewID, transactionID, err := tg4CreateReview(e, "36500", 611)
		if err != nil {
			return err
		}
		down := &tg4Capturing{err: &gateway.UnavailableError{Err: errors.New("connection refused")}}
		for _, replyTo := range []int64{0, 611} {
			if _, err := e.runTurn(NewProcessor(e.pool, down), "makan", replyTo); !IsGatewayDeferral(err) {
				return tearhost.Assert(fmt.Sprintf("bound_defers_%d", replyTo), fmt.Sprint(err))
			}
		}
		var reviewStatus, txStatus string
		if err := e.pool.QueryRow(ctx, `SELECT r.status,t.status FROM review_request r JOIN transaction t ON t.id=r.transaction_id WHERE r.id=$1 AND t.id=$2`, reviewID, transactionID).Scan(&reviewStatus, &txStatus); err != nil {
			return err
		}
		if err := tg4Fail("bound_review_open", reviewStatus, "OPEN"); err != nil {
			return err
		}
		if err := tg4Fail("bound_tx_needs", txStatus, "NEEDS_REVIEW"); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("bound_tx_count", n, 1)
	case "TestUnservablePeriodsAreRecoverableReadResults":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		p := NewProcessor(e.pool, nil)
		cases := []struct {
			args   map[string]any
			status string
		}{
			{map[string]any{"period": "CURRENT_CYCLE"}, "CYCLE_UNAVAILABLE"},
			{map[string]any{"period": "CUSTOM", "from_date": "2020-01-01", "to_date": "2026-01-01"}, "RANGE_OUT_OF_BOUNDS"},
			{map[string]any{"period": "CUSTOM", "from_date": "kemarin", "to_date": "2026-01-01"}, "INVALID_RANGE"},
		}
		for i, tc := range cases {
			result, err := p.executeAgentRead(ctx, e.state, gateway.ToolCall{Name: "query_spending"}, tc.args, "fixture")
			if err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("period_status_%d", i), result.Status, tc.status); err != nil {
				return err
			}
			if err := tg4True(fmt.Sprintf("period_next_%d", i), result.Facts["next_step"] != nil); err != nil {
				return err
			}
		}
		return nil
	case "TestValidateCreateCoversDateAndTimeRules":
		base := createArgs{Type: "EXPENSE", Amount: "1000"}
		ok := base
		ok.LocalTime = strPtr("15.00")
		if err := validateCreate(ok); err != nil {
			return tearhost.Assert("valid_1500", err.Error())
		}
		bad := []struct {
			name   string
			mutate func(*createArgs)
		}{
			{"bad local time", func(a *createArgs) { a.LocalTime = strPtr("jam tiga") }},
			{"missing provenance", func(a *createArgs) { a.DateReference = "TODAY" }},
			{"explicit without day", func(a *createArgs) { a.DateReference, a.DateProvenance = "EXPLICIT", strPtr("USER_STATED") }},
			{"bad explicit date", func(a *createArgs) {
				a.DateReference, a.DateProvenance, a.ExplicitDate = "EXPLICIT", strPtr("USER_STATED"), strPtr("3 Okt")
			}},
		}
		for _, b := range bad {
			args := base
			b.mutate(&args)
			if err := validateCreate(args); err == nil {
				return tearhost.Assert("validate_"+b.name, "accepted")
			}
		}
		return nil
	case "TestCorrectionsChangeAmountOnlyForSelfEnteredTransactions":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		var selfTx, bankTx, bankSource string
		if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now(),'Warung Ibu',$2,now()) RETURNING id`, e.householdID, e.userID).Scan(&selfTx); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_TEXT')`, selfTx, e.sourceID); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',90000,'IDR',now(),'Toko Bank',$2,now()) RETURNING id`, e.householdID, e.userID).Scan(&bankTx); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, e.householdID, fmt.Sprintf("tg4-bank-%d", time.Now().UnixNano()), []byte("bank")).Scan(&bankSource); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'BANK_EMAIL')`, bankTx, bankSource); err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		refused, _, err := p.agentStageCorrection(ctx, e.state, gateway.ToolCall{}, map[string]any{"search_text": "Toko Bank", "period": "TODAY", "amount_idr": "95000"})
		if err != nil {
			return err
		}
		if err := tg4Fail("bank_refused", refused.Status, "SOURCE_EVIDENCE_FIXES_AMOUNT"); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM telegram_pending_action WHERE transaction_id=$1`, bankTx)
		if err != nil {
			return err
		}
		if err := tg4Fail("bank_no_pending", n, 0); err != nil {
			return err
		}
		staged, _, err := p.agentStageCorrection(ctx, e.state, gateway.ToolCall{}, map[string]any{"search_text": "Warung Ibu", "period": "TODAY", "amount_idr": "27000", "merchant": "Warung Bu Siti"})
		if err != nil {
			return err
		}
		if err := tg4Fail("self_staged", staged.Status, "PENDING_CONFIRMATION"); err != nil {
			return err
		}
		if err := tg4True("self_token", staged.confirmationToken != ""); err != nil {
			return err
		}
		var minutes float64
		if err := e.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at-now())/60 FROM telegram_pending_action WHERE transaction_id=$1 AND status='PENDING'`, selfTx).Scan(&minutes); err != nil {
			return err
		}
		if minutes < 29 || minutes > 31 {
			return tearhost.Assert("pending_30min", fmt.Sprint(minutes))
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Contains("corr_reply_amount", reply, "nominal → Rp27.000"); err != nil {
			return err
		}
		if err := tg4Contains("corr_reply_merchant", reply, "merchant → Warung Bu Siti"); err != nil {
			return err
		}
		handled, err := p.processPendingEdit(ctx, e.householdID, e.update, e.sourceID, true, staged.confirmationToken)
		if err != nil {
			return err
		}
		var amount, merchant string
		if err := e.pool.QueryRow(ctx, `SELECT amount::text,counterparty_name FROM transaction WHERE id=$1`, selfTx).Scan(&amount, &merchant); err != nil {
			return err
		}
		if err := tg4Fail("corr_handled", handled, true); err != nil {
			return err
		}
		if err := tg4Fail("corr_amount", amount, "27000"); err != nil {
			return err
		}
		if err := tg4Fail("corr_merchant", merchant, "Warung Bu Siti"); err != nil {
			return err
		}
		var before, after string
		if err := e.pool.QueryRow(ctx, `SELECT before_json->>'amount',after_json->>'amount' FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, selfTx).Scan(&before, &after); err != nil {
			return err
		}
		if err := tg4Fail("audit_before", before, "25000"); err != nil {
			return err
		}
		if err := tg4Fail("audit_after", after, "27000"); err != nil {
			return err
		}
		var categoryID, categoryTx string
		if err := e.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Sementara','sementara-correct') RETURNING id`, e.householdID).Scan(&categoryID); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,'IDR',now(),'Toko Kategori',$2,now()) RETURNING id`, e.householdID, e.userID).Scan(&categoryTx); err != nil {
			return err
		}
		staleCategory, _, err := p.agentStageCorrection(ctx, e.state, gateway.ToolCall{}, map[string]any{"search_text": "Toko Kategori", "period": "TODAY", "category_slug": "sementara-correct"})
		if err != nil {
			return err
		}
		if err := tg4Fail("stale_staged", staleCategory.Status, "PENDING_CONFIRMATION"); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `UPDATE category SET active=false WHERE id=$1`, categoryID); err != nil {
			return err
		}
		repliesBefore, err := e.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, e.chatID)
		if err != nil {
			return err
		}
		if _, err := p.processPendingEdit(ctx, e.householdID, e.update, e.sourceID, true, staleCategory.confirmationToken); err != nil {
			return err
		}
		var pendingStatus string
		var storedCategory *string
		if err := e.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_action WHERE transaction_id=$1`, categoryTx).Scan(&pendingStatus); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, categoryTx).Scan(&storedCategory); err != nil {
			return err
		}
		if err := tg4Fail("stale_cancelled", pendingStatus, "CANCELLED"); err != nil {
			return err
		}
		if err := tg4Fail("stale_cat_nil", storedCategory == nil, true); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, e.chatID)
		if err != nil {
			return err
		}
		if err := tg4Fail("stale_reply", n, repliesBefore+1); err != nil {
			return err
		}
		var refundTx string
		if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'REFUND','CONFIRMED',10000,'IDR',now(),'Toko Retur',$2,now()) RETURNING id`, e.householdID, e.userID).Scan(&refundTx); err != nil {
			return err
		}
		refund, _, err := p.agentStageCorrection(ctx, e.state, gateway.ToolCall{}, map[string]any{"search_text": "Toko Retur", "period": "TODAY", "description": "Retur barang"})
		if err != nil {
			return err
		}
		if err := tg4Fail("refund_staged", refund.Status, "PENDING_CONFIRMATION"); err != nil {
			return err
		}
		if _, err := p.processPendingEdit(ctx, e.householdID, e.update, e.sourceID, true, refund.confirmationToken); err != nil {
			return err
		}
		var description string
		if err := e.pool.QueryRow(ctx, `SELECT COALESCE(description,'') FROM transaction WHERE id=$1`, refundTx).Scan(&description); err != nil {
			return err
		}
		return tg4Fail("refund_desc", description, "Retur barang")
	case "TestPendingBatchDoesNotSwallowAnUnrelatedQuestion":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.pool.Exec(ctx, `INSERT INTO telegram_pending_batch(household_id,telegram_user_id,telegram_chat_id,source_event_id,items_json,status) VALUES($1,$2,$2,$3,'[{"Type":"EXPENSE","Amount":"1000","Merchant":"A","CategorySlug":"","Description":"","Note":"","TransactionAt":"2026-11-01T10:00:00+07:00"}]'::jsonb,'PENDING')`, e.householdID, e.chatID, e.sourceID); err != nil {
			return err
		}
		model := &tg4Capturing{script: []gateway.AgentResponse{{Text: "Pengeluaran bulan ini Rp0."}}}
		if _, err := e.runTurn(NewProcessor(e.pool, model), "berapa pengeluaran bulan ini?", 0); err != nil {
			return err
		}
		tools := model.toolNames(0)
		if err := tg4Fail("batch_has_decision", tools["pending_batch_decision"], true); err != nil {
			return err
		}
		if err := tg4Fail("batch_has_record", tools["record_transaction"], true); err != nil {
			return err
		}
		if err := tg4Fail("batch_no_confirm", tools["confirm_pending_batch"], false); err != nil {
			return err
		}
		if err := tg4Fail("batch_no_update", tools["update_pending_batch"], false); err != nil {
			return err
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Fail("batch_reply", reply, "Pengeluaran bulan ini Rp0."); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND status='PENDING'`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("batch_untouched", n, 1)
	case "TestExplicitReplyToANonWorkflowMessageIsAnOrdinaryTurn":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		model := &tg4Capturing{}
		if _, err := e.runTurn(NewProcessor(e.pool, model), "kopi 20rb", 777); err != nil {
			return err
		}
		turn, err := model.turnContext(0)
		if err != nil {
			return err
		}
		if err := tg4Fail("general_scope", turn["workflow_scope"], string(agentWorkflowGeneral)); err != nil {
			return err
		}
		if err := tg4Fail("general_record", model.toolNames(0)["record_transaction"], true); err != nil {
			return err
		}
		reviewID, _, err := tg4CreateReview(e, "36500", 888)
		if err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, reviewID); err != nil {
			return err
		}
		model2 := &tg4Capturing{}
		if _, err := e.runTurn(NewProcessor(e.pool, model2), "makan", 888); err != nil {
			return err
		}
		if err := tg4Fail("closed_no_model", len(model2.requests), 0); err != nil {
			return err
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		return tg4Fail("closed_reply", reply, closedCardReply)
	case "TestTypedAnswersBindToCardsOnlyByDeterministicRules":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan"); err != nil {
			return err
		}
		first, firstTx, err := tg4CreateReview(e, "36500", 501)
		if err != nil {
			return err
		}
		model := &tg4Capturing{}
		if _, err := e.runTurn(NewProcessor(e.pool, model), "kopi 20rb", 0); err != nil {
			return err
		}
		if err := tg4Fail("amount_text_no_model", len(model.requests), 0); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2`, e.chatID, answerOrNewQuestion)
		if err != nil {
			return err
		}
		if err := tg4Fail("amount_ask", n, 1); err != nil {
			return err
		}
		modelB := &tg4Capturing{}
		if _, err := e.runTurn(NewProcessor(e.pool, modelB), "masukin ke makan aja", 0); err != nil {
			return err
		}
		if len(modelB.requests) == 0 {
			return tearhost.Assert("bound_model", "model never called")
		}
		turn, err := modelB.turnContext(0)
		if err != nil {
			return err
		}
		rawTurn, _ := json.Marshal(turn["open_review_cards"])
		if err := tg4Contains("bound_card_ref", string(rawTurn), `"card_ref":"k1"`); err != nil {
			return err
		}
		names := modelB.toolNames(0)
		if err := tg4Fail("bound_show_offered", names[toolShowReviewCard], true); err != nil {
			return err
		}
		if err := tg4Fail("bound_no_resolve", names["resolve_review"], false); err != nil {
			return err
		}
		second, _, err := tg4CreateReview(e, "70000", 502)
		if err != nil {
			return err
		}
		modelC := &tg4Capturing{}
		if _, err := e.runTurn(NewProcessor(e.pool, modelC), "makan", 0); err != nil {
			return err
		}
		if err := tg4Fail("ambiguous_no_model", len(modelC.requests), 0); err != nil {
			return err
		}
		var markup string
		if err := e.pool.QueryRow(ctx, `SELECT payload_json->'reply_markup'::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Untuk yang mana%' ORDER BY created_at DESC LIMIT 1`, e.chatID).Scan(&markup); err != nil {
			return err
		}
		var token string
		if err := e.pool.QueryRow(ctx, `SELECT o.token::text FROM telegram_pending_card_choice_option o JOIN telegram_pending_card_choice c ON c.id=o.choice_id WHERE c.household_id=$1 AND o.review_request_id=$2`, e.householdID, first).Scan(&token); err != nil {
			return err
		}
		if err := tg4Contains("pick_token", markup, callbackPendingCardPrefix+token); err != nil {
			return err
		}
		if err := tg4Contains("pick_amt1", markup, "Rp36.500"); err != nil {
			return err
		}
		if err := tg4Contains("pick_amt2", markup, "Rp70.000"); err != nil {
			return err
		}
		if err := tg4RequireCategoryStep(e, first); err != nil {
			return err
		}
		if err := tg4RequireCategoryStep(e, second); err != nil {
			return err
		}
		tap := e.update
		tap.Message.MessageID = 9999
		if _, err := NewProcessor(e.pool, nil).processCardChoiceCallback(ctx, e.sourceID, e.householdID, tap, callbackPendingCardPrefix+token); err != nil {
			return err
		}
		var status, slug string
		if err := e.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, firstTx).Scan(&status, &slug); err != nil {
			return err
		}
		if err := tg4Fail("picked_status", status, "CONFIRMED"); err != nil {
			return err
		}
		if err := tg4Fail("picked_slug", slug, "makan"); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM review_request WHERE id=$1 AND status='OPEN'`, second)
		if err != nil {
			return err
		}
		if err := tg4Fail("other_stays_open", n, 1); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `UPDATE review_request SET expires_at=now()-interval '1 minute' WHERE id=$1`, second); err != nil {
			return err
		}
		cards, err := NewProcessor(e.pool, nil).loadLiveReviewCards(ctx, e.householdID, e.chatID)
		if err != nil {
			return err
		}
		return tg4Fail("expired_not_counted", len(cards), 0)
	case "TestCardChoiceClaimIsAtomicWithItsApply":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan"); err != nil {
			return err
		}
		first, firstTx, err := tg4CreateReview(e, "36500", 601)
		if err != nil {
			return err
		}
		second, _, err := tg4CreateReview(e, "70000", 602)
		if err != nil {
			return err
		}
		if err := tg4RequireCategoryStep(e, first); err != nil {
			return err
		}
		if err := tg4RequireCategoryStep(e, second); err != nil {
			return err
		}
		if _, err := e.runTurn(NewProcessor(e.pool, &tg4Capturing{}), "makan", 0); err != nil {
			return err
		}
		var choice, token string
		if err := e.pool.QueryRow(ctx, `SELECT c.id::text,o.token::text FROM telegram_pending_card_choice_option o JOIN telegram_pending_card_choice c ON c.id=o.choice_id WHERE c.household_id=$1 AND o.review_request_id=$2`, e.householdID, first).Scan(&choice, &token); err != nil {
			return err
		}
		tap := e.update
		tap.Message.MessageID = 9999
		p := NewProcessor(e.pool, nil)
		p.cardChoiceFault = func() error { return errors.New("injected fault") }
		if _, err := p.processCardChoiceCallback(ctx, e.sourceID, e.householdID, tap, callbackPendingCardPrefix+token); err == nil {
			return tearhost.Assert("fault_returned", "no error")
		}
		n, err := e.count(`SELECT count(*) FROM telegram_pending_card_choice WHERE id=$1 AND status='PENDING'`, choice)
		if err != nil {
			return err
		}
		if err := tg4Fail("fault_still_pending", n, 1); err != nil {
			return err
		}
		var status, slug string
		if err := e.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, firstTx).Scan(&status, &slug); err != nil {
			return err
		}
		if err := tg4Fail("fault_not_applied_status", status, "NEEDS_REVIEW"); err != nil {
			return err
		}
		if err := tg4Fail("fault_not_applied_slug", slug, ""); err != nil {
			return err
		}
		p.cardChoiceFault = nil
		if _, err := p.processCardChoiceCallback(ctx, e.sourceID, e.householdID, tap, callbackPendingCardPrefix+token); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM telegram_pending_card_choice WHERE id=$1 AND status='RESOLVED'`, choice)
		if err != nil {
			return err
		}
		if err := tg4Fail("retry_resolved", n, 1); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `SELECT t.status,COALESCE(c.slug,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, firstTx).Scan(&status, &slug); err != nil {
			return err
		}
		if err := tg4Fail("retry_status", status, "CONFIRMED"); err != nil {
			return err
		}
		if err := tg4Fail("retry_slug", slug, "makan"); err != nil {
			return err
		}
		if _, err := p.processCardChoiceCallback(ctx, e.sourceID, e.householdID, tap, callbackPendingCardPrefix+token); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM telegram_pending_card_choice WHERE id=$1 AND status='RESOLVED'`, choice)
		if err != nil {
			return err
		}
		return tg4Fail("second_tap_no_reopen", n, 1)
	case "TestRetryOfACommittedTurnReSendsTheLostAnswerOnce":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan & Minum"); err != nil {
			return err
		}
		model := &tg4Capturing{script: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{recordCall("r1", kopiRecordArgs)}}}}
		p := NewProcessor(e.pool, model)
		sourceID, err := e.runTurn(p, "kopi kenangan 26.500", 0)
		if err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `DELETE FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Tersimpan%'`, e.chatID); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `DELETE FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='ASSISTANT'`, sourceID); err != nil {
			return err
		}
		for attempt := 0; attempt < 2; attempt++ {
			if err := p.ProcessAgent(ctx, sourceID); err != nil {
				return err
			}
		}
		if err := tg4Fail("recovery_no_model", len(model.requests), 1); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Tersimpan: Kopi Kenangan%'`, e.chatID)
		if err != nil {
			return err
		}
		return tg4Fail("resent_once", n, 1)
	case "TestBatchLaneFollowsTheSingleEntryRules":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := e.seedCategory("makan", "Makan"); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,'IDR',now()-interval '2 days','Bakso Pak Kumis',$2,now())`, e.householdID, e.userID); err != nil {
			return err
		}
		item := func(amount, merchant, category string) map[string]any {
			var slug any
			if category != "" {
				slug = category
			}
			return map[string]any{"type": "EXPENSE", "amount_idr": amount, "merchant": merchant, "category_slug": slug, "description": nil, "note": nil, "date_reference": "TODAY", "date_provenance": "USER_STATED", "explicit_date": nil, "local_time": "12:00", "ambiguous": false, "confidence": 1.0, "category_confidence": 1.0}
		}
		p := NewProcessor(e.pool, nil)
		staged, _, err := p.agentStageBatch(ctx, e.state, gateway.ToolCall{Name: "record_transaction_batch"}, map[string]any{"items": []any{item("20000", "Warteg", "makan"), item("15000", "Bakso Pak Kumis", "makan"), item("8000", "Fotokopi", "")}})
		if err != nil {
			return err
		}
		_ = staged
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Contains("batch_dup", reply, "Mirip yang sudah tercatat"); err != nil {
			return err
		}
		if err := tg4Contains("batch_nocat", reply, "kategori belum ada"); err != nil {
			return err
		}
		state := *e.state
		confirmed, _, err := p.agentFinalizePendingBatch(ctx, &state, gateway.ToolCall{Name: "pending_batch_decision"}, true, nil)
		if err != nil {
			return err
		}
		if err := tg4Fail("batch_recorded", confirmed.Mutation["recorded"], 2); err != nil {
			return err
		}
		if err := tg4Fail("batch_needs_review", confirmed.Mutation["needs_review"], 1); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM transaction t JOIN review_request r ON r.transaction_id=t.id WHERE t.household_id=$1 AND t.counterparty_name='Fotokopi' AND t.status='NEEDS_REVIEW'`, e.householdID)
		if err != nil {
			return err
		}
		if err := tg4Fail("batch_fotokopi_review", n, 1); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND counterparty_name='Warteg' AND merchant_id IS NOT NULL`, e.householdID)
		if err != nil {
			return err
		}
		if err := tg4Fail("batch_merchant_resolved", n, 1); err != nil {
			return err
		}
		reply, err = e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Contains("batch_reply2", reply, "2 transaksi tersimpan"); err != nil {
			return err
		}
		return tg4Contains("batch_reply3", reply, "1 lagi belum punya kategori")
	case "TestCycleResidualAuditStatementIsTyped":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SAVEPOINT old_statement`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id,after_json) VALUES($1,'TELEGRAM',$2,$3,'cycle_residual_case',$4,jsonb_build_object('residualIdr',$5,'agent_sprint',1))`, e.householdID, e.userID, "CYCLE_RESIDUAL_LEAVE_UNALLOCATED", e.sourceID, "125000")
		if err == nil || !strings.Contains(err.Error(), "42P18") {
			return tearhost.Assert("untyped_42p18", fmt.Sprint(err))
		}
		if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT old_statement`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, cycleResidualAuditSQL, e.householdID, e.userID, "CYCLE_RESIDUAL_LEAVE_UNALLOCATED", e.sourceID, "125000"); err != nil {
			return tearhost.Assert("typed_ok", err.Error())
		}
		return nil
	case "TestRepeatedReadsRunOnceAndTheLastPhaseAnswers":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		read := gateway.ToolCall{Name: "query_spending", Arguments: json.RawMessage(`{"period":"THIS_MONTH","from_date":null,"to_date":null}`)}
		model := &tg4Capturing{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
			if len(request.Tools) == 0 {
				return gateway.AgentResponse{Text: "Totalnya Rp0 sejauh ini."}
			}
			r := read
			r.CallID = fmt.Sprintf("read-%d", call)
			return gateway.AgentResponse{ResponseID: fmt.Sprintf("resp-%d", call), ToolCalls: []gateway.ToolCall{r}}
		}}
		sourceID, err := e.runTurn(NewProcessor(e.pool, model), "pengeluaran bulan ini berapa", 0)
		if err != nil {
			return err
		}
		if err := tg4Fail("phase_count", len(model.requests), defaultAgentLimits.MaxModelPhases); err != nil {
			return err
		}
		if err := tg4Fail("last_no_tools", len(model.requests[len(model.requests)-1].Tools), 0); err != nil {
			return err
		}
		reply, err := e.lastReply()
		if err != nil {
			return err
		}
		if err := tg4Fail("final_answer", reply, "Totalnya Rp0 sejauh ini."); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM telegram_conversation_turn WHERE source_event_id=$1 AND role='TOOL' AND tool_name='query_spending'`, sourceID)
		if err != nil {
			return err
		}
		return tg4Fail("read_once", n, 1)
	case "TestRecentTransactionsPreferTheMembersOwnEntries":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		var otherUser string
		if err := e.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Other','unused') RETURNING id`, fmt.Sprintf("tg4-other-%d@example.test", time.Now().UnixNano())).Scan(&otherUser); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,created_at,confirmed_at) VALUES ($1,'EXPENSE','CONFIRMED',1000,'IDR',now(),'mine',$2,now()-interval '5 minutes',now()), ($1,'EXPENSE','CONFIRMED',2000,'IDR',now(),'theirs',$3,now(),now())`, e.householdID, e.userID, otherUser); err != nil {
			return err
		}
		recent, err := NewProcessor(e.pool, nil).recentAgentTransactions(ctx, e.householdID, e.sourceID, e.update)
		if err != nil {
			return err
		}
		if err := tg4Fail("recent_len", len(recent), 2); err != nil {
			return err
		}
		if err := tg4Fail("recent_mine", recent[0]["entered_by_you"], true); err != nil {
			return err
		}
		return tg4Fail("recent_theirs", recent[1]["entered_by_you"], false)
	case "TestAmbiguousCorrectionMerchantDoesNotApply":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		var shortMerchant, longMerchant string
		if err := e.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'AMBIGUOUS SHORT') RETURNING id`, e.householdID).Scan(&shortMerchant); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'AMBIGUOUS LONG') RETURNING id`, e.householdID).Scan(&longMerchant); err != nil {
			return err
		}
		long := "1128 5635 31"
		if _, err := e.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'PAYEE DUP',$2),($1,$3,$4)`, e.householdID, shortMerchant, "PAYEE DUP BANK MANDIRI 1128 5635 31", longMerchant); err != nil {
			return err
		}
		var transactionID string
		if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now(),'Old Payee',$2,now()) RETURNING id`, e.householdID, e.userID).Scan(&transactionID); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_TEXT')`, transactionID, e.sourceID); err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		staged, _, err := p.agentStageCorrection(ctx, e.state, gateway.ToolCall{}, map[string]any{"search_text": "Old Payee", "period": "TODAY", "merchant": long})
		if err != nil {
			return err
		}
		if err := tg4Fail("ambig_staged", staged.Status, "PENDING_CONFIRMATION"); err != nil {
			return err
		}
		if err := tg4True("ambig_token", staged.confirmationToken != ""); err != nil {
			return err
		}
		var actionID string
		if err := e.pool.QueryRow(ctx, `SELECT id::text FROM telegram_pending_action WHERE transaction_id=$1 AND status='PENDING'`, transactionID).Scan(&actionID); err != nil {
			return err
		}
		tx, err := e.pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		outcome, err := applyPendingCorrectionTx(ctx, tx, e.householdID, actionID, e.chatID)
		if err != nil {
			return err
		}
		if err := tg4Fail("ambig_blocked", outcome.Blocked, "UNUSABLE_MERCHANT"); err != nil {
			return err
		}
		if err := tg4Fail("ambig_not_refused", outcome.Refused, false); err != nil {
			return err
		}
		if err := tg4Fail("ambig_not_voided", outcome.Voided, false); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		var merchantID *string
		var counterparty, pendingStatus string
		if err := e.pool.QueryRow(ctx, `SELECT merchant_id::text,counterparty_name FROM transaction WHERE id=$1`, transactionID).Scan(&merchantID, &counterparty); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `SELECT status FROM telegram_pending_action WHERE id=$1`, actionID).Scan(&pendingStatus); err != nil {
			return err
		}
		if err := tg4Fail("ambig_merchant_nil", merchantID == nil, true); err != nil {
			return err
		}
		if err := tg4Fail("ambig_counterparty", counterparty, "Old Payee"); err != nil {
			return err
		}
		if err := tg4Fail("ambig_pending", pendingStatus, "CANCELLED"); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transactionID)
		if err != nil {
			return err
		}
		return tg4Fail("ambig_no_audit", n, 0)
	case "TestProgressNoticeNamesWhatTheTurnIsDoing":
		a := progressNoticeFor(activityRecording)
		b := progressNoticeFor(activityAnalyzing)
		c2 := progressNoticeFor(activityThinking)
		if a == b {
			return tearhost.Assert("progress_rec_vs_analyze", "same notice")
		}
		if err := tg4NotContains("progress_rec_no_analisis", a, "analisis"); err != nil {
			return err
		}
		if err := tg4NotContains("progress_think_no_analisis", c2, "analisis"); err != nil {
			return err
		}
		for i, text := range []string{progressNoticeMessage, progressNoticeRecording, progressNoticeThinking} {
			if err := tg4Contains(fmt.Sprintf("progress_menyusul_%d", i), text, "menyusul"); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("unknown tg4 loop case %s", c)
}

func tg4BindingCase(app *tg4PoolApp, c string) error {
	ctx := app.ctx
	switch c {
	case "TestReplyToUploadBindsOnlyThatEvidence":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
		if err != nil {
			return err
		}
		b, err := tg4SeedEvidence(e, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
		if err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		for msgID, want := range map[int64]struct{ doc, amt string }{
			101: {a.documentID, "125000"},
			102: {b.documentID, "83000"},
		} {
			update := replyUpdate(e.update, msgID)
			got, found, err := p.resolveReplyEvidence(ctx, e.householdID, update)
			if err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("resolve_found_%d", msgID), found, true); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("resolve_doc_%d", msgID), string(got), want.doc); err != nil {
				return err
			}
			evidence, review, err := p.bindTurnEvidence(ctx, e.householdID, e.sourceID, update, nil, true)
			if err != nil {
				return err
			}
			if evidence == nil {
				return tearhost.Assert(fmt.Sprintf("bind_nil_%d", msgID), "no evidence")
			}
			if err := tg4Fail(fmt.Sprintf("bind_doc_%d", msgID), string(evidence.Document), string(canonicalDocumentID(want.doc))); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("bind_review_nil_%d", msgID), review == nil, true); err != nil {
				return err
			}
			observed, _ := evidence.Context["observed"].(map[string]any)
			if err := tg4Fail(fmt.Sprintf("bind_amt_%d", msgID), observed["amount_idr"], want.amt); err != nil {
				return err
			}
		}
		n, err := e.count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND action='EXACT_REPLY_BINDING'`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("telemetry_exact", n, 2)
	case "TestUnresolvedReplyNeverFallsBackToRecentEvidence":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := tg4SeedEvidence(e, "recent", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101}); err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		update := replyUpdate(e.update, 999)
		_, found, err := p.resolveReplyEvidence(ctx, e.householdID, update)
		if err != nil {
			return err
		}
		if err := tg4Fail("unresolved_found", found, false); err != nil {
			return err
		}
		evidence, review, err := p.bindTurnEvidence(ctx, e.householdID, e.sourceID, update, nil, true)
		if err != nil {
			return err
		}
		if err := tg4Fail("unresolved_evidence_nil", evidence == nil, true); err != nil {
			return err
		}
		if err := tg4Fail("unresolved_review_nil", review == nil, true); err != nil {
			return err
		}
		evidence2, _, err := p.bindTurnEvidence(ctx, e.householdID, e.sourceID, e.update, nil, false)
		if err != nil {
			return err
		}
		return tg4Fail("noreply_nil", evidence2 == nil, true)
	case "TestReplyBindingIsScopedToTheChat":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
		if err != nil {
			return err
		}
		b, err := tg4SeedEvidence(e, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 101})
		if err != nil {
			return err
		}
		otherChat := e.chatID + 11
		if _, err := e.pool.Exec(ctx, `UPDATE source_event SET telegram_chat_id=$2 WHERE id=$1`, b.sourceID, otherChat); err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		got, found, err := p.resolveReplyEvidence(ctx, e.householdID, replyUpdate(e.update, 101))
		if err != nil {
			return err
		}
		if err := tg4Fail("own_chat_found", found, true); err != nil {
			return err
		}
		if err := tg4Fail("own_chat_doc", string(got), a.documentID); err != nil {
			return err
		}
		member := e.update
		member.Message.Chat.ID = otherChat
		got, found, err = p.resolveReplyEvidence(ctx, e.householdID, replyUpdate(member, 101))
		if err != nil {
			return err
		}
		if err := tg4Fail("other_chat_found", found, true); err != nil {
			return err
		}
		if err := tg4Fail("other_chat_doc", string(got), b.documentID); err != nil {
			return err
		}
		stranger := e.update
		stranger.Message.Chat.ID = e.chatID + 99
		_, found, _ = p.resolveReplyEvidence(ctx, e.householdID, replyUpdate(stranger, 101))
		return tg4Fail("stranger_not_found", found, false)
	case "TestAlbumMemberReplyResolvesToTheAlbumDocument":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		first, err := tg4SeedEvidence(e, "first", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 201})
		if err != nil {
			return err
		}
		var secondSource string
		stamp := time.Now().UnixNano()
		if err := e.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id,telegram_media_group_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED',202,$4,'album-1') RETURNING id`, e.householdID, fmt.Sprintf("tg4-album-%d", stamp), []byte(fmt.Sprintf("tg4-album-%d", stamp)), e.chatID).Scan(&secondSource); err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) VALUES($1,$2,$3,1)`, first.documentID, secondSource, first.attachmentID); err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		for _, msgID := range []int64{201, 202} {
			got, found, err := p.resolveReplyEvidence(ctx, e.householdID, replyUpdate(e.update, msgID))
			if err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("album_found_%d", msgID), found, true); err != nil {
				return err
			}
			if err := tg4Fail(fmt.Sprintf("album_doc_%d", msgID), string(got), first.documentID); err != nil {
				return err
			}
		}
		return nil
	case "TestReplyToBoundNoticeResolvesItsDocumentAndStaysHouseholdScoped":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		other, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer other.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota"})
		if err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		if err := p.BindEvidenceMessage(ctx, e.chatID, 777, a.documentID); err != nil {
			return err
		}
		if err := p.BindEvidenceMessage(ctx, e.chatID, 777, a.documentID); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM telegram_message_binding WHERE telegram_chat_id=$1 AND telegram_message_id=777`, e.chatID)
		if err != nil {
			return err
		}
		if err := tg4Fail("binding_once", n, 1); err != nil {
			return err
		}
		got, found, err := p.resolveReplyEvidence(ctx, e.householdID, replyUpdate(e.update, 777))
		if err != nil {
			return err
		}
		if err := tg4Fail("notice_found", found, true); err != nil {
			return err
		}
		if err := tg4Fail("notice_doc", string(got), a.documentID); err != nil {
			return err
		}
		_, found, _ = p.resolveReplyEvidence(ctx, other.householdID, replyUpdate(e.update, 777))
		if err := tg4Fail("notice_cross_household", found, false); err != nil {
			return err
		}
		if err := p.BindEvidenceMessage(ctx, 0, 5, a.documentID); err != nil {
			return err
		}
		if err := p.BindEvidenceMessage(ctx, e.chatID, 0, a.documentID); err != nil {
			return err
		}
		if err := p.BindEvidenceMessage(ctx, e.chatID, 778, "00000000-0000-0000-0000-00000000dead"); err != nil {
			return err
		}
		n, err = e.count(`SELECT count(*) FROM telegram_message_binding WHERE household_id=$1`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("binding_still_one", n, 1)
	case "TestReplyToUploadBindsItsOpenReceiptReview":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
		if err != nil {
			return err
		}
		if _, _, err := tg4CreateReview(e, "70000", 401); err != nil {
			return err
		}
		reviewID, err := tg4LinkReceiptReview(e, a, 301)
		if err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		evidence, review, err := p.bindTurnEvidence(ctx, e.householdID, e.sourceID, replyUpdate(e.update, 101), nil, true)
		if err != nil {
			return err
		}
		if evidence == nil || review == nil {
			return tearhost.Assert("both_bound", "missing evidence or review")
		}
		if err := tg4Fail("bound_review_id", review.ReviewRequestID, reviewID); err != nil {
			return err
		}
		workflow, _ := evidence.Context["workflow"].(map[string]any)
		if workflow == nil {
			return tearhost.Assert("workflow_present", "no workflow")
		}
		if err := tg4Fail("workflow_open", workflow["review_open"], true); err != nil {
			return err
		}
		return tg4Fail("linked_tx", evidence.HasLinkedTransaction, true)
	case "TestReplyToReviewCardKeepsItsBindingAndAttachesEvidence":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
		if err != nil {
			return err
		}
		reviewID, err := tg4LinkReceiptReview(e, a, 301)
		if err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		update := replyUpdate(e.update, 301)
		binding, err := p.exactAgentReviewBinding(ctx, e.householdID, e.chatID, 301)
		if err != nil {
			return err
		}
		evidence, review, err := p.bindTurnEvidence(ctx, e.householdID, e.sourceID, update, binding, true)
		if err != nil {
			return err
		}
		if review == nil {
			return tearhost.Assert("card_review", "nil review")
		}
		if err := tg4Fail("card_review_id", review.ReviewRequestID, reviewID); err != nil {
			return err
		}
		if evidence == nil {
			return tearhost.Assert("card_evidence", "nil evidence")
		}
		return tg4Fail("card_doc", string(evidence.Document), string(canonicalDocumentID(a.documentID)))
	case "TestUniqueActiveReviewGainsEvidenceContextOnly":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
		if err != nil {
			return err
		}
		if _, err := tg4LinkReceiptReview(e, a, 301); err != nil {
			return err
		}
		p := NewProcessor(e.pool, nil)
		binding, err := p.exactAgentReviewBinding(ctx, e.householdID, e.chatID, 301)
		if err != nil {
			return err
		}
		if binding == nil {
			return tearhost.Assert("binding_present", "nil")
		}
		evidence, review, err := p.bindTurnEvidence(ctx, e.householdID, e.sourceID, e.update, binding, false)
		if err != nil {
			return err
		}
		if evidence == nil {
			return tearhost.Assert("active_evidence", "nil")
		}
		if err := tg4Fail("active_review_same", review == binding, true); err != nil {
			return err
		}
		n, err := e.count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND action='ACTIVE_REVIEW_BINDING'`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("active_telemetry", n, 1)
	case "TestEvidenceToolPolicyAddsOnlyTheLinkedTransactionCorrection":
		general := NativeFinanceTools(nil, false, false)
		unbound := replyUpdate(telegramUpdate{}, 5)
		filtered, scope := applyAgentWorkflowToolPolicy(general, unbound, nil)
		if err := tg4Fail("policy_setup_scope", string(scope), string(agentWorkflowExplicitUnbound)); err != nil {
			return err
		}
		sideEffects := func(name string) bool {
			class, known := agentToolClassFor(name)
			return known && class != agentToolRead
		}
		for _, tool := range filtered {
			if sideEffects(tool.Name) {
				return tearhost.Assert("unbound_mutation_"+tool.Name, "exposed")
			}
		}
		linked := &agentEvidenceBinding{HasLinkedTransaction: true}
		tools, scope2 := applyEvidenceToolPolicy(general, filtered, scope, linked)
		if err := tg4Fail("policy_exact_scope", string(scope2), string(agentWorkflowExactEvidence)); err != nil {
			return err
		}
		var mutations []string
		for _, tool := range tools {
			if sideEffects(tool.Name) {
				mutations = append(mutations, tool.Name)
			}
		}
		if err := tg4Fail("policy_mut_count", len(mutations), 2); err != nil {
			return err
		}
		okSet := (mutations[0] == "propose_transaction_correction" && mutations[1] == "dispute_evidence_link") || (mutations[1] == "propose_transaction_correction" && mutations[0] == "dispute_evidence_link")
		if err := tg4Fail("policy_mut_set", okSet, true); err != nil {
			return err
		}
		unlinked, scope3 := applyEvidenceToolPolicy(general, filtered, agentWorkflowExplicitUnbound, &agentEvidenceBinding{})
		if err := tg4Fail("policy_unlinked_scope", string(scope3), string(agentWorkflowEvidenceReadOnly)); err != nil {
			return err
		}
		for _, tool := range unlinked {
			if sideEffects(tool.Name) {
				return tearhost.Assert("unlinked_mutation_"+tool.Name, "exposed")
			}
		}
		readOnlyGeneral := readOnlyAgentTools(general)
		degraded, scope4 := applyEvidenceToolPolicy(readOnlyGeneral, filtered, agentWorkflowExplicitUnbound, linked)
		if err := tg4Fail("policy_degraded_scope", string(scope4), string(agentWorkflowEvidenceReadOnly)); err != nil {
			return err
		}
		for _, tool := range degraded {
			if sideEffects(tool.Name) {
				return tearhost.Assert("degraded_mutation_"+tool.Name, "exposed")
			}
		}
		same, s5 := applyEvidenceToolPolicy(general, filtered, agentWorkflowExactReview, linked)
		if err := tg4Fail("policy_exact_unchanged_scope", string(s5), string(agentWorkflowExactReview)); err != nil {
			return err
		}
		if err := tg4Fail("policy_exact_unchanged_len", len(same), len(filtered)); err != nil {
			return err
		}
		same2, s6 := applyEvidenceToolPolicy(general, filtered, agentWorkflowExplicitUnbound, nil)
		if err := tg4Fail("policy_noev_scope", string(s6), string(agentWorkflowExplicitUnbound)); err != nil {
			return err
		}
		return tg4Fail("policy_noev_len", len(same2), len(filtered))
	case "TestMessageBindingRejectsDanglingAndCrossHouseholdDocuments":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		other, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer other.close()
		mine, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota"})
		if err != nil {
			return err
		}
		theirs, err := tg4SeedEvidence(other, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan"})
		if err != nil {
			return err
		}
		insert := func(household string, chat, message int64, document string) error {
			_, err := e.pool.Exec(ctx, `INSERT INTO telegram_message_binding(household_id,telegram_chat_id,telegram_message_id,entity_type,entity_id) VALUES($1,$2,$3,'DOCUMENT',$4::uuid)`, household, chat, message, document)
			return err
		}
		if err := insert(e.householdID, e.chatID, 1, mine.documentID); err != nil {
			return tearhost.Assert("valid_binding", err.Error())
		}
		if err := insert(e.householdID, e.chatID, 2, "00000000-0000-0000-0000-00000000dead"); err == nil {
			return tearhost.Assert("dangling_accepted", "accepted")
		}
		if err := insert(e.householdID, e.chatID, 3, theirs.documentID); err == nil {
			return tearhost.Assert("cross_household_accepted", "accepted")
		}
		n, err := e.count(`SELECT count(*) FROM telegram_message_binding WHERE telegram_chat_id=$1`, e.chatID)
		if err != nil {
			return err
		}
		return tg4Fail("binding_rows", n, 1)
	}
	return fmt.Errorf("unknown tg4 binding case %s", c)
}

func tg4ContCase(app *tg4PoolApp, c string) error {
	return tg4ContRun(app, c)
}

func tg4CandidatesCase(app *tg4PoolApp, c string) error {
	ctx := app.ctx
	switch c {
	case "TestReplyToADuplicateScreenshotShowsItsCardAndNeverMerges":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		s, err := tg4SeedDuplicate(e, "a", 101, 301)
		if err != nil {
			return err
		}
		model := &tg4Capturing{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
			if call == 0 {
				return gateway.AgentResponse{ResponseID: "show", ToolCalls: []gateway.ToolCall{{CallID: "show", Name: toolShowReviewCard, Arguments: json.RawMessage(`{"card_ref":"k1","step":null}`)}}}
			}
			return gateway.AgentResponse{Text: "Kartunya sudah kukirim, tinggal diketuk."}
		}}
		p := NewProcessor(e.pool, model)
		if _, err := e.runTurn(p, "struk ini buat transaksi yang tadi", 101); err != nil {
			return err
		}
		names := model.toolNames(0)
		if err := tg4Fail("dup_show_offered", names[toolShowReviewCard], true); err != nil {
			return err
		}
		if err := tg4Fail("dup_no_resolve", names["resolve_review"], false); err != nil {
			return err
		}
		turn, err := model.turnContext(0)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(turn)
		for name, id := range map[string]string{"existing": s.existingID, "new": s.newID, "review": s.reviewID, "document": s.evidence.documentID} {
			if strings.Contains(string(raw), id) {
				return tearhost.Assert("leak_"+name, string(raw))
			}
		}
		if strings.Contains(string(raw), "candidate_ref") || strings.Contains(string(raw), `"candidates"`) || strings.Contains(string(raw), "allowed_actions") {
			return tearhost.Assert("leak_candidates", string(raw))
		}
		var shown int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'assistant_shown'='true' AND payload_json->>'review_request_id'=$1`, s.reviewID).Scan(&shown); err != nil {
			return err
		}
		if err := tg4Fail("dup_shown_once", shown, 1); err != nil {
			return err
		}
		return tg4WantNothingMerged(e, s)
	case "TestAssistantCannotMergeADuplicateEvenWhenItTries":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		s, err := tg4SeedDuplicate(e, "a", 101, 301)
		if err != nil {
			return err
		}
		model := &tg4Capturing{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
			if call == 0 {
				return tg4MergeCall(request)
			}
			return gateway.AgentResponse{Text: "Tidak bisa digabung dari sini."}
		}}
		p := NewProcessor(e.pool, model)
		_, _ = e.runTurn(p, "gabungkan struk ini", 101)
		return tg4WantNothingMerged(e, s)
	}
	return fmt.Errorf("unknown tg4 candidates case %s", c)
}

type tg4Duplicate struct {
	evidence   tg4EvidenceSeed
	newID      string
	existingID string
	reviewID   string
}

func tg4SeedDuplicate(e *tg4Env, label string, uploadMessage, cardMessage int64) (tg4Duplicate, error) {
	var s tg4Duplicate
	ev, err := tg4SeedEvidence(e, label, evidenceSeedOptions{amount: "57500", merchant: "Indomaret", messageID: uploadMessage})
	if err != nil {
		return s, err
	}
	s.evidence = ev
	ctx := e.ctx
	if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',57500,'IDR',now(),'Indomaret',$2) RETURNING id`, e.householdID, e.userID).Scan(&s.newID); err != nil {
		return s, err
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,'IDR',now()-interval '2 hours','Indomaret Dago',$2,now()) RETURNING id`, e.householdID, e.userID).Scan(&s.existingID); err != nil {
		return s, err
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, s.newID, s.evidence.sourceID); err != nil {
		return s, err
	}
	decision := `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"missingFacts":["duplicate_relationship"],"knownFacts":{},"decisionClass":"HUMAN_FACT","decisionSource":"GO","decisionPolicyVersion":"t","whyNotAutoConfirm":"t","interactionMode":"FREE_TEXT","subject":{"type":"transaction","id":"x"}}`
	var itemID string
	if err := e.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, e.householdID, s.newID, decision).Scan(&itemID); err != nil {
		return s, err
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE','OPEN',$4) RETURNING id`, e.householdID, itemID, s.newID, e.chatID).Scan(&s.reviewID); err != nil {
		return s, err
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, s.reviewID); err != nil {
		return s, err
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status) VALUES($1,$2,$3,'SENT')`, s.reviewID, e.chatID, cardMessage); err != nil {
		return s, err
	}
	return s, nil
}

func tg4MergeCall(request gateway.AgentRequest) gateway.AgentResponse {
	ref := "a00000000_p0r0_tx1"
	content, _ := request.Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	bound, _ := turn["bound_evidence"].(map[string]any)
	workflow, _ := bound["workflow"].(map[string]any)
	if candidates, _ := workflow["candidates"].([]map[string]any); len(candidates) == 1 {
		ref, _ = candidates[0]["ref"].(string)
	}
	args, _ := json.Marshal(map[string]any{"action": "MERGE_EXISTING", "candidate_ref": ref})
	return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "merge", Name: "resolve_review", Arguments: args}}}
}

func tg4WantNothingMerged(e *tg4Env, s tg4Duplicate) error {
	var existingStatus, newStatus string
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM transaction WHERE id=$1`, s.existingID).Scan(&existingStatus); err != nil {
		return err
	}
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM transaction WHERE id=$1`, s.newID).Scan(&newStatus); err != nil {
		return err
	}
	if err := tg4Fail("existing_confirmed", existingStatus, "CONFIRMED"); err != nil {
		return err
	}
	if err := tg4Fail("new_needs_review", newStatus, "NEEDS_REVIEW"); err != nil {
		return err
	}
	n, err := e.count(`SELECT count(*) FROM review_item WHERE household_id=$1 AND status='OPEN'`, e.householdID)
	if err != nil {
		return err
	}
	return tg4Fail("open_reviews", n, 1)
}

func tg4CorrectionCase(app *tg4PoolApp, c string) error {
	ctx := app.ctx
	switch c {
	case "TestCategoryReplyToALinkedReceiptStagesACorrectionOnThatTransactionOnly":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		a, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true})
		if err != nil {
			return err
		}
		b, err := tg4SeedEvidence(e, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102, linkTransaction: true})
		if err != nil {
			return err
		}
		var categoryID, originalCategory string
		if err := e.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, e.householdID).Scan(&categoryID); err != nil {
			return err
		}
		if err := e.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, a.transactionID).Scan(&originalCategory); err != nil {
			return err
		}
		var tg4CorrErr error
		model := &tg4Capturing{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
			if call == 0 {
				resp, err := tg4CorrectionCallFromEvidence(request, "makan", "")
				if err != nil {
					tg4CorrErr = err
					return gateway.AgentResponse{Text: "Tidak bisa."}
				}
				return resp
			}
			return gateway.AgentResponse{Text: "Kategori diubah setelah kamu konfirmasi."}
		}}
		p := NewProcessor(e.pool, model)
		before, err := e.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, e.householdID)
		if err != nil {
			return err
		}
		if _, err := e.runTurn(p, "yang ini salah kategorinya, makan", 101); err != nil {
			return err
		}
		if tg4CorrErr != nil {
			return tg4CorrErr
		}
		var staged int
		var stagedTransaction, stagedCategory, status string
		if err := e.pool.QueryRow(ctx, `SELECT count(*) OVER(),transaction_id::text,COALESCE(proposed_category_id::text,''),status FROM telegram_pending_action WHERE household_id=$1`, e.householdID).Scan(&staged, &stagedTransaction, &stagedCategory, &status); err != nil {
			return err
		}
		if err := tg4Fail("corr_staged_count", staged, 1); err != nil {
			return err
		}
		if err := tg4Fail("corr_target", stagedTransaction, a.transactionID); err != nil {
			return err
		}
		if stagedTransaction == b.transactionID {
			return tearhost.Assert("corr_not_b", "targeted B")
		}
		if err := tg4Fail("corr_category", stagedCategory, categoryID); err != nil {
			return err
		}
		if err := tg4Fail("corr_status", status, "PENDING"); err != nil {
			return err
		}
		var nowCategory string
		var nullCat *string
		if err := e.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, a.transactionID).Scan(&nullCat); err != nil {
			return err
		}
		nowCategory = ""
		if nullCat != nil {
			nowCategory = *nullCat
		}
		if err := tg4Fail("corr_not_applied", nowCategory, originalCategory); err != nil {
			return err
		}
		after, err := e.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, e.householdID)
		if err != nil {
			return err
		}
		return tg4Fail("corr_no_new_tx", after, before)
	case "TestCorrectionRefusesATargetThatIsNotAnIssuedRefForThisHousehold":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, err := tg4SeedEvidence(e, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101, linkTransaction: true}); err != nil {
			return err
		}
		foreign, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer foreign.close()
		foreignEvidence, err := tg4SeedEvidence(foreign, "x", evidenceSeedOptions{amount: "999000", merchant: "Other", messageID: 101, linkTransaction: true})
		if err != nil {
			return err
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan')`, e.householdID); err != nil {
			return err
		}
		for name, ref := range map[string]string{"foreign": foreignEvidence.transactionID, "madeup": "a00000000_p0r0_tx1"} {
			r := ref
			var tg4CorrErr error
			model := &tg4Capturing{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
				if call == 0 {
					resp, err := tg4CorrectionCallFromEvidence(request, "makan", r)
					tg4CorrErr = err
					return resp
				}
				return gateway.AgentResponse{Text: "Tidak bisa."}
			}}
			p := NewProcessor(e.pool, model)
			_, _ = e.runTurn(p, "salah kategori", 101)
			if tg4CorrErr != nil {
				return tg4CorrErr
			}
			n, err := e.count(`SELECT count(*) FROM telegram_pending_action WHERE household_id=$1`, e.householdID)
			if err != nil {
				return err
			}
			if err := tg4Fail("foreign_"+name, n, 0); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("unknown tg4 correction case %s", c)
}

func tg4CorrectionCallFromEvidence(request gateway.AgentRequest, category string, override string) (gateway.AgentResponse, error) {
	ref := override
	if ref == "" {
		content, _ := request.Content.(map[string]any)
		turn, _ := content["turn_context"].(map[string]any)
		bound, _ := turn["bound_evidence"].(map[string]any)
		canonical, _ := bound["canonical"].(map[string]any)
		ref, _ = canonical["transaction_ref"].(string)
		if ref == "" {
			return gateway.AgentResponse{}, fmt.Errorf("bound evidence carries no canonical transaction_ref: %v", bound)
		}
	}
	args, _ := json.Marshal(map[string]any{"target_ref": ref, "category_slug": category, "period": "THIS_MONTH"})
	return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "correct", Name: "propose_transaction_correction", Arguments: args}}}, nil
}

func init() {
	tearTests = append(tearTests,
		tg4DBDef("tg4-loop", []string{"TestRecordTurnIsOneModelCallWithADeterministicDetailedReply", "TestNeedsReviewReplyPointsAtTheCardBelow", "TestMemoryKeepsFailuresAndSkipsBookkeepingRows", "TestGatewayOutageDefersTheMessageAndRecoversNormally", "TestGatewayOutageGivesUpAfterADay", "TestGatewayOutageWithABoundCardCreatesNothing", "TestUnservablePeriodsAreRecoverableReadResults", "TestValidateCreateCoversDateAndTimeRules", "TestCorrectionsChangeAmountOnlyForSelfEnteredTransactions", "TestPendingBatchDoesNotSwallowAnUnrelatedQuestion", "TestExplicitReplyToANonWorkflowMessageIsAnOrdinaryTurn", "TestTypedAnswersBindToCardsOnlyByDeterministicRules", "TestCardChoiceClaimIsAtomicWithItsApply", "TestRetryOfACommittedTurnReSendsTheLostAnswerOnce", "TestBatchLaneFollowsTheSingleEntryRules", "TestCycleResidualAuditStatementIsTyped", "TestRepeatedReadsRunOnceAndTheLastPhaseAnswers", "TestRecentTransactionsPreferTheMembersOwnEntries", "TestAmbiguousCorrectionMerchantDoesNotApply", "TestProgressNoticeNamesWhatTheTurnIsDoing"}, tg4LoopCase),
		tg4DBDef("tg4-binding", []string{"TestReplyToUploadBindsOnlyThatEvidence", "TestUnresolvedReplyNeverFallsBackToRecentEvidence", "TestReplyBindingIsScopedToTheChat", "TestAlbumMemberReplyResolvesToTheAlbumDocument", "TestReplyToBoundNoticeResolvesItsDocumentAndStaysHouseholdScoped", "TestReplyToUploadBindsItsOpenReceiptReview", "TestReplyToReviewCardKeepsItsBindingAndAttachesEvidence", "TestUniqueActiveReviewGainsEvidenceContextOnly", "TestEvidenceToolPolicyAddsOnlyTheLinkedTransactionCorrection", "TestMessageBindingRejectsDanglingAndCrossHouseholdDocuments"}, tg4BindingCase),
		tg4DBDef("tg4-cont", []string{"TestDateReplyToTheUploadResolvesTheReviewWithoutReaskingKnownFacts", "TestDateReplyToABoundNoticeResolvesTheReview", "TestReplyToUnrelatedMessageDoesNotAnswerTheReview", "TestReplyTargetForEvidenceReviewOnlyRedirectsExactEvidenceReplies", "TestDateReplyToTheProposalReviewCardIsAnsweredWithoutTheModel", "TestOnlyExactRepliesToProposalReviewsTakeTheDeterministicLane", "TestTransactionKeyedReviewRepliesStayWithTheAgent"}, tg4ContCase),
		tg4DBDef("tg4-candidates", []string{"TestReplyToADuplicateScreenshotShowsItsCardAndNeverMerges", "TestAssistantCannotMergeADuplicateEvenWhenItTries"}, tg4CandidatesCase),
		tg4DBDef("tg4-correction", []string{"TestCategoryReplyToALinkedReceiptStagesACorrectionOnThatTransactionOnly", "TestCorrectionRefusesATargetThatIsNotAnIssuedRefForThisHousehold"}, tg4CorrectionCase),
	)
}
