package review

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type rcApp struct {
	pool        *pgxpool.Pool
	h           *Handler
	mu          sync.Mutex
	household   string
	household2  string
	user        string
	user2       string
	user3       string
	category    string
	categories  []string
	wealth      string
	wealth2     string
	foreignCat  string
	inactiveCat string
	foreignItem string
	foreignTx   string
	account     string
	prefix      string
	stamp       int64
	items       []rcItem
	pageIDs     []string
}

type rcItem struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	SubjectID string `json:"subjectId,omitempty"`
	SourceID  string `json:"sourceId,omitempty"`
}

type rcState struct {
	Resolved    map[string]bool `json:"resolved"`
	WealthDone  bool            `json:"wealthDone"`
	BankIgnored bool            `json:"bankIgnored"`
	FinPartial  bool            `json:"finPartial"`
	FinDone     bool            `json:"finDone"`
	CycleDone   bool            `json:"cycleDone"`
	Reopened    map[string]bool `json:"reopened"`
}

type rcAction struct {
	Op     string `json:"op"`
	Item   int    `json:"item"`
	Actor  int    `json:"actor"`
	Action string `json:"action"`
	Pick   string `json:"pick"`
	Amount string `json:"amount"`
	Row    int    `json:"row"`
}

type rcReply struct {
	Op     string `json:"op"`
	Item   int    `json:"item"`
	Kind   string `json:"kind"`
	Status int    `json:"status"`
	Count  int    `json:"count,omitempty"`
	Dec    int    `json:"dec,omitempty"`
	Body   string `json:"body,omitempty"`
}

func init() { RegisterTear(rcModelDef()) }

func rcModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "review-canonical-model", Description: "Inbox list offers/counts and canonical Resolve lanes stay executable-only",
			MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2,
		},
		NewState: func() any { return &rcState{Resolved: map[string]bool{}, Reopened: map[string]bool{}} },
		Open:     rcOpen,
		Close: func(app any) error {
			app.(*rcApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*rcApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"items": len(a.items)})
			return b
		},
		Choices: rcChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rcRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rcRound,
		Check: rcCheck,
	}
}

func rcOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "review-canonical")
	app := &rcApp{pool: pool, h: NewHandler(pool), prefix: trial.Prefix, stamp: trial.Stamp}
	fail := func(e error) (any, error) { pool.Close(); return nil, e }
	var household, household2, user, user2, user3, category string
	if e := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-c1").Scan(&household); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-c2").Scan(&household2); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'C1','unused') RETURNING id`, fmt.Sprintf("%s-c1@example.test", trial.Prefix)).Scan(&user); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'C2','unused') RETURNING id`, fmt.Sprintf("%s-c2@example.test", trial.Prefix)).Scan(&user2); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'C3','unused') RETURNING id`, fmt.Sprintf("%s-c3@example.test", trial.Prefix)).Scan(&user3); e != nil {
		return fail(e)
	}
	if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); e != nil {
		return fail(e)
	}
	if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, household, user2); e != nil {
		return fail(e)
	}
	if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household2, user3); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,'MainCat',$2) RETURNING id`, household, fmt.Sprintf("maincat-%d", trial.Stamp)).Scan(&category); e != nil {
		return fail(e)
	}
	app.household, app.household2, app.user, app.user2, app.user3, app.category = household, household2, user, user2, user3, category
	for _, name := range []string{"CatB", "CatC", "CatD", "CatForeignUnused"} {
		var cid string
		slug := fmt.Sprintf("%s-%d", strings.ToLower(name), trial.Stamp)
		if e := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, household, name, slug).Scan(&cid); e != nil {
			return fail(e)
		}
		app.categories = append(app.categories, cid)
	}
	var foreignCat string
	if e := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,'ForeignCat',$2) RETURNING id`, household2, fmt.Sprintf("foreigncat-%d", trial.Stamp)).Scan(&foreignCat); e != nil {
		return fail(e)
	}
	app.foreignCat = foreignCat
	app.categories = append(app.categories, category)
	var inactiveCat string
	if e := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug,active) VALUES($1,'InactiveCat',$2,false) RETURNING id`, household, fmt.Sprintf("inactivecat-%d", trial.Stamp)).Scan(&inactiveCat); e != nil {
		return fail(e)
	}
	app.inactiveCat = inactiveCat
	if e := app.seed(bg); e != nil {
		return fail(e)
	}
	return app, nil
}

func (a *rcApp) source(ctx context.Context, kind, status string) (string, error) {
	a.stamp++
	var id string
	err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,$2,$3,now(),$4,$5) RETURNING id`, a.household, kind, fmt.Sprintf("%s-%d-%s", a.prefix, a.stamp, kind), []byte(fmt.Sprintf("%s-%d", a.prefix, a.stamp)), status).Scan(&id)
	return id, err
}

func (a *rcApp) seed(ctx context.Context) error {
	at := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	addTx := func(decision, reviewType string) (rcItem, error) {
		var tx, item string
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',1000,'IDR',$2) RETURNING id`, a.household, at).Scan(&tx); err != nil {
			return rcItem{}, err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, a.household, tx, reviewType, decision).Scan(&item); err != nil {
			return rcItem{}, err
		}
		return rcItem{ID: item, Kind: "tx", SubjectID: tx}, nil
	}
	if it, err := addTx(`{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","knownFacts":{"merchant":"Toko"},"missingFacts":["category"],"allowedActions":["COMPLETE_BANK_FACTS","SET_WEALTH_ACCOUNT","CONFIRM_REVIEW","IGNORE"]}`, "AMBIGUOUS_CATEGORY"); err != nil {
		return err
	} else {
		a.items = append(a.items, it)
	}
	if it, err := addTx(`{"version":1,"reasonCode":"DOCUMENT_EXTRACTION_LOW_CONFIDENCE","knownFacts":{},"missingFacts":[],"allowedActions":["REPROCESS_DOCUMENT","IGNORE"]}`, "DOCUMENT_EXTRACTION_LOW_CONFIDENCE"); err != nil {
		return err
	} else {
		a.items = append(a.items, it)
	}
	{
		src, err := a.source(ctx, "BANK_EMAIL", "NEEDS_REVIEW")
		if err != nil {
			return err
		}
		var item string
		dec := `{"version":1,"reasonCode":"DOCUMENT_EXTRACTION_LOW_CONFIDENCE","knownFacts":{},"missingFacts":["amount"],"allowedActions":["COMPLETE_BANK_FACTS","IGNORE"]}`
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'DOCUMENT_EXTRACTION_LOW_CONFIDENCE','OPEN',$3::jsonb) RETURNING id`, a.household, src, dec).Scan(&item); err != nil {
			return err
		}
		a.items = append(a.items, rcItem{ID: item, Kind: "bank", SourceID: src})
	}
	{
		src, err := a.source(ctx, "TELEGRAM_IMAGE", "NEEDS_REVIEW")
		if err != nil {
			return err
		}
		var att, doc, obs, item, wealth string
		if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, a.household, []byte(src), a.household+"/"+src+".png").Scan(&att); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'WEALTH_OBSERVATION','NEEDS_REVIEW') RETURNING id`, a.household, src, att).Scan(&doc); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO wealth_observation(household_id,document_id,institution,account_hint,observed_value_idr) VALUES($1,$2,'Bibit','Reksadana',42700000) RETURNING id`, a.household, doc).Scan(&obs); err != nil {
			return err
		}
		dec := `{"version":1,"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","knownFacts":{},"missingFacts":["wealth_snapshot_confirmation"],"allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}`
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN',$3::jsonb) RETURNING id`, a.household, obs, dec).Scan(&item); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Reksadana','Bibit','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, a.household).Scan(&wealth); err != nil {
			return err
		}
		a.wealth = wealth
		a.items = append(a.items, rcItem{ID: item, Kind: "wealth", SubjectID: obs, SourceID: src})
	}
	{
		src, err := a.source(ctx, "FINANCIAL_EMAIL", "NEEDS_REVIEW")
		if err != nil {
			return err
		}
		var acct, wacct, obs, item, fsrc string
		if err := a.pool.QueryRow(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Bank Jago','BANK','FULL_LEDGER') RETURNING id`, a.household).Scan(&acct); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Bibit Growth','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, a.household).Scan(&wacct); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Provider','provider@example.test',ARRAY['CASH_MOVEMENT'],'ACTIVE',$2) RETURNING id`, a.household, a.user).Scan(&fsrc); err != nil {
			return err
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO financial_email_event(source_event_id,financial_source_id,observed_sender,message_id,subject) VALUES($1,$2,'provider@example.test',$3,'x')`, src, fsrc, fmt.Sprintf("%s-msg", src)); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'CASH_MOVEMENT',jsonb_build_object('kind','CASH_MOVEMENT','movement_type','CONTRIBUTION','amount_idr','3000000','funding_account_hint','Bank Jago','provider_account_hint','Bibit Growth'),'REVIEW') RETURNING id`, a.household, src).Scan(&obs); err != nil {
			return err
		}
		dec := `{"version":1,"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","decisionClass":"EVIDENCE_GAP","knownFacts":{},"missingFacts":["funding_account","wealth_account"],"allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"],"interactionMode":"SINGLE_FIELD"}`
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,'FINANCIAL_EMAIL_RESOLUTION','OPEN',$3::jsonb) RETURNING id`, a.household, obs, dec).Scan(&item); err != nil {
			return err
		}
		a.account = acct
		a.items = append(a.items, rcItem{ID: item, Kind: "financial", SubjectID: obs, SourceID: src})
		a.wealth2 = wacct
	}
	{
		src, err := a.source(ctx, "TELEGRAM_TEXT", "PROCESSED")
		if err != nil {
			return err
		}
		var salarySource, startEv, endEv, caseID, item string
		if err := a.pool.QueryRow(ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Test','test',true) RETURNING id`, a.household, a.user).Scan(&salarySource); err != nil {
			return err
		}
		for _, row := range []struct {
			date string
			into *string
		}{{"2026-08-25", &startEv}, {"2026-09-25", &endEv}} {
			var tx string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,$2::date,'GENERAL',now()) RETURNING id`, a.household, row.date).Scan(&tx); err != nil {
				return err
			}
			if err := a.pool.QueryRow(ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,1000000,$4,'CONFIRMED',$5) RETURNING id`, salarySource, a.household, row.date, tx, src).Scan(row.into); err != nil {
				return err
			}
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO cycle_residual_case(household_id,start_salary_event_id,end_salary_event_id,cycle_start,cycle_end,basis_income_idr,basis_expense_idr,basis_savings_idr,basis_residual_idr) VALUES($1,$2,$3,'2026-08-25','2026-09-25',1000000,0,0,1000000) RETURNING id`, a.household, startEv, endEv).Scan(&caseID); err != nil {
			return err
		}
		dec := `{"version":1,"reasonCode":"CYCLE_RESIDUAL_ALLOCATION","knownFacts":{},"missingFacts":["residual_allocation"],"allowedActions":["ALLOCATE_RETAINED_BALANCE","TRANSACTION_MISSING","LEAVE_UNALLOCATED"]}`
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,cycle_residual_case_id,review_type,status,decision) VALUES($1,$2,'CYCLE_RESIDUAL_ALLOCATION','OPEN',$3::jsonb) RETURNING id`, a.household, caseID, dec).Scan(&item); err != nil {
			return err
		}
		a.items = append(a.items, rcItem{ID: item, Kind: "cycle", SubjectID: caseID, SourceID: src})
	}
	{
		for i := 0; i < 105; i++ {
			var ptx, pitem string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',$2,'IDR',$3) RETURNING id`, a.household, 2000+i, at.Add(time.Duration(i)*time.Minute)).Scan(&ptx); err != nil {
				return err
			}
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, ptx).Scan(&pitem); err != nil {
				return err
			}
			a.pageIDs = append(a.pageIDs, pitem)
		}
	}
	{
		var tx, item string
		if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',777,'IDR',$2) RETURNING id`, a.household2, at).Scan(&tx); err != nil {
			return err
		}
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household2, tx).Scan(&item); err != nil {
			return err
		}
		a.foreignItem = item
		a.foreignTx = tx
	}
	{
		var merch string
		if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Toko Sumber') RETURNING id`, a.household).Scan(&merch); err != nil {
			return err
		}
		for i := 0; i < 3; i++ {
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,category_id,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,now(),$3,$4,now())`, a.household, 5000+i, a.category, merch); err != nil {
				return err
			}
		}
		if len(a.items) > 0 && a.items[0].SubjectID != "" {
			if _, err := a.pool.Exec(ctx, `UPDATE transaction SET merchant_id=$2 WHERE id=$1`, a.items[0].SubjectID, merch); err != nil {
				return err
			}
		}
		if len(a.categories) >= 4 {
			hist := []struct {
				cat  string
				n    int
				days int
			}{
				{a.categories[4], 5, 1},
				{a.categories[1], 3, 2},
				{a.categories[2], 2, 3},
				{a.categories[3], 1, 4},
			}
			for _, hst := range hist {
				for i := 0; i < hst.n; i++ {
					if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,category_id,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,now()-make_interval(days=>$3),$4,$5,now())`, a.household, 6000+i, hst.days, hst.cat, merch); err != nil {
						return err
					}
				}
			}
			var fmerch string
			if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, a.household2, fmt.Sprintf("ForeignMerch %d", a.stamp)).Scan(&fmerch); err != nil {
				return err
			}
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,category_id,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',9000,now(),$2,$3,now())`, a.household2, a.foreignCat, fmerch); err != nil {
				return err
			}
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,category_id,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',9100,now(),$2,$3,now())`, a.household, a.inactiveCat, merch); err != nil {
				return err
			}
		}
	}
	return nil
}

func rcChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*rcApp)
	a.mu.Lock()
	n := len(a.items)
	a.mu.Unlock()
	item := tearhost.GInt(0, int64(n-1))
	actor := tearhost.GFrequency(tearhost.GenWeighted{Weight: 6, Gen: tearhost.GConst(0)}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(1)}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(2)})
	obj := func(fields ...tearhost.GenField) tearhost.Raw {
		fs := []tearhost.GenField{{Name: "item", Gen: item}, {Name: "actor", Gen: actor}}
		return tearhost.GObject(append(fs, fields...)...)
	}
	return []tearhost.Choice{
		tearhost.Generated("list", obj(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
			tearhost.GenField{Name: "row", Gen: tearhost.GElement(0, 1, 2)},
		), 3),
		tearhost.Generated("resolve", obj(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolve")},
			tearhost.GenField{Name: "action", Gen: tearhost.GElement("IGNORE", "SET_WEALTH_ACCOUNT", "COMPLETE_BANK_FACTS", "SET_FINANCIAL_EMAIL_ENTITIES", "TRANSACTION_MISSING", "LEAVE_UNALLOCATED", "ALLOCATE_RETAINED_BALANCE", "REPROCESS_DOCUMENT", "BOGUS", "")},
			tearhost.GenField{Name: "pick", Gen: tearhost.GElement("none", "account", "wealth", "both", "foreign", "bad")},
			tearhost.GenField{Name: "amount", Gen: tearhost.GElement("999999", "1000000", "500000")},
		), 3),
		tearhost.Generated("page", obj(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("page")},
			tearhost.GenField{Name: "row", Gen: tearhost.GElement(0, 1, 2)},
			tearhost.GenField{Name: "pick", Gen: tearhost.GElement("none", "account", "wealth", "both", "foreign", "bad")},
		), 1),
		tearhost.Generated("resolved-list", obj(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolved-list")},
		), 1),
		tearhost.Generated("reopen", obj(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("reopen")},
		), 1),
	}, nil
}

func (a *rcApp) itemAt(i int) rcItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.items) {
		return rcItem{}
	}
	return a.items[i]
}

func (a *rcApp) principal(actor int) auth.Principal {
	if actor == 1 {
		return auth.Principal{UserID: a.user2, Household: &auth.Membership{HouseholdID: a.household, Role: "MEMBER"}}
	}
	if actor == 2 {
		return auth.Principal{UserID: a.user3, Household: &auth.Membership{HouseholdID: a.household2, Role: "OWNER"}}
	}
	return auth.Principal{UserID: a.user, Household: &auth.Membership{HouseholdID: a.household, Role: "OWNER"}}
}

func rcListURL(a *rcApp, actor int, cursor string) ([]map[string]any, http.Header, int) {
	path := "/api/v1/reviews"
	if cursor != "" {
		path += "?cursor=" + cursor
	}
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(actor)))
	w := httptest.NewRecorder()
	a.h.List(w, r)
	var items []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &items)
	return items, w.Header(), w.Code
}

func rcDoList(a *rcApp, actor int) ([]map[string]any, http.Header, int) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/reviews", nil)
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(actor)))
	w := httptest.NewRecorder()
	a.h.List(w, r)
	var items []map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &items)
	return items, w.Header(), w.Code
}

func rcRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rcApp)
	acts := make([]rcAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]rcReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = rcDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	st := w.State.(*rcState)
	if err := rcJudge(a, st, acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func rcDo(a *rcApp, act rcAction) rcReply {
	it := a.itemAt(act.Item)
	rep := rcReply{Op: act.Op, Item: act.Item, Kind: it.Kind}
	switch act.Op {
	case "list":
		items, hdr, code := rcDoList(a, act.Actor)
		rep.Status = code
		rep.Count = len(items)
		dec, _ := strconv.Atoi(hdr.Get("X-Decision-Count"))
		rep.Dec = dec
		for _, m := range items {
			if act.Actor == 0 {
				if id, _ := m["id"].(string); id == a.foreignItem || id == a.foreignTx {
					rep.Body += "FOREIGN-LEAK;"
				}
				if rid, _ := m["reviewItemId"].(string); rid == a.foreignItem {
					rep.Body += "FOREIGN-LEAK;"
				}
				if sid, _ := m["subjectId"].(string); sid == a.foreignTx {
					rep.Body += "FOREIGN-LEAK;"
				}
			}
			rid, _ := m["reviewItemId"].(string)
			sid, _ := m["subjectId"].(string)
			id, _ := m["id"].(string)
			isTarget := (rid != "" && rid == it.ID) || (sid != "" && sid == it.SubjectID) || (id != "" && id == it.SubjectID) || (id != "" && id == it.ID)
			if isTarget {
				if mf, ok := m["missingFacts"].([]any); ok {
					for _, v := range mf {
						if s, ok := v.(string); ok && s == "merchant" {
							rep.Body += "KNOWN-REASKED;"
						}
					}
				}
				if sug, ok := m["suggestedCategories"].([]any); ok {
					if len(sug) > 3 {
						rep.Body += "SUGGEST-OVER;"
					}
					counts := []int{}
					for _, sv := range sug {
						if sm, ok := sv.(map[string]any); ok {
							if c, ok := sm["count"].(float64); ok {
								counts = append(counts, int(c))
							}
							if sid2, _ := sm["id"].(string); sid2 != "" {
								found := false
								for _, cc := range a.categories {
									if cc == sid2 {
										found = true
									}
								}
								if !found || sid2 == a.foreignCat || sid2 == a.inactiveCat {
									rep.Body += "SUGGEST-FOREIGN;"
								}
							}
						}
					}
					for i := 1; i < len(counts); i++ {
						if counts[i] > counts[i-1] {
							rep.Body += "SUGGEST-RANK;"
						}
					}
				}
			}
			if pres, _ := m["presentation"].(string); pres == "NOTICE" {
				if acts, ok := m["allowedActions"].([]any); ok {
					for _, av := range acts {
						if s, _ := av.(string); s != "IGNORE" {
							rep.Body += "NOTICE-HAS-ACTION;"
						}
					}
				}
			}
		}
	case "page":
		rep.Op = "page"
		_, _, badCode0 := rcListURL(a, act.Actor, "!!!not-a-cursor!!!")
		rep.Count = badCode0
		if badCode0 != 400 {
			rep.Body += fmt.Sprintf("BADCURSOR:%d;", badCode0)
		}
		keyOf := func(m map[string]any) string {
			if rid, _ := m["reviewItemId"].(string); rid != "" {
				return rid
			}
			id, _ := m["id"].(string)
			return id
		}
		seeded := map[string]bool{}
		for _, id := range a.pageIDs {
			seeded[id] = true
		}
		seen := map[string]bool{}
		var missing []string
		cursor := ""
		union := 0
		ownLimitPages := 2
		if act.Actor == 2 {
			ownLimitPages = 1
		}
		for page := 0; ; page++ {
			items, hdr, code := rcListURL(a, act.Actor, cursor)
			if code != 200 {
				rep.Body += fmt.Sprintf("PAGE:%d:%d;", page, code)
				break
			}
			if page == 0 {
				rep.Status = code
			}
			rowKeys := 0
			for _, m := range items {
				key := keyOf(m)
				if key == "" {
					continue
				}
				rowKeys++
				if seen[key] {
					rep.Body += "PAGE-OVERLAP;"
				}
				seen[key] = true
				if seeded[key] {
					union++
				}
			}
			next := hdr.Get("X-Next-Cursor")
			if next == "" {
				if page < ownLimitPages-1 && act.Actor != 2 {
					rep.Body += "PAGE-LAST-EARLY;"
				}
				break
			}
			if page >= ownLimitPages-1 {
				rep.Body += "PAGE-NO-END;"
				break
			}
			cursor = next
		}
		if act.Actor != 2 {
			var truth int
			if err := a.pool.QueryRow(context.Background(), `SELECT count(*) FROM review_item ri JOIN transaction t ON t.id=ri.transaction_id AND t.household_id=ri.household_id WHERE ri.household_id=$1 AND ri.status IN ('OPEN','PENDING_SEND') AND t.status='NEEDS_REVIEW' AND ri.id=ANY($2::uuid[])`, a.household, a.pageIDs).Scan(&truth); err != nil {
				rep.Body += "PAGE-TRUTHERR;"
			} else {
				if union != truth {
					for _, id := range a.pageIDs {
						if !seen[id] {
							missing = append(missing, id)
						}
					}
					rep.Body += fmt.Sprintf("PAGECOMPLETE:union=%d truth=%d missing=%d;", union, truth, len(missing))
				}
			}
		}
	case "resolve":
		values := map[string]any{}
		switch act.Action {
		case "SET_WEALTH_ACCOUNT":
			if act.Pick == "account" || act.Pick == "both" {
				values["wealthAccountId"] = a.wealth
			} else if act.Pick == "none" {
				values["wealthAccountId"] = a.wealth
			}
		case "SET_FINANCIAL_EMAIL_ENTITIES":
			switch act.Pick {
			case "account":
				values["accountId"] = a.account
			case "wealth":
				values["wealthAccountId"] = a.wealth2
			case "both":
				values["accountId"] = a.account
				values["wealthAccountId"] = a.wealth2
			case "bad":
				values["accountId"] = "not-a-uuid"
				values["wealthAccountId"] = "also-bad"
			case "foreign":
				values["accountId"] = a.foreignTx
			}
		case "COMPLETE_BANK_FACTS":
			values["amountIdr"] = "54000"
			values["transactionAt"] = "2026-10-19T06:30:00Z"
		case "ALLOCATE_RETAINED_BALANCE":
			values["allocations"] = []any{map[string]any{"wealthAccountId": a.wealth, "amountIdr": act.Amount}}
		}
		body := map[string]any{"action": act.Action}
		if len(values) > 0 {
			body["values"] = values
		}
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, "/api/v1/reviews/"+it.ID+"/resolve", strings.NewReader(string(raw)))
		r.SetPathValue("id", it.ID)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(act.Actor)))
		w := httptest.NewRecorder()
		a.h.Resolve(w, r)
		rep.Status = w.Code
		rep.Body = w.Body.String()
	case "resolved-list":
		r := httptest.NewRequest(http.MethodGet, "/api/v1/reviews/resolved", nil)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(act.Actor)))
		w := httptest.NewRecorder()
		a.h.Resolved(w, r)
		rep.Status = w.Code
		rep.Body = w.Body.String()
	case "reopen":
		r := httptest.NewRequest(http.MethodPost, "/api/v1/reviews/"+it.ID+"/reopen", nil)
		r.SetPathValue("id", it.ID)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(act.Actor)))
		w := httptest.NewRecorder()
		a.h.Reopen(w, r)
		rep.Status = w.Code
		rep.Body = w.Body.String()
	}
	return rep
}

func rcJudge(a *rcApp, st *rcState, acts []rcAction, replies []rcReply) error {
	for i, r := range replies {
		act := acts[i]
		if r.Status >= 500 {
			return tearhost.Assert("canonical-no-5xx", fmt.Sprintf("%s item=%d kind=%s actor=%d got %d body=%s", r.Op, r.Item, r.Kind, act.Actor, r.Status, r.Body))
		}
		if strings.Contains(r.Body, "FOREIGN-LEAK") {
			return tearhost.Assert("list-household-scoped", "foreign household review leaked into list")
		}
		if strings.Contains(r.Body, "KNOWN-REASKED") {
			return tearhost.Assert("known-not-missing", "a known fact was re-asked as missing")
		}
		if strings.Contains(r.Body, "SUGGEST-OVER") {
			return tearhost.Assert("suggestions-capped", "more than 3 suggested categories")
		}
		if strings.Contains(r.Body, "SUGGEST-FOREIGN") {
			return tearhost.Assert("suggestions-own-household", "foreign category suggested")
		}
		if strings.Contains(r.Body, "SUGGEST-RANK") {
			return tearhost.Assert("suggestions-ranked", "suggestions not ranked by count desc")
		}
		if strings.Contains(r.Body, "NOTICE-HAS-ACTION") {
			return tearhost.Assert("notice-only-ignore", "a NOTICE card offered a non-IGNORE action")
		}
		if r.Op == "page" {
			if strings.Contains(r.Body, "PAGE-OVERLAP") || strings.Contains(r.Body, "PAGE-DUP") {
				return tearhost.Assert("pagination-disjoint", "cursor pages overlap: "+r.Body)
			}
			if strings.Contains(r.Body, "PAGE-LAST-EARLY") {
				return tearhost.Assert("pagination-last-page-no-cursor", "cursor ended before seeded pages exhausted: "+r.Body)
			}
			if strings.Contains(r.Body, "PAGECOMPLETE:") {
				return tearhost.Assert("pagination-complete", "cursor pages incomplete: "+r.Body)
			}
			if strings.Contains(r.Body, "PAGE-NO-END") || strings.Contains(r.Body, "PAGE-TRUTHERR") {
				return tearhost.Assert("pagination-complete", "cursor walk failed: "+r.Body)
			}
			if strings.Contains(r.Body, "BADCURSOR:") {
				return tearhost.Assert("pagination-invalid-cursor-400", "invalid cursor did not give exactly 400: "+r.Body)
			}
			if r.Count != http.StatusBadRequest {
				return tearhost.Assert("pagination-invalid-cursor-400", fmt.Sprintf("invalid cursor got %d want 400", r.Count))
			}
			continue
		}
		if act.Actor == 2 && r.Op == "resolve" {
			if r.Status == http.StatusNoContent || r.Status == http.StatusOK || r.Status == http.StatusAccepted {
				return tearhost.Assert("foreign-resolve-refused", fmt.Sprintf("foreign resolve succeeded kind=%s status=%d", r.Kind, r.Status))
			}
			if r.Status != http.StatusNotFound && r.Status != http.StatusForbidden && r.Status != http.StatusBadRequest && r.Status != http.StatusConflict {
				return tearhost.Assert("foreign-resolve-refused", fmt.Sprintf("foreign resolve got %d want 404/403", r.Status))
			}
			continue
		}
		if act.Actor == 2 && r.Op == "reopen" {
			if r.Status == http.StatusOK {
				return tearhost.Assert("foreign-reopen-refused", "foreign reopen succeeded")
			}
			continue
		}
		if r.Op == "resolve" && act.Actor != 2 {
			key := fmt.Sprint(act.Item) + ":" + r.Kind
			if (act.Action == "BOGUS" || act.Action == "") && !st.Resolved[key] {
				if r.Status != http.StatusBadRequest && r.Status != http.StatusNotFound {
					return tearhost.Assert("unoffered-action-400", fmt.Sprintf("item=%d kind=%s action=%q got %d want 400", act.Item, r.Kind, act.Action, r.Status))
				}
				continue
			}
			if act.Action == "SET_FINANCIAL_EMAIL_ENTITIES" && r.Kind == "financial" && act.Pick == "bad" && !st.Resolved[key] {
				if r.Status != http.StatusBadRequest {
					return tearhost.Assert("malformed-entity-400", fmt.Sprintf("malformed entity got %d want 400 body=%s", r.Status, r.Body))
				}
				continue
			}
			if r.Kind == "financial" && act.Action == "SET_FINANCIAL_EMAIL_ENTITIES" {
				if act.Pick == "account" || act.Pick == "wealth" {
					if r.Status == http.StatusAccepted {
						st.FinPartial = true
					}
					if r.Status == http.StatusNoContent && !st.FinPartial {
						_ = r
					}
					continue
				}
				if act.Pick == "both" {
					if r.Status == http.StatusNoContent {
						st.FinDone = true
						st.Resolved[key] = true
					}
					continue
				}
			}
			if r.Status == http.StatusConflict && st.Resolved[key] {
				continue
			}
			if (r.Status == http.StatusNoContent || r.Status == http.StatusOK || r.Status == http.StatusAccepted) && act.Action != "COMPLETE_BANK_FACTS" {
				if st.Resolved[key] {
					return tearhost.Assert("resolve-once", fmt.Sprintf("item=%d kind=%s resolved twice", act.Item, r.Kind))
				}
				if !(r.Kind == "financial" && r.Status == http.StatusAccepted) {
					st.Resolved[key] = true
				}
				if r.Kind == "wealth" && act.Action == "SET_WEALTH_ACCOUNT" {
					st.WealthDone = true
				}
				if r.Kind == "bank" && act.Action == "IGNORE" {
					st.BankIgnored = true
				}
				if r.Kind == "cycle" && (act.Action == "LEAVE_UNALLOCATED" || act.Action == "ALLOCATE_RETAINED_BALANCE" || act.Action == "TRANSACTION_MISSING") {
					st.CycleDone = true
				}
			}
			if r.Kind == "cycle" && act.Action == "ALLOCATE_RETAINED_BALANCE" && act.Amount == "999999" && !st.Resolved[key] {
				if r.Status != http.StatusBadRequest {
					return tearhost.Assert("cycle-mismatch-400", fmt.Sprintf("mismatched allocation got %d want 400", r.Status))
				}
			}
		}
		if r.Op == "reopen" && act.Actor != 2 && r.Status == http.StatusOK {
			key := fmt.Sprint(act.Item) + ":" + r.Kind
			if st.Reopened[key] {
				return tearhost.Assert("canonical-reopen-once", fmt.Sprintf("item=%d kind=%s reopened twice", act.Item, r.Kind))
			}
			st.Reopened[key] = true
			delete(st.Resolved, key)
			if r.Kind == "wealth" {
				st.WealthDone = false
			}
			if r.Kind == "cycle" {
				st.CycleDone = false
			}
		}
	}
	return nil
}

func rcCheck(w *tearhost.World) error {
	a := w.App.(*rcApp)
	st := w.State.(*rcState)
	ctx := context.Background()
	items, hdr, code := rcDoList(a, 0)
	if code != http.StatusOK {
		return tearhost.Assert("list-ok", fmt.Sprintf("list got %d", code))
	}
	decisions := 0
	for _, m := range items {
		if id, _ := m["id"].(string); id == a.foreignItem || id == a.foreignTx {
			return tearhost.Assert("list-household-scoped", "foreign review in list at rest")
		}
		if rid, _ := m["reviewItemId"].(string); rid == a.foreignItem {
			return tearhost.Assert("list-household-scoped", "foreign reviewItemId in list at rest")
		}
		if sid, _ := m["subjectId"].(string); sid == a.foreignTx {
			return tearhost.Assert("list-household-scoped", "foreign subjectId in list at rest")
		}
		if pres, _ := m["presentation"].(string); pres == "DECISION" {
			decisions++
		}
		for idx, it := range a.items {
			rid, _ := m["reviewItemId"].(string)
			sid, _ := m["subjectId"].(string)
			id, _ := m["id"].(string)
			isTarget := (rid != "" && rid == it.ID) || (sid != "" && sid == it.SubjectID) || (id != "" && (id == it.ID || (it.SubjectID != "" && id == it.SubjectID)))
			if !isTarget {
				continue
			}
			if mf, ok := m["missingFacts"].([]any); ok {
				for _, v := range mf {
					if s, ok := v.(string); ok && s == "merchant" {
						return tearhost.Assert("known-not-missing", fmt.Sprintf("item %d kind=%s re-asks known merchant", idx, it.Kind))
					}
				}
			}
			if sug, ok := m["suggestedCategories"].([]any); ok {
				if len(sug) > 3 {
					return tearhost.Assert("suggestions-capped", fmt.Sprintf("item %d kind=%s %d suggestions", idx, it.Kind, len(sug)))
				}
				counts := []int{}
				for _, sv := range sug {
					if sm, ok := sv.(map[string]any); ok {
						if c, ok := sm["count"].(float64); ok {
							counts = append(counts, int(c))
						}
						if sid2, _ := sm["id"].(string); sid2 != "" {
							found := false
							for _, cc := range a.categories {
								if cc == sid2 {
									found = true
								}
							}
							if !found || sid2 == a.foreignCat || sid2 == a.inactiveCat {
								return tearhost.Assert("suggestions-own-household", "foreign/inactive category suggested at rest")
							}
						}
					}
				}
				for i := 1; i < len(counts); i++ {
					if counts[i] > counts[i-1] {
						return tearhost.Assert("suggestions-ranked", "suggestions not ranked at rest")
					}
				}
			}
		}
		if acts, ok := m["allowedActions"].([]any); ok {
			for _, av := range acts {
				if s, _ := av.(string); s == "COMPLETE_BANK_FACTS" || s == "SET_WEALTH_ACCOUNT" {
					if _, isTx := m["reviewItemId"]; isTx {
						if _, hasSubject := m["subjectType"]; !hasSubject {
							return tearhost.Assert("only-executable-actions", fmt.Sprintf("tx card offered %s", s))
						}
					}
				}
			}
		}
	}
	hdrDec, _ := strconv.Atoi(hdr.Get("X-Decision-Count"))
	if items != nil && hdr.Get("X-Next-Cursor") == "" && hdrDec != decisions {
		return tearhost.Assert("decision-count-matches", fmt.Sprintf("header=%d listed=%d", hdrDec, decisions))
	}
	var wealthTxs int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND amount=42700000`, a.household).Scan(&wealthTxs); err != nil {
		return err
	}
	if wealthTxs != 0 {
		return tearhost.Assert("wealth-never-transaction", "wealth observation created a transaction")
	}
	var dupOpen int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT transaction_id FROM review_item WHERE household_id=$1 AND transaction_id IS NOT NULL AND status IN ('OPEN','PENDING_SEND') GROUP BY transaction_id HAVING count(*)>1) q`, a.household).Scan(&dupOpen); err != nil {
		return err
	}
	if dupOpen != 0 {
		return tearhost.Assert("at-most-one-open", "duplicate open reviews for one transaction")
	}
	for idx, it := range a.items {
		key := fmt.Sprint(idx) + ":" + it.Kind
		if !st.Resolved[key] {
			var itemStatus string
			if it.ID != "" {
				if err := a.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, it.ID).Scan(&itemStatus); err == nil && itemStatus == "RESOLVED" {
					var subjStatus string
					switch it.Kind {
					case "wealth":
						if err := a.pool.QueryRow(ctx, `SELECT status FROM wealth_observation WHERE id=$1`, it.SubjectID).Scan(&subjStatus); err == nil && subjStatus != "ACCEPTED" && subjStatus != "PENDING" {
							return tearhost.Assert("wealth-resolved-state", fmt.Sprintf("wealth obs=%s item RESOLVED", subjStatus))
						}
					case "financial":
						if err := a.pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, it.SubjectID).Scan(&subjStatus); err == nil && subjStatus == "REVIEW" && !st.FinPartial && !st.Reopened[key] {
							return tearhost.Assert("financial-resolved-state", "financial item RESOLVED but obs still REVIEW")
						}
					}
				}
			}
			continue
		}
		switch it.Kind {
		case "wealth":
			var obsStatus string
			if err := a.pool.QueryRow(ctx, `SELECT status FROM wealth_observation WHERE id=$1`, it.SubjectID).Scan(&obsStatus); err != nil {
				return err
			}
			if st.WealthDone && obsStatus != "ACCEPTED" {
				return tearhost.Assert("wealth-accepted", fmt.Sprintf("obs=%s want ACCEPTED", obsStatus))
			}
			if !st.WealthDone && obsStatus != "DISMISSED" {
				return tearhost.Assert("wealth-ignore-dismissed", fmt.Sprintf("obs=%s want DISMISSED after IGNORE", obsStatus))
			}
			var srcStatus string
			if it.SourceID != "" {
				if err := a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, it.SourceID).Scan(&srcStatus); err != nil {
					return err
				}
				if st.WealthDone && srcStatus != "PROCESSED" {
					return tearhost.Assert("wealth-source-processed", fmt.Sprintf("source=%s want PROCESSED", srcStatus))
				}
				if !st.WealthDone && srcStatus != "IGNORED" {
					return tearhost.Assert("wealth-ignore-source-ignored", fmt.Sprintf("source=%s want IGNORED", srcStatus))
				}
			}
			var docStatus string
			if err := a.pool.QueryRow(ctx, `SELECT status FROM document WHERE source_event_id=$1 ORDER BY created_at DESC LIMIT 1`, it.SourceID).Scan(&docStatus); err == nil {
				if docStatus != "EXTRACTED" {
					return tearhost.Assert("wealth-document-extracted", fmt.Sprintf("document=%s want EXTRACTED", docStatus))
				}
			}
		case "bank":
			if it.SourceID != "" {
				var srcStatus string
				if err := a.pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, it.SourceID).Scan(&srcStatus); err != nil {
					return err
				}
				if st.BankIgnored && srcStatus != "IGNORED" {
					return tearhost.Assert("bank-ignore-source-ignored", fmt.Sprintf("source=%s want IGNORED", srcStatus))
				}
				if !st.BankIgnored && srcStatus != "IGNORED" && srcStatus != "PROCESSED" && srcStatus != "NEEDS_REVIEW" {
					return tearhost.Assert("bank-ignore-settled", fmt.Sprintf("source=%s", srcStatus))
				}
			}
		case "financial":
			var obsStatus string
			var jobs int
			if err := a.pool.QueryRow(ctx, `SELECT status FROM financial_email_observation WHERE id=$1`, it.SubjectID).Scan(&obsStatus); err != nil {
				return err
			}
			if obsStatus == "REVIEW" {
				var itemStatus string
				if err := a.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, it.ID).Scan(&itemStatus); err != nil {
					return err
				}
				if itemStatus != "OPEN" && itemStatus != "PENDING_SEND" {
					return tearhost.Assert("financial-partial-open", fmt.Sprintf("partial pick item=%s obs REVIEW", itemStatus))
				}
			}
			if it.SourceID != "" {
				if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=$1`, it.SourceID).Scan(&jobs); err != nil {
					return err
				}
				if st.FinDone && jobs != 1 {
					return tearhost.Assert("financial-final-one-job", fmt.Sprintf("jobs=%d want 1", jobs))
				}
				if st.FinPartial && !st.FinDone && jobs != 0 {
					return tearhost.Assert("financial-partial-no-job", fmt.Sprintf("jobs=%d want 0 after partial", jobs))
				}
			}
		case "cycle":
			var itemStatus string
			if err := a.pool.QueryRow(ctx, `SELECT status FROM review_item WHERE id=$1`, it.ID).Scan(&itemStatus); err != nil {
				return err
			}
			if itemStatus != "RESOLVED" {
				return tearhost.Assert("cycle-resolved", fmt.Sprintf("item=%s", itemStatus))
			}
		case "tx":
			if it.SubjectID != "" {
				var txStatus string
				if err := a.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, it.SubjectID).Scan(&txStatus); err != nil {
					return err
				}
				if txStatus != "VOIDED" {
					return tearhost.Assert("tx-ignore-voided", fmt.Sprintf("tx=%s want VOIDED after resolved IGNORE", txStatus))
				}
			}
		}
	}
	return nil
}
