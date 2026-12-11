package telegram

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/analyticscore"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func tg3SeedEvidence(f *tg3Fixture, label string, amount, merchant string, messageID int64, link bool) (docID, srcID, txID string, err error) {
	ctx := f.ctx
	if err := f.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED',NULLIF($4::bigint,0),CASE WHEN $4::bigint>0 THEN $5::bigint END) RETURNING id`,
		f.householdID, fmt.Sprintf("tg3-ev-%s-%d", label, f.stamp), []byte(fmt.Sprintf("tg3-ev-%s-%d", label, f.stamp)), messageID, f.chatA).Scan(&srcID); err != nil {
		return "", "", "", err
	}
	payload, merr := json.Marshal(map[string]any{"caption": "", "telegram_user_id": f.chatA})
	if merr != nil {
		return "", "", "", merr
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2)`, srcID, string(payload)); err != nil {
		return "", "", "", err
	}
	var attID string
	if err := f.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`,
		f.householdID, []byte(fmt.Sprintf("tg3-hash-%s-%d", label, f.stamp)), fmt.Sprintf("tg3/%s-%d.jpg", label, f.stamp)).Scan(&attID); err != nil {
		return "", "", "", err
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','EXTRACTED') RETURNING id`,
		f.householdID, srcID, attID).Scan(&docID); err != nil {
		return "", "", "", err
	}
	if amount != "" {
		if _, err := f.pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,merchant_raw,description,confidence,proposal_status) VALUES($1,$2,'EXPENSE',$3,now(),$4,'belanja',0.9,'NEEDS_REVIEW')`,
			f.householdID, srcID, amount, merchant); err != nil {
			return "", "", "", err
		}
	}
	if link {
		var catID string
		if err := f.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, f.householdID, "Dining "+label, "dining-"+label+"-tg3").Scan(&catID); err != nil {
			return "", "", "", err
		}
		if err := f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,'IDR',now(),$3,$4,now()) RETURNING id`,
			f.householdID, amount, catID, f.userA).Scan(&txID); err != nil {
			return "", "", "", err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT_IMAGE')`, txID, srcID); err != nil {
			return "", "", "", err
		}
	}
	return docID, srcID, txID, nil
}

func tg3MergeDispute(f *tg3Fixture, docID, srcID, txID string) error {
	ctx := f.ctx
	if _, err := f.pool.Exec(ctx, `UPDATE document SET document_type='EWALLET_SCREENSHOT' WHERE id=$1`, docID); err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `UPDATE transaction_proposal SET proposal_status='MERGED',proposal_key='row-001',metadata_json=jsonb_build_object('document_id',$2::uuid,'row_index',0,'date_known',true,'matched_transaction_id',$3::uuid,'match_score',.95) WHERE source_event_id=$1`, srcID, docID, txID); err != nil {
		return err
	}
	_, err := f.pool.Exec(ctx, `UPDATE transaction_evidence SET evidence_type='TRANSACTION_SCREENSHOT',metadata_json=jsonb_build_object('proposal_id',(SELECT id FROM transaction_proposal WHERE source_event_id=$1)) WHERE source_event_id=$1`, srcID)
	return err
}

func tg3DisputeModel() *capturingGateway {
	return &capturingGateway{respond: func(call int, request gateway.AgentRequest) gateway.AgentResponse {
		if call == 0 {
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "dispute", Name: "dispute_evidence_link", Arguments: []byte(`{}`)}}}
		}
		return gateway.AgentResponse{Text: "Koreksi menunggu konfirmasi."}
	}}
}

var tg3TurnSeq int64

func tg3RunTurn(f *tg3Fixture, p *Processor, text string, replyTo int64, fromID int64) (string, error) {
	ctx := f.ctx
	tg3TurnSeq++
	upd := telegramUpdate{}
	upd.Message.From.ID = fromID
	upd.Message.Chat.ID = f.chatA
	upd.Message.Text = text
	upd.Message.MessageID = 9000 + tg3TurnSeq
	if replyTo != 0 {
		upd.Message.ReplyToMessage = &struct {
			MessageID int64 `json:"message_id"`
		}{MessageID: replyTo}
	}
	raw, err := json.Marshal(upd)
	if err != nil {
		return "", err
	}
	srcID, err := tg3Row(ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`,
		f.householdID, fmt.Sprintf("tg3-turn-%d-%d", f.stamp, tg3TurnSeq), []byte(fmt.Sprintf("tg3-turn-%d-%d", f.stamp, tg3TurnSeq)))
	if err != nil {
		return "", err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, srcID, string(raw)); err != nil {
		return "", err
	}
	return srcID, p.ProcessAgent(ctx, srcID)
}

func tg3EvidenceFixture(f *tg3Fixture) agentIntegrationFixture {
	return agentIntegrationFixture{
		pool: f.pool, householdID: f.householdID, userID: f.userA, chatID: f.chatA,
		update: func() telegramUpdate {
			u := telegramUpdate{}
			u.Message.From.ID = f.chatA
			u.Message.Chat.ID = f.chatA
			u.Message.MessageID = 1
			return u
		}(),
	}
}

func tg3DisputeCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	evF := tg3EvidenceFixture(f)
	switch name {
	case "staged-review-only":
		docID, srcID, txID, err := tg3SeedEvidence(f, "a", "7500", "Test Merchant", 101, true)
		if err != nil {
			return err
		}
		if err := tg3MergeDispute(f, docID, srcID, txID); err != nil {
			return err
		}
		model := tg3DisputeModel()
		p := evidenceTurnProcessor(evF, model)
		confirmedBefore, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.householdID)
		if err != nil {
			return err
		}
		if _, err := tg3RunTurn(f, p, "tapi ini transaksi baru", 101, f.chatA); err != nil {
			return err
		}
		if !model.toolNames(0)["dispute_evidence_link"] {
			return fmt.Errorf("evidence-bound catalog omitted dispute tool: %v", model.toolNames(0))
		}
		after, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.householdID)
		if err != nil {
			return err
		}
		if after != confirmedBefore {
			return fmt.Errorf("dispute confirmed %d transaction(s) without human button", after-confirmedBefore)
		}
		n, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, f.householdID)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("staged transactions = %d, want exactly one NEEDS_REVIEW", n)
		}
		proposal, err := tg3Row(ctx, f.pool, `SELECT proposal_status FROM transaction_proposal WHERE source_event_id=$1`, srcID)
		if err != nil {
			return err
		}
		if proposal != "MERGED" {
			return fmt.Errorf("original proposal mutated to %s", proposal)
		}
		n, err = tg3Count(ctx, f.pool, `SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND decision->'decisionProvenance'->>'evidence_link_dispute'='true' AND status IN ('OPEN','PENDING_SEND')`, f.householdID)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("dispute review items = %d, want 1", n)
		}
		var markup string
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(string_agg(payload_json->>'reply_markup',' '),'') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE household_id=$1)`, f.householdID).Scan(&markup); err != nil {
			return err
		}
		if !strings.Contains(markup, "review:dispute:confirm") || strings.Contains(markup, "review:dup:") {
			return fmt.Errorf("dispute card must offer only dispute buttons: %s", markup)
		}
		if _, err := tg3RunTurn(f, p, "tapi ini transaksi baru", 101, f.chatA); err != nil {
			return err
		}
		n, err = tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, f.householdID)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("retried dispute staged %d transactions", n)
		}
		return nil
	case "null-chat-authorizes":
		docID, srcID, txID, err := tg3SeedEvidence(f, "a", "7500", "Test Merchant", 101, true)
		if err != nil {
			return err
		}
		if err := tg3MergeDispute(f, docID, srcID, txID); err != nil {
			return err
		}
		p := evidenceTurnProcessor(evF, tg3DisputeModel())
		srcUsed, err := tg3RunTurn(f, p, "tapi ini transaksi baru", 101, f.chatA)
		if err != nil {
			return err
		}
		n, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM source_event WHERE id=$1 AND telegram_chat_id IS NULL AND source_type='TELEGRAM_TEXT'`, srcUsed)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("fixture no longer mirrors production text intake (chat id must be NULL)")
		}
		var status string
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(public_context_json->>'status','') FROM telegram_conversation_turn WHERE source_event_id=$1 AND tool_name='dispute_evidence_link'`, srcUsed).Scan(&status); err != nil {
			return err
		}
		if status != "EVIDENCE_DISPUTE_STAGED" {
			return fmt.Errorf("dispute tool status = %q, want EVIDENCE_DISPUTE_STAGED", status)
		}
		n, err = tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, f.householdID)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("staged transactions = %d, want 1", n)
		}
		return nil
	case "refuses-unlinked-other":
		docID, srcID, txID, err := tg3SeedEvidence(f, "a", "7500", "Test Merchant", 101, true)
		if err != nil {
			return err
		}
		if err := tg3MergeDispute(f, docID, srcID, txID); err != nil {
			return err
		}
		strangerFrom := f.chatA + 7777777
		strangerSrc, err := tg3RunTurn(f, evidenceTurnProcessor(evF, tg3DisputeModel()), "tapi ini transaksi baru", 101, strangerFrom)
		if err != nil {
			return err
		}
		n, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM source_event WHERE id=$1 AND processing_status='IGNORED'`, strangerSrc)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("stranger turn was not ignored (source %s)", strangerSrc)
		}
		other, err := tg3Open2(f)
		if err != nil {
			return err
		}
		otherF := tg3EvidenceFixture(&tg3Fixture{pool: other.pool, householdID: other.hh, userA: other.user, chatA: other.chat, stamp: other.stamp, ctx: ctx})
		otherSrc, err := tg3RunTurn(&tg3Fixture{pool: other.pool, householdID: other.hh, userA: other.user, chatA: other.chat, stamp: other.stamp, ctx: ctx}, evidenceTurnProcessor(otherF, tg3DisputeModel()), "tapi ini transaksi baru", 101, other.chat)
		if err != nil {
			return err
		}
		n, err = tg3Count(ctx, other.pool, `SELECT count(*) FROM transaction WHERE household_id=$1`, other.hh)
		if err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("other household staged %d transactions from foreign evidence (source %s)", n, otherSrc)
		}
		n, err = tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, f.householdID)
		if err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("refused disputes staged %d transactions", n)
		}
		proposal, err := tg3Row(ctx, f.pool, `SELECT proposal_status FROM transaction_proposal WHERE source_event_id=$1`, srcID)
		if err != nil {
			return err
		}
		if proposal != "MERGED" {
			return fmt.Errorf("original proposal mutated to %s", proposal)
		}
		return nil
	}
	return fmt.Errorf("unknown dispute case %q", name)
}

type tg3Other struct {
	pool  *pgxpool.Pool
	hh    string
	user  string
	chat  int64
	stamp int64
}

func tg3Open2(f *tg3Fixture) (*tg3Other, error) {
	stamp := time.Now().UnixNano() + 99
	chat := stamp
	var hh, user string
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg3 other %d", stamp)).Scan(&hh); err != nil {
		return nil, err
	}
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Other','unused') RETURNING id`, fmt.Sprintf("tg3-other-%d@example.test", stamp)).Scan(&user); err != nil {
		return nil, err
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hh, user); err != nil {
		return nil, err
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, hh, user); err != nil {
		return nil, err
	}
	return &tg3Other{pool: f.pool, hh: hh, user: user, chat: chat, stamp: stamp}, nil
}

func tg3RecordForRef(f *tg3Fixture, sourceID string, upd telegramUpdate, amount, merchant string) (agentToolResult, error) {
	ctx := f.ctx
	p := NewProcessor(f.pool, nil)
	state := &agentState{
		SourceEventID: sourceID,
		HouseholdID:   f.householdID,
		Update:        upd,
		Now:           time.Now().In(jakartaLocation()),
		ModelPhases:   1,
	}
	state.Update.Message.Text = merchant + " " + amount + " hari ini"
	result, synthesize, err := p.agentRecordTransaction(ctx, state, gateway.ToolCall{CallID: "record-" + amount, Name: "record_transaction"}, map[string]any{
		"type":                "EXPENSE",
		"amount_idr":          amount,
		"merchant":            merchant,
		"category_slug":       "dining",
		"description":         "makan",
		"note":                nil,
		"date_reference":      "TODAY",
		"date_provenance":     "USER_STATED",
		"explicit_date":       nil,
		"local_time":          "12:30",
		"ambiguous":           false,
		"confidence":          1.0,
		"category_confidence": 1.0,
	}, gateway.Metadata{Model: "test-model"})
	if err != nil {
		return result, err
	}
	if synthesize || result.Status != "CONFIRMED" {
		return result, fmt.Errorf("record transaction synthesize=%v result=%+v", synthesize, result)
	}
	if len(result.References) != 1 {
		return result, fmt.Errorf("record transaction refs=%+v, want exactly one", result.References)
	}
	ref, _ := result.Mutation["ref"].(string)
	if ref == "" || ref != result.References[0].Ref || ref == "tx_1" || !strings.HasPrefix(ref, "a") {
		return result, fmt.Errorf("record transaction ref=%q references=%+v", ref, result.References)
	}
	return result, nil
}

func tg3RefCase(f *tg3Fixture, name string) error {
	ctx := f.ctx
	switch name {
	case "scoped-across-turns":
		if _, err := f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining')`, f.householdID); err != nil {
			return err
		}
		src1, upd1, _, err := tg3AgentSetup(f, "ref1")
		if err != nil {
			return err
		}
		first, err := tg3RecordForRef(f, src1, upd1, "83000", "Gacoan")
		if err != nil {
			return err
		}
		firstRef := first.References[0].Ref
		firstTx, err := tg3Row(ctx, f.pool, `SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TELEGRAM_TEXT' LIMIT 1`, src1)
		if err != nil {
			return err
		}
		src2, err := tg3Row(ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, f.householdID, fmt.Sprintf("tg3-ref-second-%d", time.Now().UnixNano()), []byte(fmt.Sprintf("tg3-ref-second-%d", time.Now().UnixNano())))
		if err != nil {
			return err
		}
		upd2 := upd1
		upd2.Message.MessageID = 2
		second, err := tg3RecordForRef(f, src2, upd2, "91000", "Bakmi")
		if err != nil {
			return err
		}
		secondRef := second.References[0].Ref
		if firstRef == secondRef {
			return fmt.Errorf("cross-turn refs collided: %q", firstRef)
		}
		secondTx, err := tg3Row(ctx, f.pool, `SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TELEGRAM_TEXT' LIMIT 1`, src2)
		if err != nil {
			return err
		}
		p := NewProcessor(f.pool, nil)
		r1, err := p.resolveTransactionReference(ctx, f.householdID, upd2, firstRef)
		if err != nil {
			return err
		}
		r2, err := p.resolveTransactionReference(ctx, f.householdID, upd2, secondRef)
		if err != nil {
			return err
		}
		if r1 != firstTx || r2 != secondTx {
			return fmt.Errorf("scoped ref resolution first=%s/%s second=%s/%s", r1, firstTx, r2, secondTx)
		}
		legacy, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM telegram_turn_reference r JOIN telegram_conversation_turn t ON t.id=r.turn_id WHERE t.source_event_id IN ($1,$2) AND r.ref_key='tx_1'`, src1, src2)
		if err != nil {
			return err
		}
		if legacy != 0 {
			return fmt.Errorf("recorded transaction created %d legacy tx_1 refs", legacy)
		}
		return nil
	case "rollback-atomic":
		srcID, upd, _, err := tg3AgentSetup(f, "ref-atomic")
		if err != nil {
			return err
		}
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			return err
		}
		var txID string
		if err := tx.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',42000,'IDR',now(),'atomic ref test',$2,now()) RETURNING id`, f.householdID, f.userA).Scan(&txID); err != nil {
			tx.Rollback(ctx)
			return err
		}
		refs, err := persistAgentTransactionReferencesTx(ctx, tx, f.householdID, srcID, upd, "p1r0", []string{txID})
		if err != nil {
			tx.Rollback(ctx)
			return err
		}
		if len(refs) != 1 {
			tx.Rollback(ctx)
			return fmt.Errorf("refs=%+v, want one", refs)
		}
		if err := tx.Rollback(ctx); err != nil {
			return err
		}
		txCount, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM transaction WHERE id=$1`, txID)
		if err != nil {
			return err
		}
		refCount, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM telegram_turn_reference WHERE ref_key=$1`, refs[0].Ref)
		if err != nil {
			return err
		}
		if txCount != 0 || refCount != 0 {
			return fmt.Errorf("rollback left transaction=%d ref=%d", txCount, refCount)
		}
		return nil
	}
	return fmt.Errorf("unknown ref case %q", name)
}

func tg3AnalyticsCase(f *tg3Fixture, name string) error {
	if name != "legacy-cycle" {
		return fmt.Errorf("unknown analytics case %q", name)
	}
	ctx := f.ctx
	now := time.Date(2026, 9, 10, 12, 0, 0, 0, jakartaLocation())
	state := &agentState{SourceEventID: "tg3-analytics-src", HouseholdID: f.householdID, Now: now}
	state.Analytics = analyticscore.NewSession(f.pool, f.householdID, now, state.SourceEventID)
	var salary string
	if err := f.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture salary','fixture salary',true) RETURNING id`, f.householdID, f.userA).Scan(&salary); err != nil {
		return err
	}
	for _, date := range []string{"2026-08-01", "2026-09-01"} {
		salSrc, err := tg3Row(ctx, f.pool, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, f.householdID, fmt.Sprintf("tg3-sal-%d-%s", f.stamp, date), []byte(fmt.Sprintf("tg3-sal-%d-%s", f.stamp, date)))
		if err != nil {
			return err
		}
		var income string
		if err := f.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now()) RETURNING id`, f.householdID, date).Scan(&income); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,10000000,$4,'CONFIRMED',$5)`, salary, f.householdID, date, income, salSrc); err != nil {
			return err
		}
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO category(household_id,name,slug) SELECT $1,'Fixture '||n,'fixture-'||n||'-tg3' FROM generate_series(1,21) n`, f.householdID); err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,category_id) SELECT $1,CASE WHEN slug LIKE 'fixture-21%' THEN 'REFUND' ELSE 'EXPENSE' END,'CONFIRMED',CASE WHEN slug LIKE 'fixture-21%' THEN 200 ELSE 100 END,'2026-09-01T00:00:00+07:00',now(),id FROM category WHERE household_id=$1`, f.householdID); err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',300,'2026-08-31T23:59:59+07:00',now()),($1,'EXPENSE','CONFIRMED',9999999,'2026-09-11T00:00:00+07:00',now()),($1,'EXPENSE','NEEDS_REVIEW',9999999,'2026-09-01T00:00:00+07:00',NULL)`, f.householdID); err != nil {
		return err
	}
	otherHH, err := tg3Row(ctx, f.pool, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg3 analytics foreign %d", f.stamp))
	if err != nil {
		return err
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',9999999,'2026-09-01T00:00:00+07:00',now())`, otherHH); err != nil {
		return err
	}
	p := NewProcessor(f.pool, nil)
	for _, tc := range []struct{ period, from, to, expense string }{
		{"CURRENT_CYCLE", "2026-09-01T00:00:00+07:00", "2026-09-11T00:00:00+07:00", "1800"},
		{"PREVIOUS_CYCLE", "2026-08-01T00:00:00+07:00", "2026-09-01T00:00:00+07:00", "300"},
	} {
		result, err := p.executeAgentRead(ctx, state, gateway.ToolCall{Name: "query_cashflow"}, map[string]any{"period": tc.period}, "fixture")
		if err != nil {
			return err
		}
		period, ok := result.Facts["period"].(map[string]any)
		if !ok {
			return fmt.Errorf("%s: period facts missing: %+v", tc.period, result.Facts)
		}
		if period["from"] != tc.from || period["to_exclusive"] != tc.to || result.Facts["income_idr"] != "10000000" || result.Facts["expense_idr"] != tc.expense {
			return fmt.Errorf("%s: %+v", tc.period, result.Facts)
		}
	}
	result, err := p.executeAgentRead(ctx, state, gateway.ToolCall{Name: "query_spending"}, map[string]any{"period": "CURRENT_CYCLE"}, "fixture")
	if err != nil {
		return err
	}
	items, ok := result.Facts["categories"].([]map[string]any)
	if !ok {
		return fmt.Errorf("breakdown categories missing: %+v", result.Facts)
	}
	if len(items) != 20 || items[0]["amount_idr"] != "-200" || result.Facts["total_categories"] != 21 || result.Facts["net_expense_idr"] != "1800" || result.Facts["truncated"] != true {
		return fmt.Errorf("breakdown=%+v", result.Facts)
	}
	return nil
}

func tg3ObservationCase(f *tg3Fixture, name string) error {
	if name != "no-transaction-buttons" {
		return fmt.Errorf("unknown observation case %q", name)
	}
	ctx := f.ctx
	srcID, _, _, err := tg3AgentSetup(f, "observation-transfer")
	if err != nil {
		return err
	}
	var observation, item string
	if err := f.pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'CASH_MOVEMENT','{}','REVIEW') RETURNING id`, f.householdID, srcID).Scan(&observation); err != nil {
		return err
	}
	decision, ok := reviewdec.Preset("TRANSFER_CLASSIFICATION", "financial_email_observation", observation)
	if !ok {
		return fmt.Errorf("preset TRANSFER_CLASSIFICATION not found")
	}
	encoded, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN',$3) RETURNING id`, f.householdID, observation, encoded).Scan(&item); err != nil {
		return err
	}
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := ProjectReviewItem(ctx, tx, f.householdID, item, 0, "", f.chatA); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	requests, err := tg3Count(ctx, f.pool, `SELECT count(*) FROM review_request WHERE review_item_id=$1`, item)
	if err != nil {
		return err
	}
	if requests != 0 {
		return fmt.Errorf("observation-backed transfer produced %d transaction-only Telegram projections", requests)
	}
	var open, transactions int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM review_item WHERE id=$1 AND status='OPEN'),(SELECT count(*) FROM transaction WHERE household_id=$2)`, item, f.householdID).Scan(&open, &transactions); err != nil {
		return err
	}
	if open != 1 || transactions != 0 {
		return fmt.Errorf("canonical review=%d transactions=%d; Web review must survive without manufactured transaction", open, transactions)
	}
	return nil
}

func init() {
	tearTests = append(tearTests, tg3DBDef("tg3-evidence-dispute", []string{
		"staged-review-only", "null-chat-authorizes", "refuses-unlinked-other",
	}, tg3DisputeCase))
	tearTests = append(tearTests, tg3DBDef("tg3-agent-reference", []string{
		"scoped-across-turns", "rollback-atomic",
	}, tg3RefCase))
	tearTests = append(tearTests, tg3DBDef("tg3-analytics-calculation", []string{
		"legacy-cycle",
	}, tg3AnalyticsCase))
	tearTests = append(tearTests, tg3DBDef("tg3-observation-transfer", []string{
		"no-transaction-buttons",
	}, tg3ObservationCase))
}
