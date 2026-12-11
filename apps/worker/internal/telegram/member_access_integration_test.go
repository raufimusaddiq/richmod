package telegram

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func memberAccessPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type accessFixture struct {
	household, otherHousehold, user string
	telegramID                      int64
}

func newAccessFixture(t *testing.T, pool *pgxpool.Pool) accessFixture {
	t.Helper()
	ctx := context.Background()
	stamp := testsupport.UniqueStamp()
	var f accessFixture
	for _, target := range []*string{&f.household, &f.otherHousehold} {
		if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Member access %d", stamp)).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','x') RETURNING id`, fmt.Sprintf("member-access-%d@example.test", stamp)).Scan(&f.user); err != nil {
		t.Fatal(err)
	}
	f.telegramID = stamp%8_000_000_000 + 11
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, f.household, f.user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, f.telegramID, f.household, f.user); err != nil {
		t.Fatal(err)
	}
	return f
}
