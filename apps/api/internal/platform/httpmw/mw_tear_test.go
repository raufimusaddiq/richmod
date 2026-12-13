package httpmw

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(mwDef())
}

type mwAction struct {
	Op      string `json:"op"`
	ReqID   string `json:"reqId"`
	Method  string `json:"method"`
	Path    string `json:"path"`
	Origin  string `json:"origin"`
	Client  string `json:"client"`
	FFEntry string `json:"ffEntry"`
	Advance int    `json:"advance"`
	Status  int    `json:"status"`
}

type mwApp struct {
	limiter *Limiter
	now     time.Time
	mu      sync.Mutex
	counts  map[string]int
}

type mwReply struct {
	Op      string `json:"op"`
	Status  int    `json:"status"`
	ReqID   string `json:"reqId"`
	Retry   string `json:"retry"`
	LogStat int    `json:"logStatus"`
	Allowed bool   `json:"allowed"`
}

var mwHex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

func mwValidID(id string) bool {
	if len(id) < 8 || len(id) > 128 {
		return false
	}
	for _, c := range id {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._:-", c) {
			continue
		}
		return false
	}
	return true
}

func mwDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "httpmw-rules",
			Description: "request-id echo/replace, same-origin gate, per-client rate limit with window reset",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		Open: func(_ tearhost.Ctx) (any, error) {
			a := &mwApp{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), counts: map[string]int{}}
			a.limiter = NewLimiter(3, time.Minute)
			a.limiter.now = func() time.Time {
				a.mu.Lock()
				defer a.mu.Unlock()
				return a.now
			}
			return a, nil
		},
		Close: func(any) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("request-id", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("request-id")},
					tearhost.GenField{Name: "reqId", Gen: tearhost.GElement("", "valid-request-1", "short", "has space in it", "bad/slash-123", "AbC_09.x:y-z", strings.Repeat("a", 129))},
				), 2),
				tearhost.Generated("same-origin", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("same-origin")},
					tearhost.GenField{Name: "method", Gen: tearhost.GElement("GET", "HEAD", "OPTIONS", "POST", "PUT", "DELETE")},
					tearhost.GenField{Name: "path", Gen: tearhost.GElement("/api/v1/transactions", "/webhooks/telegram", "/webhooks", "/healthz")},
					tearhost.GenField{Name: "origin", Gen: tearhost.GElement("", "https://finance.example", "HTTPS://FINANCE.EXAMPLE", "https://attacker.example", "http://finance.example", "not a url")},
				), 3),
				tearhost.Generated("limit-hit", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("limit-hit")},
					tearhost.GenField{Name: "client", Gen: tearhost.GElement("198.51.100.1", "198.51.100.2")},
					tearhost.GenField{Name: "advance", Gen: tearhost.GElement(0, 0, 0, 30, 61)},
				), 3),
				tearhost.Generated("access-log", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("access-log")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement(0, 201, 404, 500)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := mwRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: mwRound,
	}
}

func mwRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*mwApp)
	acts := make([]mwAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]mwReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = mwDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i, r := range replies {
		if err := mwJudge(a, acts[i], r); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func mwDo(a *mwApp, act mwAction) mwReply {
	switch act.Op {
	case "request-id":
		var seen string
		h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			seen = r.Header.Get(RequestIDHeader)
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if act.ReqID != "" {
			req.Header.Set(RequestIDHeader, act.ReqID)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return mwReply{Op: act.Op, ReqID: rec.Header().Get(RequestIDHeader), Allowed: seen == rec.Header().Get(RequestIDHeader)}
	case "same-origin":
		h := SameOrigin("https://finance.example", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		req := httptest.NewRequest(act.Method, act.Path, nil)
		if act.Origin != "" {
			req.Header.Set("Origin", act.Origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return mwReply{Op: act.Op, Status: rec.Code}
	case "limit-hit":
		a.mu.Lock()
		a.now = a.now.Add(time.Duration(act.Advance) * time.Second)
		a.mu.Unlock()
		h := a.limiter.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = act.Client + ":1234"
		if act.FFEntry != "" {
			req.Header.Set("X-Forwarded-For", "203.0.113.9, "+act.FFEntry)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		a.mu.Lock()
		key := act.Client
		if act.FFEntry != "" {
			key = act.FFEntry
		}
		allowed := rec.Code == http.StatusOK
		if allowed {
			a.counts[key]++
		}
		a.mu.Unlock()
		return mwReply{Op: act.Op, Status: rec.Code, Retry: rec.Header().Get("Retry-After"), Allowed: allowed}
	case "access-log":
		var output strings.Builder
		h := AccessLog(slog.New(slog.NewJSONHandler(&output, nil)), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if act.Status == 0 {
				_, _ = io.WriteString(w, "body-only")
				return
			}
			w.WriteHeader(act.Status)
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
		var line struct {
			Status int `json:"status"`
		}
		_ = json.Unmarshal([]byte(output.String()), &line)
		return mwReply{Op: act.Op, Status: rec.Code, LogStat: line.Status}
	}
	return mwReply{Op: act.Op, Status: -1}
}

func mwJudge(a *mwApp, act mwAction, r mwReply) error {
	switch act.Op {
	case "request-id":
		if mwValidID(act.ReqID) {
			if r.ReqID != act.ReqID || !r.Allowed {
				return tearhost.Assert("request-id-echo", "valid id not echoed to header and context: "+act.ReqID+" got "+r.ReqID)
			}
		} else if !mwHex32.MatchString(r.ReqID) || !r.Allowed {
			return tearhost.Assert("request-id-replaced", "invalid id kept: "+r.ReqID)
		}
	case "same-origin":
		bypass := act.Method == http.MethodGet || act.Method == http.MethodHead || act.Method == http.MethodOptions || strings.HasPrefix(act.Path, "/webhooks/")
		want := http.StatusNoContent
		if !bypass && act.Origin != "" {
			o := strings.ToLower(act.Origin)
			if o != "https://finance.example" {
				want = http.StatusForbidden
			}
		}
		if r.Status != want {
			return tearhost.Assert("same-origin-gate", act.Method+" "+act.Path+" origin="+act.Origin+" got "+string(rune(r.Status)))
		}
	case "limit-hit":
		if r.Status == http.StatusTooManyRequests && r.Retry != "60" {
			return tearhost.Assert("limiter-retry-after", "429 without Retry-After 60, got "+r.Retry)
		}
		if r.Status != http.StatusOK && r.Status != http.StatusTooManyRequests {
			return tearhost.Assert("limiter-status", "unexpected status")
		}
	case "access-log":
		want := act.Status
		if want == 0 {
			want = http.StatusOK
		}
		if r.LogStat != want {
			return tearhost.Assert("access-log-status", "logged status mismatch")
		}
	}
	return nil
}
