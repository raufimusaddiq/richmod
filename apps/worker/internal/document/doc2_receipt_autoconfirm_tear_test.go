package document

import (
	"fmt"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-receipt-autoconfirm", []string{
		"weak-same-amount-does-not-block",
		"near-same-amount-blocks",
		"plausible-candidate-beyond-weak-hits",
		"missing-category-ambiguous-merchant",
		"duplicate-ambiguous-merchant",
		"review-without-telegram",
		"residual-review-types",
		"strong-match-links-evidence",
		"clear-receipt-auto-confirms",
		"arithmetic-mismatch-confirms-total",
		"unresolved-category-stays-in-review",
		"without-printed-date-stays-in-review",
		"kill-switch-gates",
		"auto-confirmed-queues-notice",
		"linked-receipt-queues-notice",
		"low-confidence-parks",
	}, func(app *doc2App, c string) error {
		ctx := app.ctx
		switch c {
		case "weak-same-amount-does-not-block":
			f, err := app.seedReceipt("Receipt weak duplicate")
			if err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,$2,'Belanja lain',now())`, f.householdID, doc2ReceiptTime().Add(-12*time.Hour)); err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			var confirmed, needsReview int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='CONFIRMED'),count(*) FILTER (WHERE status='NEEDS_REVIEW') FROM transaction WHERE household_id=$1`, f.householdID).Scan(&confirmed, &needsReview); err != nil {
				return err
			}
			if confirmed != 2 || needsReview != 0 {
				return tearhost.Mismatch("weak hit does not block", "2/0", fmt.Sprintf("%d/%d", confirmed, needsReview))
			}
			return nil
		case "near-same-amount-blocks":
			f, err := app.seedReceipt("Receipt near duplicate")
			if err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,$2,'Another merchant',now())`, f.householdID, doc2ReceiptTime().Add(-15*time.Minute)); err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .35}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, f.categories()); err != nil {
				return err
			}
			var reason string
			if err := app.pool.QueryRow(ctx, `SELECT review_type FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reason); err != nil || reason != "POSSIBLE_DUPLICATE" {
				return tearhost.Mismatch("near duplicate review", "POSSIBLE_DUPLICATE", reason)
			}
			return nil
		case "plausible-candidate-beyond-weak-hits":
			f, err := app.seedReceipt("Receipt candidate after weak hits")
			if err != nil {
				return err
			}
			for hour := 2; hour <= 11; hour++ {
				if _, err := app.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,$2,'Other merchant',now())`, f.householdID, doc2ReceiptTime().Add(-time.Duration(hour)*time.Hour)); err != nil {
					return err
				}
			}
			var merchantID string
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Indomaret') RETURNING id`, f.householdID).Scan(&merchantID); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,$2,$3,now())`, f.householdID, doc2ReceiptTime().Add(-60*time.Hour), merchantID); err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .35}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, f.categories()); err != nil {
				return err
			}
			var reviewType string
			if err := app.pool.QueryRow(ctx, `SELECT review_type FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reviewType); err != nil || reviewType != "POSSIBLE_DUPLICATE" {
				return tearhost.Mismatch("plausible duplicate blocks", "POSSIBLE_DUPLICATE", reviewType)
			}
			return nil
		case "missing-category-ambiguous-merchant":
			f, err := app.seedReceipt("Receipt ambiguous merchant category")
			if err != nil {
				return err
			}
			long := "1128 5635 31"
			aliasRaw := "JOHN DOE BANK MANDIRI 1128 5635 31"
			var shortMerchant, longMerchant string
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE SHORT') RETURNING id`, f.householdID).Scan(&shortMerchant); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE LONG') RETURNING id`, f.householdID).Scan(&longMerchant); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'JOHN DOE',$2),($1,$3,$4)`, f.householdID, shortMerchant, aliasRaw, longMerchant); err != nil {
				return err
			}
			value := receiptExtraction{Merchant: long, Total: "57500", Currency: "IDR", Confidence: .95}
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			var reviewType string
			var categoryGap, merchantGap, knownMerchant bool
			if err := app.pool.QueryRow(ctx, `SELECT review_type,decision->'missingFacts' ? 'category',decision->'missingFacts' ? 'merchant',decision->'knownFacts' ? 'merchant' FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reviewType, &categoryGap, &merchantGap, &knownMerchant); err != nil {
				return err
			}
			if reviewType != "AMBIGUOUS_CATEGORY" || !categoryGap || !merchantGap || knownMerchant {
				return tearhost.Mismatch("ambiguous merchant gaps", "AMBIGUOUS_CATEGORY category+merchant gap", fmt.Sprintf("%s %t %t %t", reviewType, categoryGap, merchantGap, knownMerchant))
			}
			return nil
		case "duplicate-ambiguous-merchant":
			f, err := app.seedReceipt("Receipt ambiguous merchant duplicate")
			if err != nil {
				return err
			}
			long := "1128 5635 31"
			aliasRaw := "JOHN DOE BANK MANDIRI 1128 5635 31"
			var shortMerchant, longMerchant string
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE SHORT') RETURNING id`, f.householdID).Scan(&shortMerchant); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE LONG') RETURNING id`, f.householdID).Scan(&longMerchant); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'JOHN DOE',$2),($1,$3,$4)`, f.householdID, shortMerchant, aliasRaw, longMerchant); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,$2,'Another merchant',now())`, f.householdID, doc2ReceiptTime().Add(-15*time.Minute)); err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: long, Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .35}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, f.categories()); err != nil {
				return err
			}
			var reviewType string
			var duplicateGap, merchantGap, knownMerchant bool
			if err := app.pool.QueryRow(ctx, `SELECT review_type,decision->'missingFacts' ? 'duplicate_relationship',decision->'missingFacts' ? 'merchant',decision->'knownFacts' ? 'merchant' FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reviewType, &duplicateGap, &merchantGap, &knownMerchant); err != nil {
				return err
			}
			if reviewType != "POSSIBLE_DUPLICATE" || !duplicateGap || !merchantGap || knownMerchant {
				return tearhost.Mismatch("duplicate merchant gaps", "POSSIBLE_DUPLICATE duplicate+merchant gap", fmt.Sprintf("%s %t %t %t", reviewType, duplicateGap, merchantGap, knownMerchant))
			}
			return nil
		case "review-without-telegram":
			f, err := app.seedReceipt("Receipt review without Telegram")
			if err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `DELETE FROM telegram_identity WHERE household_id=$1`, f.householdID); err != nil {
				return err
			}
			value := receiptExtraction{Merchant: "Warung Bu Tini", Total: "25000", Currency: "IDR", Confidence: 0.95}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, f.categories()); err != nil {
				return err
			}
			var reason, amount, transactionAt, transactionType string
			if err := app.pool.QueryRow(ctx, `SELECT review_type,decision->'knownFacts'->>'amount_idr',decision->'knownFacts'->>'transaction_at',decision->'knownFacts'->>'type' FROM review_item WHERE household_id=$1 AND status='OPEN'`, f.householdID).Scan(&reason, &amount, &transactionAt, &transactionType); err != nil {
				return err
			}
			if reason != "AMBIGUOUS_CATEGORY" || amount != "25000" || transactionType != "EXPENSE" || transactionAt != doc2ReceiptTime().Format(time.RFC3339) {
				return tearhost.Mismatch("decision without Telegram", "AMBIGUOUS_CATEGORY 25000 EXPENSE "+doc2ReceiptTime().Format(time.RFC3339), fmt.Sprintf("%s %s %s %s", reason, amount, transactionAt, transactionType))
			}
			var requests int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_request r JOIN transaction t ON t.id=r.transaction_id WHERE t.household_id=$1`, f.householdID).Scan(&requests); err != nil {
				return err
			}
			return doc2Eq("no telegram request", requests, 0)
		case "residual-review-types":
			for _, test := range []struct {
				name          string
				categoryKnown bool
				dateKnown     bool
				wantType      string
				wantFacts     []string
			}{
				{name: "category only", categoryKnown: false, dateKnown: true, wantType: "AMBIGUOUS_CATEGORY", wantFacts: []string{"category"}},
				{name: "category and date", categoryKnown: false, dateKnown: false, wantType: "TRANSACTION_FACTS_MISSING", wantFacts: []string{"category", "transaction_at"}},
				{name: "date only", categoryKnown: true, dateKnown: false, wantType: "MISSING_TRANSACTION_DATE", wantFacts: []string{"transaction_at"}},
			} {
				f, err := app.seedReceipt("Receipt residual type " + test.name)
				if err != nil {
					return err
				}
				value := receiptExtraction{Merchant: "Warung Bu Tini", Total: "25000", Currency: "IDR", Confidence: 0.95}
				validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: test.dateKnown}
				categories := f.categories()
				if test.categoryKnown {
					slug := f.categorySlug
					value.CategorySlug, value.CategoryConfidence = &slug, 0.95
				}
				if err := (&Processor{pool: app.pool, receiptAutoConfirmOff: true}).persistReceipt(ctx, f.documentID, f.householdID, f.sourceID, value, "test-model", validation, categories); err != nil {
					return err
				}
				var reviewType string
				var missingFacts []string
				if err := app.pool.QueryRow(ctx, `SELECT review_type,ARRAY(SELECT jsonb_array_elements_text(decision->'missingFacts')) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reviewType, &missingFacts); err != nil {
					return err
				}
				if reviewType != test.wantType || fmt.Sprint(missingFacts) != fmt.Sprint(test.wantFacts) {
					return tearhost.Mismatch(test.name, fmt.Sprintf("%s/%v", test.wantType, test.wantFacts), fmt.Sprintf("%s/%v", reviewType, missingFacts))
				}
				var knownDate, timeSource string
				if err := app.pool.QueryRow(ctx, `SELECT COALESCE(decision->'knownFacts'->>'transaction_at',''),COALESCE(decision->'knownFacts'->>'transaction_time_source','') FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&knownDate, &timeSource); err != nil {
					return err
				}
				if test.dateKnown && knownDate == "" || !test.dateKnown && (knownDate != "" || timeSource != "RECEIVED_AT_FALLBACK") {
					return tearhost.Mismatch(test.name+" date provenance", "date when known, fallback when not", knownDate+"/"+timeSource)
				}
			}
			return nil
		case "strong-match-links-evidence":
			f, err := app.seedReceipt("Receipt strong match")
			if err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			value.Confidence = .35
			value.Tax = ptr("5000")
			validation.ArithmeticOK = false
			var secondSource, attachmentID, secondDocument string
			ext := app.unique("receipt-repeat")
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, f.householdID, ext, []byte(ext)).Scan(&secondSource); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.householdID, []byte(app.unique("receipt-repeat-hash")), app.unique("test/receipt-repeat")+".jpg").Scan(&attachmentID); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','RECEIPT') RETURNING id`, f.householdID, secondSource, attachmentID).Scan(&secondDocument); err != nil {
				return err
			}
			if err := (&Processor{pool: app.pool}).persistReceipt(ctx, secondDocument, f.householdID, secondSource, value, "test-model", validation, f.categories()); err != nil {
				return err
			}
			var transactions, evidence int
			if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE t.household_id=$1 AND e.evidence_type='RECEIPT_IMAGE')`, f.householdID).Scan(&transactions, &evidence); err != nil {
				return err
			}
			if transactions != 1 {
				return tearhost.Mismatch("strong match no second transaction", 1, transactions)
			}
			if evidence != 2 {
				return tearhost.Mismatch("both receipts evidence", 2, evidence)
			}
			var arithmeticOK bool
			if err := app.pool.QueryRow(ctx, `SELECT (metadata_json->>'arithmetic_ok')::boolean FROM transaction_proposal WHERE source_event_id=$1`, secondSource).Scan(&arithmeticOK); err != nil || arithmeticOK {
				return tearhost.Mismatch("linked receipt keeps arithmetic signal", false, arithmeticOK)
			}
			return nil
		case "clear-receipt-auto-confirms":
			f, err := app.seedReceipt("Receipt auto confirm")
			if err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			var status, purpose string
			var amount string
			if err := app.pool.QueryRow(ctx, `SELECT status,amount::text,type FROM transaction WHERE household_id=$1`, f.householdID).Scan(&status, &amount, &purpose); err != nil {
				return err
			}
			if status != "CONFIRMED" || amount != "57500" || purpose != "EXPENSE" {
				return tearhost.Mismatch("clear receipt auto-confirms", "CONFIRMED 57500 EXPENSE", status+" "+amount+" "+purpose)
			}
			var reviews int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE household_id=$1`, f.householdID).Scan(&reviews); err != nil {
				return err
			}
			return doc2Eq("no review", reviews, 0)
		case "arithmetic-mismatch-confirms-total":
			f, err := app.seedReceipt("Receipt mismatch")
			if err != nil {
				return err
			}
			slug := f.categorySlug
			printedAt := doc2ReceiptTime().Format(time.RFC3339)
			value := receiptExtraction{Merchant: "Indomaret", TransactionAt: &printedAt, Total: "57500", Subtotal: ptr("50000"), Tax: ptr("5000"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: .95, Confidence: .95}
			validation, err := validateReceipt(value, doc2ReceiptTime())
			if err != nil || !validation.ArithmeticAvailable || validation.ArithmeticOK || !validation.DateKnown {
				return tearhost.Mismatch("arithmetic mismatch preserves facts", "available, not ok, date known", validation)
			}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			var amount, category string
			var transactionAt time.Time
			var arithmeticOK bool
			var reviews int
			if err := app.pool.QueryRow(ctx, `SELECT t.amount::text,t.category_id::text,t.transaction_at,(p.metadata_json->>'arithmetic_ok')::boolean,
				(SELECT count(*) FROM review_item WHERE household_id=$1)
				FROM transaction t JOIN transaction_proposal p ON p.household_id=t.household_id
				WHERE t.household_id=$1 AND t.status='CONFIRMED' AND p.proposal_status='ACCEPTED'`, f.householdID).Scan(&amount, &category, &transactionAt, &arithmeticOK, &reviews); err != nil {
				return err
			}
			if amount != "57500" || category != f.categoryID || !transactionAt.Equal(doc2ReceiptTime()) || arithmeticOK || reviews != 0 {
				return tearhost.Mismatch("printed facts confirm", "57500 category date not-ok 0 reviews", fmt.Sprintf("%s %s %s %t %d", amount, category, transactionAt, arithmeticOK, reviews))
			}
			return nil
		case "unresolved-category-stays-in-review":
			f, err := app.seedReceipt("Receipt review")
			if err != nil {
				return err
			}
			value := receiptExtraction{Merchant: "Warung Bu Tini", Total: "25000", Currency: "IDR", Confidence: 0.95}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, f.categories()); err != nil {
				return err
			}
			var status string
			if err := app.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE household_id=$1`, f.householdID).Scan(&status); err != nil {
				return err
			}
			if err := doc2Eq("undecided category status", status, "NEEDS_REVIEW"); err != nil {
				return err
			}
			var reviews int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reviews); err != nil {
				return err
			}
			return doc2Eq("one review", reviews, 1)
		case "without-printed-date-stays-in-review":
			f, err := app.seedReceipt("Receipt dateless")
			if err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), ArithmeticAvailable: true, ArithmeticOK: true}, f.categories()); err != nil {
				return err
			}
			var status string
			if err := app.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE household_id=$1`, f.householdID).Scan(&status); err != nil {
				return err
			}
			return doc2Eq("dateless receipt status", status, "NEEDS_REVIEW")
		case "kill-switch-gates":
			f, err := app.seedReceipt("Receipt kill switch")
			if err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			value.Subtotal, value.Tax = ptr("50000"), ptr("5000")
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: false}
			processor := &Processor{pool: app.pool}
			processor.SetReceiptAutoConfirm(false)
			if err := processor.persistReceipt(ctx, f.documentID, f.householdID, f.sourceID, value, "test-model", validation, f.categories()); err != nil {
				return err
			}
			var status string
			if err := app.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE household_id=$1`, f.householdID).Scan(&status); err != nil {
				return err
			}
			return doc2Eq("kill switch parks review", status, "NEEDS_REVIEW")
		case "auto-confirmed-queues-notice":
			f, err := app.seedReceipt("Receipt notice")
			if err != nil {
				return err
			}
			chat := time.Now().UnixNano() % 9_000_000_000
			if _, err := app.pool.Exec(ctx, `UPDATE source_event SET telegram_chat_id=$2,telegram_message_id=555 WHERE id=$1`, f.sourceID, chat); err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			var jobs int
			var gotChat, replyTo int64
			var text, bind string
			if err := app.pool.QueryRow(ctx, `SELECT count(*) OVER(),(payload_json->>'chat_id')::bigint,(payload_json->>'reply_to_message_id')::bigint,payload_json->>'text',payload_json->>'bind_document_id'
				FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'bind_document_id'=$1`, f.documentID).Scan(&jobs, &gotChat, &replyTo, &text, &bind); err != nil {
				return err
			}
			if jobs != 1 || gotChat != chat || replyTo != 555 || bind != f.documentID {
				return tearhost.Mismatch("bound notice", fmt.Sprintf("1 %d 555 %s", chat, f.documentID), fmt.Sprintf("%d %d %d %s", jobs, gotChat, replyTo, bind))
			}
			if !strings.HasPrefix(text, "Struk Indomaret Rp57.500 sudah tersimpan.") {
				return tearhost.Mismatch("notice text", "Struk Indomaret Rp57.500 sudah tersimpan.", text)
			}
			return nil
		case "linked-receipt-queues-notice":
			f, err := app.seedReceipt("Receipt link notice")
			if err != nil {
				return err
			}
			slug := f.categorySlug
			value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: 0.95, Confidence: 0.95}
			validation := receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
			if err := app.persistReceipt(f, value, validation, f.categories()); err != nil {
				return err
			}
			chat := time.Now().UnixNano() % 9_000_000_000
			var secondSource, attachmentID, secondDocument string
			ext := app.unique("link-notice")
			if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_chat_id,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING',$4,556) RETURNING id`, f.householdID, ext, []byte(ext), chat).Scan(&secondSource); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, f.householdID, []byte(app.unique("link-hash")), app.unique("test/link")+".jpg").Scan(&attachmentID); err != nil {
				return err
			}
			if err := app.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','RECEIPT') RETURNING id`, f.householdID, secondSource, attachmentID).Scan(&secondDocument); err != nil {
				return err
			}
			if err := (&Processor{pool: app.pool}).persistReceipt(ctx, secondDocument, f.householdID, secondSource, value, "test-model", validation, f.categories()); err != nil {
				return err
			}
			var text string
			if err := app.pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'bind_document_id'=$1`, secondDocument).Scan(&text); err != nil {
				return err
			}
			if !strings.HasPrefix(text, "Struk Indomaret Rp57.500 dilampirkan ke transaksi yang sudah ada.") {
				return tearhost.Mismatch("linked notice text", "Struk Indomaret Rp57.500 dilampirkan ke transaksi yang sudah ada.", text)
			}
			var transactions int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, f.householdID).Scan(&transactions); err != nil || transactions != 1 {
				return tearhost.Mismatch("notice adds no ledger row", 1, transactions)
			}
			return nil
		case "low-confidence-parks":
			for name, confidence := range map[string][2]float64{"extraction": {.84, .95}, "category": {.95, .84}} {
				f, err := app.seedReceipt("Receipt low confidence " + name)
				if err != nil {
					return err
				}
				slug := f.categorySlug
				value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Currency: "IDR", CategorySlug: &slug, Confidence: confidence[0], CategoryConfidence: confidence[1]}
				if err := app.persistReceipt(f, value, receiptValidation{TransactionAt: doc2ReceiptTime(), DateKnown: true}, f.categories()); err != nil {
					return err
				}
				var confirmed, needsReview int
				if err := app.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='CONFIRMED'),count(*) FILTER (WHERE status='NEEDS_REVIEW') FROM transaction WHERE household_id=$1`, f.householdID).Scan(&confirmed, &needsReview); err != nil {
					return err
				}
				if confirmed != 0 || needsReview != 1 {
					return tearhost.Mismatch("low confidence "+name, "0/1", fmt.Sprintf("%d/%d", confirmed, needsReview))
				}
			}
			return nil
		}
		return nil
	}))
}
