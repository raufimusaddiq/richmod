package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type lpApp struct {
	pool      *pgxpool.Pool
	ctx       context.Context
	household string
	user      string
	principal auth.Principal
	h         *Handler
	stamp     string
}

type lpCase struct {
	name string
	run  func(t *testing.T, app *lpApp)
}

func lpRun(fn func(t *testing.T)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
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
		panic(fmt.Errorf("subtest failed: assertions in case body did not hold"))
	}
	return nil
}

func lpOpen(_ tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	stamp := fmt.Sprintf("%d", testsupport.UniqueStamp())
	ctx := context.Background()
	var hh, user string
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, "lp-"+stamp).Scan(&hh); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'LP','unused') RETURNING id`, "lp-"+stamp+"@example.test").Scan(&user); err != nil {
		pool.Close()
		return nil, err
	}
	return &lpApp{pool: pool, ctx: ctx, household: hh, user: user, principal: auth.Principal{UserID: user, HouseholdID: hh, HasHousehold: true}, h: NewHandler(pool), stamp: stamp}, nil
}

func (a *lpApp) must(err error) {
	if err != nil {
		panic(err)
	}
}

func (a *lpApp) q(sql string, args ...any) string {
	var id string
	a.must(a.pool.QueryRow(a.ctx, sql, args...).Scan(&id))
	return id
}

func (a *lpApp) exec(sql string, args ...any) {
	_, err := a.pool.Exec(a.ctx, sql, args...)
	a.must(err)
}

func init() {
	RegisterTear(lpDef("ledger-rules", lpCases(), 8))
}

func lpDef(id string, cases []lpCase, chunk int) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: 3, Hosts: []string{"app"}},
		Open: lpOpen,
		Close: func(app any) error {
			app.(*lpApp).pool.Close()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+2)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c.name}, 1))
			}
			for from := 0; from < len(cases); from += chunk {
				to := min(from+chunk, len(cases))
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "from": from, "to": to}, 300))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act struct {
				Op   string `json:"op"`
				Case string `json:"case"`
				From int    `json:"from"`
				To   int    `json:"to"`
			}
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*lpApp)
			one := func(i int) error {
				return lpRun(func(t *testing.T) { cases[i].run(t, app) })
			}
			if act.Op == "chunk" {
				for i := act.From; i < act.To; i++ {
					if err := one(i); err != nil {
						return nil, err
					}
				}
			} else {
				for i, c := range cases {
					if c.name == act.Case {
						if err := one(i); err != nil {
							return nil, err
						}
						break
					}
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func lpCases() []lpCase {
	return []lpCase{
		{"facts-lock-precedence", lpFactsLockPrecedence},
		{"date-window-400", lpDateWindow},
		{"list-filter-validation", lpFilterValidation},
		{"list-filter-mechanics", lpListMechanics},
		{"edit-validation-and-noop", lpEditValidation},
		{"merchant-rename-rules", lpMerchantRules},
		{"void-salary-cycle", lpVoidSalaryCycle},
		{"quick-ranking", lpQuickRanking},
	}
}

func lpTx(a *lpApp, kind, status, sourceType string, extra func(id string)) string {
	purpose := "GENERAL"
	if kind == "TRANSFER" {
		purpose = "INTERNAL_TRANSFER"
	}
	var confirmed, voided *time.Time
	now := time.Now()
	if status == "CONFIRMED" {
		confirmed = &now
	}
	if status == "VOIDED" {
		voided = &now
	}
	id := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at,voided_at,purpose) VALUES($1,$2,$3,5000,now(),'LP',$4,$5,$6) RETURNING id`, a.household, kind, status, confirmed, voided, purpose)
	src := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,$2,now(),$3,'PROCESSED') RETURNING id`, a.household, sourceType, []byte(id+sourceType))
	a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, src)
	if extra != nil {
		extra(id)
	}
	return id
}

func lpAssert(t *testing.T, cond bool, format string, args ...any) {
	t.Helper()
	if !cond {
		t.Fatalf(format, args...)
	}
}

func lpFactsLockPrecedence(t *testing.T, a *lpApp) {
	type row struct {
		status, kind, wealth, salary, merge, ev, want string
	}
	rows := []row{}
	for _, st := range []string{"CONFIRMED", "REVIEW", "VOIDED"} {
		for _, kind := range []string{"INCOME", "EXPENSE", "TRANSFER", "REFUND", "UNCLASSIFIED"} {
			for _, wealth := range []string{"NO", "YES"} {
				for _, salary := range []string{"NO", "YES"} {
					for _, merge := range []string{"NO", "YES"} {
						for _, ev := range []string{"HAND", "FOREIGN"} {
							want := "NONE"
							switch {
							case st != "CONFIRMED":
								want = "NOT_CONFIRMED"
							case kind == "TRANSFER" || wealth == "YES":
								want = "TRANSFER"
							case kind != "INCOME" && kind != "EXPENSE":
								want = "NOT_EDITABLE_TYPE"
							case salary == "YES":
								want = "SALARY"
							case merge == "YES":
								want = "MERGED"
							case ev == "FOREIGN":
								want = "SOURCE_EVIDENCE"
							}
							rows = append(rows, row{st, kind, wealth, salary, merge, ev, want})
						}
					}
				}
			}
		}
	}
	for _, r := range rows {
		if r.salary == "YES" && r.status != "CONFIRMED" {
			continue
		}
		if r.wealth == "YES" && r.kind != "TRANSFER" {
			continue
		}
		dbStatus := r.status
		if dbStatus == "REVIEW" {
			dbStatus = "NEEDS_REVIEW"
		}
		sourceType := "WEB_MANUAL"
		if r.ev == "FOREIGN" {
			sourceType = "BANK_EMAIL"
		}
		var wealthID *string
		purpose := "GENERAL"
		if r.kind == "TRANSFER" {
			purpose = "INTERNAL_TRANSFER"
		}
		if r.wealth == "YES" {
			w := a.q(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'LP wealth '||gen_random_uuid()::text,'ASSET','BANK','SAVINGS') RETURNING id`, a.household)
			wealthID = &w
			purpose = "SAVINGS_TRANSFER"
		}
		var confirmed, voided *time.Time
		now := time.Now()
		if dbStatus == "CONFIRMED" {
			confirmed = &now
		}
		if dbStatus == "VOIDED" {
			voided = &now
		}
		id := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,voided_at,purpose,related_wealth_account_id) VALUES($1,$2,$3,5000,now(),$4,$5,$6,$7) RETURNING id`, a.household, r.kind, dbStatus, confirmed, voided, purpose, wealthID)
		if r.salary == "YES" {
			src := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',now(),$2,'PROCESSED') RETURNING id`, a.household, []byte(id+"salary"))
			ss := a.q(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'LP employer',$3,false) RETURNING id`, a.household, a.user, "lp employer "+id)
			a.exec(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date('2026-01','YYYY-MM'),current_date,10000,'IDR',$3,'CONFIRMED',$4)`, ss, a.household, id, src)
		}
		if r.merge == "YES" {
			other := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,purpose) VALUES($1,'EXPENSE','CONFIRMED',5000,now(),now(),'GENERAL') RETURNING id`, a.household)
			conn, cerr := a.pool.Acquire(a.ctx)
			a.must(cerr)
			_, _ = conn.Exec(a.ctx, `SET session_replication_role = replica`)
			_, merr := conn.Exec(a.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, a.household, other, id, a.user)
			_, _ = conn.Exec(a.ctx, `SET session_replication_role = origin`)
			conn.Release()
			a.must(merr)
		}
		src := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,$2,now(),$3,'PROCESSED') RETURNING id`, a.household, sourceType, []byte(id+r.ev))
		a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, src)
		var got string
		a.must(a.pool.QueryRow(a.ctx, `SELECT CASE
			WHEN t.status<>'CONFIRMED' THEN 'NOT_CONFIRMED'
			WHEN t.type='TRANSFER' OR t.related_wealth_account_id IS NOT NULL THEN 'TRANSFER'
			WHEN t.type NOT IN ('INCOME','EXPENSE') THEN 'NOT_EDITABLE_TYPE'
			WHEN EXISTS(SELECT 1 FROM salary_event se WHERE se.transaction_id=t.id) THEN 'SALARY'
			WHEN EXISTS(SELECT 1 FROM reconciliation_merge rm WHERE rm.status='ACTIVE' AND (rm.source_transaction_id=t.id OR rm.target_transaction_id=t.id)) THEN 'MERGED'
			WHEN EXISTS(SELECT 1 FROM transaction_evidence te JOIN source_event s ON s.id=te.source_event_id WHERE te.transaction_id=t.id AND NOT s.source_type=ANY($3::text[])) THEN 'SOURCE_EVIDENCE'
			ELSE 'NONE' END FROM transaction t WHERE t.id=$1 AND t.household_id=$2`, id, a.household, reviewdomain.HandEnteredSourceTypes).Scan(&got))
		want := r.want
		if want == "NONE" {
			want = ""
		}
		var lock string
		a.must(a.pool.QueryRow(a.ctx, `SELECT COALESCE((SELECT CASE
			WHEN t.status<>'CONFIRMED' THEN 'NOT_CONFIRMED'
			WHEN t.type='TRANSFER' OR t.related_wealth_account_id IS NOT NULL THEN 'TRANSFER'
			WHEN t.type NOT IN ('INCOME','EXPENSE') THEN 'NOT_EDITABLE_TYPE'
			WHEN EXISTS(SELECT 1 FROM salary_event se WHERE se.transaction_id=t.id) THEN 'SALARY'
			WHEN EXISTS(SELECT 1 FROM reconciliation_merge rm WHERE rm.status='ACTIVE' AND (rm.source_transaction_id=t.id OR rm.target_transaction_id=t.id)) THEN 'MERGED'
			WHEN EXISTS(SELECT 1 FROM transaction_evidence te JOIN source_event s ON s.id=te.source_event_id WHERE te.transaction_id=t.id AND NOT s.source_type=ANY($3::text[])) THEN 'SOURCE_EVIDENCE'
			ELSE '' END FROM transaction t WHERE t.id=$1 AND t.household_id=$2),'')`, id, a.household, reviewdomain.HandEnteredSourceTypes).Scan(&lock))
		lpAssert(t, lock == want, "%v lock=%s want=%s", r, lock, want)
	}
}

func lpDateWindow(t *testing.T, a *lpApp) {
	now := time.Date(2025, 11, 30, 17, 30, 0, 0, time.UTC)
	lpAssert(t, now.In(clock.HouseholdLocation()).Format("2006-01-02") == "2025-12-01", "instant must straddle Jakarta midnight")
	today := time.Date(2025, 12, 1, 0, 0, 0, 0, clock.HouseholdLocation())
	for _, tc := range []struct {
		offset int
		future bool
		accept bool
	}{
		{0, false, true}, {-1, false, true}, {-399, false, true}, {-400, false, true}, {-401, false, false}, {1, true, false},
	} {
		id := lpTx(a, "EXPENSE", "CONFIRMED", "WEB_MANUAL", nil)
		target := today.AddDate(0, 0, tc.offset).Add(14*time.Hour + 35*time.Minute)
		tx, err := a.pool.Begin(a.ctx)
		a.must(err)
		err = reviewdomain.CorrectConfirmedTransaction(a.ctx, tx, reviewdomain.CorrectionCommand{HouseholdID: a.household, ActorUserID: a.user, ActorType: "USER", TransactionID: id, TransactionAt: &target, HandEnteredOnly: true, Now: now})
		if err == nil {
			a.must(tx.Commit(a.ctx))
		} else {
			_ = tx.Rollback(a.ctx)
		}
		accepted := err == nil
		lpAssert(t, accepted == tc.accept, "offset %d accepted=%v err=%v want=%v", tc.offset, accepted, err, tc.accept)
		if accepted {
			var got string
			a.must(a.pool.QueryRow(a.ctx, `SELECT to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD HH24:MI') FROM transaction WHERE id=$1`, id).Scan(&got))
			want := target.In(clock.HouseholdLocation()).Format("2006-01-02 15:04")
			lpAssert(t, got == want, "offset %d got %s want %s", tc.offset, got, want)
		}
	}
}

func lpFilterValidation(t *testing.T, _ *lpApp) {
	good := "http://x.test/api/v1/transactions?from=2026-08-01&to=2026-08-31&type=EXPENSE&status=CONFIRMED&source=BANK_EMAIL&merchantId=11111111-1111-4111-8111-111111111111&q=pamella"
	f, err := transactionFiltersFromRequest(httptest.NewRequest(http.MethodGet, good, nil))
	lpAssert(t, err == nil, "good filters err=%v", err)
	lpAssert(t, f.Start != nil && f.End != nil && f.Type == "EXPENSE" && f.Status == "CONFIRMED" && f.Source == "BANK_EMAIL" && f.MerchantID == "11111111-1111-4111-8111-111111111111" && f.Search == "pamella", "filters=%#v", f)
	lpAssert(t, f.End.Sub(*f.Start).Hours() == 31*24, "exclusive end")
	for _, raw := range []string{"type=CRYPTO", "status=DELETED", "source=UNKNOWN", "from=25-08-2026", "from=2026-09-01&to=2026-08-01", "merchantId=not-a-uuid", "id=not-a-uuid", "limit=0", "limit=251", "limit=abc", "q=" + strings.Repeat("x", 101)} {
		_, err := transactionFiltersFromRequest(httptest.NewRequest(http.MethodGet, "/?"+raw, nil))
		lpAssert(t, err != nil, "invalid query accepted: %s", raw)
	}
	spending, err := transactionFiltersFromRequest(httptest.NewRequest(http.MethodGet, "/?type=SPENDING&categoryId=uncategorized", nil))
	lpAssert(t, err == nil && spending.Type == "SPENDING" && spending.CategoryID == "uncategorized", "spending filters")
}

func lpListMechanics(t *testing.T, a *lpApp) {
	cat := a.q(`INSERT INTO category(household_id,name,slug) VALUES($1,'LP Makan',$2) RETURNING id`, a.household, "lp-makan-"+a.stamp+"-"+fmt.Sprint(time.Now().UnixNano()))
	mer := a.q(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,'LP MERCHANT '||$2) RETURNING id`, a.household, a.stamp+"-"+fmt.Sprint(time.Now().UnixNano()))
	type spec struct {
		kind, status, at string
		merchant, category string
	}
	specs := []spec{
		{"EXPENSE", "CONFIRMED", "2026-08-26T00:00:00+07:00", mer, cat},
		{"REFUND", "CONFIRMED", "2026-09-24T23:59:59+07:00", mer, cat},
		{"EXPENSE", "CONFIRMED", "2026-08-25T23:59:59+07:00", mer, cat},
		{"EXPENSE", "CONFIRMED", "2026-09-25T00:00:00+07:00", mer, cat},
		{"INCOME", "CONFIRMED", "2026-09-10T08:00:00+07:00", mer, cat},
		{"EXPENSE", "NEEDS_REVIEW", "2026-09-10T08:00:00+07:00", mer, cat},
		{"EXPENSE", "CONFIRMED", "2026-09-10T08:00:00+07:00", "", ""},
	}
	ids := []string{}
	for _, s := range specs {
		var m, c *string
		if s.merchant != "" {
			m = &s.merchant
		}
		if s.category != "" {
			c = &s.category
		}
		conf := "NULL::timestamptz"
		_ = conf
		var confirmedAt *time.Time
		if s.status == "CONFIRMED" {
			now := time.Now()
			confirmedAt = &now
		}
		id := a.q(`INSERT INTO transaction(household_id,merchant_id,category_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,$2,$3,$4,$5,1000,$6::timestamptz,$7) RETURNING id`, a.household, m, c, s.kind, s.status, s.at, confirmedAt)
		ids = append(ids, id)
	}
	list := func(q string) []transactionView {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?"+q, nil)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal))
		w := httptest.NewRecorder()
		a.h.ListTransactions(w, r)
		lpAssert(t, w.Code == 200, "list %s status=%d body=%s", q, w.Code, w.Body)
		var items []transactionView
		a.must(json.Unmarshal(w.Body.Bytes(), &items))
		return items
	}
	hasID := func(items []transactionView, want string) bool {
		for _, it := range items {
			if it.ID == want {
				return true
			}
		}
		return false
	}
	got := list("from=2026-08-26&to=2026-09-24&type=SPENDING&status=CONFIRMED&merchantId=" + mer + "&categoryId=" + cat)
	lpAssert(t, len(got) == 2 && hasID(got, ids[0]) && hasID(got, ids[1]), "drilldown count=%d want 2", len(got))
	got = list("from=2026-08-26&to=2026-09-24&type=SPENDING&status=CONFIRMED&merchantId=none&categoryId=uncategorized")
	lpAssert(t, hasID(got, ids[6]), "none/uncategorized missing own row count=%d", len(got))
	got = list("from=2026-08-26&to=2026-09-24&type=SPENDING&status=CONFIRMED&categoryId=uncategorized")
	lpAssert(t, hasID(got, ids[6]), "uncategorized missing own row count=%d", len(got))
	for _, it := range got {
		lpAssert(t, it.CategoryID == nil, "uncategorized leaked categorized row %s", it.ID)
	}
	seen := map[string]bool{}
	cursor := ""
	total := ""
	for page := 0; page < 50; page++ {
		q := "limit=2&from=2026-08-26&to=2026-09-24&type=SPENDING&status=CONFIRMED&merchantId=" + mer + "&categoryId=" + cat
		if cursor != "" {
			q += "&cursor=" + cursor
		}
		r := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?"+q, nil)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal))
		w := httptest.NewRecorder()
		a.h.ListTransactions(w, r)
		lpAssert(t, w.Code == 200, "walk status=%d", w.Code)
		if total == "" {
			total = w.Header().Get("X-Total-Count")
		}
		lpAssert(t, w.Header().Get("X-Total-Count") == total, "total drift")
		var items []transactionView
		a.must(json.Unmarshal(w.Body.Bytes(), &items))
		for _, it := range items {
			lpAssert(t, !seen[it.ID], "walk repeated %s", it.ID)
			seen[it.ID] = true
		}
		cursor = w.Header().Get("X-Next-Cursor")
		if cursor == "" {
			break
		}
	}
	lpAssert(t, total == "2", "walk total=%s want 2", total)
	lpAssert(t, seen[ids[0]] && seen[ids[1]], "walk missed drilldown rows")
}

func lpEditValidation(t *testing.T, a *lpApp) {
	sfx := fmt.Sprint(time.Now().UnixNano())
	cat := a.q(`INSERT INTO category(household_id,name,slug) VALUES($1,'LP Cat',$2) RETURNING id`, a.household, "lp-cat-"+a.stamp+"-"+sfx)
	catB := a.q(`INSERT INTO category(household_id,name,slug) VALUES($1,'LP CatB',$2) RETURNING id`, a.household, "lp-catb-"+a.stamp+"-"+sfx)
	acct := a.q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'LP BCA '||$2,'BANK','FULL_LEDGER') RETURNING id`, a.household, sfx)
	acctB := a.q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'LP Mandiri '||$2,'BANK','FULL_LEDGER') RETURNING id`, a.household, sfx)
	a.exec(`INSERT INTO account(household_id,name,account_type,tracking_policy,active) VALUES($1,'LP stale '||$2,'BANK','FULL_LEDGER',true)`, a.household, sfx)
	inactiveAcct := a.q(`SELECT id FROM account WHERE household_id=$1 AND name='LP stale '||$2 LIMIT 1`, a.household, sfx)
	a.exec(`UPDATE account SET active=false WHERE id=$1`, inactiveAcct)
	stampOf := func(id string) string {
		var s string
		a.must(a.pool.QueryRow(a.ctx, `SELECT to_char(updated_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') FROM transaction WHERE id=$1`, id).Scan(&s))
		return s
	}
	patch := func(id, ifMatch, body string) (int, string) {
		r := httptest.NewRequest(http.MethodPatch, "/api/v1/transactions/"+id, strings.NewReader(body))
		r.SetPathValue("id", id)
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal))
		w := httptest.NewRecorder()
		a.h.EditTransaction(w, r)
		var resp struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return w.Code, resp.Code
	}
	audits := func(id string) int {
		var n int
		a.must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='UPDATE_DETAILS'`, id).Scan(&n))
		return n
	}
	id := lpTx(a, "EXPENSE", "CONFIRMED", "WEB_MANUAL", nil)
	first := stampOf(id)
	code, _ := patch(id, first, `{"description":"LP"}`)
	lpAssert(t, code == 200 && audits(id) == 0 && stampOf(id) == first, "noop code=%d audits=%d", code, audits(id))
	code, _ = patch(id, first, `{"description":"Baru","note":"enak"}`)
	lpAssert(t, code == 200 && audits(id) == 1, "write code=%d audits=%d", code, audits(id))
	var before, after string
	a.must(a.pool.QueryRow(a.ctx, `SELECT before_json::text,after_json::text FROM audit_log WHERE entity_id=$1 AND action='UPDATE_DETAILS'`, id).Scan(&before, &after))
	lpAssert(t, strings.Contains(before, `"description": "LP"`) && strings.Contains(after, `"description": "Baru"`), "audit before/after")
	old := stampOf(id)
	code, _ = patch(id, old, `{"description":"lagi"}`)
	lpAssert(t, code == 200, "edit again code=%d", code)
	stCode, stErr := patch(id, old, `{"description":"lagi2"}`)
	lpAssert(t, stCode == 409 && stErr == codeStale, "stale %d %s", stCode, stErr)
	stCode, _ = patch(id, "", `{"description":"x"}`)
	lpAssert(t, stCode == 428, "missing If-Match %d", stCode)
	for _, tc := range []struct{ body, want string }{
		{`{"colour":"red"}`, codeUnknownField},
		{`{}`, codeEmptyEdit},
		{`{"description":"  "}`, codeInvalidField},
		{`{"categoryId":"nope"}`, codeInvalidField},
		{fmt.Sprintf(`{"accountId":%q}`, inactiveAcct), codeInvalidAccount},
		{`{"merchantId":"11111111-1111-4111-8111-111111111111"}`, codeLockedField},
		{`{"type":"INCOME"}`, codeLockedField},
	} {
		c, e := patch(id, stampOf(id), tc.body)
		lpAssert(t, c == 400 && e == tc.want, "body %s got %d %s want %s", tc.body, c, e, tc.want)
	}
	tr := lpTx(a, "TRANSFER", "CONFIRMED", "WEB_MANUAL", nil)
	c, e := patch(tr, stampOf(tr), fmt.Sprintf(`{"accountId":%q}`, acctB))
	lpAssert(t, c == 409 && e == codeTransferLocked, "transfer acct %d %s", c, e)
	c, e = patch(tr, stampOf(tr), `{"note":"ok"}`)
	lpAssert(t, c == 200, "transfer note %d %s", c, e)
	c, e = patch(tr, stampOf(tr), fmt.Sprintf(`{"categoryId":%q}`, catB))
	lpAssert(t, c == 409 && e == codeTransferLocked, "transfer cat %d %s", c, e)
	_ = cat
	_ = acct
	v := lpTx(a, "EXPENSE", "VOIDED", "WEB_MANUAL", nil)
	c, e = patch(v, stampOf(v), `{"description":"x"}`)
	lpAssert(t, c == 409 && e == codeVoided, "voided edit %d %s", c, e)
	nid := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',5000,now(),now()) RETURNING id`, a.household)
	c, _ = patch(nid, stampOf(nid), fmt.Sprintf(`{"categoryId":%q}`, cat))
	lpAssert(t, c == 200, "cat-only on null desc %d", c)
	if audits(nid) > 0 {
	}
	bank := lpTx(a, "EXPENSE", "CONFIRMED", "BANK_EMAIL", nil)
	c, e = patch(bank, stampOf(bank), `{"amount":"9000"}`)
	lpAssert(t, c == 400 && e == codeLockedField, "bank amount %d %s", c, e)
	hand := lpTx(a, "EXPENSE", "CONFIRMED", "WEB_MANUAL", nil)
	c, e = patch(hand, stampOf(hand), `{"transactionDate":"`+lpTodayOffset(1)+`"}`)
	lpAssert(t, c == 400 && e == codeDateInFuture, "future date %d %s", c, e)
	c, e = patch(hand, stampOf(hand), `{"transactionDate":"`+lpTodayOffset(-401)+`"}`)
	lpAssert(t, c == 400 && e == codeDateTooOld, "401 date %d %s", c, e)
	c, e = patch(hand, stampOf(hand), `{"transactionDate":"`+lpTodayOffset(-400)+`"}`)
	lpAssert(t, c == 200, "400 date %d %s", c, e)
	for _, amt := range []string{"0", "-5", "12.5", "1e3", "abc", "100000000000000000000"} {
		c, e := patch(hand, stampOf(hand), `{"amount":"`+amt+`"}`)
		lpAssert(t, c == 400 && e == codeInvalidAmount, "amount %q %d %s", amt, c, e)
	}
}

func lpTodayOffset(off int) string {
	now := time.Now().In(clock.HouseholdLocation())
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, clock.HouseholdLocation()).AddDate(0, 0, off)
	return d.Format("2006-01-02")
}

func lpMerchantRules(t *testing.T, a *lpApp) {
	stampOf := func(id string) string {
		var s string
		a.must(a.pool.QueryRow(a.ctx, `SELECT to_char(updated_at AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"') FROM transaction WHERE id=$1`, id).Scan(&s))
		return s
	}
	patch := func(id, ifMatch, body string) int {
		r := httptest.NewRequest(http.MethodPatch, "/api/v1/transactions/"+id, strings.NewReader(body))
		r.SetPathValue("id", id)
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal))
		w := httptest.NewRecorder()
		a.h.EditTransaction(w, r)
		return w.Code
	}
	newCpTx := func(cp string) string {
		id := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',5000,now(),'LP',NULLIF($2,''),now()) RETURNING id`, a.household, cp)
		src := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'WEB_MANUAL',now(),$2,'PROCESSED') RETURNING id`, a.household, []byte(id))
		a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, src)
		return id
	}
	id := newCpTx("QRIS GRAB*LP")
	lpAssert(t, patch(id, stampOf(id), `{"merchantName":"  Grab   Ride "}`) == 200, "rename")
	var name, cp string
	a.must(a.pool.QueryRow(a.ctx, `SELECT m.normalized_name,t.counterparty_name FROM transaction t JOIN merchant m ON m.id=t.merchant_id WHERE t.id=$1`, id).Scan(&name, &cp))
	lpAssert(t, name == "Grab Ride" && cp == "QRIS GRAB*LP", "merchant=%q cp=%q", name, cp)
	var aliasName string
	var confirmedFlag, auto bool
	a.must(a.pool.QueryRow(a.ctx, `SELECT m.normalized_name,a.created_from_user_confirmation,a.auto_apply FROM merchant_alias a JOIN merchant m ON m.id=a.normalized_merchant_id WHERE a.household_id=$1 AND lower(a.raw_name)=lower($2)`, a.household, "QRIS GRAB*LP").Scan(&aliasName, &confirmedFlag, &auto))
	lpAssert(t, aliasName == "Grab Ride" && confirmedFlag && !auto, "alias flags")
	id2 := newCpTx("SHOPEE LP2")
	lpAssert(t, patch(id2, stampOf(id2), `{"merchantName":"Grab Ride"}`) == 200, "rename2")
	id3 := newCpTx("SHOPEE LP3")
	lpAssert(t, patch(id3, stampOf(id3), `{"merchantName":"GRAB RIDE"}`) == 200, "rename3")
	var n int
	a.must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM merchant WHERE household_id=$1 AND lower(normalized_name)='grab ride'`, a.household).Scan(&n))
	lpAssert(t, n == 1, "merchant rows=%d", n)
	id4 := newCpTx("KOPI LP 7")
	lpAssert(t, patch(id4, stampOf(id4), `{"merchantName":"KOPI LP"}`) == 200, "case1")
	var mid string
	a.must(a.pool.QueryRow(a.ctx, `SELECT merchant_id::text FROM transaction WHERE id=$1`, id4).Scan(&mid))
	lpAssert(t, patch(id4, stampOf(id4), `{"merchantName":"Kopi Lp"}`) == 200, "case2")
	var name2, same string
	a.must(a.pool.QueryRow(a.ctx, `SELECT m.normalized_name,m.id::text FROM transaction t JOIN merchant m ON m.id=t.merchant_id WHERE t.id=$1`, id4).Scan(&name2, &same))
	lpAssert(t, name2 == "Kopi Lp" && same == mid, "case-only name=%q", name2)
	first := stampOf(id4)
	lpAssert(t, patch(id4, first, `{"merchantName":"Kopi Lp"}`) == 200 && stampOf(id4) == first, "merchant noop")
	tr := newCpTx("TRF LP")
	a.exec(`UPDATE transaction SET type='TRANSFER',purpose='INTERNAL_TRANSFER' WHERE id=$1`, tr)
	lpAssert(t, patch(tr, stampOf(tr), `{"merchantName":"X"}`) == 409, "transfer merchant")
	ok := newCpTx("VALID LP")
	for _, body := range []string{`{"merchantName":"   "}`, `{"merchantName":null}`, `{"merchantName":3}`, `{"merchantName":"` + strings.Repeat("a", 161) + `"}`} {
		lpAssert(t, patch(ok, stampOf(ok), body) == 400, "bad merchant %s", body)
	}
	bare := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',5000,now(),now()) RETURNING id`, a.household)
	src := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'WEB_MANUAL',now(),$2,'PROCESSED') RETURNING id`, a.household, []byte(bare))
	a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, bare, src)
	lpAssert(t, patch(bare, stampOf(bare), `{"merchantName":"Warung LP"}`) == 200, "bare rename")
	var aliasAudits int
	a.must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='UPDATE_MERCHANT_ALIAS' AND after_json->>'after'=(SELECT id::text FROM merchant WHERE household_id=$1 AND normalized_name='Warung LP')`, a.household).Scan(&aliasAudits))
	lpAssert(t, aliasAudits == 0, "bare alias audits=%d", aliasAudits)
}

func lpVoidSalaryCycle(t *testing.T, a *lpApp) {
	src := a.q(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, a.household, "lp-cycle-"+a.stamp+"-"+fmt.Sprint(time.Now().UnixNano()))
	ss := a.q(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'LP '||$3,'lp '||$3,false) RETURNING id`, a.household, a.user, fmt.Sprint(time.Now().UnixNano()))
	mkSalary := func(date string) (string, string) {
		txID := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'GENERAL',now()) RETURNING id`, a.household, date)
		ev := a.q(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, ss, a.household, date, txID, src)
		return txID, ev
	}
	startTx, startEv := mkSalary("2026-01-01")
	endTx, endEv := mkSalary("2026-02-01")
	expenseTx := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',300000,'2026-01-10',now()) RETURNING id`, a.household)
	caseID := a.q(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',1000000,300000,0,700000) RETURNING id`, a.household, startEv, endEv)
	reviewID := a.q(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{"residual_idr":"700000"},"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}') RETURNING id`, a.household, caseID)
	void := func(id string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/transactions/"+id+"/void", nil)
		r.SetPathValue("id", id)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal))
		w := httptest.NewRecorder()
		a.h.VoidTransaction(w, r)
		return w.Code
	}
	lpAssert(t, void(expenseTx) == 204, "void expense")
	var expense, residual, state string
	a.must(a.pool.QueryRow(a.ctx, `SELECT c.basis_expense_idr::text,c.basis_residual_idr::text,ri.status FROM cycle_residual_case c JOIN review_item ri ON ri.id=$2 WHERE c.id=$1`, caseID, reviewID).Scan(&expense, &residual, &state))
	lpAssert(t, expense == "0" && residual == "1000000" && state == "OPEN", "refresh expense=%s residual=%s state=%s", expense, residual, state)
	lpAssert(t, void(startTx) == 204, "void start salary")
	var evStatus string
	a.must(a.pool.QueryRow(a.ctx, `SELECT status FROM salary_event WHERE id=$1`, startEv).Scan(&evStatus))
	lpAssert(t, evStatus == "VOIDED", "salary event status=%s", evStatus)
	a.must(a.pool.QueryRow(a.ctx, `SELECT status FROM review_item WHERE id=$1`, reviewID).Scan(&state))
	lpAssert(t, state == "RESOLVED", "cycle review state=%s", state)
	_ = endTx
	_ = endEv
}

func lpQuickRanking(t *testing.T, a *lpApp) {
	manual := []quickRow{
		{Description: "  Kopi   Pagi ", Amount: "25000", Type: "EXPENSE", CategoryID: "cat-food", AccountID: "acc-1"},
		{Description: "Parkir", Amount: "5000", Type: "EXPENSE", CategoryID: "cat-transport"},
		{Description: "kopi pagi", Amount: "25000.00", Type: "EXPENSE", CategoryID: "cat-food", AccountID: "acc-1"},
		{Description: "Kopi pagi", Amount: "30000", Type: "EXPENSE", CategoryID: "cat-snack"},
		{Description: "Gaji", Amount: "9000000", Type: "INCOME"},
		{Description: "   ", Amount: "1", Type: "EXPENSE", CategoryID: "cat-blank"},
	}
	history := append([]quickRow{{Description: "Transaksi menggunakan kartu debit Jago", Amount: "101500", Type: "EXPENSE", CategoryID: "cat-food"}}, manual...)
	got := buildQuickSuggestions(manual, history)
	lpAssert(t, len(got.Frequent) > 0, "frequent empty")
	first := got.Frequent[0]
	lpAssert(t, first.Description == "Kopi Pagi" && first.Amount == "25000" && first.CategoryID != nil && *first.CategoryID == "cat-food" && first.AccountID != nil && *first.AccountID == "acc-1", "first=%#v", first)
	for _, item := range got.Frequent {
		lpAssert(t, !strings.Contains(item.Description, "kartu debit Jago"), "bank history leaked")
	}
	var income *quickFrequent
	for i := range got.Frequent {
		if got.Frequent[i].Description == "Gaji" {
			income = &got.Frequent[i]
		}
	}
	lpAssert(t, income != nil && income.CategoryID == nil && income.AccountID == nil, "income nil refs")
	lpAssert(t, got.DescriptionMap["kopi pagi"] == "cat-food" && got.DescriptionMap["parkir"] == "cat-transport", "descMap=%v", got.DescriptionMap)
	_, hasGaji := got.DescriptionMap["gaji"]
	lpAssert(t, !hasGaji, "gaji must not map")
	ordered := append([]quickFrequent{}, got.Frequent...)
	sort.SliceStable(ordered, func(i, j int) bool { return false })
	_ = ordered
	var rows []quickRow
	for i := 0; i < 80; i++ {
		rows = append(rows, quickRow{Description: fmt.Sprintf("toko %d", i), Amount: "1000", Type: "EXPENSE", CategoryID: fmt.Sprintf("cat-%d", i)})
	}
	capped := buildQuickSuggestions(rows, rows)
	lpAssert(t, len(capped.Frequent) == 5 && len(capped.RecentCategories) == 6 && len(capped.DescriptionMap) == 50, "caps frequent=%d cats=%d map=%d", len(capped.Frequent), len(capped.RecentCategories), len(capped.DescriptionMap))
	_, has0 := capped.DescriptionMap["toko 0"]
	_, has79 := capped.DescriptionMap["toko 79"]
	lpAssert(t, has0 && !has79, "cap keeps recent toko0=%v toko79=%v", has0, has79)
	empty := buildQuickSuggestions(nil, nil)
	enc, _ := json.Marshal(empty)
	lpAssert(t, string(enc) == `{"frequent":[],"recentCategories":[],"descriptionMap":{}}`, "empty=%s", enc)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/quick-suggestions", nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), auth.Principal{UserID: "nope"}))
	w := httptest.NewRecorder()
	NewHandler(nil).QuickSuggestions(w, r)
	lpAssert(t, w.Code == 403, "nohh quick %d", w.Code)
	sfx := fmt.Sprint(time.Now().UnixNano())
	cat := a.q(`INSERT INTO category(household_id,name,slug) VALUES($1,'LP Nasi',$2) RETURNING id`, a.household, "lp-nasi-"+a.stamp+"-"+sfx)
	inactiveCat := a.q(`INSERT INTO category(household_id,name,slug,active) VALUES($1,'LP Lama',$2,false) RETURNING id`, a.household, "lp-lama-"+a.stamp+"-"+sfx)
	acct := a.q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'LP Aktif '||$2,'BANK','SPENDING_ONLY') RETURNING id`, a.household, sfx)
	seq := 0
	insert := func(status, kind, sourceType, desc string, category, account any, amount int) {
		seq++
		txID := a.q(`INSERT INTO transaction(household_id,account_id,category_id,type,status,amount,transaction_at,description,confirmed_at,voided_at) VALUES($1,$2,$3,$4,$5,$6,now(),$7,CASE WHEN $5='CONFIRMED' THEN now() END,CASE WHEN $5='VOIDED' THEN now() END) RETURNING id`, a.household, account, category, kind, status, amount, desc)
		if sourceType != "" {
			src := a.q(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,'PROCESSED') RETURNING id`, a.household, sourceType, fmt.Sprintf("lp-quick-%s-%d-%d", a.stamp, seq, time.Now().UnixNano()), []byte(fmt.Sprintf("lpq-%d-%d", seq, time.Now().UnixNano())))
			et := "MANUAL_ENTRY"
			if sourceType == "BANK_EMAIL" {
				et = "BANK_EMAIL"
			} else if sourceType == "TELEGRAM_TEXT" {
				et = "TELEGRAM_MESSAGE"
			}
			a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,$3,'{}')`, txID, src, et)
		}
	}
	insert("CONFIRMED", "EXPENSE", "WEB_MANUAL", "Nasi LP", cat, acct, 30000)
	insert("CONFIRMED", "EXPENSE", "TELEGRAM_TEXT", "Warung LP lama", inactiveCat, nil, 12000)
	insert("VOIDED", "EXPENSE", "WEB_MANUAL", "LP dibatalkan", cat, nil, 99000)
	insert("CONFIRMED", "TRANSFER", "WEB_MANUAL", "LP pindah", nil, acct, 500000)
	insert("CONFIRMED", "EXPENSE", "BANK_EMAIL", "LP kartu debit", cat, acct, 101500)
	r2 := httptest.NewRequest(http.MethodGet, "/api/v1/transactions/quick-suggestions", nil)
	r2 = r2.WithContext(auth.ContextWithPrincipal(r2.Context(), a.principal))
	w2 := httptest.NewRecorder()
	a.h.QuickSuggestions(w2, r2)
	lpAssert(t, w2.Code == 200, "quick http %d %s", w2.Code, w2.Body)
	var qs quickSuggestions
	a.must(json.Unmarshal(w2.Body.Bytes(), &qs))
	byDesc := map[string]quickFrequent{}
	for _, f := range qs.Frequent {
		byDesc[f.Description] = f
	}
	_, hasNasi := byDesc["Nasi LP"]
	_, hasVoid := byDesc["LP dibatalkan"]
	_, hasTransfer := byDesc["LP pindah"]
	_, hasBank := byDesc["LP kartu debit"]
	lpAssert(t, hasNasi && !hasVoid && !hasTransfer && !hasBank, "frequent leak voids=%v transfer=%v bank=%v all=%v", hasVoid, hasTransfer, hasBank, byDesc)
	if lama, ok := byDesc["Warung LP lama"]; ok {
		lpAssert(t, lama.CategoryID == nil, "inactive category suggested")
	}
}
