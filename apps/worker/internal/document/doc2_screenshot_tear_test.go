package document

import (
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-screenshot", []string{
		"keeps-rows-independent",
		"category-confidence-is-not-authority",
		"rejects-one-invalid-row",
		"supported-types",
		"invoice-requires-paid",
		"incoming-rows-income",
		"missing-amount-representable",
		"validation-flags-row-time",
	}, func(app *doc2App, c string) error {
		switch c {
		case "keeps-rows-independent":
			received := time.Date(2026, 8, 25, 18, 0, 0, 0, jakarta())
			outAt := "2026-08-25T10:00:00+07:00"
			inAt := "2026-08-25T11:00:00+07:00"
			food := "food-dining"
			input := screenshotExtraction{Confidence: .96, Transactions: []screenshotRow{
				{Direction: "OUT", Amount: ptr("75000"), Currency: "IDR", TransactionAt: &outAt, Merchant: "Warung", CategorySlug: &food, CategoryConfidence: .94, Confidence: .97},
				{Direction: "IN", Amount: ptr("100000"), Currency: "IDR", TransactionAt: &inAt, Merchant: "Teman", CategoryConfidence: 0, Confidence: .92},
			}}
			rows, err := validateScreenshot(input, received, []categoryOption{{ID: "category-id", Slug: food}}, "")
			if err != nil {
				return err
			}
			if len(rows) != 2 || rows[0].Type != "EXPENSE" || rows[1].Type != "INCOME" || rows[0].CategoryID == nil || !rows[0].CategoryDecided || rows[1].CategoryID != nil || rows[1].CategoryDecided {
				return tearhost.Mismatch("independent rows", "EXPENSE decided, INCOME undecided", rows)
			}
			return nil
		case "category-confidence-is-not-authority":
			date := "2026-08-25T10:00:00+07:00"
			for _, test := range []struct {
				name       string
				confidence float64
				slug       *string
			}{
				{name: "low confidence", confidence: .89, slug: ptr("food-dining")},
				{name: "unknown category", confidence: .99, slug: ptr("not-household-category")},
				{name: "missing category", confidence: .99},
			} {
				rows, err := validateScreenshot(screenshotExtraction{Confidence: .95, Transactions: []screenshotRow{{Direction: "OUT", Amount: ptr("1000"), Currency: "IDR", TransactionAt: &date, CategorySlug: test.slug, CategoryConfidence: test.confidence, Confidence: .95}}}, time.Now().In(jakarta()), []categoryOption{{ID: "food-id", Slug: "food-dining"}}, "")
				wantDecided := test.slug != nil && *test.slug == "food-dining"
				if err != nil || len(rows) != 1 || rows[0].CategoryDecided != wantDecided {
					return tearhost.Mismatch(test.name, wantDecided, rows)
				}
			}
			return nil
		case "rejects-one-invalid-row":
			input := screenshotExtraction{Confidence: .9, Transactions: []screenshotRow{{Direction: "OUT", Amount: ptr("10.5"), Currency: "IDR", Confidence: .9}}}
			if _, err := validateScreenshot(input, time.Now().In(jakarta()), nil, ""); err == nil {
				return tearhost.Assert("one invalid row rejects extraction", "accepted")
			}
			return nil
		case "supported-types":
			for _, value := range []string{"BANK_TRANSACTION_SCREENSHOT", "EWALLET_SCREENSHOT", "TRANSACTION_HISTORY_SCREENSHOT", "TRANSFER_PROOF", "BILL_OR_INVOICE"} {
				if !screenshotType(value) {
					return tearhost.Assert("supported type", value)
				}
			}
			return nil
		case "invoice-requires-paid":
			input := screenshotExtraction{AccountHint: "wallet", PaymentStatus: "UNPAID", Confidence: 1, Transactions: []screenshotRow{{Direction: "OUT", Amount: ptr("50000"), Currency: "IDR", Merchant: "PLN", Description: "listrik", Confidence: 1}}}
			if _, err := validateScreenshot(input, time.Now().In(jakarta()), nil, "BILL_OR_INVOICE"); err == nil {
				return tearhost.Assert("unpaid invoice needs review", "accepted")
			}
			return nil
		case "incoming-rows-income":
			input := screenshotExtraction{AccountHint: "Primary bank", Confidence: .95, Transactions: []screenshotRow{{Direction: "IN", Amount: ptr("100000"), Currency: "IDR", Confidence: .95}}}
			rows, err := validateScreenshot(input, time.Now().In(jakarta()), nil, "")
			if err != nil {
				return err
			}
			if len(rows) != 1 || rows[0].Type != "INCOME" {
				return tearhost.Mismatch("incoming row type", "INCOME", rows)
			}
			return nil
		case "missing-amount-representable":
			date := "2026-08-25T10:00:00+07:00"
			rows, err := validateScreenshot(screenshotExtraction{Confidence: .95, Transactions: []screenshotRow{{Direction: "OUT", Currency: "IDR", TransactionAt: &date, Merchant: "Warung", Confidence: .95}}}, time.Now().In(jakarta()), nil, "")
			if err != nil {
				return err
			}
			if len(rows) != 1 || rows[0].Value.Amount != nil {
				return tearhost.Mismatch("missing amount stays absent", nil, rows)
			}
			if issues := screenshotValidationIssues(screenshotExtraction{Confidence: .95, Transactions: []screenshotRow{{Direction: "OUT", Currency: "IDR", TransactionAt: &date, Merchant: "Warung", Confidence: .95}}}, "", time.Now()); len(issues) != 0 {
				return tearhost.Mismatch("null amount is valid", 0, issues.String())
			}
			if _, err := validateScreenshot(screenshotExtraction{Confidence: .95, Transactions: []screenshotRow{{Direction: "OUT", Amount: ptr("0"), Currency: "IDR", Confidence: .95}}}, time.Now().In(jakarta()), nil, ""); err == nil {
				return tearhost.Assert("zero amount rejected", "accepted")
			}
			return nil
		case "validation-flags-row-time":
			received := time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC)
			for name, at := range map[string]string{"malformed": "yesterday", "implausible": "2031-01-01T10:00:00+07:00"} {
				value := screenshotExtraction{Confidence: .9, AccountHint: strings.Repeat("x", 161), Transactions: []screenshotRow{{Direction: "OUT", Currency: "IDR", TransactionAt: &at, Confidence: .9}}}
				issues := screenshotValidationIssues(value, "", received)
				if !issues.has("account_hint", "TEXT_TOO_LONG") || !(issues.has("transactions[0].transaction_at", "INVALID_FORMAT") || issues.has("transactions[0].transaction_at", "IMPLAUSIBLE_TIME")) {
					return tearhost.Mismatch(name, "account_hint and row time issues", issues.String())
				}
				if repairableTopLevelField("BANK_TRANSACTION_SCREENSHOT", "transactions[0].transaction_at") != "transactions" {
					return tearhost.Assert("row time repairable", "not transactions")
				}
			}
			plausible := "2026-08-30T10:00:00+07:00"
			value := screenshotExtraction{Confidence: .9, Transactions: []screenshotRow{{Direction: "OUT", Currency: "IDR", TransactionAt: &plausible, Confidence: .9}}}
			if issues := screenshotValidationIssues(value, "", received); len(issues) != 0 {
				return tearhost.Mismatch("plausible has no issues", 0, issues.String())
			}
			return nil
		}
		return nil
	}))
}
