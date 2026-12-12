package uitelemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(uiDef())
}

type uiApp struct {
	pool     *pgxpool.Pool
	h        *Handler
	a, b     string
	stamp    string
	prins    map[string]auth.Principal
	recs     []uiRec
}

type uiRec struct {
	Household string `json:"household"`
	Screen    string `json:"screen"`
	Action    string `json:"action"`
}

type uiState struct {
	Want []uiRec `json:"want"`
}

type uiAction struct {
	Op      string `json:"op"`
	Body    string `json:"body"`
	Who     string `json:"who"`
	Screen  string `json:"screen"`
	InsKind string `json:"insKind"`
}

func uiDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:      tearhost.TestInfo{ID: "uitelemetry-model", Description: "allowlisted SCREEN_VIEW recorded under caller household only; everything else 400/403 and records nothing; DB constraints reject free text", MaxSteps: 10, Hosts: []string{"app"}},
		NewState:  func() any { return &uiState{} },
		Open:      uiOpen,
		Close:     func(app any) error { app.(*uiApp).pool.Close(); return nil },
		Observe:   func(app any, _ tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{"a": app.(*uiApp).a}); return b },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("post-event", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("post-event")},
					tearhost.GenField{Name: "who", Gen: tearhost.GElement("a", "b", "no-hh", "none")},
					tearhost.GenField{Name: "screen", Gen: tearhost.GElement("home", "transactions", "analytics", "wealth", "inbox", "documents", "household", "settings", "admin", "secrets", "/transactions/123", " home", "home ", "")},
					tearhost.GenField{Name: "body", Gen: tearhost.GElement("ok", "unknown-action", "lower-action", "extra-amount", "extra-note", "extra-household", "missing-action", "empty", "not-json", "trailing", "numeric-screen", "oversized")},
				), 4),
				tearhost.Generated("direct-insert", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("direct-insert")},
					tearhost.GenField{Name: "insKind", Gen: tearhost.GElement("valid", "free-screen", "free-action", "noscreen-uievent", "screen-nonui")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := uiRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: uiRound,
	}
}

func uiOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "uitelemetry-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	a := &uiApp{pool: pool, stamp: stamp, prins: map[string]auth.Principal{}}
	bg := context.Background()
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-a").Scan(&a.a); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-b").Scan(&a.b); err != nil {
		return fail(err)
	}
	a.prins["a"] = auth.Principal{UserID: "u-a-" + stamp, HouseholdID: a.a, HasHousehold: true}
	a.prins["b"] = auth.Principal{UserID: "u-b-" + stamp, HouseholdID: a.b, HasHousehold: true}
	a.prins["no-hh"] = auth.Principal{UserID: "u-no-" + stamp}
	a.h = &Handler{record: func(_ context.Context, hh, screen, action string) error {
		a.recs = append(a.recs, uiRec{hh, screen, action})
		return nil
	}}
	a.recs = nil
	return a, nil
}

func uiBody(act uiAction) string {
	switch act.Body {
	case "ok":
		b, _ := json.Marshal(map[string]any{"screen": act.Screen, "action": "SCREEN_VIEW"})
		return string(b)
	case "unknown-action":
		return fmt.Sprintf(`{"screen":%q,"action":"EXFILTRATE"}`, act.Screen)
	case "lower-action":
		return fmt.Sprintf(`{"screen":%q,"action":"screen_view"}`, act.Screen)
	case "extra-amount":
		return fmt.Sprintf(`{"screen":%q,"action":"SCREEN_VIEW","amount":"9923834"}`, act.Screen)
	case "extra-note":
		return fmt.Sprintf(`{"screen":%q,"action":"SCREEN_VIEW","note":"Orang Tua"}`, act.Screen)
	case "extra-household":
		return fmt.Sprintf(`{"screen":%q,"action":"SCREEN_VIEW","householdId":"house-b"}`, act.Screen)
	case "missing-action":
		return fmt.Sprintf(`{"screen":%q}`, act.Screen)
	case "empty":
		return ""
	case "not-json":
		return "not json"
	case "trailing":
		return fmt.Sprintf(`{"screen":%q,"action":"SCREEN_VIEW"} {}`, act.Screen)
	case "numeric-screen":
		return `{"screen":123,"action":"SCREEN_VIEW"}`
	case "oversized":
		return fmt.Sprintf(`{"screen":%q,"action":"SCREEN_VIEW","pad":%q}`, act.Screen, strings.Repeat("p", 600))
	}
	return ""
}

func uiValidScreen(s string) bool {
	for _, v := range []string{"home", "transactions", "analytics", "wealth", "inbox", "documents", "household", "settings", "admin"} {
		if s == v {
			return true
		}
	}
	return false
}

func uiRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*uiApp)
	st := w.State.(*uiState)
	a.recs = a.recs[:0]
	acts := make([]uiAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]map[string]any, len(acts))
	for i, act := range acts {
		if act.Op == "direct-insert" {
			status := uiDirectInsert(a, act.InsKind)
			replies[i] = map[string]any{"status": status}
			continue
		}
		body := uiBody(act)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/telemetry/events", strings.NewReader(body))
		if act.Who != "none" {
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.prins[act.Who]))
		}
		rec := httptest.NewRecorder()
		a.h.Create(rec, req)
		replies[i] = map[string]any{"status": rec.Code}
		_ = st
	}
	for i, act := range acts {
		if err := uiJudge(a, act, replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func uiJudge(a *uiApp, act uiAction, reply map[string]any) error {
	code, _ := reply["status"].(int)
	if act.Op == "direct-insert" {
		wantOK := act.InsKind == "valid"
		if wantOK && code != 204 {
			return tearhost.Assert("ui-db-constraint", act.InsKind+" valid insert rejected")
		}
		if !wantOK && code == 204 {
			return tearhost.Assert("ui-db-constraint", act.InsKind+" accepted")
		}
		return nil
	}
	if act.Who == "none" || act.Who == "no-hh" {
		if code != http.StatusForbidden || len(a.recs) != 0 {
			return tearhost.Assert("ui-no-household-403", fmt.Sprintf("who=%s code=%d recs=%d", act.Who, code, len(a.recs)))
		}
		return nil
	}
	okBody := act.Body == "ok" && uiValidScreen(act.Screen)
	if okBody {
		hh := a.prins[act.Who].HouseholdID
		if code != http.StatusNoContent || len(a.recs) != 1 || a.recs[0] != (uiRec{hh, act.Screen, "SCREEN_VIEW"}) {
			return tearhost.Assert("ui-allowlisted-recorded", fmt.Sprintf("code=%d recs=%v", code, a.recs))
		}
		return nil
	}
	if code != http.StatusBadRequest || len(a.recs) != 0 {
		return tearhost.Assert("ui-reject-unrecorded", fmt.Sprintf("body=%s screen=%q code=%d recs=%d", act.Body, act.Screen, code, len(a.recs)))
	}
	return nil
}

func uiDirectInsert(a *uiApp, kind string) int {
	ctx := context.Background()
	switch kind {
	case "valid":
		_, err := a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,screen,action) VALUES($1,'UI_EVENT','home','SCREEN_VIEW')`, a.a)
		if err != nil {
			return 500
		}
		return 204
	case "free-screen":
		_, err := a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,screen,action) VALUES($1,'UI_EVENT','Rp 9.923.834','SCREEN_VIEW')`, a.a)
		if err == nil {
			return 204
		}
		return 400
	case "free-action":
		_, err := a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,screen,action) VALUES($1,'UI_EVENT','home','free text')`, a.a)
		if err == nil {
			return 204
		}
		return 400
	case "noscreen-uievent":
		_, err := a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action) VALUES($1,'UI_EVENT','SCREEN_VIEW')`, a.a)
		if err == nil {
			return 204
		}
		return 400
	case "screen-nonui":
		_, err := a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,screen) VALUES($1,'REVIEW_TURN','IGNORE','home')`, a.a)
		if err == nil {
			return 204
		}
		return 400
	}
	return 200
}
