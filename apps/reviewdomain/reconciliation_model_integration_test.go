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
	t             *testing.T
	ctx           context.Context
	pool          *pgxpool.Pool
	house         string
	user          string
	source        string
	txA           string
	txB           string
	propA         string
	propB         string
	evA           string
	evB           string
	focusProposal string
	focusEvidence string
	carried       string
	carriedRow    string
	mergeID       string
	stamp         int64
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

func (f *rFixture) insertProposal(tx, key, status string, withEvidence bool) (string, string) {
	f.t.Helper()
	var event string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, f.house, fmt.Sprintf("proposal-%d-%s", f.stamp, key), []byte(fmt.Sprintf("proposal-%d-%s", f.stamp, key))).Scan(&event))
	var id string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status) VALUES($1,$2,$3,'INCOME',10000,'IDR',now(),0.9,$4) RETURNING id`, f.house, event, key, status).Scan(&id))
	if !withEvidence {
		return id, ""
	}
	var evidence string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text)) RETURNING id`, tx, event, id).Scan(&evidence))
	return id, evidence
}

func (f *rFixture) materialise(w rWorld) {
	f.t.Helper()
	if w.a != '-' {
		f.txA = f.insertTx(w.a)
	}
	if w.b != '-' {
		f.txB = f.insertTx(w.b)
	}
	focus, other := f.pair(w)
	status := map[byte]string{'p': "PENDING", 'R': "NEEDS_REVIEW", 'C': "ACCEPTED", 'X': "REJECTED", 'M': "MERGED"}
	if w.prop != '-' {
		withEvidence := focus != "" && w.ev == 'A'
		proposal, evidence := f.insertProposal(focus, "primary", status[w.prop], withEvidence)
		if focus == f.txB {
			f.propB, f.evB = proposal, evidence
			f.focusProposal = proposal
			f.focusEvidence = evidence
		} else {
			f.propA, f.evA = proposal, evidence
			if focus == "" {
				f.focusProposal = proposal
			} else {
				f.focusProposal, f.focusEvidence = proposal, evidence
			}
		}
	}
	if other != "" {
		otherStatus := map[byte]string{'R': "NEEDS_REVIEW", 'C': "ACCEPTED", 'V': "MERGED"}[w.statusOf(other, f)]
		proposal, evidence := f.insertProposal(other, "secondary", otherStatus, true)
		if other == f.txA {
			f.propA, f.evA = proposal, evidence
		} else {
			f.propB, f.evB = proposal, evidence
		}
	}
	switch {
	case w.link == 'A':
		f.linkMerge(f.txA, f.txB, w.copy)
	case w.link == 'B':
		f.linkMerge(f.txB, f.txA, w.copy)
	case w.copy == 'r' && other != "":
		f.carried = f.propOf(focus)
		sourceEvent := f.code(`SELECT source_event_id FROM transaction_evidence WHERE id=$1`, f.evidenceOf(focus))
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text,'link_status','REVERSED')) RETURNING id`, other, sourceEvent, f.carried).Scan(&f.carriedRow))
	}
}

func (w rWorld) statusOf(tx string, f *rFixture) byte {
	if tx == f.txA {
		return w.a
	}
	return w.b
}

func (f *rFixture) propOf(tx string) string {
	if tx == f.txA {
		return f.propA
	}
	return f.propB
}

func (f *rFixture) evidenceOf(tx string) string {
	if tx == f.txA {
		return f.evA
	}
	return f.evB
}

func (f *rFixture) pair(w rWorld) (string, string) {
	switch {
	case w.link == 'A':
		return f.txB, f.txA
	case w.link == 'B':
		return f.txA, f.txB
	case w.a == 'R':
		return f.txA, f.txB
	case w.b == 'R':
		return f.txB, f.txA
	case w.a != '-':
		return f.txA, f.txB
	case w.b != '-':
		return f.txB, f.txA
	default:
		return "", ""
	}
}

func (f *rFixture) linkMerge(source, target string, copyChar byte) {
	f.t.Helper()
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4) RETURNING id`, f.house, source, target, f.user).Scan(&f.mergeID))
	f.carried = f.propOf(source)
	if copyChar == 'C' {
		_, err := f.pool.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='ACCEPTED',updated_at=now() WHERE id=$1`, f.carried)
		f.must(err)
	}
	sourceEvent := f.code(`SELECT source_event_id FROM transaction_evidence WHERE id=$1`, f.evidenceOf(source))
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('proposal_id',$3::text)) RETURNING id`, target, sourceEvent, f.carried).Scan(&f.carriedRow))
	_, err := f.pool.Exec(f.ctx, `INSERT INTO reconciliation_merge_evidence(merge_id,original_evidence_id,copied_evidence_id) VALUES($1,$2,$3)`, f.mergeID, f.evidenceOf(source), f.carriedRow)
	f.must(err)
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
	if f.focusProposal != "" {
		prop = map[string]byte{"PENDING": 'p', "NEEDS_REVIEW": 'R', "ACCEPTED": 'C', "REJECTED": 'X', "MERGED": 'M'}[f.code(`SELECT proposal_status FROM transaction_proposal WHERE id=$1`, f.focusProposal)]
	}
	ev := byte('-')
	if f.focusEvidence != "" {
		ev = map[string]byte{"ACTIVE": 'A', "REVERSED": 'r'}[f.code(`SELECT COALESCE(metadata_json->>'link_status','ACTIVE') FROM transaction_evidence WHERE id=$1`, f.focusEvidence)]
	}
	link := byte('-')
	if f.mergeID != "" {
		if source := f.code(`SELECT source_transaction_id FROM reconciliation_merge WHERE id=$1 AND status='ACTIVE'`, f.mergeID); source != "" {
			link = map[string]byte{f.txA: 'A', f.txB: 'B'}[source]
		}
	}
	cp := byte('-')
	if f.carriedRow != "" {
		if f.code(`SELECT COALESCE(metadata_json->>'link_status','ACTIVE') FROM transaction_evidence WHERE id=$1`, f.carriedRow) == "REVERSED" {
			cp = 'r'
		} else {
			cp = map[string]byte{"MERGED": 'M', "ACCEPTED": 'C'}[f.code(`SELECT proposal_status FROM transaction_proposal WHERE id=$1`, f.carried)]
		}
	}
	return string([]byte{prop, ev, f.txStatus(f.txA), f.txStatus(f.txB), link, cp})
}

func reviewishCode(code byte) bool {
	return code == 'R' || code == 'p'
}

func (f *rFixture) applies(name string) bool {
	w := parseRWorld(f.t, f.snapshot())
	switch name {
	case "confirmA":
		return w.a == 'R' && reviewishCode(w.prop) && w.ev == 'A'
	case "confirmB":
		return w.b == 'R' && reviewishCode(w.prop) && w.ev == 'A'
	case "rejectA":
		return w.a == 'R' && reviewishCode(w.prop) && w.ev == 'A' && w.link != 'B'
	case "rejectB":
		return w.b == 'R' && reviewishCode(w.prop) && w.ev == 'A' && w.link != 'A'
	case "accept":
		return w.prop == 'R' && w.a == '-' && w.b == '-' && w.link == '-' && w.copy == '-'
	case "rejectProposal":
		return w.prop == 'R' && w.a == '-' && w.b == '-' && w.link == '-'
	case "reopen":
		return w.prop == 'X' && w.a == '-' && w.b == '-' && w.link == '-'
	case "mergeA":
		return reviewishCode(w.prop) && w.a == 'R' && (w.b == 'C' || w.b == 'R') && w.link == '-' && w.ev == 'A'
	case "mergeB":
		return reviewishCode(w.prop) && w.b == 'R' && (w.a == 'C' || w.a == 'R') && w.link == '-' && w.ev == 'A'
	case "unmergeA":
		return w.link == 'A' && w.a == 'V' && w.ev == 'A' && (w.copy == 'M' || w.copy == 'C')
	case "unmergeB":
		return w.link == 'B' && w.b == 'V' && w.ev == 'A' && (w.copy == 'M' || w.copy == 'C')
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
			var evidence string
			if err := tx.QueryRow(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'PAYSLIP_IMAGE',jsonb_build_object('proposal_id',$3::text)) RETURNING id`, id, f.source, f.focusProposal).Scan(&evidence); err != nil {
				return err
			}
			f.evA = evidence
			_, err := tx.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='ACCEPTED',updated_at=now() WHERE id=$1`, f.focusProposal)
			return err
		})
		f.focusEvidence = f.evA
	case "rejectProposal":
		f.inTx(func(tx pgx.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE transaction_proposal SET proposal_status='REJECTED',updated_at=now() WHERE id=$1 AND proposal_status='NEEDS_REVIEW'`, f.focusProposal)
			return err
		})
	case "reopen":
		var item string
		f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,proposal_id,review_type,status,resolved_at,resolution_action,decision) VALUES($1,$2,'PAYSLIP_CONFIRMATION','RESOLVED',now(),'REJECT_REVIEW','{"version":1,"reasonCode":"PAYSLIP_CONFIRMATION","allowedActions":["CONFIRM_REVIEW"]}'::jsonb) RETURNING id`, f.house, f.focusProposal).Scan(&item))
		f.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.house, ActorUserID: f.user, ReviewItemID: item})
			return err
		})
	case "mergeA":
		f.priorMatch(f.txA, f.txB)
		f.inTx(func(tx pgx.Tx) error {
			r, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txA, TargetTransactionID: f.txB})
			f.mergeID = r.MergeID
			return err
		})
		f.carried = f.propA
		f.carriedRow = f.code(`SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1`, f.mergeID)
		f.focusProposal, f.focusEvidence = f.propB, f.evB
	case "mergeB":
		f.priorMatch(f.txB, f.txA)
		f.inTx(func(tx pgx.Tx) error {
			r, err := MergeDuplicateReview(f.ctx, tx, DuplicateCommand{HouseholdID: f.house, ActorUserID: f.user, TransactionID: f.txB, TargetTransactionID: f.txA})
			f.mergeID = r.MergeID
			return err
		})
		f.carried = f.propB
		f.carriedRow = f.code(`SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1`, f.mergeID)
		f.focusProposal, f.focusEvidence = f.propA, f.evA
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
		f.focusProposal, f.focusEvidence = f.propOf(source), f.evidenceOf(source)
	case "reprocess":
	}
}

func (f *rFixture) priorMatch(source, target string) {
	f.t.Helper()
	if target == "" || f.txStatus(target) != 'R' {
		return
	}
	var item string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',jsonb_build_object('version',1,'reasonCode','POSSIBLE_DUPLICATE','allowedActions',jsonb_build_array('MERGE_EXISTING','CONFIRM_REVIEW','IGNORE'),'knownFacts',jsonb_build_object('prior_match_transaction_ids',jsonb_build_array($3::text)))) RETURNING id`, f.house, source, target).Scan(&item))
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

func eventName(row string) string {
	name := strings.TrimPrefix(row, "noop_")
	switch name {
	case "mergeNrA":
		return "mergeA"
	case "confirmNrTarget":
		return "confirmB"
	case "rejectNrTarget":
		return "rejectB"
	case "unmergeFlipped":
		return "unmergeA"
	}
	return name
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
			world := parseRWorld(t, pre)
			f.materialise(world)
			f.apply(eventName(name))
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
			world := parseRWorld(t, pre)
			f.materialise(world)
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
