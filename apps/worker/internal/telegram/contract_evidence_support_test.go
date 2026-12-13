package telegram

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type evidenceSetup struct {
	onTransaction bool
	candidates    int
	noCategory    bool
	missing       []string
	knownAcct     bool
	noAccounts    bool
	accounts      []string
	wealth        []string
}

func onTransaction() contractOption {
	return func(h *contractHarness) { h.ev.onTransaction = true }
}

func withCandidates(count int) contractOption {
	return func(h *contractHarness) { h.ev.candidates = count }
}

func withoutCategory() contractOption {
	return func(h *contractHarness) { h.ev.noCategory = true }
}

func withEmailMissing(facts ...string) contractOption {
	return func(h *contractHarness) { h.ev.missing = facts }
}

func withKnownWealthAccount() contractOption {
	return func(h *contractHarness) { h.ev.knownAcct = true }
}

func withNamedAccounts(names ...string) contractOption {
	return func(h *contractHarness) { h.ev.accounts = names }
}

func withNamedWealth(names ...string) contractOption {
	return func(h *contractHarness) { h.ev.wealth = names }
}

func (h *contractHarness) openEvidenceReview() bool {
	switch h.kind {
	case "POSSIBLE_DUPLICATE", "RECEIPT_MISMATCH", "MANUAL_CORRECTION":
		h.openTransactionEvidence()
	case "CONFLICTING_EVIDENCE":
		if h.ev.onTransaction {
			h.openTransactionEvidence()
		} else {
			h.openEmailEvidence()
		}
	case "FINANCIAL_EMAIL_RESOLUTION", "FINANCIAL_EMAIL_FACTS":
		h.openEmailEvidence()
	case "WEALTH_OBSERVATION_CONFIRMATION":
		h.openWealthEvidence()
	case "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", "DOCUMENT_CLASSIFICATION":
		h.openDocumentEvidence()
	default:
		return false
	}
	return true
}

func (h *contractHarness) openTransactionEvidence() {
	h.t.Helper()
	var merchant, category string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Warung Contoh') RETURNING id`, h.f.householdID).Scan(&merchant))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND slug='makan'`, h.f.householdID).Scan(&category))
	withCategory := category
	if (h.kind == "POSSIBLE_DUPLICATE" || h.kind == "CONFLICTING_EVIDENCE") && !h.categorized {
		withCategory = ""
	}
	if h.ev.noCategory {
		withCategory = ""
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',25000,'IDR',now(),$2,NULLIF($3,'')::uuid,$4) RETURNING id`, h.f.householdID, merchant, withCategory, h.f.userID).Scan(&h.txID))
	for index := 0; index < h.ev.candidates; index++ {
		h.exec(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now()-make_interval(hours => $4::int),$2,$3,now())`, h.f.householdID, merchant, category, 3+index)
	}
	decision, ok := reviewdec.Preset(h.kind, "transaction", h.txID)
	if !ok {
		h.t.Fatalf("no preset for %s", h.kind)
	}
	tx, err := h.f.pool.Begin(h.ctx)
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, EnqueueReviewRequest(h.ctx, tx, h.txID, h.kind, h.f.chatID, 0, "Nominal: Rp25.000\nMerchant: Warung Contoh", decision))
	mustAgentTest(h.t, tx.Commit(h.ctx))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_request WHERE transaction_id=$1`, h.txID).Scan(&h.reviewID))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM review_item WHERE transaction_id=$1`, h.txID).Scan(&h.itemID))
	h.deliver()
}

func (h *contractHarness) openEmailEvidence() {
	h.t.Helper()
	stamp := testsupport.UniqueStamp()
	accounts, wealth := h.ev.accounts, h.ev.wealth
	if len(accounts) == 0 {
		accounts = []string{"Rekening A", "Rekening B"}
	}
	if len(wealth) == 0 {
		wealth = []string{"Emas Contoh", "Reksa Contoh"}
	}
	for _, name := range accounts {
		h.exec(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,$2,'BANK','FULL_LEDGER') ON CONFLICT(household_id,name) DO NOTHING`, h.f.householdID, name)
	}
	for _, name := range wealth {
		h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER')`, h.f.householdID, name)
	}
	var source, observation string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-email-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&source))
	knownAccount := ""
	if len(h.ev.missing) == 1 && h.ev.missing[0] == "wealth_account" {
		knownAccount = accounts[0]
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status,resolved_account_id) VALUES($1,$2,0,'CASH_MOVEMENT','{"amount_idr":"150000","funding_account_hint":"Rekening Utama","provider_account_hint":"Emas Digital","occurred_at":"2026-11-20T08:00:00+07:00"}'::jsonb,'REVIEW',(SELECT id FROM account WHERE household_id=$1 AND name=NULLIF($3,''))) RETURNING id`, h.f.householdID, source, knownAccount).Scan(&observation))
	decision, ok := reviewdec.Preset(h.kind, "financial_email_observation", observation)
	if !ok {
		h.t.Fatalf("no preset for %s", h.kind)
	}
	decision.SourceEventID = source
	if h.kind == "CONFLICTING_EVIDENCE" {
		decision.AllowedActions, decision.InteractionMode = []string{"IGNORE"}, reviewdec.ModeSingleField
	}
	if len(h.ev.missing) > 0 {
		decision.MissingFacts = h.ev.missing
	}
	encoded, err := decision.JSON()
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, h.f.householdID, observation, h.kind, string(encoded)).Scan(&h.itemID))
	h.caseID = observation
	h.project(h.itemID)
}

func (h *contractHarness) openWealthEvidence() {
	h.t.Helper()
	wealth := h.ev.wealth
	if len(wealth) == 0 {
		wealth = []string{"Emas Contoh", "Reksa Contoh"}
	}
	var known string
	for _, name := range wealth {
		var id string
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,'ASSET','GOLD','OTHER') RETURNING id`, h.f.householdID, name).Scan(&id))
		if known == "" {
			known = id
		}
	}
	var observation string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO wealth_observation(household_id,institution,account_hint,observed_value_idr,observed_date,status) VALUES($1,'Bank Contoh','Emas Digital',15000000,'2026-11-20','PENDING') RETURNING id`, h.f.householdID).Scan(&observation))
	decision, _ := reviewdec.Preset(h.kind, "wealth_observation", observation)
	decision.KnownFacts["observed_value_idr"] = "15000000"
	decision.KnownFacts["institution"] = "Bank Contoh"
	decision.KnownFacts["account_hint"] = "Emas Digital"
	if h.ev.knownAcct {
		decision.KnownFacts["wealth_account"] = known
	}
	encoded, err := decision.JSON()
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, h.f.householdID, observation, h.kind, string(encoded)).Scan(&h.itemID))
	h.caseID = observation
	h.project(h.itemID)
}

func (h *contractHarness) openDocumentEvidence() {
	h.t.Helper()
	stamp := testsupport.UniqueStamp()
	var image, attachment, document string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-document-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&image))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("contract/%d.png", stamp)).Scan(&attachment))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT','NEEDS_REVIEW') RETURNING id`, h.f.householdID, image, attachment).Scan(&document))
	decision, _ := reviewdec.Preset(h.kind, "document", document)
	decision.SourceEventID = image
	encoded, err := decision.JSON()
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,'OPEN',$5::jsonb) RETURNING id`, h.f.householdID, image, document, h.kind, string(encoded)).Scan(&h.itemID))
	h.imageID, h.caseID = image, document
	h.project(h.itemID)
}

func (h *contractHarness) wantItemResolution(action string) {
	h.t.Helper()
	var got string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, h.itemID).Scan(&got))
	if got != action {
		h.t.Fatalf("review item resolution = %q, want %q", got, action)
	}
}

func (h *contractHarness) openOtherCard() {
	h.t.Helper()
	var merchant string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Toko Lain') RETURNING id`, h.f.householdID).Scan(&merchant))
	var other string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',9000,'IDR',now(),$2,$3) RETURNING id`, h.f.householdID, merchant, h.f.userID).Scan(&other))
	tx, err := h.f.pool.Begin(h.ctx)
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, EnqueueReviewRequest(h.ctx, tx, other, "AMBIGUOUS_CATEGORY", h.f.chatID, 0, "Nominal: Rp9.000"))
	mustAgentTest(h.t, tx.Commit(h.ctx))
	h.deliver()
}

func (h *contractHarness) openOtherDateCard() {
	h.t.Helper()
	var category string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND slug='makan'`, h.f.householdID).Scan(&category))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',9000,'IDR',now(),$2,$3) RETURNING id`, h.f.householdID, category, h.f.userID).Scan(&h.otherTxID))
	tx, err := h.f.pool.Begin(h.ctx)
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, EnqueueReviewRequest(h.ctx, tx, h.otherTxID, "MISSING_TRANSACTION_DATE", h.f.chatID, 0, "Nominal: Rp9.000"))
	mustAgentTest(h.t, tx.Commit(h.ctx))
	h.deliver()
}

func (h *contractHarness) seedTap(chat, messageID int64, text, data string) string {
	h.t.Helper()
	update := callbackUpdate(chat, messageID, data)
	update.CallbackQuery.Message.Text = text
	raw, err := json.Marshal(update)
	mustAgentTest(h.t, err)
	return h.f.seedSourceEvent(h.ctx, h.t, fmt.Sprintf("contract-tap-%d", nextMessageID()), raw)
}

func (h *contractHarness) answerTogether(label string) {
	h.t.Helper()
	var sources []string
	for _, chat := range h.chats() {
		messageID, text, buttons := h.card(chat)
		for _, button := range buttons {
			if strings.HasPrefix(button, label+"|") {
				sources = append(sources, h.seedTap(chat, messageID, text, strings.TrimPrefix(button, label+"|")))
			}
		}
	}
	if len(sources) != 2 {
		h.t.Fatalf("two copies of the card should offer %q, got %d", label, len(sources))
	}
	errs := make(chan error, len(sources))
	for _, source := range sources {
		go func() { errs <- h.p.Process(h.ctx, source) }()
	}
	for range sources {
		mustAgentTest(h.t, <-errs)
	}
	h.absorb()
	h.deliver()
}

const (
	longAccountName = "Rekening Tabungan Bersama Keluarga Besar"
	longWealthName  = "Emas Digital Simpanan Jangka Panjang Keluarga"
	dupKind         = "POSSIBLE_DUPLICATE"
	qualityKind     = "RECEIPT_MISMATCH"
	fixKind         = "MANUAL_CORRECTION"
	emailKind       = "FINANCIAL_EMAIL_RESOLUTION"
	factsEmail      = "FINANCIAL_EMAIL_FACTS"
	conflict        = "CONFLICTING_EVIDENCE"
	wealthKind      = "WEALTH_OBSERVATION_CONFIRMATION"
	readKind        = "DOCUMENT_EXTRACTION_LOW_CONFIDENCE"
	classKind       = "DOCUMENT_CLASSIFICATION"
)

func (h *contractHarness) wantObservation(status, account, wealth string) {
	h.t.Helper()
	var gotStatus, gotAccount, gotWealth string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT fo.status,COALESCE(a.name,''),COALESCE(w.name,'') FROM financial_email_observation fo
		LEFT JOIN account a ON a.id=fo.resolved_account_id LEFT JOIN wealth_account w ON w.id=fo.resolved_wealth_account_id WHERE fo.id=$1`, h.caseID).Scan(&gotStatus, &gotAccount, &gotWealth))
	if gotStatus != status || gotAccount != account || gotWealth != wealth {
		h.t.Fatalf("observation = %s / %q / %q, want %s / %q / %q", gotStatus, gotAccount, gotWealth, status, account, wealth)
	}
}

func (h *contractHarness) wantProcessEmailJobs(want int) {
	h.t.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=(SELECT source_event_id::text FROM financial_email_observation WHERE id=$1)`, want, h.caseID)
}

func (h *contractHarness) wantWealth(status, account string) {
	h.t.Helper()
	var gotStatus, gotAccount string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT wo.status,COALESCE(w.name,'') FROM wealth_observation wo LEFT JOIN wealth_account w ON w.id=wo.resolved_wealth_account_id WHERE wo.id=$1`, h.caseID).Scan(&gotStatus, &gotAccount))
	if gotStatus != status || gotAccount != account {
		h.t.Fatalf("wealth observation = %s / %q, want %s / %q", gotStatus, gotAccount, status, account)
	}
	h.wantJobs(`SELECT count(*) FROM transaction WHERE household_id=$1 AND amount=15000000`, 0, h.f.householdID)
}

func (h *contractHarness) wantReprocessJobs(want int) {
	h.t.Helper()
	h.wantJobs(`SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1`, want, h.caseID)
}

func (h *contractHarness) wantSource(status string) {
	h.t.Helper()
	var got string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, h.imageID).Scan(&got))
	if got != status {
		h.t.Fatalf("source event = %s, want %s", got, status)
	}
}
