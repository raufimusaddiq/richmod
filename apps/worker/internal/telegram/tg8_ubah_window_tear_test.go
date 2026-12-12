package telegram

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func tg8UbahWindowCase(t *testing.T) {
	s := newUbahScene(t)
	f := s.f
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, jakartaLocation())
	until := base.Add(10 * time.Minute)
	f.exec(`UPDATE review_conversation SET context_json=jsonb_set(context_json,'{ubah,until}',to_jsonb($2::text)) WHERE review_request_id=$1`, s.request, until.UTC().Format(time.RFC3339Nano))
	var before string
	f.row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&before}, s.tx)
	editsBefore := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx)

	p := NewProcessor(f.pool, nil)
	p.now = func() time.Time { return base }
	text, _ := f.lastEdit(17)
	if !ubahBoundaryTap(t, p, f, 17, callbackUbah, text) {
		t.Fatal("an in-window tap must be handled")
	}
	text, _ = f.lastEdit(17)
	if !ubahBoundaryTap(t, p, f, 17, callbackUbahCategory, text) {
		t.Fatal("the category chooser must be handled")
	}
	text, _ = f.lastEdit(17)
	if !ubahBoundaryTap(t, p, f, 17, callbackCategory+s.other, text) {
		t.Fatal("the category tap must be handled")
	}
	var after string
	f.row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&after}, s.tx)
	if after != s.other || f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx) != editsBefore+1 {
		t.Fatalf("in-window edit must change the transaction once: %s -> %s", before, after)
	}
	if got := ubahUntil(t, f, s.request); !got.Equal(until) {
		t.Fatalf("a tap must never extend the window: until %s -> %s", until, got)
	}

	text, _ = f.lastEdit(17)
	p.now = func() time.Time { return until }
	if !ubahBoundaryTap(t, p, f, 17, callbackUbah, text) {
		t.Fatal("a tap at the deadline must be handled")
	}
	var closed string
	f.row(`SELECT COALESCE(context_json->'ubah'->>'closed','false') FROM review_conversation WHERE review_request_id=$1`, []any{&closed}, s.request)
	if closed != "true" {
		t.Fatalf("a tap at the deadline must close the window, closed=%s", closed)
	}
	if got := ubahUntil(t, f, s.request); !got.Equal(until) {
		t.Fatalf("a tap at the deadline must not extend it: %s -> %s", until, got)
	}
	text, _ = f.lastEdit(17)
	before = after
	p.now = func() time.Time { return until.Add(time.Second) }
	if !ubahBoundaryTap(t, p, f, 17, callbackCategory+s.other, text) {
		t.Fatal("a tap after the deadline must be handled")
	}
	f.row(`SELECT category_id::text FROM transaction WHERE id=$1`, []any{&after}, s.tx)
	if after != before || f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, s.tx) != editsBefore+1 {
		t.Fatal("a closed-window tap must change nothing")
	}
	if _, markup := f.lastEdit(17); strings.Contains(markup, "review:") {
		t.Fatalf("the closed card must lose its Ubah button: %s", markup)
	}
}

func tg8UbahWindowDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "tg8-ubah-window", MaxSteps: 1, Hosts: []string{"app"}},
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"case": "before-at-after"}, 1),
				tearhost.Exact(map[string]any{"case": "all"}, 8),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if err := tg8Run(tg8UbahWindowCase); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func init() {
	RegisterTear(tg8UbahWindowDef())
}
