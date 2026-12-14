package document

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"strconv"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(dbProcessorDef())
}

type dbPRState struct {
	N int `json:"n"`
}

type dbPRAction struct {
	Op          string  `json:"op"`
	Type        string  `json:"type"`
	Conf        float64 `json:"conf"`
	ArgsMode    int     `json:"argsMode"`
	QtyMode     int     `json:"qtyMode"`
	PriceMode   int     `json:"priceMode"`
	DateMode    int     `json:"dateMode"`
	UnitMode    int     `json:"unitMode"`
	InstLen     int     `json:"instLen"`
	PayloadMode int     `json:"payloadMode"`
	MutKind     int     `json:"mutKind"`
}

type dbPRReply struct {
	Op          string `json:"op"`
	Err         bool   `json:"err"`
	DocType     string `json:"docType,omitempty"`
	Model       string `json:"model,omitempty"`
	Required    bool   `json:"required"`
	Allowed     bool   `json:"allowed"`
	ToolName    string `json:"toolName,omitempty"`
	SchemaLeak  bool   `json:"schemaLeak"`
	SchemaEmpty bool   `json:"schemaEmpty"`
	ObsErr      bool   `json:"obsErr"`
	QtyValid    bool   `json:"qtyValid"`
	PriceValid  bool   `json:"priceValid"`
	DateErr     bool   `json:"dateErr"`
	DocID       string `json:"docId,omitempty"`
	PromptHas   bool   `json:"promptHas"`
	PromptNever bool   `json:"promptNever"`
	Same        bool   `json:"same"`
	Diff        bool   `json:"diff"`
	NoEmail     bool   `json:"noEmail"`
}

type dbFakeGW struct {
	call     gateway.ToolCall
	required bool
	toolName string
	tools    int
}

func (g *dbFakeGW) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, options ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.tools = len(tools)
	if len(tools) >= 1 {
		g.toolName = tools[0].Name
	}
	g.required = len(options) == 1 && options[0].Required
	return g.call, gateway.Metadata{Model: "vision-model"}, nil
}

var dbQtyRe = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,19})(?:\.[0-9]{1,10})?$`)

func dbQtyForMode(m int) *string {
	var s string
	switch m {
	case 0:
		s = "12.5"
	case 1:
		s = "0.1234567890"
	case 2:
		s = "-1"
	case 3:
		s = "abc"
	case 4:
		s = "1/2"
	case 5:
		s = "1e3"
	case 6:
		s = "123456789012345678901"
	case 7:
		s = "0.12345678901"
	case 8:
		s = "01"
	case 9:
		s = " 1 "
	default:
		return nil
	}
	return &s
}

func dbPriceForMode(m int) *string {
	var s string
	switch m {
	case 0:
		s = "1000"
	case 1:
		s = "-1000"
	case 2:
		s = "1.5"
	case 3:
		s = "0"
	case 4:
		s = "999999999999999999999"
	case 5:
		s = "abc"
	default:
		return nil
	}
	return &s
}

func dbProcessorDef() tearhost.TestDef {
	mk := func(op string, weight int, extra ...tearhost.GenField) tearhost.Choice {
		fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst(op)}}
		fs = append(fs, extra...)
		return tearhost.Generated(op, tearhost.GObject(fs...), weight)
	}
	f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-processor",
			Description: "document classification allowlist, wealth observation numerics/schema, payload decode, traversal-free reads and classification prompt",
			MaxSteps:    10,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &dbPRState{} },
		Open:     func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:    func(any) error { return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				mk("classify", 4,
					f("type", tearhost.GElement("RECEIPT", "PAYSLIP", "WEALTH_OBSERVATION", "OTHER_FINANCIAL_DOCUMENT", "EXECUTABLE", "", "receipt")),
					f("conf", tearhost.GElement(0.98, 0.5, 0.0, 1.0, 1.5, -0.1)),
					f("argsMode", tearhost.GInt(0, 3)),
				),
				mk("wealth", 4,
					f("qtyMode", tearhost.GInt(0, 10)),
					f("priceMode", tearhost.GInt(0, 6)),
					f("dateMode", tearhost.GInt(0, 3)),
					f("unitMode", tearhost.GInt(0, 2)),
					f("instLen", tearhost.GElement(5, 160, 161, 161, 161, 200)),
					f("conf", tearhost.GElement(0.98, 0.5, 1.5)),
				),
				mk("payloadprompt", 2,
					f("payloadMode", tearhost.GInt(0, 3)),
				),
				mk("candset", 3,
					f("mutKind", tearhost.GInt(0, 6)),
				),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbPRAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			r := dbPRDo(a)
			w.Send("app", raw)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: dbPRReplyFn,
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbPRDo(a dbPRAction) dbPRReply {
	r := dbPRReply{Op: a.Op}
	switch a.Op {
	case "classify":
		args := `{"document_type":"` + a.Type + `","confidence":` + strconv.FormatFloat(a.Conf, 'f', -1, 64) + `,"reason":"visible"}`
		switch a.ArgsMode {
		case 1:
			args = `{"document_type":"` + a.Type + `","confidence":` + strconv.FormatFloat(a.Conf, 'f', -1, 64) + `,"reason":"visible","extra":true}`
		case 2:
			args = `{"document_type":"` + a.Type + `","confidence":` + strconv.FormatFloat(a.Conf, 'f', -1, 64) + `,"reason":"visible"}{}`
		case 3:
			args = `{"document_type":"` + a.Type + `","confidence":0.98}`
		}
		gw := &dbFakeGW{call: gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(args)}}
		res, meta, err := (&Processor{gateway: gw}).classify(context.Background(), "document-1", nil)
		r.Err = err != nil
		r.DocType = res.DocumentType
		r.Model = meta.Model
		r.Required = gw.required
		r.ToolName = gw.toolName
		r.Allowed = allowedType(a.Type)
		return r
	case "wealth":
		qty := dbQtyForMode(a.QtyMode)
		price := dbPriceForMode(a.PriceMode)
		var date *string
		switch a.DateMode {
		case 1:
			d := "2026-09-23"
			date = &d
		case 2:
			d := "23/09/2026"
			date = &d
		}
		var unit *string
		switch a.UnitMode {
		case 1:
			u := "gram"
			unit = &u
		case 2:
			u := strings.Repeat("u", 41)
			unit = &u
		}
		inst := strings.Repeat("i", a.InstLen)
		if a.InstLen == 5 {
			inst = "Bibit"
		}
		argsObj := map[string]any{
			"institution": inst, "account_hint": "Reksadana", "observed_value_idr": "42700000",
			"quantity": qty, "unit": unit, "unit_price_idr": price, "observed_date": date, "confidence": a.Conf,
		}
		raw, _ := json.Marshal(argsObj)
		gw := &dbFakeGW{call: gateway.ToolCall{Name: "extract_wealth_observation", Arguments: raw}}
		value, _, err := (&Processor{gateway: gw}).extractWealthObservation(context.Background(), "document-1", nil)
		r.ObsErr = err != nil
		r.Required = gw.required
		r.ToolName = gw.toolName
		if err == nil {
			r.QtyValid = validOptionalDecimal(value.Quantity)
			r.PriceValid = validOptionalWholeMoney(value.UnitPriceIDR)
			_, derr := observationDate(value.ObservedDate)
			r.DateErr = derr != nil
		} else {
			r.QtyValid = false
			r.PriceValid = false
			_, derr := observationDate(date)
			r.DateErr = derr != nil
		}
		enc, _ := json.Marshal(wealthObservationSchema())
		r.SchemaLeak = strings.Contains(string(enc), "wealth_account_id") || strings.Contains(string(enc), "household_id") || strings.Contains(string(enc), "transaction_id")
		r.SchemaEmpty = string(enc) == "{}" || string(enc) == "null"
		return r
	case "payloadprompt":
		var raw json.RawMessage
		switch a.PayloadMode {
		case 0:
			raw = json.RawMessage(`{"document_id":"document-1"}`)
		case 1:
			raw = json.RawMessage(`{}`)
		case 2:
			raw = json.RawMessage(`{"document_id":""}`)
		default:
			raw = json.RawMessage(`not json`)
		}
		p, err := DecodePayload(raw)
		r.Err = err != nil
		r.DocID = p.DocumentID
		r.PromptHas = strings.Contains(classificationPrompt, "current balance") && strings.Contains(classificationPrompt, "transaction-history")
		r.PromptNever = strings.Contains(classificationPrompt, "never a Wealth observation")
		return r
	case "candset":
		chosen := matchCandidate{ID: "chosen", Score: 0.95}
		runner := matchCandidate{ID: "runner-up", Score: 0.75}
		decided := []matchCandidate{chosen, runner}
		var now []matchCandidate
		switch a.MutKind {
		case 0:
			now = []matchCandidate{chosen, runner}
		case 1:
			now = []matchCandidate{chosen}
		case 2:
			now = []matchCandidate{runner}
		case 3:
			now = []matchCandidate{chosen, runner, {ID: "new", Score: 0.7}}
		case 4:
			now = []matchCandidate{chosen, {ID: "runner-up", Score: 0.9}}
		case 5:
			now = []matchCandidate{{ID: "chosen", Score: 0.8}, runner}
		default:
			now = nil
		}
		r.Same = sameScreenshotCandidates(decided, now)
		r.Diff = sameScreenshotCandidates(nil, nil)
		dup := []matchCandidate{chosen, chosen}
		r.NoEmail = !sameScreenshotCandidates(dup, dup)
		return r
	}
	return r
}

func dbPRReplyFn(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
	var a dbPRAction
	if err := json.Unmarshal(sent.Action, &a); err != nil {
		return err
	}
	var r dbPRReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	allowedTypes := map[string]bool{
		"RECEIPT": true, "PAYSLIP": true, "BANK_TRANSACTION_SCREENSHOT": true, "TRANSFER_PROOF": true,
		"EWALLET_SCREENSHOT": true, "BILL_OR_INVOICE": true, "TRANSACTION_HISTORY_SCREENSHOT": true,
		"WEALTH_OBSERVATION": true, "OTHER_FINANCIAL_DOCUMENT": true, "NON_FINANCIAL_OR_UNSUPPORTED": true,
	}
	switch a.Op {
	case "classify":
		wantStrictErr := a.ArgsMode == 1 || a.ArgsMode == 2
		if err := tearhost.ExpectEqual("processor-classify-strict-decode", r.Err, wantStrictErr); err != nil {
			return err
		}
		if !wantStrictErr {
			if err := tearhost.ExpectEqual("processor-classify-type", r.DocType, a.Type); err != nil {
				return err
			}
			if err := tearhost.ExpectEqual("processor-classify-model", r.Model, "vision-model"); err != nil {
				return err
			}
		}
		if err := tearhost.ExpectEqual("processor-classify-native-required", r.Required, true); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("processor-classify-tool-name", r.ToolName, "classify_financial_document"); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("processor-allowed-type", r.Allowed, allowedTypes[a.Type]); err != nil {
			return err
		}
		return nil
	case "wealth":
		qtyValid := true
		if q := dbQtyForMode(a.QtyMode); q != nil {
			trimmed := strings.TrimSpace(*q)
			qtyValid = trimmed == "" || dbQtyRe.MatchString(trimmed)
		}
		priceValid := true
		if p := dbPriceForMode(a.PriceMode); p != nil {
			priceValid = dbPayslipCanon.MatchString(strings.TrimSpace(*p)) || strings.TrimSpace(*p) == "0"
		}
		instBad := a.InstLen > 160
		unitBad := a.UnitMode == 2
		confBad := a.Conf < 0 || a.Conf > 1
		wantObsErr := instBad || unitBad || confBad
		if err := tearhost.ExpectEqual("processor-wealth-extract-gate", r.ObsErr, wantObsErr); err != nil {
			return err
		}
		if !wantObsErr {
			if err := tearhost.ExpectEqual("processor-wealth-qty-rule", r.QtyValid, qtyValid); err != nil {
				return err
			}
			if err := tearhost.ExpectEqual("processor-wealth-price-rule", r.PriceValid, priceValid); err != nil {
				return err
			}
		}
		if err := tearhost.ExpectEqual("processor-wealth-required", r.Required, true); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("processor-wealth-schema-no-ids", r.SchemaLeak, false); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("processor-wealth-schema-present", r.SchemaEmpty, false); err != nil {
			return err
		}
		dateBad := a.DateMode == 2
		if err := tearhost.ExpectEqual("processor-wealth-date", r.DateErr, dateBad); err != nil {
			return err
		}
		return nil
	case "payloadprompt":
		wantErr := a.PayloadMode != 0
		if err := tearhost.ExpectEqual("processor-payload-needs-id", r.Err, wantErr); err != nil {
			return err
		}
		if a.PayloadMode == 0 {
			if err := tearhost.ExpectEqual("processor-payload-id", r.DocID, "document-1"); err != nil {
				return err
			}
		}
		if err := tearhost.ExpectEqual("processor-prompt-separates-balance", r.PromptHas, true); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("processor-prompt-never-wealth", r.PromptNever, true); err != nil {
			return err
		}
		return nil
	case "candset":
		wantSame := a.MutKind == 0
		if err := tearhost.ExpectEqual("compat-candidate-recheck", r.Same, wantSame); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("compat-candidate-empty-same", r.Diff, true); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("compat-candidate-dup-never-same", r.NoEmail, true); err != nil {
			return err
		}
		return nil
	}
	return nil
}
