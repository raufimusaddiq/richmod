package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var rdmCounter atomic.Int64

type rdmApp struct {
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	foreignHH string
	foreignUs string
	category  string
	foreignCt string
	account   string
	wealthInv string
	wealthAst string
	foreignWl string

	mu         sync.Mutex
	txIDs      []string
	txKind     map[string]string
	proposalTx map[string]string
	cases      []rdmCaseSeed
	dispute    *rdmDisputeSeed
	term       *rdmTermSeed
	raceHHs    []string
}

type rdmCaseSeed struct {
	caseID, itemID, obsID, sourceID string
}

type rdmDisputeSeed struct {
	household, user, document, source, proposal, evidence, original, category, chatSource string
	stagedTx, stagedItem, stagedReq                                                       string
}

type rdmTermSeed struct {
	obsID, wealthID, itemID, sourceID, caseID string
	obsStatus                                 string
}

type rdmState struct {
	EvidenceFloor int `json:"evidenceFloor"`
}

func rdmDBURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func rdmOpen(ctx tearhost.Ctx) (any, error) {
	cfg, err := pgxpool.ParseConfig(rdmDBURL())
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	a := &rdmApp{ctx: context.Background(), pool: pool, txKind: map[string]string{}, proposalTx: map[string]string{}}
	trial := testsupport.NewTrial(ctx, "rd-status")
	a.household = a.insertHousehold(trial.Household)
	a.user = a.insertUser(trial.Prefix + "-owner")
	a.foreignHH = a.insertHousehold(trial.Household + "-foreign")
	a.foreignUs = a.insertUser(trial.Prefix + "-foreign")
	a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user)
	a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.foreignHH, a.foreignUs)
	a.category = a.insertCategory(a.household, "Makanan", "food")
	a.foreignCt = a.insertCategory(a.foreignHH, "Transport", "transport")
	a.account = a.insertAccount(a.household)
	a.wealthInv = a.insertWealth(a.household, "Investment asset", "ASSET", "MUTUAL_FUND", "INVESTMENT")
	a.wealthAst = a.insertWealth(a.household, "Gold asset", "ASSET", "GOLD", "OTHER")
	a.foreignWl = a.insertWealth(a.foreignHH, "Foreign wealth", "ASSET", "MUTUAL_FUND", "INVESTMENT")
	return a, nil
}

func rdmClose(app any) error {
	app.(*rdmApp).pool.Close()
	return nil
}

func (a *rdmApp) stamp() string {
	return fmt.Sprintf("%d-%d", testsupport.UniqueStamp(), rdmCounter.Add(1))
}

func (a *rdmApp) exec(sql string, args ...any) {
	if _, err := a.pool.Exec(a.ctx, sql, args...); err != nil {
		panic(err)
	}
}

func (a *rdmApp) insertHousehold(name string) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, name).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertUser(emailPrefix string) string {
	var id string
	email := fmt.Sprintf("%s-%s@example.test", emailPrefix, a.stamp())
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, email).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertCategory(hh, name, slug string) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, hh, name, slug+a.stamp()).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertAccount(hh string) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Model bank','BANK','FULL_LEDGER') RETURNING id`, hh).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertWealth(hh, name, side, kind, role string) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,$2,$3,$4,$5) RETURNING id`, hh, name, side, kind, role).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertSource(hh, status string) string {
	stamp := a.stamp()
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,$4) RETURNING id`, hh, "src-"+stamp, []byte("src-"+stamp), status).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertTx(hh, typ, status string, amount int64, at time.Time, merchant, accountID string) string {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,account_id,confirmed_at,voided_at)
		VALUES($1,$2,$3,$4,'IDR',$5,$6,NULLIF($7,'')::uuid,CASE WHEN $3='CONFIRMED' THEN now() END,CASE WHEN $3='VOIDED' THEN now() END) RETURNING id`,
		hh, typ, status, amount, at, merchant, accountID).Scan(&id)
	if err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertProposal(hh, source, typ, status string, amount int64, at time.Time, meta string) string {
	var id string
	key := "row-" + a.stamp()
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json)
		VALUES($1,$2,$3,$4,$5,'IDR',$6,0.9,$7,$8::jsonb) RETURNING id`, hh, source, key, typ, amount, at, status, meta).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertEvidence(txID, source, typ, meta string) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,$3,$4::jsonb) RETURNING id`, txID, source, typ, meta).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) seedTx(hh, typ, status, propStatus string, amount int64, at time.Time, merchant, accountID, propMeta, decision string, withItem bool) string {
	sourceStatus := "PROCESSED"
	if status == "NEEDS_REVIEW" {
		sourceStatus = "NEEDS_REVIEW"
	}
	source := a.insertSource(hh, sourceStatus)
	txID := a.insertTx(hh, typ, status, amount, at, merchant, accountID)
	prop := a.insertProposal(hh, source, typ, propStatus, amount, at, propMeta)
	meta := fmt.Sprintf(`{"proposal_id":%q}`, prop)
	a.insertEvidence(txID, source, "TRANSACTION_SCREENSHOT", meta)
	if hh == a.household {
		a.mu.Lock()
		a.txIDs = append(a.txIDs, txID)
		a.txKind[txID] = typ
		a.proposalTx[prop] = txID
		a.mu.Unlock()
	}
	if withItem {
		a.insertItemTx(hh, txID, decision)
	}
	return txID
}

func (a *rdmApp) insertItemTx(hh, txID, decision string) string {
	var id string
	if decision == "" {
		decision = `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}`
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, hh, txID, decision).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertRequest(itemID, hh, txID, kind, status, convState string) (string, string) {
	var req string
	var txArg any
	if txID != "" {
		txArg = txID
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,$4,$5) RETURNING id`, itemID, hh, txArg, kind, status).Scan(&req); err != nil {
		panic(err)
	}
	if convState != "" {
		a.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, req, convState)
	}
	return req, itemID
}

func (a *rdmApp) insertAttachment(hh string) string {
	stamp := a.stamp()
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',10,1,1,$3) RETURNING id`, hh, []byte(stamp), stamp+".png").Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) insertSalaryEvent(hh, txID, period, status string) string {
	stamp := a.stamp()
	var sourceTx string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, hh, "salary-"+stamp, []byte(stamp)).Scan(&sourceTx); err != nil {
		panic(err)
	}
	var salarySource string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture employer '||$3,'fixture employer '||$3,false) ON CONFLICT (household_id,normalized_employer) WHERE active DO UPDATE SET updated_at=now() RETURNING id`, hh, a.user, stamp).Scan(&salarySource); err != nil {
		panic(err)
	}
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,currency,transaction_id,status,source_event_id) VALUES($1,$2,to_date($3,'YYYY-MM'),current_date,10000,'IDR',$4,$5,$6) RETURNING id`, salarySource, hh, period, txID, status, sourceTx).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func (a *rdmApp) inTx(run func(pgx.Tx) error) error {
	tx, err := a.pool.Begin(a.ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(a.ctx)
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit(a.ctx)
}

func (a *rdmApp) code(sql string, args ...any) string {
	var v string
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&v); err != nil {
		panic(err)
	}
	return v
}

func (a *rdmApp) txStatus(id string) string {
	return a.code(`SELECT status FROM transaction WHERE id=$1`, id)
}

func (a *rdmApp) countWhere(sql string, args ...any) int {
	var n int
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&n); err != nil {
		panic(err)
	}
	return n
}

func (a *rdmApp) txSnapshot() map[string]string {
	a.mu.Lock()
	ids := append([]string(nil), a.txIDs...)
	a.mu.Unlock()
	out := map[string]string{}
	for _, id := range ids {
		out[id] = a.txStatus(id)
	}
	return out
}

func (a *rdmApp) txAt(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.txIDs) {
		return ""
	}
	return a.txIDs[i]
}

func (a *rdmApp) txCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.txIDs)
}

func (a *rdmApp) evidenceCount(hh string) int {
	return a.countWhere(`SELECT count(*) FROM transaction_evidence te JOIN transaction t ON t.id=te.transaction_id WHERE t.household_id=$1`, hh)
}

func rdmStatuses() []any {
	return []any{"NEEDS_REVIEW", "CONFIRMED", "VOIDED"}
}

func rdmPriorDecision(targets ...string) string {
	quoted := make([]string, len(targets))
	for i, t := range targets {
		quoted[i] = fmt.Sprintf("%q", t)
	}
	return fmt.Sprintf(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"knownFacts":{"prior_match_transaction_ids":[%s]}}`, strings.Join(quoted, ","))
}

func rdmRefusedBy(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		return false
	}
	if constraint == "" {
		return strings.Contains(pgErr.Message, "illegal transaction status transition") || pgErr.ConstraintName == "transaction_active_merge_target" || pgErr.ConstraintName == "transaction_revive_requires_merge_reversal" || pgErr.ConstraintName == "transaction_confirmed_salary_event"
	}
	return pgErr.ConstraintName == constraint
}

func (a *rdmApp) stampPeriod() string {
	st := a.stamp()
	n := 0
	for _, c := range st {
		if c >= '0' && c <= '9' {
			n = n*10 + int(c-'0')
		}
	}
	return fmt.Sprintf("2026-%02d", n%12+1)
}
