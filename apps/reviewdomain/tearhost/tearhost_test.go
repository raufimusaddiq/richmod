package tearhost_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func serveLines(t *testing.T, defs []tearhost.TestDef, lines ...string) []string {
	t.Helper()
	in := strings.Join(lines, "\n") + "\n"
	var out bytes.Buffer
	if err := tearhost.ServeOn(strings.NewReader(in), &out, defs...); err != nil {
		t.Fatalf("ServeOn: %v", err)
	}
	s := strings.TrimRight(out.String(), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func TestGoldenCounter(t *testing.T) {
	lines := serveLines(t, []tearhost.TestDef{counterDef()},
		`{"v":4,"id":1,"op":"describe"}`,
		`{"v":4,"id":1,"op":"open","seed":"12905205531164239171","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","test":"counter","bug":null,"restart":false}`,
		`{"v":4,"id":2,"op":"settle","node":"app","nowNs":"1767225600000000000"}`,
		`{"v":4,"id":3,"op":"check","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":4,"op":"choices","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":5,"op":"act","node":"app","nowNs":"1767225600000000000","action":{"op":"Add","n":2},"schedules":{}}`,
		`{"v":4,"id":6,"op":"turn","node":"app","nowNs":"1767225600000000000","timers":true,"schedules":{}}`,
		`{"v":4,"id":7,"op":"settle","node":"app","nowNs":"1767225600000000000"}`,
		`{"v":4,"id":8,"op":"reply","node":"app","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":9,"op":"check","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":10,"op":"close"}`,
	)
	if len(lines) != 11 {
		t.Fatalf("got %d replies: %v", len(lines), lines)
	}
	if !strings.Contains(lines[0], `"tests":[{`) || !strings.Contains(lines[0], `"id":"counter"`) {
		t.Fatalf("describe reply: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"state":{"promised":0}`) {
		t.Fatalf("open reply: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"result":{"total":0}`) {
		t.Fatalf("settle reply: %s", lines[2])
	}
	if !strings.Contains(lines[3], `"ok":true`) {
		t.Fatalf("check reply: %s", lines[3])
	}
	if !strings.Contains(lines[4], `"gen":{"kind":"object"`) {
		t.Fatalf("choices reply: %s", lines[4])
	}
	if !strings.Contains(lines[5], `"result":{"total":2}`) {
		t.Fatalf("act reply: %s", lines[5])
	}
	if !strings.Contains(lines[5], `"state":{"promised":2}`) {
		t.Fatalf("act state: %s", lines[5])
	}
	for _, idx := range []int{0, 1, 5, 9} {
		for _, field := range []string{`"idle":true`, `"nextTimerNs":null`, `"timers":`, `"decisions":`, `"nodes":[]`} {
			if !strings.Contains(lines[idx], field) {
				t.Fatalf("reply %d missing %s: %s", idx, field, lines[idx])
			}
		}
	}
}

func TestOpenTestSelectionAndNotOpen(t *testing.T) {
	lines := serveLines(t, []tearhost.TestDef{counterDef(), concDef()},
		`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","bug":null,"restart":false}`,
		`{"v":4,"id":2,"op":"check","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":3,"op":"close"}`,
	)
	if len(lines) != 3 {
		t.Fatalf("replies: %v", lines)
	}
	if !strings.Contains(lines[0], `"kind":"protocol"`) || !strings.Contains(lines[0], "open must name one with 'test'") {
		t.Fatalf("multi-test open without test: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"kind":"not-open"`) {
		t.Fatalf("check outside trial: %s", lines[1])
	}
	lines = serveLines(t, []tearhost.TestDef{counterDef(), concDef()},
		`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","test":"conc-counter","bug":"race-inc","restart":false}`,
		`{"v":4,"id":2,"op":"close"}`,
	)
	if !strings.Contains(lines[0], `"ok":true`) {
		t.Fatalf("named open: %s", lines[0])
	}
}

func TestRoundsBufferAndReplyOrder(t *testing.T) {
	lines := serveLines(t, []tearhost.TestDef{concDef()},
		`{"v":4,"id":1,"op":"open","seed":"7","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","test":"conc-counter","bug":null,"restart":false}`,
		`{"v":4,"id":5,"op":"act","node":"app","nowNs":"1767225600000000000","action":{"op":"Add","n":1},"schedules":{"runtime":{"replay":[],"calls":2},"db":{"replay":[],"calls":2}}}`,
		`{"v":4,"id":6,"op":"act","node":"app","nowNs":"1767225600000000000","action":{"op":"Add","n":2},"schedules":{}}`,
		`{"v":4,"id":7,"op":"turn","node":"app","nowNs":"1767225600000000000","timers":true,"schedules":{}}`,
		`{"v":4,"id":8,"op":"check","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":9,"op":"close"}`,
	)
	if len(lines) != 6 {
		t.Fatalf("replies: %v", lines)
	}
	if !strings.Contains(lines[1], `"id":5`) || !strings.Contains(lines[2], `"id":6`) {
		t.Fatalf("round reply order: %s | %s", lines[1], lines[2])
	}
	if !strings.Contains(lines[4], `"ok":true`) {
		t.Fatalf("check after round: %s", lines[4])
	}
}

func TestFailureEncodingAndDefect(t *testing.T) {
	lines := serveLines(t, []tearhost.TestDef{counterDef()},
		`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","test":"counter","bug":"double-inc","restart":false}`,
		`{"v":4,"id":2,"op":"act","node":"app","nowNs":"1767225600000000000","action":{"op":"Add","n":2},"schedules":{}}`,
		`{"v":4,"id":3,"op":"reply","node":"app","nowNs":"1767225600000000000","calls":[]}`,
		`{"v":4,"id":4,"op":"close"}`,
	)
	if !strings.Contains(lines[2], `"kind":"assert"`) {
		t.Fatalf("reply failure kind: %s", lines[2])
	}
	if !strings.Contains(lines[2], `"expected":2`) || !strings.Contains(lines[2], `"observed":4`) {
		t.Fatalf("reply failure values: %s", lines[2])
	}
	if !strings.Contains(lines[2], "reply to app/Add (sent in step 1):") {
		t.Fatalf("reply prefix: %s", lines[2])
	}
	panicky := tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "panicky", Hosts: []string{"app"}},
		NewState: func() any { return &counterState{} },
		Open:     func(tearhost.Ctx) (any, error) { return &counterApp{}, nil },
		Act: func(*tearhost.World, tearhost.Raw) (tearhost.Raw, error) {
			panic("boom-act")
		},
	}
	lines = serveLines(t, []tearhost.TestDef{panicky},
		`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","bug":null,"restart":false}`,
		`{"v":4,"id":2,"op":"act","node":"app","nowNs":"1767225600000000000","action":{"op":"Add","n":1},"schedules":{}}`,
		`{"v":4,"id":3,"op":"close"}`,
	)
	if !strings.Contains(lines[1], `"kind":"defect"`) || !strings.Contains(lines[1], "boom-act") {
		t.Fatalf("panic becomes defect: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"ok":true`) {
		t.Fatalf("host survives panic: %s", lines[2])
	}
}

func TestStrictInboundOps(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
	}{
		{"unknown field", `{"v":4,"id":1,"op":"describe","extra":1}`, "unknown field 'extra'"},
		{"missing calls", `{"v":4,"id":2,"op":"choices","nowNs":"1767225600000000000"}`, "missing field 'calls'"},
		{"duplicate key", `{"v":4,"id":1,"id":2,"op":"describe"}`, "duplicate JSON object key"},
		{"neg zero", `{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp","bug":null,"restart":false,"x":-0}`, "negative zero"},
		{"proto action", `{"v":4,"id":2,"op":"act","node":"app","nowNs":"1767225600000000000","action":{"__proto__":1},"schedules":{}}`, "__proto__"},
		{"unknown op", `{"v":4,"id":1,"op":"bogus"}`, "unknown op"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := tearhost.ServeOn(strings.NewReader(tc.line+"\n"), &out, counterDef())
			if err == nil {
				t.Fatalf("expected error, replies: %s", out.String())
			}
			if !strings.Contains(err.Error(), tc.want) && !strings.Contains(out.String(), tc.want) {
				t.Fatalf("error %q replies %q want %q", err, out.String(), tc.want)
			}
		})
	}
}

func TestChunkedRoundTrip(t *testing.T) {
	big := strings.Repeat("x", 1<<20+5000)
	frame, _ := json.Marshal(map[string]any{"v": 4, "id": 5, "op": "act", "node": "app", "nowNs": "1767225600000000000", "action": map[string]any{"op": "Note", "s": big}, "schedules": map[string]any{}})
	rawPerChunk := ((1<<20 - 128) / 4) * 3
	total := (len(frame) + rawPerChunk - 1) / rawPerChunk
	if total < 2 {
		t.Fatalf("expected chunked, total=%d len=%d", total, len(frame))
	}
	var in strings.Builder
	in.WriteString(`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","test":"counter","bug":null,"restart":false}` + "\n")
	for i := 0; i < total; i++ {
		start := i * rawPerChunk
		end := start + rawPerChunk
		if end > len(frame) {
			end = len(frame)
		}
		data := base64.StdEncoding.EncodeToString(frame[start:end])
		in.WriteString(`{"v":4,"chunk":{"id":"42","seq":` + jsonNumber(i) + `,"total":` + jsonNumber(total) + `,"data":"` + data + `"}}` + "\n")
	}
	in.WriteString(`{"v":4,"id":6,"op":"close"}` + "\n")
	var out bytes.Buffer
	if err := tearhost.ServeOn(strings.NewReader(in.String()), &out, counterDef()); err != nil {
		t.Fatalf("chunked ServeOn: %v", err)
	}
	replies := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(replies) != 3 {
		t.Fatalf("chunked replies %d: %v", len(replies), replies)
	}
	var last map[string]any
	if err := json.Unmarshal([]byte(replies[1]), &last); err != nil {
		t.Fatalf("act reply parse: %v %s", err, replies[1][:min(len(replies[1]), 200)])
	}
	if last["ok"] != true || last["id"].(float64) != 5 {
		t.Fatalf("chunked act reply: %v", last)
	}
	bigReplyDef := tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "big", Hosts: []string{"app"}},
		NewState: func() any { return &counterState{} },
		Open:     func(tearhost.Ctx) (any, error) { return &counterApp{}, nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"s": big})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Exact(map[string]any{"op": "Add", "n": 1}, 1)}, nil
		},
		Act:   func(*tearhost.World, tearhost.Raw) (tearhost.Raw, error) { return tearhost.Raw(`{"ok":true}`), nil },
		Check: func(*tearhost.World) error { return nil },
	}
	lines := serveLines(t, []tearhost.TestDef{bigReplyDef},
		`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"1767225600000000000","nodes":["app"],"urls":{},"dataDir":"/tmp/x","bug":null,"restart":false}`,
		`{"v":4,"id":2,"op":"settle","node":"app","nowNs":"1767225600000000000"}`,
		`{"v":4,"id":3,"op":"close"}`,
	)
	if !strings.Contains(lines[1], `"chunk"`) {
		t.Fatalf("large settle must chunk outbound: %.120s", lines[1])
	}
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestGenBuilders(t *testing.T) {
	cases := []struct {
		name string
		raw  tearhost.Raw
		want string
	}{
		{"const", tearhost.GConst("Add"), `{"kind":"const","value":"Add"}`},
		{"bool", tearhost.GBool(), `{"kind":"bool"}`},
		{"int", tearhost.GInt(1, 3), `{"kind":"int","min":1,"max":3}`},
		{"string", tearhost.GAlphanumeric(), `{"kind":"string","charset":"alphanumeric"}`},
		{"element", tearhost.GElement("a", 1), `{"kind":"element","values":["a",1]}`},
		{"oneOf", tearhost.GOneOf(tearhost.GBool(), tearhost.GConst(1)), `{"kind":"oneOf","of":[{"kind":"bool"},{"kind":"const","value":1}]}`},
		{"option", tearhost.GOption(tearhost.GBool()), `{"kind":"option","of":{"kind":"bool"}}`},
		{"array", tearhost.GArray(tearhost.GBool(), nil, nil), `{"kind":"array","of":{"kind":"bool"}}`},
		{"object int key", tearhost.GObject(tearhost.GenField{Name: "0", Gen: tearhost.GConst(true)}), `{"kind":"object","fields":{"0":{"kind":"const","value":true}},"order":["0"]}`},
		{"object plain", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("Add")}), `{"kind":"object","fields":{"op":{"kind":"const","value":"Add"}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if string(tc.raw) != tc.want {
				t.Fatalf("got %s want %s", tc.raw, tc.want)
			}
		})
	}
}
