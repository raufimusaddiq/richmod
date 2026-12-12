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
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func init() {
	RegisterTear(canonicalMoneyDef())
	RegisterTear(finEmailProcessDef())
	RegisterTear(previewLifecycleDef())
}

var canonMoneyRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,19})$`)
var strictDateShape = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func oracleDateOK(s string) bool {
	if s == "" {
		return true
	}
	if !strictDateShape.MatchString(s) {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

type canonAction struct {
	Op     string   `json:"op"`
	Value  string   `json:"value"`
	Conf   *float64 `json:"conf"`
	Many   int      `json:"many"`
	Long   int      `json:"long"`
	DateIn string   `json:"dateIn"`
}

type canonReply struct {
	NonNeg bool `json:"nonNeg"`
	Pos    bool `json:"pos"`
	Valid  bool `json:"valid"`
	DateOK bool `json:"dateOk"`
	Leak   bool `json:"leak"`
	ToolOK bool `json:"toolOk"`
}

func canonicalMoneyDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "canonical-money",
			Description: "AI output gate: canonical IDR, bounded output incl confidence and rune limits, strict dates, no endpoint leak",
			MaxSteps:    8,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &struct{ N int `json:"n"` }{} },
		Open:     func(_ tearhost.Ctx) (any, error) { return struct{}{}, nil },
		Observe:  func(_ any, _ tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices: func(_ *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("money", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("money")},
					tearhost.GenField{Name: "value", Gen: tearhost.GOneOf(
						tearhost.GElement("0", "1", "3000000", "9223372036854775807", "99999999999999999999", "100000000000000000000", "03", "-1", "1.5", "1e3", "", "abc", " 7", " 0 "),
						tearhost.GStringWith("alphanumeric", intp(0), intp(23)),
						tearhost.GStringWith("ascii_printable", intp(0), intp(8)),
					)},
				), 3),
				tearhost.Generated("output", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("output")},
					tearhost.GenField{Name: "many", Gen: tearhost.GElement(0, 1, 10, 11)},
					tearhost.GenField{Name: "long", Gen: tearhost.GElement(0, 1, 2, 3, 4, 5)},
				), 2),
				tearhost.Generated("conf", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("conf")},
					tearhost.GenField{Name: "conf", Gen: tearhost.GElement(-0.1, 0.0, 0.5, 1.0, 1.1)},
				), 2),
				tearhost.Generated("date", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("date")},
					tearhost.GenField{Name: "dateIn", Gen: tearhost.GElement("2026-09-08", "bad", "08/09/2026", "", "2026-02-30", "2026-13-01", "2026-9-8")},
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
				long := strings.Repeat("x", maxHintRunes+1)
				longAmt := strings.Repeat("9", maxExtractedAmountLen+1)
				switch a.Long {
				case 1:
					out.Observations = append(out.Observations, observation{Kind: "UNKNOWN", FundingAccountHint: &long})
				case 2:
					out.Observations = append(out.Observations, observation{Kind: long})
				case 3:
					out.Observations = append(out.Observations, observation{Kind: "UNKNOWN", AmountIDR: &longAmt})
				case 4:
					s := strings.Repeat("x", maxMovementTypeRunes+1)
					out.Observations = append(out.Observations, observation{Kind: "UNKNOWN", MovementType: &s})
				case 5:
					s := strings.Repeat("x", maxTimestampRunes+1)
					out.Observations = append(out.Observations, observation{Kind: "UNKNOWN", OccurredAt: &s})
				}
				r.Valid = validateOutput(out) == nil
				def := tool([]string{"WEALTH_VALUE"})
				_, ok := def.Parameters["properties"].(map[string]any)["observations"]
				r.ToolOK = def.Name == "emit_financial_email_observations" && ok
			case "conf":
				c := 0.5
				if a.Conf != nil {
					c = *a.Conf
				}
				r.Valid = validateOutput(output{Observations: []observation{{Kind: "UNKNOWN", Confidence: c}}}) == nil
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
				wantNonNeg := canonMoneyRe.MatchString(trimmed)
				if r.NonNeg != wantNonNeg {
					return tearhost.Assert("canonical-nonneg", fmt.Sprintf("%q nonNeg=%v want %v", a.Value, r.NonNeg, wantNonNeg))
				}
				if r.Pos != (wantNonNeg && trimmed != "0") {
					return tearhost.Assert("canonical-positive", fmt.Sprintf("%q pos=%v", a.Value, r.Pos))
				}
			case "output":
				if !r.ToolOK {
					return tearhost.Assert("tool-contract", "tool must expose one observations array")
				}
				if a.Many > maxObservations && r.Valid {
					return tearhost.Assert("bounded-count", "too many observations accepted")
				}
				if a.Long != 0 && r.Valid {
					return tearhost.Assert("bounded-length", "overlong field accepted (kind hint amount movement occurred)")
				}
				if a.Many <= maxObservations && a.Long == 0 && !r.Valid {
					return tearhost.Assert("valid-output-accepted", "valid output rejected")
				}
			case "conf":
				c := 0.5
				if a.Conf != nil {
					c = *a.Conf
				}
				want := c >= 0 && c <= 1 && !math.IsNaN(c) && !math.IsInf(c, 0)
				if r.Valid != want {
					return tearhost.Assert("confidence-bounds", fmt.Sprintf("conf=%v valid=%v want %v", c, r.Valid, want))
				}
				if validateOutput(output{Observations: []observation{{Kind: "UNKNOWN", Confidence: math.NaN()}}}) == nil {
					return tearhost.Assert("confidence-bounds", "NaN confidence accepted")
				}
				if validateOutput(output{Observations: []observation{{Kind: "UNKNOWN", Confidence: math.Inf(1)}}}) == nil {
					return tearhost.Assert("confidence-bounds", "+Inf confidence accepted")
				}
				if validateOutput(output{Observations: []observation{{Kind: "UNKNOWN", Confidence: math.Inf(-1)}}}) == nil {
					return tearhost.Assert("confidence-bounds", "-Inf confidence accepted")
				}
			case "date":
				want := oracleDateOK(strings.TrimSpace(a.DateIn))
				if r.DateOK != want {
					return tearhost.Assert("strict-date", fmt.Sprintf("%q dateOk=%v want %v", a.DateIn, r.DateOK, want))
				}
			case "leak":
				if r.Leak {
					return tearhost.Assert("no-endpoint-leak", "preview message leaked gateway endpoint")
				}
				if previewFailureMessage(nil) != "preview failed" || previewFailureMessage(&gateway.UnavailableError{Err: errors.New("x")}) != "AI gateway unavailable" || previewFailureMessage(&gateway.StatusError{StatusCode: 503, Endpoint: "responses"}) != "AI gateway unavailable" || previewFailureMessage(fmt.Errorf("decode")) != "AI extraction failed" {
					return tearhost.Assert("leak-messages", "wrong preview failure message")
				}
			}
			return nil
		},
		Check: func(_ *tearhost.World) error { return nil },
	}
}

func intp(i int) *int { return &i }

type feApp struct {
	pool         *pgxpool.Pool
	household    string
	foreignHH    string
	user         string
	account      string
	wealth       string
	wealth2      string
	fsrc         string
	fsrcNoWealth string
	fsrcDisabled string
	source       string
	stamp        string
	seq          atomic.Int64
	mu           sync.Mutex
}

type feGateway struct {
	raw   string
	calls atomic.Int64
}

func (g *feGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.calls.Add(1)
	return gateway.ToolCall{Name: "emit_financial_email_observations", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

type feState struct {
	Started    bool `json:"started"`
	Processed  bool `json:"processed"`
	ReuseSeed  bool `json:"reuseSeed"`
	Projected  bool `json:"projected"`
	SendSeen   bool `json:"sendSeen"`
	ForeignOK  bool `json:"foreignOk"`
	TermFailed bool `json:"termFailed"`
}

type feAction struct {
	Op      string `json:"op"`
	Obs     string `json:"obs"`
	Move    string `json:"move"`
	RefPick string `json:"refPick"`
	Amount  string `json:"amount,omitempty"`
}

type feCountsT struct {
	Tx     int `json:"tx"`
	Rev    int `json:"rev"`
	Wealth int `json:"wealth"`
	Obs    int `json:"obs"`
}

type feReply struct {
	Op         string    `json:"op"`
	Obs        string    `json:"obs"`
	Status     string    `json:"status,omitempty"`
	Before     feCountsT `json:"before"`
	After      feCountsT `json:"after"`
	Purpose    string    `json:"purpose,omitempty"`
	Related    string    `json:"related,omitempty"`
	Resol      string    `json:"resol,omitempty"`
	ProcStat   string    `json:"procStat,omitempty"`
	PreviewS   string    `json:"previewS,omitempty"`
	GwCalls    int64     `json:"gwCalls"`
	ObsID      string    `json:"obsId,omitempty"`
	ReviewType string    `json:"reviewType,omitempty"`
	Actions    []string  `json:"actions,omitempty"`
	Missing    []string  `json:"missing,omitempty"`
	KnownAcct  string    `json:"knownAcct,omitempty"`
	Gw2Calls   int64     `json:"gw2Calls"`
	ReqN       int       `json:"reqN"`
	RecipN     int       `json:"recipN"`
	SendN      int       `json:"sendN"`
	IngActN    int       `json:"ingActN"`
	Resolved   string    `json:"resolved,omitempty"`
	WealthStat string    `json:"wealthStat,omitempty"`
	PairTx     int       `json:"pairTx,omitempty"`
	PairObs    int       `json:"pairObs,omitempty"`
	AfterPV    feCountsT `json:"afterPV"`
	ProdStatus string    `json:"prodStatus,omitempty"`
	PersistOK  bool      `json:"persistOk,omitempty"`
}

func feObsJSON(kind, move, amount, at, fund, provHint, ref, acctHint, valueID, obsDate string) string {
	q := func(s string) string {
		if s == "" {
			return "null"
		}
		b, _ := json.Marshal(s)
		return string(b)
	}
	return fmt.Sprintf(`{"observations":[{"kind":%s,"movement_type":%s,"amount_idr":%s,"occurred_at":%s,"funding_account_hint":%s,"provider_account_hint":%s,"provider_reference":%s,"account_hint":%s,"value_idr":%s,"observed_date":%s,"confidence":0.99}]}`,
		q(kind), q(move), q(amount), q(at), q(fund), q(provHint), q(ref), q(acctHint), q(valueID), q(obsDate))
}

func feObsMulti(specs [][10]string) string {
	parts := make([]string, len(specs))
	for i, s := range specs {
		var one struct{ Observations []json.RawMessage `json:"observations"` }
		_ = json.Unmarshal([]byte(feObsJSON(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9])), &one)
		parts[i] = string(one.Observations[0])
	}
	return `{"observations":[` + strings.Join(parts, ",") + `]}`
}

func finEmailProcessDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "financialemail-process",
			Description: "observations apply exactly once or go to Kotak Tinjauan; reprocess idempotent; overlapping cash serializes",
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
			a := &feApp{pool: pool, stamp: stamp}
			q := func(sql string, args ...any) (string, error) {
				var id string
				e := pool.QueryRow(bg, sql, args...).Scan(&id)
				return id, e
			}
			exec := func(sql string, args ...any) error { _, e := pool.Exec(bg, sql, args...); return e }
			if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
				return fail(err)
			}
			if a.foreignHH, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign"); err != nil {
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
			for _, alias := range []string{"Jago", "Jago Autodebit"} {
				if e := exec(`INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,$3,$4,'SYSTEM')`, a.household, a.account, alias, strings.ToLower(alias)); e != nil {
					return fail(e)
				}
			}
			foreignAcct := ""
			if foreignAcct, err = q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Bank Jago','BANK','SPENDING_ONLY') RETURNING id`, a.foreignHH); err != nil {
				return fail(err)
			}
			if e := exec(`INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,'Jago Autodebit','jago autodebit','SYSTEM')`, a.foreignHH, foreignAcct); e != nil {
				return fail(e)
			}
			if a.fsrc, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Example Provider',$2,ARRAY['CASH_MOVEMENT','WEALTH_VALUE'],$3,'ACTIVE',$4) RETURNING id`, a.household, fmt.Sprintf("provider-%s@test.invalid", stamp), a.wealth, a.user); err != nil {
				return fail(err)
			}
			foreignWealth := ""
			if foreignWealth, err = q(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Investasi Asing','Provider','ASSET','BROKERAGE','INVESTMENT') RETURNING id`, a.foreignHH); err != nil {
				return fail(err)
			}
			foreignFsrc := ""
			if foreignFsrc, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Example Provider',$2,ARRAY['CASH_MOVEMENT','WEALTH_VALUE'],$3,'ACTIVE',$4) RETURNING id`, a.foreignHH, fmt.Sprintf("provider-%s@test.invalid", stamp), foreignWealth, a.user); err != nil {
				return fail(err)
			}
			{
				var ftx, fsrcEv string
				if ftx, err = q(`INSERT INTO transaction(household_id,account_id,type,status,amount,currency,transaction_at,purpose,related_wealth_account_id,confirmed_at) VALUES($1,$2,'TRANSFER','CONFIRMED',3000000,'IDR','2026-09-08T10:00:00+07:00','INVESTMENT_CONTRIBUTION',$3,now()) RETURNING id`, a.foreignHH, foreignAcct, foreignWealth); err != nil {
					return fail(err)
				}
				if fsrcEv, err = feSeedFor(a, bg, pool, a.foreignHH, foreignFsrc, stamp+"-foreign-ev"); err != nil {
					return fail(err)
				}
				if e := exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'FINANCIAL_EMAIL','{"provider_reference":"foreign-ref-1"}')`, ftx, fsrcEv); e != nil {
					return fail(e)
				}
			}
			if a.fsrcNoWealth, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Cash Only Provider',$2,ARRAY['CASH_MOVEMENT'],$3,'ACTIVE',$4) RETURNING id`, a.household, fmt.Sprintf("cashonly-%s@test.invalid", stamp), a.wealth, a.user); err != nil {
				return fail(err)
			}
			if a.fsrcDisabled, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Disabled Provider',$2,ARRAY['CASH_MOVEMENT','WEALTH_VALUE'],'DISABLED',$3) RETURNING id`, a.household, fmt.Sprintf("disabled-%s@test.invalid", stamp), a.user); err != nil {
				return fail(err)
			}
			if a.source, err = feSeedFor(a, bg, pool, a.household, a.fsrc, stamp+"-main"); err != nil {
				return fail(err)
			}
			if _, e := pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, int64(trial.Stamp%900000000000000000)+100000000000000000, a.household, a.user); e != nil {
				return fail(e)
			}
			a.seq.Store(1)
			return a, nil
		},
		Close: func(app any) error { app.(*feApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*feApp)
			c := feCounts(context.Background(), a)
			b, _ := json.Marshal(map[string]any{"tx": c.Tx, "rev": c.Rev, "obs": c.Obs, "wealth": c.Wealth})
			return b
		},
		Choices: func(_ *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("process", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("process")},
					tearhost.GenField{Name: "obs", Gen: tearhost.GElement("valid-cash", "valid-wealth", "noop", "unknown", "bad-amount", "malformed-date", "wordonly", "capability-collapse", "wealth-unresolvable", "multi-obs", "zero-obs", "foreign-ref")},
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
				tearhost.Generated("pair", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("pair")},
				), 2),
				tearhost.Generated("disabled", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("disabled")},
				), 1),
				tearhost.Generated("toggle-default", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("toggle-default")},
					tearhost.GenField{Name: "obs", Gen: tearhost.GElement("inactive-default", "no-default-hint")},
				), 2),
				tearhost.Generated("terminal-probe", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("terminal-probe")},
				), 1),
				tearhost.Generated("terminal-failure", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("terminal-failure")},
				), 1),
				tearhost.Generated("project", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("project")},
				), 1),
				tearhost.Generated("resolution-persist", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolution-persist")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act feAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			r, err := feDo(w, act, raw)
			if err == nil {
				w.Send("app", raw)
			}
			return r, err
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			type res struct {
				i int
				r tearhost.Raw
				e error
			}
			ch := make(chan res, len(raws))
			for i, raw := range raws {
				go func(i int, raw tearhost.Raw) {
					var act feAction
					if err := json.Unmarshal(raw, &act); err != nil {
						ch <- res{i, nil, err}
						return
					}
					r, err := feDo(w, act, raw)
					ch <- res{i, r, err}
				}(i, raw)
			}
			out := make([]tearhost.Raw, len(raws))
			for range raws {
				x := <-ch
				if x.e != nil {
					return nil, x.e
				}
				out[x.i] = x.r
			}
			return out, nil
		},
		Reply: feReplyCheck,
		Check: func(w *tearhost.World) error {
			a := w.App.(*feApp)
			bg := context.Background()
			var orphans, dupRev int
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM financial_email_observation o WHERE o.household_id=$1 AND o.status='REVIEW' AND NOT EXISTS(SELECT 1 FROM review_item r WHERE r.financial_email_observation_id=o.id AND r.status IN ('OPEN','PENDING_SEND'))`, a.household).Scan(&orphans)
			if orphans > 0 {
				return tearhost.Assert("review-bound-observation-has-item", "REVIEW observation without open review item")
			}
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM (SELECT financial_email_observation_id,count(*) c FROM review_item WHERE household_id=$1 AND financial_email_observation_id IS NOT NULL AND status IN ('OPEN','PENDING_SEND') GROUP BY 1 HAVING count(*)>1) s`, a.household).Scan(&dupRev)

			if dupRev > 0 {
				return tearhost.Assert("one-open-review-per-observation", "duplicate open reviews")
			}
			return nil
		},
	}
}

func feSeedFor(a *feApp, ctx context.Context, pool *pgxpool.Pool, hh, fsrc, ext string) (string, error) {
	if a != nil {
		ext = fmt.Sprintf("%s-%d", ext, a.seq.Add(1))
	}
	var source string
	err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'RECEIVED') RETURNING id`, hh, ext, []byte(ext)).Scan(&source)
	if err != nil {
		return "", err
	}
	_, err = pool.Exec(ctx, `INSERT INTO financial_email_event(source_event_id,financial_source_id,observed_sender,message_id,subject,body) VALUES($1,$2,'provider@test.invalid',$3,'Transaksi Rp3.000.000,00 Rp1.500.000,00 Rp100,00 Rp200,00','Transaksi Rp3.000.000,00')`, source, fsrc, ext)
	return source, err
}

func feSeedForAmt(a *feApp, ctx context.Context, pool *pgxpool.Pool, hh, fsrc, ext, amount string) (string, error) {
	if a != nil {
		ext = fmt.Sprintf("%s-%d", ext, a.seq.Add(1))
	}
	var source string
	err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'RECEIVED') RETURNING id`, hh, ext, []byte(ext)).Scan(&source)
	if err != nil {
		return "", err
	}
	body := "Transaksi " + amount
	_, err = pool.Exec(ctx, `INSERT INTO financial_email_event(source_event_id,financial_source_id,observed_sender,message_id,subject,body) VALUES($1,$2,'provider@test.invalid',$3,$4,$4)`, source, fsrc, ext, body)
	return source, err
}

func feGatewayRaw(act feAction, a *feApp) string {
	at := "2026-09-08T10:00:00+07:00"
	uniq := fmt.Sprintf("%d-%s-%s-%s", a.seq.Add(1000), act.Obs, act.Move, act.RefPick)
	ref := "ref-" + uniq
	switch act.Obs {
	case "valid-cash":
		if act.RefPick == "conflict" {
			return feObsJSON("CASH_MOVEMENT", "ASSET_PURCHASE", "3000000", at, "Jago Autodebit", "", "reuse-ref-1", "", "", "")
		}
		if act.RefPick == "reuse" {
			ref = "reuse-ref-1"
		}
		amt := "3000000"
		if act.Move == "WITHDRAWAL" {
			amt = "1500000"
		}
		if act.Amount != "" {
			amt = act.Amount
		}
		return feObsJSON("CASH_MOVEMENT", ifEmpty(act.Move, "CONTRIBUTION"), amt, at, "Jago Autodebit", "", ref, "", "", "")
	case "valid-wealth":
		return feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi", "42700000", "2026-09-08")
	case "noop":
		return feObsJSON("NON_ACTIONABLE", "", "", "", "", "", "", "", "", "")
	case "capability-collapse":
		return feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi", "42700000", "2026-09-08")
	case "unknown":
		return feObsJSON("UNKNOWN", "", "3000000", at, "Jago Autodebit", "", ref, "", "", "")
	case "bad-amount":
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", " 0 ", at, "Jago", "Investasi", ref, "", "", "")
	case "malformed-date":
		return feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi", "5000000", "kemarin")
	case "wordonly":
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", "3000000", at, "Bank Jago ****5678", "", ref, "", "", "")
	case "wealth-unresolvable":
		return feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi kedua", "42700000", "2026-09-08")
	case "multi-obs":
		return feObsMulti([][10]string{
			{"CASH_MOVEMENT", "CONTRIBUTION", "100", at, "Jago Autodebit", "", "multi-100-" + uniq, "", "", ""},
			{"CASH_MOVEMENT", "CONTRIBUTION", "200", at, "Jago Autodebit", "", "multi-200-" + uniq, "", "", ""},
		})
	case "zero-obs":
		return `{"observations":[]}`
	case "foreign-ref":
		amt := "3000000"
		if act.Amount != "" {
			amt = act.Amount
		}
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", amt, at, "Jago Autodebit", "", "foreign-ref-1", "", "", "")
	case "inactive-default":
		amt := "3000000"
		if act.Amount != "" {
			amt = act.Amount
		}
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", amt, at, "Jago", "RDN B", "inactive-default-" + uniq, "", "", "")
	case "no-default-hint":
		amt := "3000000"
		if act.Amount != "" {
			amt = act.Amount
		}
		return feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", amt, at, "Jago", "Investasi", "no-default-" + uniq, "", "", "")
	}
	return `{"observations":[]}`
}

func ifEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func feCounts(ctx context.Context, a *feApp) feCountsT {
	var c feCountsT
	_ = a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM review_item WHERE household_id=$1 AND financial_email_observation_id IS NOT NULL),(SELECT count(*) FROM wealth_observation WHERE household_id=$1),(SELECT count(*) FROM financial_email_observation WHERE household_id=$1)`, a.household).Scan(&c.Tx, &c.Rev, &c.Wealth, &c.Obs)
	return c
}

func feFill(ctx context.Context, a *feApp, source string, r *feReply) {
	var status, purpose, related, obsID string
	if err := a.pool.QueryRow(ctx, `SELECT o.id::text,o.status,COALESCE(t.purpose,''),COALESCE(t.related_wealth_account_id::text,'') FROM financial_email_observation o LEFT JOIN transaction t ON t.id=o.transaction_id WHERE o.source_event_id=$1 ORDER BY o.ordinal DESC LIMIT 1`, source).Scan(&obsID, &status, &purpose, &related); err == nil {
		r.Status, r.Purpose, r.Related, r.ObsID = status, purpose, related, obsID
	}
	if r.ObsID != "" {
		var rtype string
		var raw []byte
		if err := a.pool.QueryRow(ctx, `SELECT review_type,decision FROM review_item WHERE financial_email_observation_id=$1 ORDER BY created_at DESC LIMIT 1`, r.ObsID).Scan(&rtype, &raw); err == nil {
			r.ReviewType = rtype
			var dec reviewdec.Decision
			if json.Unmarshal(raw, &dec) == nil {
				r.Actions = dec.AllowedActions
				r.Missing = dec.MissingFacts
				if v, ok := dec.KnownFacts["funding_account"].(string); ok {
					r.KnownAcct = v
				}
			}
		}
	}
}

func feDo(w *tearhost.World, act feAction, raw tearhost.Raw) (tearhost.Raw, error) {
	a := w.App.(*feApp)
	bg := context.Background()
	reply := feReply{Op: act.Op, Obs: act.Obs}
	a.mu.Lock()
	defer a.mu.Unlock()
	reply.Before = feCounts(bg, a)
	finish := func() (tearhost.Raw, error) {
		reply.After = feCounts(bg, a)
		b, _ := json.Marshal(reply)
		return b, nil
	}
	switch act.Op {
	case "process":
		if act.Obs == "valid-cash" && act.RefPick == "conflict" {
			pre, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-pre")
			if err != nil {
				return nil, err
			}
			preAct := feAction{Obs: "valid-cash", Move: "CONTRIBUTION", RefPick: "reuse"}
			if err := NewProcessor(a.pool, &feGateway{raw: feGatewayRaw(preAct, a)}).Process(bg, Payload{SourceEventID: pre}); err != nil {
				return nil, err
			}
			reply.Before = feCounts(bg, a)
		}
		if act.Obs == "valid-cash" && act.RefPick == "reuse" {
			pre, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-pre-reuse")
			if err != nil {
				return nil, err
			}
			preAct := feAction{Obs: "valid-cash", Move: "CONTRIBUTION", RefPick: "reuse"}
			if err := NewProcessor(a.pool, &feGateway{raw: feGatewayRaw(preAct, a)}).Process(bg, Payload{SourceEventID: pre}); err != nil {
				return nil, err
			}
			reply.Before = feCounts(bg, a)
		}
		if act.Obs == "multi-obs" {
			var candIDs []string
			for _, amt := range []string{"100", "200"} {
				var cid string
				if e := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,account_id,type,status,amount,transaction_at,purpose) VALUES($1,$2,'UNCLASSIFIED','NEEDS_REVIEW',$3,'2026-09-08T10:00:00+07:00','GENERAL') RETURNING id`, a.household, a.account, amt).Scan(&cid); e == nil {
					candIDs = append(candIDs, cid)
				}
			}
			defer func() {
				for _, cid := range candIDs {
					_, _ = a.pool.Exec(bg, `DELETE FROM transaction WHERE id=$1`, cid)
				}
			}()
			reply.Before = feCounts(bg, a)
			src, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-"+act.Obs)
			if err != nil {
				return nil, err
			}
			gw := &feGateway{raw: feGatewayRaw(act, a)}
			if err := NewProcessor(a.pool, gw).Process(bg, Payload{SourceEventID: src}); err != nil {
				return nil, err
			}
			reply.GwCalls = gw.calls.Load()
			feFill(bg, a, src, &reply)
			reply.ObsID = ""
			var n int
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM financial_email_observation WHERE source_event_id=$1`, src).Scan(&n)
			reply.PairObs = n
		} else {
			fsrcUse := a.fsrc
			if act.Obs == "capability-collapse" {
				fsrcUse = a.fsrcNoWealth
			}
			var src string
			var err error
			if act.Obs == "foreign-ref" {
				act.Amount = fmt.Sprintf("%d", int64(3000000)+a.seq.Add(20000))
				src, err = feSeedForAmt(a, bg, a.pool, a.household, fsrcUse, a.stamp+"-"+act.Obs, act.Amount)
			} else if act.Obs == "valid-cash" && act.RefPick == "fresh" {
				base := int64(3000000)
				if act.Move == "WITHDRAWAL" {
					base = 1500000
				}
				act.Amount = fmt.Sprintf("%d", base+a.seq.Add(10000))
				src, err = feSeedForAmt(a, bg, a.pool, a.household, fsrcUse, a.stamp+"-"+act.Obs, act.Amount)
			} else {
				src, err = feSeedFor(a, bg, a.pool, a.household, fsrcUse, a.stamp+"-"+act.Obs)
			}
			if err != nil {
				return nil, err
			}
			gw := &feGateway{raw: feGatewayRaw(act, a)}
			if err := NewProcessor(a.pool, gw).Process(bg, Payload{SourceEventID: src}); err != nil {
				return nil, err
			}
			reply.GwCalls = gw.calls.Load()
			feFill(bg, a, src, &reply)
		}
	case "reprocess":
		gw := &feGateway{raw: feGatewayRaw(feAction{Obs: "valid-cash", Move: "CONTRIBUTION", RefPick: "reuse"}, a)}
		if err := NewProcessor(a.pool, gw).Process(bg, Payload{SourceEventID: a.source}); err != nil {
			return nil, err
		}
		reply.GwCalls = gw.calls.Load()
		feFill(bg, a, a.source, &reply)
		reply.Obs = "reprocess"
	case "preview":
		var pvRaw string
		switch act.Obs {
		case "valid-cash":
			pvRaw = feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", "100", "2026-09-08T10:00:00+07:00", "Jago Autodebit", "", fmt.Sprintf("pv-%d", a.seq.Add(7000)), "", "", "")
		case "valid-wealth":
			pvRaw = feObsJSON("WEALTH_VALUE", "", "", "", "", "", "", "Investasi", "42700000", "2026-09-08")
		default:
			pvRaw = feObsJSON("NON_ACTIONABLE", "", "", "", "", "", "", "", "", "")
		}
		var pv string
		if err := a.pool.QueryRow(bg, `INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'Transaksi Rp100,00','Transaksi Rp100,00',$2 FROM financial_email_source WHERE id=$3 RETURNING id`, a.household, a.user, a.fsrc).Scan(&pv); err != nil {
			return nil, err
		}
		if err := NewProcessor(a.pool, &feGateway{raw: pvRaw}).ProcessPreview(bg, PreviewPayload{PreviewID: pv}); err != nil {
			return nil, err
		}
		reply.AfterPV = feCounts(bg, a)
		_ = a.pool.QueryRow(bg, `SELECT status::text FROM financial_email_preview WHERE id=$1`, pv).Scan(&reply.PreviewS)
		_ = a.pool.QueryRow(bg, `SELECT COALESCE(result_json->'observations'->0->>'resolution','') FROM financial_email_preview WHERE id=$1`, pv).Scan(&reply.Resol)
		reply.Obs = act.Obs
		prodSrc, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-pvprod")
		if err != nil {
			return nil, err
		}
		if err := NewProcessor(a.pool, &feGateway{raw: pvRaw}).Process(bg, Payload{SourceEventID: prodSrc}); err != nil {
			return nil, err
		}
		var pst string
		_ = a.pool.QueryRow(bg, `SELECT status FROM financial_email_observation WHERE source_event_id=$1 ORDER BY ordinal DESC LIMIT 1`, prodSrc).Scan(&pst)
		reply.ProdStatus = pst
	case "pair":
		pairAmt := fmt.Sprintf("%d", int64(3000000)+a.seq.Add(30000))
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				src, err := feSeedForAmt(a, bg, a.pool, a.household, a.fsrc, fmt.Sprintf("%s-pair-%d", a.stamp, i), pairAmt)
				if err != nil {
					errs[i] = err
					return
				}
				raw := feObsJSON("CASH_MOVEMENT", "CONTRIBUTION", pairAmt, "2026-09-08T10:00:00+07:00", "Jago Autodebit", "", fmt.Sprintf("pair-ref-%d", a.seq.Add(5000)), "", "", "")
				errs[i] = NewProcessor(a.pool, &feGateway{raw: raw}).Process(bg, Payload{SourceEventID: src})
			}(i)
		}
		wg.Wait()
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		reply.Obs = "pair"
		reply.Status = "PAIRED"
	case "disabled":
		src, err := feSeedFor(a, bg, a.pool, a.household, a.fsrcDisabled, a.stamp+"-disabled")
		if err != nil {
			return nil, err
		}
		gw := &feGateway{raw: `{"observations":[]}`}
		if err := NewProcessor(a.pool, gw).Process(bg, Payload{SourceEventID: src}); err != nil {
			return nil, err
		}
		reply.GwCalls = gw.calls.Load()
		_ = a.pool.QueryRow(bg, `SELECT processing_status FROM source_event WHERE id=$1`, src).Scan(&reply.ProcStat)
		reply.Obs = "disabled"
	case "toggle-default":
		if act.Obs == "inactive-default" {
			_, _ = a.pool.Exec(bg, `UPDATE wealth_account SET active=false WHERE id=$1`, a.wealth)
			_, _ = a.pool.Exec(bg, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'RDN B','ASSET','MUTUAL_FUND','INVESTMENT')`, a.household)
		} else {
			_, _ = a.pool.Exec(bg, `UPDATE financial_email_source SET default_wealth_account_id=NULL WHERE id=$1`, a.fsrc)
		}
		act.Amount = fmt.Sprintf("%d", int64(3000000)+a.seq.Add(40000))
		src, err := feSeedForAmt(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-toggle", act.Amount)
		if err != nil {
			return nil, err
		}
		gw := &feGateway{raw: feGatewayRaw(act, a)}
		if err := NewProcessor(a.pool, gw).Process(bg, Payload{SourceEventID: src}); err != nil {
			return nil, err
		}
		feFill(bg, a, src, &reply)
		_, _ = a.pool.Exec(bg, `UPDATE wealth_account SET active=true WHERE id=$1`, a.wealth)
		_, _ = a.pool.Exec(bg, `UPDATE financial_email_source SET default_wealth_account_id=$2 WHERE id=$1`, a.fsrc, a.wealth)
		_, _ = a.pool.Exec(bg, `DELETE FROM wealth_account WHERE household_id=$1 AND name='RDN B'`, a.household)
	case "project":
		projSrc, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-proj")
		if err != nil {
			return nil, err
		}
		var obsID string
		if err := a.pool.QueryRow(bg, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,1,'CASH_MOVEMENT','{}'::jsonb,'PENDING') RETURNING id`, a.household, projSrc).Scan(&obsID); err != nil {
			return nil, err
		}
		proc := NewProcessor(a.pool, nil)
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return nil, err
		}
		for attempt := 0; attempt < 2; attempt++ {
			if err := proc.insertReviewDecision(bg, tx, a.household, obsID, "FINANCIAL_EMAIL_RESOLUTION"); err != nil {
				_ = tx.Rollback(bg)
				return nil, err
			}
		}
		if err := tx.Commit(bg); err != nil {
			return nil, err
		}
		var chat string
		_ = a.pool.QueryRow(bg, `SELECT telegram_user_id::text FROM telegram_identity WHERE household_id=$1 LIMIT 1`, a.household).Scan(&chat)
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE financial_email_observation_id=$1)`, obsID).Scan(&reply.ReqN)
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND review_request_id IN (SELECT id FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE financial_email_observation_id=$2))`, chat, obsID).Scan(&reply.RecipN)
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE review_item_id IN (SELECT id FROM review_item WHERE financial_email_observation_id=$1))`, obsID).Scan(&reply.SendN)
		reply.Obs = "project"
	case "resolution-persist":
		rpSrc, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-rp")
		if err != nil {
			return nil, err
		}
		var obsID string
		if err := a.pool.QueryRow(bg, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status,resolved_account_id) VALUES($1,$2,0,'CASH_MOVEMENT','{}'::jsonb,'PENDING',$3) RETURNING id`, a.household, rpSrc, a.account).Scan(&obsID); err != nil {
			return nil, err
		}
		proc := &Processor{pool: a.pool}
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback(bg)
		if err := proc.resolutionReview(bg, tx, a.household, rpSrc, obsID, a.account, "", nil, ""); err != nil {
			return nil, err
		}
		if err := tx.Commit(bg); err != nil {
			return nil, err
		}
		var resolved *string
		if err := a.pool.QueryRow(bg, `SELECT resolved_account_id::text FROM financial_email_observation WHERE id=$1`, obsID).Scan(&resolved); err != nil {
			return nil, err
		}
		reply.PersistOK = resolved != nil && *resolved == a.account
		var rawDec []byte
		if err := a.pool.QueryRow(bg, `SELECT decision FROM review_item WHERE financial_email_observation_id=$1`, obsID).Scan(&rawDec); err == nil {
			var dec reviewdec.Decision
			if json.Unmarshal(rawDec, &dec) == nil {
				reply.Missing = dec.MissingFacts
			}
		}
		reply.Obs = "resolution-persist"
	case "terminal-probe":
		tpSrc, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-tp")
		if err != nil {
			return nil, err
		}
		var obsID string
		if err := a.pool.QueryRow(bg, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'CASH_MOVEMENT','{}','APPLIED') RETURNING id`, a.household, tpSrc).Scan(&obsID); err != nil {
			return nil, err
		}
		reply.ObsID = obsID
		p := &Processor{pool: a.pool}
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback(bg)
		if err := p.review(bg, tx, a.household, tpSrc, obsID); err != nil {
			return nil, err
		}
		if err := p.conflictingReferenceReview(bg, tx, a.household, tpSrc, obsID); err != nil {
			return nil, err
		}
		if err := p.resolutionReview(bg, tx, a.household, tpSrc, obsID, "", "", nil, ""); err != nil {
			return nil, err
		}
		if err := p.reconcileReview(bg, tx, a.household, tpSrc, obsID, "", "", time.Now(), "", "", nil); err != nil {
			return nil, err
		}
		if err := tx.Commit(bg); err != nil {
			return nil, err
		}
		_ = a.pool.QueryRow(bg, `SELECT status FROM financial_email_observation WHERE id=$1`, obsID).Scan(&reply.Status)
		reply.Obs = "terminal-probe"
	case "terminal-failure":
		tfSrc, err := feSeedFor(a, bg, a.pool, a.household, a.fsrc, a.stamp+"-tf")
		if err != nil {
			return nil, err
		}
		p := NewProcessor(a.pool, &feGateway{raw: `{"observations":[]}`})
		for i := 0; i < 2; i++ {
			tx, err := a.pool.Begin(bg)
			if err != nil {
				return nil, err
			}
			if err := p.TerminalFailureTx(bg, tx, tfSrc); err != nil {
				_ = tx.Rollback(bg)
				return nil, err
			}
			if err := tx.Commit(bg); err != nil {
				return nil, err
			}
		}
		_ = a.pool.QueryRow(bg, `SELECT processing_status FROM source_event WHERE id=$1`, tfSrc).Scan(&reply.ProcStat)
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2::text`, a.household, tfSrc).Scan(&reply.IngActN)
		reply.Status = reply.ProcStat
		reply.Obs = "terminal-failure"
	}
	return finish()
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
	st := w.State.(*feState)
	dTx := r.After.Tx - r.Before.Tx
	dRev := r.After.Rev - r.Before.Rev
	dWealth := r.After.Wealth - r.Before.Wealth
	dObs := r.After.Obs - r.Before.Obs
	switch act.Op {
	case "process":
		switch act.Obs {
		case "valid-cash":
			if act.Move == "WITHDRAWAL" && act.RefPick == "fresh" {
				if r.Status != "APPLIED" || r.Related != "" || r.Purpose != "INTERNAL_TRANSFER" || dTx != 1 {
					return tearhost.Assert("withdrawal-applies-no-wealth", fmt.Sprintf("status=%s purpose=%s related=%s dTx=%d", r.Status, r.Purpose, r.Related, dTx))
				}
			} else if act.Move == "WITHDRAWAL" {
				if r.Status != "REVIEW" {
					return tearhost.Assert("withdrawal-ref-conflict-reviews", "status="+r.Status)
				}
			} else if act.RefPick == "conflict" {
				if r.Status != "REVIEW" || dTx != 0 || dRev != 1 {
					return tearhost.Assert("conflicting-ref-reviews", fmt.Sprintf("status=%s dTx=%d dRev=%d", r.Status, dTx, dRev))
				}
				if len(r.Actions) != 1 || r.Actions[0] != "IGNORE" {
					return tearhost.Assert("conflict-ignore-only", fmt.Sprintf("actions=%v", r.Actions))
				}
			} else if act.RefPick == "reuse" && act.Move == "ASSET_PURCHASE" {
				if r.Status != "REVIEW" || dTx != 0 {
					return tearhost.Assert("reuse-asset-conflict-reviews", fmt.Sprintf("status=%s dTx=%d", r.Status, dTx))
				}
				if len(r.Actions) != 1 || r.Actions[0] != "IGNORE" {
					return tearhost.Assert("conflict-ignore-only", fmt.Sprintf("actions=%v", r.Actions))
				}
			} else if act.RefPick == "reuse" {
				if r.Status != "APPLIED" || dTx != 0 {
					return tearhost.Assert("reuse-no-second-tx", fmt.Sprintf("status=%s dTx=%d", r.Status, dTx))
				}
			} else {
				if r.Status != "APPLIED" || dTx != 1 {
					return tearhost.Assert("valid-cash-applies", fmt.Sprintf("status=%s dTx=%d", r.Status, dTx))
				}
			}
		case "valid-wealth":
			if r.Status != "APPLIED" || dTx != 0 || dWealth != 1 {
				return tearhost.Assert("valid-wealth-applies", fmt.Sprintf("status=%s dTx=%d dWealth=%d", r.Status, dTx, dWealth))
			}
		case "noop", "capability-collapse":
			if r.Status != "IGNORED" || dTx != 0 || dRev != 0 || dWealth != 0 {
				return tearhost.Assert("noop-ignored", fmt.Sprintf("%s status=%s dTx=%d dRev=%d dWealth=%d", act.Obs, r.Status, dTx, dRev, dWealth))
			}
		case "unknown", "bad-amount", "malformed-date":
			if r.Status != "REVIEW" || dTx != 0 || dRev != 1 {
				return tearhost.Assert("ambiguity-to-inbox", fmt.Sprintf("%s status=%s dTx=%d dRev=%d", act.Obs, r.Status, dTx, dRev))
			}
		case "wordonly":
			if r.Status != "REVIEW" || dTx != 0 || dRev != 1 {
				return tearhost.Assert("wordonly-hint-to-inbox", fmt.Sprintf("status=%s dTx=%d dRev=%d", r.Status, dTx, dRev))
			}
			if r.ReviewType != "FINANCIAL_EMAIL_RESOLUTION" {
				return tearhost.Assert("resolution-review-type", "reviewType="+r.ReviewType)
			}
		case "wealth-unresolvable":
			if r.Status != "REVIEW" || dTx != 0 || dWealth != 1 || dRev != 1 {
				return tearhost.Assert("wealth-unresolvable-reviews", fmt.Sprintf("status=%s dTx=%d dWealth=%d dRev=%d", r.Status, dTx, dWealth, dRev))
			}
			if r.ReviewType != "WEALTH_OBSERVATION_CONFIRMATION" {
				return tearhost.Assert("wealth-review-type", "reviewType="+r.ReviewType)
			}
		case "multi-obs":
			if dObs != 2 || dRev != 2 {
				return tearhost.Assert("multi-obs-independent-bindings", fmt.Sprintf("dObs=%d dRev=%d", dObs, dRev))
			}
		case "zero-obs":
			if dTx != 0 || dRev != 0 || dWealth != 0 || dObs != 0 {
				return tearhost.Assert("zero-obs-idempotent", fmt.Sprintf("dTx=%d dRev=%d dWealth=%d dObs=%d", dTx, dRev, dWealth, dObs))
			}
		case "foreign-ref":
			if !st.ForeignOK {
				if r.Status != "APPLIED" || dTx != 1 {
					return tearhost.Assert("foreign-household-isolated", fmt.Sprintf("status=%s dTx=%d (foreign ref must not reuse foreign tx)", r.Status, dTx))
				}
				st.ForeignOK = true
			} else if r.Status == "APPLIED" && dTx != 1 {
				return tearhost.Assert("foreign-household-isolated", fmt.Sprintf("status=%s dTx=%d", r.Status, dTx))
			}
		}
		if act.Obs == "valid-cash" && act.RefPick == "fresh" && act.Move != "WITHDRAWAL" {
			st.ReuseSeed = true
		}
	case "reprocess":
		if !st.Started {
			st.Started = true
			return nil
		}
		if st.Processed && r.GwCalls != 0 {
			return tearhost.Assert("reprocess-no-second-gateway", fmt.Sprintf("gwCalls=%d after success", r.GwCalls))
		}
		if st.Processed && (dTx != 0 || dRev != 0 || dWealth != 0) {
			return tearhost.Assert("reprocess-no-change", fmt.Sprintf("dTx=%d dRev=%d dWealth=%d", dTx, dRev, dWealth))
		}
		st.Processed = true
	case "preview":
		pdTx := r.AfterPV.Tx - r.Before.Tx
		pdRev := r.AfterPV.Rev - r.Before.Rev
		pdWealth := r.AfterPV.Wealth - r.Before.Wealth
		pdObs := r.AfterPV.Obs - r.Before.Obs
		if pdTx != 0 || pdRev != 0 || pdWealth != 0 || pdObs != 0 {
			return tearhost.Assert("preview-no-mutation", fmt.Sprintf("dTx=%d dRev=%d dWealth=%d dObs=%d", pdTx, pdRev, pdWealth, pdObs))
		}
		if r.PreviewS != "SUCCEEDED" {
			return tearhost.Assert("preview-succeeded", "preview status="+r.PreviewS)
		}
		switch act.Obs {
		case "valid-cash":
			if r.Resol != "CREATE_TRANSFER" && r.Resol != "REUSE_EXISTING_TRANSFER" {
				return tearhost.Assert("preview-matches-production", "cash resolution="+r.Resol)
			}
			if r.ProdStatus != "APPLIED" {
				return tearhost.Assert("preview-matches-production", "cash prod="+r.ProdStatus)
			}
		case "valid-wealth":
			if r.Resol != "ACCEPT_WEALTH_OBSERVATION" || r.ProdStatus != "APPLIED" {
				return tearhost.Assert("preview-matches-production", fmt.Sprintf("wealth resol=%s prod=%s", r.Resol, r.ProdStatus))
			}
		case "noop":
			if r.Resol != "NO_CANONICAL_MUTATION" || r.ProdStatus != "IGNORED" {
				return tearhost.Assert("preview-matches-production", fmt.Sprintf("noop resol=%s prod=%s", r.Resol, r.ProdStatus))
			}
		}
	case "project":
		if r.ReqN != 1 || r.RecipN != 1 {
			return tearhost.Assert("projection-once", fmt.Sprintf("requests=%d recipients=%d sends=%d", r.ReqN, r.RecipN, r.SendN))
		}
		st.Projected = true
		if r.SendN >= 1 {
			st.SendSeen = true
		}
		if r.SendN > 1 {
			return tearhost.Assert("projection-send-once", fmt.Sprintf("sends=%d", r.SendN))
		}
	case "resolution-persist":
		if !r.PersistOK {
			return tearhost.Assert("resolution-persists-entity", "resolved account not persisted")
		}
		if len(r.Missing) != 1 || r.Missing[0] != "wealth_account" {
			return tearhost.Assert("resolution-only-gaps", fmt.Sprintf("missing=%v", r.Missing))
		}
	case "pair":
		if dObs != 2 {
			return tearhost.Assert("pair-no-lost-observation", fmt.Sprintf("dObs=%d", dObs))
		}
		if dTx < 1 || dTx > 1 {
			return tearhost.Assert("pair-creates-transfer", fmt.Sprintf("dTx=%d", dTx))
		}
	case "disabled":
		if r.GwCalls != 0 || r.ProcStat != "IGNORED" || dTx != 0 {
			return tearhost.Assert("disabled-source-ignored", fmt.Sprintf("calls=%d status=%s dTx=%d", r.GwCalls, r.ProcStat, dTx))
		}
	case "toggle-default":
		if act.Obs == "inactive-default" {
			if r.Status != "REVIEW" || dTx != 0 {
				return tearhost.Assert("inactive-default-fails-closed", fmt.Sprintf("status=%s dTx=%d", r.Status, dTx))
			}
		} else {
			if r.Status != "APPLIED" || dTx != 1 {
				return tearhost.Assert("no-default-unique-hint-resolves", fmt.Sprintf("status=%s dTx=%d", r.Status, dTx))
			}
		}
	case "terminal-probe":
		if r.Status != "APPLIED" {
			return tearhost.Assert("terminal-observation-never-rewritten", "status="+r.Status)
		}
	case "terminal-failure":
		if r.ProcStat != "FAILED" || r.IngActN != 1 {
			return tearhost.Assert("terminal-failure-finalizes", fmt.Sprintf("status=%s actions=%d", r.ProcStat, r.IngActN))
		}
		st.TermFailed = true
	}
	return nil
}

type pvApp struct {
	pool *pgxpool.Pool
	hh   string
	src  string
	pv   string
	user string
}

type pvState struct {
	Seen      int  `json:"seen"`
	Failed    bool `json:"failed"`
	Succeeded bool `json:"succeeded"`
	AgedLive  bool `json:"agedLive"`
}

type pvAction struct {
	Op string `json:"op"`
}

type pvReply struct {
	Op        string `json:"op"`
	Status    string `json:"status"`
	Live      bool   `json:"live"`
	Aged      bool   `json:"aged"`
	PreLive   bool   `json:"preLive"`
	PreAged   bool   `json:"preAged"`
	PreStatus string `json:"preStatus"`
}

func previewLifecycleDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "preview-lifecycle",
			Description: "terminal previews never revive; sweep fails only aged orphans without live job",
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
			if a.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)); err != nil {
				return fail(err)
			}
			if a.src, err = q(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Provider','sender@example.test',ARRAY['CASH_MOVEMENT','WEALTH_VALUE']::text[],'DRAFT',$2) RETURNING id`, a.hh, a.user); err != nil {
				return fail(err)
			}
			if a.pv, err = q(`INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,created_by_user_id) SELECT $1,id,config_version,'subject','body',$2 FROM financial_email_source WHERE id=$3 RETURNING id`, a.hh, a.user, a.src); err != nil {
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
				tearhost.Generated("sweep", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")}), 2),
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
			var preStatus string
			_ = a.pool.QueryRow(bg, `SELECT status::text FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&preStatus)
			var preLive, preAged bool
			_ = a.pool.QueryRow(bg, `SELECT EXISTS(SELECT 1 FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND status IN ('PENDING','RUNNING') AND payload_json->>'preview_id'=$1::text)`, a.pv).Scan(&preLive)
			_ = a.pool.QueryRow(bg, `SELECT created_at < now()-interval '15 minutes' FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&preAged)
			switch act.Op {
			case "start-ok":
				ensureJob()
				p := NewProcessor(a.pool, &tearPreviewGateway{raw: tearPreviewNoopOutput})
				_ = p.ProcessPreview(bg, PreviewPayload{PreviewID: a.pv})
				_, _ = a.pool.Exec(bg, `UPDATE job SET status='SUCCEEDED' WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND (payload_json->>'preview_id')::uuid=$1::uuid`, a.pv)
			case "start-fail":
				var st string
				_ = a.pool.QueryRow(bg, `SELECT status::text FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&st)
				if st == "PENDING" || st == "PROCESSING" {
					ensureJob()
				}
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
			var live bool
			_ = a.pool.QueryRow(bg, `SELECT EXISTS(SELECT 1 FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND status IN ('PENDING','RUNNING') AND payload_json->>'preview_id'=$1::text)`, a.pv).Scan(&live)
			var aged bool
			_ = a.pool.QueryRow(bg, `SELECT created_at < now()-interval '15 minutes' FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&aged)
			b, _ := json.Marshal(pvReply{Op: act.Op, Status: s, Live: live, Aged: aged, PreLive: preLive, PreAged: preAged, PreStatus: preStatus})
			return b, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			type res struct {
				i int
				r tearhost.Raw
				e error
			}
			ch := make(chan res, len(raws))
			def := previewLifecycleDef()
			for i, raw := range raws {
				go func(i int, raw tearhost.Raw) {
					r, err := def.Act(w, raw)
					ch <- res{i, r, err}
				}(i, raw)
			}
			out := make([]tearhost.Raw, len(raws))
			for range raws {
				x := <-ch
				if x.e != nil {
					return nil, x.e
				}
				out[x.i] = x.r
			}
			return out, nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*pvApp)
			var s string
			if err := a.pool.QueryRow(context.Background(), `SELECT status::text FROM financial_email_preview WHERE id=$1`, a.pv).Scan(&s); err != nil {
				return err
			}
			switch s {
			case "PENDING", "PROCESSING", "SUCCEEDED", "FAILED":
			default:
				return tearhost.Assert("preview-known-status", "unknown status "+s)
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
			if r.PreStatus == "FAILED" && r.Status != "FAILED" {
				return tearhost.Assert("failed-absorbing", "FAILED preview changed to "+r.Status)
			}
			if r.PreStatus == "SUCCEEDED" && r.Status != "SUCCEEDED" {
				return tearhost.Assert("succeeded-absorbing", "SUCCEEDED preview changed to "+r.Status)
			}
			if act.Op == "sweep" {
				open := r.Status == "PENDING" || r.Status == "PROCESSING"
				if r.PreLive && open {
				} else if !r.PreAged && open {
				} else if r.PreAged && !r.PreLive && !r.Live && open {
					return tearhost.Assert("sweep-fails-aged-orphan", "aged orphan not failed by sweep (preLive/preAged)")
				}
				if open && r.Live && !r.PreLive {
				}
			}
			if r.Status == "SUCCEEDED" {
				st.Succeeded = true
			}
			if r.Status == "FAILED" {
				st.Failed = true
			}
			if act.Op == "terminal" && r.PreStatus != "SUCCEEDED" && r.PreStatus != "FAILED" && r.Status != "FAILED" {
				return tearhost.Assert("terminal-fails-open-preview", "terminal on open preview status="+r.Status)
			}
			return nil
		},
	}
}

type tearPreviewGateway struct {
	raw  string
	fail bool
	hook func(context.Context) error
	once bool
}

func (g *tearPreviewGateway) NativeToolCall(ctx context.Context, _ string, _ string, _ any, _ []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if g.once && g.hook != nil {
		hook := g.hook
		g.hook = nil
		if err := hook(ctx); err != nil {
			return gateway.ToolCall{}, gateway.Metadata{}, err
		}
	}
	if g.fail {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("gateway unavailable")
	}
	return gateway.ToolCall{Name: "emit_financial_email_observations", Arguments: json.RawMessage(g.raw)}, gateway.Metadata{Model: "test"}, nil
}

const tearPreviewNoopOutput = `{"observations":[{"kind":"NON_ACTIONABLE","movement_type":null,"amount_idr":null,"occurred_at":null,"funding_account_hint":null,"provider_account_hint":null,"provider_reference":null,"account_hint":null,"value_idr":null,"observed_date":null,"confidence":0.9}]}`
