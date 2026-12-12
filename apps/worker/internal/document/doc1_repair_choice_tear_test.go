package document

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/merchantmemory"
)

type doc1RepairGateway struct {
	call          gateway.ToolCall
	required      bool
	disableStrict bool
	tools         []gateway.ToolDefinition
	content       any
	prompt        string
}

func (g *doc1RepairGateway) NativeToolCall(_ context.Context, _ string, prompt string, content any, tools []gateway.ToolDefinition, options ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if len(tools) != 1 || tools[0].Name != "repair_receipt_fields" {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected repair tools")
	}
	g.required = len(options) == 1 && options[0].Required
	g.disableStrict = len(options) == 1 && options[0].DisableStrict
	g.tools, g.content, g.prompt = tools, content, prompt
	return g.call, gateway.Metadata{Model: "vision-model"}, nil
}

type doc1FailingRepairGateway struct{ err error }

func (g doc1FailingRepairGateway) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{}, gateway.Metadata{}, g.err
}

func doc1RepairTestContent() []map[string]any {
	return []map[string]any{{"type": "input_text", "text": "Extract this receipt."}, {"type": "input_image", "image_url": "data:image/jpeg;base64,AA=="}}
}

func doc1RepairWith(value receiptExtraction, issues validationIssues, arguments string) (receiptExtraction, validationIssues, error) {
	llm := &doc1RepairGateway{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(arguments)}}
	patched, _, err := repairExtracted(context.Background(), llm, "doc", "RECEIPT", doc1RepairTestContent(), &value, &issues, func(receiptExtraction) error { return nil })
	return patched, issues, err
}

func doc1RunRepairCase(_ *doc1App, c string) error {
	switch c {
	case "TestRepairSendsDocumentEvidenceAndFlaggedFields":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "6500", Confidence: 0.9}
		issues := validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}}
		llm := &doc1RepairGateway{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(`{"fields":{"total":"65000"}}`)}}
		content := []map[string]any{{"type": "input_text", "text": "Extract this receipt."}, {"type": "input_image", "image_url": "data:image/jpeg;base64,AA=="}}
		if _, _, err := repairExtracted(context.Background(), llm, "doc-evidence", "RECEIPT", content, &value, &issues, func(receiptExtraction) error { return nil }); err != nil {
			return err
		}
		if err := doc1True("evidence_kept", llm.content != nil); err != nil {
			return err
		}
		pages, ok := llm.content.([]map[string]any)
		if err := doc1True("content_shape", ok && len(pages) == 3); err != nil {
			return err
		}
		for _, want := range []string{"repair_receipt_fields", "total", "INVALID_AMOUNT"} {
			if err := doc1True("prompt_has/"+want, strings.Contains(llm.prompt, want)); err != nil {
				return err
			}
		}
		if err := doc1True("prompt_no_leak", !strings.Contains(llm.prompt, "6500") && !strings.Contains(llm.prompt, "Solaria")); err != nil {
			return err
		}
		extraction, _ := pages[2]["text"].(string)
		if err := doc1True("untrusted_wrapped", strings.Contains(extraction, "<untrusted_extraction_json>") && strings.Contains(extraction, "6500")); err != nil {
			return err
		}
		issues = validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}}
		unchanged, _, err := repairExtracted(context.Background(), llm, "doc-no-evidence", "RECEIPT", nil, &value, &issues, func(receiptExtraction) error { return nil })
		if err := doc1True("unevidenced_rejected", err == nil && unchanged.Total == value.Total && issues.has("", repairFailedCode)); err != nil {
			return err
		}
		return nil
	case "TestRepairUpdatesOnlyRequestedFieldsAndRevalidates":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "65000", Confidence: 0.9}
		issues := validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}, {Field: "merchant", Code: "TEXT_TOO_LONG"}}
		llm := &doc1RepairGateway{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(`{"fields":{"total":"65000","unrequested":"x"}}`)}}
		got, _, err := repairExtracted(context.Background(), llm, "doc-1", "RECEIPT", doc1RepairTestContent(), &value, &issues, func(receiptExtraction) error { return nil })
		if err := doc1True("failed_repair_preserves", err == nil && got.Total == value.Total && issues.has("", repairFailedCode)); err != nil {
			return err
		}
		issues = validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}}
		llm = &doc1RepairGateway{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(`{"fields":{"total":"95000"}}`)}}
		_, metadata, err := repairExtracted(context.Background(), llm, "doc-2", "RECEIPT", doc1RepairTestContent(), &value, &issues, func(v receiptExtraction) error {
			if v.Total != "95000" || v.Merchant != "Solaria" {
				return fmt.Errorf("patch changed unflagged fields")
			}
			return nil
		})
		if err := doc1True("patch_flags", err == nil && llm.required && llm.disableStrict && metadata.Model == "vision-model"); err != nil {
			return err
		}
		llm = &doc1RepairGateway{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(`{"fields":{"total":"95000"}}`)}}
		issues = validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}}
		got, _, err = repairExtracted(context.Background(), llm, "doc-3", "RECEIPT", doc1RepairTestContent(), &value, &issues, func(receiptExtraction) error { return fmt.Errorf("still invalid") })
		return doc1True("revalidation_preserves", err == nil && got.Total == value.Total && issues.has("", repairFailedCode))
	case "TestReceiptValidationIssuesMapFieldCodes":
		received := time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC)
		_, issues := validateReceiptIssues(receiptExtraction{Currency: "USD", Total: "12.5", Confidence: 2}, received)
		if err := doc1True("bad_maps", issues.has("currency", "INVALID_CURRENCY") && issues.has("total", "INVALID_AMOUNT") && issues.has("confidence", "INVALID_CONFIDENCE")); err != nil {
			return err
		}
		_, issues = validateReceiptIssues(receiptExtraction{Currency: "IDR", Total: "65000", Confidence: 0.9}, received)
		return doc1Fail("good_clean", len(issues), 0)
	case "TestRepairIssueFieldsMapToTopLevelAllowlist":
		for _, test := range []struct{ doc, issue, want string }{
			{"RECEIPT", "items[2].amount", "items"},
			{"PAYSLIP", "allowances[0].amount", "allowances"},
			{"PAYSLIP", "deductions[1].amount", "deductions"},
			{"RECEIPT", "unknown", ""},
		} {
			if err := doc1Fail("map/"+test.doc+"/"+test.issue, repairableTopLevelField(test.doc, test.issue), test.want); err != nil {
				return err
			}
		}
		return nil
	case "TestRepairPropagatesGatewayUnavailabilityInsteadOfFailingPermanently":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "x", Confidence: .9}
		for _, test := range []struct {
			name        string
			err         error
			wantErr     bool
			wantFlagged bool
		}{
			{"transport", &gateway.UnavailableError{Err: fmt.Errorf("connection reset")}, true, false},
			{"rate limited", &gateway.StatusError{StatusCode: 429}, true, false},
			{"server error", &gateway.StatusError{StatusCode: 503}, true, false},
			{"rejected", &gateway.StatusError{StatusCode: 400}, false, true},
		} {
			issues := validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}}
			_, _, err := repairExtracted(context.Background(), doc1FailingRepairGateway{err: test.err}, "doc", "RECEIPT", doc1RepairTestContent(), &value, &issues, func(receiptExtraction) error { return nil })
			if err := doc1True(test.name, (err != nil) == test.wantErr && issues.has("", repairFailedCode) == test.wantFlagged); err != nil {
				return err
			}
		}
		return nil
	case "TestRepairArrayPatchMayNotTouchUnflaggedRows":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "65000", Confidence: .9, Items: []receiptItem{{Name: "Nasi", Amount: "x"}, {Name: "Teh", Amount: "5000"}}}
		flagged := validationIssues{{Field: "items[0].amount", Code: "INVALID_AMOUNT"}}
		patched, issues, err := doc1RepairWith(value, flagged, `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"5000"}]}}`)
		if err != nil {
			return err
		}
		if err := doc1True("flagged_row_accepted", !issues.has("", repairFailedCode) && patched.Items[0].Amount == "60000"); err != nil {
			return err
		}
		for name, arguments := range map[string]string{
			"mutated unflagged row": `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"1"}]}}`,
			"dropped row":           `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"}]}}`,
			"added row":             `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"5000"},{"name":"Es","quantity":null,"amount":"1000"}]}}`,
		} {
			patched, issues, err := doc1RepairWith(value, validationIssues{{Field: "items[0].amount", Code: "INVALID_AMOUNT"}}, arguments)
			if err != nil {
				return err
			}
			if err := doc1True(name+"_rejected", issues.has("", repairFailedCode) && len(patched.Items) == 2 && patched.Items[0].Amount == "x"); err != nil {
				return err
			}
		}
		whole := validationIssues{{Field: "items", Code: "UNMAPPED_VALIDATION_FAILURE"}}
		patched, issues, err = doc1RepairWith(value, whole, `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"65000"}]}}`)
		if err != nil {
			return err
		}
		return doc1True("whole_field_may_restructure", !issues.has("", repairFailedCode) && len(patched.Items) == 1)
	case "TestRepairRejectsNullForRequiredFields":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "65000", Confidence: .9, Subtotal: ptr("x")}
		patched, issues, err := doc1RepairWith(value, validationIssues{{Field: "merchant", Code: "TEXT_TOO_LONG"}}, `{"fields":{"merchant":null}}`)
		if err != nil {
			return err
		}
		if err := doc1True("null_string_rejected", issues.has("", repairFailedCode) && patched.Merchant == "Solaria"); err != nil {
			return err
		}
		patched, issues, err = doc1RepairWith(value, validationIssues{{Field: "confidence", Code: "INVALID_CONFIDENCE"}}, `{"fields":{"confidence":null}}`)
		if err != nil {
			return err
		}
		if err := doc1True("null_number_rejected", issues.has("", repairFailedCode)); err != nil {
			return err
		}
		_, issues, err = doc1RepairWith(value, validationIssues{{Field: "subtotal", Code: "INVALID_AMOUNT"}}, `{"fields":{"subtotal":null}}`)
		if err != nil {
			return err
		}
		return doc1True("null_optional_accepted", !issues.has("", repairFailedCode))
	case "TestEncodeRepairContextStaysValidUTF8WhenTruncated":
		encoded := encodeRepairContext(map[string]string{"merchant": strings.Repeat("é", 3000)})
		return doc1True("utf8_bounded", utf8.ValidString(encoded) && len(encoded) <= repairContextMaxBytes)
	}
	return tearhost.Assert("unknown_repair_case", c)
}

func doc1RunChoiceCase(_ *doc1App, c string) error {
	switch c {
	case "TestScreenshotDuplicateUsesSharedReviewContract":
		for _, reason := range []string{"POSSIBLE_DUPLICATE", "AMBIGUOUS_CATEGORY"} {
			got := screenshotRowDecision("household", "event", "transaction", reason, 0, validatedScreenshotRow{Type: "EXPENSE", DateKnown: true})
			want, ok := reviewdec.Preset(reason, "transaction", "transaction")
			if err := doc1True("preset/"+reason, ok); err != nil {
				return err
			}
			if reason == "POSSIBLE_DUPLICATE" {
				want.MissingFacts = append(want.MissingFacts, "category")
			}
			if err := doc1True("contract/"+reason, got.ReasonCode == reason && got.DecisionClass == want.DecisionClass && got.InteractionMode == want.InteractionMode && reflect.DeepEqual(got.MissingFacts, want.MissingFacts) && reflect.DeepEqual(got.AllowedActions, want.AllowedActions)); err != nil {
				return err
			}
		}
		return nil
	case "TestScreenshotReviewDecisionNamesOnlyResidualFacts":
		for _, test := range []struct {
			name, reason string
			row          validatedScreenshotRow
			want         []string
		}{
			{"date only", "MISSING_TRANSACTION_DATE", validatedScreenshotRow{Type: "EXPENSE", CategoryID: ptr("food"), CategoryDecided: true, Value: screenshotRow{CategorySlug: ptr("food")}}, []string{"transaction_at"}},
			{"category and date", "TRANSACTION_FACTS_MISSING", validatedScreenshotRow{Type: "EXPENSE"}, []string{"category", "transaction_at"}},
			{"duplicate retains facts", "POSSIBLE_DUPLICATE", validatedScreenshotRow{Type: "EXPENSE"}, []string{"duplicate_relationship", "category", "transaction_at"}},
			{"incoming retains date", "TRANSFER_CLASSIFICATION", validatedScreenshotRow{Type: "INCOME"}, []string{"transfer_relationship", "transaction_at"}},
			{"missing amount only", "MISSING_AMOUNT", validatedScreenshotRow{Type: "EXPENSE", DateKnown: true, CategoryID: ptr("food"), CategoryDecided: true, Value: screenshotRow{CategorySlug: ptr("food")}}, []string{"amount"}},
		} {
			got := screenshotRowDecision("h", "s", "t", test.reason, 0, test.row)
			if err := doc1Fail("facts/"+test.name, got.MissingFacts, test.want); err != nil {
				return err
			}
		}
		return nil
	case "TestScreenshotRowAutoConfirmConditions":
		category := "cat-food"
		decided := doc1UnmatchedOutRow("54000")
		decided.CategoryID, decided.CategoryDecided = &category, true
		for _, testCase := range []struct {
			name string
			row  validatedScreenshotRow
			want bool
		}{
			{"decisive category with printed date", decided, true},
			{"undecided category", doc1UnmatchedOutRow("54000"), false},
			{"incoming row", func() validatedScreenshotRow {
				row := decided
				row.Type, row.CategoryID = "INCOME", nil
				return row
			}(), false},
			{"missing printed date", func() validatedScreenshotRow {
				row := decided
				row.DateKnown = false
				return row
			}(), false},
			{"merchant memory overrides a disagreeing low-confidence model category", func() validatedScreenshotRow {
				row := decided
				modelCategory := "cat-meals"
				row.CategoryID, row.CategorySlug, row.Value.CategoryConfidence = &modelCategory, "makanan-minuman", .7
				row.applyMerchantMemory(merchantmemory.Match{MerchantID: "m-calorie", CategoryID: "cat-snacks"}, "kopi-camilan")
				return row
			}(), true},
			{"extraction confidence at the floor", func() validatedScreenshotRow {
				row := decided
				row.Value.Confidence = .85
				return row
			}(), true},
			{"extraction confidence below the floor", func() validatedScreenshotRow {
				row := decided
				row.Value.Confidence = .84
				return row
			}(), false},
			{"model category confidence below the floor", func() validatedScreenshotRow {
				row := decided
				row.Value.CategoryConfidence = .5
				return row
			}(), false},
			{"merchant memory category ignores model category confidence", func() validatedScreenshotRow {
				row := decided
				row.Value.CategoryConfidence, row.CategoryFromMemory = .1, true
				return row
			}(), true},
			{"merchant memory category with low extraction confidence", func() validatedScreenshotRow {
				row := decided
				row.Value.Confidence, row.CategoryFromMemory = .5, true
				return row
			}(), false},
			{"ambiguous merchant blocks auto confirm", func() validatedScreenshotRow {
				row := decided
				row.MerchantReview = true
				return row
			}(), false},
		} {
			if err := doc1Fail("autoconfirm/"+testCase.name, testCase.row.autoConfirmable(), testCase.want); err != nil {
				return err
			}
			if testCase.name == "merchant memory overrides a disagreeing low-confidence model category" {
				if err := doc1Fail("memory_category_id", *testCase.row.CategoryID, "cat-snacks"); err != nil {
					return err
				}
				if err := doc1Fail("memory_category_slug", testCase.row.CategorySlug, "kopi-camilan"); err != nil {
					return err
				}
			}
		}
		return nil
	case "TestScreenshotReviewReasonNamesAmbiguousMerchant":
		row := doc1UnmatchedOutRow("1000")
		row.MerchantReview = true
		income := row
		income.Type = "INCOME"
		if err := doc1Fail("ambiguous_merchant", screenshotReviewReason(row, false), "UNKNOWN_MERCHANT"); err != nil {
			return err
		}
		return doc1Fail("income_material", screenshotReviewReason(income, false), "TRANSFER_CLASSIFICATION")
	case "TestScreenshotSummaryReportsBatchOutcome":
		summary := screenshotSummary(10, 8, 1, 1)
		for _, want := range []string{"10 transaksi ditemukan.", "✅ 8 tersimpan", "✅ 1 cocok dengan transaksi yang sudah ada", "⏳ 1 menunggu jawabanmu"} {
			if err := doc1True("summary/"+want, strings.Contains(summary, want)); err != nil {
				return err
			}
		}
		return doc1True("clean_asks_nothing", !strings.Contains(screenshotSummary(2, 2, 0, 0), "butuh keputusan"))
	case "TestScreenshotClassificationConfidenceFollowsCategorySource":
		row := doc1UnmatchedOutRow("1000")
		row.Value.Confidence, row.Value.CategoryConfidence = .9, .7
		if err := doc1Fail("model_confidence", row.classificationConfidence(), .7); err != nil {
			return err
		}
		row.CategoryFromMemory = true
		return doc1Fail("memory_decisive", row.classificationConfidence(), 1)
	}
	return tearhost.Assert("unknown_choice_case", c)
}

func doc1UnmatchedOutRow(amount string) validatedScreenshotRow {
	return validatedScreenshotRow{Value: screenshotRow{Direction: "OUT", Amount: &amount, Currency: "IDR", Merchant: "Warung", Confidence: .95, CategoryConfidence: .95}, Type: "EXPENSE", DateKnown: true}
}

func init() {
	RegisterTear(
		doc1CaseDef("doc1-repair", []string{
			"TestRepairSendsDocumentEvidenceAndFlaggedFields",
			"TestRepairUpdatesOnlyRequestedFieldsAndRevalidates",
			"TestReceiptValidationIssuesMapFieldCodes",
			"TestRepairIssueFieldsMapToTopLevelAllowlist",
			"TestRepairPropagatesGatewayUnavailabilityInsteadOfFailingPermanently",
			"TestRepairArrayPatchMayNotTouchUnflaggedRows",
			"TestRepairRejectsNullForRequiredFields",
			"TestEncodeRepairContextStaysValidUTF8WhenTruncated",
		}, 1, doc1RunRepairCase),
		doc1CaseDef("doc1-choice", []string{
			"TestScreenshotDuplicateUsesSharedReviewContract",
			"TestScreenshotReviewDecisionNamesOnlyResidualFacts",
			"TestScreenshotRowAutoConfirmConditions",
			"TestScreenshotReviewReasonNamesAmbiguousMerchant",
			"TestScreenshotSummaryReportsBatchOutcome",
			"TestScreenshotClassificationConfidenceFollowsCategorySource",
		}, 1, doc1RunChoiceCase),
	)
}
