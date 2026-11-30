package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type crossMachineFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	stamp     int64
}

type crossMachineRow struct {
	source, transaction, item, request string
}

func newCrossMachineFixture(t *testing.T) *crossMachineFixture {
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
	f := &crossMachineFixture{t: t, ctx: ctx, pool: pool}
	f.stamp = testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend cross machine %d", f.stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-cross-%d@example.test", f.stamp)).Scan(&f.user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.must(err)
	return f
}

func (f *crossMachineFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *crossMachineFixture) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.pool.Exec(f.ctx, sql, args...)
	f.must(err)
}

func (f *crossMachineFixture) seed(transactionStatus string, withSource bool) crossMachineRow {
	f.t.Helper()
	row := crossMachineRow{}
	if withSource {
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.household, fmt.Sprintf("cross-%d", f.stamp), []byte(fmt.Sprintf("cross-payload-%d", f.stamp))).Scan(&row.source))
	}
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'INCOME',$2,10000,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.household, transactionStatus).Scan(&row.transaction))
	if withSource {
		f.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_REVIEW_REPLY')`, row.transaction, row.source)
	}
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, row.transaction).Scan(&row.item))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, row.item, f.household, row.transaction, 9000000000+f.stamp%1000000).Scan(&row.request))
	f.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, row.request)
	return row
}

func (f *crossMachineFixture) snapshot(row crossMachineRow) string {
	f.t.Helper()
	code := func(sql string, args ...any) string {
		var value string
		f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&value))
		return value
	}
	tx := map[string]string{"NEEDS_REVIEW": "R", "CONFIRMED": "C", "VOIDED": "V"}[code(`SELECT status FROM transaction WHERE id=$1`, row.transaction)]
	item := map[string]string{"PENDING_SEND": "L", "OPEN": "L", "RESOLVED": "r", "CANCELLED": "x", "EXPIRED": "e"}[code(`SELECT status FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC, id DESC LIMIT 1`, row.transaction)]
	req := map[string]string{"PENDING_SEND": "L", "OPEN": "L", "RESOLVED": "r", "CANCELLED": "x", "EXPIRED": "e"}[code(`SELECT status FROM review_request WHERE transaction_id=$1 ORDER BY created_at DESC, id DESC LIMIT 1`, row.transaction)]
	var convRaw string
	f.must(f.pool.QueryRow(f.ctx, `SELECT c.state FROM review_conversation c JOIN review_request r ON r.id=c.review_request_id WHERE r.transaction_id=$1 ORDER BY c.created_at DESC, c.id DESC LIMIT 1`, row.transaction).Scan(&convRaw))
	conv := "-"
	switch convRaw {
	case "AWAITING_MERCHANT_DECISION":
		conv = "m"
	case "RESOLVED":
		conv = "r"
	default:
		conv = "a"
	}
	src := "-"
	if row.source != "" {
		src = map[string]string{"RECEIVED": "R", "PROCESSED": "D", "NEEDS_REVIEW": "V", "FAILED": "F", "IGNORED": "I"}[code(`SELECT processing_status FROM source_event WHERE id=$1`, row.source)]
	}
	merge := code(`SELECT CASE WHEN EXISTS(SELECT 1 FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE') THEN 's' WHEN EXISTS(SELECT 1 FROM reconciliation_merge WHERE household_id=$1 AND target_transaction_id=$2 AND status='ACTIVE') THEN 't' ELSE '-' END`, f.household, row.transaction)
	var salRaw string
	f.must(f.pool.QueryRow(f.ctx, `SELECT COALESCE((SELECT status FROM salary_event WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1),'NONE')`, row.transaction).Scan(&salRaw))
	sal := map[string]string{"NONE": "-", "CONFIRMED": "c", "VOIDED": "v"}[salRaw]
	card := "-"
	var delivery string
	if err := f.pool.QueryRow(f.ctx, `SELECT delivery_status FROM review_request_recipient WHERE review_request_id=$1 ORDER BY created_at DESC LIMIT 1`, row.request).Scan(&delivery); err == nil {
		card = map[string]string{"QUEUED": "q", "PENDING": "l", "SENT": "l"}[delivery]
	}
	return tx + item + req + conv + src + merge + sal + card
}

func readCrossMachineSequences(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "verify", "bend", "cross_machine", "sequences.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			t.Fatalf("malformed sequence line %q", line)
		}
		want[fields[0]] = fields[1]
	}
	return want
}

func TestCrossMachineBendSequencesMatchSQL(t *testing.T) {
	t.Parallel()
	want := readCrossMachineSequences(t)
	for _, name := range []string{"confirm", "reject", "merge", "fail", "refresh"} {
		t.Run(name, func(t *testing.T) {
			f := newCrossMachineFixture(t)
			sourceStatus := "NEEDS_REVIEW"
			row := f.seed(sourceStatus, true)
			if name == "merge" {
				var target string
				f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',10000,'IDR',now(),now()) RETURNING id`, f.household).Scan(&target))
				tx, err := f.pool.Begin(f.ctx)
				f.must(err)
				_, err = MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: row.transaction, TargetTransactionID: target, Action: "MERGE_REVIEW"})
				if err != nil {
					tx.Rollback(f.ctx)
					t.Fatal(err)
				}
				f.must(tx.Commit(f.ctx))
			} else if name != "fail" && name != "refresh" {
				tx, err := f.pool.Begin(f.ctx)
				f.must(err)
				switch name {
				case "confirm":
					_, err = ConfirmTransactionReview(f.ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: row.transaction, Action: "CONFIRM_REVIEW", ResolveReview: true})
				case "reject":
					err = RejectTransactionReview(f.ctx, tx, RejectCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: row.transaction, Action: "REJECT_REVIEW"})
				}
				if err != nil {
					tx.Rollback(f.ctx)
					t.Fatal(err)
				}
				f.must(tx.Commit(f.ctx))
			}
			if name == "fail" {
				f.exec(`UPDATE source_event SET processing_status='FAILED' WHERE id=$1`, row.source)
			}
			if name == "refresh" {
				tx, err := f.pool.Begin(f.ctx)
				f.must(err)
				if err := RefreshSourceLifecycle(f.ctx, tx, f.household, row.source); err != nil {
					tx.Rollback(f.ctx)
					t.Fatal(err)
				}
				f.must(tx.Commit(f.ctx))
			}
			if got := f.snapshot(row); got != want[name] {
				t.Fatalf("%s: sql=%q bend=%q", name, got, want[name])
			}
		})
	}
}
