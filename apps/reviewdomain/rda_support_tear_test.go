package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdaApp struct {
	ctx  context.Context
	pool *pgxpool.Pool
}

func rdaDBURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func rdaOpen(tearhost.Ctx) (any, error) {
	cfg, err := pgxpool.ParseConfig(rdaDBURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 6
	ctx := context.Background()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &rdaApp{ctx: ctx, pool: pool}, nil
}

func rdaClose(app any) error {
	app.(*rdaApp).pool.Close()
	return nil
}

type rdaFail struct{ msg string }

func (f rdaFail) Error() string { return f.msg }

func rdaRun(fn func(t *testing.T)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case rdaFail:
				err = v
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	rdaShim(fn)
	return nil
}

func rdaShim(fn func(t *testing.T)) {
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
		panic(rdaFail{"subtest failed (see testing output)"})
	}
}
