package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(webuiDef())
}

type wuAction struct {
	Op     string `json:"op"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Query  string `json:"query"`
}

var wuFiles = fstest.MapFS{
	"index.html":            {Data: []byte("home")},
	"404.html":              {Data: []byte("missing")},
	"transactions.html":     {Data: []byte("transactions")},
	"login.html":            {Data: []byte("login")},
	"assets/main-abc123.js": {Data: []byte("js")},
	"fonts/inter.woff2":     {Data: []byte("font")},
	"manifest.webmanifest":  {Data: []byte(`{"name":"Richmod"}`)},
	"opengraph-image":       {Data: []byte("png")},
	"build-id.txt":          {Data: []byte("0123456789ab\n")},
	"sw.js":                 {Data: []byte("const BUILD=1;")},
	"icons/icon-192.png":    {Data: []byte("png192")},
}

func webuiDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "webui-rules", Description: "method gate, cache classes, redirect, traversal, 404 page, content types", MaxSteps: 8, Hosts: []string{"app"}},
		Open:  func(_ tearhost.Ctx) (any, error) { return NewHandler(wuFiles), nil },
		Close: func(any) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("fetch", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fetch")},
					tearhost.GenField{Name: "method", Gen: tearhost.GElement("GET", "HEAD", "POST", "PUT")},
					tearhost.GenField{Name: "path", Gen: tearhost.GElement("/", "/transactions", "/transactions/", "/login", "/transactions.html", "/assets/main-abc123.js", "/fonts/inter.woff2", "/icons/icon-192.png", "/opengraph-image", "/manifest.webmanifest", "/build-id.txt", "/sw.js", "/missing", "/assets/missing.js", "/../../etc/passwd")},
					tearhost.GenField{Name: "query", Gen: tearhost.GElement("", "a=1")},
				), 4),
				tearhost.Generated("no-404-page", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("no-404-page")},
					tearhost.GenField{Name: "method", Gen: tearhost.GConst("GET")},
					tearhost.GenField{Name: "path", Gen: tearhost.GElement("/missing", "/assets/missing.js")},
					tearhost.GenField{Name: "query", Gen: tearhost.GConst("")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act wuAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			h := w.App.(http.Handler)
			if act.Op == "no-404-page" {
				h = NewHandler(fstest.MapFS{"index.html": {Data: []byte("home")}})
			}
			target := act.Path
			if act.Query != "" {
				target += "?" + act.Query
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(act.Method, target, nil))
			if err := wuJudge(act, rec); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"status": rec.Code})
			return b, nil
		},
	}
}

func wuJudge(act wuAction, rec *httptest.ResponseRecorder) error {
	if act.Method != http.MethodGet && act.Method != http.MethodHead {
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			return tearhost.Assert("webui-method-gate", act.Method+" got "+rec.Header().Get("Allow"))
		}
		return nil
	}
	if rec.Code == http.StatusPermanentRedirect {
		if act.Query == "" && rec.Header().Get("Location") != "/transactions" {
			return tearhost.Assert("webui-trailing-slash-redirect", "location="+rec.Header().Get("Location"))
		}
		return nil
	}
	wantCache := map[string]string{
		"/": "no-store, max-age=0", "/transactions": "no-store, max-age=0", "/transactions.html": "no-store, max-age=0",
		"/login":                 cacheOtherHTML,
		"/assets/main-abc123.js": cacheImmutable, "/fonts/inter.woff2": cachePublic, "/icons/icon-192.png": cachePublic,
		"/opengraph-image": cacheMetadata, "/manifest.webmanifest": cacheMetadata, "/build-id.txt": cacheMetadata,
		"/sw.js": cacheServiceWorker,
	}
	if c, ok := wantCache[act.Path]; ok {
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != c {
			return tearhost.Assert("webui-cache-classes", act.Path+" cache="+rec.Header().Get("Cache-Control")+" want "+c)
		}
		if act.Method == http.MethodHead && rec.Body.Len() != 0 {
			return tearhost.Assert("webui-head-body", "HEAD carried a body")
		}
	}
	if act.Path == "/opengraph-image" && rec.Header().Get("Content-Type") != "image/png" {
		return tearhost.Assert("webui-content-types", "opengraph-image type="+rec.Header().Get("Content-Type"))
	}
	if act.Path == "/missing" || act.Path == "/assets/missing.js" || act.Path == "/../../etc/passwd" {
		if rec.Code != http.StatusNotFound {
			return tearhost.Assert("webui-404", act.Path+" got "+string(rune(rec.Code)))
		}
		if act.Op != "no-404-page" && rec.Header().Get("Cache-Control") != "no-store" {
			return tearhost.Assert("webui-404", "404 cache="+rec.Header().Get("Cache-Control"))
		}
		if act.Op != "no-404-page" && rec.Body.String() != "missing" && act.Method == http.MethodGet {
			return tearhost.Assert("webui-404", "404 body leaked: "+rec.Body.String())
		}
	}
	return nil
}
