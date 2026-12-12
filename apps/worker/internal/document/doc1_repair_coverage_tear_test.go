package document

import (
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func doc1AssertIssueCoverage(documentType string, issues validationIssues, noRepairFields ...string) error {
	noRepair := map[string]bool{}
	for _, field := range noRepairFields {
		noRepair[field] = true
	}
	for _, issue := range issues {
		if repairableTopLevelField(documentType, issue.Field) == "" && !noRepair[issue.Field] {
			return tearhost.Assert("unclassified/"+documentType+"/"+issue.Field, issue.String())
		}
	}
	return nil
}

func doc1RunRepairCoverageCase(_ *doc1App, c string) error {
	if c != "TestEveryValidationIssueMapsToRepairableField" {
		return tearhost.Assert("unknown_repair_coverage_case", c)
	}
	received := time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC)
	for _, field := range []string{
		"currency", "confidence", "category_confidence", "total", "merchant",
		"payment_method_hint", "items[0].name", "items[0].amount",
		"subtotal", "tax", "service_charge", "discount", "transaction_at",
		"receipt",
	} {
		for _, code := range []string{"INVALID_CURRENCY", "INVALID_CONFIDENCE", "INVALID_AMOUNT", "TEXT_TOO_LONG", "INVALID_TEXT", "INVALID_FORMAT", "IMPLAUSIBLE_TIME", "INVALID_AMOUNT_OR_ORDER", "UNMAPPED_VALIDATION_FAILURE"} {
			mapped := repairableTopLevelField("RECEIPT", field)
			if field == "receipt" {
				if mapped != "" {
					return tearhost.Assert("receipt_family_no_repair", field+" "+code)
				}
				continue
			}
			if mapped == "" {
				return tearhost.Assert("receipt_unmapped/"+field+"/"+code, "does not map to a repairable receipt field")
			}
		}
	}
	for _, field := range []string{"currency", "confidence", "net_pay", "gross_pay", "period", "allowances[0].amount", "deductions[0].amount", "other_components[0].amount", "payslip"} {
		for _, code := range []string{"INVALID_CURRENCY", "INVALID_CONFIDENCE", "INVALID_AMOUNT", "INVALID_AMOUNT_OR_ORDER", "INVALID_PERIOD", "UNMAPPED_VALIDATION_FAILURE"} {
			mapped := repairableTopLevelField("PAYSLIP", field)
			if field == "payslip" {
				if mapped != "" {
					return tearhost.Assert("payslip_family_no_repair", field+" "+code)
				}
				continue
			}
			if mapped == "" {
				return tearhost.Assert("payslip_unmapped/"+field+"/"+code, "does not map to a repairable payslip field")
			}
		}
	}
	for _, docType := range []string{"BANK_TRANSACTION_SCREENSHOT", "TRANSFER_PROOF", "EWALLET_SCREENSHOT", "BILL_OR_INVOICE", "TRANSACTION_HISTORY_SCREENSHOT"} {
		for _, field := range []string{"confidence", "account_hint", "transactions", "transactions[0]", "transactions[0].amount", "transactions[0].confidence", "transactions[0].category_confidence"} {
			for _, code := range []string{"INVALID_CONFIDENCE", "TEXT_TOO_LONG", "PAYMENT_NOT_CONFIRMED", "INVALID_ROW_COUNT", "INVALID_DIRECTION_OR_CURRENCY", "INVALID_AMOUNT", "UNMAPPED_VALIDATION_FAILURE"} {
				if repairableTopLevelField(docType, field) == "" {
					return tearhost.Assert("screenshot_unmapped/"+docType+"/"+field+"/"+code, "does not map to a repairable screenshot field")
				}
			}
		}
		if repairableTopLevelField(docType, "payment_status") != "" {
			return tearhost.Assert("payment_status_never_repairs", docType)
		}
	}
	receipt := receiptExtraction{Currency: "USD", Total: "1.2", Merchant: strings.Repeat("x", 161), Confidence: 2, CategoryConfidence: -1, Items: []receiptItem{{Name: "", Amount: "x"}}, TransactionAt: ptr("not-a-date")}
	_, receiptActual := validateReceiptIssues(receipt, received)
	if err := doc1AssertIssueCoverage("RECEIPT", receiptActual); err != nil {
		return err
	}
	if receiptActual.has("receipt", "UNMAPPED_VALIDATION_FAILURE") {
		return tearhost.Assert("receipt_no_fallback", receiptActual.String())
	}
	if err := doc1AssertIssueCoverage("PAYSLIP", payslipValidationIssues(payslipExtraction{Currency: "USD", Confidence: 2, NetPay: "x", GrossPay: ptr("x"), Period: "bad", Allowances: []moneyLine{{Name: "a", Amount: "x"}}, Deductions: []moneyLine{{Name: "d", Amount: "x"}}, OtherComponents: []moneyLine{{Name: "other", Amount: "x"}}}, received), "payslip"); err != nil {
		return err
	}
	if err := doc1AssertIssueCoverage("BILL_OR_INVOICE", screenshotValidationIssues(screenshotExtraction{Confidence: 2, AccountHint: strings.Repeat("x", 161), Transactions: []screenshotRow{{Amount: ptr("x"), Currency: "USD", Direction: "?", Merchant: strings.Repeat("x", 161), Confidence: 2, CategoryConfidence: 2}}}, "BILL_OR_INVOICE", received), "payment_status"); err != nil {
		return err
	}
	if repairableTopLevelField("RECEIPT", "receipt") != "" || repairableTopLevelField("PAYSLIP", "payslip") != "" {
		return tearhost.Assert("family_no_repair", "family-level validation failures must remain no-repair")
	}
	return nil
}

func init() {
	RegisterTear(doc1CaseDef("doc1-repair-coverage", []string{"TestEveryValidationIssueMapsToRepairableField"}, 1, doc1RunRepairCoverageCase))
}
