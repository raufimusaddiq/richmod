package tearhost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

type Raw = json.RawMessage

type TestInfo struct {
	ID           string
	Description  string
	MaxSteps     int
	Bug          string
	Services     []string
	Hosts        []string
	Concurrency  int
	AllowPending bool
	Processes    int
}

type Choice struct {
	Weight int
	Action Raw
	Name   string
	Gen    Raw
}

func Exact(action any, weight int) Choice {
	return Choice{Weight: weight, Action: mustRaw(action)}
}

func Generated(name string, gen Raw, weight int) Choice {
	return Choice{Weight: weight, Name: name, Gen: gen}
}

type GenField struct {
	Name string
	Gen  Raw
}

type GenWeighted struct {
	Weight int
	Gen    Raw
}

func mustRaw(v any) Raw {
	if r, ok := v.(Raw); ok {
		return r
	}
	b, err := json.Marshal(v)
	if err != nil {
		return Raw("null")
	}
	return b
}

func objMap(pairs ...any) Raw {
	var sb strings.Builder
	sb.WriteByte('{')
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			sb.WriteByte(',')
		}
		k, _ := pairs[i].(string)
		kb, _ := json.Marshal(k)
		sb.Write(kb)
		sb.WriteByte(':')
		switch v := pairs[i+1].(type) {
		case Raw:
			sb.Write(v)
		case string:
			vb, _ := json.Marshal(v)
			sb.Write(vb)
		default:
			vb, _ := json.Marshal(v)
			sb.Write(vb)
		}
	}
	sb.WriteByte('}')
	return Raw(sb.String())
}

func GConst(v any) Raw {
	return objMap("kind", "const", "value", mustRaw(v))
}

func GBool() Raw {
	return Raw(`{"kind":"bool"}`)
}

func GInt(min, max int64) Raw {
	return objMap("kind", "int", "min", min, "max", max)
}

func GStringWith(charset string, minLen, maxLen *int) Raw {
	pairs := []any{"kind", "string", "charset", charset}
	if minLen != nil {
		pairs = append(pairs, "minLen", *minLen)
	}
	if maxLen != nil {
		pairs = append(pairs, "maxLen", *maxLen)
	}
	return objMap(pairs...)
}

func GString(charset string) Raw { return GStringWith(charset, nil, nil) }

func GAlphanumeric() Raw { return GString("alphanumeric") }

func GASCII() Raw { return GString("ascii") }

func GASCIIPrintable() Raw { return GString("ascii_printable") }

func GUnicode() Raw { return GString("unicode") }

func GElement(values ...any) Raw {
	raws := make([]Raw, len(values))
	for i, v := range values {
		raws[i] = mustRaw(v)
	}
	return objMap("kind", "element", "values", raws)
}

func GOneOf(gs ...Raw) Raw {
	return objMap("kind", "oneOf", "of", gs)
}

func GFrequency(of ...GenWeighted) Raw {
	items := make([]any, len(of))
	for i, w := range of {
		items[i] = struct {
			Weight int `json:"weight"`
			Gen    Raw `json:"gen"`
		}{w.Weight, w.Gen}
	}
	return objMap("kind", "frequency", "of", items)
}

func GOption(g Raw) Raw {
	return objMap("kind", "option", "of", g)
}

func GArray(g Raw, minLen, maxLen *int) Raw {
	pairs := []any{"kind", "array", "of", g}
	if minLen != nil {
		pairs = append(pairs, "minLen", *minLen)
	}
	if maxLen != nil {
		pairs = append(pairs, "maxLen", *maxLen)
	}
	return objMap(pairs...)
}

func GTuple(gs ...Raw) Raw {
	return objMap("kind", "tuple", "of", gs)
}

func isIntKey(k string) bool {
	if k == "0" {
		return true
	}
	if len(k) == 0 || k[0] < '1' || k[0] > '9' {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < '0' || k[i] > '9' {
			return false
		}
	}
	return true
}

func GObject(fields ...GenField) Raw {
	intKey := false
	for _, f := range fields {
		if isIntKey(f.Name) {
			intKey = true
		}
	}
	var fb strings.Builder
	fb.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			fb.WriteByte(',')
		}
		kb, _ := json.Marshal(f.Name)
		fb.Write(kb)
		fb.WriteByte(':')
		fb.Write(f.Gen)
	}
	fb.WriteByte('}')
	pairs := []any{"kind", "object", "fields", Raw(fb.String())}
	if intKey {
		order := make([]string, len(fields))
		for i, f := range fields {
			order[i] = f.Name
		}
		pairs = append(pairs, "order", order)
	}
	return objMap(pairs...)
}

type Ctx struct {
	Seed      uint64
	Bug       *string
	NowNs     uint64
	Test      string
	Services  map[string]string
	DataDir   string
	SharedDir string
	RecordDir string
	HasShared bool
	HasRecord bool
}

type Sent struct {
	ID     string
	Host   string
	Step   int
	Action Raw
}

type OpenCall struct {
	ID         string
	Service    string
	Method     string
	Path       string
	Headers    map[string][]string
	HeaderOne  map[string]string
	Body       Raw
	Started    bool
	RawHeaders map[string]Raw
}

type Event struct {
	Name string
	Data Raw
}

type Failure struct {
	Name     string
	Message  string
	Expected Raw
	Observed Raw
	Pattern  Raw
	KnownBug bool
	Issue    string
}

func (f *Failure) Error() string {
	if f.Name != "" && f.Message != "" {
		return f.Name + ": " + f.Message
	}
	if f.Name != "" {
		return f.Name
	}
	return f.Message
}

func Assert(name, message string) *Failure {
	return &Failure{Name: name, Message: message}
}

func Mismatch(name string, expected, observed any) *Failure {
	e := mustRaw(expected)
	o := mustRaw(observed)
	return &Failure{Name: name, Message: fmt.Sprintf("%s != %s", string(o), string(e)), Expected: e, Observed: o}
}

func KnownBug(name string) *Failure {
	return &Failure{Name: name, Message: "known bug: " + name, KnownBug: true}
}

func (f *Failure) WithIssue(issue string) *Failure {
	if issue != "" {
		f.Issue = issue
	}
	return f
}

func ExpectEqual(name string, observed, expected any) error {
	ob := mustRaw(observed)
	eb := mustRaw(expected)
	if !jsonEqual(ob, eb) {
		return Mismatch(name, eb, ob)
	}
	return nil
}

func jsonEqual(a, b Raw) bool {
	var av, bv any
	if json.Unmarshal(a, &av) != nil {
		return bytes.Equal(a, b)
	}
	if json.Unmarshal(b, &bv) != nil {
		return bytes.Equal(a, b)
	}
	return deepEqual(av, bv)
}

func deepEqual(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(ab, bb)
}

type World struct {
	State    any
	Step     int
	Ctx      Ctx
	App      any
	Snapshot Raw
	Calls    []OpenCall
	Events   []Event
	Services map[string]string
	mu       sync.Mutex
	sents    []Sent
	sentN    int
}

func (w *World) Send(host string, action any) Sent {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sentN++
	s := Sent{ID: fmt.Sprintf("%s#%d", host, w.sentN), Host: host, Step: w.Step, Action: mustRaw(action)}
	w.sents = append(w.sents, s)
	return s
}

func (w *World) sentCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.sents)
}

func (w *World) sentsSince(n int) []Sent {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n >= len(w.sents) {
		return nil
	}
	out := make([]Sent, len(w.sents)-n)
	copy(out, w.sents[n:])
	return out
}

func (w *World) synthSent(host string, action Raw, step int) Sent {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sentN++
	s := Sent{ID: fmt.Sprintf("%s#%d", host, w.sentN), Host: host, Step: step, Action: action}
	w.sents = append(w.sents, s)
	return s
}

type TestDef struct {
	Info     TestInfo
	Open     func(Ctx) (any, error)
	Close    func(any) error
	NewState func() any
	Choices  func(*World) ([]Choice, error)
	Act      func(*World, Raw) (Raw, error)
	Round    func(*World, []Raw) ([]Raw, error)
	Observe  func(any, Ctx) Raw
	Reply    func(*World, Sent, Raw) error
	Check    func(*World) error
}

func infoHosts(info TestInfo) []string {
	if len(info.Hosts) > 0 {
		return info.Hosts
	}
	return []string{"app"}
}

func validateTests(tests []TestDef) error {
	if len(tests) == 0 {
		return fmt.Errorf("serve needs at least one test")
	}
	seen := map[string]bool{}
	for i, t := range tests {
		if t.Info.ID == "" {
			return fmt.Errorf("test %d has an empty id", i)
		}
		if seen[t.Info.ID] {
			return fmt.Errorf("test id %q is given twice", t.Info.ID)
		}
		seen[t.Info.ID] = true
		if t.Info.MaxSteps == 1 {
		}
		if t.Info.MaxSteps < 0 {
			return fmt.Errorf("test %q: maxSteps must be at least 1", t.Info.ID)
		}
		if t.Info.Bug == "" && false {
		}
		if t.Info.Concurrency == 1 {
			return fmt.Errorf("test %q: concurrency must be at least 2 when set", t.Info.ID)
		}
		hosts := infoHosts(t.Info)
		if len(hosts) == 0 {
			return fmt.Errorf("test %q: hosts must not be empty", t.Info.ID)
		}
		hseen := map[string]bool{}
		for _, h := range hosts {
			if h == "" {
				return fmt.Errorf("test %q: a host name must not be empty", t.Info.ID)
			}
			if hseen[h] {
				return fmt.Errorf("test %q: a host name is given twice", t.Info.ID)
			}
			hseen[h] = true
		}
	}
	return nil
}

func testInfoJSON(t TestDef) Raw {
	hosts := infoHosts(t.Info)
	m := map[string]any{}
	m["id"] = t.Info.ID
	m["hosts"] = hosts
	if t.Info.Description != "" {
		m["description"] = t.Info.Description
	}
	if t.Info.MaxSteps > 0 {
		m["maxSteps"] = t.Info.MaxSteps
	}
	if t.Info.Bug != "" {
		m["bug"] = t.Info.Bug
	}
	if len(t.Info.Services) > 0 {
		m["services"] = t.Info.Services
	}
	if t.Info.Concurrency >= 2 {
		m["concurrency"] = t.Info.Concurrency
	}
	if t.Info.AllowPending {
		m["allowPending"] = true
	}
	if t.Info.Processes > 0 {
		m["processes"] = t.Info.Processes
	}
	b, err := json.Marshal(m)
	if err != nil {
		return Raw(`{}`)
	}
	return b
}

func choiceJSON(c Choice) (Raw, error) {
	if c.Weight < 0 {
		return nil, fmt.Errorf("a choice's weight must be at least 1")
	}
	if c.Weight == 0 {
	}
	hasAction := len(c.Action) > 0
	hasGen := len(c.Gen) > 0
	if hasAction && (c.Name != "" || hasGen) {
		return nil, fmt.Errorf("a generated choice has 'name' and 'gen', not 'action'")
	}
	if !hasAction && !hasGen {
		return nil, fmt.Errorf("a choice has an 'action' or a 'name' and 'gen'")
	}
	var sb strings.Builder
	sb.WriteByte('{')
	first := true
	writeField := func(k string, v Raw) {
		if !first {
			sb.WriteByte(',')
		}
		first = false
		kb, _ := json.Marshal(k)
		sb.Write(kb)
		sb.WriteByte(':')
		sb.Write(v)
	}
	if c.Weight > 0 {
		writeField("weight", Raw(fmt.Sprintf("%d", c.Weight)))
	}
	if hasAction {
		if err := validateRaw(c.Action); err != nil {
			return nil, err
		}
		writeField("action", c.Action)
	} else {
		if c.Name == "" {
			return nil, fmt.Errorf("a generated choice's 'name' must not be empty")
		}
		if err := validateRaw(c.Gen); err != nil {
			return nil, err
		}
		var gv any
		if json.Unmarshal(c.Gen, &gv) != nil {
			return nil, fmt.Errorf("choices result: choice's 'gen' must be an object")
		}
		if _, ok := gv.(map[string]any); !ok {
			return nil, fmt.Errorf("choices result: choice's 'gen' must be an object")
		}
		nb, _ := json.Marshal(c.Name)
		writeField("name", nb)
		writeField("gen", c.Gen)
	}
	sb.WriteByte('}')
	return Raw(sb.String()), nil
}

func actionTag(a Raw) string {
	if len(a) == 0 {
		return ""
	}
	var v any
	if json.Unmarshal(a, &v) != nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		for _, k := range []string{"kind", "op", "type"} {
			if s, ok := t[k].(string); ok && s != "" {
				return s
			}
		}
		if len(t) == 1 {
			for k := range t {
				return k
			}
		}
	}
	return ""
}
