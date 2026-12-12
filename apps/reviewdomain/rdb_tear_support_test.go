package reviewdomain

import (
	"encoding/json"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdbCase struct {
	name string
	run  func(t *testing.T, app *rdaApp)
}

type rdbCaseAction struct {
	Op   string `json:"op"`
	Case string `json:"case"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

func rdbCaseDef(id string, cases []rdbCase, chunk int) tearhost.TestDef {
	if chunk < 1 {
		chunk = 1
	}
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Open:  rdaOpen,
		Close: rdaClose,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+len(cases)/chunk+1)

			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c.name}, 1))
			}
			for from := 0; from < len(cases); from += chunk {
				to := min(from+chunk, len(cases))
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "from": from, "to": to}, 300))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a rdbCaseAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*rdaApp)
			one := func(i int) error {
				return rdaRun(func(t *testing.T) { cases[i].run(t, app) })
			}
			if a.Op == "chunk" {
				for i := a.From; i < a.To; i++ {
					if err := one(i); err != nil {
						return nil, err
					}
				}
			} else {
				for i, c := range cases {
					if c.name == a.Case {
						if err := one(i); err != nil {
							return nil, err
						}
						break
					}
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}
