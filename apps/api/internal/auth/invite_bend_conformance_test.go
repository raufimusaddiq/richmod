package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type inviteBendFixture struct {
	t          *testing.T
	ctx        context.Context
	pool       *pgxpool.Pool
	household  string
	owner      string
	stamp      int64
	rowCounter int
}

func newInviteBendFixture(t *testing.T) *inviteBendFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &inviteBendFixture{t: t, ctx: ctx, pool: pool, stamp: testsupport.UniqueStamp()}
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend pending identity %d", f.stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-invite-owner-%d@example.test", f.stamp)).Scan(&f.owner))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.owner)
	f.must(err)
	return f
}

func (f *inviteBendFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, sql, args...)
	f.must(err)
}

func (f *inviteBendFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *inviteBendFixture) status(member string) string {
	f.t.Helper()
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM dashboard_account_invite WHERE user_id=$1`, member).Scan(&status))
	return status
}

func (f *inviteBendFixture) sessions(member string) int {
	f.t.Helper()
	var count int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL`, member).Scan(&count))
	return count
}

func invitationRows(t *testing.T) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "pending_identity", "fixture.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]string
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "invite" {
			rows = append(rows, fields)
		}
	}
	if len(rows) != 16 {
		t.Fatalf("invite fixture has %d rows, want 16", len(rows))
	}
	return rows
}

type inviteExpectation struct {
	consumeStatus, revokeStatus, expireStatus, deactivateStatus, reactivateStatus string
	consumeLinked, memberActive                                                          bool
}

func parseInviteRow(t *testing.T, fields []string) (status string, expired, memberActive bool, want inviteExpectation) {
	t.Helper()
	if len(fields) != 11 {
		t.Fatalf("malformed invite fixture row %q", strings.Join(fields, " "))
	}
	status = fields[1]
	expired = fields[2] == "true"
	memberActive = fields[3] == "true"
	for _, field := range fields[4:] {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "consume":
			want.consumeStatus = value
		case "link":
			want.consumeLinked = value == "true"
		case "revoke":
			want.revokeStatus = value
		case "expire":
			want.expireStatus = value
		case "deactivate":
			want.deactivateStatus = value
		case "deactivatedMember":
			want.memberActive = value == "true"
		case "reactivate":
			want.reactivateStatus = value
		default:
			t.Fatalf("unknown invite fixture field %q", field)
		}
	}
	return status, expired, memberActive, want
}

func TestInviteLifecycleMatchesBendModel(t *testing.T) {
	t.Parallel()
	f := newInviteBendFixture(t)
	service := NewService(f.pool)
	for _, fields := range invitationRows(t) {
		status, expired, memberActive, want := parseInviteRow(t, fields)
		label := fmt.Sprintf("%s expired=%t member=%t", status, expired, memberActive)
		t.Run(label, func(t *testing.T) {
			member, token, err := f.seed2(memberActive, status, expired)
			f.must(err)
			_, _, _, err = service.AcceptDashboardInvite(f.ctx, token, "a-long-enough-password")
			consumed := err == nil
			if consumed != want.consumeLinked {
				t.Fatalf("consume accepted=%t want %t (err %v)", consumed, want.consumeLinked, err)
			}
			if got := f.status(member); got != want.consumeStatus {
				t.Fatalf("after consume status=%s want %s", got, want.consumeStatus)
			}
			if (f.sessions(member) > 0) != want.consumeLinked {
				t.Fatalf("after consume session mismatch")
			}

			member, _, err = f.seed2(memberActive, status, expired)
			f.must(err)
			f.exec(`UPDATE dashboard_account_invite SET status='REVOKED',revoked_at=now() WHERE user_id=$1 AND status='PENDING'`, member)
			if got := f.status(member); got != want.revokeStatus {
				t.Fatalf("after revoke status=%s want %s", got, want.revokeStatus)
			}

			member, _, err = f.seed2(memberActive, status, expired)
			f.must(err)
			f.exec(`UPDATE dashboard_account_invite SET expires_at=now()-interval '1 minute' WHERE user_id=$1`, member)
			f.exec(`UPDATE dashboard_account_invite SET status='EXPIRED' WHERE user_id=$1 AND status='PENDING' AND expires_at<=now()`, member)
			if got := f.status(member); got != want.expireStatus {
				t.Fatalf("after expiry status=%s want %s", got, want.expireStatus)
			}

			member, _, err = f.seed2(memberActive, status, expired)
			f.must(err)
			f.exec(`UPDATE household_member SET active=false,deactivated_at=now() WHERE household_id=$1 AND user_id=$2`, f.household, member)
			f.exec(`UPDATE dashboard_account_invite SET status='REVOKED',revoked_at=now() WHERE household_id=$1 AND user_id=$2 AND status='PENDING'`, f.household, member)
			if got := f.status(member); got != want.deactivateStatus {
				t.Fatalf("after deactivate status=%s want %s", got, want.deactivateStatus)
			}
			var active bool
			if err := f.pool.QueryRow(f.ctx, `SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2`, f.household, member).Scan(&active); err != nil {
				t.Fatal(err)
			}
			if active != want.memberActive {
				t.Fatalf("after deactivate member active=%t want %t", active, want.memberActive)
			}

			member, _, err = f.seed2(memberActive, status, expired)
			f.must(err)
			f.exec(`UPDATE household_member SET active=true,deactivated_at=NULL WHERE household_id=$1 AND user_id=$2`, f.household, member)
			if got := f.status(member); got != want.reactivateStatus {
				t.Fatalf("after reactivate status=%s want %s", got, want.reactivateStatus)
			}
		})
	}
}

func TestDashboardInviteAcceptWaitsForConcurrentDeactivation(t *testing.T) {
	t.Parallel()
	f := newInviteBendFixture(t)
	member, token, err := f.seed2(true, "PENDING", false)
	f.must(err)
	ctx := context.Background()
	holder, err := f.pool.Acquire(ctx)
	f.must(err)
	defer holder.Release()
	_, err = holder.Exec(ctx, `BEGIN`)
	f.must(err)
	_, err = holder.Exec(ctx, `UPDATE household_member SET active=false,deactivated_at=now() WHERE household_id=$1 AND user_id=$2`, f.household, member)
	f.must(err)
	accepted := make(chan error, 1)
	go func() {
		_, _, _, acceptErr := NewService(f.pool).AcceptDashboardInvite(ctx, token, "a-long-enough-password")
		accepted <- acceptErr
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		f.must(f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query ILIKE '%dashboard_account_invite%' AND pid<>pg_backend_pid()`).Scan(&waiting))
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("accept did not wait on the household_member row")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, err = holder.Exec(ctx, `COMMIT`)
	f.must(err)
	if acceptErr := <-accepted; !errors.Is(acceptErr, ErrInvalidCredentials) {
		t.Fatalf("accept after deactivation err=%v want %v", acceptErr, ErrInvalidCredentials)
	}
	if got := f.status(member); got != "PENDING" {
		t.Fatalf("invite status=%s want PENDING", got)
	}
	if got := f.sessions(member); got != 0 {
		t.Fatalf("deactivated member got %d session(s)", got)
	}
}

func (f *inviteBendFixture) seed2(memberActive bool, status string, expired bool) (string, string, error) {
	f.t.Helper()
	f.rowCounter++
	var member string
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("bend-invite-%d-%d@example.test", f.stamp, f.rowCounter)).Scan(&member); err != nil {
		return "", "", err
	}
	token := fmt.Sprintf("bend-invite-token-%d-%d", f.stamp, f.rowCounter)
	active := memberActive
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO household_member(household_id,user_id,role,active,deactivated_at) VALUES($1,$2,'MEMBER',$3,CASE WHEN $3 THEN NULL ELSE now() END)`, f.household, member, active); err != nil {
		return "", "", err
	}
	digest := sha256.Sum256([]byte(token))
	expiry := "now()+interval '1 hour'"
	if expired {
		expiry = "now()-interval '1 minute'"
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO dashboard_account_invite(household_id,user_id,token_hash,status,expires_at,created_by_user_id) VALUES($1,$2,$3,$4,`+expiry+`,$5)`, f.household, member, digest[:], status, f.owner); err != nil {
		return "", "", err
	}
	return member, token, nil
}
