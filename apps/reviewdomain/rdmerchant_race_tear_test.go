package reviewdomain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var rmrCounter atomic.Int64

type rmrApp struct {
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	tag       string
}

type rmrAction struct {
	Kind string `json:"kind"`
}

type rmrReply struct {
	Kind   string `json:"kind"`
	Group  string `json:"group"`
	Stored string `json:"stored"`
	ID     string `json:"-"`
	Err    string `json:"err,omitempty"`
}

func init() {
	RegisterTear(rmrDef())
}

func rmrDBURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func rmrOpen(ctx tearhost.Ctx) (any, error) {
	cfg, err := pgxpool.ParseConfig(rmrDBURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 6
	cfg.MinConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "rd-merchant-race")
	a := &rmrApp{ctx: context.Background(), pool: pool, tag: trial.Prefix + " " + fmt.Sprint(rmrCounter.Add(1))}
	if err := a.warm(); err != nil {
		pool.Close()
		return nil, err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&a.household); err != nil {
		pool.Close()
		return nil, err
	}
	return a, nil
}

func (a *rmrApp) warm() error {
	conns := make([]*pgxpool.Conn, 4)
	for i := range conns {
		c, err := a.pool.Acquire(a.ctx)
		if err != nil {
			return err
		}
		conns[i] = c
	}
	for _, c := range conns {
		c.Release()
	}
	return nil
}

func rmrClose(app any) error {
	app.(*rmrApp).pool.Close()
	return nil
}

func (a *rmrApp) count(sql string, args ...any) int {
	var n int
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&n); err != nil {
		panic(err)
	}
	return n
}

func rmrWord(step int) string {
	return strings.Repeat("a", 1+step%4) + strings.Repeat("b", step%3)
}

func rmrName(a *rmrApp, kind string, step int) string {
	base := fmt.Sprintf("warung %s %s pagi", a.tag, rmrWord(step))
	switch kind {
	case "upper":
		return strings.ToUpper(base)
	case "lower":
		return strings.ToLower(base)
	case "spaced":
		return "   " + strings.Replace(base, " ", "    ", 1) + "  "
	case "long":
		return base + strings.Repeat("x", 161)
	case "unusable":
		return "1122334455"
	}
	return base
}

func rmrStored(kind, name string) string {
	if kind == "unusable" {
		return ""
	}
	stored := strings.Join(strings.Fields(name), " ")
	if runes := []rune(stored); len(runes) > 160 {
		stored = string(runes[:160])
	}
	return strings.ToLower(stored)
}

func rmrDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-merchant-race",
			Description: "concurrent merchant resolve returns one id and creates one row per normalized name",
			MaxSteps:    8,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &struct{}{} },
		Open:     rmrOpen,
		Close:    rmrClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*rmrApp)
			b, _ := json.Marshal(map[string]any{"merchants": a.count(`SELECT count(*) FROM merchant WHERE household_id=$1`, a.household)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("resolve", tearhost.GObject(
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("same", "same", "same", "upper", "lower", "spaced", "long", "unusable")},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rmrRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rmrRound,
		Check: rmrCheck,
	}
}

func rmrErrKind(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrUnusableMerchantName) {
		return "unusable"
	}
	return err.Error()
}

func rmrRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rmrApp)
	step := w.Step
	acts := make([]rmrAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]rmrReply, len(acts))
	gate := make(chan struct{})
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	ready.Add(len(acts))
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := rmrName(a, acts[i].Kind, step)
			rep := rmrReply{Kind: acts[i].Kind, Group: rmrGroup(acts[i].Kind), Stored: rmrStored(acts[i].Kind, name)}
			tx, err := a.pool.Begin(a.ctx)
			if err != nil {
				rep.Err = "begin: " + err.Error()
				replies[i] = rep
				ready.Done()
				<-gate
				return
			}
			ready.Done()
			<-gate
			id, resolveErr := ResolveOrCreateMerchant(a.ctx, tx, a.household, name)
			if resolveErr != nil {
				_ = tx.Rollback(a.ctx)
				rep.Err = rmrErrKind(resolveErr)
			} else if commitErr := tx.Commit(a.ctx); commitErr != nil {
				rep.Err = "commit: " + commitErr.Error()
			} else {
				rep.ID = id
			}
			replies[i] = rep
		}(i)
	}
	ready.Wait()
	close(gate)
	wg.Wait()
	ids := map[string][]string{}
	stored := map[string]string{}
	for _, r := range replies {
		if r.Group == "unusable" {
			if r.Err != "unusable" {
				return nil, tearhost.Assert("merchant-unusable-rejected", fmt.Sprintf("step %d kind=%s err=%q", step, r.Kind, r.Err))
			}
			if n := a.count(`SELECT count(*) FROM merchant WHERE household_id=$1 AND normalized_name=$2`, a.household, rmrName(a, "unusable", step)); n != 0 {
				return nil, tearhost.Assert("merchant-unusable-creates-nothing", fmt.Sprintf("step %d rows=%d", step, n))
			}
			continue
		}
		if r.Err != "" || r.ID == "" {
			return nil, tearhost.Assert("merchant-resolve-returns-id", fmt.Sprintf("step %d kind=%s err=%q", step, r.Kind, r.Err))
		}
		ids[r.Group] = append(ids[r.Group], r.ID)
		if prev, ok := stored[r.Group]; ok && prev != r.Stored {
			return nil, tearhost.Assert("merchant-identity-collapses", fmt.Sprintf("step %d group=%s %q != %q", step, r.Group, prev, r.Stored))
		}
		stored[r.Group] = r.Stored
	}
	for group, got := range ids {
		for _, id := range got[1:] {
			if id != got[0] {
				return nil, tearhost.Assert("merchant-same-identity-same-id", fmt.Sprintf("step %d group=%s ids=%v", step, group, got))
			}
		}
		n := a.count(`SELECT count(*) FROM merchant WHERE household_id=$1 AND lower(regexp_replace(btrim(normalized_name), '[[:space:]]+', ' ', 'g'))=$2`, a.household, stored[group])
		if n != 1 {
			return nil, tearhost.Assert("merchant-one-row-per-identity", fmt.Sprintf("step %d group=%s rows=%d", step, group, n))
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func rmrGroup(kind string) string {
	switch kind {
	case "long":
		return "long"
	case "unusable":
		return "unusable"
	}
	return "name"
}

func rmrCheck(w *tearhost.World) error {
	a := w.App.(*rmrApp)
	dup := a.count(`SELECT count(*) FROM (SELECT lower(regexp_replace(btrim(normalized_name), '[[:space:]]+', ' ', 'g')) AS k FROM merchant WHERE household_id=$1 GROUP BY 1 HAVING count(*) > 1) d`, a.household)
	if dup != 0 {
		return tearhost.Assert("merchant-no-duplicate-identity", fmt.Sprintf("duplicates=%d", dup))
	}
	blank := a.count(`SELECT count(*) FROM merchant WHERE household_id=$1 AND btrim(normalized_name)=''`, a.household)
	if blank != 0 {
		return tearhost.Assert("merchant-never-blank", fmt.Sprintf("blank=%d", blank))
	}
	return nil
}
