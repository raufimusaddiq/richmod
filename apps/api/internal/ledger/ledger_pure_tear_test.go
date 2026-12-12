package ledger

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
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
	catOwn    string
	acctOwn   string
	n         int
}

func init() {
	RegisterTear(ledgerRulesGenDef())
}

func lpOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) {
		pool.Close()
		return nil, err
	}
	bg := context.Background()
	trial := testsupport.NewTrial(ctx, "ledger-rules")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var hh, user string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&hh); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'LP','unused') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)).Scan(&user); err != nil {
		return fail(err)
	}
	a := &lpApp{pool: pool, ctx: bg, household: hh, user: user, principal: auth.Principal{UserID: user, HouseholdID: hh, HasHousehold: true}, h: NewHandler(pool), stamp: stamp}
	if err := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,'LP Cat',$2) RETURNING id`, hh, "lp-cat-"+stamp).Scan(&a.catOwn); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'LP Acct','BANK','FULL_LEDGER') RETURNING id`, hh).Scan(&a.acctOwn); err != nil {
		return fail(err)
	}
	return a, nil
}

func (a *lpApp) q(sql string, args ...any) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&id)
	return id, err
}

func (a *lpApp) exec(sql string, args ...any) error {
	_, err := a.pool.Exec(a.ctx, sql, args...)
	return err
}

func (a *lpApp) uniq() string {
	a.n++
	return fmt.Sprintf("%s-%d-%d", a.stamp, a.n, time.Now().UnixNano())
}

type lpAction struct {
	Op      string      `json:"op"`
	Status  string      `json:"status"`
	Kind    string      `json:"kind"`
	Wealth  bool        `json:"wealth"`
	Salary  bool        `json:"salary"`
	Merge   bool        `json:"merge"`
	Ev      string      `json:"ev"`
	Offset  int         `json:"offset"`
	Limit   int         `json:"limit"`
	Type    string      `json:"type"`
	FromOff int         `json:"fromOff"`
	ToOff   int         `json:"toOff"`
	Merch   string      `json:"merch"`
	Qlen    int         `json:"qlen"`
	Cursor  string      `json:"cursor"`
	Freq    []lpRowIn   `json:"freq"`
	Hist    []lpRowIn   `json:"hist"`
	Field   string      `json:"field"`
	ValKind string      `json:"valKind"`
}

type lpRowIn struct {
	Description string `json:"description"`
	Amount      string `json:"amount"`
	Type        string `json:"type"`
	CategoryID  string `json:"categoryId"`
	AccountID   string `json:"accountId"`
}

var lpValidCursor = base64.RawURLEncoding.EncodeToString([]byte("2026-08-01T00:00:00Z|11111111-1111-4111-8111-111111111111"))

var lpCanonical = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

func ledgerRulesGenDef() tearhost.TestDef {
	rowGen := tearhost.GObject(
		tearhost.GenField{Name: "description", Gen: tearhost.GElement("Kopi", "KOPI  PAGI", "  Pagi  ", "", "Warung")},
		tearhost.GenField{Name: "amount", Gen: tearhost.GElement("25000", "25000.00", "5000", "0", "9000000")},
		tearhost.GenField{Name: "type", Gen: tearhost.GElement("EXPENSE", "INCOME", "TRANSFER")},
		tearhost.GenField{Name: "categoryId", Gen: tearhost.GElement("", "cat-a", "cat-b")},
		tearhost.GenField{Name: "accountId", Gen: tearhost.GElement("", "acc-a")},
	)
	min0, max12 := 0, 12
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "ledger-rules-gen",
			Description: "generated properties: facts-lock precedence, correction date window, list filter validity, quick ranking invariants, edit body codes",
			MaxSteps:    6,
			Hosts:       []string{"app"},
		},
		Open: lpOpen,
		Close: func(app any) error {
			app.(*lpApp).pool.Close()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("factlock", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("factlock")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("CONFIRMED", "NEEDS_REVIEW", "VOIDED")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("INCOME", "EXPENSE", "TRANSFER", "REFUND", "UNCLASSIFIED")},
					tearhost.GenField{Name: "wealth", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "salary", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "merge", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "ev", Gen: tearhost.GElement("HAND", "FOREIGN")},
				), 3),
				tearhost.Generated("datewin", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("datewin")},
					tearhost.GenField{Name: "offset", Gen: tearhost.GInt(-402, 2)},
				), 3),
				tearhost.Generated("filter", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("filter")},
					tearhost.GenField{Name: "limit", Gen: tearhost.GInt(-1, 260)},
					tearhost.GenField{Name: "type", Gen: tearhost.GElement("", "INCOME", "EXPENSE", "SPENDING", "CRYPTO")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("", "CONFIRMED", "VOIDED", "DELETED")},
					tearhost.GenField{Name: "merch", Gen: tearhost.GElement("", "none", "11111111-1111-4111-8111-111111111111", "bad")},
					tearhost.GenField{Name: "qlen", Gen: tearhost.GInt(0, 102)},
					tearhost.GenField{Name: "fromOff", Gen: tearhost.GInt(-2, 2)},
					tearhost.GenField{Name: "toOff", Gen: tearhost.GInt(-2, 2)},
					tearhost.GenField{Name: "cursor", Gen: tearhost.GElement("", "bad", lpValidCursor)},
				), 3),
				tearhost.Generated("quickprop", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("quickprop")},
					tearhost.GenField{Name: "freq", Gen: tearhost.GArray(rowGen, &min0, &max12)},
					tearhost.GenField{Name: "hist", Gen: tearhost.GArray(rowGen, &min0, &max12)},
				), 4),
				tearhost.Generated("editparse", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("editparse")},
					tearhost.GenField{Name: "field", Gen: tearhost.GElement("categoryId", "accountId", "description", "note", "merchantName", "amount", "transactionDate", "type", "merchantId", "colour")},
					tearhost.GenField{Name: "valKind", Gen: tearhost.GElement("valid", "blank", "null", "number", "long", "uuid", "bad-uuid", "date-ok", "date-bad", "amount21", "empty-obj")},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act lpAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*lpApp)
			w.Send("app", raw)
			switch act.Op {
			case "factlock":
				return raw, lpFactLock(a, act)
			case "datewin":
				return raw, lpDateWin(a, act)
			case "filter":
				return raw, lpFilter(a, act)
			case "quickprop":
				return raw, lpQuickProp(act)
			case "editparse":
				return raw, lpEditParse(a, act)
			}
			return raw, tearhost.Assert("unknown-op", act.Op)
		},
	}
}

func lpOracleLock(status, kind string, wealth, salary, merge bool, ev string) string {
	switch {
	case status != "CONFIRMED":
		return "NOT_CONFIRMED"
	case kind == "TRANSFER" || wealth:
		return "TRANSFER"
	case kind != "INCOME" && kind != "EXPENSE":
		return "NOT_EDITABLE_TYPE"
	case salary:
		return "SALARY"
	case merge:
		return "MERGED"
	case ev == "FOREIGN":
		return "SOURCE_EVIDENCE"
	}
	return ""
}

func lpFactLock(a *lpApp, act lpAction) error {
	if act.Wealth && act.Kind != "TRANSFER" {
		return nil
	}
	if act.Salary && act.Status != "CONFIRMED" {
		return nil
	}
	var wealthID *string
	purpose := "GENERAL"
	if act.Kind == "TRANSFER" {
		purpose = "INTERNAL_TRANSFER"
	}
	if act.Wealth {
		w, err := a.q(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'LP wealth '||gen_random_uuid()::text,'ASSET','BANK','SAVINGS') RETURNING id`, a.household)
		if err != nil {
			return err
		}
		wealthID = &w
		purpose = "SAVINGS_TRANSFER"
	}
	var confirmed, voided *time.Time
	now := time.Now()
	if act.Status == "CONFIRMED" {
		confirmed = &now
	}
	if act.Status == "VOIDED" {
		voided = &now
	}
	id, err := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,voided_at,purpose,related_wealth_account_id) VALUES($1,$2,$3,5000,now(),$4,$5,$6,$7) RETURNING id`, a.household, act.Kind, act.Status, confirmed, voided, purpose, wealthID)
	if err != nil {
		return err
	}
	if act.Salary {
		src, err := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',now(),$2,'PROCESSED') RETURNING id`, a.household, []byte(id+"salary"+a.uniq()))
		if err != nil {
			return err
		}
		ss, err := a.q(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'LP employer',$3,false) RETURNING id`, a.household, a.user, "lp employer "+id+a.uniq())
		if err != nil {
			return err
		}
		if err := a.exec(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date('2026-01','YYYY-MM'),current_date,10000,'IDR',$3,'CONFIRMED',$4)`, ss, a.household, id, src); err != nil {
			return err
		}
	}
	if act.Merge {
		other, err := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,purpose) VALUES($1,'EXPENSE','CONFIRMED',5000,now(),now(),'GENERAL') RETURNING id`, a.household)
		if err != nil {
			return err
		}
		subj, err := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,purpose) VALUES($1,'EXPENSE','VOIDED',5000,now(),now(),'GENERAL') RETURNING id`, a.household)
		_ = subj
		_ = err
		conn, cerr := a.pool.Acquire(a.ctx)
		if cerr != nil {
			return cerr
		}
		_, _ = conn.Exec(a.ctx, `SET session_replication_role = replica`)
		_, merr := conn.Exec(a.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, a.household, other, id, a.user)
		_, _ = conn.Exec(a.ctx, `SET session_replication_role = origin`)
		conn.Release()
		if merr != nil {
			return merr
		}
	}
	sourceType := "WEB_MANUAL"
	if act.Ev == "FOREIGN" {
		sourceType = "BANK_EMAIL"
	}
	src, err := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,$2,now(),$3,'PROCESSED') RETURNING id`, a.household, sourceType, []byte(id+act.Ev+a.uniq()))
	if err != nil {
		return err
	}
	if err := a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, src); err != nil {
		return err
	}
	got, err := reviewdomain.HandEnteredFactsLock(a.ctx, a.pool, a.household, id)
	if err != nil {
		return err
	}
	want := lpOracleLock(act.Status, act.Kind, act.Wealth, act.Salary, act.Merge, act.Ev)
	if got != want {
		return tearhost.Assert("facts-lock-precedence", fmt.Sprintf("status=%s kind=%s wealth=%v salary=%v merge=%v ev=%s lock=%s want=%s", act.Status, act.Kind, act.Wealth, act.Salary, act.Merge, act.Ev, got, want))
	}
	return nil
}

func lpDateWin(a *lpApp, act lpAction) error {
	now := time.Date(2025, 11, 30, 17, 30, 0, 0, time.UTC)
	base := time.Date(2025, 12, 1, 14, 35, 0, 0, clock.HouseholdLocation())
	id, err := a.q(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at,purpose) VALUES($1,'EXPENSE','CONFIRMED',5000,$2,'LP',now(),'GENERAL') RETURNING id`, a.household, base)
	if err != nil {
		return err
	}
	src, err := a.q(`INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'WEB_MANUAL',now(),$2,'PROCESSED') RETURNING id`, a.household, []byte(id+a.uniq()))
	if err != nil {
		return err
	}
	if err := a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, id, src); err != nil {
		return err
	}
	target := base.AddDate(0, 0, act.Offset)
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		return err
	}
	err = reviewdomain.CorrectConfirmedTransaction(a.ctx, tx, reviewdomain.CorrectionCommand{HouseholdID: a.household, ActorUserID: a.user, ActorType: "USER", TransactionID: id, TransactionAt: &target, HandEnteredOnly: true, Now: now})
	if err == nil {
		if cerr := tx.Commit(a.ctx); cerr != nil {
			return cerr
		}
	} else {
		_ = tx.Rollback(a.ctx)
	}
	wantAccept := act.Offset >= -400 && act.Offset <= 0
	if (err == nil) != wantAccept {
		return tearhost.Assert("date-window-acceptance", fmt.Sprintf("offset=%d accepted=%v err=%v want=%v", act.Offset, err == nil, err, wantAccept))
	}
	var got string
	if err := a.pool.QueryRow(a.ctx, `SELECT to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD HH24:MI') FROM transaction WHERE id=$1`, id).Scan(&got); err != nil {
		return err
	}
	wantDay := base.Format("2006-01-02 15:04")
	if wantAccept {
		wantDay = target.In(clock.HouseholdLocation()).Format("2006-01-02 15:04")
	}
	if got != wantDay {
		return tearhost.Assert("date-window-preserved", fmt.Sprintf("offset=%d stored=%s want=%s", act.Offset, got, wantDay))
	}
	return nil
}

func lpFilter(a *lpApp, act lpAction) error {
	from := time.Date(2026, 8, 10, 0, 0, 0, 0, clock.HouseholdLocation()).AddDate(0, 0, act.FromOff)
	to := time.Date(2026, 8, 10, 0, 0, 0, 0, clock.HouseholdLocation()).AddDate(0, 0, act.ToOff)
	vals := fmt.Sprintf("limit=%d&type=%s&status=%s&merchantId=%s&q=%s&from=%s&to=%s&cursor=%s",
		act.Limit, act.Type, act.Status, act.Merch, strings.Repeat("x", act.Qlen),
		from.Format("2006-01-02"), to.Format("2006-01-02"), act.Cursor)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/transactions?"+vals, nil)
	f, err := transactionFiltersFromRequest(req)
	validType := act.Type == "" || oneOf(act.Type, "INCOME", "EXPENSE", "TRANSFER", "REFUND", "UNCLASSIFIED", "SPENDING")
	validStatus := act.Status == "" || oneOf(act.Status, "CONFIRMED", "NEEDS_REVIEW", "VOIDED")
	validMerch := act.Merch == "" || act.Merch == "none" || act.Merch == "11111111-1111-4111-8111-111111111111"
	validCursor := act.Cursor == "" || act.Cursor == lpValidCursor
	wantValid := act.Limit >= 1 && act.Limit <= 250 && validType && validStatus && validMerch && act.Qlen <= 100 && act.FromOff <= act.ToOff && validCursor
	if wantValid && err != nil {
		return tearhost.Assert("filter-validity", fmt.Sprintf("%s valid but err=%v", vals, err))
	}
	if !wantValid && err == nil {
		return tearhost.Assert("filter-validity", fmt.Sprintf("%s invalid but accepted filters=%#v", vals, f))
	}
	if !wantValid {
		return nil
	}
	if f.Limit != act.Limit || f.Type != act.Type || f.Status != act.Status || f.MerchantID != act.Merch || len(f.Search) != act.Qlen {
		return tearhost.Assert("filter-validity", fmt.Sprintf("%s parsed=%#v", vals, f))
	}
	wantSpan := time.Duration(act.ToOff-act.FromOff+1) * 24 * time.Hour
	if f.Start == nil || f.End == nil || f.End.Sub(*f.Start) != wantSpan {
		return tearhost.Assert("filter-validity", fmt.Sprintf("%s span wrong", vals))
	}
	return nil
}

func lpQuickProp(act lpAction) error {
	freq := make([]quickRow, len(act.Freq))
	for i, r := range act.Freq {
		freq[i] = quickRow{Description: r.Description, Amount: r.Amount, Type: r.Type, CategoryID: r.CategoryID, AccountID: r.AccountID}
	}
	hist := make([]quickRow, len(act.Hist))
	for i, r := range act.Hist {
		hist[i] = quickRow{Description: r.Description, Amount: r.Amount, Type: r.Type, CategoryID: r.CategoryID, AccountID: r.AccountID}
	}
	got := buildQuickSuggestions(freq, hist)
	if len(got.Frequent) > 5 || len(got.RecentCategories) > 6 || len(got.DescriptionMap) > 50 {
		return tearhost.Assert("quickprop-caps", fmt.Sprintf("frequent=%d cats=%d map=%d", len(got.Frequent), len(got.RecentCategories), len(got.DescriptionMap)))
	}
	type grp struct {
		key   string
		count int
		first int
	}
	groups := map[string]*grp{}
	for i, r := range freq {
		key := normalizeDescription(r.Description)
		amt := normalizeQuickAmount(r.Amount)
		if key == "" || amt == "" {
			continue
		}
		gk := r.Type + "|" + amt + "|" + key
		if g, ok := groups[gk]; ok {
			g.count++
		} else {
			groups[gk] = &grp{key: gk, count: 1, first: i}
		}
	}
	seen := map[string]bool{}
	prevCount, prevFirst := 1<<30, -1
	for _, f := range got.Frequent {
		if f.Description != collapseSpaces(f.Description) || f.Description == "" {
			return tearhost.Assert("quickprop-normalized", fmt.Sprintf("desc=%q", f.Description))
		}
		if f.Amount == "" || strings.Contains(f.Amount, ".") || f.Amount != strings.TrimSpace(f.Amount) {
			return tearhost.Assert("quickprop-normalized", fmt.Sprintf("amount=%q", f.Amount))
		}
		gk := f.Type + "|" + f.Amount + "|" + normalizeDescription(f.Description)
		g, ok := groups[gk]
		if !ok || seen[gk] {
			return tearhost.Assert("quickprop-grouping", fmt.Sprintf("entry=%#v group missing or duplicate", f))
		}
		seen[gk] = true
		if g.count > prevCount || (g.count == prevCount && g.first < prevFirst) {
			return tearhost.Assert("quickprop-order", fmt.Sprintf("order broken at %q counts/firsts out of sequence", f.Description))
		}
		prevCount, prevFirst = g.count, g.first
	}
	if len(got.Frequent) != min(5, len(groups)) {
		return tearhost.Assert("quickprop-grouping", fmt.Sprintf("frequent=%d want min(5,%d groups)", len(got.Frequent), len(groups)))
	}
	catSeen := map[string]bool{}
	for _, c := range got.RecentCategories {
		if c == "" || catSeen[c] {
			return tearhost.Assert("quickprop-categories", fmt.Sprintf("bad recent category %q", c))
		}
		catSeen[c] = true
		found := false
		for _, r := range hist {
			if r.CategoryID == c {
				found = true
			}
		}
		if !found {
			return tearhost.Assert("quickprop-categories", fmt.Sprintf("recent category %q not in history", c))
		}
	}
	for k, v := range got.DescriptionMap {
		if k != normalizeDescription(k) || v == "" {
			return tearhost.Assert("quickprop-descmap", fmt.Sprintf("key=%q val=%q", k, v))
		}
		found := false
		for _, r := range hist {
			if normalizeDescription(r.Description) == k && r.CategoryID == v {
				found = true
			}
		}
		if !found {
			return tearhost.Assert("quickprop-descmap", fmt.Sprintf("map %q->%q not backed by history", k, v))
		}
	}
	return nil
}

func lpEditParse(a *lpApp, act lpAction) error {
	if act.ValKind == "empty-obj" {
		_, err := parseEditBody([]byte(`{}`))
		if err == nil {
			return tearhost.Assert("editparse-code", "empty object accepted")
		}
		var ee editError
		if !asEditError(err, &ee) || ee.code != codeEmptyEdit {
			return tearhost.Assert("editparse-code", fmt.Sprintf("empty object err=%v", err))
		}
		return nil
	}
	var raw string
	switch act.ValKind {
	case "valid":
		raw = lpValidValue(a, act.Field)
	case "blank":
		raw = `"  "`
	case "null":
		raw = `null`
	case "number":
		raw = `3`
	case "uuid":
		raw = `"` + a.catOwn + `"`
	case "bad-uuid":
		raw = `"nope"`
	case "date-ok":
		raw = `"2026-08-01"`
	case "date-bad":
		raw = `"01/08/2026"`
	case "amount21":
		raw = `"100000000000000000000"`
	case "long":
		switch act.Field {
		case "description":
			raw = `"` + strings.Repeat("x", 501) + `"`
		case "merchantName":
			raw = `"` + strings.Repeat("x", 161) + `"`
		case "note":
			raw = `"` + strings.Repeat("x", 2001) + `"`
		default:
			raw = `"` + strings.Repeat("x", 161) + `"`
		}
	default:
		raw = `"x"`
	}
	body := `{` + lpQuote(act.Field) + `:` + raw + `}`
	_, err := parseEditBody([]byte(body))
	want := lpWantEditCode(act)
	if want == "" {
		if err != nil {
			return tearhost.Assert("editparse-code", fmt.Sprintf("field=%s kind=%s valid but err=%v body=%s", act.Field, act.ValKind, err, body))
		}
		return nil
	}
	var ee editError
	if err == nil || !asEditError(err, &ee) {
		return tearhost.Assert("editparse-code", fmt.Sprintf("field=%s kind=%s want %s err=%v", act.Field, act.ValKind, want, err))
	}
	if ee.code != want {
		return tearhost.Assert("editparse-code", fmt.Sprintf("field=%s kind=%s code=%s want=%s", act.Field, act.ValKind, ee.code, want))
	}
	return nil
}

func lpQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func asEditError(err error, target *editError) bool {
	type causer interface{ Unwrap() error }
	for err != nil {
		if ee, ok := err.(editError); ok {
			*target = ee
			return true
		}
		if c, ok := err.(causer); ok {
			err = c.Unwrap()
			continue
		}
		return false
	}
	return false
}

func lpValidValue(a *lpApp, field string) string {
	switch field {
	case "categoryId":
		return `"` + a.catOwn + `"`
	case "accountId":
		return `"` + a.acctOwn + `"`
	case "description":
		return `"Halo"`
	case "note":
		return `"catatan"`
	case "merchantName":
		return `"Toko"`
	case "amount":
		return `"25000"`
	case "transactionDate":
		return `"2026-08-01"`
	}
	return `"x"`
}

func lpWantEditCode(act lpAction) string {
	if lockedEditFields[act.Field] {
		return codeLockedField
	}
	switch act.Field {
	case "categoryId", "accountId", "description", "note", "merchantName", "amount", "transactionDate":
	default:
		return codeUnknownField
	}
	switch act.Field {
	case "description", "merchantName":
		switch act.ValKind {
		case "blank", "null", "number", "long":
			return codeInvalidField
		}
	case "amount":
		switch act.ValKind {
		case "blank", "null":
			return codeInvalidAmount
		case "number":
			return codeInvalidField
		}
	case "transactionDate":
		switch act.ValKind {
		case "blank", "null", "date-bad", "long", "uuid", "bad-uuid", "amount21":
			return codeInvalidDate
		case "number":
			return codeInvalidField
		}
	case "categoryId", "accountId":
		switch act.ValKind {
		case "bad-uuid", "number", "long", "date-bad", "date-ok", "amount21":
			return codeInvalidField
		}
	case "note":
		if act.ValKind == "long" || act.ValKind == "number" {
			return codeInvalidField
		}
	}
	return ""
}

var _ = http.MethodGet
