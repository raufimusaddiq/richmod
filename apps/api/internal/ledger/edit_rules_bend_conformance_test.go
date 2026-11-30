package ledger

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type editRulesModel struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	category  string
	categoryB string
	account   string
	accountB  string
	merchant  string
	merchantB string
}

func newEditRulesModel(t *testing.T, label string) *editRulesModel {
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
	f := &editRulesModel{t: t, ctx: ctx, pool: pool}
	stamp := testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("%s %d", label, stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", strings.ReplaceAll(label, " ", "-"), stamp)).Scan(&f.user))
	f.must(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makan','makan') RETURNING id`, f.household).Scan(&f.category))
	f.must(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Gaji','gaji') RETURNING id`, f.household).Scan(&f.categoryB))
	f.must(pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'BCA','BANK','FULL_LEDGER') RETURNING id`, f.household).Scan(&f.account))
	f.must(pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Mandiri','BANK','FULL_LEDGER') RETURNING id`, f.household).Scan(&f.accountB))
	f.must(pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Bend Mer A') RETURNING id`, f.household).Scan(&f.merchant))
	f.must(pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Bend Mer B') RETURNING id`, f.household).Scan(&f.merchantB))
	return f
}

func (f *editRulesModel) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *editRulesModel) inTx(run func(pgx.Tx) error) error {
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit(f.ctx)
}

func (f *editRulesModel) fixtureRows(prefix string) [][]string {
	f.t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "edit_rules", "fixture.txt"))
	f.must(err)
	var rows [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == prefix {
			rows = append(rows, fields[1:])
		}
	}
	return rows
}

func (f *editRulesModel) lockRow(fields []string) (string, error) {
	f.t.Helper()
	status, kind, wealth, salary, merge, evidence := fields[0], fields[1], fields[2], fields[3], fields[4], fields[5]
	var id string
	var buildErr error
	err := f.inTx(func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		var wealthID *string
		purpose := "GENERAL"
		if kind == "TRANSFER" {
			purpose = "INTERNAL_TRANSFER"
		}
		if wealth == "YES" {
			var wa string
			if err := tx.QueryRow(f.ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Bend wealth '||gen_random_uuid()::text,'ASSET','BANK','OTHER') RETURNING id`, f.household).Scan(&wa); err != nil {
				return err
			}
			wealthID = &wa
			purpose = "SAVINGS_TRANSFER"
		}
		var confirmed, voided *time.Time
		now := time.Now()
		if status == "CONFIRMED" {
			confirmed = &now
		}
		if status == "VOIDED" {
			voided = &now
		}
		dbStatus := status
		if status == "REVIEW" {
			dbStatus = "NEEDS_REVIEW"
		}
		if err := tx.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,voided_at,purpose,related_wealth_account_id) VALUES($1,$2,$3,5000,now(),$4,$5,$6,$7) RETURNING id`, f.household, kind, dbStatus, confirmed, voided, purpose, wealthID).Scan(&id); err != nil {
			buildErr = err
			return err
		}
		other, err := f.otherTransaction(tx, "EXPENSE", "CONFIRMED")
		f.must(err)
		if salary == "YES" {
			var source, salarySource string
			f.must(tx.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',now(),$2,'PROCESSED') RETURNING id`, f.household, []byte(id+"salary")).Scan(&source))
			f.must(tx.QueryRow(f.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Bend employer',$3,false) RETURNING id`, f.household, f.user, "bend employer "+id).Scan(&salarySource))
			_, err := tx.Exec(f.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date('2026-01','YYYY-MM'),current_date,10000,'IDR',$3,'CONFIRMED',$4)`, salarySource, f.household, id, source)
			f.must(err)
		}
		if merge == "YES" {
			if _, err := tx.Exec(f.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, f.household, other, id, f.user); err != nil {
				return err
			}
		}
		sourceType := "WEB_MANUAL"
		if evidence == "FOREIGN" {
			sourceType = "BANK_EMAIL"
		}
		var source string
		f.must(tx.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,$2,now(),$3,'PROCESSED') RETURNING id`, f.household, sourceType, []byte(id+evidence)).Scan(&source))
		if _, err := tx.Exec(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, source); err != nil {
			return err
		}
		return nil
	})
	if buildErr != nil {
		return "", buildErr
	}
	if err != nil {
		return "", err
	}
	var got string
	if err := f.pool.QueryRow(f.ctx, `SELECT CASE
			WHEN t.status<>'CONFIRMED' THEN 'NOT_CONFIRMED'
			WHEN t.type='TRANSFER' OR t.related_wealth_account_id IS NOT NULL THEN 'TRANSFER'
			WHEN t.type NOT IN ('INCOME','EXPENSE') THEN 'NOT_EDITABLE_TYPE'
			WHEN EXISTS(SELECT 1 FROM salary_event se WHERE se.transaction_id=t.id) THEN 'SALARY'
			WHEN EXISTS(SELECT 1 FROM reconciliation_merge rm WHERE rm.status='ACTIVE' AND (rm.source_transaction_id=t.id OR rm.target_transaction_id=t.id)) THEN 'MERGED'
			WHEN EXISTS(SELECT 1 FROM transaction_evidence te JOIN source_event s ON s.id=te.source_event_id WHERE te.transaction_id=t.id AND NOT s.source_type=ANY($3::text[])) THEN 'SOURCE_EVIDENCE'
			ELSE 'NONE' END FROM transaction t WHERE t.id=$1 AND t.household_id=$2`, id, f.household, reviewdomain.HandEnteredSourceTypes).Scan(&got); err != nil {
		return "", err
	}
	return got, nil
}

func (f *editRulesModel) otherTransaction(q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, kind, status string) (string, error) {
	var id string
	err := q.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,voided_at,purpose) VALUES($1,$2,$3,5000,now(),CASE WHEN $3='CONFIRMED' THEN now() END,CASE WHEN $3='VOIDED' THEN now() END,'GENERAL') RETURNING id`, f.household, kind, status).Scan(&id)
	return id, err
}

func TestEditRulesLockMatchesBendModel(t *testing.T) {
	t.Parallel()
	f := newEditRulesModel(t, "bend edit lock")
	rows := f.fixtureRows("LOCK")
	if len(rows) != 240 {
		t.Fatalf("fixture has %d lock rows, want 240", len(rows))
	}
	unreachable := 0
	for _, row := range rows {
		got, err := f.lockRow(row)
		if err != nil {
			if row[2] == "YES" && row[1] != "TRANSFER" && strings.Contains(err.Error(), "check constraint") {
				unreachable++
				continue
			}
			t.Fatalf("%v: %v", row, err)
		}
		if got != row[6] {
			t.Errorf("%v: lock is %s, Bend model says %s", row, got, row[6])
		}
	}
	if unreachable != 96 {
		t.Fatalf("wealth on a non-transfer transaction was refused %d times, expected all 96 such rows", unreachable)
	}
}

func (f *editRulesModel) dateRow(fields []string, now time.Time) {
	t := f.t
	t.Helper()
	ago := fields[0]
	domain := fields[2]
	var target time.Time
	today := time.Date(now.In(clock.HouseholdLocation()).Year(), now.In(clock.HouseholdLocation()).Month(), now.In(clock.HouseholdLocation()).Day(), 0, 0, 0, 0, clock.HouseholdLocation())
	offsets := map[string]int{"0": 0, "1": -1, "2": -2, "399": -399, "400": -400, "401": -401}
	if fields[1] == "YES" {
		target = today.AddDate(0, 0, 1)
	} else {
		target = today.AddDate(0, 0, offsets[ago])
	}
	if fields[3] != fields[2] || fields[4] != fields[2] || fields[5] != fields[2] {
		t.Fatalf("%s: writers disagree with the domain: %v", ago, fields)
	}
	var id, before string
	f.must(f.inTx(func(tx pgx.Tx) error {
		var source string
		f.must(tx.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',5000,$2,'Awal',now()) RETURNING id`, f.household, today.AddDate(0, 0, -10).Add(14*time.Hour+35*time.Minute)).Scan(&id))
		f.must(tx.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'WEB_MANUAL',now(),$2,'PROCESSED') RETURNING id`, f.household, []byte(id)).Scan(&source))
		if _, err := tx.Exec(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, source); err != nil {
			return err
		}
		return nil
	}))
	f.must(f.pool.QueryRow(f.ctx, `SELECT to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD HH24:MI') FROM transaction WHERE id=$1`, id).Scan(&before))
	auditsBefore := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, id)
	err := f.inTx(func(tx pgx.Tx) error {
		return reviewdomain.CorrectConfirmedTransaction(f.ctx, tx, reviewdomain.CorrectionCommand{
			HouseholdID: f.household, ActorUserID: f.user, ActorType: "USER", TransactionID: id,
			TransactionAt: &target, HandEnteredOnly: true, Now: now,
		})
	})
	accepted := err == nil
	if want := domain == "accept"; accepted != want {
		t.Fatalf("%v: accepted=%v err=%v, Bend model says %s", fields, accepted, err, domain)
	}
	var after string
	f.must(f.pool.QueryRow(f.ctx, `SELECT to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD HH24:MI') FROM transaction WHERE id=$1`, id).Scan(&after))
	auditsAfter := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, id)
	if accepted {
		if after != target.In(clock.HouseholdLocation()).Format("2006-01-02 15:04") || auditsAfter != auditsBefore+1 {
			t.Fatalf("%v: transaction_at=%s audits=%d, want %s and one audit", fields, after, auditsAfter-auditsBefore, target.In(clock.HouseholdLocation()).Format("2006-01-02 15:04"))
		}
		return
	}
	if after != before || auditsAfter != auditsBefore {
		t.Fatalf("%v: refused edit changed transaction_at=%s audits=%d", fields, after, auditsAfter-auditsBefore)
	}
	if fields[1] == "NO" && ago == "401" && !strings.Contains(err.Error(), "too old") {
		t.Fatalf("401 days: %v", err)
	}
}

func TestEditRulesDateWindowMatchesBendModel(t *testing.T) {
	t.Parallel()
	f := newEditRulesModel(t, "bend edit date")
	now := time.Date(2025, 11, 30, 17, 30, 0, 0, time.UTC)
	if now.In(clock.HouseholdLocation()).Format("2006-01-02") != "2025-12-01" || now.Format("2006-01-02") != "2025-11-30" {
		t.Fatalf("fixture instant must straddle the Jakarta midnight boundary, got %s / %s", now.Format("2006-01-02"), now.In(clock.HouseholdLocation()).Format("2006-01-02"))
	}
	rows := f.fixtureRows("DATE")
	if len(rows) != 12 {
		t.Fatalf("fixture has %d date rows, want 12", len(rows))
	}
	for _, row := range rows {
		f.dateRow(row, now)
	}
}

const editRulesTokenFormat = `YYYY-MM-DD"T"HH24:MI:SS.US"Z"`

func (f *editRulesModel) editRow(name, want string) {
	t := f.t
	t.Helper()
	parts := strings.Split(name, "-")
	event, gate := parts[0], parts[1]
	changed := parts[2] == "CHANGED"
	status, kind := "CONFIRMED", "EXPENSE"
	sourceType := "WEB_MANUAL"
	purpose := "GENERAL"
	var category, account, merchant any = f.category, f.account, f.merchant
	if gate == "LOCKED" {
		sourceType = "BANK_EMAIL"
	}
	if gate == "TRANSFER" {
		kind = "TRANSFER"
		purpose = "INTERNAL_TRANSFER"
		category = nil
	}
	if gate == "REVIEW" {
		status = "NEEDS_REVIEW"
	}
	if gate == "VOIDED" {
		status = "VOIDED"
	}
	var id, token string
	f.must(f.inTx(func(tx pgx.Tx) error {
		var confirmed, voided *time.Time
		now := time.Now()
		if status == "CONFIRMED" {
			confirmed = &now
		}
		if status == "VOIDED" {
			voided = &now
		}
		var err error
		id, err = f.otherTransactionFull(tx, kind, status, purpose, confirmed, voided, category, account, merchant)
		f.must(err)
		var source string
		f.must(tx.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,$2,now(),$3,'PROCESSED') RETURNING id`, f.household, sourceType, []byte(id)).Scan(&source))
		if _, err := tx.Exec(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, source); err != nil {
			return err
		}
		return nil
	}))
	f.must(f.pool.QueryRow(f.ctx, `SELECT to_char(updated_at AT TIME ZONE 'UTC',$1) FROM transaction WHERE id=$2`, editRulesTokenFormat, id).Scan(&token))
	if gate == "STALE" {
		f.must(f.inTx(func(tx pgx.Tx) error {
			_, err := tx.Exec(f.ctx, `UPDATE transaction SET updated_at=updated_at+interval '1 minute' WHERE id=$1`, id)
			return err
		}))
	}
	body := `{}`
	switch event {
	case "AMOUNT":
		if changed {
			body = `{"amount":"9000"}`
		} else {
			body = `{"amount":"5000"}`
		}
	case "DATE":
		if changed {
			body = `{"transactionDate":"2026-11-24"}`
		} else {
			body = `{"transactionDate":"2026-11-21"}`
		}
	case "DESC":
		if changed {
			body = `{"description":"Bend B"}`
		} else {
			body = `{"description":"Bend A"}`
		}
	case "MERCHANT":
		if changed {
			body = `{"merchantName":"Bend Mer B"}`
		} else {
			body = `{"merchantName":"Bend Mer A"}`
		}
	case "CATEGORY":
		if changed {
			body = fmt.Sprintf(`{"categoryId":%q}`, f.categoryB)
		} else {
			body = fmt.Sprintf(`{"categoryId":%q}`, f.category)
		}
	case "ACCOUNT":
		if changed {
			body = fmt.Sprintf(`{"accountId":%q}`, f.accountB)
		} else {
			body = fmt.Sprintf(`{"accountId":%q}`, f.account)
		}
	default:
		f.t.Fatalf("unknown event %q", event)
	}
	snapshot := f.editSnapshot(id)
	audits := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1`, id)
	h := NewHandler(f.pool)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/transactions/"+id, strings.NewReader(body))
	req.SetPathValue("id", id)
	req.Header.Set("If-Match", token)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), auth.Principal{UserID: f.user, HouseholdID: f.household, HasHousehold: true}))
	rec := httptest.NewRecorder()
	h.EditTransaction(rec, req)
	wrote := f.editSnapshot(id) != snapshot
	wantWrote := want == "yes"
	if wrote != wantWrote {
		t.Fatalf("%s: wrote=%v status=%d body=%s, Bend model says wrote=%v", name, wrote, rec.Code, rec.Body, wantWrote)
	}
	if wrote {
		wantAudits := 1
		if got := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1`, id); got != audits+wantAudits {
			t.Fatalf("%s: audit rows +%d, want +%d", name, got-audits, wantAudits)
		}
		if event == "MERCHANT" && f.count(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='UPDATE_MERCHANT_ALIAS'`, f.household) != 1 {
			t.Fatalf("%s: merchant rename must write one UPDATE_MERCHANT_ALIAS row", name)
		}
		return
	}
	if changed {
		if rec.Code == http.StatusOK {
			t.Fatalf("%s: refused edit answered 200", name)
		}
	} else if rec.Code != http.StatusOK {
		t.Fatalf("%s: no-op answered %d: %s", name, rec.Code, rec.Body)
	}
	if got := f.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1`, id); got != audits {
		t.Fatalf("%s: no-op wrote %d audits", name, got-audits)
	}
}

func (f *editRulesModel) otherTransactionFull(tx pgx.Tx, kind, status, purpose string, confirmed, voided *time.Time, category, account, merchant any) (string, error) {
	var id string
	err := tx.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,counterparty_name,confirmed_at,voided_at,purpose,category_id,account_id,merchant_id) VALUES($1,$2,$3,5000,$4,'Bend A','Raw Shop',$5,$6,$7,$8,$9,$10) RETURNING id`,
		f.household, kind, status, time.Date(2026, 11, 21, 14, 35, 0, 0, clock.HouseholdLocation()), confirmed, voided, purpose, category, account, merchant).Scan(&id)
	return id, err
}

func (f *editRulesModel) editSnapshot(id string) string {
	f.t.Helper()
	var amount, day, description, merchant, category, account string
	f.must(f.pool.QueryRow(f.ctx, `SELECT amount::text,to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD'),COALESCE(description,''),COALESCE(merchant_id::text,''),COALESCE(category_id::text,''),COALESCE(account_id::text,'') FROM transaction WHERE id=$1`, id).Scan(&amount, &day, &description, &merchant, &category, &account))
	return strings.Join([]string{amount, day, description, merchant, category, account}, "|")
}

func (f *editRulesModel) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	f.must(f.pool.QueryRow(f.ctx, query, args...).Scan(&n))
	return n
}

func TestEditRulesHandlerMatchesBendModel(t *testing.T) {
	t.Parallel()
	f := newEditRulesModel(t, "bend edit handler")
	rows := f.fixtureRows("EDIT")
	if len(rows) != 22 {
		t.Fatalf("fixture has %d edit rows, want 22", len(rows))
	}
	for _, row := range rows {
		f.editRow(row[0], row[1])
	}
}
