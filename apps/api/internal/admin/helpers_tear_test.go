package admin

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(adminHelpersDef())
}

type ahAction struct {
	Op       string `json:"op"`
	TimeOff  int64  `json:"timeOff"`
	IDKind   string `json:"idKind"`
	Limit    string `json:"limit"`
	Date     string `json:"date"`
	End      bool   `json:"end"`
	Payload  string `json:"payload"`
	Mode     string `json:"mode"`
	AgeOffMs int64  `json:"ageOffMs"`
}

func adminHelpersDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "admin-helpers", Description: "cursor round-trip and kind rejection, pageLimit clamp, dateBound, safeJobRefs redaction, reviewAgeMs freeze", MaxSteps: 6, Hosts: []string{"app"}},
		Open:    func(_ tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:   func(any) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("cursor", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("cursor")},
					tearhost.GenField{Name: "idKind", Gen: tearhost.GElement("uuid", "numeric", "text", "wrongkind", "garbage", "empty", "noseparator", "badtime", "emptyid")},
					tearhost.GenField{Name: "timeOff", Gen: tearhost.GInt(0, 1000000)},
				), 3),
				tearhost.Generated("pagelimit", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("pagelimit")},
					tearhost.GenField{Name: "limit", Gen: tearhost.GElement("", "0", "-5", "1", "50", "100", "101", "999", "abc", "12x")},
				), 2),
				tearhost.Generated("datebound", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("datebound")},
					tearhost.GenField{Name: "date", Gen: tearhost.GElement("", "2026-08-01", "2026-08-01T10:00:00Z", "garbage", "2026-13-01")},
					tearhost.GenField{Name: "end", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("saferefs", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("saferefs")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("mixed", "noise", "garbage", "empty")},
				), 2),
				tearhost.Generated("reviewage", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reviewage")},
					tearhost.GenField{Name: "ageOffMs", Gen: tearhost.GInt(-100000, 10000000)},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("open", "resolved", "resolvedBefore")},
				), 2),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act ahAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			if err := ahJudge(act); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b, nil
		},
	}
}

func ahKind(k string) (cursorIDKind, bool) {
	switch k {
	case "uuid", "wrongkind":
		return cursorUUID, true
	case "numeric":
		return cursorNumeric, true
	case "text":
		return cursorText, true
	}
	return cursorUUID, false
}

func ahJudge(act ahAction) error {
	base := time.Date(2026, 8, 30, 3, 10, 11, 12, time.UTC).Add(time.Duration(act.TimeOff) * time.Second)
	switch act.Op {
	case "cursor":
		uid := uuid.NewString()
		id := uid
		var kind cursorIDKind
		switch act.IDKind {
		case "uuid":
			kind = cursorUUID
		case "numeric":
			kind = cursorNumeric
			id = "42"
		case "text":
			kind = cursorText
			id = "not-a-uuid"
		case "wrongkind":
			kind = cursorNumeric
			id = uid
		case "empty":
			if _, ok, err := parseCursor("", cursorUUID); ok || err != nil {
				return tearhost.Assert("cursor-empty-absent", "empty cursor not absent")
			}
			return nil
		case "garbage":
			if _, ok, err := parseCursor("!!!not-base64!!!", cursorUUID); err == nil || ok {
				return tearhost.Assert("cursor-malformed-rejected", "garbage accepted")
			}
			return nil
		case "noseparator":
			c := base64.RawURLEncoding.EncodeToString([]byte("no-separator-here"))
			if _, ok, err := parseCursor(c, cursorUUID); err == nil || ok {
				return tearhost.Assert("cursor-malformed-rejected", "no-separator accepted")
			}
			return nil
		case "badtime":
			c := base64.RawURLEncoding.EncodeToString([]byte("not-a-time|42"))
			if _, ok, err := parseCursor(c, cursorNumeric); err == nil || ok {
				return tearhost.Assert("cursor-malformed-rejected", "bad time accepted")
			}
			return nil
		case "emptyid":
			c := base64.RawURLEncoding.EncodeToString([]byte(base.Format(time.RFC3339Nano) + "|"))
			if _, ok, err := parseCursor(c, cursorText); err == nil || ok {
				return tearhost.Assert("cursor-malformed-rejected", "empty id accepted")
			}
			return nil
		}
		enc := makeCursor(base, id)
		got, ok, err := parseCursor(enc, kind)
		if act.IDKind == "wrongkind" {
			if err == nil || ok {
				return tearhost.Assert("cursor-wrong-kind-rejected", "uuid accepted as numeric")
			}
			return nil
		}
		if err != nil || !ok || !got.Time.Equal(base) || got.ID != id {
			return tearhost.Assert("cursor-round-trip", fmt.Sprintf("kind=%s err=%v got=%v", act.IDKind, err, got))
		}
		if act.IDKind == "uuid" {
			if _, _, err := parseCursor(makeCursor(base, "42"), cursorUUID); err == nil {
				return tearhost.Assert("cursor-wrong-kind-rejected", "numeric accepted as uuid")
			}
			if _, err := strconv.Atoi("42"); err != nil {
				return err
			}
		}
	case "pagelimit":
		req := httptest.NewRequest(http.MethodGet, "/?limit="+act.Limit, nil)
		got := pageLimit(req, 50, 100)
		want := 50
		if act.Limit != "" {
			if n, err := fmt.Sscanf(act.Limit, "%d", new(int)); err == nil && n == 1 {
				var v int
				_, _ = fmt.Sscanf(act.Limit, "%d", &v)
				want = v
			}
		}
		if want < 1 {
			want = 50
		}
		if want > 100 {
			want = 100
		}
		if got != want {
			return tearhost.Assert("pagelimit-clamp", fmt.Sprintf("limit=%q got %d want %d", act.Limit, got, want))
		}
	case "datebound":
		got, ok := dateBound(act.Date, act.End)
		if act.Date == "" {
			if ok {
				return tearhost.Assert("datebound", "empty date present")
			}
			return nil
		}
		if strings.Contains(act.Date, "T") {
			want, _ := time.Parse(time.RFC3339, act.Date)
			if !ok || !got.Equal(want) {
				return tearhost.Assert("datebound", "rfc3339 changed")
			}
			return nil
		}
		if _, err := time.Parse("2006-01-02", act.Date); err != nil {
			if ok {
				return tearhost.Assert("datebound", "garbage date accepted")
			}
			return nil
		}
		want, _ := time.Parse("2006-01-02", act.Date)
		if act.End {
			want = want.AddDate(0, 0, 1)
		}
		if !ok || !got.Equal(want) {
			return tearhost.Assert("datebound", "date bound wrong "+act.Date)
		}
	case "saferefs":
		var payload string
		var want map[string]string
		switch act.Mode {
		case "mixed":
			payload = `{"source_event_id":"s1","document_id":"d1","insight_id":"i1","review_item_id":"r1","household_id":"secret","api_key":"k","amount":"999"}`
			want = map[string]string{"source_event_id": "s1", "document_id": "d1", "insight_id": "i1", "review_item_id": "r1"}
		case "noise":
			payload = `{"source_event_id":123,"document_id":"","message":"raw"}`
			want = map[string]string{}
		case "garbage":
			payload = `not json`
			want = map[string]string{}
		case "empty":
			payload = `{}`
			want = map[string]string{}
		}
		got := safeJobRefs(json.RawMessage(payload))
		if len(got) != len(want) {
			return tearhost.Assert("saferefs-redaction", fmt.Sprintf("got %v want %v", got, want))
		}
		for k, v := range want {
			if got[k] != v {
				return tearhost.Assert("saferefs-redaction", "ref "+k+" wrong")
			}
		}
	case "reviewage":
		created := time.Date(2026, 11, 15, 8, 0, 0, 0, time.UTC)
		resolved := created.Add(61 * time.Minute)
		var got int64
		var want int64
		switch act.Mode {
		case "open":
			now := created.Add(time.Duration(act.AgeOffMs) * time.Millisecond)
			got = reviewAgeMs(created, nil, now)
			want = max(0, act.AgeOffMs)
		case "resolved":
			got = reviewAgeMs(created, &resolved, created.Add(10*time.Hour))
			want = (61 * time.Minute).Milliseconds()
		case "resolvedBefore":
			early := created.Add(-time.Hour)
			got = reviewAgeMs(created, &early, created)
			want = 0
		}
		if got != want {
			return tearhost.Assert("review-age-freeze", fmt.Sprintf("mode=%s got %d want %d", act.Mode, got, want))
		}
	}
	_ = http.MethodGet
	return nil
}
