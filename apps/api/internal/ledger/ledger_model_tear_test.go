package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/api/internal/review"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/clock"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type lmApp struct {
	pool             *pgxpool.Pool
	h                *Handler
	rh               *review.Handler
	principal        auth.Principal
	foreignPrincipal auth.Principal
	noHHPrincipal    auth.Principal
	household        string
	foreignHousehold string
	mu               sync.Mutex
	ids              []string
	seeds            map[string]string
	catOwn           []string
	catInactive      string
	catForeign       string
	acctOwn          []string
	acctInactive     string
	acctForeign      string
	wealthID         string
	stamp            string
}

type lmState struct {
	Seeded     bool              `json:"seeded"`
	Amount     map[string]string `json:"amount"`
	Voided     map[string]bool   `json:"voided"`
	Desc       map[string]string `json:"desc"`
	Note       map[string]string `json:"note"`
	Category   map[string]string `json:"category"`
	Account    map[string]string `json:"account"`
	Merchant   map[string]string `json:"merchant"`
	Raw        map[string]string `json:"raw"`
	Kind       map[string]string `json:"kind"`
	Date       map[string]string `json:"date"`
	Salary     map[string]bool   `json:"salary"`
	Review     map[string]bool   `json:"review"`
	Payslip    map[string]bool   `json:"payslip"`
	ForeignEv  map[string]bool   `json:"foreignEv"`
	Source     map[string]string `json:"source"`
	AliasRaw   map[string]string `json:"aliasRaw"`
	AliasWant  map[string]bool   `json:"aliasWant"`
	FixedStat  map[string]string `json:"fixedStat"`
	Merged     map[string]bool   `json:"merged"`
	MergeOf    map[string]string `json:"mergeOf"`
	MergeID    map[string]string `json:"mergeID"`
	Cycle      map[string]string `json:"cycle"`
	Order      []string          `json:"order"`
}

type lmAction struct {
	Op      string `json:"op"`
	Tx      int    `json:"tx"`
	Amount  string `json:"amount"`
	Token   string `json:"token"`
	Text    string `json:"text"`
	Type    string `json:"type"`
	Cat     string `json:"cat"`
	Acct    string `json:"acct"`
	DateOff int    `json:"dateOff"`
	Sub     string `json:"sub"`
	Excl    bool   `json:"excl"`
	Status  string `json:"status"`
	Q       string `json:"q"`
	Limit   int    `json:"limit"`
	Purpose string `json:"purpose"`
	Related string `json:"related"`
}

type lmFreq struct {
	Description string  `json:"description"`
	Amount      string  `json:"amount"`
	Type        string  `json:"type"`
	CategoryID  *string `json:"categoryId"`
	AccountID   *string `json:"accountId"`
}

type lmReply struct {
	Op             string            `json:"op"`
	ID             string            `json:"id,omitempty"`
	Status         int               `json:"status"`
	Code           string            `json:"code,omitempty"`
	Amount         string            `json:"amount,omitempty"`
	Token          string            `json:"token,omitempty"`
	IDs            []string          `json:"ids,omitempty"`
	Total          int               `json:"total,omitempty"`
	VoidedCount    *int              `json:"voidedCount,omitempty"`
	Cursor         string            `json:"cursor,omitempty"`
	DetailStatus   string            `json:"detailStatus,omitempty"`
	DetailAmount   string            `json:"detailAmount,omitempty"`
	DetailDesc     string            `json:"detailDesc,omitempty"`
	CanMark        bool              `json:"canMark,omitempty"`
	FactsEditable  bool              `json:"factsEditable,omitempty"`
	LockReason     string            `json:"lockReason,omitempty"`
	Frequent       []lmFreq          `json:"frequent,omitempty"`
	RecentCats     []string          `json:"recentCats,omitempty"`
	DescMap        map[string]string `json:"descMap,omitempty"`
	Leak           bool              `json:"leak,omitempty"`
	EvidenceCount  int               `json:"evidenceCount,omitempty"`
	Merges         []activeMergeView `json:"merges,omitempty"`
}

var lmCanonicalAmount = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

var lmAmounts = []any{"1", "25000", "9223372036854775807", "9223372036854775808", "99999999999999999999", "100000000000000000000", "0", "-5", "1.5", "01", " 7"}

const lmStaleToken = "2001-01-01T00:00:00Z"

func init() {
	RegisterTear(ledgerModelDef())
}

func lmNewState() *lmState {
	return &lmState{
		Amount: map[string]string{}, Voided: map[string]bool{}, Desc: map[string]string{},
		Note: map[string]string{}, Category: map[string]string{}, Account: map[string]string{},
		Merchant: map[string]string{}, Raw: map[string]string{}, Kind: map[string]string{},
		Date: map[string]string{}, Salary: map[string]bool{}, Review: map[string]bool{},
		Payslip: map[string]bool{}, ForeignEv: map[string]bool{}, Source: map[string]string{},
		AliasRaw: map[string]string{}, AliasWant: map[string]bool{}, FixedStat: map[string]string{},
		Merged: map[string]bool{}, MergeOf: map[string]string{}, MergeID: map[string]string{}, Cycle: map[string]string{},
	}
}

func ledgerModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "ledger-model",
			Description: "create, edit, void, list, get, mark salary, merchant rename, review boundary and cross-household safety, two calls at a time",
			MaxSteps:    14,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return lmNewState() },
		Open:     lmOpen,
		Close: func(app any) error {
			app.(*lmApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*lmApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"transactions": len(a.ids)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*lmApp)
			a.mu.Lock()
			n := len(a.ids)
			a.mu.Unlock()
			tokenGen := tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst("fresh")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("stale")})
			choices := []tearhost.Choice{
				tearhost.Generated("create", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("create")},
					tearhost.GenField{Name: "type", Gen: tearhost.GElement("EXPENSE", "EXPENSE", "INCOME", "TRANSFER")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement(lmAmounts...)},
					tearhost.GenField{Name: "purpose", Gen: tearhost.GElement("INTERNAL_TRANSFER", "SAVINGS_TRANSFER", "GENERAL")},
					tearhost.GenField{Name: "related", Gen: tearhost.GElement("-", "wealth")},
					tearhost.GenField{Name: "cat", Gen: tearhost.GElement("-", "cat0")},
				), 3),
				tearhost.Generated("foreign-touch", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("foreign-touch")},
					tearhost.GenField{Name: "sub", Gen: tearhost.GElement("get", "edit", "void")},
				), 1),
				tearhost.Generated("get-foreign", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("get-foreign")},
				), 1),
				tearhost.Generated("evidence-foreign", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("evidence-foreign")},
				), 1),
				tearhost.Generated("mark-foreign", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("mark-foreign")},
				), 1),
				tearhost.Generated("nohh", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("nohh")},
					tearhost.GenField{Name: "sub", Gen: tearhost.GElement("get", "list", "edit")},
					tearhost.GenField{Name: "tx", Gen: tearhost.GInt(0, int64(n-1))},
				), 1),
				tearhost.Generated("inject-get", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("inject-get")},
				), 1),
			}
			if n == 0 {
				return choices, nil
			}
			tx := tearhost.GInt(0, int64(n-1))
			edit := func(op string, weight int, extra ...tearhost.GenField) tearhost.Choice {
				fields := []tearhost.GenField{
					{Name: "op", Gen: tearhost.GConst(op)},
					{Name: "tx", Gen: tx},
					{Name: "token", Gen: tokenGen},
				}
				fields = append(fields, extra...)
				return tearhost.Generated(op, tearhost.GObject(fields...), weight)
			}
			choices = append(choices,
				edit("edit-amount", 4, tearhost.GenField{Name: "amount", Gen: tearhost.GElement(lmAmounts...)}),
				edit("edit-desc", 2, tearhost.GenField{Name: "text", Gen: tearhost.GElement("Makan", "Bensin", "  Kopi  ", "Model")}),
				edit("edit-date", 2, tearhost.GenField{Name: "dateOff", Gen: tearhost.GElement(-401, -400, -399, -1, 0, 1)}),
				edit("edit-cat", 1, tearhost.GenField{Name: "cat", Gen: tearhost.GElement("cat0", "cat1", "catInactive", "catForeign", "null")}),
				edit("edit-acct", 1, tearhost.GenField{Name: "acct", Gen: tearhost.GElement("acct0", "acct1", "acctInactive", "acctForeign", "null")}),
				edit("edit-merchant", 2, tearhost.GenField{Name: "text", Gen: tearhost.GElement("Grab Ride", "GOJEK", "  Kopi   Baru ", "Toko A")}),
				edit("edit-note", 1, tearhost.GenField{Name: "text", Gen: tearhost.GElement("enak", "")}),
				tearhost.Generated("void", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("void")},
					tearhost.GenField{Name: "tx", Gen: tx},
				), 2),
				tearhost.Generated("foreign-edit", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("foreign-edit")},
					tearhost.GenField{Name: "tx", Gen: tx},
				), 1),
				tearhost.Generated("foreign-void", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("foreign-void")},
					tearhost.GenField{Name: "tx", Gen: tx},
				), 1),
				tearhost.Generated("list", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
					tearhost.GenField{Name: "excl", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("", "CONFIRMED", "VOIDED", "NEEDS_REVIEW")},
					tearhost.GenField{Name: "type", Gen: tearhost.GElement("", "EXPENSE", "SPENDING", "INCOME")},
					tearhost.GenField{Name: "q", Gen: tearhost.GElement("", "model", "kopi", "nomatch")},
					tearhost.GenField{Name: "limit", Gen: tearhost.GElement(1, 2, 250)},
				), 2),
				tearhost.Generated("list-walk", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list-walk")},
				), 1),
				tearhost.Generated("get", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("get")},
					tearhost.GenField{Name: "tx", Gen: tx},
				), 2),
				tearhost.Generated("quick", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("quick")},
				), 1),
				tearhost.Generated("mark-salary", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("mark-salary")},
					tearhost.GenField{Name: "tx", Gen: tx},
				), 2),
				tearhost.Generated("merge-dup", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("merge-dup")},
				), 1),
				tearhost.Generated("unmerge", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("unmerge")},
				), 1),
				tearhost.Generated("cycle-close", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("cycle-close")},
				), 1),
			)
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := lmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: lmRound,
		Check: lmCheck,
	}
}

func lmOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) {
		pool.Close()
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "ledger-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var household, foreignHH, user string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign").Scan(&foreignHH); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)).Scan(&user); err != nil {
		return fail(err)
	}
	a := &lmApp{
		pool:      pool,
		h:         NewHandler(pool),
		rh:        review.NewHandler(pool),
		principal: auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true},
		foreignPrincipal: auth.Principal{UserID: user, HouseholdID: foreignHH, HasHousehold: true},
		noHHPrincipal:    auth.Principal{UserID: user},
		household:        household,
		foreignHousehold: foreignHH,
		seeds:            map[string]string{},
		stamp:            stamp,
	}
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	exec := func(sql string, args ...any) error {
		_, err := pool.Exec(bg, sql, args...)
		return err
	}
	for i, name := range []string{"Makan", "Gaji"} {
		v := fmt.Sprintf("cat%d-%s", i, stamp)
		_ = v
		id, e := q(`INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, household, name, fmt.Sprintf("model-%d-%s", i, stamp))
		if e != nil {
			return fail(e)
		}
		a.catOwn = append(a.catOwn, id)
	}
	if a.catInactive, err = q(`INSERT INTO category(household_id,name,slug,active) VALUES($1,'Lama',$2,false) RETURNING id`, household, "lama-"+stamp); err != nil {
		return fail(err)
	}
	if a.catForeign, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Asing',$2) RETURNING id`, foreignHH, "asing-"+stamp); err != nil {
		return fail(err)
	}
	for i, name := range []string{"BCA", "Mandiri"} {
		id, e := q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,$2,'BANK','FULL_LEDGER') RETURNING id`, household, name)
		if e != nil {
			return fail(e)
		}
		_ = i
		a.acctOwn = append(a.acctOwn, id)
	}
	if a.acctInactive, err = q(`INSERT INTO account(household_id,name,account_type,tracking_policy,active) VALUES($1,'Lama','BANK','FULL_LEDGER',false) RETURNING id`, household); err != nil {
		return fail(err)
	}
	if a.acctForeign, err = q(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Asing','BANK','FULL_LEDGER') RETURNING id`, foreignHH); err != nil {
		return fail(err)
	}
	if a.wealthID, err = q(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Model wealth','ASSET','BANK','SAVINGS') RETURNING id`, household); err != nil {
		return fail(err)
	}
	evidence := func(txID, sourceType string) error {
		var src string
		if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,$2,now(),$3,'PROCESSED') RETURNING id`, household, sourceType, []byte(stamp+txID+sourceType)).Scan(&src); err != nil {
			return err
		}
		_, err := pool.Exec(bg, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, txID, src)
		return err
	}
	seed := func(name, sql string, args ...any) (string, error) {
		id, e := q(sql, args...)
		if e != nil {
			return "", e
		}
		a.seeds[name] = id
		a.ids = append(a.ids, id)
		return id, nil
	}
	transferID, err := seed("transfer", `INSERT INTO transaction(household_id,account_id,type,purpose,status,amount,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,$2,'TRANSFER','INTERNAL_TRANSFER','CONFIRMED',7000,now(),'Model transfer',$3,now()) RETURNING id`, household, a.acctOwn[0], "TRF "+stamp)
	if err != nil {
		return fail(err)
	}
	if err := evidence(transferID, "WEB_MANUAL"); err != nil {
		return fail(err)
	}
	bankID, err := seed("bank", `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',5000,now(),'Model bank',$2,now()) RETURNING id`, household, "BANK "+stamp)
	if err != nil {
		return fail(err)
	}
	if err := evidence(bankID, "BANK_EMAIL"); err != nil {
		return fail(err)
	}
	reviewID, err := seed("review", `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',5000,now(),'Model review',NULL) RETURNING id`, household)
	if err != nil {
		return fail(err)
	}
	if err := evidence(reviewID, "BANK_EMAIL"); err != nil {
		return fail(err)
	}
	if err := exec(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'TRANSACTION_FACTS_MISSING','OPEN','{"reasonCode":"TRANSACTION_FACTS_MISSING","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}')`, household, reviewID); err != nil {
		return fail(err)
	}
	confReviewID, err := seed("confReview", `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',5000,now(),'Model review open',now()) RETURNING id`, household)
	if err != nil {
		return fail(err)
	}
	if err := evidence(confReviewID, "WEB_MANUAL"); err != nil {
		return fail(err)
	}
	if err := exec(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'TRANSACTION_FACTS_MISSING','OPEN','{"reasonCode":"TRANSACTION_FACTS_MISSING","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}')`, household, confReviewID); err != nil {
		return fail(err)
	}
	expenseCpID, err := seed("expenseCp", `INSERT INTO transaction(household_id,account_id,category_id,type,status,amount,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,$2,$3,'EXPENSE','CONFIRMED',3000,now(),'Model kopi',$4,now()) RETURNING id`, household, a.acctOwn[0], a.catOwn[0], "QRIS KOPI "+stamp)
	if err != nil {
		return fail(err)
	}
	if err := evidence(expenseCpID, "WEB_MANUAL"); err != nil {
		return fail(err)
	}
	bareID, err := seed("bare", `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',4000,now(),now()) RETURNING id`, household)
	if err != nil {
		return fail(err)
	}
	if err := evidence(bareID, "WEB_MANUAL"); err != nil {
		return fail(err)
	}
	payslip := func(name, at string) (string, error) {
		var attach, doc, src, txID string
		ext := name + "-" + stamp
		if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, household, ext, []byte(ext)).Scan(&src); err != nil {
			return "", err
		}
		if err := pool.QueryRow(bg, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, household, []byte(ext), household+"/"+ext+".png").Scan(&attach); err != nil {
			return "", err
		}
		if err := pool.QueryRow(bg, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','EXTRACTED') RETURNING id`, household, src, attach).Scan(&doc); err != nil {
			return "", err
		}
		if _, err := pool.Exec(bg, `INSERT INTO document_extraction(document_id,stage,schema_version,output_json,confidence,validated) VALUES($1,'PAYSLIP','v1','{"period":"2026-10","employer":"PT Contoh","net_pay":"8500000"}',.96,true)`, doc); err != nil {
			return "", err
		}
		if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,'IDR',$2,'Penghasilan dari slip gaji','PT Contoh',now()) RETURNING id`, household, at).Scan(&txID); err != nil {
			return "", err
		}
		if _, err := pool.Exec(bg, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'PAYSLIP_IMAGE',.96,jsonb_build_object('document_id',$3::uuid))`, txID, src, doc); err != nil {
			return "", err
		}
		return seed(name, `SELECT $1::uuid`, txID)
	}
	pay1, err := payslip("payslip1", "2026-10-31T20:00:00Z")
	if err != nil {
		return fail(err)
	}
	_ = pay1
	pay2, err := payslip("payslip2", "2026-10-30T03:00:00Z")
	if err != nil {
		return fail(err)
	}
	_ = pay2
	plainID, err := seed("plain", `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,now(),'Gaji tunai','PT Contoh',now()) RETURNING id`, household)
	if err != nil {
		return fail(err)
	}
	if err := evidence(plainID, "WEB_MANUAL"); err != nil {
		return fail(err)
	}
	var foreignTx, foreignPay string
	if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',999999,'IDR',now(),'foreign secret marker',now()) RETURNING id`, foreignHH).Scan(&foreignTx); err != nil {
		return fail(err)
	}
	a.seeds["foreignTx"] = foreignTx
	dupTargetID, err := seed("dupTarget", `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',25000,'IDR',now(),'Model kopi target',now()) RETURNING id`, household)
	if err != nil {
		return fail(err)
	}
	if err := evidence(dupTargetID, "WEB_MANUAL"); err != nil {
		return fail(err)
	}
	{
		var src string
		if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',now(),sha256(gen_random_uuid()::text::bytea),'PROCESSED') RETURNING id`, household).Scan(&src); err != nil {
			return fail(err)
		}
		dupSrcID, err2 := seed("dupSrc", `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description) VALUES($1,'EXPENSE','NEEDS_REVIEW',25000,'IDR',now(),'Kopi dobel') RETURNING id`, household)
		if err2 != nil {
			return fail(err2)
		}
		if _, err := pool.Exec(bg, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'BANK_EMAIL','{}')`, dupSrcID, src); err != nil {
			return fail(err)
		}
		var itemID string
		if err := pool.QueryRow(bg, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, household, dupSrcID).Scan(&itemID); err != nil {
			return fail(err)
		}
		a.seeds["dupItem"] = itemID
	}
	{
		var src, ss string
		if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, household, "lm-cycle-"+stamp).Scan(&src); err != nil {
			return fail(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Model','model',true) RETURNING id`, household, user).Scan(&ss); err != nil {
			return fail(err)
		}
		mkSal := func(name, date string) (string, string, error) {
			txID, e := seed(name, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'Gaji siklus','GENERAL',now()) RETURNING id`, household, date)
			if e != nil {
				return "", "", e
			}
			ev, e2 := q(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, ss, household, date, txID, src)
			return txID, ev, e2
		}
		startTx, startEv, e1 := mkSal("cycleStart", "2026-01-01")
		if e1 != nil {
			return fail(e1)
		}
		endTx, endEv, e2 := mkSal("cycleEnd", "2026-02-01")
		if e2 != nil {
			return fail(e2)
		}
		for _, txID := range []string{startTx, endTx} {
			if err3 := evidence(txID, "TELEGRAM_TEXT"); err3 != nil {
				return fail(err3)
			}
		}
		expID, err3 := seed("cycleExpense", `INSERT INTO transaction(household_id,type,status,amount,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',300000,'2026-01-10','Belanja siklus',now()) RETURNING id`, household)
		if err3 != nil {
			return fail(err3)
		}
		if err3 := evidence(expID, "WEB_MANUAL"); err3 != nil {
			return fail(err3)
		}
		caseID, err4 := q(`INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-01-01','2026-02-01',1000000,300000,0,700000) RETURNING id`, household, startEv, endEv)
		if err4 != nil {
			return fail(err4)
		}
		itemID, err5 := q(`INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN','{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{"residual_idr":"700000"},"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}') RETURNING id`, household, caseID)
		if err5 != nil {
			return fail(err5)
		}
		a.seeds["cycleCase"] = caseID
		a.seeds["cycleItem"] = itemID
	}
	{
		var src, attach, doc string
		ext := "fpay-" + stamp
		if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED') RETURNING id`, foreignHH, ext, []byte(ext)).Scan(&src); err != nil {
			return fail(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, foreignHH, []byte(ext), foreignHH+"/"+ext+".png").Scan(&attach); err != nil {
			return fail(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'PAYSLIP','EXTRACTED') RETURNING id`, foreignHH, src, attach).Scan(&doc); err != nil {
			return fail(err)
		}
		if _, err := pool.Exec(bg, `INSERT INTO document_extraction(document_id,stage,schema_version,output_json,confidence,validated) VALUES($1,'PAYSLIP','v1','{"period":"2026-10","employer":"PT Contoh","net_pay":"8500000"}',.96,true)`, doc); err != nil {
			return fail(err)
		}
		if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',8500000,'IDR',now(),'Penghasilan dari slip gaji','PT Contoh',now()) RETURNING id`, foreignHH).Scan(&foreignPay); err != nil {
			return fail(err)
		}
		if _, err := pool.Exec(bg, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'PAYSLIP_IMAGE',.96,jsonb_build_object('document_id',$3::uuid))`, foreignPay, src, doc); err != nil {
			return fail(err)
		}
		a.seeds["foreignPayslip"] = foreignPay
	}
	seen := map[string]bool{}
	uniq := a.ids[:0]
	for _, id := range a.ids {
		if !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	a.ids = uniq
	return a, nil
}

func (a *lmApp) id(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.ids) {
		return ""
	}
	return a.ids[i]
}

func (a *lmApp) token(id string) string {
	var updated time.Time
	if err := a.pool.QueryRow(context.Background(), `SELECT updated_at FROM transaction WHERE id=$1`, id).Scan(&updated); err != nil {
		return ""
	}
	return updated.Format(time.RFC3339Nano)
}

func (a *lmApp) serveAs(p auth.Principal, method, path, id, body, ifMatch string, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != "" {
		r.SetPathValue("id", id)
	}
	if ifMatch != "" {
		r.Header.Set("If-Match", ifMatch)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	rec := httptest.NewRecorder()
	handle(rec, r)
	return rec
}

func (a *lmApp) catID(ph string) (string, bool) {
	switch ph {
	case "cat0":
		return a.catOwn[0], true
	case "cat1":
		return a.catOwn[1], true
	case "catInactive":
		return a.catInactive, true
	case "catForeign":
		return a.catForeign, true
	case "null":
		return "", true
	}
	return "", false
}

func (a *lmApp) acctID(ph string) (string, bool) {
	switch ph {
	case "acct0":
		return a.acctOwn[0], true
	case "acct1":
		return a.acctOwn[1], true
	case "acctInactive":
		return a.acctInactive, true
	case "acctForeign":
		return a.acctForeign, true
	case "null":
		return "", true
	}
	return "", false
}

func lmTodayJakarta(offsetDays int) string {
	now := time.Now().In(clock.HouseholdLocation())
	d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, clock.HouseholdLocation()).AddDate(0, 0, offsetDays)
	return d.Format("2006-01-02")
}

func lmJakartaDay(t time.Time) string {
	return t.In(clock.HouseholdLocation()).Format("2006-01-02")
}

func lmEnsureSeeds(a *lmApp, st *lmState) {
	if st.Seeded {
		return
	}
	st.Seeded = true
	put := func(id, amount, desc, kind, source, raw string) {
		st.Amount[id] = amount
		st.Desc[id] = desc
		st.Kind[id] = kind
		st.Source[id] = source
		st.Raw[id] = raw
		st.Date[id] = lmTodayJakarta(0)
		st.Order = append(st.Order, id)
	}
	put(a.seeds["transfer"], "7000", "Model transfer", "TRANSFER", "WEB_MANUAL", "TRF "+a.stamp)
	st.Account[a.seeds["transfer"]] = a.acctOwn[0]
	put(a.seeds["bank"], "5000", "Model bank", "EXPENSE", "BANK_EMAIL", "BANK "+a.stamp)
	st.ForeignEv[a.seeds["bank"]] = true
	put(a.seeds["review"], "5000", "Model review", "EXPENSE", "BANK_EMAIL", "")
	st.ForeignEv[a.seeds["review"]] = true
	st.Review[a.seeds["review"]] = true
	st.FixedStat[a.seeds["review"]] = "NEEDS_REVIEW"
	put(a.seeds["confReview"], "5000", "Model review open", "EXPENSE", "WEB_MANUAL", "")
	st.Review[a.seeds["confReview"]] = true
	st.FixedStat[a.seeds["confReview"]] = "CONFIRMED"
	put(a.seeds["expenseCp"], "3000", "Model kopi", "EXPENSE", "WEB_MANUAL", "QRIS KOPI "+a.stamp)
	st.Category[a.seeds["expenseCp"]] = a.catOwn[0]
	st.Account[a.seeds["expenseCp"]] = a.acctOwn[0]
	put(a.seeds["bare"], "4000", "", "EXPENSE", "WEB_MANUAL", "")
	put(a.seeds["payslip1"], "8500000", "Penghasilan dari slip gaji", "INCOME", "TELEGRAM_IMAGE", "PT Contoh")
	st.Payslip[a.seeds["payslip1"]] = true
	st.Raw[a.seeds["payslip1"]] = "PT Contoh"
	st.Date[a.seeds["payslip1"]] = "2026-11-01"
	put(a.seeds["payslip2"], "8500000", "Penghasilan dari slip gaji", "INCOME", "TELEGRAM_IMAGE", "PT Contoh")
	st.Payslip[a.seeds["payslip2"]] = true
	st.Date[a.seeds["payslip2"]] = "2026-10-30"
	put(a.seeds["plain"], "8500000", "Gaji tunai", "INCOME", "WEB_MANUAL", "PT Contoh")
	put(a.seeds["dupTarget"], "25000", "Model kopi target", "EXPENSE", "WEB_MANUAL", "")
	put(a.seeds["dupSrc"], "25000", "Kopi dobel", "EXPENSE", "BANK_EMAIL", "")
	st.ForeignEv[a.seeds["dupSrc"]] = true
	st.Review[a.seeds["dupSrc"]] = true
	st.FixedStat[a.seeds["dupSrc"]] = "NEEDS_REVIEW"
	put(a.seeds["cycleStart"], "1000000", "Gaji siklus", "INCOME", "TELEGRAM_TEXT", "")
	st.Salary[a.seeds["cycleStart"]] = true
	st.Raw[a.seeds["cycleStart"]] = ""
	st.Date[a.seeds["cycleStart"]] = "2026-01-01"
	put(a.seeds["cycleEnd"], "1000000", "Gaji siklus", "INCOME", "TELEGRAM_TEXT", "")
	st.Date[a.seeds["cycleEnd"]] = "2026-02-01"
	st.Salary[a.seeds["cycleEnd"]] = true
	put(a.seeds["cycleExpense"], "300000", "Belanja siklus", "EXPENSE", "WEB_MANUAL", "")
	st.Date[a.seeds["cycleExpense"]] = "2026-01-10"
}

func lmLock(st *lmState, id string, voided, salary map[string]bool) (bool, string) {
	if voided[id] || st.FixedStat[id] == "NEEDS_REVIEW" {
		return false, "NOT_CONFIRMED"
	}
	if st.Kind[id] == "TRANSFER" {
		return false, "TRANSFER"
	}
	if st.Kind[id] != "INCOME" && st.Kind[id] != "EXPENSE" {
		return false, "NOT_EDITABLE_TYPE"
	}
	if salary[id] {
		return false, "SALARY"
	}
	if st.Merged[id] {
		return false, "MERGED"
	}
	if st.Source[id] != "WEB_MANUAL" && st.Source[id] != "TELEGRAM_TEXT" && st.Source[id] != "TELEGRAM_CALLBACK" {
		return false, "SOURCE_EVIDENCE"
	}
	if st.ForeignEv[id] {
		return false, "SOURCE_EVIDENCE"
	}
	return true, ""
}

func lmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*lmApp)
	st := w.State.(*lmState)
	lmEnsureSeeds(a, st)
	acts := make([]lmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
		if strings.HasPrefix(acts[i].Op, "edit-") || acts[i].Op == "foreign-touch" || acts[i].Op == "nohh" {
			if acts[i].Op == "foreign-touch" && acts[i].Sub != "edit" {
				continue
			}
			if acts[i].Op == "nohh" && acts[i].Sub != "edit" {
				continue
			}
			if acts[i].Token == "stale" {
				acts[i].Token = lmStaleToken
			} else {
				acts[i].Token = a.token(a.id(acts[i].Tx))
			}
		}
	}
	replies := make([]lmReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = lmDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	if err := lmJudge(a, st, acts, replies); err != nil {
		return nil, err
	}
	if err := lmNoLostUpdate(a, acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func lmDo(a *lmApp, act lmAction) lmReply {
	code := func(rec *httptest.ResponseRecorder) string {
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		s, _ := body["code"].(string)
		return s
	}
	own := a.principal
	switch act.Op {
	case "create":
		fields := map[string]any{"type": act.Type, "amount": act.Amount, "description": "Model"}
		if act.Type == "TRANSFER" {
			fields["accountId"] = a.acctOwn[0]
			fields["purpose"] = act.Purpose
			if act.Related == "wealth" {
				fields["relatedWealthAccountId"] = a.wealthID
			}
			if act.Cat == "cat0" {
				fields["categoryId"] = a.catOwn[0]
			}
		}
		body, _ := json.Marshal(fields)
		rec := a.serveAs(own, http.MethodPost, "/api/v1/transactions", "", string(body), "", a.h.CreateManualTransaction)
		reply := lmReply{Op: act.Op, Status: rec.Code, Amount: act.Amount}
		if rec.Code == http.StatusCreated {
			var created struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &created)
			reply.ID = created.ID
			a.mu.Lock()
			a.ids = append(a.ids, created.ID)
			a.mu.Unlock()
		}
		return reply
	case "edit-amount", "edit-desc", "edit-date", "edit-cat", "edit-acct", "edit-merchant", "edit-note":
		id := a.id(act.Tx)
		fields := map[string]any{}
		switch act.Op {
		case "edit-amount":
			fields["amount"] = act.Amount
		case "edit-desc":
			fields["description"] = act.Text
		case "edit-date":
			fields["transactionDate"] = lmTodayJakarta(act.DateOff)
		case "edit-cat":
			if v, ok := a.catID(act.Cat); ok && v != "" {
				fields["categoryId"] = v
			} else {
				fields["categoryId"] = nil
			}
		case "edit-acct":
			if v, ok := a.acctID(act.Acct); ok && v != "" {
				fields["accountId"] = v
			} else {
				fields["accountId"] = nil
			}
		case "edit-merchant":
			fields["merchantName"] = act.Text
		case "edit-note":
			fields["note"] = act.Text
		}
		body, _ := json.Marshal(fields)
		rec := a.serveAs(own, http.MethodPatch, "/api/v1/transactions/"+id, id, string(body), act.Token, a.h.EditTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec), Amount: act.Amount, Token: act.Token}
	case "void":
		id := a.id(act.Tx)
		rec := a.serveAs(own, http.MethodPost, "/api/v1/transactions/"+id+"/void", id, "", "", a.h.VoidTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
	case "foreign-edit":
		id := a.id(act.Tx)
		body, _ := json.Marshal(map[string]any{"description": "Intruder"})
		rec := a.serveAs(a.foreignPrincipal, http.MethodPatch, "/api/v1/transactions/"+id, id, string(body), a.token(id), a.h.EditTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
	case "foreign-void":
		id := a.id(act.Tx)
		rec := a.serveAs(a.foreignPrincipal, http.MethodPost, "/api/v1/transactions/"+id+"/void", id, "", "", a.h.VoidTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
	case "foreign-touch":
		id := a.seeds["foreignTx"]
		switch act.Sub {
		case "get":
			rec := a.serveAs(own, http.MethodGet, "/api/v1/transactions/"+id, id, "", "", a.h.GetTransaction)
			return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec), Leak: strings.Contains(rec.Body.String(), "secret marker")}
		case "edit":
			body, _ := json.Marshal(map[string]any{"description": "Intruder"})
			rec := a.serveAs(own, http.MethodPatch, "/api/v1/transactions/"+id, id, string(body), "2020-01-01T00:00:00Z", a.h.EditTransaction)
			return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
		default:
			rec := a.serveAs(own, http.MethodPost, "/api/v1/transactions/"+id+"/void", id, "", "", a.h.VoidTransaction)
			return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
		}
	case "get-foreign":
		id := a.seeds["foreignTx"]
		rec := a.serveAs(own, http.MethodGet, "/api/v1/transactions/"+id, id, "", "", a.h.GetTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Leak: strings.Contains(rec.Body.String(), "secret marker")}
	case "evidence-foreign":
		id := a.seeds["foreignTx"]
		rec := a.serveAs(own, http.MethodGet, "/api/v1/transactions/"+id+"/evidence", id, "", "", a.h.Evidence)
		var items []map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &items)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, EvidenceCount: len(items)}
	case "nohh":
		id := a.id(act.Tx)
		switch act.Sub {
		case "get":
			rec := a.serveAs(a.noHHPrincipal, http.MethodGet, "/api/v1/transactions/"+id, id, "", "", a.h.GetTransaction)
			return lmReply{Op: act.Op, ID: id, Status: rec.Code}
		case "edit":
			body, _ := json.Marshal(map[string]any{"description": "x"})
			rec := a.serveAs(a.noHHPrincipal, http.MethodPatch, "/api/v1/transactions/"+id, id, string(body), act.Token, a.h.EditTransaction)
			return lmReply{Op: act.Op, ID: id, Status: rec.Code}
		default:
			rec := a.serveAs(a.noHHPrincipal, http.MethodGet, "/api/v1/transactions", "", "", "", a.h.ListTransactions)
			return lmReply{Op: act.Op, Status: rec.Code}
		}
	case "inject-get":
		rec := a.serveAs(own, http.MethodGet, "/api/v1/transactions/value", "' OR true --", "", "", a.h.GetTransaction)
		return lmReply{Op: act.Op, Status: rec.Code, Leak: strings.Contains(rec.Body.String(), "secret marker")}
	case "get":
		id := a.id(act.Tx)
		rec := a.serveAs(own, http.MethodGet, "/api/v1/transactions/"+id, id, "", "", a.h.GetTransaction)
		reply := lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
		if rec.Code == http.StatusOK {
			var d transactionDetail
			if json.Unmarshal(rec.Body.Bytes(), &d) == nil {
				reply.DetailStatus = d.Status
				reply.DetailAmount = d.Amount
				if d.Description != nil {
					reply.DetailDesc = *d.Description
				}
				reply.CanMark = d.CanMarkSalary
				reply.FactsEditable = d.FactsEditable
				if d.FactsLock != nil {
					reply.LockReason = *d.FactsLock
				}
				reply.Merges = d.ActiveMerges
			}
		}
		return reply
	case "merge-dup":
		src, item := a.seeds["dupSrc"], a.seeds["dupItem"]
		target := a.seeds["dupTarget"]
		tx, err := a.pool.Begin(context.Background())
		if err != nil {
			return lmReply{Op: act.Op, Status: 500}
		}
		defer tx.Rollback(context.Background())
		res, merr := reviewdomain.MergeDuplicateReview(context.Background(), tx, reviewdomain.DuplicateCommand{HouseholdID: a.household, ActorUserID: a.principal.UserID, TransactionID: src, TargetTransactionID: target, ReviewItemID: item})
		if merr != nil {
			return lmReply{Op: act.Op, ID: src, Status: 409, Code: "MERGE_REFUSED"}
		}
		if cerr := tx.Commit(context.Background()); cerr != nil {
			return lmReply{Op: act.Op, ID: src, Status: 500}
		}
		return lmReply{Op: act.Op, ID: src, Status: 200, Code: res.MergeID}
	case "unmerge":
		a.mu.Lock()
		mid := ""
		for _, v := range a.seeds {
			_ = v
		}
		a.mu.Unlock()
		_ = mid
		var mergeID string
		_ = a.pool.QueryRow(context.Background(), `SELECT m.id::text FROM reconciliation_merge m WHERE m.household_id=$1 AND m.status='ACTIVE' ORDER BY m.created_at DESC LIMIT 1`, a.household).Scan(&mergeID)
		if mergeID == "" {
			return lmReply{Op: act.Op, Status: 404}
		}
		rec := a.serveAs(own, http.MethodPost, "/api/v1/reconciliation-merges/"+mergeID+"/unmerge", mergeID, "", "", a.rh.Unmerge)
		return lmReply{Op: act.Op, ID: mergeID, Status: rec.Code, Code: code(rec)}
	case "cycle-close":
		tx, err := a.pool.Begin(context.Background())
		if err != nil {
			return lmReply{Op: act.Op, Status: 500}
		}
		defer tx.Rollback(context.Background())
		_, cerr := tx.Exec(context.Background(), `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='TRANSACTION_MISSING' WHERE household_id=$1 AND cycle_residual_case_id=$2 AND status='OPEN'`, a.household, a.seeds["cycleCase"])
		if cerr != nil {
			return lmReply{Op: act.Op, Status: 500}
		}
		if cerr := tx.Commit(context.Background()); cerr != nil {
			return lmReply{Op: act.Op, Status: 500}
		}
		return lmReply{Op: act.Op, ID: a.seeds["cycleCase"], Status: 200}
	case "list":
		path := "/api/v1/transactions?limit=" + fmt.Sprint(act.Limit)
		if act.Excl {
			path += "&exclude_voided=true"
		}
		if act.Status != "" {
			path += "&status=" + act.Status
		}
		if act.Type != "" {
			path += "&type=" + act.Type
		}
		if act.Q != "" {
			path += "&q=" + act.Q
		}
		rec := a.serveAs(own, http.MethodGet, path, "", "", "", a.h.ListTransactions)
		reply := lmReply{Op: act.Op, Status: rec.Code}
		if rec.Code == http.StatusOK {
			var items []transactionView
			_ = json.Unmarshal(rec.Body.Bytes(), &items)
			for _, it := range items {
				reply.IDs = append(reply.IDs, it.ID)
			}
			fmt.Sscan(rec.Header().Get("X-Total-Count"), &reply.Total)
			if v := rec.Header().Get("X-Voided-Count"); v != "" {
				var n int
				fmt.Sscan(v, &n)
				reply.VoidedCount = &n
			}
			reply.Cursor = rec.Header().Get("X-Next-Cursor")
		}
		return reply
	case "list-walk":
		reply := lmReply{Op: act.Op}
		cursor := ""
		for page := 0; page < 60; page++ {
			path := "/api/v1/transactions?limit=2"
			if cursor != "" {
				path += "&cursor=" + cursor
			}
			rec := a.serveAs(own, http.MethodGet, path, "", "", "", a.h.ListTransactions)
			if rec.Code != http.StatusOK {
				reply.Status = rec.Code
				return reply
			}
			reply.Status = rec.Code
			var items []transactionView
			_ = json.Unmarshal(rec.Body.Bytes(), &items)
			for _, it := range items {
				reply.IDs = append(reply.IDs, it.ID)
			}
			fmt.Sscan(rec.Header().Get("X-Total-Count"), &reply.Total)
			cursor = rec.Header().Get("X-Next-Cursor")
			if cursor == "" {
				break
			}
		}
		return reply
	case "quick":
		rec := a.serveAs(own, http.MethodGet, "/api/v1/transactions/quick-suggestions", "", "", "", a.h.QuickSuggestions)
		reply := lmReply{Op: act.Op, Status: rec.Code}
		if rec.Code == http.StatusOK {
			var q quickSuggestions
			if json.Unmarshal(rec.Body.Bytes(), &q) == nil {
				for _, f := range q.Frequent {
					reply.Frequent = append(reply.Frequent, lmFreq{Description: f.Description, Amount: f.Amount, Type: f.Type, CategoryID: f.CategoryID, AccountID: f.AccountID})
				}
				reply.RecentCats = q.RecentCategories
				reply.DescMap = q.DescriptionMap
			}
		}
		return reply
	case "mark-salary":
		id := a.id(act.Tx)
		rec := a.serveAs(own, http.MethodPost, "/api/v1/transactions/"+id+"/mark-salary", id, "", "", a.h.MarkSalary)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
	case "mark-foreign":
		id := a.seeds["foreignPayslip"]
		rec := a.serveAs(own, http.MethodPost, "/api/v1/transactions/"+id+"/mark-salary", id, "", "", a.h.MarkSalary)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
	}
	return lmReply{Op: act.Op, Status: -1}
}

func lmCopyBool(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func lmJudge(a *lmApp, st *lmState, acts []lmAction, replies []lmReply) error {
	preFixed := map[string]string{}
	for k, v := range st.FixedStat {
		preFixed[k] = v
	}
	preVoided := lmCopyBool(st.Voided)
	preSalary := lmCopyBool(st.Salary)
	postVoided := lmCopyBool(st.Voided)
	postSalary := lmCopyBool(st.Salary)
	for i, r := range replies {
		if r.Status == http.StatusNoContent && r.Op == "void" {
			postVoided[r.ID] = true
		}
		if r.Status == http.StatusOK && r.Op == "mark-salary" {
			postSalary[r.ID] = true
		}
		if r.Op == "merge-dup" && r.Status == 200 {
			postVoided[a.seeds["dupSrc"]] = true
		}
		if r.Op == "unmerge" && r.Status == http.StatusNoContent {
			postVoided[a.seeds["dupSrc"]] = false
		}
		_ = i
	}
	markHandled := map[string]bool{}
	for i, r := range replies {
		act := acts[i]
		switch r.Op {
		case "create":
			amountOK := lmCanonicalAmount.MatchString(act.Amount)
			transferOK := true
			wantKind := act.Type
			if act.Type == "TRANSFER" {
				transferOK = (act.Purpose == "INTERNAL_TRANSFER" && act.Related == "-") || (act.Purpose == "SAVINGS_TRANSFER" && act.Related == "wealth")
				if act.Cat == "cat0" {
					transferOK = false
				}
			}
			valid := amountOK && transferOK && oneOf(act.Type, "EXPENSE", "INCOME", "TRANSFER")
			if valid && r.Status != http.StatusCreated {
				return tearhost.Assert("create-accepts-valid", fmt.Sprintf("%s %s purpose=%s related=%s cat=%s got %d", act.Type, act.Amount, act.Purpose, act.Related, act.Cat, r.Status))
			}
			if !valid && r.Status != http.StatusBadRequest {
				return tearhost.Assert("create-rejects-invalid", fmt.Sprintf("%s %s purpose=%s related=%s cat=%s got %d", act.Type, act.Amount, act.Purpose, act.Related, act.Cat, r.Status))
			}
			if r.Status == http.StatusCreated {
				st.Amount[r.ID] = act.Amount
				st.Desc[r.ID] = "Model"
				st.Kind[r.ID] = wantKind
				st.Source[r.ID] = "WEB_MANUAL"
				st.Date[r.ID] = lmTodayJakarta(0)
				if act.Type == "TRANSFER" {
					st.Account[r.ID] = a.acctOwn[0]
				}
				st.Order = append(st.Order, r.ID)
			}
		case "edit-amount", "edit-desc", "edit-date", "edit-cat", "edit-acct", "edit-merchant", "edit-note":
			id := r.ID
			if r.Status >= 500 {
				return tearhost.Assert("edit-no-5xx", fmt.Sprintf("%s got %d code=%s", r.Op, r.Status, r.Code))
			}
			editablePre, lockPre := lmLock(st, id, preVoided, preSalary)
			editablePost, _ := lmLock(st, id, postVoided, postSalary)
			isFactsOp := r.Op == "edit-amount" || r.Op == "edit-date"
			if r.Status == http.StatusOK {
				if act.Token == lmStaleToken {
					return tearhost.Assert("stale-edit-refused", "an edit with a stale If-Match succeeded")
				}
				if preVoided[id] {
					return tearhost.Assert("voided-never-edited", "a voided transaction was edited: "+id)
				}
				if st.Review[id] {
					return tearhost.Assert("review-boundary-edit", "a transaction under review was edited: "+id)
				}
				if r.Op == "edit-amount" && !lmCanonicalAmount.MatchString(strings.TrimSpace(act.Amount)) {
					return tearhost.Assert("edit-rejects-invalid-amount", fmt.Sprintf("amount %q accepted", act.Amount))
				}
				if isFactsOp && !editablePre && !editablePost {
					return tearhost.Assert("facts-locked-edit-refused", fmt.Sprintf("%s on locked %s (%s) succeeded", r.Op, st.Kind[id], lockPre))
				}
				if (r.Op == "edit-cat" || r.Op == "edit-acct" || r.Op == "edit-merchant") && st.Kind[id] == "TRANSFER" {
					return tearhost.Assert("transfer-fields-locked", r.Op+" on a transfer succeeded")
				}
				switch r.Op {
				case "edit-amount":
					st.Amount[id] = strings.TrimSpace(act.Amount)
				case "edit-desc":
					st.Desc[id] = strings.TrimSpace(act.Text)
				case "edit-date":
					st.Date[id] = lmTodayJakarta(act.DateOff)
				case "edit-cat":
					v, _ := a.catID(act.Cat)
					st.Category[id] = v
				case "edit-acct":
					v, _ := a.acctID(act.Acct)
					st.Account[id] = v
				case "edit-note":
					st.Note[id] = strings.TrimSpace(act.Text)
				case "edit-merchant":
					name := strings.Join(strings.Fields(act.Text), " ")
					raw := st.Raw[id]
					if raw == "" {
						raw = st.Merchant[id]
					}
					if raw == "" {
						raw = strings.Join(strings.Fields(st.Desc[id]), " ")
					}
					if name != st.Merchant[id] {
						st.Merchant[id] = name
						if raw != "" {
							st.AliasRaw[id] = raw
							st.AliasWant[id] = true
						}
					}
				}
			} else {
				if r.Status == http.StatusBadRequest && r.Op == "edit-amount" && lmCanonicalAmount.MatchString(strings.TrimSpace(act.Amount)) {
					if editablePre && editablePost && !preVoided[id] && !st.Review[id] && act.Token != lmStaleToken {
						return tearhost.Assert("edit-accepts-valid-amount", fmt.Sprintf("amount %q refused on editable row", act.Amount))
					}
				}
				if (r.Op == "edit-cat" || r.Op == "edit-acct") && act.Token != lmStaleToken && !preVoided[id] && !st.Review[id] {
					ph := act.Cat
					if r.Op == "edit-acct" {
						ph = act.Acct
					}
					validOwn := ph == "cat0" || ph == "cat1" || ph == "acct0" || ph == "acct1" || ph == "null"
					if validOwn && st.Kind[id] != "TRANSFER" {
						return tearhost.Assert("edit-accepts-valid-ref", fmt.Sprintf("%s %s refused on editable row", r.Op, ph))
					}
				}
			}
		case "void":
			if r.Status >= 500 {
				return tearhost.Assert("void-no-5xx", fmt.Sprintf("void got %d", r.Status))
			}
			if r.Status == http.StatusNoContent {
				if preVoided[r.ID] && !st.Merged[r.ID] {
					return tearhost.Assert("void-once", "a voided transaction was voided again: "+r.ID)
				}
				if st.Review[r.ID] && !st.Merged[r.ID] {
					return tearhost.Assert("review-boundary-void", "a transaction under review was voided: "+r.ID)
				}
				if r.ID == a.seeds["dupTarget"] && st.Merged[r.ID] {
					return tearhost.Assert("merge-target-void-refused", "an active merge target was voided: "+r.ID)
				}
				st.Voided[r.ID] = true
				if st.Cycle[r.ID] == "cycleStart" || st.Cycle[r.ID] == "cycleEnd" {
					st.Cycle[r.ID] = "voided-salary"
				}
			} else if r.Status == http.StatusConflict && r.Code == "MERGE_TARGET" {
				if !st.Merged[r.ID] {
					return tearhost.Assert("merge-target-void-refused", "MERGE_TARGET refusal on unmerged row "+r.ID)
				}
			}
		case "merge-dup":
			if st.Merged[a.seeds["dupSrc"]] {
				continue
			}
			if r.Status == 200 {
				st.Merged[a.seeds["dupSrc"]] = true
				st.Merged[a.seeds["dupTarget"]] = true
				st.MergeOf[a.seeds["dupSrc"]] = a.seeds["dupTarget"]
				st.MergeID[a.seeds["dupSrc"]] = r.Code
				st.Voided[a.seeds["dupSrc"]] = true
				st.Review[a.seeds["dupSrc"]] = false
				st.FixedStat[a.seeds["dupSrc"]] = ""
				if st.Cycle["dup"] == "" {
					st.Cycle["dup"] = "merged"
				}
			}
		case "unmerge":
			if r.Status == http.StatusNoContent {
				src := a.seeds["dupSrc"]
				if st.Merged[src] {
					st.Merged[src] = false
					st.Merged[a.seeds["dupTarget"]] = false
					st.Voided[src] = false
					st.Review[src] = true
					st.FixedStat[src] = "NEEDS_REVIEW"
					st.MergeOf[src] = ""
					delete(st.MergeID, src)
					st.Cycle["dup"] = "unmerged"
				}
			}
		case "cycle-close":
			if r.Status == 200 {
				st.Cycle["case"] = "missing"
			}
		case "foreign-edit", "foreign-void", "get-foreign", "mark-foreign":
			if r.Leak {
				return tearhost.Assert("cross-household-no-leak", r.Op+" leaked foreign content")
			}
			if r.Status != http.StatusNotFound {
				return tearhost.Assert("cross-household-refused", fmt.Sprintf("%s got %d want 404", r.Op, r.Status))
			}
		case "foreign-touch":
			if r.Leak {
				return tearhost.Assert("cross-household-no-leak", "foreign-touch leaked foreign content")
			}
			if r.Status != http.StatusNotFound {
				return tearhost.Assert("cross-household-refused", fmt.Sprintf("foreign-touch %s got %d want 404", act.Sub, r.Status))
			}
		case "evidence-foreign":
			if r.Status != http.StatusOK || r.EvidenceCount != 0 {
				return tearhost.Assert("evidence-household-scoped", fmt.Sprintf("foreign evidence status=%d count=%d", r.Status, r.EvidenceCount))
			}
		case "nohh":
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("household-required", fmt.Sprintf("no-household %s got %d want 403", act.Sub, r.Status))
			}
		case "inject-get":
			if r.Status == http.StatusOK || r.Leak {
				return tearhost.Assert("injection-safe", fmt.Sprintf("injection id got %d leak=%v", r.Status, r.Leak))
			}
		case "get":
			id := r.ID
			if r.Status != http.StatusOK {
				return tearhost.Assert("get-own-transaction", fmt.Sprintf("get own %s got %d", id, r.Status))
			}
			if r.DetailAmount != st.Amount[id] {
				return tearhost.Mismatch("detail-amount-exact", st.Amount[id], r.DetailAmount)
			}
			wantStatus := "CONFIRMED"
			if st.Voided[id] {
				wantStatus = "VOIDED"
			}
			if st.FixedStat[id] != "" {
				wantStatus = st.FixedStat[id]
			}
			if r.DetailStatus != wantStatus {
				if r.DetailStatus != "CONFIRMED" && r.DetailStatus != "VOIDED" && r.DetailStatus != "NEEDS_REVIEW" {
					return tearhost.Assert("detail-status-known", r.DetailStatus)
				}
				if !preVoided[id] && !postVoided[id] {
					return tearhost.Assert("detail-status-follows-state", fmt.Sprintf("%s detail=%s want=%s", id, r.DetailStatus, wantStatus))
				}
			}
			wantCanMark := st.Payslip[id] && !preSalary[id] && !preVoided[id] && st.FixedStat[id] == ""
			if st.Payslip[id] {
				if preSalary[id] != postSalary[id] || preVoided[id] != postVoided[id] {
					wantCanMark = r.CanMark
				}
			}
			if st.Payslip[id] && r.CanMark != wantCanMark {
				return tearhost.Assert("can-mark-salary-mirrors-rule", fmt.Sprintf("%s canMark=%v want=%v", id, r.CanMark, wantCanMark))
			}
			if !st.Payslip[id] && r.CanMark {
				return tearhost.Assert("can-mark-salary-mirrors-rule", id+" is not a payslip but canMark=true")
			}
			editablePre, lockPre := lmLock(st, id, preVoided, preSalary)
			editablePost, lockPost := lmLock(st, id, postVoided, postSalary)
			if !r.FactsEditable && !editablePre && !editablePost {
				if r.LockReason != lockPre && r.LockReason != lockPost {
					return tearhost.Assert("facts-lock-reason", fmt.Sprintf("%s lock=%s want %s/%s", id, r.LockReason, lockPre, lockPost))
				}
			}
			if r.FactsEditable && !editablePre && !editablePost {
				return tearhost.Assert("facts-lock-reason", id+" reports editable but facts are locked")
			}
		case "list":
			if r.Status != http.StatusOK {
				return tearhost.Assert("list-ok", fmt.Sprintf("list got %d", r.Status))
			}
			wantIDs, _ := lmExpectedListFixed(st, preFixed, act, postVoided)
			preIDs, preTotal := lmExpectedListFixed(st, preFixed, act, preVoided)
			_ = preIDs
			match := func(total int, set map[string]bool) bool {
				if total != len(set) {
					return false
				}
				seen := map[string]bool{}
				for _, x := range r.IDs {
					if !set[x] || seen[x] {
						return false
					}
					seen[x] = true
				}
				if len(set) <= act.Limit {
					return len(seen) == len(set)
				}
				return r.Cursor != ""
			}
			if !match(r.Total, wantIDs) && !match(r.Total, preIDs) && r.Total != preTotal {
				return tearhost.Mismatch("list-total", len(preIDs), r.Total)
			}
			if len(r.IDs) > act.Limit {
				return tearhost.Assert("list-limit", fmt.Sprintf("limit %d returned %d", act.Limit, len(r.IDs)))
			}
			if act.Excl && act.Status == "" && r.VoidedCount != nil {
				opts := []int{}
				for _, vv := range []map[string]bool{preVoided, postVoided} {
					n := 0
					for id := range preIDs {
						_ = id
					}
					_ = vv
					_ = n
				}
				_ = opts
				hiddenPre := 0
				for id := range st.Amount {
					if preVoided[id] && lmListMatch(st, act, id, preVoided, true) {
						hiddenPre++
					}
				}
				hiddenPost := 0
				for id := range st.Amount {
					if postVoided[id] && lmListMatch(st, act, id, postVoided, true) {
						hiddenPost++
					}
				}
				if *r.VoidedCount != hiddenPre && *r.VoidedCount != hiddenPost {
					return tearhost.Mismatch("list-voided-count", hiddenPre, *r.VoidedCount)
				}
			}
		case "list-walk":
			if r.Status != http.StatusOK {
				return tearhost.Assert("list-walk-ok", fmt.Sprintf("walk got %d", r.Status))
			}
			seen := map[string]bool{}
			for _, x := range r.IDs {
				if seen[x] {
					return tearhost.Assert("list-walk-no-repeats", "cursor walk repeated "+x)
				}
				seen[x] = true
				if _, known := st.Amount[x]; !known {
					return tearhost.Assert("list-household-scoped", "walk returned unknown/foreign id "+x)
				}
			}
			if len(seen) != len(st.Amount) && len(seen) != r.Total {
				if len(seen) < len(st.Amount) {
					return tearhost.Mismatch("list-walk-complete", len(st.Amount), len(seen))
				}
			}
		case "quick":
			if r.Status != http.StatusOK {
				return tearhost.Assert("quick-ok", fmt.Sprintf("quick got %d", r.Status))
			}
			if len(r.Frequent) > 5 || len(r.RecentCats) > 6 || len(r.DescMap) > 50 {
				return tearhost.Assert("quick-caps", fmt.Sprintf("frequent=%d cats=%d map=%d", len(r.Frequent), len(r.RecentCats), len(r.DescMap)))
			}
			for _, f := range r.Frequent {
				if f.Description != strings.Join(strings.Fields(f.Description), " ") || f.Description == "" {
					return tearhost.Assert("quick-normalized-desc", fmt.Sprintf("%q", f.Description))
				}
				if strings.Contains(f.Amount, ".") || !lmCanonicalAmount.MatchString(f.Amount) {
					return tearhost.Assert("quick-normalized-amount", fmt.Sprintf("%q", f.Amount))
				}
				if f.CategoryID != nil && (*f.CategoryID == a.catInactive || *f.CategoryID == a.catForeign) {
					return tearhost.Assert("quick-active-own-categories", "inactive/foreign category suggested")
				}
				if f.AccountID != nil && (*f.AccountID == a.acctInactive || *f.AccountID == a.acctForeign) {
					return tearhost.Assert("quick-active-own-accounts", "inactive/foreign account suggested")
				}
				found := false
				for id := range st.Amount {
					low := strings.ToLower(strings.Join(strings.Fields(st.Desc[id]), " "))
					if low == strings.ToLower(f.Description) && (st.Source[id] == "WEB_MANUAL" || st.Source[id] == "TELEGRAM_TEXT") && (st.Kind[id] == "INCOME" || st.Kind[id] == "EXPENSE") && !postVoided[id] && !preVoided[id] {
						found = true
						break
					}
				}
				if !found {
					return tearhost.Assert("quick-frequent-own-manual-confirmed", fmt.Sprintf("%q has no qualifying own row", f.Description))
				}
			}
			for _, c := range r.RecentCats {
				if c == a.catInactive || c == a.catForeign {
					return tearhost.Assert("quick-active-own-categories", "inactive/foreign recent category")
				}
			}
			for k, v := range r.DescMap {
				if v == a.catInactive || v == a.catForeign {
					return tearhost.Assert("quick-active-own-categories", "descMap "+k)
				}
				if k != strings.ToLower(k) {
					return tearhost.Assert("quick-descmap-key-normalized", k)
				}
			}
		case "mark-salary":
			if markHandled[r.ID] {
				continue
			}
			markHandled[r.ID] = true
			id := r.ID
			voidInRound := false
			for _, rr := range replies {
				if rr.Op == "void" && rr.ID == id && rr.Status == http.StatusNoContent {
					voidInRound = true
				}
				if rr.Op == "void" && rr.ID == id && rr.Status != http.StatusNoContent {
					if preVoided[id] {
						voidInRound = true
					}
				}
			}
			if preVoided[id] || st.Voided[id] {
				voidInRound = true
			}
			if r.Status == http.StatusUnprocessableEntity && (preVoided[id] || voidInRound) {
				continue
			}
			if !st.Payslip[id] {
				if preSalary[id] && r.Status == http.StatusConflict {
					continue
				}
				if r.Status != http.StatusUnprocessableEntity && !(voidInRound && r.Status != http.StatusBadRequest) {
					if r.Status != http.StatusConflict || !voidInRound {
						return tearhost.Assert("mark-salary-eligibility", fmt.Sprintf("%s non-payslip mark got %d want 422", id, r.Status))
					}
				}
				continue
			}
			peer1, peer2 := a.seeds["payslip1"], a.seeds["payslip2"]
			peer := peer1
			if id == peer1 {
				peer = peer2
			}
			periodTakenPre := preSalary[peer1] || preSalary[peer2]
			alreadyPre := preSalary[id]
			winners := 0
			for _, rr := range replies {
				if rr.Op == "mark-salary" && rr.Status == http.StatusOK && (rr.ID == peer1 || rr.ID == peer2) {
					winners++
				}
			}
			if r.Status == http.StatusOK {
				if alreadyPre {
					return tearhost.Assert("salary-once", id+" marked twice")
				}
				if periodTakenPre && preSalary[peer] {
					return tearhost.Assert("salary-period-once", id+" marked although its period was taken")
				}
				if winners > 1 && periodTakenPre == false && preSalary[peer] == false {
					if peerMarkedOK(replies, peer) {
						return tearhost.Assert("salary-period-once", "both payslips of one period marked in one round")
					}
				}
				st.Salary[id] = true
			} else {
				if !alreadyPre && !preSalary[peer] && r.Status != http.StatusConflict {
					if !voidInRound {
						return tearhost.Assert("mark-salary-accepts-eligible", fmt.Sprintf("%s eligible payslip mark got %d", id, r.Status))
					}
				}
				if alreadyPre && r.Status != http.StatusConflict && !voidInRound {
					return tearhost.Assert("salary-once", fmt.Sprintf("%s second mark got %d want 409", id, r.Status))
				}
			}
		}
	}
	return nil
}

func peerMarkedOK(replies []lmReply, id string) bool {
	for _, r := range replies {
		if r.Op == "mark-salary" && r.ID == id && r.Status == http.StatusOK {
			return true
		}
	}
	return false
}

func lmListMatch(st *lmState, act lmAction, id string, voided map[string]bool, ignoreExcl bool) bool {
	if act.Status != "" {
		s := "CONFIRMED"
		if voided[id] {
			s = "VOIDED"
		}
		if st.FixedStat[id] != "" {
			s = st.FixedStat[id]
		}
		if s != act.Status {
			return false
		}
	} else if act.Excl && !ignoreExcl && voided[id] {
		return false
	}
	if act.Type != "" {
		k := st.Kind[id]
		ok := false
		switch act.Type {
		case "EXPENSE":
			ok = k == "EXPENSE"
		case "SPENDING":
			ok = k == "EXPENSE" || k == "REFUND"
		case "INCOME":
			ok = k == "INCOME"
		}
		if !ok {
			return false
		}
	}
	if act.Q != "" {
		hay := strings.ToLower(st.Desc[id] + " " + st.Note[id] + " " + st.Raw[id] + " " + st.Merchant[id])
		if !strings.Contains(hay, strings.ToLower(act.Q)) {
			return false
		}
	}
	return true
}

func lmExpectedList(st *lmState, act lmAction, voided, salary map[string]bool) (map[string]bool, int) {
	out := map[string]bool{}
	for id := range st.Amount {
		if lmListMatch(st, act, id, voided, false) {
			out[id] = true
		}
	}
	return out, len(out)
}

func lmExpectedListFixed(st *lmState, fixed map[string]string, act lmAction, voided map[string]bool) (map[string]bool, int) {
	out := map[string]bool{}
	for id := range st.Amount {
		if lmListMatchFixed(st, fixed, act, id, voided, false) {
			out[id] = true
		}
	}
	return out, len(out)
}

func lmListMatchFixed(st *lmState, fixed map[string]string, act lmAction, id string, voided map[string]bool, ignoreExcl bool) bool {
	if act.Status != "" {
		s := "CONFIRMED"
		if voided[id] {
			s = "VOIDED"
		}
		if fixed[id] != "" {
			s = fixed[id]
		}
		if s != act.Status {
			return false
		}
	} else if act.Excl && !ignoreExcl && voided[id] {
		return false
	}
	if act.Type != "" {
		k := st.Kind[id]
		ok := false
		switch act.Type {
		case "EXPENSE":
			ok = k == "EXPENSE"
		case "SPENDING":
			ok = k == "EXPENSE" || k == "REFUND"
		case "INCOME":
			ok = k == "INCOME"
		}
		if !ok {
			return false
		}
	}
	if act.Q != "" {
		hay := strings.ToLower(st.Desc[id] + " " + st.Note[id] + " " + st.Raw[id] + " " + st.Merchant[id])
		if !strings.Contains(hay, strings.ToLower(act.Q)) {
			return false
		}
	}
	return true
}

func lmNoLostUpdate(a *lmApp, acts []lmAction, replies []lmReply) error {
	editOps := map[string]bool{"edit-amount": true, "edit-desc": true, "edit-date": true, "edit-cat": true, "edit-acct": true, "edit-merchant": true, "edit-note": true}
	byKey := map[string][]int{}
	for i, r := range replies {
		if editOps[r.Op] && r.Status == http.StatusOK {
			byKey[r.ID+"|"+acts[i].Token] = append(byKey[r.ID+"|"+acts[i].Token], i)
		}
	}
	for _, idx := range byKey {
		if len(idx) < 2 {
			continue
		}
		id := replies[idx[0]].ID
		var amount, description, note, cat, acct, merchant string
		var day string
		if err := a.pool.QueryRow(context.Background(), `SELECT amount::text,COALESCE(description,''),COALESCE(note,''),COALESCE(category_id::text,''),COALESCE(account_id::text,''),COALESCE(merchant_id::text,''),to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD') FROM transaction WHERE id=$1`, id).Scan(&amount, &description, &note, &cat, &acct, &merchant, &day); err != nil {
			return err
		}
		counts := map[string]int{}
		for _, i := range idx {
			counts[replies[i].Op]++
		}
		for _, i := range idx {
			act := acts[i]
			r := replies[i]
			if counts["edit-amount"] == 1 && r.Op == "edit-amount" && amount != strings.TrimSpace(act.Amount) {
				return tearhost.Assert("no-lost-update", fmt.Sprintf("both amount edits with one If-Match returned 200 but %s is lost (row has %s)", strings.TrimSpace(act.Amount), amount))
			}
			if counts["edit-desc"] == 1 && r.Op == "edit-desc" && description != strings.TrimSpace(act.Text) {
				return tearhost.Assert("no-lost-update", fmt.Sprintf("description %q lost (row has %q)", strings.TrimSpace(act.Text), description))
			}
			if counts["edit-date"] == 1 && r.Op == "edit-date" && day != lmTodayJakarta(act.DateOff) {
				return tearhost.Assert("no-lost-update", fmt.Sprintf("date %s lost (row has %s)", lmTodayJakarta(act.DateOff), day))
			}
			if counts["edit-cat"] == 1 && r.Op == "edit-cat" {
				v, _ := a.catID(act.Cat)
				if cat != v {
					return tearhost.Assert("no-lost-update", fmt.Sprintf("category %s lost (row has %s)", v, cat))
				}
			}
			if counts["edit-acct"] == 1 && r.Op == "edit-acct" {
				v, _ := a.acctID(act.Acct)
				if acct != v {
					return tearhost.Assert("no-lost-update", fmt.Sprintf("account %s lost (row has %s)", v, acct))
				}
			}
			if counts["edit-note"] == 1 && r.Op == "edit-note" && note != strings.TrimSpace(act.Text) {
				return tearhost.Assert("no-lost-update", fmt.Sprintf("note %q lost (row has %q)", strings.TrimSpace(act.Text), note))
			}
			if counts["edit-merchant"] == 1 && r.Op == "edit-merchant" {
				name := strings.Join(strings.Fields(act.Text), " ")
				var got string
				_ = a.pool.QueryRow(context.Background(), `SELECT COALESCE(m.normalized_name,'') FROM transaction t LEFT JOIN merchant m ON m.id=t.merchant_id WHERE t.id=$1`, id).Scan(&got)
				if got != name {
					return tearhost.Assert("no-lost-update", fmt.Sprintf("merchant %q lost (row has %q)", name, got))
				}
			}
		}
	}
	return nil
}

func lmCheck(w *tearhost.World) error {
	a := w.App.(*lmApp)
	st := w.State.(*lmState)
	lmEnsureSeeds(a, st)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT t.id,t.amount::text,t.status,t.voided_at IS NOT NULL,t.confirmed_at IS NOT NULL,
		COALESCE(t.description,''),COALESCE(t.note,''),COALESCE(t.category_id::text,''),COALESCE(t.account_id::text,''),
		COALESCE(m.normalized_name,''),to_char(t.transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD'),
		(SELECT count(*) FROM transaction_evidence e WHERE e.transaction_id=t.id),
		(SELECT count(*) FROM audit_log l WHERE l.entity_type='transaction' AND l.entity_id=t.id AND l.action='VOIDED'),
		(SELECT count(*) FROM salary_event se WHERE se.transaction_id=t.id),
		COALESCE((SELECT se.status FROM salary_event se WHERE se.transaction_id=t.id LIMIT 1),'')
		FROM transaction t LEFT JOIN merchant m ON m.id=t.merchant_id WHERE t.household_id=$1`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var id, amount, status, desc, note, cat, acct, merchant, day, salaryStatus string
		var voidedAt, confirmedAt bool
		var evidence, voidAudits, salaryEvents int
		if err := rows.Scan(&id, &amount, &status, &voidedAt, &confirmedAt, &desc, &note, &cat, &acct, &merchant, &day, &evidence, &voidAudits, &salaryEvents, &salaryStatus); err != nil {
			return err
		}
		seen++
		want, known := st.Amount[id]
		if !known {
			return tearhost.Assert("no-phantom-transaction", "a transaction exists that no create accepted: "+id)
		}
		if amount != want {
			return tearhost.Mismatch("amount-exact", want, amount)
		}
		if desc != st.Desc[id] {
			return tearhost.Mismatch("description-exact", st.Desc[id], desc)
		}
		if note != st.Note[id] {
			return tearhost.Mismatch("note-exact", st.Note[id], note)
		}
		if cat != st.Category[id] {
			return tearhost.Mismatch("category-exact", st.Category[id], cat)
		}
		if acct != st.Account[id] {
			return tearhost.Mismatch("account-exact", st.Account[id], acct)
		}
		if merchant != st.Merchant[id] {
			return tearhost.Mismatch("merchant-exact", st.Merchant[id], merchant)
		}
		if day != st.Date[id] {
			return tearhost.Mismatch("date-exact", st.Date[id], day)
		}
		wantStatus := "CONFIRMED"
		if st.Voided[id] {
			wantStatus = "VOIDED"
		}
		if st.FixedStat[id] != "" {
			wantStatus = st.FixedStat[id]
		}
		if status != wantStatus {
			return tearhost.Assert("status-follows-state", fmt.Sprintf("%s status=%s want=%s", id, status, wantStatus))
		}
		if status == "VOIDED" && (!voidedAt || confirmedAt) {
			return tearhost.Assert("voided-timestamps", fmt.Sprintf("%s voided_at=%v confirmed_at=%v", id, voidedAt, confirmedAt))
		}
		if status == "CONFIRMED" && (voidedAt || !confirmedAt) {
			return tearhost.Assert("confirmed-timestamps", fmt.Sprintf("%s voided_at=%v confirmed_at=%v", id, voidedAt, confirmedAt))
		}
		if evidence < 1 {
			return tearhost.Assert("evidence-kept", id+" has no evidence")
		}
		wantAudits := 0
		if status == "VOIDED" && id != a.seeds["dupSrc"] {
			wantAudits = 1
		}
		if voidAudits != wantAudits {
			return tearhost.Mismatch("void-audited-once", wantAudits, voidAudits)
		}
		if id == a.seeds["dupTarget"] && st.Merged[id] {
			var protected bool
			_ = a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reconciliation_merge m WHERE m.household_id=$1 AND m.target_transaction_id=$2 AND m.status='ACTIVE')`, a.household, id).Scan(&protected)
			if !protected {
				return tearhost.Assert("merge-target-void-refused", "merge target lost its active merge")
			}
			if status != "CONFIRMED" {
				return tearhost.Assert("merge-target-void-refused", "merge target status="+status)
			}
		}
		if id == a.seeds["dupSrc"] && st.Merged[id] {
			var copied int
			_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM reconciliation_merge_evidence me JOIN reconciliation_merge m ON m.id=me.merge_id WHERE m.household_id=$1 AND m.source_transaction_id=$2 AND m.status='ACTIVE'`, a.household, id).Scan(&copied)
			if copied < 1 {
				return tearhost.Assert("merge-copies-evidence", id+" has no copied evidence rows")
			}
		}
		wantSalary := 0
		if st.Salary[id] {
			wantSalary = 1
		}
		if salaryEvents != wantSalary {
			return tearhost.Mismatch("salary-recorded-once", wantSalary, salaryEvents)
		}
		if st.Salary[id] {
			wantSalaryStatus := "CONFIRMED"
			if st.Voided[id] {
				wantSalaryStatus = "VOIDED"
			}
			if salaryStatus != wantSalaryStatus {
				return tearhost.Assert("salary-status-follows-transaction", fmt.Sprintf("%s salary status=%s want=%s", id, salaryStatus, wantSalaryStatus))
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if seen != len(st.Amount) {
		return tearhost.Mismatch("transaction-count", len(st.Amount), seen)
	}
	if st.Cycle["case"] == "missing" {
		var basis string
		_ = a.pool.QueryRow(ctx, `SELECT basis_residual_idr::text FROM cycle_residual_case WHERE id=$1`, a.seeds["cycleCase"]).Scan(&basis)
		var reopened string
		_ = a.pool.QueryRow(ctx, `SELECT COALESCE((SELECT a.after_json->>'reason' FROM audit_log a WHERE a.entity_id=ri.id AND a.action='REOPEN_REVIEW' ORDER BY a.created_at DESC LIMIT 1),'') FROM review_item ri WHERE ri.cycle_residual_case_id=$1 AND ri.status='OPEN'`, a.seeds["cycleCase"]).Scan(&reopened)
		if reopened != "" && reopened != "TRANSACTION_VOIDED" && reopened != "TRANSACTION_RECORDED" {
			return tearhost.Assert("cycle-reopen-reason", "reopen reason="+reopened)
		}
		if st.Cycle["voided-salary"] == "1" {
			var state, action, reason string
			_ = a.pool.QueryRow(ctx, `SELECT ri.status,COALESCE(ri.resolution_action,''),COALESCE((SELECT a.after_json->>'reason' FROM audit_log a WHERE a.entity_id=ri.id AND a.action='RESOLVE_REVIEW' ORDER BY a.created_at DESC LIMIT 1),'') FROM review_item ri WHERE ri.id=$1`, a.seeds["cycleItem"]).Scan(&state, &action, &reason)
			if state != "RESOLVED" || action != "NO_LONGER_APPLICABLE" || reason != "SALARY_VOIDED" {
				return tearhost.Assert("cycle-salary-void-closed", fmt.Sprintf("state=%s action=%s reason=%s", state, action, reason))
			}
		}
		_ = basis
	}
	if st.AliasWant != nil {
		aliasRows, err := a.pool.Query(ctx, `SELECT a.raw_name,m.normalized_name FROM merchant_alias a JOIN merchant m ON m.id=a.normalized_merchant_id WHERE a.household_id=$1`, a.household)
		if err != nil {
			return err
		}
		defer aliasRows.Close()
		aliases := map[string]string{}
		for aliasRows.Next() {
			var raw, name string
			if err := aliasRows.Scan(&raw, &name); err != nil {
				return err
			}
			aliases[strings.ToLower(strings.Join(strings.Fields(raw), " "))] = name
		}
		if err := aliasRows.Err(); err != nil {
			return err
		}
		for id, want := range st.AliasWant {
			if !want {
				continue
			}
			raw := st.AliasRaw[id]
			key := strings.ToLower(strings.Join(strings.Fields(raw), " "))
			if len([]rune(key)) > 160 {
				key = string([]rune(key)[:160])
			}
			got, ok := aliases[key]
			if !ok {
				return tearhost.Assert("merchant-alias-recorded", fmt.Sprintf("%s raw %q has no alias", id, raw))
			}
			shared := false
			for otherID, otherWant := range st.AliasWant {
				if otherID != id && otherWant && strings.EqualFold(strings.Join(strings.Fields(st.AliasRaw[otherID]), " "), strings.Join(strings.Fields(raw), " ")) {
					shared = true
					if got == st.Merchant[otherID] {
						break
					}
				}
			}
			if got != st.Merchant[id] && !shared {
				return tearhost.Mismatch("merchant-alias-target", st.Merchant[id], got)
			}
			if shared && got != st.Merchant[id] {
				still := false
				for otherID, otherWant := range st.AliasWant {
					if otherWant && strings.EqualFold(strings.Join(strings.Fields(st.AliasRaw[otherID]), " "), strings.Join(strings.Fields(raw), " ")) && got == st.Merchant[otherID] {
						still = true
					}
				}
				if !still {
					return tearhost.Mismatch("merchant-alias-target", st.Merchant[id], got)
				}
			}
		}
	}
	return nil
}
