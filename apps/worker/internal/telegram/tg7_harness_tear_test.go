package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func tg7StampNow() int64 { return testsupport.UniqueStamp() }

var tg7Pools []*pgxpool.Pool

func tg7TrackPool(pool *pgxpool.Pool) *pgxpool.Pool {
	tg7Pools = append(tg7Pools, pool)
	return pool
}

func tg7ClosePools() {
	for _, pool := range tg7Pools {
		pool.Close()
	}
	tg7Pools = nil
}

func tg7Failf(format string, args ...any) {
	panic(fmt.Errorf(format, args...))
}

func tg7Chk(err error) {
	if err != nil {
		panic(err)
	}
}

func tg7Require(ok bool, format string, args ...any) {
	if !ok {
		tg7Failf(format, args...)
	}
}

func tg7Run(fn func(t *testing.T)) {
	tt := &testing.T{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(tt)
	}()
	if r := <-done; r != nil {
		panic(r)
	}
	if tt.Failed() {
		panic(fmt.Errorf("subtest failed (see testing output)"))
	}
	if tt.Skipped() {
		panic(fmt.Errorf("subtest skipped"))
	}
}

func tg7Do(fn func(t *testing.T)) (err error) {
	defer tg7ClosePools()
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	tg7Run(fn)
	return nil
}

func tg7OpenPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		tg7Failf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	tg7Chk(err)
	return tg7TrackPool(pool)
}

func tg7Label(label string) string {
	out := make([]rune, 0, len(label))
	for _, r := range strings.ToLower(label) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			out = append(out, r)
		default:
			out = append(out, '-')
		}
	}
	return string(out)
}

func tg7Agent(t *testing.T, label string) agentIntegrationFixture {
	t.Helper()
	f := newAgentIntegrationFixture(t, tg7Label(label))
	tg7TrackPool(f.pool)
	return f
}

func tg7Term(t *testing.T) *terminalFixture {
	t.Helper()
	f := newTerminalFixture(t)
	tg7TrackPool(f.pool)
	return f
}

func tg7JSON(v any) tearhost.Raw {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func tg7ExactDef(id string, cases []string, run func(string) error, chunks int) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+chunks)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			for index := 0; index < chunks; index++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "idx": index}, 8))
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
			if in.Op == "chunk" {
				size := (len(cases) + chunks - 1) / chunks
				lo := in.Idx * size
				if lo > len(cases) {
					lo = len(cases)
				}
				hi := min(lo+size, len(cases))
				for _, c := range cases[lo:hi] {
					if err := run(c); err != nil {
						return nil, fmt.Errorf("case %s: %w", c, err)
					}
				}
				w.Send("app", raw)
				return tg7JSON(map[string]any{"op": "chunk", "idx": in.Idx}), nil
			}
			if err := run(in.Case); err != nil {
				return nil, fmt.Errorf("case %s: %w", in.Case, err)
			}
			w.Send("app", raw)
			return tg7JSON(map[string]any{"op": "case", "case": in.Case}), nil
		},
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
	}
}
