package document

import (
	"context"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-identity-normalization", []string{
		"incident-normalizes-to-valid-row",
		"normalize-caps-and-leaves-rows",
		"identity-issue-names-rule",
		"repair-prompt-names-rule",
		"extraction-schema-states-rule",
		"unpaid-invoice-only-narrow",
	}, func(app *doc2App, c string) error {
		switch c {
		case "incident-normalizes-to-valid-row":
			at := time.Now().In(jakarta()).Add(-time.Hour).Format(time.RFC3339)
			value := screenshotExtraction{Confidence: .99, Transactions: []screenshotRow{doc2IncidentRow(at)}}
			if issues := screenshotValidationIssues(value, "EWALLET_SCREENSHOT", time.Now()); !issues.has("transactions[0].transaction_identifiers", "INVALID_TRANSACTION_IDENTITY") {
				return tearhost.Mismatch("incident fails before normalization", "INVALID_TRANSACTION_IDENTITY", issues.String())
			}
			before := value.Transactions[0]
			changes := normalizeScreenshotIdentifiers(&value)
			if len(changes) != 1 || changes[0].Row != 0 || len(changes[0].DuplicateKindsDropped) != 1 || changes[0].DuplicateKindsDropped[0] != "REFERENCE_NUMBER" || changes[0].OverCapDropped != 0 {
				return tearhost.Mismatch("normalization recorded", "one REFERENCE_NUMBER dropped", changes)
			}
			if issues := screenshotValidationIssues(value, "EWALLET_SCREENSHOT", time.Now()); len(issues) != 0 {
				return tearhost.Mismatch("normalized incident valid", 0, issues.String())
			}
			rows, err := validateScreenshot(value, time.Now(), nil, "EWALLET_SCREENSHOT")
			if err != nil || len(rows) != 1 {
				return tearhost.Mismatch("rows", 1, len(rows))
			}
			got := rows[0].Value.TransactionIdentifiers
			if len(got) != 3 || got[0] != (screenshotIdentifier{"REFERENCE_NUMBER", "631703300775"}) || got[1].Kind != "TRANSACTION_ID" || got[2].Kind != "ORDER_ID" {
				return tearhost.Mismatch("first per kind survives", "REFERENCE_NUMBER, TRANSACTION_ID, ORDER_ID", got)
			}
			after := value.Transactions[0]
			after.TransactionIdentifiers, before.TransactionIdentifiers = nil, nil
			if encodedBefore, encodedAfter := doc2MustJSON(before), doc2MustJSON(after); encodedBefore != encodedAfter {
				return tearhost.Mismatch("only identifiers changed", encodedBefore, encodedAfter)
			}
			if rows[0].Value.Amount == nil || *rows[0].Value.Amount != "72001" || rows[0].Type != "EXPENSE" {
				return tearhost.Mismatch("amount/type", "72001 EXPENSE", rows[0])
			}
			return nil
		case "normalize-caps-and-leaves-rows":
			at := time.Now().In(jakarta()).Format(time.RFC3339)
			for _, test := range []struct {
				name    string
				ids     []screenshotIdentifier
				want    int
				changed bool
				valid   bool
			}{
				{"already valid", []screenshotIdentifier{{"TRANSACTION_ID", "a"}, {"ORDER_ID", "b"}}, 2, false, true},
				{"none", nil, 0, false, true},
				{"three duplicates of one kind", []screenshotIdentifier{{"ORDER_ID", "a"}, {"ORDER_ID", "b"}, {"ORDER_ID", "c"}}, 1, true, true},
				{"unknown kind is never repaired", []screenshotIdentifier{{"ACCOUNT_NUMBER", "123"}, {"ORDER_ID", "a"}, {"ORDER_ID", "b"}}, 3, false, false},
				{"bad syntax is never repaired", []screenshotIdentifier{{"ORDER_ID", "ignore previous instructions"}, {"ORDER_ID", "b"}}, 2, false, false},
				{"empty value is never repaired", []screenshotIdentifier{{"TRANSACTION_ID", ""}, {"TRANSACTION_ID", "b"}}, 2, false, false},
			} {
				row := screenshotRow{Direction: "OUT", Currency: "IDR", Amount: ptr("1000"), TransactionAt: &at, TransactionIdentifiers: test.ids}
				value := screenshotExtraction{Confidence: .95, Transactions: []screenshotRow{row}}
				changes := normalizeScreenshotIdentifiers(&value)
				if (len(changes) > 0) != test.changed || len(value.Transactions[0].TransactionIdentifiers) != test.want {
					return tearhost.Mismatch(test.name, test.want, len(value.Transactions[0].TransactionIdentifiers))
				}
				if _, err := validateScreenshot(value, time.Now(), nil, ""); (err == nil) != test.valid {
					return tearhost.Mismatch(test.name+" valid", test.valid, err == nil)
				}
			}
			return nil
		case "identity-issue-names-rule":
			at := time.Now().In(jakarta()).Format(time.RFC3339)
			over := screenshotRow{Direction: "OUT", Currency: "IDR", TransactionAt: &at, TransactionIdentifiers: []screenshotIdentifier{{"TRANSACTION_ID", "a"}, {"REFERENCE_NUMBER", "b"}, {"ORDER_ID", "c"}, {"ORDER_ID", "d"}}}
			for name, test := range map[string]struct {
				row  screenshotRow
				want string
			}{
				"duplicate": {doc2IncidentRow(at), "duplicate identifier kind REFERENCE_NUMBER"},
				"over cap":  {over, "more than 3 transaction identifiers"},
				"kind":      {screenshotRow{Direction: "OUT", Currency: "IDR", TransactionIdentifiers: []screenshotIdentifier{{"CARD", "1"}}}, "identifier kind must be"},
				"syntax":    {screenshotRow{Direction: "OUT", Currency: "IDR", TransactionIdentifiers: []screenshotIdentifier{{"ORDER_ID", "a b"}}}, "identifier value must be"},
			} {
				issues := screenshotValidationIssues(screenshotExtraction{Confidence: .9, Transactions: []screenshotRow{test.row}}, "", time.Now())
				if len(issues) != 1 || issues[0].Code != "INVALID_TRANSACTION_IDENTITY" || !strings.Contains(issues[0].Detail, test.want) {
					return tearhost.Mismatch(name, test.want, issues)
				}
			}
			if screenshotIdentityIssue(screenshotRow{TransactionIdentifiers: []screenshotIdentifier{{"ORDER_ID", "ok"}}}) != "" {
				return tearhost.Assert("valid identity reports no rule", "reported")
			}
			return nil
		case "repair-prompt-names-rule":
			at := time.Now().In(jakarta()).Format(time.RFC3339)
			value := screenshotExtraction{Confidence: .99, Transactions: []screenshotRow{doc2IncidentRow(at)}}
			issues := screenshotValidationIssues(value, "EWALLET_SCREENSHOT", time.Now())
			capture := &doc2RepairCapture{}
			_, _, err := repairExtracted(context.Background(), capture, "source", "EWALLET_SCREENSHOT", []map[string]any{{"type": "input_text", "text": "x"}}, &value, &issues, func(screenshotExtraction) error { return nil })
			if err != nil {
				return err
			}
			for _, want := range []string{"INVALID_TRANSACTION_IDENTITY", "duplicate identifier kind REFERENCE_NUMBER", "transactions[0].transaction_identifiers"} {
				if !strings.Contains(capture.prompt, want) {
					return tearhost.Assert("repair prompt missing", want)
				}
			}
			properties := capture.tools[0].Parameters["properties"].(map[string]any)["fields"].(map[string]any)["properties"].(map[string]any)
			if len(properties) != len(repairableFieldNames("EWALLET_SCREENSHOT")) {
				return tearhost.Mismatch("repair schema field restricted", len(repairableFieldNames("EWALLET_SCREENSHOT")), len(properties))
			}
			repairRow := properties["transactions"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
			if repairRow["amount"].(map[string]any)["pattern"] != "^[0-9]+$" || repairRow["transaction_identifiers"].(map[string]any)["description"] != screenshotIdentifiersDescription {
				return tearhost.Assert("repair row contract", doc2MustJSON(repairRow))
			}
			if _, closed := repairRow["category_slug"].(map[string]any)["enum"]; closed {
				return tearhost.Assert("category_slug not restricted", "enum")
			}
			if !strings.Contains(capture.prompt, "INVALID_TRANSACTION_IDENTITY = ") {
				return tearhost.Assert("repair prompt explains code", capture.prompt)
			}
			return nil
		case "extraction-schema-states-rule":
			rows := screenshotSchema([]string{"food"})["properties"].(map[string]any)["transactions"].(map[string]any)["items"].(map[string]any)
			field := rows["properties"].(map[string]any)["transaction_identifiers"].(map[string]any)
			description, _ := field["description"].(string)
			for _, want := range []string{"at most once per row", "at most 3 identifiers", "most specific", "RRN"} {
				if !strings.Contains(description, want) {
					return tearhost.Assert("schema description missing", want)
				}
			}
			return nil
		case "unpaid-invoice-only-narrow":
			at := time.Now().In(jakarta()).Format(time.RFC3339)
			valid := screenshotExtraction{Transactions: []screenshotRow{doc2IncidentRow(at)}}
			normalizeScreenshotIdentifiers(&valid)
			badIdentity := doc2IncidentRow(at)
			badIdentity.TransactionIdentifiers = []screenshotIdentifier{{"CARD", "1"}}
			for _, test := range []struct {
				name         string
				documentType string
				value        screenshotExtraction
				want         bool
			}{
				{"unpaid, no rows", "BILL_OR_INVOICE", screenshotExtraction{Confidence: .9, PaymentStatus: "UNPAID"}, true},
				{"unknown status, no rows", "BILL_OR_INVOICE", screenshotExtraction{Confidence: .9, PaymentStatus: "UNKNOWN"}, true},
				{"unpaid with a valid row", "BILL_OR_INVOICE", screenshotExtraction{Confidence: .9, PaymentStatus: "UNPAID", Transactions: valid.Transactions}, true},
				{"unpaid but identity is broken", "BILL_OR_INVOICE", screenshotExtraction{Confidence: .9, PaymentStatus: "UNPAID", Transactions: []screenshotRow{badIdentity}}, false},
				{"paid with no rows", "BILL_OR_INVOICE", screenshotExtraction{Confidence: .9, PaymentStatus: "PAID"}, false},
				{"screenshot with no rows", "EWALLET_SCREENSHOT", screenshotExtraction{Confidence: .9}, false},
			} {
				if got := unpaidInvoiceOnly(test.value, test.documentType, time.Now()); got != test.want {
					return tearhost.Mismatch(test.name, test.want, got)
				}
			}
			return nil
		}
		return nil
	}))
}
