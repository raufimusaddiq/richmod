package review

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rvState struct {
	name     string
	failed   bool
	skipped  bool
	message  string
	cleanups []func()
}

type rvT struct{ st *rvState }

func rvNew(name string) rvT { return rvT{st: &rvState{name: name}} }

func (t rvT) Helper() {}

func (t rvT) Name() string { return t.st.name }

func (t rvT) Parallel() {}

func (t rvT) Failed() bool { return t.st.failed }

func (t rvT) Fail() { t.st.failed = true }

func (t rvT) Log(args ...any) {}

func (t rvT) Logf(format string, args ...any) {}

func (t rvT) Error(args ...any) {
	t.st.failed = true
	t.st.message = fmt.Sprint(args...)
}

func (t rvT) Errorf(format string, args ...any) {
	t.st.failed = true
	t.st.message = fmt.Sprintf(format, args...)
}

func (t rvT) Fatal(args ...any) {
	t.st.failed = true
	t.st.message = fmt.Sprint(args...)
	panic(rvFail{t.st.message})
}

func (t rvT) Fatalf(format string, args ...any) {
	t.st.failed = true
	t.st.message = fmt.Sprintf(format, args...)
	panic(rvFail{t.st.message})
}

func (t rvT) Skip(args ...any) {
	t.st.skipped = true
	panic(rvSkip{})
}

func (t rvT) Skipf(format string, args ...any) {
	t.st.skipped = true
	panic(rvSkip{})
}

func (t rvT) Cleanup(f func()) { t.st.cleanups = append(t.st.cleanups, f) }

func (t rvT) Run(name string, fn func(rvT)) bool {
	child := rvNew(t.st.name + "/" + name)
	ok := rvRunOne(child, fn)
	if !ok {
		t.st.failed = true
		if t.st.message == "" {
			t.st.message = child.st.message
		}
	}
	return ok
}

type rvFail struct{ message string }

func (f rvFail) Error() string { return f.message }

type rvSkip struct{}

func rvRunOne(t rvT, fn func(rvT)) (ok bool) {
	defer func() {
		for i := len(t.st.cleanups) - 1; i >= 0; i-- {
			t.st.cleanups[i]()
		}
		t.st.cleanups = nil
		if r := recover(); r != nil {
			switch v := r.(type) {
			case rvSkip:
				ok = true
			case rvFail:
				ok = false
			case error:
				t.st.failed = true
				t.st.message = v.Error()
				ok = false
			default:
				t.st.failed = true
				t.st.message = fmt.Sprint(v)
				ok = false
			}
		}
	}()
	fn(t)
	return !t.st.failed
}

type rvCase struct {
	name string
	run  func(rvT)
}

func rvCaseDef(id string, cases []rvCase, chunk int) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+len(cases)/chunk+1)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c.name}, 1))
			}
			for i := 0; i*chunk < len(cases); i++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "idx": i}, 8))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				Case string `json:"case"`
				Idx  int    `json:"idx"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			run := func(c rvCase) error {
				t := rvNew(c.name)
				if ok := rvRunOne(t, c.run); !ok {
					return fmt.Errorf("case %s: %s", c.name, strings.TrimSpace(t.st.message))
				}
				return nil
			}
			if in.Op == "chunk" {
				lo := in.Idx * chunk
				hi := min(lo+chunk, len(cases))
				for _, c := range cases[lo:hi] {
					if err := run(c); err != nil {
						return nil, err
					}
				}
				w.Send("app", raw)
				return raw, nil
			}
			for _, c := range cases {
				if c.name == in.Case {
					if err := run(c); err != nil {
						return nil, err
					}
					w.Send("app", raw)
					return raw, nil
				}
			}
			return nil, fmt.Errorf("unknown case %q", in.Case)
		},
	}
}
