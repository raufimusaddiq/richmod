package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing/fstest"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/api/internal/webui"
)

func init() {
	RegisterTear(apiRulesDef())
}

type apiAction struct {
	Op   string `json:"op"`
	Path string `json:"path"`
}

func apiRulesDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "api-routing-rules", Description: "api-owned path prefixes vs UI lookalikes, API vs UI security headers", MaxSteps: 6, Hosts: []string{"app"}},
		Open:    func(_ tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:   func(any) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("owned", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("owned")},
					tearhost.GenField{Name: "path", Gen: tearhost.GElement("/api", "/api/v1/transactions", "/webhooks", "/webhooks/telegram", "/finance", "/finance/v1/email/inbond", "/healthz", "/readyz", "/", "/transactions", "/apiary", "/webhooks2", "/health", "/healthz/extra", "/finance2/x", "/apiary/v1")},
				), 3),
				tearhost.Generated("headers", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("headers")},
				), 2),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act apiAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			if act.Op == "owned" {
				want := act.Path == "/api" || act.Path == "/webhooks" || act.Path == "/finance" || act.Path == "/healthz" || act.Path == "/readyz" ||
					strings.HasPrefix(act.Path, "/api/") || strings.HasPrefix(act.Path, "/webhooks/") || strings.HasPrefix(act.Path, "/finance/")
				if apiOwnedPath(act.Path) != want {
					return nil, tearhost.Assert("api-owned-path", act.Path)
				}
			} else {
				next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
				apiRec := httptest.NewRecorder()
				securityHeaders(next).ServeHTTP(apiRec, httptest.NewRequest(http.MethodGet, "/api/v1/x", nil))
				if apiRec.Header().Get("X-Content-Type-Options") != "nosniff" || apiRec.Header().Get("X-Frame-Options") != "DENY" || apiRec.Header().Get("Referrer-Policy") != "same-origin" || !strings.Contains(apiRec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
					return nil, tearhost.Assert("api-security-headers", "API headers wrong")
				}
				assets := fstest.MapFS{"index.html": {Data: []byte("home")}, "assets/main.js": {Data: []byte("js")}}
				ui := newUIHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), webui.NewHandler(assets))
				uiRec := httptest.NewRecorder()
				ui.ServeHTTP(uiRec, httptest.NewRequest(http.MethodGet, "/", nil))
				if uiRec.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" || uiRec.Header().Get("X-Content-Type-Options") != "nosniff" {
					return nil, tearhost.Assert("ui-security-headers", "UI CSP wrong: "+uiRec.Header().Get("Content-Security-Policy"))
				}
			}
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b, nil
		},
	}
}
