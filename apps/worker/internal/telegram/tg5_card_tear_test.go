package telegram

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
)

func tg5CaseCategoryTap() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	category := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 17, "🟡 Kategori belum pasti")
	sendsBefore := f.tg5SendsToChat()

	f.tg5Tap(17, "review:cat:"+category, "🟡 Kategori belum pasti")
	text, markup := f.tg5LastEdit(17)
	if !strings.HasPrefix(text, "✅ Tersimpan: Galon Isi Ulang.") || !strings.Contains(text, "Nominal: Rp23.000") || !strings.Contains(text, "Tins Mart") || !strings.Contains(markup, "Ya, ingat") || !strings.Contains(markup, "review:remember") || !strings.Contains(markup, "review:once") {
		tg5Failf("card after tap: %q %s", text, markup)
	}
	if pending := f.tg5Count(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND status='PENDING' AND payload_json->>'review_request_id'=$1`, request); pending != 0 {
		tg5Failf("the settled card still has %d pending retirements that would strip the remember choice", pending)
	}

	f.tg5Tap(17, "review:remember", text)
	text, markup = f.tg5LastEdit(17)
	if !strings.HasPrefix(text, "✅ Tersimpan: Tins Mart · Galon Isi Ulang") || !strings.Contains(text, "Diingat untuk Tins Mart") || strings.Contains(strings.ReplaceAll(markup, callbackUbah, ""), "review:") {
		tg5Failf("card after remember: %q %s", text, markup)
	}
	if sends := f.tg5SendsToChat(); sends != sendsBefore {
		tg5Failf("the review sent %d extra messages; it must settle on the card", sends-sendsBefore)
	}
	if auto := f.tg5Count(`SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND normalized_merchant_id=$2 AND default_category_id=$3 AND auto_apply`, f.household, merchant, category); auto != 1 {
		tg5Failf("remember did not store the merchant category: %d", auto)
	}
	var state string
	f.tg5Row(`SELECT state FROM review_conversation WHERE review_request_id=$1`, []any{&state}, request)
	if state != "RESOLVED" {
		tg5Failf("conversation=%s", state)
	}
	return nil
}

func tg5CaseCategoryChooserHistory() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	galon := f.tg5Id(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,'Galon Isi Ulang','galon',9) RETURNING id`, f.household)
	kopi := f.tg5Id(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,'Kopi & Camilan','kopi',8) RETURNING id`, f.household)
	gas := f.tg5Id(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,'Gas','gas',7) RETURNING id`, f.household)
	other := f.tg5Id(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,'Makan','makan',1) RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	confirmed := func(category string, amount int, daysAgo int) {
		f.tg5Exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,now()-make_interval(days=>$3),$4,$5,now())`, f.household, amount, daysAgo, merchant, category)
	}
	confirmed(kopi, 15000, 1)
	confirmed(kopi, 18000, 2)
	confirmed(galon, 34500, 10)
	confirmed(galon, 34500, 11)
	confirmed(galon, 23000, 12)
	confirmed(gas, 23000, 20)
	foreign := f.tg5Id(`INSERT INTO household(name) VALUES('foreign') RETURNING id`)
	foreignCategory := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Asing','asing') RETURNING id`, foreign)
	foreignMerchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, foreign)
	f.tg5Exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',34500,now(),$2,$3,now())`, foreign, foreignMerchant, foreignCategory)

	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',34500,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 21, "card")
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		tg5Die(err)
	}
	defer tx.Rollback(f.ctx)
	markup := categoryChooserMarkup(f.ctx, tx, request, 0)
	if markup == nil || len(markup.InlineKeyboard) < 2 {
		tg5Failf("markup=%#v", markup)
	}
	first := markup.InlineKeyboard[0]
	want := []string{"⭐ Galon Isi Ulang", "Kopi & Camilan", "Gas"}
	wantIDs := []string{galon, kopi, gas}
	if len(first) != 3 {
		tg5Failf("history row=%#v", first)
	}
	for index := range want {
		if first[index].Text != want[index] || first[index].CallbackData != "review:cat:"+wantIDs[index] {
			tg5Failf("history row[%d]=%#v, want %s", index, first[index], want[index])
		}
	}
	encoded, _ := json.Marshal(markup.InlineKeyboard[1:])
	if strings.Contains(string(encoded), galon) || strings.Contains(string(encoded), foreignCategory) || !strings.Contains(string(encoded), other) {
		tg5Failf("generic rows repeat history or leak another household: %s", encoded)
	}

	f.tg5Exec(`UPDATE transaction SET amount=23000 WHERE id=$1`, transaction)
	markup = categoryChooserMarkup(f.ctx, tx, request, 0)
	encoded, _ = json.Marshal(markup.InlineKeyboard[0])
	if strings.Contains(string(encoded), "⭐") {
		tg5Failf("an amount with two past categories must not be suggested: %s", encoded)
	}
	return nil
}

func tg5CaseIgnoreKinds() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	tg5Run("missing amount", func(t *testing.T) {
		source := f.tg5Id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.household, fmt.Sprintf("amount-%d", f.chat), []byte("amount"))
		proposal := f.tg5Id(`INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status,merchant_raw,metadata_json) VALUES($1,$2,'EXPENSE',NULL,now(),.9,'NEEDS_REVIEW','Warung',jsonb_build_object('document_id',gen_random_uuid())) RETURNING id`, f.household, source)
		item := f.tg5Id(`INSERT INTO review_item(household_id,proposal_id,review_type,status,decision) VALUES($1,$2,'MISSING_AMOUNT','OPEN','{"version":1,"reasonCode":"MISSING_AMOUNT","missingFacts":["amount"],"allowedActions":["SET_AMOUNT","IGNORE"]}'::jsonb) RETURNING id`, f.household, proposal)
		f.tg5BindCard(item, "", "MISSING_AMOUNT", "AWAITING_DETAIL", 31, "card")
		f.tg5Tap(31, "review:ignore", "card")
		var status, proposalStatus string
		f.tg5Row(`SELECT ri.status,p.proposal_status FROM review_item ri JOIN transaction_proposal p ON p.id=ri.proposal_id WHERE ri.id=$1`, []any{&status, &proposalStatus}, item)
		if status != "RESOLVED" || proposalStatus != "REJECTED" {
			tg5Failf("missing amount ignore: item=%s proposal=%s", status, proposalStatus)
		}
	})
	tg5Run("wealth observation", func(t *testing.T) {
		observation := f.tg5Id(`INSERT INTO wealth_observation(household_id,institution,account_hint,observed_value_idr) VALUES($1,'Bibit','RDPU',1500000) RETURNING id`, f.household)
		item := f.tg5Id(`INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN','{"version":1,"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","missingFacts":["wealth_snapshot_confirmation"],"allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}'::jsonb) RETURNING id`, f.household, observation)
		f.tg5BindCard(item, "", "WEALTH_OBSERVATION_CONFIRMATION", "AWAITING_DETAIL", 32, "card")
		f.tg5Tap(32, "review:ignore", "card")
		var status, observationStatus string
		f.tg5Row(`SELECT ri.status,wo.status FROM review_item ri JOIN wealth_observation wo ON wo.id=ri.wealth_observation_id WHERE ri.id=$1`, []any{&status, &observationStatus}, item)
		if status != "RESOLVED" || observationStatus != "DISMISSED" {
			tg5Failf("wealth ignore: item=%s observation=%s", status, observationStatus)
		}
	})
	tg5Run("cycle residual has no Abaikan and leaves unallocated", func(t *testing.T) {
		salarySource := f.tg5Id(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'ACME','acme',true) RETURNING id`, f.household, f.user)
		source := f.tg5Id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, f.household, fmt.Sprintf("cycle-%d", f.chat))
		salary := func(period string) string {
			paid := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1,'2025-01-01',now()) RETURNING id`, f.household)
			return f.tg5Id(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1,$4,'CONFIRMED',$5) RETURNING id`, salarySource, f.household, period, paid, source)
		}
		start, end := salary("2026-08-25"), salary("2026-09-25")
		f.tg5Exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1250000,'2026-09-01T12:00:00+07:00',now())`, f.household)
		caseID := f.tg5Id(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-08-25','2026-09-25',1250000,0,0,1250000) RETURNING id`, f.household, start, end)
		item := f.tg5Id(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','PENDING_SEND','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","decisionClass":"HUMAN_POLICY_CHOICE","missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"],"interactionMode":"POLICY_CHOICE"}'::jsonb) RETURNING id`, f.household, caseID)
		tx, err := f.pool.Begin(f.ctx)
		if err != nil {
			tg5Die(err)
		}
		if err := ProjectReviewMessage(f.ctx, tx, f.household, item, 0, 0); err != nil {
			tg5Die(err)
		}
		if err := tx.Commit(f.ctx); err != nil {
			tg5Die(err)
		}
		var text, markup, request string
		f.tg5Row(`SELECT payload_json->>'text',payload_json->'reply_markup'::text,payload_json->>'review_request_id' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, []any{&text, &markup, &request}, item)
		if !strings.Contains(text, "Sisa siklus 25 Agu–24 Sep: Rp1.250.000") || !strings.Contains(text, "Alasan: ") || strings.Contains(text, "Balas pesan ini") || strings.Contains(markup, "review:ignore") || !strings.Contains(markup, "review:leave") {
			tg5Failf("cycle card: %q %s", text, markup)
		}
		f.tg5Exec(`UPDATE review_request_recipient SET telegram_message_id=33 WHERE review_request_id=$1`, request)
		f.tg5Tap(33, "review:leave", text)
		var status, action string
		f.tg5Row(`SELECT status,COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, []any{&status, &action}, item)
		if status != "RESOLVED" || action != "LEAVE_UNALLOCATED" {
			tg5Failf("leave unallocated: status=%s action=%s", status, action)
		}
	})
	return nil
}

func tg5CaseSourceTransfer() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	account := f.tg5Id(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'BCA','BANK','FULL_LEDGER') RETURNING id`, f.household)
	candidate := f.tg5Id(`INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',500000,now()-interval '1 day') RETURNING id`, f.household, account)
	source := f.tg5Id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.household, fmt.Sprintf("xfer-%d", f.chat), []byte("xfer"))
	f.tg5Exec(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,500000,now(),'ke tabungan','INTERNAL_TRANSFER',ARRAY[$4::uuid])`, f.household, source, account, candidate)
	item := f.tg5Id(`INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"EVIDENCE_GAP","missingFacts":["transfer_relationship"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}'::jsonb) RETURNING id`, f.household, source)
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		tg5Die(err)
	}
	if err := ProjectReviewItem(f.ctx, tx, f.household, item, 0, "", f.chat); err != nil {
		tg5Die(err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		tg5Die(err)
	}
	var text, markup, request string
	f.tg5Row(`SELECT payload_json->>'text',payload_json->'reply_markup'::text,payload_json->>'review_request_id' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, []any{&text, &markup, &request}, item)
	for _, want := range []string{"review:xfer:merge:0", "review:xfer:new", "review:ignore"} {
		if !strings.Contains(markup, want) {
			tg5Failf("transfer card lacks %s: %q %s", want, text, markup)
		}
	}
	if !strings.Contains(text, "Nominal: Rp500.000") || strings.Contains(markup, candidate) {
		tg5Failf("transfer card text/markup: %q %s", text, markup)
	}
	f.tg5Exec(`UPDATE review_request_recipient SET telegram_message_id=41 WHERE review_request_id=$1`, request)
	f.tg5Tap(41, "review:xfer:merge:0", text)
	var status, candidateStatus string
	f.tg5Row(`SELECT ri.status,t.status FROM review_item ri, transaction t WHERE ri.id=$1 AND t.id=$2`, []any{&status, &candidateStatus}, item, candidate)
	if status != "RESOLVED" || candidateStatus != "CONFIRMED" {
		tg5Failf("merge: item=%s candidate=%s", status, candidateStatus)
	}
	return nil
}

func tg5CaseIncomeConfirmChange() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	income := func(messageID int64) (string, string) {
		transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',750000,now()) RETURNING id`, f.household)
		item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
		f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", messageID, "card")
		return transaction, item
	}
	confirmed, _ := income(51)
	f.tg5Tap(51, "review:confirm", "card")
	var status, kind string
	f.tg5Row(`SELECT status,type FROM transaction WHERE id=$1`, []any{&status, &kind}, confirmed)
	if status != "CONFIRMED" || kind != "INCOME" {
		tg5Failf("Benar: status=%s type=%s", status, kind)
	}
	changed, _ := income(52)
	f.tg5Tap(52, "review:change", "card")
	text, markup := f.tg5LastEdit(52)
	if !strings.Contains(markup, "review:own") || !strings.Contains(markup, "review:income") || !strings.Contains(text, "Rp750.000") {
		tg5Failf("Ubah card: %q %s", text, markup)
	}
	f.tg5Tap(52, "review:own", text)
	f.tg5Row(`SELECT status,type FROM transaction WHERE id=$1`, []any{&status, &kind}, changed)
	if status != "CONFIRMED" || kind != "TRANSFER" {
		tg5Failf("Ubah > Rekening sendiri: status=%s type=%s", status, kind)
	}
	return nil
}

func tg5CaseStaleTap() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',1000,now(),now()) RETURNING id`, f.household)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now(),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "RESOLVED", 71, "old card")
	f.tg5Exec(`UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, request)
	f.tg5Tap(71, "review:edit", "old card")
	text, markup := f.tg5LastEdit(71)
	if !strings.HasPrefix(text, "old card") || strings.Contains(markup, "review:") {
		tg5Failf("stale card kept its buttons: %q %s", text, markup)
	}
	return nil
}

func tg5CaseReopenedReview() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	category := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id,category_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now(),$2,$3) RETURNING id`, f.household, f.user, category)
	f.tg5Exec(`INSERT INTO review_item(household_id,transaction_id,review_type,status,resolved_at,decision) VALUES($1,$2,'TRANSACTION_FACTS_MISSING','RESOLVED',now(),'{"version":1,"reasonCode":"TRANSACTION_FACTS_MISSING","knownFacts":{"amount_idr":"1"},"missingFacts":["category","transaction_at"],"allowedActions":["CONFIRM_REVIEW","SET_PAY_DATE","IGNORE"]}'::jsonb)`, f.household, transaction)
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		tg5Die(err)
	}
	if err := reviewdomain.ReopenTransactionReview(f.ctx, tx, f.household, transaction); err != nil {
		tg5Die(err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		tg5Die(err)
	}
	var item, amount, raw string
	f.tg5Row(`SELECT id::text,decision->'knownFacts'->>'amount_idr' FROM review_item WHERE transaction_id=$1 AND status='OPEN'`, []any{&item, &amount}, transaction)
	if amount != "42000" {
		tg5Failf("reopened decision reused the old snapshot: amount_idr=%s", amount)
	}
	var missing, reason string
	f.tg5Row(`SELECT decision->'missingFacts'::text,review_type FROM review_item WHERE id=$1`, []any{&missing, &reason}, item)
	if missing != `["duplicate_relationship"]` || reason != "POSSIBLE_DUPLICATE" {
		tg5Failf("reopened review asks answered facts again: type=%s missing=%s", reason, missing)
	}
	f.tg5Row(`SELECT payload_json::text FROM job WHERE type='PROJECT_TELEGRAM_REVIEW' AND payload_json->>'review_item_id'=$1`, []any{&raw}, item)
	payload, err := DecodeProjectReviewPayload(json.RawMessage(raw))
	if err != nil {
		tg5Die(err)
	}
	processor := NewProcessor(f.pool, nil)
	for range 2 {
		if err := processor.ProjectReviewJob(f.ctx, payload); err != nil {
			tg5Die(err)
		}
	}
	if sends := f.tg5Count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, item); sends != 1 {
		tg5Failf("reopened review projected %d times, want once", sends)
	}
	return nil
}

func tg5CaseMultiCategoryMerchant() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	galon := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	kopi := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Kopi & Camilan','kopi') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	f.tg5Exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',15000,now(),$2,$3,now())`, f.household, merchant, kopi)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 81, "card")
	f.tg5Tap(81, "review:cat:"+galon, "card")
	text, markup := f.tg5LastEdit(81)
	if !strings.HasPrefix(text, "✅ Tersimpan: Tins Mart · Galon Isi Ulang") || strings.Contains(markup, "review:remember") || strings.Contains(text, "?") {
		tg5Failf("multi-category merchant card: %q %s", text, markup)
	}
	var state string
	f.tg5Row(`SELECT state FROM review_conversation WHERE review_request_id=$1`, []any{&state}, request)
	if state != "RESOLVED" {
		tg5Failf("conversation=%s", state)
	}
	return nil
}

func tg5CaseOutOfOrderOutcome() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	category := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 91, "card")
	f.tg5Tap(91, "review:cat:"+category, "card")
	f.tg5Tap(91, "review:once", "question")
	rows, err := f.pool.Query(f.ctx, `SELECT payload_json::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=91 ORDER BY (payload_json->>'outcome_revision')::int`, f.chat)
	if err != nil {
		tg5Die(err)
	}
	var payloads []EditPayload
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			tg5Die(err)
		}
		payload, err := DecodeEditPayload(json.RawMessage(raw))
		if err != nil {
			tg5Die(err)
		}
		payloads = append(payloads, payload)
	}
	rows.Close()
	if len(payloads) != 2 || payloads[0].OutcomeRevision != 1 || payloads[1].OutcomeRevision != 2 {
		tg5Failf("outcome edits=%+v", payloads)
	}
	bot, fake := tg5NewBotFake(func(string) (int, string) { return 200, `{"ok":true,"result":true}` })
	defer fake.close()
	processor := NewProcessor(f.pool, nil)
	for _, payload := range []EditPayload{payloads[1], payloads[0], payloads[0]} {
		if err := processor.ApplyCardOutcomeEdit(f.ctx, bot, payload); err != nil {
			tg5Die(err)
		}
	}
	calls := fake.recorded()
	if len(calls) != 1 || !strings.Contains(fmt.Sprint(calls[0].Body["text"]), "hanya dipakai") {
		tg5Failf("telegram calls=%+v; only the newest outcome may be applied", calls)
	}
	return nil
}

func tg5CaseDuplicateTap() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	category := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 95, "card")

	update := callbackUpdate(f.chat, 95, "review:edit")
	update.CallbackQuery.Message.Text = "card"
	if err := enqueueRetireButtons(f.ctx, f.pool, update, "Tidak lagi berlaku."); err != nil {
		tg5Die(err)
	}
	var early string
	f.tg5Row(`SELECT payload_json::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=95 ORDER BY created_at,id LIMIT 1`, []any{&early}, f.chat)
	earlyPayload, err := DecodeEditPayload(json.RawMessage(early))
	if err != nil || earlyPayload.OutcomeRequestID != request || earlyPayload.OutcomeRevision != 0 {
		tg5Failf("early retirement payload=%s err=%v", early, err)
	}

	f.tg5Tap(95, "review:cat:"+category, "card")
	question, _ := f.tg5LastEdit(95)
	edits := f.tg5Count(`SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=95`, f.chat)
	f.tg5Tap(95, "review:cat:"+category, question)
	f.tg5Tap(95, "review:expense", question)
	if again := f.tg5Count(`SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=95`, f.chat); again != edits {
		tg5Failf("a duplicate tap queued %d edits that would erase the remember question", again-edits)
	}
	var state string
	f.tg5Row(`SELECT state FROM review_conversation WHERE review_request_id=$1`, []any{&state}, request)
	if state != "AWAITING_MERCHANT_DECISION" {
		tg5Failf("conversation=%s", state)
	}
	bot, fake := tg5NewBotFake(nil)
	defer fake.close()
	if err := NewProcessor(f.pool, nil).ApplyCardOutcomeEdit(f.ctx, bot, earlyPayload); err != nil {
		tg5Die(err)
	}
	if calls := fake.recorded(); len(calls) != 0 {
		tg5Failf("a late retirement erased the question: %+v", calls)
	}
	f.tg5Tap(95, "review:remember", question)
	if text, markup := f.tg5LastEdit(95); !strings.Contains(text, "Diingat untuk Tins Mart") || strings.Contains(strings.ReplaceAll(markup, callbackUbah, ""), "review:") {
		tg5Failf("remember after duplicate taps: %q %s", text, markup)
	}
	return nil
}

func tg5CaseIncomingTransfer() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',300000,now()) RETURNING id`, f.household)
	decision := `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","subject":{"type":"transaction","id":"x"},"decisionClass":"DUPLICATE_AMBIGUITY","missingFacts":["duplicate_relationship","transfer_relationship"],"allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"interactionMode":"BOUNDED_CHOICE"}`
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.household, transaction, decision)
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		tg5Die(err)
	}
	if err := ProjectReviewItem(f.ctx, tx, f.household, item, 0, "", 0); err != nil {
		tg5Die(err)
	}
	if err := tx.Commit(f.ctx); err != nil {
		tg5Die(err)
	}
	var text, markup string
	f.tg5Row(`SELECT payload_json->>'text',payload_json->'reply_markup'::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, []any{&text, &markup}, item)
	if !strings.Contains(text, "Ini untuk apa?") || !strings.Contains(markup, "review:income") || !strings.Contains(markup, "review:own") || strings.Contains(markup, "review:confirm") {
		tg5Failf("incoming transfer card: %q %s", text, markup)
	}
	return nil
}

func tg5CaseClaimedRetirement() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	category := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 97, "card")
	f.tg5Tap(97, "review:cat:"+category, "card")
	var raw string
	f.tg5Row(`SELECT payload_json::text FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND payload_json->>'review_request_id'=$1`, []any{&raw}, request)
	payload, err := DecodeRetireCardPayload(json.RawMessage(strings.Replace(raw, `, "superseded_by": "card_outcome"`, "", 1)))
	if err != nil {
		tg5Failf("%v: %s", err, raw)
	}
	bot, fake := tg5NewBotFake(nil)
	defer fake.close()
	if err := NewProcessor(f.pool, nil).RetireReviewCard(f.ctx, bot, payload); err != nil {
		tg5Die(err)
	}
	if calls := fake.recorded(); len(calls) != 0 {
		tg5Failf("a claimed retirement stripped the settled card: %+v", calls)
	}
	return nil
}

func tg5CaseOutcomeExpired() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	category := f.tg5Id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Galon Isi Ulang','galon') RETURNING id`, f.household)
	merchant := f.tg5Id(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Tins Mart') RETURNING id`, f.household)
	transaction := f.tg5Id(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',23000,now(),$2) RETURNING id`, f.household, merchant)
	item := f.tg5Id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
	request := f.tg5BindCard(item, transaction, "AMBIGUOUS_CATEGORY", "AWAITING_CATEGORY", 99, "card")
	f.tg5Tap(99, "review:cat:"+category, "card")
	var raw string
	f.tg5Row(`SELECT payload_json::text FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND payload_json->>'outcome_request_id'=$1 ORDER BY created_at DESC LIMIT 1`, []any{&raw}, request)
	payload, err := DecodeEditPayload(json.RawMessage(raw))
	if err != nil {
		tg5Die(err)
	}
	f.tg5Exec(`UPDATE review_request_recipient SET delivery_status='EXPIRED' WHERE review_request_id=$1`, request)
	bot, fake := tg5NewBotFake(nil)
	defer fake.close()
	if err := NewProcessor(f.pool, nil).DeliverEdit(f.ctx, bot, "", f.household, payload); err != nil {
		tg5Die(err)
	}
	calls := fake.recorded()
	encoded, _ := json.Marshal(calls)
	if len(calls) != 1 || strings.Contains(string(encoded), "review:remember") || !strings.Contains(fmt.Sprint(calls[0].Body["text"]), "Tersimpan") {
		tg5Failf("expired copy outcome: %s", encoded)
	}
	return nil
}

func tg5CaseTransferMergeable() (err error) {
	defer tg5Recover(&err)

	f := tg5Card()
	account := f.tg5Id(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'BCA','BANK','FULL_LEDGER') RETURNING id`, f.household)
	other := f.tg5Id(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'BRI','BANK','FULL_LEDGER') RETURNING id`, f.household)
	elsewhere := f.tg5Id(`INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',500000,now()-interval '1 minute') RETURNING id`, f.household, other)
	accepted := f.tg5Id(`INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',500000,now()-interval '1 day') RETURNING id`, f.household, account)
	project := func(purpose string, candidates ...string) (string, string, string, string) {
		source := f.tg5Id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.household, fmt.Sprintf("xfer-mergeable-%s-%d", purpose, f.chat), []byte("xfer-"+purpose))
		f.tg5Exec(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,500000,now(),'ke tabungan',$4,$5::uuid[])`, f.household, source, account, purpose, candidates)
		item := f.tg5Id(`INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","decisionClass":"EVIDENCE_GAP","missingFacts":["transfer_relationship"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}'::jsonb) RETURNING id`, f.household, source)
		tx, err := f.pool.Begin(f.ctx)
		if err != nil {
			tg5Die(err)
		}
		if err := ProjectReviewItem(f.ctx, tx, f.household, item, 0, "", f.chat); err != nil {
			tg5Die(err)
		}
		if err := tx.Commit(f.ctx); err != nil {
			tg5Die(err)
		}
		var text, markup, request string
		f.tg5Row(`SELECT payload_json->>'text',payload_json->'reply_markup'::text,payload_json->>'review_request_id' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id=$1)`, []any{&text, &markup, &request}, item)
		return item, text, markup, request
	}
	item, text, markup, request := project("INTERNAL_TRANSFER", elsewhere, accepted)
	if !strings.Contains(markup, "review:xfer:merge:0") || strings.Contains(markup, "review:xfer:merge:1") || !strings.Contains(markup, "review:xfer:new") {
		tg5Failf("only the mergeable candidate gets a merge button: %s", markup)
	}
	f.tg5Exec(`UPDATE review_request_recipient SET telegram_message_id=61 WHERE review_request_id=$1`, request)
	f.tg5Tap(61, "review:xfer:merge:0", text)
	var status, acceptedStatus, elsewhereStatus string
	f.tg5Row(`SELECT (SELECT status FROM review_item WHERE id=$1),(SELECT status FROM transaction WHERE id=$2),(SELECT status FROM transaction WHERE id=$3)`, []any{&status, &acceptedStatus, &elsewhereStatus}, item, accepted, elsewhere)
	if status != "RESOLVED" || acceptedStatus != "CONFIRMED" || elsewhereStatus != "NEEDS_REVIEW" {
		tg5Failf("merge: item=%s accepted=%s elsewhere=%s", status, acceptedStatus, elsewhereStatus)
	}
	_, _, markup, _ = project("", elsewhere)
	if strings.Contains(markup, "review:xfer:merge:") || strings.Contains(markup, "review:xfer:new") || !strings.Contains(markup, "review:ignore") {
		tg5Failf("a purpose-less case with no mergeable candidate offers only dismiss: %s", markup)
	}
	return nil
}
