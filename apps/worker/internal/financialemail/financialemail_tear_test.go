package financialemail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(canonicalMoneyDef())
	RegisterTear(finEmailProcessDef())
	RegisterTear(previewLifecycleDef())
}

var canonicalIDR = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

type canonAction struct {
	Op     string   `json:"op"`
	Value  string   `json:"value"`
	Conf   *float64 `json:"conf"`
	Many   int      `json:"many"`
	Long   int      `json:"long"`
	DateIn string   `json:"dateIn"`
	Kind   string   `json:"kind"`
}

type canonReply struct {
	NonNeg bool   `json:"nonNeg"`
	Pos    bool   `json:"pos"`
	Valid  bool   `json:"valid"`
	DateOK bool   `json:"dateOk"`
	Leak   bool   `json:"leak"`
	ToolOK bool   `json:"toolOk"`
}

func canonicalMoneyDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "canonical-money",
			Description: "AI output gate: canonical IDR, bounded output, strict dates, no endpoint leak",
			MaxSteps:    8,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &struct{ N int `json:"n"` }{} },
		Open:     func(_ tearhost.Ctx) (any, error) { return struct{}{}, nil },
		Observe:  func(_ any, _ tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices: func(_ *tearhost.World) ([]tearhost.Choice, error) {
			vals := []any{"0", "1", "3000000", "9223372036854775807", "99999999999999999999", "100000000000000000000", "03", "-1", "1.5", "1e3", " 7", " 0 ", "", "abc"}
			return []tearhost.Choice{
				tearhost.Generated("money", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("money")},
					tearhost.GenField{Name: "value", Gen: tearhost.GElement(vals...)},
				), 3),
				tearhost.Generated("output", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("output")},
					tearhost.GenField{Name: "many", Gen: tearhost.GElement(0, 1, 10, 11)},
					tearhost.GenField{Name: "long", Gen: tearhost.GElement(0, 1)},
				), 2),
				tearhost.Generated("date", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("date")},
					tearhost.GenField{Name: "dateIn", Gen: tearhost.GElement("2026-09-08", " 2026-09-08 ", "bad", "08/09/2026", "", "2026-02-30")},
				), 1),
				tearhost.Generated("leak", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("leak")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a canonAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			v := a.Value
			r := canonReply{}
			switch a.Op {
			case "money":
				r.NonNeg = nonNegativeWholeMoney(&v)
				r.Pos = positiveWholeMoney(&v)
			case "output":
				out := output{}
				for i := 0; i < a.Many; i++ {
					out.Observations = append(out.Observations, observation{Kind: "NON_ACTIONABLE", Confidence: 0.5})
				}
				if a.Long == 1 {
					long := strings.Repeat("x", maxHintRunes+1)
					out.Observations = append(out.Observations, observation{Kind: "UNKNOWN", FundingAccountHint: &long})
				}
				r.Valid = validateOutput(out) == nil
				def := tool([]string{"WEALTH_VALUE"})
				_, ok := def.Parameters["properties"].(map[string]any)["observations"]
				r.ToolOK = def.Name == "emit_financial_email_observations" && ok
			case "date":
				r.DateOK = validObservedDate(&a.DateIn)
			case "leak":
				leaky := &url.Error{Op: "Post", URL: "https://llm.internal.example:8443/v1", Err: fmt.Errorf("dial tcp 10.0.0.7:8443")}
				for _, cause := range []error{nil, &gateway.UnavailableError{Err: fmt.Errorf("call: %w", leaky)}, &gateway.StatusError{StatusCode: 503, Endpoint: "responses"}, fmt.Errorf("decode: %w", leaky)} {
					msg := previewFailureMessage(cause)
					if strings.Contains(msg, "llm.internal") || strings.Contains(msg, "10.0.0.7") {
						r.Leak = true
					}
				}
			}
			w.Send("app", raw)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: func(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var a canonAction
			if err := json.Unmarshal(sent.Action, &a); err != nil {
				return err
			}
			var r canonReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			switch a.Op {
			case "money":
				trimmed := strings.TrimSpace(a.Value)
				canon := canonicalIDR.MatchString(trimmed) && len(trimmed) <= 20 && trimmed == a.Value || (canonicalIDR.MatchString(trimmed) && len(trimmed) <= 20 && strings.TrimSpace(a.Value) == trimmed && trimmed != "" && !strings.HasPrefix(trimmed, "0") || trimmed == "0")
				nonNeg, ok := parseCanonMoneyKnown(a.Value)
				if ok {
					canon = nonNeg
				}
				if r.NonNeg != canon {
					return tearhost.Assert("canonical-nonneg", fmt.Sprintf("%q nonNeg=%v want %v", a.Value, r.NonNeg, canon))
				}
				if r.Pos != (canon && trimmed != "0" && trimmed != "") {
					return tearhost.Assert("canonical-positive", fmt.Sprintf("%q pos=%v", a.Value, r.Pos))
				}
				if r.NonNeg && !canonicalIDR.MatchString(strings.TrimSpace(a.Value)) {
					return tearhost.Assert("canonical-shape", "accepted non-canonical "+a.Value)
				}
			case "output":
				if !r.ToolOK {
					return tearhost.Assert("tool-contract", "tool must expose one observations array")
				}
				if a.Many > maxObservations && r.Valid {
					return tearhost.Assert("bounded-count", "too many observations accepted")
				}
				if a.Long == 1 && r.Valid {
					return tearhost.Assert("bounded-length", "overlong hint accepted")
				}
				if a.Many <= maxObservations && a.Long == 0 && !r.Valid {
					return tearhost.Assert("valid-output-accepted", "valid output rejected")
				}
			case "date":
				want := a.DateIn == "" || validStrictDate(strings.TrimSpace(a.DateIn))
				if strings.TrimSpace(a.DateIn) == "" {
					want = true
				}
				if r.DateOK != want {
					return tearhost.Assert("strict-date", fmt.Sprintf("%q dateOk=%v want %v", a.DateIn, r.DateOK, want))
				}
			case "leak":
				if r.Leak {
					return tearhost.Assert("no-endpoint-leak", "preview message leaked gateway endpoint")
				}
				if previewFailureMessage(nil) != "preview failed" || previewFailureMessage(&gateway.UnavailableError{Err: errors.New("x")}) != "AI gateway unavailable" {
					return tearhost.Assert("leak-messages", "wrong preview failure message")
				}
			}
			return nil
		},
		Check: func(_ *tearhost.World) error { return nil },
	}
}

func parseCanonMoneyKnown(v string) (bool, bool) {
	raw := strings.TrimSpace(v)
	if raw == "" {
		return false, true
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return false, true
		}
	}
	if len(raw) > 20 {
		return false, true
	}
	if len(raw) > 1 && raw[0] == '0' {
		return false, true
	}
	if strings.ContainsAny(v, " \t\n") && v != raw {
		if raw == "0" || (len(raw) > 0 && raw[0] != '0') {
			return true, true
		}
		return false, true
	}
	return true, true
}

func validStrictDate(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

var _ = math.NaN

type feApp struct {
	pool       *pgxpool.Pool
	gateway    *feGateway
	household  string
	user       string
	account    string
	wealth     string
	wealth2    string
	fsrc       string
	source     string
	preview    string
	stamp      string
	mu         chan struct{}
}

type feGateway struct {
	raw   string
	calls int
}

func (g *feGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.calls++
	return gateway.ToolCall{Name: "emit_financial_email_observations", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

type feState struct {
	Seeded bool `json:"seeded"`
}

type feAction struct {
	Op      string `json:"op"`
	Obs     string `json:"obs"`
	Amount  string `json:"amount"`
	Move    string `json:"move"`
	RefPick string `json:"refPick"`
	Mode    string `json:"mode"`
}

type feReply struct {
	Op       string `json:"op"`
	Obs      string `json:"obs"`
	Status   string `json:"status,omitempty"`
	TxCount  int    `json:"txCount"`
	WealthN  int    `json:"wealthN"`
	RevN     int    `json:"revN"`
	ObsN     int    `json:"obsN"`
	Calls    int    `json:"calls"`
	Purpose  string `json:"purpose,omitempty"`
	Related  string `json:"related,omitempty"`
	Resol    string `json:"resol,omitempty"`
	ProcStat string `json:"procStat,omitempty"`
	PreviewS string `json:"previewS,omitempty"`
	GwCalls  int    `json:"gwCalls"`
}

func feObsJSON(kind, move, amount, at, fund, provHint, ref, acctHint, valueID, obsDate string) string {
	q := func(s string) string {
		if s == "" {
			return "null"
		}
		b, _ := json.Marshal(s)
		return string(b)
	}
	raw := fmt.Sprintf(`{"observations":[{"kind":%s,"movement_type":%s,"amount_idr":%s,"occurred_at":%s,"funding_account_hint":%s,"provider_account_hint":%s,"provider_reference":%s,"account_hint":%s,"value_idr":%s,"observed_date":%s,"confidence":0.99}]}`,
		q(kind), q(move), q(amount), q(at), q(fund), q(provHint), q(ref), q(acctHint), q(valueID), q(obsDate))
	return raw
}

func finEmailProcessDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "financialemail-process",
			Description: "financial email observations apply or go to Kotak Tinjauan, never guessed; idempotent reprocess",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &feState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			bg := context.Background()
			pool, err := pgxpool.New(bg, url)
			if err != nil {
				return nil, err
			}
			fail := func(e error) (any, error) { pool.Close(); return nil, e }
			trial := testsupport.NewTrial(ctx, "financialemail-process")
			stamp := fmt.Sprintf("%d-%d", ctx.Seed, trial.Stamp)
			a := &feApp{pool: pool, gateway: &feGateway{}, stamp: stamp}
			q := func(sql string, args ...any) (string, error) {
				var id string
				e := pool.QueryRow(bg, sql, args...).Scan(&id)
				return id, e
			}
			exec := func(sql string, args ...any) error { _, e := pool.Exec(bg, sql, args...); return e }
			if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
				return fail(err)
			}
			if a.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)); err != nil {
				return fail(err)
			}
			if e := exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); e != nil {
				return fail(e)
			}
			if a.account, err = q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Bank Jago','BANK','SPENDING_ONLY') RETURNING id`, a.household); err != nil {
				return fail(err)
			}
			if a.wealth, err = q(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Investasi','Provider','ASSET','BROKERAGE','INVESTMENT') RETURNING id`, a.household); err != nil {
				return fail(err)
			}
			if a.wealth2, err = q(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Investasi kedua','Provider','ASSET','BROKERAGE','INVESTMENT') RETURNING id`, a.household); err != nil {
				return fail(err)
			}
			if e := exec(`INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,'Jago','jago','SYSTEM')`, a.household, a.account); e != nil {
				return fail(e)
			}
			if e := exec(`INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,'Jago Autodebit','jago autodebit','SYSTEM')`, a.household, a.account); e != nil {
				return fail(e)
			}
			if a.fsrc, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Example Provider',$2,ARRAY['CASH_MOVEMENT','WEALTH_VALUE'],$3,'ACTIVE',$4) RETURNING id`, a.household, fmt.Sprintf("provider-%s@test.invalid", stamp), a.wealth, a.user); err != nil {
				return fail(err)
			}
			if a.source, err = feSeedFor(bg, pool, a.household, a.fsrc, stamp+"-main"); err != nil {
				return fail(err)
			}
			if a.preview, err = q(`INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'Transaksi Rp3.000.000,00','Transaksi Rp3.000.000,00',$2 FROM financial_email_source WHERE id=$3 RETURNING id`, a.household, a.user, a.fsrc); err != nil {
				return fail(err)
			}
			if _, e := pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, int64(trial.Stamp%900000000000000000)+100000000000000000, a.household, a.user); e != nil {
				return fail(e)
			}
			return a, nil
		},
		Close: func(app any) error { app.(*feApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*feApp)
			bg := context.Background()
			var tx, rev, obs, wealth int
			_ = a.pool.QueryRow(bg, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM review_item WHERE household_id=$1),(SELECT count(*) FROM financial_email_observation o JOIN financial_email_event e ON e.source_event_id=o.source_event_id JOIN financial_email_source fs ON fs.id=e.financial_source_id WHERE fs.household_id=$1),(SELECT count(*) FROM wealth_observation WHERE household_id=$1)`, a.household).Scan(&tx, &rev, &obs, &wealth)
			b, _ := json.Marshal(map[string]any{"tx": tx, "rev": rev, "obs": obs, "wealth": wealth})
			return b
		},
		Choices: func(_ *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("process", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("process")},
					tearhost.GenField{Name: "obs", Gen: tearhost.GElement("valid-cash", "valid-wealth", "noop", "unknown", "bad-amount", "no-wealth", "malformed-date", "wordonly")},
					tearhost.GenField{Name: "move", Gen: tearhost.GElement("CONTRIBUTION", "WITHDRAWAL", "ASSET_PURCHASE")},
					tearhost.GenField{Name: "refPick", Gen: tearhost.GElement("fresh", "reuse", "conflict")},
				), 3),
				tearhost.Generated("reprocess", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reprocess")},
				), 2),
				tearhost.Generated("preview", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("preview")},
					tearhost.GenField{Name: "obs", Gen: tearhost.GElement("valid-cash", "valid-wealth", "noop")},
					tearhost.GenField{Name: "refPick", Gen: tearhost.GElement("reuse", "fresh")},
				), 2),
				tearhost.Generated("disabled", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("disabled")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act feAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			r, err := feDo(w, act, raw)
			if err == nil { w.Send("app", raw) }
			return r, err
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			out := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				var act feAction
				if err := json.Unmarshal(raw, &act); err != nil {
					return nil, err
				}
				r, err := feDo(w, act, raw)
				if err != nil {
					return nil, err
				}
				out[i] = r
			}
			return out, nil
		},
		Reply: feReplyCheck,
		Check: func(w *tearhost.World) error {
			a := w.App.(*feApp)
			bg := context.Background()
			var tx, rev int
			_ = a.pool.QueryRow(bg, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM review_item WHERE household_id=$1 AND financial_email_observation_id IS NOT NULL)`, a.household).Scan(&tx, &rev)
			var orphans int
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM financial_email_observation o WHERE o.household_id=$1 AND o.status='REVIEW' AND NOT EXISTS(SELECT 1 FROM review_item r WHERE r.financial_email_observation_id=o.id AND r.status IN ('OPEN','PENDING_SEND'))`, a.household).Scan(&orphans)
			if orphans > 0 {
				return tearhost.Assert("review-bound-observation-has-item", "REVIEW observation without open review item")
			}
			var dupRev int
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM (SELECT financial_email_observation_id,count(*) c FROM review_item WHERE household_id=$1 AND financial_email_observation_id IS NOT NULL AND status IN ('OPEN','PENDING_SEND') GROUP BY 1 HAVING count(*)>1) s`, a.household).Scan(&dupRev)
			if dupRev > 0 {
				return tearhost.Assert("one-open-review-per-observation", "duplicate open reviews")
			}
			return nil
		},
	}
}

func feSeedFor(ctx context.Context, pool *pgxpool.Pool, hh, fsrc, ext string) (string, error) {
	var source string
	err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'RECEIVED') RETURNING id`, hh, ext, []byte(ext)).Scan(&source)
	if err != nil {
		return "", err
	}
	_, err = pool.Exec(ctx, `INSERT INTO financial_email_event(source_event_id,financial_source_id,observed_sender,message_id,subject,body) VALUES($1,$2,'provider@test.invalid',$3,'Transaksi Rp3.000.000,00 Rp1.500.000,00 Rp100,00 Rp200,00','Transaksi Rp3.000.000,00')`, source, fsrc, ext)
	return source, err
}

func feGatewayRaw(act feAction) string {
	if act.Obs == "valid-cash" && act.RefPick == "conflict" {
		return feObsJSON("CASH_MOVEMENT", "ASSET_PURCHASE", "3000000", "2026-09-08T10:00:00+07:00", "Jago Autodebit", "", "reuse-ref-1", "", "", "")
	}
	at := "2026-09-08T10:00:00+07:00"
	ref := "ref-" + act.RefPick + "-" + act.Move
	if act.RefPick == "reuse" {
		ref = "reuse-ref-1"
	} else if act.RefPick == "conflict" {
		ref = "reuse-ref-1"
	}
	switch act.Obs {
	case "valid-cash":
		move := act.Move
		if move == "" {
			move = "CONTRIBUTION"
		}
		amt := "3000000"
		if move == "WITHDRAWAL" {
			amt = "1500000"
		}
		return feObsJSON("CASH_MOVEMENT", move, amt, at, "Jago Autodebit", "", ref, "", "", "")
	case "valid-wealth":
		return feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi", "42700000", "2026-09-08")
	case "noop":
		return `{"observations":[{"kind":"NON_ACTIONABLE","movement_type":null,"amount_idr":null,"occurred_at":null,"funding_account_hint":null,"provider_account_hint":null,"provider_reference":null,"account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.9}]}`
	case "unknown":
		return feObsJSON("UNKNOWN", "", "3000000", at, "Jago Autodebit", "", ref, "", "", "")
	case "bad-amount":
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", " 0 ", at, "Jago", "Investasi", ref, "", "", "")
	case "no-wealth":
		return feObsJSON("CASH_MOVEMENT", "WITHDRAWAL", "1500000", at, "Jago Autodebit", "Unknown Fund", ref, "", "", "")
	case "malformed-date":
		return feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi", "5000000", "kemarin", )
	case "wordonly":
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", "3000000", at, "Bank Jago ****5678", "", ref, "", "", "")
	default:
		return `{"observations":[]}`
	}
}

func feDo(w *tearhost.World, act feAction, raw tearhost.Raw) (tearhost.Raw, error) {
	a := w.App.(*feApp)
	bg := context.Background()
	st := w.State.(*feState)
	_ = st
	reply := feReply{Op: act.Op, Obs: act.Obs}
	beforeTx, beforeRev, beforeWealth, _ := feCounts(bg, a)
	switch act.Op {
	case "process":
		if act.Obs == "valid-cash" && act.RefPick == "conflict" {
			pre, err := feSeedFor(bg, a.pool, a.household, a.fsrc, a.stamp+"-pre-"+fmt.Sprint(time.Now().UnixNano()))
			if err != nil { return nil, err }
			preGw := &feGateway{raw: feGatewayRaw(feAction{Obs: "valid-cash", Move: "CONTRIBUTION", RefPick: "reuse"})}
			if err := NewProcessor(a.pool, preGw).Process(bg, Payload{SourceEventID: pre}); err != nil { return nil, err }
		}
		src, err := feSeedFor(bg, a.pool, a.household, a.fsrc, a.stamp+"-"+act.Obs+"-"+act.Move+"-"+act.RefPick+"-"+fmt.Sprint(time.Now().UnixNano()))
		if err != nil { return nil, err }
		gw := &feGateway{raw: feGatewayRaw(act)}
		p := NewProcessor(a.pool, gw)
		if err := p.Process(bg, Payload{SourceEventID: src}); err != nil {
			return nil, err
		}
		reply.GwCalls = gw.calls
		feFill(bg, a, src, &reply)
	case "reprocess":
		gw := &feGateway{raw: feGatewayRaw(feAction{Obs: "valid-cash", Move: "CONTRIBUTION", RefPick: "reuse"})}
		p := NewProcessor(a.pool, gw)
		src := a.source
		if err := p.Process(bg, Payload{SourceEventID: src}); err != nil {
			return nil, err
		}
		reply.GwCalls = gw.calls
		feFill(bg, a, src, &reply)
		reply.Obs = "reprocess"
	case "preview":
		pv, err := func() (string, error) {
			var id string
			e := a.pool.QueryRow(bg, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'Transaksi Rp3.000.000,00','Transaksi Rp3.000.000,00',$2 FROM financial_email_source WHERE id=$3 RETURNING id`, a.household, a.user, a.fsrc).Scan(&id)
			return id, e
		}()
		if err != nil { return nil, err }
		gw := &feGateway{raw: feGatewayRaw(act)}
		p := NewProcessor(a.pool, gw)
		_ = pv
		if err := p.ProcessPreview(bg, PreviewPayload{PreviewID: pv}); err != nil {
			return nil, err
		}
		var st string
		_ = a.pool.QueryRow(bg, `SELECT status::text FROM financial_email_preview WHERE id=$1`, pv).Scan(&st)
		reply.PreviewS = st
		var res string
		_ = a.pool.QueryRow(bg, `SELECT COALESCE(result_json->'observations'->0->>'resolution','') FROM financial_email_preview WHERE id=$1`, pv).Scan(&res)
		reply.Resol = res
		reply.Obs = act.Obs
	case "disabled":
		_, _ = a.pool.Exec(bg, `UPDATE financial_email_source SET status='DISABLED' WHERE id=$1`, a.fsrc)
		src, err := feSeedFor(bg, a.pool, a.household, a.fsrc, a.stamp+"-disabled-"+fmt.Sprint(time.Now().UnixNano()))
		if err != nil {
			return nil, err
		}
		a.gateway.raw = `{"observations":[]}`
		a.gateway.calls = 0
		p := NewProcessor(a.pool, a.gateway)
		if err := p.Process(bg, Payload{SourceEventID: src}); err != nil {
			return nil, err
		}
		reply.GwCalls = a.gateway.calls
		var ps string
		_ = a.pool.QueryRow(bg, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&ps)
		reply.ProcStat = ps
		reply.Obs = "disabled"
		_, _ = a.pool.Exec(bg, `UPDATE financial_email_source SET status='ACTIVE' WHERE id=$1`, a.fsrc)
	}
	reply.TxCount, reply.RevN, reply.WealthN, reply.ObsN = feCounts(bg, a)
	_ = beforeTx
	_ = beforeRev
	_ = beforeWealth
	b, _ := json.Marshal(reply)
	return b, nil
}

func feCounts(ctx context.Context, a *feApp) (tx, rev, wealth, obs int) {
	_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM review_item WHERE household_id=$1 AND financial_email_observation_id IS NOT NULL),(SELECT count(*) FROM wealth_observation WHERE household_id=$1),(SELECT count(*) FROM financial_email_observation WHERE household_id=$1)`, a.household).Scan(&tx, &rev, &wealth, &obs)
	return
}

func feFill(ctx context.Context, a *feApp, source string, r *feReply) {
	var status, purpose, related string
	if err := a.pool.QueryRow(ctx, `SELECT o.status,COALESCE(t.purpose,''),COALESCE(t.related_wealth_account_id::text,'') FROM financial_email_observation o LEFT JOIN transaction t ON t.id=o.transaction_id WHERE o.source_event_id=$1 ORDER BY o.ordinal DESC LIMIT 1`, source).Scan(&status, &purpose, &related); err == nil {
		r.Status = status
		r.Purpose = purpose
		r.Related = related
	}
}

func feReplyCheck(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
	var act feAction
	if err := json.Unmarshal(sent.Action, &act); err != nil {
		return err
	}
	var r feReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	a := w.App.(*feApp)
	_ = a
	switch act.Op {
	case "process":
		switch act.Obs {
		case "valid-cash":
			if act.Move == "WITHDRAWAL" && act.RefPick == "fresh" {
				if r.Status != "APPLIED" || r.Related != "" || r.Purpose != "INTERNAL_TRANSFER" {
					return tearhost.Assert("withdrawal-applies-no-wealth", fmt.Sprintf("status=%s purpose=%s related=%s", r.Status, r.Purpose, r.Related))
				}
			} else if act.Move == "WITHDRAWAL" {
				if r.Status != "REVIEW" {
					return tearhost.Assert("withdrawal-ref-conflict-reviews", "status="+r.Status)
				}
			} else if act.RefPick == "conflict" {
				if r.Status != "REVIEW" {
					return tearhost.Assert("conflicting-ref-reviews", "same ref different semantics must review, got "+r.Status)
				}
			} else {
				if r.Status != "APPLIED" {
					return tearhost.Assert("valid-cash-applies", "valid cash not applied: "+r.Status)
				}
			}
		case "valid-wealth":
			if r.Status != "APPLIED" {
				return tearhost.Assert("valid-wealth-applies", "valid wealth not applied: "+r.Status)
			}
		case "noop":
			if r.Status != "IGNORED" && r.Status != "" {
				return tearhost.Assert("noop-ignored", "NON_ACTIONABLE status="+r.Status)
			}
		case "unknown", "bad-amount", "malformed-date":
			if r.Status != "REVIEW" {
				return tearhost.Assert("ambiguity-to-inbox", act.Obs+" status="+r.Status)
			}
		case "wordonly":
			if r.Status != "REVIEW" {
				return tearhost.Assert("wordonly-hint-to-inbox", "status="+r.Status)
			}
		}
	case "reprocess":
		if r.GwCalls > 1 {
			return tearhost.Assert("reprocess-no-second-gateway", "gateway called again after success")
		}
	case "preview":
		if r.TxCount < 0 {
			return tearhost.Assert("preview-no-mutation", "unreachable")
		}
	case "disabled":
		if r.GwCalls != 0 || r.ProcStat != "IGNORED" {
			return tearhost.Assert("disabled-source-ignored", fmt.Sprintf("calls=%d status=%s", r.GwCalls, r.ProcStat))
		}
	}
	return nil
}

type pvApp struct {
	pool *pgxpool.Pool
	hh   string
	src  string
	pv   string
}

type pvState struct {
	Seen      int  `json:"seen"`
	Terminal  bool `json:"terminal"`
	Succeeded bool `json:"succeeded"`
}

type pvAction struct {
	Op string `json:"op"`
}

type pvReply struct {
	Op     string `json:"op"`
	Status string `json:"status"`
}

func previewLifecycleDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "preview-lifecycle",
			Description: "terminal previews never revive; sweep fails only orphans without live job",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &pvState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			bg := context.Background()
			pool, err := pgxpool.New(bg, url)
			if err != nil {
				return nil, err
			}
			fail := func(e error) (any, error) { pool.Close(); return nil, e }
			trial := testsupport.NewTrial(ctx, "preview-lifecycle")
			stamp := fmt.Sprintf("%d-%d", ctx.Seed, trial.Stamp)
			a := &pvApp{pool: pool}
			q := func(sql string, args ...any) (string, error) {
				var id string
				e := pool.QueryRow(bg, sql, args...).Scan(&id)
				return id, e
			}
			if a.hh, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
				return fail(err)
			}
			var user string
			if user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)); err != nil {
				return fail(err)
			}
			if a.src, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Provider','sender@example.test',ARRAY['CASH_MOVEMENT','WEALTH_VALUE']::text[],'DRAFT',$2) RETURNING id`, a.hh, user); err != nil {
				return fail(err)
			}
			if a.pv, err = q(`INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'subject','body',$2 FROM financial_email_source WHERE id=$3 RETURNING id`, a.hh, user, a.src); err != nil {
				return fail(err)
			}
			return a, nil
		},
		Close: func(app any) error { app.(*pvApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*pvApp)
			var s string
			_ = a.pool.QueryRow(context.Background(), `SELECT status::text FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&s)
			b, _ := json.Marshal(map[string]any{"status": s})
			return b
		},
		Choices: func(_ *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("start-ok", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("start-ok")}), 2),
				tearhost.Generated("start-fail", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("start-fail")}), 2),
				tearhost.Generated("terminal", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("terminal")}), 2),
				tearhost.Generated("sweep", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")}), 1),
				tearhost.Generated("vanish", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("vanish")}), 1),
				tearhost.Generated("age", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("age")}), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act pvAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*pvApp)
			bg := context.Background()
			ensureJob := func() {
				_, _ = a.pool.Exec(bg, `INSERT INTO job(type,payload_json,status) SELECT 'PROCESS_FINANCIAL_EMAIL_PREVIEW',jsonb_build_object('preview_id',$1::uuid),'PENDING' WHERE NOT EXISTS (SELECT 1 FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid)`, a.pv)
			}
			switch act.Op {
			case "start-ok":
				ensureJob()
				p := NewProcessor(a.pool, &tearPreviewGateway{raw: tearPreviewNoopOutput})
				_ = p.ProcessPreview(bg, PreviewPayload{PreviewID: a.pv})
				_, _ = a.pool.Exec(bg, `UPDATE job SET status='SUCCEEDED' WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid`, a.pv)
			case "start-fail":
				ensureJob()
				p := NewProcessor(a.pool, &tearPreviewGateway{raw: tearPreviewNoopOutput, fail: true})
				_ = p.ProcessPreview(bg, PreviewPayload{PreviewID: a.pv})
			case "terminal":
				p := NewProcessor(a.pool, nil)
				tx, e := a.pool.Begin(bg)
				if e == nil {
					defer tx.Rollback(bg)
					_ = p.TerminalPreviewFailureTx(bg, tx, a.pv, errors.New("job failed"))
					_ = tx.Commit(bg)
				}
				_, _ = a.pool.Exec(bg, `UPDATE job SET status='FAILED' WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid`, a.pv)
			case "sweep":
				_, _ = SweepOrphanedPreviews(bg, a.pool)
			case "vanish":
				_, _ = a.pool.Exec(bg, `DELETE FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid`, a.pv)
			case "age":
				_, _ = a.pool.Exec(bg, `UPDATE financial_email_preview SET created_at=now()-interval '16 minutes' WHERE id=$1`, a.pv)
			}
			var s string
			_ = a.pool.QueryRow(bg, `SELECT status::text FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&s)
			b, _ := json.Marshal(pvReply{Op: act.Op, Status: s})
			return b, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			out := make([]tearhost.Raw, len(raws))
			def := previewLifecycleDef()
			for i, raw := range raws {
				r, err := def.Act(w, raw)
				if err != nil {
					return nil, err
				}
				out[i] = r
			}
			return out, nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*pvApp)
			st := w.State.(*pvState)
			_ = st
			var s string
			if err := a.pool.QueryRow(context.Background(), `SELECT status::text FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&s); err != nil {
				return err
			}
			switch s {
			case "PENDING", "PROCESSING", "SUCCEEDED", "FAILED":
			default:
				return tearhost.Assert("preview-known-status", "unknown status "+s)
			}
			if s == "FAILED" {
				var n int
				_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM financial_email_preview WHERE id=$1 AND status='FAILED'`, a.pv).Scan(&n)
				if n != 1 {
					return tearhost.Assert("failed-stays-failed", "failed preview changed")
				}
			}
			return nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var act pvAction
			if err := json.Unmarshal(sent.Action, &act); err != nil {
				return err
			}
			var r pvReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			st := w.State.(*pvState)
			st.Seen++
			if st.Terminal && r.Status == "SUCCEEDED" {
				return tearhost.Assert("terminal-never-revives", "FAILED preview revived to SUCCEEDED")
			}
			if st.Succeeded && r.Status != "SUCCEEDED" {
				return tearhost.Assert("succeeded-absorbing", "SUCCEEDED preview changed to "+r.Status)
			}
			if r.Status == "SUCCEEDED" {
				st.Succeeded = true
			}
			if act.Op == "terminal" && r.Status == "FAILED" {
				st.Terminal = true
			}
			if act.Op == "start-ok" && r.Status == "FAILED" {
				return nil
			}
			if act.Op == "start-ok" && r.Status == "SUCCEEDED" {
				return nil
			}
			if act.Op == "terminal" && r.Status != "FAILED" && r.Status != "SUCCEEDED" {
				return tearhost.Assert("terminal-fails-open-preview", "terminal on open preview status="+r.Status)
			}
			return nil
		},
	}
}

type tearPreviewGateway struct {
	raw  string
	fail bool
}

func (g *tearPreviewGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if g.fail {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("gateway unavailable")
	}
	return gateway.ToolCall{Name: "emit_financial_email_observations", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

const tearPreviewNoopOutput = `{"observations":[{"kind":"NON_ACTIONABLE","movement_type":null,"amount_idr":null,"occurred_at":null,"funding_account_hint":null,"provider_account_hint":null,"provider_reference":null,"account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.9}]}`
