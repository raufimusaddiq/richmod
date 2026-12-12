package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func tg8OpenSweepApp() (app any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = tg8Fail(r)
		}
	}()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		return nil, tg8Fail("TEST_DATABASE_URL is not configured")
	}
	return tg5MakeAgent("tg8-sweep"), nil
}

func tg8Fail(v any) error {
	if err, ok := v.(error); ok {
		return err
	}
	return fmt.Errorf("tg8: %v", v)
}

func tg8SweepDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "tg8-sweep-bounded", MaxSteps: 1, Hosts: []string{"app"}},
		Open:  func(tearhost.Ctx) (any, error) { return tg8OpenSweepApp() },
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "zero"}, 1),
				tearhost.Exact(map[string]any{"op": "cancel"}, 1),
				tearhost.Exact(map[string]any{"op": "all"}, 8),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			f := w.App.(agentIntegrationFixture)
			run := func(op string) error {
				p := NewProcessor(f.pool, nil)
				if op == "zero" {
					expired, released, err := p.SweepReviewProjections(context.Background(), 0)
					if err != nil || expired != 0 || released != 0 {
						return tg8Fail(fmt.Sprintf("a zero sweep did work: expired=%d released=%d err=%v", expired, released, err))
					}
					ids, err := p.collectIDs(context.Background(), `SELECT id::text FROM household WHERE id=$1`, f.householdID)
					if err != nil || len(ids) != 1 || ids[0] != f.householdID {
						return tg8Fail(fmt.Sprintf("collectIDs = %v, %v", ids, err))
					}
					return nil
				}
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				expired, released, err := p.SweepReviewProjections(ctx, 1000)
				if err == nil || expired != 0 || released != 0 {
					return tg8Fail(fmt.Sprintf("a cancelled sweep did work: expired=%d released=%d err=%v", expired, released, err))
				}
				return nil
			}
			if in.Op == "all" {
				if err := run("zero"); err != nil {
					return nil, err
				}
				if err := run("cancel"); err != nil {
					return nil, err
				}
			} else if err := run(in.Op); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func init() {
	RegisterTear(tg8SweepDef())
}
