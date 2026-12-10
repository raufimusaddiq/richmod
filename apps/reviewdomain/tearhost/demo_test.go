package tearhost_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type counterApp struct {
	total int64
	bug   string
}

type counterState struct {
	Promised int64 `json:"promised"`
}

type addAction struct {
	Op string `json:"op"`
	N  int64  `json:"n"`
}

type concApp struct {
	total int64
	bug   string
	mu    chan struct{}
}

func counterDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "counter",
			Description: "a counter, served by this host process",
			MaxSteps:    12,
			Bug:         "double-inc",
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &counterState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			bug := ""
			if ctx.Bug != nil {
				bug = *ctx.Bug
			}
			return &counterApp{bug: bug}, nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*counterApp)
			b, _ := json.Marshal(map[string]any{"total": a.total})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "Add", "n": 1}, 3),
				tearhost.Exact(map[string]any{"op": "Add", "n": 2}, 1),
				tearhost.Generated("addn", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("Add")},
					tearhost.GenField{Name: "n", Gen: tearhost.GInt(1, 3)},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a addAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*counterApp)
			st := w.State.(*counterState)
			if a.Op == "Add" {
				st.Promised += a.N
				app.total += a.N
				if app.bug == "double-inc" {
					app.total += a.N
				}
				w.Send("app", raw)
			}
			b, _ := json.Marshal(map[string]any{"total": app.total})
			return b, nil
		},
		Reply: func(w *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			st := w.State.(*counterState)
			var got struct {
				Total int64 `json:"total"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			return tearhost.ExpectEqual("reply", got.Total, st.Promised)
		},
		Check: func(w *tearhost.World) error {
			st := w.State.(*counterState)
			app := w.App.(*counterApp)
			return tearhost.ExpectEqual("total", app.total, st.Promised)
		},
	}
}

func concDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "conc-counter",
			Description: "counter over concurrent rounds",
			MaxSteps:    6,
			Bug:         "race-inc",
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &counterState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			bug := ""
			if ctx.Bug != nil {
				bug = *ctx.Bug
			}
			return &concApp{bug: bug, mu: make(chan struct{}, 1)}, nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*concApp)
			b, _ := json.Marshal(map[string]any{"total": a.total})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "Add", "n": 1}, 3),
				tearhost.Generated("addn", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("Add")},
					tearhost.GenField{Name: "n", Gen: tearhost.GInt(1, 2)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a addAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*concApp)
			st := w.State.(*counterState)
			st.Promised += a.N
			app.mu <- struct{}{}
			app.total += a.N
			<-app.mu
			if app.bug == "race-inc" {
				app.total++
			}
			w.Send("app", raw)
			b, _ := json.Marshal(map[string]any{"total": app.total})
			return b, nil
		},
		Round: func(w *tearhost.World, actions []tearhost.Raw) ([]tearhost.Raw, error) {
			app := w.App.(*concApp)
			st := w.State.(*counterState)
			results := make([]tearhost.Raw, len(actions))
			done := make(chan struct{}, len(actions))
			for i, raw := range actions {
				go func(idx int, raw tearhost.Raw) {
					var a addAction
					_ = json.Unmarshal(raw, &a)
					app.mu <- struct{}{}
					app.total += a.N
					<-app.mu
					if app.bug == "race-inc" {
						app.total++
					}
					b, _ := json.Marshal(map[string]any{"total": app.total})
					results[idx] = b
					done <- struct{}{}
				}(i, raw)
			}
			for range actions {
				<-done
			}
			for _, raw := range actions {
				var a addAction
				_ = json.Unmarshal(raw, &a)
				st.Promised += a.N
				w.Send("app", raw)
			}
			_ = st
			return results, nil
		},
		Check: func(w *tearhost.World) error {
			st := w.State.(*counterState)
			app := w.App.(*concApp)
			return tearhost.ExpectEqual("total", app.total, st.Promised)
		},
	}
}

func TestTearHost(t *testing.T) {
	if os.Getenv("TEAR_CHANNEL_FDS") == "" && os.Getenv("TEAR_SOCKET") == "" && os.Getenv("TEAR_CHANNEL_ADDR") == "" {
		t.Skip("run under tear")
	}
	if err := tearhost.Serve(counterDef(), concDef()); err != nil {
		t.Fatal(err)
	}
}
