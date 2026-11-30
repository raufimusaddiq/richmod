package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type rWorld struct {
	prop, ev, a, b, link, copy byte
}

func (w rWorld) String() string {
	return string([]byte{w.prop, w.ev, w.a, w.b, w.link, w.copy})
}

func parseRWorld(t *testing.T, raw string) rWorld {
	t.Helper()
	raw = strings.TrimSpace(raw)
	if len(raw) != 6 {
		t.Fatalf("world %q is %d chars, want 6", raw, len(raw))
	}
	return rWorld{raw[0], raw[1], raw[2], raw[3], raw[4], raw[5]}
}

type rFixture struct {
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	house    string
	user     string
	source   string
	txA      string
	txB      string
	proposal string
	primary  string
	second   string
	evidence string
	copied   string
	mergeID  string
	stamp    int64
}

func newRFixture(t *testing.T) *rFixture {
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
	f := &rFixture{t: t, ctx: ctx, pool: pool, stamp: testsupport.UniqueStamp()}
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend reconciliation %d", f.stamp)).Scan(&f.house))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-rec-%d@example.test", f.stamp)).Scan(&f.user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.house, f.user)
	f.must(err)
	f.must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, f.house, fmt.Sprintf("rec-%d", f.stamp), []byte(fmt.Sprintf("rec-%d", f.stamp))).Scan(&f.source))
	return f
}

func (f *rFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *rFixture) mustOne(err error, ignore bool) {
	f.t.Helper()
	if err != nil && !ignore {
		f.t.Fatal(err)
	}
}

func (f *rFixture) inTx(run func(pgx.Tx) error) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	f.must(run(tx))
	f.must(tx.Commit(f.ctx))
}

func (f *rFixture) insertTx(status byte) string {
	f.t.Helper()
	name := map[byte]string{'R': "NEEDS_REVIEW", 'C': "CONFIRMED", 'V': "VOIDED"}[status]
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'INCOME',$2,10000,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, f.house, name).Scan(&id))
	return id
}

func (f *rFixture) insertEvidence(tx, source, proposal, linkStatus string) string {
	f.t.Helper()
	meta := fmt.Sprintf(`{"proposal_id":%q`, proposal)
	if linkStatus != "" {
		meta += fmt.Sprintf(`,"link_status":%q`, linkStatus)
	}
	meta += "}"
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',$3::jsonb) RETURNING id`, tx, source, meta).Scan(&id))
	return id
}

func (f *rFixture) materialise(w rWorld) {
	f.t.Helper()
	if w.a != '-' {
		f.txA = f.insertTx(w.a)
	}
	if w.b != '-' {
		f.txB = f.insertTx(w.b)
	}
	if w.prop != '-' {
		status := map[byte]string{'p': "PENDING", 'R': "NEEDS_REVIEW", 'C': "ACCEPTED", 'X': "REJECTED", 'M': "MERGED"}[w.prop]
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,currency,transaction_at,confidence,proposal_status) VALUES($1,$2,'INCOME',10000,'IDR',now(),0.9,$3) RETURNING id`, f.house, f.source, status).Scan(&f.proposal))
	}
	switch {
	case w.link == 'A':
		f.primary, f.second = f.txA, f.txB
	case w.link == 'B':
		f.primary, f.second = f.txB, f.txA
	case w.b == 'R':
		f.primary, f.second = f.txB, f.txA
	case w.a == 'R':
		f.primary, f.second = f.txA, f.txB
	case w.a != '-':
		f.primary, f.second = f.txA, f.txB
	case w.b != '-':
		f.primary, f.second = f.txB, f.txA
	}
	if w.ev == 'A' && f.primary != "" {
		f.evidence = f.insertEvidence(f.primary, f.source, f.proposal, "")
	}
	if w.link != '-' {
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4) RETURNING id`, f.house, f.primary, f.second, f.user).Scan(&f.mergeID))
		f.copied = f.insertEvidence(f.second, f.source, f.proposal, "")
		_, err := f.pool.Exec(f.ctx, `INSERT INTO reconciliation_merge_evidence(merge_id,original_evidence_id,copied_evidence_id) VALUES($1,$2,$3)`, f.mergeID, f.evidence, f.copied)
		f.must(err)
	} else if w.copy == 'r' && f.second != "" {
		f.copied = f.insertEvidence(f.second, f.source, f.proposal, "REVERSED")
	}
}

func (f *rFixture) code(sql string, args ...any) string {
	f.t.Helper()
	var value string
	f.must(f.pool.QueryRow(f.ctx, sql, args...).Scan(&value))
	return value
}

func (f *rFixture) txStatus(id string) byte {
	f.t.Helper()
	if id == "" {
		return '-'
	}
	return map[string]byte{"NEEDS_REVIEW": 'R', "CONFIRMED": 'C', "VOIDED": 'V'}[f.code(`SELECT status FROM transaction WHERE id=$1`, id)]
}

func (f *rFixture) snapshot() string {
	f.t.Helper()
	prop := byte('-')
	if f.proposal != "" {
		prop = map[string]byte{"PENDING": 'p', "NEEDS_REVIEW": 'R', "ACCEPTED": 'C', "REJECTED": 'X', "MERGED": 'M'}[f.code(`SELECT proposal_status FROM transaction_proposal WHERE id=$1`, f.proposal)]
	}
	ev := byte('-')
	if f.evidence != "" {
		ev = map[string]byte{"ACTIVE": 'A', "REVERSED": 'r'}[f.code(`SELECT COALESCE(metadata_json->>'link_status','ACTIVE') FROM transaction_evidence WHERE id=$1`, f.evidence)]
	}
	link := byte('-')
	if f.mergeID != "" {
		link = map[string]byte{f.txA: 'A', f.txB: 'B'}[f.code(`SELECT source_transaction_id FROM reconciliation_merge WHERE id=$1 AND status='ACTIVE'`, f.mergeID)]
	}
	cp := byte('-')
	if f.copied != "" {
		cp = map[string]byte{"ACTIVE": 'A', "REVERSED": 'r'}[f.code(`SELECT COALESCE(metadata_json->>'link_status','ACTIVE') FROM transaction_evidence WHERE id=$1`, f.copied)]
	}
	return string([]byte{prop, ev, f.txStatus(f.txA), f.txStatus(f.txB), link, cp})
}

func (f *rFixture) activeMerge() (source, target string, ok bool) {
	f.t.Helper()
	if f.mergeID == "" {
		return "", "", false
	}
	var s, tg string
	err := f.pool.QueryRow(f.ctx, `SELECT source_transaction_id,target_transaction_id FROM reconciliation_merge WHERE id=$1 AND status='ACTIVE'`, f.mergeID).Scan(&s, &tg)
	if err != nil {
		return "", "", false
	}
	return s, tg, true
}

func (f *rFixture) applies(name string) bool {
	w := f.snapshot()
	prop, ev, a, b, link, cp := w[0], w[1], w[2], w[3], w[4], w[5]
	reviewish := prop == 'R' || prop == 'p'
	switch name {
	case "confirmA", "rejectA":
		return a == 'R' && reviewish && ev == 'A' && link == '-'
	case "confirmB", "rejectB":
		return b == 'R' && reviewish && ev == 'A' && link == '-'
	case "accept", "rejectProposal":
		return prop == 'R' && a == '-' && b == '-' && link == '-' && cp != 'A'
	case "reopen":
		return prop == 'X' && a == '-' && b == '-' && link == '-'
	case "mergeA":
		return prop == 'R' && a == 'R' && b == 'C' && link == '-' && ev == 'A' && cp != 'A'
	case "mergeB":
		return prop == 'R' && b == 'R' && a == 'C' && link == '-' && ev == 'A' && cp != 'A'
	case "unmergeA":
		return link == 'A' && a == 'V'
	case "unmergeB":
		return link == 'B' && b == 'V'
	}
	return false
}

func (f *rFixture) apply(name string) {
	f.t.Helper()
	if !f.applies(name) {
		return
	}
	switch name {
	case "confirmA":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(f.ctx, tx, ConfirmCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txA, Action: "CONFIRM_REVIEW", ResolveReview: true})
			return err
		})
	case "confirmB":
		f.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(f.ctx, tx, ConfirmCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txB, Action: "CONFIRM_REVIEW", ResolveReview: true})
			return err
		})
	case "rejectA":
		f.inTx(func(tx pgx.Tx) error {
			return RejectTransactionReview(f.ctx, tx, RejectCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txA, Action: "REJECT_REVIEW"})
		})
	case "rejectB":
		f.inTx(func(tx pgx.Tx) error {
			return RejectTransactionReview(f.ctx, tx, RejectCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txB, Action: "REJECT_REVIEW"})
		})
	case "accept":
		f.inTx(func(tx pgx.Tx) error {
			var id string
			if err := tx.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',10000,'IDR',now(),now()) RETURNING id`, f.house).Scan(&id); err != nil {
				return err
			}
			f.txA = id
			meta := fmt.Sprintf(`{"proposal_id":%q}`, f.proposal)
			if err := tx.QueryRow(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'PAYSLIP_IMAGE',$3::jsonb) RETURNING id`, id, f.source, meta).Scan(&f.evidence); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='ACCEPTED',updated_at=now() WHERE id=$1`, f.proposal)
			return err
		})
	case "rejectProposal":
		f.inTx(func(tx pgx.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='REJECTED',updated_at=now() WHERE id=$1 AND proposal_status='NEEDS_REVIEW'`, f.proposal)
			return err
		})
	case "reopen":
		var item string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,proposal_id,review_type,status,resolved_at,resolution_action,decision) VALUES($1,$2,'PAYSLIP_CONFIRMATION','RESOLVED',now(),'REJECT_REVIEW','{"version":1,"reasonCode":"PAYSLIP_CONFIRMATION","allowedActions":["CONFIRM_REVIEW"]}'::jsonb) RETURNING id`, f.house, f.proposal).Scan(&item))
		f.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.house, ActorUserID: f.user, ReviewItemID: item})
			return err
		})
	case "mergeA":
		f.inTx(func(tx pgx.Tx) error {
			r, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txA, TargetTransactionID: f.txB})
			f.mergeID = r.MergeID
			return err
		})
		f.copied = f.code(`SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1`, f.mergeID)
	case "mergeB":
		f.inTx(func(tx pgx.Tx) error {
			r, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txB, TargetTransactionID: f.txA})
			f.mergeID = r.MergeID
			return err
		})
		f.copied = f.code(`SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1`, f.mergeID)
	case "unmergeA", "unmergeB":
		source, _, _ := f.activeMerge()
		f.inTx(func(tx pgx.Tx) error {
			if _, err := tx.Exec(f.ctx, `UPDATE reconciliation_merge SET status='REVERSED',reversed_at=now() WHERE id=$1 AND household_id=$2 AND status='ACTIVE'`, f.mergeID, f.house); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE transaction_evidence SET metadata_json=metadata_json||jsonb_build_object('link_status','REVERSED') WHERE id IN (SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1)`, f.mergeID); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL,voided_at=NULL,updated_at=now() WHERE id=$1 AND household_id=$2 AND status='VOIDED'`, source, f.house); err != nil {
				return err
			}
			if err := ReopenTransactionReview(f.ctx, tx, f.house, source); err != nil {
				return err
			}
			if _, err := tx.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='NEEDS_REVIEW',metadata_json=metadata_json-'merged_into',updated_at=now() WHERE proposal_status=$3 AND household_id=$2 AND id IN (SELECT NULLIF(metadata_json->>'proposal_id','')::uuid FROM transaction_evidence WHERE transaction_id=$1 AND metadata_json ? 'proposal_id' AND COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE')`, source, f.house, "MERGED"); err != nil {
				return err
			}
			_, err := tx.Exec(f.ctx, `UPDATE source_event SET processing_status='NEEDS_REVIEW' WHERE household_id=$2 AND processing_status IN ('PROCESSED','IGNORED','NEEDS_REVIEW') AND id IN (SELECT source_event_id FROM transaction_evidence WHERE transaction_id=$1)`, source, f.house)
			return err
		})
		f.mergeID = ""
	case "reprocess":
	}
}

func readRLines(t *testing.T, name string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "verify", "bend", "reconciliation", name))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	return lines
}

func TestReconciliationEventsMatchSQL(t *testing.T) {
	t.Parallel()
	for _, line := range readRLines(t, "events.txt") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("malformed event line %q", line)
		}
		name, pre, want := fields[0], fields[1], fields[2]
		if strings.HasPrefix(name, "process") {
			continue
		}
		t.Run(name, func(t *testing.T) {
			f := newRFixture(t)
			f.materialise(parseRWorld(t, pre))
			f.apply(strings.TrimPrefix(name, "noop_"))
			if got := f.snapshot(); got != want {
				t.Fatalf("%s: sql=%q bend=%q", name, got, want)
			}
		})
	}
}

func TestReconciliationSequencesMatchSQL(t *testing.T) {
	t.Parallel()
	for _, line := range readRLines(t, "sequences.txt") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			t.Fatalf("malformed sequence line %q", line)
		}
		id, pre, steps := fields[0], fields[1], fields[2:]
		t.Run(id, func(t *testing.T) {
			f := newRFixture(t)
			f.materialise(parseRWorld(t, pre))
			for _, step := range steps {
				parts := strings.SplitN(step, ">", 2)
				if len(parts) != 2 {
					t.Fatalf("malformed step %q", step)
				}
				f.apply(parts[0])
				if got := f.snapshot(); got != parts[1] {
					t.Fatalf("%s after %s: sql=%q bend=%q", id, parts[0], got, parts[1])
				}
			}
		})
	}
}

func TestReconciliationMatchingDecision(t *testing.T) {
	t.Parallel()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	now := time.Now().UTC().Truncate(time.Second)
	seed := func(hh string, at time.Time, merchant string) {
		if _, err := pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',10000,'IDR',$2,$3,now())`, hh, at, merchant); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		seed func(string)
		want string
	}{
		{"create", func(string) {}, "create"},
		{"merge", func(hh string) { seed(hh, now, "Toko A") }, "merge"},
		{"weak", func(hh string) { seed(hh, now.Add(-30*time.Hour), "Toko A") }, "review"},
		{"ambiguous", func(hh string) { seed(hh, now, "Toko A"); seed(hh, now.Add(-30*time.Minute), "Toko A") }, "ambiguous"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			stamp := testsupport.UniqueStamp()
			var hh string
			if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend match %d", stamp)).Scan(&hh); err != nil {
				t.Fatal(err)
			}
			tc.seed(hh)
			matches, err := FindLedgerMatches(ctx, pool, LedgerMatchQuery{HouseholdID: hh, Type: "EXPENSE", AmountIDR: "10000", At: now, Merchant: "Toko A"})
			if err != nil {
				t.Fatal(err)
			}
			got := "create"
			if strong := StrongLedgerMatch(matches); strong != nil {
				got = "merge"
			} else if len(matches) > 1 {
				got = "ambiguous"
			} else if len(matches) == 1 {
				got = "review"
			}
			if got != tc.want {
				t.Fatalf("%s: decision=%q want %q (matches=%d)", tc.name, got, tc.want, len(matches))
			}
		})
	}
}
