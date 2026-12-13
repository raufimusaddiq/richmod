package tearhost_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

const openLine = `{"v":4,"id":1,"op":"open","seed":"1","nowNs":"0","nodes":["app"],"urls":{},"dataDir":"/tmp","bug":null,"restart":false}`

type echoApp struct {
	bulk string
}

func echoDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "echo", Description: "echoes the last act and observes a sized payload", Hosts: []string{"app"}, Concurrency: 2},
		Open: func(tearhost.Ctx) (any, error) { return &echoApp{}, nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			size := 256
			if app.(*echoApp).bulk == "large" {
				size = (1 << 20) + 500
			}
			b, _ := json.Marshal(map[string]any{"s": strings.Repeat("y", size)})
			return b
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a struct {
				Bulk string `json:"bulk"`
			}
			_ = json.Unmarshal(raw, &a)
			if a.Bulk == "large" {
				w.App.(*echoApp).bulk = "large"
			}
			return raw, nil
		},
	}
}

func ptrInt(n int) *int { return &n }

func frameCodecDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "frame-codec", Description: "generated frames round-trip through the codec; malformed frames and streams are rejected", MaxSteps: 10, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("frame", tearhost.GObject(
					tearhost.GenField{Name: "text", Gen: tearhost.GStringWith("alphanumeric", ptrInt(0), ptrInt(4000))},
					tearhost.GenField{Name: "n", Gen: tearhost.GInt(1, 3)},
					tearhost.GenField{Name: "flag", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "pick", Gen: tearhost.GElement("a", "b")},
					tearhost.GenField{Name: "alt", Gen: tearhost.GOneOf(tearhost.GBool(), tearhost.GConst(1))},
					tearhost.GenField{Name: "opt", Gen: tearhost.GOption(tearhost.GBool())},
					tearhost.GenField{Name: "arr", Gen: tearhost.GArray(tearhost.GBool(), ptrInt(0), ptrInt(2))},
					tearhost.GenField{Name: "obj", Gen: tearhost.GObject(tearhost.GenField{Name: "inner", Gen: tearhost.GConst("x")})},
					tearhost.GenField{Name: "parts", Gen: tearhost.GInt(1, 4)},
					tearhost.GenField{Name: "probe", Gen: tearhost.GElement("", "dup-seq", "truncated", "changed-total", "empty-chunk", "unknown-field", "missing-calls", "dup-key", "neg-zero", "proto-key", "unknown-op", "unnamed-open", "before-open", "reply-failure", "panic", "round-order")},
					tearhost.GenField{Name: "bulk", Gen: tearhost.GElement("small", "large")},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a struct {
				Parts int    `json:"parts"`
				Probe string `json:"probe"`
				Bulk  string `json:"bulk"`
			}
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			switch a.Probe {
			case "":
				return cleanProbe(raw, a.Parts, a.Bulk)
			case "dup-seq", "truncated", "changed-total", "empty-chunk":
				return chunkDefectProbe(raw, a.Probe, a.Parts)
			case "unknown-field", "missing-calls", "dup-key", "neg-zero", "proto-key", "unknown-op":
				return frameDefectProbe(a.Probe)
			case "unnamed-open":
				return unnamedOpenProbe()
			case "before-open":
				return beforeOpenProbe()
			case "reply-failure":
				return replyFailureProbe()
			case "panic":
				return panicProbe()
			case "round-order":
				return roundOrderProbe()
			}
			return nil, tearhost.Mismatch("unknown-probe", a.Probe, a.Probe)
		},
	}
}

func actFrame(raw tearhost.Raw) []byte {
	frame, _ := json.Marshal(map[string]any{
		"v": 4, "id": 2, "op": "act", "node": "app", "nowNs": "0",
		"action": raw, "schedules": map[string]any{},
	})
	return frame
}

func chunkEnvelopes(frame []byte, parts int, streamID string) []string {
	each := (len(frame) + parts - 1) / parts
	total := (len(frame) + each - 1) / each
	var out []string
	for i := 0; i*each < len(frame); i++ {
		start := i * each
		end := start + each
		if end > len(frame) {
			end = len(frame)
		}
		data := base64.StdEncoding.EncodeToString(frame[start:end])
		out = append(out, fmt.Sprintf(`{"v":4,"chunk":{"id":%q,"seq":%d,"total":%d,"data":%q}}`, streamID, i, total, data))
	}
	return out
}

func serveNested(defs []tearhost.TestDef, lines ...string) (string, error) {
	in := strings.Join(lines, "\n") + "\n"
	var out bytes.Buffer
	if err := tearhost.ServeOn(strings.NewReader(in), &out, defs...); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

func cleanProbe(raw tearhost.Raw, parts int, bulk string) (tearhost.Raw, error) {
	frame := actFrame(raw)
	lines := []string{openLine}
	if parts <= 1 {
		lines = append(lines, string(frame))
	} else {
		for _, env := range chunkEnvelopes(frame, parts, "7") {
			lines = append(lines, env)
		}
	}
	lines = append(lines,
		`{"v":4,"id":3,"op":"settle","node":"app","nowNs":"0"}`,
		`{"v":4,"id":4,"op":"close"}`,
	)
	out, err := serveNested([]tearhost.TestDef{echoDef()}, lines...)
	if err != nil {
		return nil, tearhost.Mismatch("frame-roundtrip", string(raw), "nested session error: "+err.Error())
	}
	reply, ok := replyWithID(out, 2)
	if !ok {
		return nil, tearhost.Assert("frame-roundtrip", "no reply for the act frame in "+out)
	}
	var parsed struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(reply), &parsed); err != nil {
		return nil, tearhost.Assert("frame-roundtrip", "act reply is not JSON: "+err.Error())
	}
	if err := tearhost.ExpectEqual("frame-roundtrip", string(parsed.Result), string(raw)); err != nil {
		return nil, err
	}
	chunked := strings.Contains(out, `"chunk"`)
	if chunked != (bulk == "large") {
		return nil, tearhost.Assert("outbound-chunking", fmt.Sprintf("bulk %q chunked=%v", bulk, chunked))
	}
	return parsed.Result, nil
}

func chunkDefectProbe(raw tearhost.Raw, probe string, parts int) (tearhost.Raw, error) {
	if parts < 2 {
		parts = 2
	}
	envs := chunkEnvelopes(actFrame(raw), parts, "7")
	var want string
	switch probe {
	case "dup-seq":
		envs = append([]string{envs[0]}, envs...)
		want = "duplicate seq"
	case "truncated":
		envs = envs[:len(envs)-1]
		want = "truncated chunked frame at EOF"
	case "changed-total":
		envs[1] = strings.Replace(envs[1], fmt.Sprintf(`"total":%d`, len(envs)), fmt.Sprintf(`"total":%d`, len(envs)+1), 1)
		want = "changed total"
	case "empty-chunk":
		envs[0] = fmt.Sprintf(`{"v":4,"chunk":{"id":"7","seq":0,"total":%d,"data":""}}`, len(envs))
		want = "empty payload in multi-chunk frame"
	}
	_, err := serveNested([]tearhost.TestDef{echoDef()}, append([]string{openLine}, envs...)...)
	if err == nil {
		return nil, tearhost.Assert("malformed-rejected", probe+": nested session accepted the frame")
	}
	if !strings.Contains(err.Error(), want) {
		return nil, tearhost.Assert("malformed-rejected", fmt.Sprintf("%s: error %q want %q", probe, err.Error(), want))
	}
	return tearhost.Raw("null"), nil
}

func frameDefectProbe(probe string) (tearhost.Raw, error) {
	var line, want string
	switch probe {
	case "unknown-field":
		line = `{"v":4,"id":1,"op":"describe","extra":1}`
		want = "unknown field 'extra'"
	case "missing-calls":
		line = `{"v":4,"id":2,"op":"choices","nowNs":"0"}`
		want = "missing field 'calls'"
	case "dup-key":
		line = `{"v":4,"id":1,"id":2,"op":"describe"}`
		want = "duplicate JSON object key"
	case "neg-zero":
		line = `{"v":4,"id":1,"op":"open","seed":"1","nowNs":"0","nodes":["app"],"urls":{},"dataDir":"/tmp","bug":null,"restart":false,"x":-0}`
		want = "negative zero"
	case "proto-key":
		line = `{"v":4,"id":2,"op":"act","node":"app","nowNs":"0","action":{"__proto__":1},"schedules":{}}`
		want = "__proto__"
	case "unknown-op":
		line = `{"v":4,"id":1,"op":"bogus"}`
		want = "unknown op"
	}
	_, err := serveNested([]tearhost.TestDef{echoDef()}, line)
	if err == nil {
		return nil, tearhost.Assert("malformed-rejected", probe+": accepted the frame")
	}
	if !strings.Contains(err.Error(), want) {
		return nil, tearhost.Assert("malformed-rejected", fmt.Sprintf("%s: error %q want %q", probe, err.Error(), want))
	}
	return tearhost.Raw("null"), nil
}

func unnamedOpenProbe() (tearhost.Raw, error) {
	out, err := serveNested([]tearhost.TestDef{counterDef(), echoDef()}, openLine, `{"v":4,"id":2,"op":"close"}`)
	if err != nil {
		return nil, tearhost.Assert("open-must-name-one", err.Error())
	}
	if !strings.Contains(out, "open must name one with 'test'") {
		return nil, tearhost.Assert("open-must-name-one", out)
	}
	return tearhost.Raw("null"), nil
}

func beforeOpenProbe() (tearhost.Raw, error) {
	out, err := serveNested([]tearhost.TestDef{echoDef()},
		`{"v":4,"id":1,"op":"check","nowNs":"0","calls":[]}`,
		`{"v":4,"id":2,"op":"close"}`,
	)
	if err != nil {
		return nil, tearhost.Assert("not-open-before-open", err.Error())
	}
	if !strings.Contains(out, `"kind":"not-open"`) {
		return nil, tearhost.Assert("not-open-before-open", out)
	}
	return tearhost.Raw("null"), nil
}

func replyFailureProbe() (tearhost.Raw, error) {
	out, err := serveNested([]tearhost.TestDef{counterDef()},
		`{"v":4,"id":1,"op":"open","seed":"1","nowNs":"0","nodes":["app"],"urls":{},"dataDir":"/tmp","bug":"double-inc","restart":false}`,
		`{"v":4,"id":2,"op":"act","node":"app","nowNs":"0","action":{"op":"Add","n":2},"schedules":{}}`,
		`{"v":4,"id":3,"op":"reply","node":"app","nowNs":"0","calls":[]}`,
		`{"v":4,"id":4,"op":"close"}`,
	)
	if err != nil {
		return nil, tearhost.Assert("reply-failure-encoded", err.Error())
	}
	for _, want := range []string{`"kind":"assert"`, `"expected":2`, `"observed":4`, "reply to app/Add (sent in step 1):"} {
		if !strings.Contains(out, want) {
			return nil, tearhost.Assert("reply-failure-encoded", fmt.Sprintf("missing %s in %s", want, out))
		}
	}
	return tearhost.Raw("null"), nil
}

func panicProbe() (tearhost.Raw, error) {
	panicky := tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "panicky", Hosts: []string{"app"}},
		Open: func(tearhost.Ctx) (any, error) { return &echoApp{}, nil },
		Act:  func(*tearhost.World, tearhost.Raw) (tearhost.Raw, error) { panic("boom-act") },
	}
	out, err := serveNested([]tearhost.TestDef{panicky},
		openLine,
		`{"v":4,"id":2,"op":"act","node":"app","nowNs":"0","action":{"op":"Add","n":1},"schedules":{}}`,
		`{"v":4,"id":4,"op":"close"}`,
	)
	if err != nil {
		return nil, tearhost.Assert("panic-becomes-defect", err.Error())
	}
	if !strings.Contains(out, `"kind":"defect"`) || !strings.Contains(out, "boom-act") {
		return nil, tearhost.Assert("panic-becomes-defect", out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, `"ok":true`) {
		return nil, tearhost.Assert("host-survives-panic", last)
	}
	return tearhost.Raw("null"), nil
}

func roundOrderProbe() (tearhost.Raw, error) {
	out, err := serveNested([]tearhost.TestDef{echoDef()},
		openLine,
		`{"v":4,"id":2,"op":"act","node":"app","nowNs":"0","action":{"op":"Add","n":1},"schedules":{"runtime":{"replay":[],"calls":2}}}`,
		`{"v":4,"id":3,"op":"act","node":"app","nowNs":"0","action":{"op":"Add","n":2},"schedules":{}}`,
		`{"v":4,"id":4,"op":"close"}`,
	)
	if err != nil {
		return nil, tearhost.Assert("round-reply-order", err.Error())
	}
	ids := replyIDs(out)
	if len(ids) < 3 || ids[1] != 2 || ids[2] != 3 {
		return nil, tearhost.Assert("round-reply-order", fmt.Sprintf("%v", ids))
	}
	return tearhost.Raw("null"), nil
}

func replyWithID(out string, id int) (string, bool) {
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		var f struct {
			ID int `json:"id"`
		}
		if json.Unmarshal([]byte(line), &f) == nil && f.ID == id {
			return line, true
		}
	}
	return "", false
}

func replyIDs(out string) []int {
	var ids []int
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		var f struct {
			ID int `json:"id"`
		}
		if json.Unmarshal([]byte(line), &f) == nil && f.ID != 0 {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

func init() { RegisterTear(frameCodecDef()) }
