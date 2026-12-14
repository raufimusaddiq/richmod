package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type smApp struct {
	pool        *pgxpool.Pool
	h           *Handler
	owner       auth.Principal
	member      auth.Principal
	foreign     auth.Principal
	household   string
	otherHH     string
	otherW      string
	seedAcc     string
	seedCatP    string
	seedCatC    string
	inactiveCat string
	seedKA      string
	seedAlias   string
	seedSrc     string
	userID      string
	mu          sync.Mutex
	accounts    []string
	cats        []string
	listeners   []string
	sources     []string
	knowns      []string
}

type smState struct {
	Accounts  map[string]bool `json:"accounts"`
	Cats      map[string]bool `json:"cats"`
	Listeners map[string]bool `json:"listeners"`
	Sources   map[string]bool `json:"sources"`
	Knowns    map[string]bool `json:"knowns"`
	Foreign   int             `json:"foreign"`
}

type smAction struct {
	Op     string `json:"op"`
	Actor  string `json:"actor"`
	Idx    int    `json:"idx"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Type   string `json:"type"`
	Policy string `json:"policy"`
	Parent string `json:"parent"`
	Sender string `json:"sender"`
	Bank   string `json:"bank"`
	Prov   string `json:"prov"`
	Status string `json:"status"`
	Active *bool  `json:"active"`
	Hint   string `json:"hint"`
	Rel    string `json:"rel"`
	DefW   string `json:"defw"`
	Mode   string `json:"mode"`
}

type smReply struct {
	Op        string `json:"op"`
	ID        string `json:"id,omitempty"`
	Status    int    `json:"status"`
	Body      string `json:"body,omitempty"`
	Policy    string `json:"policy,omitempty"`
	Value     string `json:"value,omitempty"`
	PreStat   string `json:"prestat,omitempty"`
	PreVer    int    `json:"prever,omitempty"`
	PreDef    string `json:"predef,omitempty"`
	PreAud    int    `json:"preaud,omitempty"`
	PreSys    int    `json:"presys,omitempty"`
	PreUpd    int    `json:"preupd,omitempty"`
	Bank      string `json:"bank,omitempty"`
	EntType   string `json:"enttype,omitempty"`
	PreTested bool   `json:"pretested,omitempty"`
}

func init() {
	RegisterTear(settingsModelDef())
}

func settingsModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "settings-model",
			Description: "accounts, categories, listeners, sources, known accounts and merchant aliases stay household-owned and owner-gated",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any {
			return &smState{Accounts: map[string]bool{}, Cats: map[string]bool{}, Listeners: map[string]bool{}, Sources: map[string]bool{}, Knowns: map[string]bool{}}
		},
		Open: smOpen,
		Close: func(app any) error {
			app.(*smApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: smChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := smRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: smRound,
		Check: smCheck,
	}
}

func smOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "settings-model")
	mustRow := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	household, err := mustRow(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	user, err := mustRow(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("sm-%s@example.test", trial.Prefix))
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
		pool.Close()
		return nil, err
	}
	memberID, err := mustRow(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("sm-m-%s@example.test", trial.Prefix))
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, household, memberID); err != nil {
		pool.Close()
		return nil, err
	}
	otherHH, err := mustRow(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-other")
	if err != nil {
		pool.Close()
		return nil, err
	}
	foreignUser, err := mustRow(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Foreign','unused') RETURNING id`, fmt.Sprintf("sm-f-%s@example.test", trial.Prefix))
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, otherHH, foreignUser); err != nil {
		pool.Close()
		return nil, err
	}
	seedAcc, err := mustRow(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Seed Bank','BANK','SPENDING_ONLY') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	seedCatP, err := mustRow(`INSERT INTO category(household_id,name,slug) VALUES($1,'Seed Parent','seed-parent') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	seedCatC, err := mustRow(`INSERT INTO category(household_id,name,slug) VALUES($1,'Seed Child','seed-child') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `UPDATE category SET parent_id=$1 WHERE id=$2`, seedCatP, seedCatC); err != nil {
		pool.Close()
		return nil, err
	}
	inactiveCat, err := mustRow(`INSERT INTO category(household_id,name,slug,active) VALUES($1,'Inactive Parent','inactive-parent',false) RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := mustRow(`INSERT INTO category(household_id,name,slug) VALUES($1,'Foreign Parent','foreign-parent') RETURNING id`, otherHH); err != nil {
		pool.Close()
		return nil, err
	}
	seedKA, err := mustRow(`INSERT INTO known_account(household_id,user_id,institution,display_name,match_hint,relationship) VALUES($1,$2,'SeedInst','Seed Name','1234','OWN_ACCOUNT') RETURNING id`, household, user)
	if err != nil {
		pool.Close()
		return nil, err
	}
	var seedAlias string
	if err := pool.QueryRow(bg, `WITH m AS (INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Seed Merchant') RETURNING id) INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,auto_apply,created_from_user_confirmation) SELECT $1,'Seed Alias',id,true,true FROM m RETURNING id`, household).Scan(&seedAlias); err != nil {
		pool.Close()
		return nil, err
	}
	otherW, err := mustRow(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Foreign Wealth','ASSET','BANK','SAVINGS') RETURNING id`, otherHH)
	if err != nil {
		pool.Close()
		return nil, err
	}
	ownW, err := mustRow(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Own Wealth','ASSET','BANK','SAVINGS') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	_ = ownW
	seedSrc, err := mustRow(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Seed Provider','seed-src@example.test',ARRAY['CASH_MOVEMENT']::text[],$2,'DRAFT',$3) RETURNING id`, household, ownW, user)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := mustRow(`INSERT INTO financial_email_preview(household_id,financial_source_id,source_config_version,subject,body,status,created_by_user_id) VALUES($1,$2,1,'s','b','SUCCEEDED',$3) RETURNING id`, household, seedSrc, user); err != nil {
		pool.Close()
		return nil, err
	}
	p := func(uid, hh, role string) auth.Principal {
		return auth.Principal{UserID: uid, HouseholdID: hh, HasHousehold: true, HouseholdRole: role}
	}
	return &smApp{
		pool: pool, h: NewHandler(pool),
		owner: p(user, household, "OWNER"), member: p(memberID, household, "MEMBER"), foreign: p(foreignUser, otherHH, "OWNER"),
		household: household, otherHH: otherHH, otherW: otherW, seedAcc: seedAcc, seedCatP: seedCatP, seedCatC: seedCatC, inactiveCat: inactiveCat,
		seedKA: seedKA, seedAlias: seedAlias, seedSrc: seedSrc, userID: user,
		accounts: []string{seedAcc}, cats: []string{seedCatP, seedCatC}, sources: []string{seedSrc}, knowns: []string{seedKA},
	}, nil
}

func (a *smApp) principal(actor string) auth.Principal {
	switch actor {
	case "member":
		return a.member
	case "foreign":
		return a.foreign
	default:
		return a.owner
	}
}

func (a *smApp) at(list []string, i int, fallback string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(list) {
		return fallback
	}
	return list[i]
}

func (a *smApp) serve(p auth.Principal, method, path, id, body string, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != "" {
		r.SetPathValue("id", id)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	rec := httptest.NewRecorder()
	handle(rec, r)
	return rec
}

func smChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*smApp)
	a.mu.Lock()
	na, nc, nl, ns, nk := len(a.accounts), len(a.cats), len(a.listeners), len(a.sources), len(a.knowns)
	a.mu.Unlock()
	idx := func(n int) tearhost.Raw { return tearhost.GInt(0, int64(max(n-1, 0))) }
	actor := tearhost.GenField{Name: "actor", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 6, Gen: tearhost.GConst("owner")}, tearhost.GenWeighted{Weight: 2, Gen: tearhost.GConst("member")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("foreign")})}
	f := func(name string, fields ...tearhost.GenField) tearhost.Choice {
		return tearhost.Generated(name, tearhost.GObject(fields...), 1)
	}
	fw := func(name string, weight int, fields ...tearhost.GenField) tearhost.Choice {
		return tearhost.Generated(name, tearhost.GObject(fields...), weight)
	}
	acc := tearhost.GElement("BANK", "CASH", "EWALLET", "OTHER", "BROKEN")
	pol := tearhost.GElement("FULL_LEDGER", "SPENDING_ONLY", "REFERENCE_ONLY", "BROKEN")
	name := tearhost.GElement("Tear Acc", "  Trim Acc  ", "", "   ", "Seed Bank")
	sender := tearhost.GElement("alerts@tear.test", "ALERTS@TEAR.TEST", " Alerts@Tear.Test ", "not-an-email", "alerts@dup.test")
	choices := []tearhost.Choice{
		f("create-account", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-account")}, actor, tearhost.GenField{Name: "name", Gen: name}, tearhost.GenField{Name: "type", Gen: acc}, tearhost.GenField{Name: "policy", Gen: pol}),
		f("create-category", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-category")}, actor, tearhost.GenField{Name: "name", Gen: tearhost.GElement("Child", "", "  Trimmed  ")}, tearhost.GenField{Name: "slug", Gen: tearhost.GElement("tear-child", "", "tear-child-2", "Bad Slug")}, tearhost.GenField{Name: "parent", Gen: tearhost.GElement("none", "seed", "foreign", "inactive")}),
		f("create-listener", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-listener")}, actor, tearhost.GenField{Name: "bank", Gen: tearhost.GElement("Tear Bank", "", "Tear Bank")}, tearhost.GenField{Name: "sender", Gen: sender}),
		f("create-source", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-source")}, actor, tearhost.GenField{Name: "prov", Gen: tearhost.GElement("Tear Prov", "")}, tearhost.GenField{Name: "sender", Gen: tearhost.GElement("src@tear.test", "SRC@TEAR.TEST", " src@Tear.Test ", "src2@tear.test", "not-an-email")}, tearhost.GenField{Name: "status", Gen: tearhost.GElement("DRAFT", "DISABLED", "ACTIVE")}, tearhost.GenField{Name: "defw", Gen: tearhost.GElement("none", "own", "foreign", "random")}),
		f("create-known", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-known")}, actor, tearhost.GenField{Name: "name", Gen: tearhost.GElement("Known One", "")}, tearhost.GenField{Name: "hint", Gen: tearhost.GElement("1234", "123", "12345678901234567890", "12ab", " 5678 ")}, tearhost.GenField{Name: "rel", Gen: tearhost.GElement("OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "INVESTMENT_ACCOUNT", "OTHER", "BROKEN")}, tearhost.GenField{Name: "defw", Gen: tearhost.GElement("none", "own", "foreign")}),
	}
	if na > 0 {
		choices = append(choices,
			f("patch-account", tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-account")}, actor, tearhost.GenField{Name: "idx", Gen: idx(na)}, tearhost.GenField{Name: "mode", Gen: tearhost.GElement("policy-same", "policy-diff", "deactivate", "rename", "empty")}, tearhost.GenField{Name: "policy", Gen: pol}),
			f("patch-category", tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-category")}, actor, tearhost.GenField{Name: "idx", Gen: idx(nc)}, tearhost.GenField{Name: "mode", Gen: tearhost.GElement("deactivate", "rename", "empty")}),
		)
	}
	if nl > 0 {
		choices = append(choices, f("patch-listener", tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-listener")}, actor, tearhost.GenField{Name: "idx", Gen: idx(nl)}, tearhost.GenField{Name: "mode", Gen: tearhost.GElement("deactivate", "sender-dup", "rename")}, tearhost.GenField{Name: "sender", Gen: sender}, tearhost.GenField{Name: "bank", Gen: tearhost.GElement("Renamed Bank", "Tear Bank")}))
	}
	if ns > 0 {
		choices = append(choices,
			fw("patch-source", 4, tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-source")}, actor, tearhost.GenField{Name: "idx", Gen: idx(ns)}, tearhost.GenField{Name: "mode", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 2, Gen: tearhost.GElement("activate", "disable")}, tearhost.GenWeighted{Weight: 3, Gen: tearhost.GElement("edit-provider", "def-own", "def-clear", "def-foreign")})}),
			fw("test-source", 2, tearhost.GenField{Name: "op", Gen: tearhost.GConst("test-source")}, actor, tearhost.GenField{Name: "idx", Gen: idx(ns)}),
			f("mark-preview-succeeded", tearhost.GenField{Name: "op", Gen: tearhost.GConst("mark-preview-succeeded")}, tearhost.GenField{Name: "idx", Gen: idx(ns)}),
		)
	}
	if nk > 0 {
		choices = append(choices, f("patch-known", tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-known")}, actor, tearhost.GenField{Name: "idx", Gen: idx(nk)}, tearhost.GenField{Name: "mode", Gen: tearhost.GElement("deactivate", "def-foreign")}))
	}
	choices = append(choices, f("patch-merchant", tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-merchant")}, actor, tearhost.GenField{Name: "mode", Gen: tearhost.GElement("off", "on")}))
	return choices, nil
}

func smRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*smApp)
	st := w.State.(*smState)
	acts := make([]smAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]smReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = smDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	srcPatches := map[string]int{}
	for i := range acts {
		if acts[i].Op == "patch-source" {
			srcPatches[replies[i].ID]++
		}
	}
	for i := range acts {
		if acts[i].Op == "patch-source" && srcPatches[replies[i].ID] > 1 {
			replies[i].Value = "multi-src"
		}
	}
	type entKey struct{ typ, id string }
	wantDelta := map[entKey]int{}
	for i := range acts {
		if replies[i].EntType == "" || replies[i].ID == "" {
			continue
		}
		if replies[i].Status == 204 {
			wantDelta[entKey{replies[i].EntType, replies[i].ID}]++
		}
	}
	single := map[entKey]bool{}
	for k, n := range wantDelta {
		if n == 1 {
			single[k] = true
		}
	}
	for i := range acts {
		if replies[i].EntType == "" || replies[i].ID == "" {
			continue
		}
		k := entKey{replies[i].EntType, replies[i].ID}
		post := a.auditCount(replies[i].EntType, replies[i].ID)
		delta := post - replies[i].PreAud
		if replies[i].Status == 204 && single[k] && delta != 1 {
			return nil, tearhost.Assert("settings-patch-audited-once", fmt.Sprintf("%s %s patch audits delta=%d want 1", replies[i].EntType, replies[i].ID, delta))
		}
		if replies[i].EntType == "bank_email_listener" && replies[i].Status == 204 && single[k] {
			postUpd := a.auditCountAction(replies[i].EntType, replies[i].ID, "UPDATE")
			if postUpd-replies[i].PreUpd != 1 {
				return nil, tearhost.Assert("settings-patch-audited-update", fmt.Sprintf("%s %s patch UPDATE audits delta=%d want 1", replies[i].EntType, replies[i].ID, postUpd-replies[i].PreUpd))
			}
		}
		if (replies[i].Status == 400 || replies[i].Status == 403 || replies[i].Status == 404 || replies[i].Status == 409) && delta != 0 && wantDelta[k] == 0 {
			return nil, tearhost.Assert("settings-failed-write-no-audit", fmt.Sprintf("%s %s failed patch (%d) audits delta=%d want 0", replies[i].EntType, replies[i].ID, replies[i].Status, delta))
		}
	}
	for i := range acts {
		if acts[i].Op != "create-listener" || acts[i].Actor != "owner" || replies[i].Bank == "" || !validEmailOracle(acts[i].Sender) {
			continue
		}
		twins, fivexx, any201 := 0, 0, false
		for j := range acts {
			if acts[j].Op == "create-listener" && acts[j].Actor == "owner" && strings.TrimSpace(acts[j].Bank) == replies[i].Bank {
				twins++
				if replies[j].Status == 201 {
					any201 = true
				}
				if replies[j].Status >= 500 {
					fivexx++
				}
			}
		}
		if twins < 2 {
			continue
		}
		if fivexx > 0 {
			return nil, tearhost.Assert("listener-system-account-once", fmt.Sprintf("concurrent create-listener bank=%q got %d 5xx", replies[i].Bank, fivexx))
		}
		if any201 {
			want := replies[i].PreSys
			if want == 0 {
				want = 1
			}
			if got := a.sysAccCount(replies[i].Bank); got != want {
				return nil, tearhost.Assert("listener-system-account-once", fmt.Sprintf("bank=%q system accounts=%d want %d", replies[i].Bank, got, want))
			}
		}
	}
	merchantOK := 0
	for i := range acts {
		if acts[i].Op == "patch-merchant" && replies[i].Status == 204 {
			merchantOK++
		}
	}
	if merchantOK > 1 {
		for i := range acts {
			if acts[i].Op == "patch-merchant" && replies[i].Status == 204 {
				replies[i].Value = "multi"
			}
		}
	}
	for i := range acts {
		if err := smJudge(a, st, acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func smDo(a *smApp, act smAction) smReply {
	p := a.principal(act.Actor)
	status := func(rec *httptest.ResponseRecorder) int { return rec.Code }
	body := func(rec *httptest.ResponseRecorder) string { return rec.Body.String() }
	switch act.Op {
	case "create-account":
		b, _ := json.Marshal(map[string]any{"name": act.Name, "accountType": act.Type, "trackingPolicy": act.Policy})
		rec := a.serve(p, http.MethodPost, "/api/v1/accounts", "", string(b), a.h.Accounts)
		r := smReply{Op: act.Op, Status: status(rec), Body: body(rec)}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			a.mu.Lock()
			a.accounts = append(a.accounts, c.ID)
			a.mu.Unlock()
		}
		return r
	case "patch-account":
		id := a.at(a.accounts, act.Idx, a.seedAcc)
		preAud := a.auditCount("account", id)
		var b []byte
		switch act.Mode {
		case "policy-same", "policy-diff":
			pol := act.Policy
			var cur string
			_ = a.pool.QueryRow(context.Background(), `SELECT tracking_policy FROM account WHERE id=$1`, id).Scan(&cur)
			if act.Mode == "policy-same" {
				pol = cur
			} else {
				for _, cand := range []string{"FULL_LEDGER", "SPENDING_ONLY", "REFERENCE_ONLY"} {
					if cand != cur {
						pol = cand
						break
					}
				}
			}
			b, _ = json.Marshal(map[string]any{"trackingPolicy": pol})
		case "deactivate":
			off := false
			b, _ = json.Marshal(map[string]any{"active": &off})
		case "rename":
			b, _ = json.Marshal(map[string]any{"name": "Renamed Acc"})
		default:
			b = []byte(`{}`)
		}
		rec := a.serve(p, http.MethodPatch, "/api/v1/accounts/"+id, id, string(b), a.h.PatchAccount)
		rep := smReply{Op: act.Op, ID: id, Status: status(rec), Body: body(rec), PreAud: preAud, EntType: "account"}
		if act.Mode == "policy-same" || act.Mode == "policy-diff" {
			var sent struct {
				TrackingPolicy string `json:"trackingPolicy"`
			}
			_ = json.Unmarshal(b, &sent)
			rep.Policy = sent.TrackingPolicy
		}
		return rep
	case "create-category":
		parent := map[string]any{"none": nil, "seed": a.seedCatP, "foreign": "foreign-parent", "inactive": a.inactiveCat}[act.Parent]
		if act.Parent == "foreign" {
			parent = a.otherCat()
		}
		slug := act.Slug
		if slug != "" && slug != "Bad Slug" {
			slug = slug + "-" + fmt.Sprint(time.Now().UnixNano()%100000000)
		}
		b, _ := json.Marshal(map[string]any{"name": act.Name, "slug": slug, "parentId": parent})
		rec := a.serve(p, http.MethodPost, "/api/v1/categories", "", string(b), a.h.Categories)
		r := smReply{Op: act.Op, Status: status(rec), Body: body(rec)}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			a.mu.Lock()
			a.cats = append(a.cats, c.ID)
			a.mu.Unlock()
		}
		return r
	case "patch-category":
		id := a.at(a.cats, act.Idx, a.seedCatP)
		preAud := a.auditCount("category", id)
		var b []byte
		switch act.Mode {
		case "deactivate":
			off := false
			b, _ = json.Marshal(map[string]any{"active": &off})
		case "rename":
			b, _ = json.Marshal(map[string]any{"name": "Renamed Cat"})
		default:
			b = []byte(`{}`)
		}
		rec := a.serve(p, http.MethodPatch, "/api/v1/categories/"+id, id, string(b), a.h.PatchCategory)
		return smReply{Op: act.Op, ID: id, Status: status(rec), Body: body(rec), PreAud: preAud, EntType: "category"}
	case "create-listener":
		b, _ := json.Marshal(map[string]any{"bankName": act.Bank, "senderAddress": act.Sender})
		var preDup int
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM bank_email_listener WHERE household_id=$1 AND sender_address=$2 AND active`, a.household, strings.ToLower(strings.TrimSpace(act.Sender))).Scan(&preDup)
		preSys := a.sysAccCount(strings.TrimSpace(act.Bank))
		rec := a.serve(p, http.MethodPost, "/api/v1/bank-email-listeners", "", string(b), a.h.BankEmailListeners)
		r := smReply{Op: act.Op, Status: status(rec), Body: body(rec), Bank: strings.TrimSpace(act.Bank), PreSys: preSys}
		if preDup > 0 {
			r.Value = "dup"
		}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			a.mu.Lock()
			a.listeners = append(a.listeners, c.ID)
			a.mu.Unlock()
		}
		return r
	case "patch-listener":
		id := a.at(a.listeners, act.Idx, "")
		preAud := a.auditCount("bank_email_listener", id)
		var b []byte
		if act.Mode == "sender-dup" {
			b, _ = json.Marshal(map[string]any{"senderAddress": act.Sender})
		} else if act.Mode == "rename" {
			b, _ = json.Marshal(map[string]any{"bankName": act.Bank})
		} else {
			off := false
			b, _ = json.Marshal(map[string]any{"active": &off})
		}
		preUpd := a.auditCountAction("bank_email_listener", id, "UPDATE")
		rec := a.serve(p, http.MethodPatch, "/api/v1/bank-email-listeners/"+id, id, string(b), a.h.BankEmailListeners)
		return smReply{Op: act.Op, ID: id, Status: status(rec), Body: body(rec), PreAud: preAud, PreUpd: preUpd, EntType: "bank_email_listener"}
	case "create-source":
		m := map[string]any{"providerName": act.Prov, "senderAddress": act.Sender, "status": act.Status}
		switch act.DefW {
		case "own":
			m["defaultWealthAccountId"] = a.ownWealth()
		case "foreign":
			m["defaultWealthAccountId"] = a.otherW
		case "random":
			m["defaultWealthAccountId"] = "00000000-0000-4000-8000-000000000099"
		}
		b, _ := json.Marshal(m)
		rec := a.serve(p, http.MethodPost, "/api/v1/financial-email-sources", "", string(b), a.h.FinancialEmailSources)
		r := smReply{Op: act.Op, Status: status(rec), Body: body(rec)}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			a.mu.Lock()
			a.sources = append(a.sources, c.ID)
			a.mu.Unlock()
		}
		return r
	case "patch-source":
		id := a.at(a.sources, act.Idx, a.seedSrc)
		var preStat, preDef string
		var preVer int
		_ = a.pool.QueryRow(context.Background(), `SELECT status,config_version,COALESCE(default_wealth_account_id::text,'') FROM financial_email_source WHERE id=$1`, id).Scan(&preStat, &preVer, &preDef)
		preAud := a.auditCount("financial_email_source", id)
		var preTested bool
		_ = a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM financial_email_preview p JOIN financial_email_source s ON s.id=p.financial_source_id WHERE p.financial_source_id=$1 AND p.household_id=$2 AND p.status='SUCCEEDED' AND p.source_config_version=s.config_version)`, id, a.household).Scan(&preTested)
		var b []byte
		switch act.Mode {
		case "activate":
			b = []byte(`{"status":"ACTIVE"}`)
		case "disable":
			b = []byte(`{"status":"DISABLED"}`)
		case "edit-provider":
			b = []byte(`{"providerName":"Other Provider"}`)
		case "def-own":
			b, _ = json.Marshal(map[string]any{"defaultWealthAccountId": a.ownWealth()})
		case "def-clear":
			b = []byte(`{"defaultWealthAccountId":null}`)
		default:
			b, _ = json.Marshal(map[string]any{"defaultWealthAccountId": a.otherW})
		}
		rec := a.serve(p, http.MethodPatch, "/api/v1/financial-email-sources/"+id, id, string(b), a.h.FinancialEmailSources)
		return smReply{Op: act.Op, ID: id, Status: status(rec), Body: body(rec), PreStat: preStat, PreVer: preVer, PreDef: preDef, PreAud: preAud, EntType: "financial_email_source", PreTested: preTested}
	case "mark-preview-succeeded":
		id := a.at(a.sources, act.Idx, a.seedSrc)
		var n int
		_, _ = a.pool.Exec(context.Background(), `UPDATE financial_email_preview SET status='SUCCEEDED' WHERE id=(SELECT id FROM financial_email_preview WHERE financial_source_id=$1 AND household_id=$2 AND status='PENDING' ORDER BY created_at DESC,id DESC LIMIT 1)`, id, a.household)
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM financial_email_preview WHERE financial_source_id=$1 AND status='SUCCEEDED'`, id).Scan(&n)
		return smReply{Op: act.Op, ID: id, Status: 200, Value: fmt.Sprint(n)}
	case "test-source":
		id := a.at(a.sources, act.Idx, a.seedSrc)
		rec := a.serve(p, http.MethodPost, "/api/v1/financial-email-sources/"+id+"/test", id, `{"subject":"s","body":"sample"}`, a.h.TestFinancialEmailSource)
		r := smReply{Op: act.Op, ID: id, Status: status(rec), Body: body(rec)}
		if rec.Code == http.StatusAccepted {
			var c struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			_, _ = a.pool.Exec(context.Background(), `UPDATE financial_email_preview SET status='SUCCEEDED' WHERE id=$1`, c.ID)
		}
		return r
	case "create-known":
		m := map[string]any{"institution": "Tear Inst", "displayName": act.Name, "matchHint": act.Hint, "relationship": act.Rel}
		switch act.DefW {
		case "own":
			m["wealthAccountId"] = a.ownWealth()
		case "foreign":
			m["wealthAccountId"] = a.otherW
		}
		b, _ := json.Marshal(m)
		rec := a.serve(p, http.MethodPost, "/api/v1/known-accounts", "", string(b), a.h.KnownAccounts)
		r := smReply{Op: act.Op, Status: status(rec), Body: body(rec)}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			a.mu.Lock()
			a.knowns = append(a.knowns, c.ID)
			a.mu.Unlock()
		}
		return r
	case "patch-known":
		id := a.at(a.knowns, act.Idx, a.seedKA)
		preAud := a.auditCount("known_account", id)
		var b []byte
		if act.Mode == "def-foreign" {
			b, _ = json.Marshal(map[string]any{"wealthAccountId": a.otherW})
		} else {
			off := false
			b, _ = json.Marshal(map[string]any{"active": &off})
		}
		rec := a.serve(p, http.MethodPatch, "/api/v1/known-accounts/"+id, id, string(b), a.h.PatchKnownAccount)
		return smReply{Op: act.Op, ID: id, Status: status(rec), Body: body(rec), PreAud: preAud, EntType: "known_account"}
	case "patch-merchant":
		preAud := a.auditCount("merchant_alias", a.seedAlias)
		v := act.Mode == "on"
		b, _ := json.Marshal(map[string]any{"autoApply": &v})
		rec := a.serve(p, http.MethodPatch, "/api/v1/merchant-aliases/"+a.seedAlias, a.seedAlias, string(b), a.h.PatchMerchantAlias)
		return smReply{Op: act.Op, ID: a.seedAlias, Status: status(rec), Body: body(rec), PreAud: preAud, EntType: "merchant_alias"}
	}
	return smReply{Op: act.Op, Status: -1}
}

func (a *smApp) auditCount(typ, id string) int {
	var n int
	if typ == "" || id == "" {
		return 0
	}
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type=$2 AND entity_id=$3`, a.household, typ, id).Scan(&n)
	return n
}

func (a *smApp) auditCountAction(typ, id, action string) int {
	var n int
	if typ == "" || id == "" {
		return 0
	}
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type=$2 AND entity_id=$3 AND action=$4`, a.household, typ, id, action).Scan(&n)
	return n
}

func (a *smApp) sysAccCount(bank string) int {
	var n int
	if bank == "" {
		return 0
	}
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM account WHERE household_id=$1 AND account_type='BANK' AND tracking_policy='SPENDING_ONLY' AND active AND system_managed AND lower(name)=lower('Bank · '||$2)`, a.household, bank).Scan(&n)
	return n
}

func (a *smApp) otherCat() string {
	var id string
	_ = a.pool.QueryRow(context.Background(), `SELECT id FROM category WHERE household_id=$1 LIMIT 1`, a.otherHH).Scan(&id)
	return id
}

func (a *smApp) ownWealth() string {
	var id string
	_ = a.pool.QueryRow(context.Background(), `SELECT id FROM wealth_account WHERE household_id=$1 ORDER BY name LIMIT 1`, a.household).Scan(&id)
	return id
}

func validAccountInput(name, typ, pol string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	for _, t := range []string{"BANK", "CASH", "EWALLET", "OTHER"} {
		if typ == t {
			goto typOK
		}
	}
	return false
typOK:
	for _, p := range []string{"FULL_LEDGER", "SPENDING_ONLY", "REFERENCE_ONLY"} {
		if pol == p {
			return true
		}
	}
	return false
}

func validEmailOracle(v string) bool {
	u := strings.ToLower(strings.TrimSpace(v))
	if !strings.Contains(u, "@") || strings.Count(u, "@") != 1 {
		return false
	}
	parts := strings.SplitN(u, "@", 2)
	if parts[0] == "" || parts[1] == "" || strings.ContainsAny(u, " \t\n<>\"'()[]\\") {
		return false
	}
	return strings.Contains(parts[1], ".") || parts[1] == "tear.test"
}

func smJudge(a *smApp, st *smState, act smAction, r smReply) error {
	if r.Status >= 500 {
		if r.Op == "create-listener" && strings.Contains(r.Body, "unable to create listener") {
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM bank_email_listener WHERE household_id=$1 AND sender_address=$2`, a.household, strings.ToLower(strings.TrimSpace(act.Sender))).Scan(&n)
			if n >= 1 {
				return nil
			}
		}
		return tearhost.Assert("settings-no-5xx", fmt.Sprintf("%s actor=%s got %d body=%s", act.Op, act.Actor, r.Status, r.Body))
	}
	if act.Actor == "member" && r.Status < 400 {
		return tearhost.Assert("owner-gated", fmt.Sprintf("%s by member succeeded (%d)", act.Op, r.Status))
	}
	if act.Actor == "foreign" {
		isPatch := strings.HasPrefix(act.Op, "patch-") || act.Op == "test-source"
		if isPatch && r.Status < 400 {
			return tearhost.Assert("household-isolation", fmt.Sprintf("%s of own-household row by foreign succeeded (%d)", act.Op, r.Status))
		}
		if act.Op == "patch-merchant" && r.Status != 404 {
			return tearhost.Assert("merchant-foreign-404", fmt.Sprintf("foreign merchant patch got %d want 404", r.Status))
		}
		return nil
	}
	if act.Actor != "owner" {
		return nil
	}
	switch act.Op {
	case "create-account":
		valid := validAccountInput(act.Name, act.Type, act.Policy)
		if valid && r.Status != 201 {
			if r.Status == 400 && strings.Contains(r.Body, "unable to create") && a.accountExists(act.Name) {
				return nil
			}
			return tearhost.Assert("account-create-valid", fmt.Sprintf("name=%q type=%s policy=%s got %d %s", act.Name, act.Type, act.Policy, r.Status, r.Body))
		}
		if !valid && r.Status != 400 {
			return tearhost.Assert("account-create-invalid", fmt.Sprintf("name=%q type=%s policy=%s got %d", act.Name, act.Type, act.Policy, r.Status))
		}
		if r.Status == 201 {
			st.Accounts[r.ID] = true
		}
	case "patch-account":
		if r.Status == 409 {
			if act.Mode != "policy-same" && act.Mode != "policy-diff" && act.Mode != "deactivate" && act.Mode != "rename" {
				return tearhost.Assert("account-patch-409-shape", "unexpected 409 for mode "+act.Mode)
			}
			if act.Mode == "policy-diff" {
				return nil
			}
			return tearhost.Assert("account-patch-409-shape", fmt.Sprintf("mode=%s id=%s got 409 %s", act.Mode, r.ID, r.Body))
		}
		if act.Mode == "policy-diff" {
			var cur string
			_ = a.pool.QueryRow(context.Background(), `SELECT tracking_policy FROM account WHERE id=$1`, r.ID).Scan(&cur)
			sent := r.Policy
			if sent == "" {
				sent = act.Policy
			}
			if r.Status == 204 && cur != sent {
				return tearhost.Assert("policy-immutable", fmt.Sprintf("policy changed to %s (row %s) via 204", sent, cur))
			}
			if cur == sent {
				return nil
			}
			if r.Status != 409 && r.Status != 400 && r.Status != 404 {
				return tearhost.Assert("policy-immutable", fmt.Sprintf("different policy must be refused 409, got %d (row policy %s, sent %s)", r.Status, cur, sent))
			}
			return nil
		}
		if act.Mode == "empty" && r.Status == 204 {
			return tearhost.Assert("account-patch-needs-change", "empty patch succeeded")
		}
		if act.Mode == "deactivate" && r.Status == 204 {
			var exists int
			var active bool
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*),(SELECT active FROM account WHERE id=$1) FROM account WHERE id=$1`, r.ID).Scan(&exists, &active)
			if exists != 1 || active {
				return tearhost.Assert("account-soft-disable-kept", fmt.Sprintf("account %s exists=%d active=%v", r.ID, exists, active))
			}
		}
	case "create-category":
		slugBad := act.Slug == "" || act.Slug == "Bad Slug"
		nameBad := strings.TrimSpace(act.Name) == ""
		parentBad := act.Parent == "foreign" || act.Parent == "inactive"
		if (slugBad || nameBad || parentBad) && r.Status == 201 {
			return tearhost.Assert("category-create-invalid", fmt.Sprintf("name=%q slug=%q parent=%s accepted", act.Name, act.Slug, act.Parent))
		}
		if r.Status == 201 {
			st.Cats[r.ID] = true
		}
	case "patch-category":
		if act.Mode == "empty" && r.Status == 204 {
			return tearhost.Assert("category-patch-needs-change", "empty patch succeeded")
		}
		if act.Mode == "deactivate" && r.Status == 204 {
			var exists int
			var active bool
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*),(SELECT active FROM category WHERE id=$1) FROM category WHERE id=$1`, r.ID).Scan(&exists, &active)
			if exists != 1 || active {
				return tearhost.Assert("category-soft-disable-kept", fmt.Sprintf("category %s exists=%d active=%v", r.ID, exists, active))
			}
		}
	case "create-listener", "patch-listener":
		if act.Op == "create-listener" && r.Value == "dup" && strings.TrimSpace(act.Bank) != "" && validEmailOracle(act.Sender) && r.Status == 201 {
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM bank_email_listener WHERE household_id=$1 AND sender_address=$2 AND active`, a.household, strings.ToLower(strings.TrimSpace(act.Sender))).Scan(&n)
			if n != 1 {
				return tearhost.Assert("listener-duplicate-sender-409", fmt.Sprintf("duplicate sender %q created, active listeners=%d", strings.ToLower(strings.TrimSpace(act.Sender)), n))
			}
		}
		if act.Op == "create-listener" && r.Status == 201 {
			st.Listeners[r.ID] = true
			var sender string
			_ = a.pool.QueryRow(context.Background(), `SELECT sender_address FROM bank_email_listener WHERE id=$1`, r.ID).Scan(&sender)
			want := strings.ToLower(strings.TrimSpace(act.Sender))
			if sender != want {
				return tearhost.Assert("listener-sender-normalized", fmt.Sprintf("sender stored %q want %q", sender, want))
			}
			var routes int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_sender_route WHERE bank_listener_id=$1 AND active`, r.ID).Scan(&routes)
			if routes != 1 {
				return tearhost.Assert("listener-route-active", fmt.Sprintf("listener %s has %d active routes", r.ID, routes))
			}
		}
		if act.Bank == "" && act.Op == "create-listener" && r.Status == 201 {
			return tearhost.Assert("listener-valid", "blank bank accepted")
		}
		if act.Op == "patch-listener" && act.Mode == "deactivate" && r.Status == 204 {
			var routes int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_sender_route WHERE bank_listener_id=$1 AND active`, r.ID).Scan(&routes)
			if routes != 0 {
				return tearhost.Assert("listener-deactivate-removes-route", fmt.Sprintf("deactivated listener %s still has %d active routes", r.ID, routes))
			}
		}
		if act.Op == "patch-listener" && act.Mode == "rename" && r.Status == 204 {
			var accName string
			_ = a.pool.QueryRow(context.Background(), `SELECT a.name FROM bank_email_listener l JOIN account a ON a.id=l.account_id WHERE l.id=$1`, r.ID).Scan(&accName)
			if accName != "Bank · "+strings.TrimSpace(act.Bank) {
				return tearhost.Assert("listener-rename-updates-account", fmt.Sprintf("system account name %q want %q", accName, "Bank · "+strings.TrimSpace(act.Bank)))
			}
		}
		if act.Op == "patch-listener" && act.Mode == "sender-dup" && r.Status == 204 {
			var sender string
			_ = a.pool.QueryRow(context.Background(), `SELECT sender_address FROM bank_email_listener WHERE id=$1`, r.ID).Scan(&sender)
			if sender != strings.ToLower(strings.TrimSpace(act.Sender)) {
				return tearhost.Assert("listener-sender-updated", fmt.Sprintf("sender %q want %q", sender, strings.ToLower(strings.TrimSpace(act.Sender))))
			}
		}
	case "create-source":
		valid := strings.TrimSpace(act.Prov) != "" && validEmailOracle(act.Sender) && (act.Status == "DRAFT" || act.Status == "DISABLED") && act.DefW != "foreign" && act.DefW != "random"
		if valid && r.Status != 201 {
			return tearhost.Assert("source-create-valid", fmt.Sprintf("prov=%q sender=%q status=%s defw=%s got %d %s", act.Prov, act.Sender, act.Status, act.DefW, r.Status, r.Body))
		}
		if !valid && r.Status == 201 {
			return tearhost.Assert("source-create-invalid", fmt.Sprintf("prov=%q sender=%q status=%s defw=%s accepted", act.Prov, act.Sender, act.Status, act.DefW))
		}
		if r.Status == 201 {
			st.Sources[r.ID] = true
		}
	case "patch-source":
		if act.Mode == "def-foreign" && r.Status == 204 {
			return tearhost.Assert("source-default-household", "foreign default wealth accepted")
		}
		var status string
		var version int
		var defW *string
		_ = a.pool.QueryRow(context.Background(), `SELECT status,config_version,default_wealth_account_id::text FROM financial_email_source WHERE id=$1`, r.ID).Scan(&status, &version, &defW)
		isConfig := act.Mode == "edit-provider" || act.Mode == "def-own" || act.Mode == "def-clear" || act.Mode == "def-foreign"
		if isConfig && r.Value != "multi-src" && r.PreStat == "ACTIVE" && r.Status == 204 {
			return tearhost.Assert("active-source-config-immutable", fmt.Sprintf("config edit on ACTIVE source %s accepted (%s)", r.ID, act.Mode))
		}
		if isConfig && r.Value != "multi-src" && r.PreStat == "ACTIVE" && r.Status != 409 {
			return tearhost.Assert("active-source-config-immutable", fmt.Sprintf("config edit on ACTIVE source got %d want 409", r.Status))
		}
		if isConfig && r.Value != "multi-src" && r.PreStat == "ACTIVE" && r.Status == 409 && (status != "ACTIVE" || version != r.PreVer) {
			return tearhost.Assert("active-source-config-immutable", fmt.Sprintf("refused config edit mutated source status=%s version=%d", status, version))
		}
		if isConfig && r.Value != "multi-src" && r.Status == 204 {
			if status != "DRAFT" {
				return tearhost.Assert("config-edit-returns-draft", fmt.Sprintf("after %s status=%s want DRAFT", act.Mode, status))
			}
			if version <= r.PreVer {
				return tearhost.Assert("config-edit-bumps-version", fmt.Sprintf("after %s version=%d want %d", act.Mode, version, r.PreVer+1))
			}
		}
		if act.Mode == "def-clear" && r.Value != "multi-src" && r.Status == 204 && defW != nil {
			return tearhost.Assert("source-default-cleared", fmt.Sprintf("default still %s after clear", *defW))
		}
		if act.Mode == "def-own" && r.Value != "multi-src" && r.Status == 204 {
			want := a.ownWealth()
			if defW == nil || *defW != want {
				got := "<nil>"
				if defW != nil {
					got = *defW
				}
				return tearhost.Assert("source-default-changed", fmt.Sprintf("default=%s want %s", got, want))
			}
		}
		if act.Mode == "activate" && r.Status == 204 && status == "ACTIVE" && r.Value != "multi-src" {
			var tested bool
			_ = a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM financial_email_preview p JOIN financial_email_source s ON s.id=p.financial_source_id WHERE p.financial_source_id=$1 AND p.household_id=$2 AND p.status='SUCCEEDED' AND p.source_config_version=s.config_version)`, r.ID, a.household).Scan(&tested)
			if !tested {
				return tearhost.Assert("activation-requires-test", "source activated without SUCCEEDED preview at current config version")
			}
			var routes int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_sender_route WHERE financial_source_id=$1 AND active`, r.ID).Scan(&routes)
			if routes != 1 {
				return tearhost.Assert("activation-creates-one-route", fmt.Sprintf("activated source %s has %d active routes", r.ID, routes))
			}
		}
		if act.Mode == "activate" && r.Status == 204 && status != "ACTIVE" && r.Value != "multi-src" {
			return tearhost.Assert("activation-succeeds", fmt.Sprintf("valid activation left source %s", status))
		}
		if act.Mode == "activate" && r.PreStat != "ACTIVE" && r.Status != 204 && r.PreTested && r.Value != "multi-src" {
			return tearhost.Assert("activation-succeeds", fmt.Sprintf("tested activation refused %d body=%s", r.Status, r.Body))
		}
		if act.Mode == "disable" && r.Status == 204 && r.Value != "multi-src" {
			var routes int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_sender_route WHERE financial_source_id=$1 AND active`, r.ID).Scan(&routes)
			if routes != 0 {
				return tearhost.Assert("disable-removes-route", fmt.Sprintf("disabled source %s still has %d active routes", r.ID, routes))
			}
		}
	case "test-source":
		if r.Status == 202 {
			var jobs int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL_PREVIEW' AND payload_json->>'preview_id'=$1`, r.ID).Scan(&jobs)
			if jobs != 1 {
				return tearhost.Assert("preview-enqueues-one-job", fmt.Sprintf("preview %s has %d jobs", r.ID, jobs))
			}
		}
	case "create-known":
		hintOK := hintValid(act.Hint)
		valid := strings.TrimSpace(act.Name) != "" && hintOK && oneOf(act.Rel, "OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "INVESTMENT_ACCOUNT", "OTHER") && act.DefW != "foreign"
		if valid && r.Status == 201 {
			st.Knowns[r.ID] = true
		}
		if !valid && r.Status == 201 {
			return tearhost.Assert("known-create-invalid", fmt.Sprintf("name=%q hint=%q rel=%s defw=%s accepted", act.Name, act.Hint, act.Rel, act.DefW))
		}
		if valid && r.Status != 201 {
			if a.knownExists(act.Name, strings.TrimSpace(act.Hint)) {
				return nil
			}
			return tearhost.Assert("known-create-valid", fmt.Sprintf("name=%q hint=%q rel=%s got %d %s", act.Name, act.Hint, act.Rel, r.Status, r.Body))
		}
	case "patch-known":
		if act.Mode == "def-foreign" && r.Status == 204 {
			return tearhost.Assert("known-wealth-household", "foreign wealth account bound")
		}
	case "patch-merchant":
		if r.Status == 204 {
			var confirmed bool
			var auto bool
			_ = a.pool.QueryRow(context.Background(), `SELECT created_from_user_confirmation,auto_apply FROM merchant_alias WHERE id=$1`, r.ID).Scan(&confirmed, &auto)
			if !confirmed {
				return tearhost.Assert("merchant-learning-opt-in", "patch rewrote confirmation provenance")
			}
			if r.Value != "multi" && auto != (act.Mode == "on") {
				return tearhost.Assert("merchant-auto-apply-persists", fmt.Sprintf("auto_apply=%v after patch mode=%s", auto, act.Mode))
			}
		}
	}
	return nil
}

func (a *smApp) accountExists(name string) bool {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM account WHERE household_id=$1 AND name=$2`, a.household, strings.TrimSpace(name)).Scan(&n)
	return n > 0
}

func (a *smApp) knownExists(name, hint string) bool {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM known_account WHERE household_id=$1 AND institution='Tear Inst' AND match_hint=$2`, a.household, hint).Scan(&n)
	return n > 0
}

func hintValid(v string) bool {
	t := strings.TrimSpace(v)
	if len(t) < 4 || len(t) > 19 {
		return false
	}
	for _, c := range t {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func smCheck(w *tearhost.World) error {
	a := w.App.(*smApp)
	st := w.State.(*smState)
	ctx := context.Background()
	var foreignCats, foreignAcc, foreignSrc int
	if err := a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM category WHERE household_id=$1 AND parent_id IN (SELECT id FROM category WHERE household_id=$2)),(SELECT count(*) FROM account WHERE household_id=$1 AND name LIKE 'Bank · %' AND NOT system_managed),(SELECT count(*) FROM financial_email_source WHERE household_id=$1 AND default_wealth_account_id IN (SELECT id FROM wealth_account WHERE household_id=$2))`, a.household, a.otherHH).Scan(&foreignCats, &foreignAcc, &foreignSrc); err != nil {
		return err
	}
	if foreignCats != 0 {
		return tearhost.Assert("household-isolation", fmt.Sprintf("%d categories point at foreign parents", foreignCats))
	}
	if foreignSrc != 0 {
		return tearhost.Assert("household-isolation", "financial source defaults to foreign wealth account")
	}
	var dupRoutes int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT sender_address FROM email_sender_route WHERE household_id=$1 AND active GROUP BY sender_address HAVING count(*)>1) s`, a.household).Scan(&dupRoutes); err != nil {
		return err
	}
	if dupRoutes != 0 {
		return tearhost.Assert("one-active-route-per-sender", fmt.Sprintf("%d senders have multiple active routes", dupRoutes))
	}
	var dupListeners int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT sender_address FROM bank_email_listener WHERE household_id=$1 AND active GROUP BY sender_address HAVING count(*)>1) s`, a.household).Scan(&dupListeners); err != nil {
		return err
	}
	if dupListeners != 0 {
		return tearhost.Assert("one-active-listener-per-sender", fmt.Sprintf("%d senders have multiple active listeners", dupListeners))
	}
	var activeNoRoute int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM financial_email_source s WHERE s.household_id=$1 AND s.status='ACTIVE' AND NOT EXISTS(SELECT 1 FROM email_sender_route r WHERE r.financial_source_id=s.id AND r.active)`, a.household).Scan(&activeNoRoute); err != nil {
		return err
	}
	if activeNoRoute != 0 {
		return tearhost.Assert("active-source-has-route", fmt.Sprintf("%d ACTIVE sources lack an active route", activeNoRoute))
	}
	var untested int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM financial_email_source s WHERE s.household_id=$1 AND s.status='ACTIVE' AND NOT EXISTS(SELECT 1 FROM financial_email_preview p WHERE p.financial_source_id=s.id AND p.household_id=s.household_id AND p.status='SUCCEEDED' AND p.source_config_version=s.config_version)`, a.household).Scan(&untested); err != nil {
		return err
	}
	if untested != 0 {
		return tearhost.Assert("activation-requires-tested-config", fmt.Sprintf("%d ACTIVE sources lack a SUCCEEDED preview at current config version", untested))
	}
	var unaudited int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM merchant_alias ma WHERE ma.household_id=$1 AND ma.auto_apply AND NOT ma.created_from_user_confirmation`, a.household).Scan(&unaudited); err != nil {
		return err
	}
	if unaudited != 0 {
		return tearhost.Assert("merchant-learning-opt-in", "auto-apply alias exists without user confirmation")
	}
	var staleRoute int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM email_sender_route r WHERE r.household_id=$1 AND r.active AND r.financial_source_id IS NOT NULL AND NOT EXISTS(SELECT 1 FROM financial_email_source s WHERE s.id=r.financial_source_id AND s.status='ACTIVE')`, a.household).Scan(&staleRoute); err != nil {
		return err
	}
	if staleRoute != 0 {
		return tearhost.Assert("route-follows-source-status", fmt.Sprintf("%d active routes point at non-ACTIVE sources", staleRoute))
	}
	var dupBankAcc int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT name FROM account WHERE household_id=$1 AND system_managed AND active GROUP BY name HAVING count(*)>1) s`, a.household).Scan(&dupBankAcc); err != nil {
		return err
	}
	if dupBankAcc != 0 {
		return tearhost.Assert("one-system-account-per-bank", fmt.Sprintf("%d bank names have multiple system accounts", dupBankAcc))
	}
	for id := range st.Listeners {
		var n int
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM bank_email_listener WHERE id=$1 AND household_id=$2`, id, a.household).Scan(&n); err != nil {
			return err
		}
		if n != 1 {
			return tearhost.Assert("listener-household-owned", "listener "+id+" missing from household "+a.household)
		}
	}
	if err := smCheckReads(a); err != nil {
		return err
	}
	if err := smCheckAudits(a, st); err != nil {
		return err
	}
	return nil
}

func smCheckReads(a *smApp) error {
	bg := context.Background()
	lists := []struct {
		name string
		fn   func(http.ResponseWriter, *http.Request)
		path string
	}{
		{"accounts", a.h.Accounts, "/api/v1/accounts"},
		{"categories", a.h.Categories, "/api/v1/categories"},
		{"listeners", a.h.BankEmailListeners, "/api/v1/bank-email-listeners"},
		{"sources", a.h.FinancialEmailSources, "/api/v1/financial-email-sources"},
		{"knowns", a.h.KnownAccounts, "/api/v1/known-accounts"},
		{"merchants", a.h.MerchantAliases, "/api/v1/merchant-aliases"},
	}
	for _, l := range lists {
		rec := a.serve(a.owner, http.MethodGet, l.path, "", "", l.fn)
		if rec.Code != 200 {
			return tearhost.Assert("settings-read-ok", fmt.Sprintf("%s got %d", l.name, rec.Code))
		}
		var rows []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			return tearhost.Assert("settings-read-shape", l.name+" not a list")
		}
		for _, row := range rows {
			if idv, ok := row["id"].(string); ok && idv != "" {
				var n int
				switch l.name {
				case "accounts":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM account WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&n)
				case "categories":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM category WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&n)
				case "listeners":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM bank_email_listener WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&n)
				case "sources":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM financial_email_source WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&n)
				case "knowns":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM known_account WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&n)
				case "merchants":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM merchant_alias WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&n)
				}
				if n != 1 {
					return tearhost.Assert("cross-household-reads-hidden", fmt.Sprintf("%s row %s leaked into owner list", l.name, idv))
				}
			}
		}
		foreign := a.serve(a.foreign, http.MethodGet, l.path, "", "", l.fn)
		if foreign.Code != 200 {
			return tearhost.Assert("settings-read-ok", fmt.Sprintf("%s foreign got %d", l.name, foreign.Code))
		}
		var frows []map[string]any
		_ = json.Unmarshal(foreign.Body.Bytes(), &frows)
		for _, row := range frows {
			if idv, ok := row["id"].(string); ok && idv != "" {
				var own int
				switch l.name {
				case "accounts":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM account WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&own)
				case "categories":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM category WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&own)
				case "listeners":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM bank_email_listener WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&own)
				case "sources":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM financial_email_source WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&own)
				case "knowns":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM known_account WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&own)
				case "merchants":
					_ = a.pool.QueryRow(bg, `SELECT count(*) FROM merchant_alias WHERE id=$1 AND household_id=$2`, idv, a.household).Scan(&own)
				}
				if own != 0 {
					return tearhost.Assert("cross-household-reads-hidden", fmt.Sprintf("%s row %s visible to foreign household", l.name, idv))
				}
			}
		}
	}
	return nil
}

func smCheckAudits(a *smApp, st *smState) error {
	bg := context.Background()
	entities := []struct {
		list  map[string]bool
		typ   string
		table string
	}{
		{st.Accounts, "account", "account"},
		{st.Cats, "category", "category"},
		{st.Listeners, "bank_email_listener", "bank_email_listener"},
		{st.Sources, "financial_email_source", "financial_email_source"},
		{st.Knowns, "known_account", "known_account"},
	}
	for _, e := range entities {
		for id := range e.list {
			var audits int
			if err := a.pool.QueryRow(bg, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type=$2 AND entity_id=$3 AND action='CREATE'`, a.household, e.typ, id).Scan(&audits); err != nil {
				return err
			}
			wantOne := audits == 1
			if !wantOne {
				return tearhost.Assert("settings-audit-once", fmt.Sprintf("%s %s has %d CREATE audits", e.typ, id, audits))
			}
			var rows int
			if err := a.pool.QueryRow(bg, fmt.Sprintf(`SELECT count(*) FROM %s WHERE id=$1 AND household_id=$2`, e.table), id, a.household).Scan(&rows); err != nil {
				return err
			}
			if rows != 1 {
				return tearhost.Assert("settings-row-kept", fmt.Sprintf("%s %s missing", e.typ, id))
			}
		}
	}
	return nil
}
