package document

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(documentRepairDef())
}

type daRepairState struct {
	N int `json:"n"`
}

type daRepairAction struct {
	Op           string `json:"op"`
	IssueField   string `json:"issueField"`
	DocType      string `json:"docType"`
	PatchMode    int    `json:"patchMode"`
	GwMode       int    `json:"gwMode"`
	ValidateMode int    `json:"validateMode"`
	WithContent  bool   `json:"withContent"`
	RowMode      int    `json:"rowMode"`
	WholeField   bool   `json:"wholeField"`
}

type daRepairReply struct {
	Failed         bool   `json:"failed"`
	Err            bool   `json:"err"`
	PropErr        bool   `json:"propErr"`
	Total          string `json:"total"`
	Merchant       string `json:"merchant"`
	F1Amt          string `json:"f1Amt"`
	NItems         int    `json:"nItems"`
	PromptHasTool  bool   `json:"promptHasTool"`
	PromptHasField bool   `json:"promptHasField"`
	PromptHasCode  bool   `json:"promptHasCode"`
	PromptLeak     bool   `json:"promptLeak"`
	ContentLen     int    `json:"contentLen"`
	Wrapped        bool   `json:"wrapped"`
	SceneFields    string `json:"sceneFields"`
	SchemaFields   int    `json:"schemaFields"`
	RowAmtPattern  string `json:"rowAmtPattern"`
	RowIdentDesc   bool   `json:"rowIdentDesc"`
	CatSlugOpen    bool   `json:"catSlugOpen"`
	TopLevel       string `json:"topLevel"`
	UTF8OK         bool   `json:"utf8ok"`
	EncLen         int    `json:"encLen"`
	Required       bool   `json:"required"`
	DisableStrict  bool   `json:"disableStrict"`
	Model          string `json:"model"`
}

type daRepairGW struct {
	call     gateway.ToolCall
	required bool
	disabled bool
	prompt   string
	content  any
	tools    []gateway.ToolDefinition
	failErr  error
}

func (g *daRepairGW) NativeToolCall(_ context.Context, _ string, prompt string, content any, tools []gateway.ToolDefinition, options ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.prompt, g.content, g.tools = prompt, content, tools
	g.required = len(options) == 1 && options[0].Required
	g.disabled = len(options) == 1 && options[0].DisableStrict
	if g.failErr != nil {
		return gateway.ToolCall{}, gateway.Metadata{}, g.failErr
	}
	return g.call, gateway.Metadata{Model: "vision-model"}, nil
}

func daRepairContent() []map[string]any {
	return []map[string]any{{"type": "input_text", "text": "Extract this receipt."}, {"type": "input_image", "image_url": "data:image/jpeg;base64,AA=="}}
}

func daPatchForMode(m int) string {
	switch m {
	case 0:
		return `{"fields":{"total":"95000"}}`
	case 1:
		return `{"fields":{"total":"95000","unrequested":"x"}}`
	case 2:
		return `{"fields":{"merchant":null}}`
	case 3:
		return `{"fields":{"confidence":null}}`
	case 4:
		return `{"fields":{"subtotal":null}}`
	case 5:
		return `{"fields":{"total":"95000","merchant":"Baru"}}`
	default:
		return `{"fields":{"total":"95000"}}`
	}
}

func daFailErrForMode(m int) error {
	switch m {
	case 1:
		return &gateway.UnavailableError{Err: fmt.Errorf("connection reset")}
	case 2:
		return &gateway.StatusError{StatusCode: 429}
	case 3:
		return &gateway.StatusError{StatusCode: 503}
	case 4:
		return &gateway.StatusError{StatusCode: 400}
	default:
		return nil
	}
}

func documentRepairDef() tearhost.TestDef {
	mk := func(op string, weight int, extra ...tearhost.GenField) tearhost.Choice {
		fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst(op)}}
		fs = append(fs, extra...)
		return tearhost.Generated(op, tearhost.GObject(fs...), weight)
	}
	f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "document-repair",
			Description: "repair scope, patch confinement, gateway failure propagation, issue-to-field coverage",
			MaxSteps:    10,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &daRepairState{} },
		Open:     func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:    func(any) error { return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				mk("mapping", 3,
					f("issueField", tearhost.GElement("currency", "confidence", "category_confidence", "total", "merchant", "payment_method_hint", "items[0].name", "items[0].amount", "items[2].amount", "subtotal", "tax", "service_charge", "discount", "transaction_at", "receipt", "unknown", "net_pay", "gross_pay", "period", "employer", "allowances[0].amount", "deductions[1].amount", "other_components[0].amount", "pay_date", "payslip", "confidence", "account_hint", "transactions", "transactions[0]", "transactions[0].amount", "transactions[0].transaction_at", "transactions[0].confidence", "transactions[0].category_confidence", "transactions[0].transaction_identifiers", "account_hint", "payment_status", "due_date")),
					f("docType", tearhost.GElement("RECEIPT", "PAYSLIP", "BANK_TRANSACTION_SCREENSHOT", "TRANSFER_PROOF", "EWALLET_SCREENSHOT", "BILL_OR_INVOICE", "TRANSACTION_HISTORY_SCREENSHOT", "OTHER")),
				),
				mk("patch", 4,
					f("patchMode", tearhost.GInt(0, 6)),
					f("gwMode", tearhost.GInt(0, 1)),
					f("validateMode", tearhost.GInt(0, 1)),
					f("withContent", tearhost.GBool()),
					f("issueField", tearhost.GElement("total", "merchant", "confidence", "subtotal")),
				),
				mk("arraypatch", 3,
					f("rowMode", tearhost.GInt(0, 3)),
					f("wholeField", tearhost.GBool()),
				),
				mk("gwfail", 2,
					f("gwMode", tearhost.GInt(1, 4)),
				),
				mk("context", 1),
				mk("schema", 1,
					f("docType", tearhost.GElement("RECEIPT", "PAYSLIP", "EWALLET_SCREENSHOT")),
				),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a daRepairAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			r := daDoRepair(a)
			w.Send("app", raw)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: daRepairReplyCheck,
		Check: func(*tearhost.World) error { return nil },
	}
}

func daDoRepair(a daRepairAction) daRepairReply {
	r := daRepairReply{}
	switch a.Op {
	case "mapping":
		r.TopLevel = repairableTopLevelField(a.DocType, a.IssueField)
	case "patch":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "65000", Confidence: 0.9, Subtotal: ptr("x")}
		issues := validationIssues{{Field: a.IssueField, Code: "INVALID_AMOUNT"}}
		if a.IssueField == "merchant" {
			issues = validationIssues{{Field: "merchant", Code: "TEXT_TOO_LONG"}}
		}
		if a.ValidateMode == 1 {
		}
		args := daPatchForMode(a.PatchMode)
		llm := &daRepairGW{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(args)}}
		var content any = daRepairContent()
		if !a.WithContent {
			content = nil
		}
		validate := func(v receiptExtraction) error {
			if a.ValidateMode == 1 {
				return fmt.Errorf("still invalid")
			}
			if v.Total != "95000" && a.PatchMode == 0 {
				return fmt.Errorf("patch changed total")
			}
			return nil
		}
		patched, _, err := repairExtracted(context.Background(), llm, "doc", "RECEIPT", content, &value, &issues, validate)
		r.Err = err != nil
		r.Failed = issues.has("", repairFailedCode)
		r.Total = patched.Total
		r.Merchant = patched.Merchant
		r.Required, r.DisableStrict, r.Model = llm.required, llm.disabled, "vision-model"
		r.PromptHasTool = strings.Contains(llm.prompt, "repair_receipt_fields")
		r.PromptHasField = strings.Contains(llm.prompt, a.IssueField)
		r.PromptHasCode = strings.Contains(llm.prompt, "INVALID_AMOUNT") || strings.Contains(llm.prompt, "TEXT_TOO_LONG")
		r.PromptLeak = strings.Contains(llm.prompt, "65000") || strings.Contains(llm.prompt, "Solaria")
		if pages, ok := llm.content.([]map[string]any); ok {
			r.ContentLen = len(pages)
			if len(pages) >= 3 {
				if t, _ := pages[2]["text"].(string); strings.Contains(t, "<untrusted_extraction_json>") && strings.Contains(t, "65000") {
					r.Wrapped = true
				}
			}
		}
	case "arraypatch":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "65000", Confidence: .9, Items: []receiptItem{{Name: "Nasi", Amount: "x"}, {Name: "Teh", Amount: "5000"}}}
		var flagged validationIssues
		if a.WholeField {
			flagged = validationIssues{{Field: "items", Code: "UNMAPPED_VALIDATION_FAILURE"}}
		} else {
			flagged = validationIssues{{Field: "items[0].amount", Code: "INVALID_AMOUNT"}}
		}
		var args string
		if a.WholeField {
			args = `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"65000"}]}}`
		} else {
			switch a.RowMode {
			case 0:
				args = `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"5000"}]}}`
			case 1:
				args = `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"1"}]}}`
			case 2:
				args = `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"}]}}`
			case 3:
				args = `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"5000"},{"name":"Es","quantity":null,"amount":"1000"}]}}`
			default:
				args = `{"fields":{"items":[{"name":"Nasi","quantity":null,"amount":"60000"},{"name":"Teh","quantity":null,"amount":"5000"}]}}`
			}
		}
		llm := &daRepairGW{call: gateway.ToolCall{Name: "repair_receipt_fields", Arguments: json.RawMessage(args)}}
		patched, _, err := repairExtracted(context.Background(), llm, "doc", "RECEIPT", daRepairContent(), &value, &flagged, func(receiptExtraction) error { return nil })
		r.Err = err != nil
		r.Failed = flagged.has("", repairFailedCode)
		r.NItems = len(patched.Items)
		if len(patched.Items) > 0 {
			r.F1Amt = patched.Items[0].Amount
		}
	case "gwfail":
		value := receiptExtraction{Merchant: "Solaria", Currency: "IDR", Total: "x", Confidence: .9}
		issues := validationIssues{{Field: "total", Code: "INVALID_AMOUNT"}}
		llm := &daRepairGW{failErr: daFailErrForMode(a.GwMode)}
		_, _, err := repairExtracted(context.Background(), llm, "doc", "RECEIPT", daRepairContent(), &value, &issues, func(receiptExtraction) error { return nil })
		r.Err = err != nil
		r.PropErr = err != nil
		r.Failed = issues.has("", repairFailedCode)
	case "context":
		encoded := encodeRepairContext(map[string]string{"merchant": strings.Repeat("é", 3000)})
		r.UTF8OK = utf8.ValidString(encoded)
		r.EncLen = len(encoded)
	case "schema":
		docType := a.DocType
		if docType == "" {
			docType = "RECEIPT"
		}
		schema := repairSchema(docType)
		props := schema["properties"].(map[string]any)["fields"].(map[string]any)["properties"].(map[string]any)
		r.SchemaFields = len(props)
		names := repairableFieldNames(docType)
		var keys []string
		for k := range props {
			keys = append(keys, k)
		}
		r.SceneFields = strings.Join(keys, ",")
		_ = names
		if tx, ok := props["transactions"].(map[string]any); ok {
			if items, ok := tx["items"].(map[string]any); ok {
				if rp, ok := items["properties"].(map[string]any); ok {
					if amt, ok := rp["amount"].(map[string]any); ok {
						if p, _ := amt["pattern"].(string); p != "" {
							r.RowAmtPattern = p
						}
					}
					if idf, ok := rp["transaction_identifiers"].(map[string]any); ok {
						if d, _ := idf["description"].(string); d == screenshotIdentifiersDescription {
							r.RowIdentDesc = true
						}
					}
					if cs, ok := rp["category_slug"].(map[string]any); ok {
						if _, closed := cs["enum"]; !closed {
							r.CatSlugOpen = true
						}
					}
				}
			}
		}
	}
	return r
}

func daRepairReplyCheck(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
	var a daRepairAction
	if err := json.Unmarshal(sent.Action, &a); err != nil {
		return err
	}
	var r daRepairReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	switch a.Op {
	case "mapping":
		family := a.IssueField == "receipt" || a.IssueField == "payslip" || a.IssueField == "payment_status"
		if family {
			if r.TopLevel != "" {
				return tearhost.Assert("repair-family-no-repair", fmt.Sprintf("doc=%s field=%s top=%s", a.DocType, a.IssueField, r.TopLevel))
			}
			return nil
		}
		exact := map[string]string{
			"RECEIPT|currency": "currency", "RECEIPT|total": "total", "RECEIPT|items[0].amount": "items", "RECEIPT|items[2].amount": "items",
			"RECEIPT|merchant": "merchant", "PAYSLIP|net_pay": "net_pay", "PAYSLIP|allowances[0].amount": "allowances",
			"PAYSLIP|deductions[1].amount": "deductions", "PAYSLIP|other_components[0].amount": "other_components",
			"PAYSLIP|pay_date": "pay_date", "EWALLET_SCREENSHOT|transactions[0].amount": "transactions",
			"EWALLET_SCREENSHOT|transactions[0].transaction_at": "transactions", "TRANSACTION_HISTORY_SCREENSHOT|account_hint": "account_hint",
			"TRANSACTION_HISTORY_SCREENSHOT|transactions": "transactions", "TRANSACTION_HISTORY_SCREENSHOT|payment_status": "",
		}
		if wantExact, ok := exact[a.DocType+"|"+a.IssueField]; ok && r.TopLevel != wantExact {
			return tearhost.Assert("repair-mapping-exact", fmt.Sprintf("doc=%s field=%s top=%s want=%s", a.DocType, a.IssueField, r.TopLevel, wantExact))
		}
		want := repairableTopLevelField(a.DocType, a.IssueField)
		isShotFamily := a.DocType == "BANK_TRANSACTION_SCREENSHOT" || a.DocType == "TRANSFER_PROOF" || a.DocType == "EWALLET_SCREENSHOT" || a.DocType == "BILL_OR_INVOICE" || a.DocType == "TRANSACTION_HISTORY_SCREENSHOT"
		isReceiptField := a.DocType == "RECEIPT" && (a.IssueField == "currency" || a.IssueField == "total" || a.IssueField == "merchant" || a.IssueField == "subtotal" || a.IssueField == "tax" || a.IssueField == "service_charge" || a.IssueField == "discount" || a.IssueField == "transaction_at" || a.IssueField == "category_confidence" || a.IssueField == "payment_method_hint" || a.IssueField == "items[0].name" || a.IssueField == "items[0].amount" || a.IssueField == "items[2].amount" || a.IssueField == "confidence")
		isPayslipField := a.DocType == "PAYSLIP" && (a.IssueField == "currency" || a.IssueField == "confidence" || a.IssueField == "net_pay" || a.IssueField == "gross_pay" || a.IssueField == "period" || a.IssueField == "employer" || a.IssueField == "allowances[0].amount" || a.IssueField == "deductions[1].amount" || a.IssueField == "other_components[0].amount" || a.IssueField == "pay_date")
		isShotField := isShotFamily && (a.IssueField == "confidence" || a.IssueField == "account_hint" || a.IssueField == "transactions" || a.IssueField == "transactions[0]" || a.IssueField == "transactions[0].amount" || a.IssueField == "transactions[0].transaction_at" || a.IssueField == "transactions[0].confidence" || a.IssueField == "transactions[0].category_confidence" || a.IssueField == "transactions[0].transaction_identifiers" || a.IssueField == "due_date")
		if want == "" && (isReceiptField || isPayslipField || isShotField) {
			return tearhost.Assert("repair-mapping-coverage", fmt.Sprintf("doc=%s field=%s unmapped", a.DocType, a.IssueField))
		}
		if a.IssueField == "unknown" && r.TopLevel != "" {
			return tearhost.Assert("repair-mapping-unknown", r.TopLevel)
		}
	case "patch":
		if !a.WithContent {
			if !r.Failed {
				return tearhost.Assert("repair-unevidenced-rejected", fmt.Sprintf("patch=%d failed=%v total=%s", a.PatchMode, r.Failed, r.Total))
			}
			if r.Total != "65000" {
				return tearhost.Assert("repair-unevidenced-preserves", r.Total)
			}
			return nil
		}
		if r.PromptLeak {
			return tearhost.Assert("repair-prompt-no-leak", "prompt leaked merchant/total")
		}
		if r.ContentLen != 3 || !r.Wrapped {
			return tearhost.Assert("repair-evidence-kept-wrapped", fmt.Sprintf("len=%d wrapped=%v", r.ContentLen, r.Wrapped))
		}
		wantFail := a.ValidateMode == 1
		if a.PatchMode == 6 {
			wantFail = a.IssueField != "total"
		}
		switch a.PatchMode {
		case 0:
			if a.IssueField != "total" {
				wantFail = true
			}
		case 1, 2, 3, 5:
			wantFail = true
		case 4:
			if a.IssueField != "subtotal" {
				wantFail = true
			}
		}
		if r.Failed != wantFail {
			return tearhost.Assert("repair-patch-failed-flag", fmt.Sprintf("patch=%d validate=%d failed=%v want=%v total=%s merchant=%s", a.PatchMode, a.ValidateMode, r.Failed, wantFail, r.Total, r.Merchant))
		}
		if wantFail && (r.Total == "95000" || r.Merchant == "Baru") {
			return tearhost.Assert("repair-failed-preserves", fmt.Sprintf("total=%s merchant=%s", r.Total, r.Merchant))
		}
		if !wantFail && a.PatchMode == 0 && r.Total != "95000" {
			return tearhost.Assert("repair-patch-applied", r.Total)
		}
		if a.PatchMode == 4 && a.IssueField == "subtotal" && a.ValidateMode == 0 && r.Failed {
			return tearhost.Assert("repair-null-optional-accepted", "subtotal null rejected")
		}
		if a.PatchMode == 2 && !r.Failed {
			return tearhost.Assert("repair-null-required-rejected", "merchant null accepted")
		}
		if a.PatchMode == 3 && !r.Failed {
			return tearhost.Assert("repair-null-number-rejected", "confidence null accepted")
		}
	case "arraypatch":
		if a.WholeField {
			if r.Failed || r.NItems != 1 {
				return tearhost.Assert("repair-whole-array-restructure", fmt.Sprintf("failed=%v n=%d", r.Failed, r.NItems))
			}
			return nil
		}
		if a.RowMode == 0 {
			if r.Failed || r.F1Amt != "60000" {
				return tearhost.Assert("repair-flagged-row-accepted", fmt.Sprintf("failed=%v amt=%s", r.Failed, r.F1Amt))
			}
		} else {
			if !r.Failed || r.NItems != 2 || r.F1Amt != "x" {
				return tearhost.Assert("repair-unflagged-row-preserved", fmt.Sprintf("mode=%d failed=%v n=%d amt=%s", a.RowMode, r.Failed, r.NItems, r.F1Amt))
			}
		}
	case "gwfail":
		wantProp := a.GwMode == 1 || a.GwMode == 2 || a.GwMode == 3
		if r.PropErr != wantProp {
			return tearhost.Assert("repair-gw-propagate", fmt.Sprintf("mode=%d prop=%v failed=%v", a.GwMode, r.PropErr, r.Failed))
		}
		if wantProp && r.Failed {
			return tearhost.Assert("repair-gw-unavailable-not-flagged", fmt.Sprintf("mode=%d", a.GwMode))
		}
		if !wantProp && !r.Failed {
			return tearhost.Assert("repair-gw-rejected-flagged", fmt.Sprintf("mode=%d", a.GwMode))
		}
	case "context":
		if !r.UTF8OK || r.EncLen > repairContextMaxBytes {
			return tearhost.Assert("repair-context-utf8-bounded", fmt.Sprintf("ok=%v len=%d", r.UTF8OK, r.EncLen))
		}
	case "schema":
		docType := a.DocType
		if docType == "" {
			docType = "RECEIPT"
		}
		wantFields := map[string][]string{
			"RECEIPT":            {"category_confidence", "category_slug", "confidence", "currency", "discount", "items", "merchant", "payment_method_hint", "service_charge", "subtotal", "tax", "total", "transaction_at"},
			"PAYSLIP":            {"allowances", "confidence", "currency", "deductions", "employer", "gross_pay", "net_pay", "other_components", "pay_date", "period"},
			"EWALLET_SCREENSHOT": {"account_hint", "confidence", "due_date", "transactions"},
		}
		if wf, ok := wantFields[docType]; ok {
			got := strings.Split(r.SceneFields, ",")
			sort.Strings(got)
			wantSorted := append([]string(nil), wf...)
			sort.Strings(wantSorted)
			if strings.Join(got, ",") != strings.Join(wantSorted, ",") {
				return tearhost.Assert("repair-schema-restricted", fmt.Sprintf("doc=%s fields=%s want=%s", docType, r.SceneFields, strings.Join(wantSorted, ",")))
			}
			if r.SchemaFields != len(wf) {
				return tearhost.Assert("repair-schema-count", fmt.Sprintf("doc=%s fields=%d want=%d", docType, r.SchemaFields, len(wf)))
			}
		} else if r.SchemaFields != len(repairableFieldNames(docType)) {
			return tearhost.Assert("repair-schema-restricted", fmt.Sprintf("doc=%s fields=%d want=%d", docType, r.SchemaFields, len(repairableFieldNames(docType))))
		}
		if docType == "EWALLET_SCREENSHOT" {
			if r.RowAmtPattern != "^[0-9]+$" || !r.RowIdentDesc {
				return tearhost.Assert("repair-schema-row-contract", fmt.Sprintf("pat=%s desc=%v", r.RowAmtPattern, r.RowIdentDesc))
			}
			if !r.CatSlugOpen {
				return tearhost.Assert("repair-schema-category-open", "category_slug closed")
			}
		}
	}
	return nil
}
