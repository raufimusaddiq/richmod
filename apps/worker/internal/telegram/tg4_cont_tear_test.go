package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tg4ContWorld struct {
	env        *tg4Env
	pool       *tg4PoolApp
	chatID     int64
	imageID    string
	documentID string
	proposalID string
	itemID     string
	reqID      string
	gw         *tg4ContGateway
}

type tg4ContGateway struct{ agentCalls int }

func (*tg4ContGateway) NativeToolCall(ctx context.Context, a, b string, c any, d []gateway.ToolDefinition, o ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return payslipDateGateway{}.NativeToolCall(ctx, a, b, c, d, o...)
}

func (g *tg4ContGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.agentCalls++
	return gateway.AgentResponse{Text: "model-answer"}, nil
}

func tg4SeedCont(app *tg4PoolApp) (*tg4ContWorld, error) {
	ctx := app.ctx
	trial := tg4TrialFor(app, "tg4-cont")
	stamp := trial.Stamp
	w := &tg4ContWorld{pool: app, chatID: stamp, gw: &tg4ContGateway{}}
	e, err := tg4NewEnv(ctx, trial)
	if err != nil {
		return nil, err
	}
	w.env = e
	pool := e.pool
	var attachmentID string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW',55,$4) RETURNING id`, e.householdID, fmt.Sprintf("tg4-cont-image-%d", stamp), []byte(fmt.Sprint(stamp)), w.chatID).Scan(&w.imageID); err != nil {
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, e.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("tg4/%d.png", stamp)).Scan(&attachmentID); err != nil {
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, e.householdID, w.imageID, attachmentID).Scan(&w.documentID); err != nil {
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,counterparty_raw,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'INCOME',1000000,'IDR',now(),'Employer','Penghasilan dari slip gaji',.99,'NEEDS_REVIEW',jsonb_build_object('period','2026-09','document_id',$3::uuid)) RETURNING id`, e.householdID, w.imageID, w.documentID).Scan(&w.proposalID); err != nil {
		return nil, err
	}
	decision := `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["transaction_at","salary_classification"],"allowedActions":["SET_PAY_DATE","PRIMARY_SALARY","ORDINARY_INCOME","IGNORE"],"decisionSource":"DETERMINISTIC"}`
	if err := pool.QueryRow(ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,'MISSING_PAY_DATE','OPEN',$5::jsonb) RETURNING id`, e.householdID, w.proposalID, w.imageID, w.documentID, decision).Scan(&w.itemID); err != nil {
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,telegram_chat_id,status) VALUES($1,$2,'MISSING_PAY_DATE',$3,'OPEN') RETURNING id`, w.itemID, e.householdID, w.chatID).Scan(&w.reqID); err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,61)`, w.reqID, w.chatID); err != nil {
		return nil, err
	}
	if _, err := pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, w.reqID); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *tg4ContWorld) answerPolicy() error {
	ctx := w.pool.ctx
	raw, err := json.Marshal(callbackUpdate(w.chatID, 61, "review:salary:primary"))
	if err != nil {
		return err
	}
	var sourceID string
	stamp := testsupport.UniqueStamp()
	if err := w.env.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id`, w.env.householdID, fmt.Sprintf("tg4-cont-policy-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&sourceID); err != nil {
		return err
	}
	if _, err := w.env.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)); err != nil {
		return err
	}
	if err := NewProcessor(w.env.pool, payslipDateGateway{}).Process(ctx, sourceID); err != nil {
		return err
	}
	var state string
	if err := w.env.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, w.reqID).Scan(&state); err != nil {
		return err
	}
	if state != "AWAITING_DATE" {
		return tearhost.Assert("policy_state", state)
	}
	return nil
}

func (w *tg4ContWorld) reply(text string, replyTo, messageID int64) error {
	ctx := w.pool.ctx
	update := telegramUpdate{}
	update.Message.MessageID, update.Message.Chat.ID, update.Message.From.ID = messageID, w.chatID, w.chatID
	update.Message.Text = text
	update.Message.ReplyToMessage = replyToMessage(replyTo)
	raw, err := json.Marshal(update)
	if err != nil {
		return err
	}
	var sourceID string
	stamp := testsupport.UniqueStamp()
	if err := w.env.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, w.env.householdID, fmt.Sprintf("tg4-cont-reply-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&sourceID); err != nil {
		return err
	}
	if _, err := w.env.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)); err != nil {
		return err
	}
	return NewProcessor(w.env.pool, w.gw).ProcessAgent(ctx, sourceID)
}

func (w *tg4ContWorld) resolved() (string, string, string, error) {
	ctx := w.pool.ctx
	var itemStatus, payDate, amount string
	if err := w.env.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, w.itemID).Scan(&itemStatus); err != nil {
		return "", "", "", err
	}
	_ = w.env.pool.QueryRow(ctx, `SELECT (t.transaction_at AT TIME ZONE 'Asia/Jakarta')::date::text,t.amount::text FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.source_event_id=$1 AND e.evidence_type='PAYSLIP_IMAGE'`, w.imageID).Scan(&payDate, &amount)
	return itemStatus, payDate, amount, nil
}

func tg4ContRun(app *tg4PoolApp, c string) error {
	ctx := app.ctx
	switch c {
	case "TestDateReplyToTheUploadResolvesTheReviewWithoutReaskingKnownFacts":
		w, err := tg4SeedCont(app)
		if err != nil {
			return err
		}
		defer w.env.close()
		if err := w.answerPolicy(); err != nil {
			return err
		}
		if err := w.reply("25 September 2026", 55, 70); err != nil {
			return err
		}
		item, payDate, amount, err := w.resolved()
		if err != nil {
			return err
		}
		if err := tg4Fail("cont_agent_calls", w.gw.agentCalls, 0); err != nil {
			return err
		}
		if err := tg4Fail("cont_item", item, "RESOLVED"); err != nil {
			return err
		}
		if err := tg4Fail("cont_paydate", payDate, "2026-09-25"); err != nil {
			return err
		}
		if err := tg4Fail("cont_amount", amount, "1000000"); err != nil {
			return err
		}
		var transactions int
		if err := w.env.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, w.env.householdID).Scan(&transactions); err != nil {
			return err
		}
		return tg4Fail("cont_tx_count", transactions, 1)
	case "TestDateReplyToABoundNoticeResolvesTheReview":
		w, err := tg4SeedCont(app)
		if err != nil {
			return err
		}
		defer w.env.close()
		p := NewProcessor(w.env.pool, nil)
		if err := p.BindEvidenceMessage(ctx, w.chatID, 88, w.documentID); err != nil {
			return err
		}
		if err := w.answerPolicy(); err != nil {
			return err
		}
		if err := w.reply("25 September 2026", 88, 71); err != nil {
			return err
		}
		item, payDate, _, err := w.resolved()
		if err != nil {
			return err
		}
		if err := tg4Fail("notice_item", item, "RESOLVED"); err != nil {
			return err
		}
		if err := tg4Fail("notice_paydate", payDate, "2026-09-25"); err != nil {
			return err
		}
		return tg4Fail("notice_agent_calls", w.gw.agentCalls, 0)
	case "TestReplyToUnrelatedMessageDoesNotAnswerTheReview":
		w, err := tg4SeedCont(app)
		if err != nil {
			return err
		}
		defer w.env.close()
		if err := w.reply("25 September 2026", 999, 72); err != nil {
			return err
		}
		if err := tg4Fail("unrelated_agent_calls", w.gw.agentCalls, 1); err != nil {
			return err
		}
		var item string
		if err := w.env.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, w.itemID).Scan(&item); err != nil {
			return err
		}
		if err := tg4Fail("unrelated_item", item, "OPEN"); err != nil {
			return err
		}
		var transactions int
		_ = w.env.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, w.env.householdID).Scan(&transactions)
		return tg4Fail("unrelated_tx", transactions, 0)
	case "TestReplyTargetForEvidenceReviewOnlyRedirectsExactEvidenceReplies":
		w, err := tg4SeedCont(app)
		if err != nil {
			return err
		}
		defer w.env.close()
		p := NewProcessor(w.env.pool, nil)
		mk := func(replyTo, chat int64) telegramUpdate {
			u := telegramUpdate{}
			u.Message.Chat.ID, u.Message.From.ID = chat, chat
			if replyTo != 0 {
				u.Message.ReplyToMessage = replyToMessage(replyTo)
			}
			return u
		}
		got, err := p.replyTargetForEvidenceReview(ctx, w.env.householdID, mk(55, w.chatID))
		if err != nil {
			return err
		}
		if got.Message.ReplyToMessage == nil {
			return tearhost.Assert("redirect_nil", "nil")
		}
		if err := tg4Fail("redirect_to_card", got.Message.ReplyToMessage.MessageID, int64(61)); err != nil {
			return err
		}
		for name, update := range map[string]telegramUpdate{
			"no reply":                        mk(0, w.chatID),
			"reply to the card itself":        mk(61, w.chatID),
			"reply to an unknown message":     mk(999, w.chatID),
			"the upload id from another chat": mk(55, w.chatID+1),
		} {
			got, err := p.replyTargetForEvidenceReview(ctx, w.env.householdID, update)
			if err != nil {
				return tearhost.Assert("redirect_"+name, err.Error())
			}
			want, have := int64(0), int64(0)
			if update.Message.ReplyToMessage != nil {
				want = update.Message.ReplyToMessage.MessageID
			}
			if got.Message.ReplyToMessage != nil {
				have = got.Message.ReplyToMessage.MessageID
			}
			if err := tg4Fail("redirect_unchanged_"+name, have, want); err != nil {
				return err
			}
		}
		return nil
	case "TestDateReplyToTheProposalReviewCardIsAnsweredWithoutTheModel":
		w, err := tg4SeedCont(app)
		if err != nil {
			return err
		}
		defer w.env.close()
		if err := w.answerPolicy(); err != nil {
			return err
		}
		if err := w.reply("25 September 2026", 61, 73); err != nil {
			return err
		}
		item, payDate, amount, err := w.resolved()
		if err != nil {
			return err
		}
		if err := tg4Fail("card_item", item, "RESOLVED"); err != nil {
			return err
		}
		if err := tg4Fail("card_paydate", payDate, "2026-09-25"); err != nil {
			return err
		}
		if err := tg4Fail("card_amount", amount, "1000000"); err != nil {
			return err
		}
		return tg4Fail("card_agent_calls", w.gw.agentCalls, 0)
	case "TestOnlyExactRepliesToProposalReviewsTakeTheDeterministicLane":
		w, err := tg4SeedCont(app)
		if err != nil {
			return err
		}
		defer w.env.close()
		p := NewProcessor(w.env.pool, nil)
		mk := func(replyTo int64) telegramUpdate {
			u := telegramUpdate{}
			u.Message.Chat.ID, u.Message.From.ID = w.chatID, w.chatID
			if replyTo != 0 {
				u.Message.ReplyToMessage = replyToMessage(replyTo)
			}
			return u
		}
		for name, cc := range map[string]struct {
			replyTo int64
			want    bool
		}{"card": {61, true}, "noreply": {0, false}, "upload": {55, false}, "unknown": {999, false}} {
			got, err := p.repliesToProposalReview(ctx, w.env.householdID, mk(cc.replyTo))
			if err != nil {
				return err
			}
			if err := tg4Fail("lane_"+name, got, cc.want); err != nil {
				return err
			}
		}
		return nil
	case "TestTransactionKeyedReviewRepliesStayWithTheAgent":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		if _, _, err := tg4CreateReview(e, "70000", 301); err != nil {
			return err
		}
		model := &tg4Capturing{}
		p := NewProcessor(e.pool, model)
		if _, err := e.runTurn(p, "makan", 301); err != nil {
			return err
		}
		return tg4True("txkey_model_called", len(model.requests) > 0)
	}
	return fmt.Errorf("unknown tg4 cont case %s", c)
}

func tg4ShowCardCase(app *tg4PoolApp, c string) error {
	transfer := "TRANSFER_CLASSIFICATION"
	unclassified := tg4WithTxType("UNCLASSIFIED")
	type row struct {
		name string
		kind string
		opts []func(*tg4Harness)
		run  func(*tg4Harness) error
	}
	rows := []row{
		{"TestAssistantShowsWaitingCard/show_asset_tap", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccounts("Emas", "Reksa Contoh")}, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":"asset"}`)
			original, _, _, err := h.current()
			if err != nil {
				return err
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := tg4Fail("show_offered", gw.offered(0), true); err != nil {
				return err
			}
			if err := tg4Fail("show_outcome", gw.outcome(), "card_shown/hint_applied"); err != nil {
				return err
			}
			shown, _, _, err := h.current()
			if err != nil {
				return err
			}
			if err := tg4True("show_new_message", shown != original); err != nil {
				return err
			}
			if err := h.wantCard("Beli aset ke akun mana?", "Nominal: Rp25.000"); err != nil {
				return err
			}
			if err := h.wantButtons("Emas", "Reksa Contoh", "Kembali", "Abaikan"); err != nil {
				return err
			}
			if err := h.wantType("UNCLASSIFIED", "NEEDS_REVIEW"); err != nil {
				return err
			}
			if err := h.wantItemActive(); err != nil {
				return err
			}
			count, err := h.shownCopies()
			if err != nil {
				return err
			}
			if err := tg4Fail("shown_copies", count, 1); err != nil {
				return err
			}
			if err := h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'assistant_shown'='true' AND (payload_json->>'reply_to_message_id')::bigint>0 AND (payload_json->>'chat_id')::bigint=$1`, 1, h.f.chatID); err != nil {
				return err
			}
			if err := h.tapLabel("Emas"); err != nil {
				return err
			}
			if err := h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000"); err != nil {
				return err
			}
			if err := h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas"); err != nil {
				return err
			}
			if err := h.wantItem("RESOLVED"); err != nil {
				return err
			}
			if err := h.wantAnswered("TAP"); err != nil {
				return err
			}
			return h.wantAssistantAnswers(1)
		}},
		{"TestAssistantShowsWaitingCard/shown_reply", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccountAt("Emas", "Antam")}, func(h *tg4Harness) error {
			h.assistant(`{"card_ref":"k1","step":"asset"}`)
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := h.reply("Antam"); err != nil {
				return err
			}
			if err := h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000"); err != nil {
				return err
			}
			if err := h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas"); err != nil {
				return err
			}
			return h.wantAssistantAnswers(1)
		}},
		{"TestAssistantShowsWaitingCard/shown_thread_reply", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccountAt("Emas", "Antam")}, func(h *tg4Harness) error {
			h.assistant(`{"card_ref":"k1","step":"asset"}`)
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := h.threadReply("Antam"); err != nil {
				return err
			}
			if err := h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000"); err != nil {
				return err
			}
			if err := h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas"); err != nil {
				return err
			}
			if err := h.wantAnswered("THREAD_REPLY"); err != nil {
				return err
			}
			return h.wantAssistantAnswers(1)
		}},
		{"TestAssistantShowsWaitingCard/tap_original_after_show", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccounts("Emas")}, func(h *tg4Harness) error {
			h.assistant(`{"card_ref":"k1","step":"asset"}`)
			original, originalText, _, err := h.current()
			if err != nil {
				return err
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := h.tapOn(h.f.chatID, original, originalText, callbackOwn); err != nil {
				return err
			}
			if err := h.wantType("UNCLASSIFIED", "NEEDS_REVIEW"); err != nil {
				return err
			}
			if err := h.wantItemActive(); err != nil {
				return err
			}
			if err := h.wantAssistantAnswers(0); err != nil {
				return err
			}
			if err := h.tapLabel("Emas"); err != nil {
				return err
			}
			if err := h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas"); err != nil {
				return err
			}
			return h.wantAssistantAnswers(1)
		}},
		{"TestAssistantShowsWaitingCard/hint_skip_refused", "UNKNOWN_MERCHANT", nil, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":"category"}`)
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := tg4Fail("hint_outcome", gw.outcome(), "card_shown/hint_not_applied"); err != nil {
				return err
			}
			if err := h.wantCard("Ini bayar ke mana?"); err != nil {
				return err
			}
			if err := h.wantTransaction("NEEDS_REVIEW", "", ""); err != nil {
				return err
			}
			return h.wantItemActive()
		}},
		{"TestAssistantShowsWaitingCard/finished_card", transfer, []func(*tg4Harness){unclassified}, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":null}`)
			gw.before = func() {
				_ = h.exec(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, h.reviewID)
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := tg4Fail("finished_outcome", gw.outcome(), "already_finished"); err != nil {
				return err
			}
			return h.wantShownJobs(0)
		}},
		{"TestAssistantShowsWaitingCard/no_waiting_card", transfer, []func(*tg4Harness){unclassified}, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":null}`)
			if err := h.tapLabel("Ke rekening sendiri"); err != nil {
				return err
			}
			if err := h.wantItem("RESOLVED"); err != nil {
				return err
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := tg4True("assistant_ran", len(gw.requests) > 0); err != nil {
				return err
			}
			return tg4Fail("show_not_offered", gw.offered(0), false)
		}},
		{"TestAssistantShowsWaitingCard/repeat_show_window", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccounts("Emas")}, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":"asset"}`)
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			shown, _, _, err := h.current()
			if err != nil {
				return err
			}
			gw.requests = nil
			if err := h.ask("kartunya mana ya?"); err != nil {
				return err
			}
			if err := tg4Fail("repeat_outcome", gw.outcome(), "already_shown_recently"); err != nil {
				return err
			}
			after, _, _, err := h.current()
			if err != nil {
				return err
			}
			if err := tg4Fail("repeat_same_message", after, shown); err != nil {
				return err
			}
			return h.wantShownJobs(1)
		}},
		{"TestAssistantShowsWaitingCard/second_member_copy", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccounts("Emas"), tg4WithSecondMember()}, func(h *tg4Harness) error {
			h.assistant(`{"card_ref":"k1","step":"asset"}`)
			messageB, _, _, err := h.card(h.chatB)
			if err != nil {
				return err
			}
			if err := tg4True("second_got_card", messageB != 0); err != nil {
				return err
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if err := tg4Contains("second_updated", h.texts[messageB], "Beli aset ke akun mana?"); err != nil {
				return err
			}
			if err := h.tapLabel("Emas"); err != nil {
				return err
			}
			return h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
		{"TestAssistantShowsWaitingCard/expired_tap", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccounts("Emas")}, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":"asset"}`)
			var setupErr error
			gw.before = func() {
				setupErr = errors.Join(setupErr, h.exec(`UPDATE review_request SET status='EXPIRED',expires_at=now()-interval '1 hour' WHERE id=$1`, h.reviewID))
				setupErr = errors.Join(setupErr, h.exec(`UPDATE review_request_recipient SET delivery_status='EXPIRED',card_expires_at=now()-interval '1 hour' WHERE review_request_id=$1`, h.reviewID))
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if setupErr != nil {
				return setupErr
			}
			if err := tg4Fail("expired_outcome", gw.outcome(), "card_shown/hint_applied"); err != nil {
				return err
			}
			if err := h.tapLabel("Emas"); err != nil {
				return err
			}
			if err := h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000"); err != nil {
				return err
			}
			if err := h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas"); err != nil {
				return err
			}
			return h.wantAssistantAnswers(1)
		}},
		{"TestAssistantShowsWaitingCard/expired_reply", transfer, []func(*tg4Harness){unclassified, tg4WithAssetAccountAt("Emas", "Antam")}, func(h *tg4Harness) error {
			gw := h.assistant(`{"card_ref":"k1","step":"asset"}`)
			var setupErr error
			gw.before = func() {
				setupErr = errors.Join(setupErr, h.exec(`UPDATE review_request SET status='EXPIRED',expires_at=now()-interval '1 hour' WHERE id=$1`, h.reviewID))
				setupErr = errors.Join(setupErr, h.exec(`UPDATE review_request_recipient SET delivery_status='EXPIRED',card_expires_at=now()-interval '1 hour' WHERE review_request_id=$1`, h.reviewID))
			}
			if err := h.ask("mana kartunya tadi?"); err != nil {
				return err
			}
			if setupErr != nil {
				return setupErr
			}
			_ = gw
			if err := h.reply("Antam"); err != nil {
				return err
			}
			return h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
		}},
		{"TestAssistantShowsWaitingCard/ordinary_no_assistant_source", transfer, []func(*tg4Harness){unclassified}, func(h *tg4Harness) error {
			if err := h.tapLabel("Ke rekening sendiri"); err != nil {
				return err
			}
			if err := h.wantAnswered("TAP"); err != nil {
				return err
			}
			return h.wantAssistantAnswers(0)
		}},
	}
	for _, r := range rows {
		if r.name == c {
			trial := tg4TrialFor(app, "tg4-showcard")
			h, err := tg4NewHarness(trial, r.kind, r.opts...)
			if err != nil {
				return err
			}
			defer h.f.close()
			if err := r.run(h); err != nil {
				return err
			}
			if err := h.deliver(); err != nil {
				return err
			}
			return h.wantNoBoundPrompt()
		}
	}
	return fmt.Errorf("unknown tg4 showcard case %s", c)
}

func tg4PayslipCase(app *tg4PoolApp, c string) error {
	ctx := app.ctx
	switch c {
	case "TestTelegramPayslipPolicyAndDateResolveWithoutWeb":
		trial := tg4TrialFor(app, "tg4-payslip")
		stamp := trial.Stamp
		chatID := stamp
		e, err := tg4NewEnv(ctx, trial)
		if err != nil {
			return err
		}
		defer e.close()
		pool := e.pool
		var imageID, attachmentID, documentID, proposalID, itemID, requestID string
		if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, e.householdID, fmt.Sprintf("tg4-payslip-image-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&imageID); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, e.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("%s/payslip.png", e.householdID)).Scan(&attachmentID); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','NEEDS_REVIEW') RETURNING id`, e.householdID, imageID, attachmentID).Scan(&documentID); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,counterparty_raw,description,confidence,proposal_status,metadata_json) VALUES($1,$2,'INCOME',1000000,'IDR',now(),'Employer','Penghasilan dari slip gaji',.99,'NEEDS_REVIEW',jsonb_build_object('period','2026-09','document_id',$3::uuid)) RETURNING id`, e.householdID, imageID, documentID).Scan(&proposalID); err != nil {
			return err
		}
		decision := `{"version":1,"reasonCode":"MISSING_PAY_DATE","decisionClass":"HUMAN_POLICY_CHOICE","interactionMode":"POLICY_CHOICE","knownFacts":{},"missingFacts":["transaction_at","salary_classification"],"allowedActions":["SET_PAY_DATE","PRIMARY_SALARY","ORDINARY_INCOME","IGNORE"],"decisionSource":"DETERMINISTIC"}`
		var contract reviewdec.Decision
		if err := json.Unmarshal([]byte(decision), &contract); err != nil {
			return err
		}
		card := buildReviewCard(contract, "MISSING_PAY_DATE", "Synthetic payslip", reviewSubject{})
		if err := tg4Fail("payslip_state", card.State, "AWAITING_DETAIL"); err != nil {
			return err
		}
		if err := tg4Fail("payslip_mode", card.Mode, "step"); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,'MISSING_PAY_DATE','OPEN',$5::jsonb) RETURNING id`, e.householdID, proposalID, imageID, documentID, decision).Scan(&itemID); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,telegram_chat_id,status) VALUES($1,$2,'MISSING_PAY_DATE',$3,'OPEN') RETURNING id`, itemID, e.householdID, chatID).Scan(&requestID); err != nil {
			return err
		}
		if _, err := pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,61)`, requestID, chatID); err != nil {
			return err
		}
		if _, err := pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, requestID); err != nil {
			return err
		}
		seedReply := func(kind string, update telegramUpdate) (string, error) {
			raw, err := json.Marshal(update)
			if err != nil {
				return "", err
			}
			var sourceID string
			if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'RECEIVED') RETURNING id`, e.householdID, kind, fmt.Sprintf("tg4-payslip-%s-%d", kind, testsupport.UniqueStamp()), raw).Scan(&sourceID); err != nil {
				return "", err
			}
			_, err = pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw))
			return sourceID, err
		}
		processor := NewProcessor(pool, payslipDateGateway{})
		callback := callbackUpdate(chatID, 61, "review:salary:primary")
		sid, err := seedReply("TELEGRAM_CALLBACK", callback)
		if err != nil {
			return err
		}
		if err := processor.Process(ctx, sid); err != nil {
			return err
		}
		var state, itemStatus string
		if err := pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, requestID).Scan(&state); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, itemID).Scan(&itemStatus); err != nil {
			return err
		}
		if err := tg4Fail("policy_state", state, "AWAITING_DATE"); err != nil {
			return err
		}
		if err := tg4Fail("policy_item_open", itemStatus, "OPEN"); err != nil {
			return err
		}
		dateReply := telegramUpdate{}
		dateReply.Message.MessageID, dateReply.Message.Chat.ID, dateReply.Message.From.ID = 62, chatID, chatID
		dateReply.Message.Text = "25 September 2026"
		dateReply.Message.ReplyToMessage = replyToMessage(61)
		sid, err = seedReply("TELEGRAM_TEXT", dateReply)
		if err != nil {
			return err
		}
		if err := processor.ProcessAgent(ctx, sid); err != nil {
			return err
		}
		var transactionID, amount, payDate, transactionStatus, proposalStatus, requestStatus string
		if err := pool.QueryRow(ctx, `SELECT t.id::text,t.amount::text,(t.transaction_at AT TIME ZONE 'Asia/Jakarta')::date::text,t.status FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.source_event_id=$1 AND e.evidence_type='PAYSLIP_IMAGE'`, imageID).Scan(&transactionID, &amount, &payDate, &transactionStatus); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, itemID).Scan(&itemStatus); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `SELECT status FROM review_request WHERE id=$1`, requestID).Scan(&requestStatus); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, proposalID).Scan(&proposalStatus); err != nil {
			return err
		}
		if err := tg4Fail("payslip_amount", amount, "1000000"); err != nil {
			return err
		}
		if err := tg4Fail("payslip_date", payDate, "2026-09-25"); err != nil {
			return err
		}
		if err := tg4Fail("payslip_txstatus", transactionStatus, "CONFIRMED"); err != nil {
			return err
		}
		if err := tg4Fail("payslip_proposal", proposalStatus, "ACCEPTED"); err != nil {
			return err
		}
		if err := tg4Fail("payslip_item", itemStatus, "RESOLVED"); err != nil {
			return err
		}
		if err := tg4Fail("payslip_request", requestStatus, "RESOLVED"); err != nil {
			return err
		}
		var turns, choices, dates int
		if err := pool.QueryRow(ctx, `SELECT count(*),COALESCE(sum(bounded_choices),0),count(*) FILTER(WHERE 'transaction_at'=ANY(changed_fields)) FROM product_telemetry_event WHERE review_item_id=$1 AND event_type='REVIEW_TURN'`, itemID).Scan(&turns, &choices, &dates); err != nil {
			return err
		}
		if err := tg4Fail("payslip_turns", turns, 2); err != nil {
			return err
		}
		if err := tg4Fail("payslip_choices", choices, 1); err != nil {
			return err
		}
		if err := tg4Fail("payslip_dates", dates, 1); err != nil {
			return err
		}
		sid, err = seedReply("TELEGRAM_CALLBACK", callback)
		if err != nil {
			return err
		}
		if err := processor.Process(ctx, sid); err != nil {
			return err
		}
		var transactions int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='PAYSLIP_IMAGE'`, imageID).Scan(&transactions); err != nil {
			return err
		}
		if err := tg4Fail("stale_no_dup", transactions, 1); err != nil {
			return err
		}
		var residualJobs int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1`, e.householdID).Scan(&residualJobs); err != nil {
			return err
		}
		return tg4Fail("residual_jobs", residualJobs, 1)
	case "TestQueuedReviewSendSkipsResolvedProjection":
		e, err := tg4NewEnvOn(app)
		if err != nil {
			return err
		}
		defer e.close()
		pool := e.pool
		newItem := func(status string, resolved bool) (string, error) {
			var sourceID, id string
			if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, e.householdID, fmt.Sprintf("tg4-queued-%d-%s", testsupport.UniqueStamp(), status), []byte(fmt.Sprint(status))).Scan(&sourceID); err != nil {
				return "", err
			}
			if resolved {
				if err := pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY',$3,now(),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, e.householdID, sourceID, status).Scan(&id); err != nil {
					return "", err
				}
			} else {
				if err := pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY',$3,'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, e.householdID, sourceID, status).Scan(&id); err != nil {
					return "", err
				}
			}
			return id, nil
		}
		resolvedItem, err := newItem("RESOLVED", true)
		if err != nil {
			return err
		}
		openItem, err := newItem("OPEN", false)
		if err != nil {
			return err
		}
		expiredItem, err := newItem("OPEN", false)
		if err != nil {
			return err
		}
		var openRequest, resolvedRequest, expiredRequest string
		if err := pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN') RETURNING id`, openItem, e.householdID).Scan(&openRequest); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status,resolved_at) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now()) RETURNING id`, resolvedItem, e.householdID).Scan(&resolvedRequest); err != nil {
			return err
		}
		if err := pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status,expires_at) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN',now()-interval '1 minute') RETURNING id`, expiredItem, e.householdID).Scan(&expiredRequest); err != nil {
			return err
		}
		processor := NewProcessor(pool, nil)
		open, err := processor.ReviewProjectionOpen(ctx, openRequest)
		if err != nil {
			return err
		}
		if err := tg4Fail("queued_open", open, true); err != nil {
			return err
		}
		open, err = processor.ReviewProjectionOpen(ctx, resolvedRequest)
		if err != nil {
			return err
		}
		if err := tg4Fail("queued_resolved_skip", open, false); err != nil {
			return err
		}
		open, err = processor.ReviewProjectionOpen(ctx, expiredRequest)
		if err != nil {
			return err
		}
		if err := tg4Fail("queued_expired_skip", open, false); err != nil {
			return err
		}
		open, err = processor.ReviewProjectionOpen(ctx, "")
		if err != nil {
			return err
		}
		return tg4Fail("queued_empty_open", open, true)
	}
	return fmt.Errorf("unknown tg4 payslip case %s", c)
}

func init() {
	tearTests = append(tearTests,
		tg4DBDef("tg4-showcard", []string{"TestAssistantShowsWaitingCard/show_asset_tap", "TestAssistantShowsWaitingCard/shown_reply", "TestAssistantShowsWaitingCard/shown_thread_reply", "TestAssistantShowsWaitingCard/tap_original_after_show", "TestAssistantShowsWaitingCard/hint_skip_refused", "TestAssistantShowsWaitingCard/finished_card", "TestAssistantShowsWaitingCard/no_waiting_card", "TestAssistantShowsWaitingCard/repeat_show_window", "TestAssistantShowsWaitingCard/second_member_copy", "TestAssistantShowsWaitingCard/expired_tap", "TestAssistantShowsWaitingCard/expired_reply", "TestAssistantShowsWaitingCard/ordinary_no_assistant_source"}, func(app *tg4PoolApp, c string) error {
			return tg4ShowCardCase(app, c)
		}),
		tg4DBDef("tg4-payslip", []string{"TestTelegramPayslipPolicyAndDateResolveWithoutWeb", "TestQueuedReviewSendSkipsResolvedProjection"}, tg4PayslipCase),
	)
}
