package document

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-processor", []string{
		"decode-payload",
		"allowed-types",
		"classify-native-tool",
		"classify-invalid-args",
		"classification-prompt",
		"wealth-schema",
		"wealth-invalid-numerics",
		"read-document-traversal",
	}, func(app *doc2App, c string) error {
		switch c {
		case "decode-payload":
			payload, err := DecodePayload(json.RawMessage(`{"document_id":"document-1"}`))
			if err != nil {
				return err
			}
			return doc2Eq("document id", payload.DocumentID, "document-1")
		case "allowed-types":
			return doc2OK("allowlist", allowedType("PAYSLIP") && allowedType("RECEIPT") && !allowedType("EXECUTABLE"))
		case "classify-native-tool":
			llm := &doc2ClassificationGateway{call: gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(`{"document_type":"RECEIPT","confidence":0.98,"reason":"merchant and total are visible"}`)}}
			result, metadata, err := (&Processor{gateway: llm}).classify(context.Background(), "document-1", []map[string]any{{"type": "input_text", "text": "classify"}})
			if err != nil {
				return err
			}
			if err := doc2OK("native tool required", llm.options.Required); err != nil {
				return err
			}
			if err := doc2Eq("document type", result.DocumentType, "RECEIPT"); err != nil {
				return err
			}
			return doc2Eq("metadata model", metadata.Model, "vision-model")
		case "classify-invalid-args":
			for _, arguments := range []string{
				`{"document_type":"RECEIPT","confidence":0.98,"reason":"receipt","extra":true}`,
				`{"document_type":"RECEIPT","confidence":0.98,"reason":"receipt"}{}`,
			} {
				llm := &doc2ClassificationGateway{call: gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(arguments)}}
				if _, _, err := (&Processor{gateway: llm}).classify(context.Background(), "document-1", nil); err == nil {
					return tearhost.Assert("invalid arguments rejected", arguments)
				}
			}
			return nil
		case "classification-prompt":
			return doc2OK("prompt separates balance from history", strings.Contains(classificationPrompt, "current balance") && strings.Contains(classificationPrompt, "transaction-history") && strings.Contains(classificationPrompt, "never a Wealth observation"))
		case "wealth-schema":
			llm := &doc2WealthObservationGateway{call: gateway.ToolCall{Name: "extract_wealth_observation", Arguments: json.RawMessage(`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":null,"unit":null,"unit_price_idr":null,"observed_date":null,"confidence":0.98}`)}}
			value, _, err := (&Processor{gateway: llm}).extractWealthObservation(context.Background(), "document-1", nil)
			if err != nil {
				return err
			}
			if err := doc2Eq("observed value", value.ObservedValueIDR, "42700000"); err != nil {
				return err
			}
			if err := doc2OK("schema required", llm.required); err != nil {
				return err
			}
			encoded, _ := json.Marshal(wealthObservationSchema())
			if string(encoded) == "" || string(encoded) == "null" || string(encoded) == "{}" || string(encoded) == "[]" {
				return tearhost.Assert("wealth schema present", "empty")
			}
			if strings.Contains(string(encoded), "wealth_account_id") || strings.Contains(string(encoded), "household_id") || strings.Contains(string(encoded), "transaction_id") {
				return tearhost.Assert("wealth schema hides canonical ids", string(encoded))
			}
			return nil
		case "wealth-invalid-numerics":
			for _, arguments := range []string{
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"-1","unit":"unit","unit_price_idr":"1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"abc","unit":"unit","unit_price_idr":"1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"1/2","unit":"unit","unit_price_idr":"1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"1e3","unit":"unit","unit_price_idr":"1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"123456789012345678901","unit":"unit","unit_price_idr":"1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"0.12345678901","unit":"unit","unit_price_idr":"1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"1","unit":"unit","unit_price_idr":"-1000","observed_date":null,"confidence":0.98}`,
				`{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":"1","unit":"unit","unit_price_idr":"1.5","observed_date":null,"confidence":0.98}`,
			} {
				llm := &doc2WealthObservationGateway{call: gateway.ToolCall{Name: "extract_wealth_observation", Arguments: json.RawMessage(arguments)}}
				value, _, err := (&Processor{gateway: llm}).extractWealthObservation(context.Background(), "document-1", nil)
				if err != nil {
					continue
				}
				if validOptionalDecimal(value.Quantity) && validOptionalWholeMoney(value.UnitPriceIDR) {
					return tearhost.Assert("invalid optional numerics rejected", arguments)
				}
			}
			return nil
		case "read-document-traversal":
			root, err := os.MkdirTemp("", "doc2-blob")
			if err != nil {
				return err
			}
			defer os.RemoveAll(root)
			outside := filepath.Join(filepath.Dir(root), "outside-finance-document")
			if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
				return err
			}
			defer os.Remove(outside)
			storage, err := blob.NewLocal(root)
			if err != nil {
				return err
			}
			processor := &Processor{storage: storage}
			if _, err := processor.readDocument(context.Background(), "../outside-finance-document"); err == nil {
				return tearhost.Assert("path traversal rejected", "accepted")
			}
			return nil
		}
		return nil
	}))
}
