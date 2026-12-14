package telegram

import (
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

const (
	bankKind     = "UNKNOWN_BANK_TEMPLATE"
	amountKind   = "MISSING_AMOUNT"
	dateKind     = "MISSING_TRANSACTION_DATE"
	factsKind    = "TRANSACTION_FACTS_MISSING"
	purposeKind  = "UNKNOWN_PURPOSE"
	bankQueued   = `SELECT count(*) FROM job WHERE type='COMPLETE_BANK_REVIEW' AND payload_json->>'review_id'=$1`
	bankAmountOK = "✅ Nominal Rp54.000 diterima."
)

func withUnlinkedBank() contractOption {
	return func(h *contractHarness) { h.unlinked = true }
}

func withKnownBankAmount() contractOption {
	return func(h *contractHarness) { h.knownAmount = true }
}

func withCategory() contractOption {
	return func(h *contractHarness) { h.categorized = true }
}

func withMissingFacts(facts ...string) contractOption {
	return func(h *contractHarness) { h.missingFacts = facts }
}

func withKnownBankFacts() contractOption {
	return func(h *contractHarness) { h.knownAmount, h.knownTime = true, true }
}

func (h *contractHarness) openBank() {
	h.t.Helper()
	stamp := testsupport.UniqueStamp()
	var listener, source string
	account := ""
	for _, name := range []string{"Rekening A", "Rekening B"} {
		var id string
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,$2,'BANK','FULL_LEDGER') ON CONFLICT(household_id,name) DO UPDATE SET name=excluded.name RETURNING id`, h.f.householdID, name).Scan(&id))
		if account == "" {
			account = id
		}
	}
	linked := account
	if h.unlinked {
		linked = ""
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT COALESCE((SELECT id::text FROM bank_email_listener WHERE household_id=$1 AND sender_address='notifikasi@bank.example.test'),'')`, h.f.householdID).Scan(&listener))
	if listener == "" {
		mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO bank_email_listener(household_id,bank_name,sender_address,account_id,created_by_user_id) VALUES($1,'Bank Contoh','notifikasi@bank.example.test',NULLIF($2,'')::uuid,$3) RETURNING id`, h.f.householdID, linked, h.f.userID).Scan(&listener))
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-bank-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&source))
	h.exec(`INSERT INTO bank_email_event(source_event_id,listener_id,observed_sender,message_id,subject,email_date,body) VALUES($1,$2,'notifikasi@bank.example.test',$3,E'Info  rekening\nbaru','',  'isi email')`, source, listener, fmt.Sprintf("msg-%d", stamp))
	output := `{"kind":"OTHER"}`
	if h.knownAmount {
		output = `{"kind":"TRANSACTION","amount_idr":"54000"}`
	}
	if h.knownTime {
		output = `{"kind":"UNKNOWN","amount_idr":"54000","transaction_at":"2026-11-25T08:07:00Z"}`
	}
	h.exec(`INSERT INTO bank_email_extraction(source_event_id,listener_id,protocol,tool_schema_version,output_json,validation_status) VALUES($1,$2,'native_tool','v1',$3::jsonb,'VALID')`, source, listener, output)
	decision, _ := reviewdec.Preset(bankKind, "source_event", source)
	encoded, err := decision.JSON()
	mustAgentTest(h.t, err)
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_BANK_TEMPLATE','OPEN',$3::jsonb) RETURNING id`, h.f.householdID, source, string(encoded)).Scan(&h.itemID))
	h.project(h.itemID)
}

func (h *contractHarness) openProposalAmount() {
	h.t.Helper()
	stamp := testsupport.UniqueStamp()
	var image, attachment, document, proposal, category string
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `SELECT id FROM category WHERE household_id=$1 AND slug='makan'`, h.f.householdID).Scan(&category))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, h.f.householdID, fmt.Sprintf("contract-amount-%d", stamp), []byte(fmt.Sprint(stamp))).Scan(&image))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, h.f.householdID, []byte(fmt.Sprint(stamp)), fmt.Sprintf("contract/%d.png", stamp)).Scan(&attachment))
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'BANK_TRANSACTION_SCREENSHOT','NEEDS_REVIEW') RETURNING id`, h.f.householdID, image, attachment).Scan(&document))
	candidate := ""
	if h.txType != "INCOME" {
		candidate = category
	}
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,category_candidate_id,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-001',$3,NULL,'IDR',now()-interval '2 hours','Toko Contoh',NULLIF($4,'')::uuid,.9,'NEEDS_REVIEW',jsonb_build_object('document_id',$5::uuid,'row_index',0,'date_known',true,'direction','OUT')) RETURNING id`, h.f.householdID, image, h.txType, candidate, document).Scan(&proposal))
	decision := `{"version":1,"reasonCode":"MISSING_AMOUNT","decisionClass":"EVIDENCE_GAP","interactionMode":"SINGLE_FIELD","knownFacts":{},"missingFacts":["amount"],"allowedActions":["SET_AMOUNT","IGNORE"]}`
	mustAgentTest(h.t, h.f.pool.QueryRow(h.ctx, `INSERT INTO review_item(household_id,proposal_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,$4,'MISSING_AMOUNT','OPEN',$5::jsonb) RETURNING id`, h.f.householdID, proposal, image, document, decision).Scan(&h.itemID))
	h.project(h.itemID)
}

func (h *contractHarness) wantBankQueued(want int, amount string) {
	h.t.Helper()
	h.wantJobs(bankQueued, want, h.itemID)
	if want > 0 && amount != "" {
		h.wantJobs(`SELECT count(*) FROM job WHERE type='COMPLETE_BANK_REVIEW' AND payload_json->>'review_id'=$1 AND payload_json->>'amount_idr'=$2 AND payload_json->>'transaction_at' IS NOT NULL`, 1, h.itemID, amount)
	}
}

func (h *contractHarness) wantProposalTransactions(want int) {
	h.t.Helper()
	h.wantJobs(`SELECT count(*) FROM transaction WHERE household_id=$1`, want, h.f.householdID)
}

func bankAmountRow(label, answer string) contractRow {
	return contractRow{"the amount " + label + " is read", bankKind, nil, func(h *contractHarness) {
		h.reply(answer)
		h.wantCard(bankAmountOK, "Transaksinya terjadi kapan?", "Nominal: Rp54.000")
		h.wantButtons("Waktu email", "Hari ini", "Kemarin", "Tanggal lain", "Abaikan")
		h.wantBankQueued(0, "")
	}}
}
