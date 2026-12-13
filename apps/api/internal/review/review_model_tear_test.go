package review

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

type rxApp struct {
	pool       *pgxpool.Pool
	h          *Handler
	mu         sync.Mutex
	households map[string]string
	users      map[string]string
	categories map[string]string
	wealth     map[string]string
	prefix     string
	stamp      int64
	subjects   []rxSubject
	mergeIDs   map[string]string
}

type rxSubject struct {
	Kind           string `json:"kind"`
	TxID           string `json:"txId"`
	ReviewID       string `json:"reviewId"`
	SourceID       string `json:"sourceId"`
	ProposalID     string `json:"proposalId"`
	TargetID       string `json:"targetId,omitempty"`
	MerchantID     string `json:"merchantId,omitempty"`
	RecallCategory string `json:"recallCategory,omitempty"`
}

type rxFacts struct {
	Category       string `json:"category"`
	Classification string `json:"classification"`
	Wealth         string `json:"wealth"`
	Remember       bool   `json:"remember"`
	MerchantName   string `json:"merchantName"`
	DateSupplied   bool   `json:"dateSupplied"`
	InvalidDate    bool   `json:"invalidDate"`
}

type rxState struct {
	Terminal map[string]string  `json:"terminal"`
	Facts    map[string]rxFacts `json:"facts"`
	Merged   map[string]bool    `json:"merged"`
	Reopened map[string]bool    `json:"reopened"`
	Unmerged map[string]bool    `json:"unmerged"`
	Blocked  map[string]bool    `json:"blocked"`
}

type rxAction struct {
	Op             string `json:"op"`
	Subj           int    `json:"subj"`
	Actor          int    `json:"actor"`
	Path           string `json:"path"`
	Category       string `json:"category"`
	Date           string `json:"date"`
	Classification string `json:"classification"`
	Wealth         string `json:"wealth"`
	Remember       bool   `json:"remember"`
	Institution    string `json:"institution"`
	Hint           string `json:"hint"`
	Merchant       string `json:"merchant"`
}

type rxReply struct {
	Op      string   `json:"op"`
	Subj    int      `json:"subj"`
	Kind    string   `json:"kind"`
	Status  int      `json:"status"`
	Code    string   `json:"code,omitempty"`
	Missing []string `json:"missing,omitempty"`
	Body    string   `json:"body,omitempty"`
	MergeID string   `json:"mergeId,omitempty"`
}

var rxKnownFacts = []string{"category", "transaction_at", "merchant", "transfer_relationship"}

func init() { RegisterTear(rxModelDef()) }

func rxModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "review-model", Description: "confirm, classify, reject, merge and reopen Kotak Tinjauan items, two members at once",
			MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2,
		},
		NewState: func() any {
			return &rxState{Terminal: map[string]string{}, Facts: map[string]rxFacts{}, Merged: map[string]bool{}, Reopened: map[string]bool{}, Unmerged: map[string]bool{}, Blocked: map[string]bool{}}
		},
		Open: rxOpen,
		Close: func(app any) error {
			app.(*rxApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*rxApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"subjects": len(a.subjects)})
			return b
		},
		Choices: rxChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rxRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rxRound,
		Check: rxCheck,
	}
}

func rxOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "review-model")
	app := &rxApp{
		pool: pool, h: NewHandler(pool),
		households: map[string]string{}, users: map[string]string{},
		categories: map[string]string{}, wealth: map[string]string{},
		prefix: trial.Prefix, stamp: trial.Stamp, mergeIDs: map[string]string{},
	}
	fail := func(e error) (any, error) {
		pool.Close()
		return nil, e
	}
	var household, household2, user, user2, user3, category, category2, wealthGold, wealthInvest, foreignWealth string
	if e := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-a").Scan(&household); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-b").Scan(&household2); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'A','unused') RETURNING id`, fmt.Sprintf("%s-a@example.test", trial.Prefix)).Scan(&user); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'B','unused') RETURNING id`, fmt.Sprintf("%s-b@example.test", trial.Prefix)).Scan(&user2); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'C','unused') RETURNING id`, fmt.Sprintf("%s-c@example.test", trial.Prefix)).Scan(&user3); e != nil {
		return fail(e)
	}
	if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'MEMBER')`, household, user, user2); e != nil {
		return fail(e)
	}
	if _, e := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household2, user3); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,'ModelCat',$2) RETURNING id`, household, fmt.Sprintf("modelcat-%d", trial.Stamp)).Scan(&category); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,'ForeignCat',$2) RETURNING id`, household2, fmt.Sprintf("foreigncat-%d", trial.Stamp)).Scan(&category2); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Emas','ASSET','GOLD','OTHER') RETURNING id`, household).Scan(&wealthGold); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Bibit','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, household).Scan(&wealthInvest); e != nil {
		return fail(e)
	}
	if e := pool.QueryRow(bg, `INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Foreign','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, household2).Scan(&foreignWealth); e != nil {
		return fail(e)
	}
	app.households = map[string]string{"main": household, "foreign": household2}
	app.users = map[string]string{"u1": user, "u2": user2, "u3": user3}
	app.categories = map[string]string{"own": category, "foreign": category2}
	app.wealth = map[string]string{"gold": wealthGold, "invest": wealthInvest, "foreign": foreignWealth}
	if err := app.seedSubjects(bg); err != nil {
		return fail(err)
	}
	return app, nil
}

func (a *rxApp) subject(i int) rxSubject {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.subjects) {
		return rxSubject{}
	}
	return a.subjects[i]
}

func (a *rxApp) principal(actor int) auth.Principal {
	switch actor {
	case 2:
		return auth.Principal{UserID: a.users["u3"], Household: &auth.Membership{HouseholdID: a.households["foreign"], Role: "OWNER"}}
	case 3:
		return auth.Principal{UserID: a.users["u1"]}
	default:
		return auth.Principal{UserID: a.users[fmt.Sprintf("u%d", actor+1)], Household: &auth.Membership{HouseholdID: a.households["main"], Role: "OWNER"}}
	}
}

func rxChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*rxApp)
	a.mu.Lock()
	n := len(a.subjects)
	a.mu.Unlock()
	if n == 0 {
		return nil, fmt.Errorf("no subjects")
	}
	subj := tearhost.GInt(0, int64(n-1))
	actor := tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst(0)}, tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst(1)}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(2)}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(3)})
	obj := func(op string, fields ...tearhost.GenField) tearhost.Raw {
		fs := []tearhost.GenField{
			{Name: "op", Gen: tearhost.GConst(op)},
			{Name: "subj", Gen: subj},
			{Name: "actor", Gen: actor},
			{Name: "path", Gen: tearhost.GElement("real", "empty", "not-a-uuid", "foreign")},
		}
		return tearhost.GObject(append(fs, fields...)...)
	}
	return []tearhost.Choice{
		tearhost.Generated("confirm", obj("confirm",
			tearhost.GenField{Name: "category", Gen: tearhost.GElement("own", "foreign", "none")},
			tearhost.GenField{Name: "date", Gen: tearhost.GElement("", "2026-10-03", "2026-99-99", " 2026-10-03 ")},
			tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("", "Model Merchant", "Recall Merchant", "123456", "  ")},
			tearhost.GenField{Name: "remember", Gen: tearhost.GBool()},
		), 3),
		tearhost.Generated("classify", obj("classify",
			tearhost.GenField{Name: "classification", Gen: tearhost.GElement("EXPENSE", "OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "INVESTMENT_ACCOUNT", "ASSET_PURCHASE", "IGNORE", "", "BOGUS")},
			tearhost.GenField{Name: "category", Gen: tearhost.GElement("own", "foreign", "none")},
			tearhost.GenField{Name: "wealth", Gen: tearhost.GElement("gold", "invest", "foreign", "none")},
			tearhost.GenField{Name: "date", Gen: tearhost.GElement("", "2026-10-03")},
			tearhost.GenField{Name: "remember", Gen: tearhost.GBool()},
			tearhost.GenField{Name: "institution", Gen: tearhost.GElement("BCA", "")},
			tearhost.GenField{Name: "hint", Gen: tearhost.GElement("1234", "12", "12345678901234567890", "abcd")},
		), 3),
		tearhost.Generated("reject", obj("reject"), 2),
		tearhost.Generated("merge", obj("merge"), 2),
		tearhost.Generated("unmerge", obj("unmerge"), 1),
		tearhost.Generated("reopen", obj("reopen"), 2),
		tearhost.Generated("resolve-ignore", obj("resolve-ignore"), 1),
	}, nil
}

func rxRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rxApp)
	acts := make([]rxAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]rxReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = rxDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	st := w.State.(*rxState)
	if err := rxJudgeRound(a, st, acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func rxServe(a *rxApp, actor int, method, path, id, body string, fn func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != "" {
		r.SetPathValue("id", id)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal(actor)))
	rec := httptest.NewRecorder()
	fn(rec, r)
	return rec
}

func rxPathID(a *rxApp, real, path string) string {
	switch path {
	case "empty":
		return ""
	case "not-a-uuid":
		return "not-a-uuid"
	case "foreign":
		return a.households["foreign"]
	}
	return real
}

func rxDo(a *rxApp, act rxAction) rxReply {
	s := a.subject(act.Subj)
	rep := rxReply{Op: act.Op, Subj: act.Subj, Kind: s.Kind}
	if s.TxID == "" && s.ReviewID == "" {
		rep.Status = -1
		return rep
	}
	switch act.Op {
	case "confirm":
		body := map[string]any{}
		if act.Category == "own" {
			body["categoryId"] = a.categories["own"]
		} else if act.Category == "foreign" {
			body["categoryId"] = a.categories["foreign"]
		}
		if act.Date != "" {
			body["transactionAt"] = act.Date
		}
		if act.Merchant != "" {
			body["merchantName"] = act.Merchant
		}
		if act.Remember {
			body["rememberMerchant"] = true
		}
		raw, _ := json.Marshal(body)
		id := rxPathID(a, s.TxID, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reviews/"+id+"/confirm", id, string(raw), a.h.Confirm)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		if f, ok := m["missingFacts"].([]any); ok {
			for _, v := range f {
				if str, ok := v.(string); ok {
					rep.Missing = append(rep.Missing, str)
				}
			}
		}
		if c, ok := m["code"].(string); ok {
			rep.Code = c
		}
	case "classify":
		body := map[string]any{"classification": act.Classification}
		if act.Category == "own" {
			body["categoryId"] = a.categories["own"]
		} else if act.Category == "foreign" {
			body["categoryId"] = a.categories["foreign"]
		}
		if act.Wealth == "gold" {
			body["wealthAccountId"] = a.wealth["gold"]
		} else if act.Wealth == "invest" {
			body["wealthAccountId"] = a.wealth["invest"]
		} else if act.Wealth == "foreign" {
			body["wealthAccountId"] = a.wealth["foreign"]
		}
		if act.Date != "" {
			body["transactionAt"] = act.Date
		}
		if act.Remember {
			body["remember"] = true
			body["institution"] = act.Institution
			body["matchHint"] = act.Hint
			body["displayName"] = "Model"
		}
		raw, _ := json.Marshal(body)
		id := rxPathID(a, s.TxID, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reviews/"+id+"/classify-transfer", id, string(raw), a.h.ClassifyTransfer)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		if f, ok := m["missingFacts"].([]any); ok {
			for _, v := range f {
				if str, ok := v.(string); ok {
					rep.Missing = append(rep.Missing, str)
				}
			}
		}
		if c, ok := m["code"].(string); ok {
			rep.Code = c
		}
	case "reject":
		id := rxPathID(a, s.TxID, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reviews/"+id+"/reject", id, "", a.h.Reject)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		if c, ok := m["code"].(string); ok {
			rep.Code = c
		}
	case "merge":
		target := s.TargetID
		if target == "" {
			target = s.TxID
		}
		raw, _ := json.Marshal(map[string]any{"targetTransactionId": target})
		id := rxPathID(a, s.TxID, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reviews/"+id+"/merge", id, string(raw), a.h.Merge)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		if c, ok := m["code"].(string); ok {
			rep.Code = c
		}
		if id, ok := m["mergeId"].(string); ok {
			rep.MergeID = id
			a.mu.Lock()
			a.mergeIDs[fmt.Sprint(act.Subj)] = id
			a.mu.Unlock()
		}
	case "unmerge":
		a.mu.Lock()
		mid := a.mergeIDs[fmt.Sprint(act.Subj)]
		a.mu.Unlock()
		if mid == "" {
			mid = "00000000-0000-0000-0000-000000000000"
		}
		id := rxPathID(a, mid, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reconciliation-merges/"+id+"/reverse", id, "", a.h.Unmerge)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
	case "reopen":
		id := rxPathID(a, s.ReviewID, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reviews/"+id+"/reopen", id, "", a.h.Reopen)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
	case "resolve-ignore":
		raw, _ := json.Marshal(map[string]any{"action": "IGNORE"})
		id := rxPathID(a, s.ReviewID, act.Path)
		rec := rxServe(a, act.Actor, http.MethodPost, "/api/v1/reviews/"+id+"/resolve", id, string(raw), a.h.Resolve)
		rep.Status = rec.Code
		rep.Body = rec.Body.String()
		var m map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		if c, ok := m["code"].(string); ok {
			rep.Code = c
		}
	}
	return rep
}

func rxTerminalKind(op string, status int) string {
	if status != http.StatusNoContent && status != http.StatusOK {
		return ""
	}
	switch op {
	case "confirm":
		return "CONFIRMED"
	case "reject", "resolve-ignore":
		return "VOIDED"
	case "merge":
		return "MERGED"
	case "classify":
		return "CLASSIFIED"
	}
	return ""
}

func rxContainsFact(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func rxAssertMissingOnlyStillMissing(r rxReply, supplied map[string]bool) error {
	for _, mf := range r.Missing {
		if supplied[mf] {
			return tearhost.Assert("missing-names-only-still-missing", fmt.Sprintf("%s subj=%d named supplied fact %q missing=%v", r.Op, r.Subj, mf, r.Missing))
		}
	}
	return nil
}

func rxJudgeRound(a *rxApp, st *rxState, acts []rxAction, replies []rxReply) error {
	order := make([]int, len(replies))
	for i := range order {
		order[i] = i
	}
	for i := range order {
		if replies[order[i]].Op == "reopen" {
			for j := i + 1; j < len(order); j++ {
				if replies[order[j]].Op != "reopen" {
					order[i], order[j] = order[j], order[i]
					break
				}
			}
		}
	}
	roundTerminal := map[string]bool{}
	for i, r := range replies {
		if rxTerminalKind(r.Op, r.Status) != "" {
			roundTerminal[fmt.Sprint(acts[i].Subj)] = true
		}
	}
	for _, i := range order {
		r := replies[i]
		act := acts[i]
		if act.Path != "" && act.Path != "real" {
			if act.Actor != 3 {
				want := http.StatusNotFound
				if act.Path == "foreign" {
					switch r.Op {
					case "merge", "reopen":
						want = http.StatusConflict
					case "confirm":
						if act.Date == "2026-99-99" {
							want = http.StatusBadRequest
						}
					case "classify":
						if act.Date == "2026-99-99" || act.Classification == "BOGUS" {
							want = http.StatusBadRequest
						} else if act.Classification == "" {
							want = http.StatusConflict
						} else if act.Remember && (act.Classification == "OWN_ACCOUNT" || act.Classification == "HOUSEHOLD_ACCOUNT" || act.Classification == "INVESTMENT_ACCOUNT") && (act.Institution == "" || !maskedHintPattern.MatchString(act.Hint)) {
							want = http.StatusBadRequest
						}
					}
				}
				if r.Status != want {
					return tearhost.Assert("review-malformed-id-404", fmt.Sprintf("%s subj=%d path=%q got %d want %d", r.Op, r.Subj, act.Path, r.Status, want))
				}
			}
			continue
		}
		if r.Status >= 500 {
			return tearhost.Assert("no-5xx", fmt.Sprintf("%s subj=%d kind=%s got %d body=%s", r.Op, r.Subj, r.Kind, r.Status, r.Body))
		}
		if act.Actor == 2 {
			if r.Status == http.StatusNoContent || r.Status == http.StatusOK {
				return tearhost.Assert("foreign-household-refused", fmt.Sprintf("%s subj=%d succeeded for foreign household", r.Op, r.Subj))
			}
			continue
		}
		if act.Actor == 3 {
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("household-required", fmt.Sprintf("%s subj=%d got %d want 403", r.Op, r.Subj, r.Status))
			}
			continue
		}
		key := fmt.Sprint(act.Subj)
		terminalNow := st.Terminal[key] != ""
		if term := rxTerminalKind(r.Op, r.Status); term != "" {
			if prev, ok := st.Terminal[key]; ok && prev != "" {
				return tearhost.Assert("single-terminal-resolution", fmt.Sprintf("subj=%d already %s, %s succeeded again", act.Subj, prev, r.Op))
			}
			st.Terminal[key] = term
			if r.Op == "merge" {
				st.Merged[key] = true
				delete(st.Unmerged, key)
			}
			if r.Op == "classify" {
				f := st.Facts[key]
				f.Classification = act.Classification
				f.Category = act.Category
				f.Wealth = act.Wealth
				f.Remember = act.Remember
				f.DateSupplied = act.Date == "2026-10-03"
				st.Facts[key] = f
			}
			if r.Op == "confirm" {
				f := st.Facts[key]
				f.Category = act.Category
				f.MerchantName = act.Merchant
				f.DateSupplied = act.Date == "2026-10-03"
				f.Remember = act.Remember
				st.Facts[key] = f
			}
		}
		if r.Op == "reopen" && r.Status == http.StatusOK {
			if st.Reopened[key] {
				return tearhost.Assert("reopen-once", fmt.Sprintf("subj=%d reopened twice", act.Subj))
			}
			st.Reopened[key] = true
			delete(st.Terminal, key)
			delete(st.Merged, key)
			delete(st.Facts, key)
		}
		if r.Op == "unmerge" && r.Status == http.StatusNoContent {
			delete(st.Terminal, key)
			delete(st.Merged, key)
			st.Unmerged[key] = true
			st.Reopened[key] = false
			delete(st.Facts, key)
		}
		if r.Kind == "dispute" && (r.Op == "confirm" || r.Op == "merge") && r.Status == http.StatusOK {
			return tearhost.Assert("dispute-telegram-only", "dispute confirm/merge succeeded from web")
		}
		if r.Kind == "dispute" && (r.Op == "confirm" || r.Op == "merge") && r.Status == http.StatusNoContent {
			return tearhost.Assert("dispute-telegram-only", "dispute confirm/merge succeeded from web with 204")
		}
		if r.Kind == "protected" && (r.Op == "reject" || r.Op == "resolve-ignore" || r.Op == "confirm" || r.Op == "classify") && (r.Status == http.StatusNoContent || r.Status == http.StatusOK) {
			return tearhost.Assert("merge-target-protected", "active merge target was resolved via "+r.Op)
		}
		for _, mf := range r.Missing {
			found := false
			for _, k := range rxKnownFacts {
				if mf == k {
					found = true
				}
			}
			if !found {
				return tearhost.Assert("missing-facts-known", fmt.Sprintf("%s subj=%d named unknown missing fact %q", r.Op, r.Subj, mf))
			}
		}
		if terminalNow || (r.Status == http.StatusNotFound && roundTerminal[key]) {
			continue
		}
		validDate := act.Date == "2026-10-03" || act.Date == " 2026-10-03 "
		if r.Op == "confirm" {
			merchantSupplied := strings.TrimSpace(act.Merchant) != ""
			categorySupplied := act.Category == "own"
			if err := rxAssertMissingOnlyStillMissing(r, map[string]bool{"category": categorySupplied, "transaction_at": validDate, "merchant": merchantSupplied}); err != nil {
				return err
			}
			if r.Kind == "expense" && act.Category == "none" && act.Date != "2026-99-99" && r.Status != http.StatusNoContent && r.Status != http.StatusNotFound {
				if !(r.Status == http.StatusBadRequest || r.Status == http.StatusConflict) {
					return tearhost.Assert("category-required-refused", fmt.Sprintf("%s subj=%d no-category got %d want 400/409", r.Op, r.Subj, r.Status))
				}
				if r.Status == http.StatusConflict {
					want := "category"
					if act.Merchant == "Recall Merchant" {
						want = "transaction_at"
					}
					if !rxContainsFact(r.Missing, want) {
						return tearhost.Assert("category-named-missing", fmt.Sprintf("%s subj=%d 409 missing=%v want %s", r.Op, r.Subj, r.Missing, want))
					}
				}
			}
			if r.Kind == "expense" && act.Category == "own" && !validDate && act.Date != "2026-99-99" {
				if st.Blocked == nil {
					st.Blocked = map[string]bool{}
				}
				st.Blocked[key] = true
				if r.Status != http.StatusConflict {
					return tearhost.Assert("partial-residual-refused-409", fmt.Sprintf("%s subj=%d category supplied no date got %d want 409", r.Op, r.Subj, r.Status))
				}
				if len(r.Missing) != 1 || r.Missing[0] != "transaction_at" {
					return tearhost.Assert("partial-residual-names-only-date", fmt.Sprintf("%s subj=%d missing=%v want [transaction_at]", r.Op, r.Subj, r.Missing))
				}
			}
			if act.Date == "2026-99-99" && r.Status != http.StatusBadRequest {
				return tearhost.Assert("invalid-date-400", fmt.Sprintf("%s subj=%d invalid date got %d want 400", r.Op, r.Subj, r.Status))
			}
			if r.Kind == "transfer" && act.Category != "foreign" && act.Date != "2026-99-99" && r.Status != http.StatusConflict && r.Status != http.StatusNotFound {
				return tearhost.Assert("unclassified-confirm-refused-409", fmt.Sprintf("%s subj=%d UNCLASSIFIED confirm got %d want 409", r.Op, r.Subj, r.Status))
			}
			if r.Kind == "merchant" && act.Category == "none" && act.Merchant != "Recall Merchant" && act.Merchant == "" && !terminalNow {
				if r.Status == http.StatusNoContent {
					return tearhost.Assert("merchant-recall-miss-refused", "merchant confirm without category/recall succeeded")
				}
			}
			if r.Kind == "merchant" && act.Merchant == "123456" && r.Status != http.StatusBadRequest && r.Status != http.StatusNotFound {
				return tearhost.Assert("unusable-merchant-400", fmt.Sprintf("%s subj=%d merchant=%q got %d want 400", r.Op, r.Subj, act.Merchant, r.Status))
			}
			if r.Kind == "merchant" && act.Merchant == "  " && act.Category == "none" && r.Status != http.StatusBadRequest && r.Status != http.StatusNotFound {
				return tearhost.Assert("blank-merchant-no-category-400", fmt.Sprintf("%s subj=%d blank merchant got %d want 400", r.Op, r.Subj, r.Status))
			}
		}
		if r.Op == "classify" {
			if act.Classification == "" && r.Status != http.StatusConflict {
				return tearhost.Assert("empty-classification-409", fmt.Sprintf("%s subj=%d empty class got %d want 409", r.Op, r.Subj, r.Status))
			}
			if act.Classification == "BOGUS" && r.Status != http.StatusBadRequest {
				return tearhost.Assert("bogus-classification-400", fmt.Sprintf("%s subj=%d BOGUS got %d want 400", r.Op, r.Subj, r.Status))
			}
			if act.Classification == "ASSET_PURCHASE" && act.Wealth == "none" && (r.Status == http.StatusNoContent) {
				return tearhost.Assert("asset-wealth-required", "ASSET_PURCHASE without wealth succeeded")
			}
			if act.Classification == "INVESTMENT_ACCOUNT" && act.Wealth == "gold" && r.Status == http.StatusNoContent {
				return tearhost.Assert("investment-wealth-compatible", "INVESTMENT_ACCOUNT with GOLD wealth succeeded")
			}
			if act.Classification == "INVESTMENT_ACCOUNT" && act.Wealth == "foreign" && r.Status == http.StatusNoContent {
				return tearhost.Assert("investment-wealth-compatible", "INVESTMENT_ACCOUNT with foreign wealth succeeded")
			}
			if act.Classification == "EXPENSE" && act.Category == "foreign" && r.Status == http.StatusNoContent {
				return tearhost.Assert("expense-category-valid", "EXPENSE with foreign category succeeded")
			}
			if err := rxAssertMissingOnlyStillMissing(r, map[string]bool{"transaction_at": act.Date != ""}); err != nil {
				return err
			}
		}
	}
	return nil
}

func rxCheck(w *tearhost.World) error {
	a := w.App.(*rxApp)
	st := w.State.(*rxState)
	ctx := context.Background()
	a.mu.Lock()
	subs := append([]rxSubject(nil), a.subjects...)
	a.mu.Unlock()
	for idx, s := range subs {
		key := fmt.Sprint(idx)
		var open, resolved int
		if s.TxID != "" {
			if err := a.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('OPEN','PENDING_SEND')),count(*) FILTER (WHERE status='RESOLVED') FROM review_item WHERE transaction_id=$1`, s.TxID).Scan(&open, &resolved); err != nil {
				return err
			}
		}
		if open > 1 {
			return tearhost.Assert("at-most-one-open-review", fmt.Sprintf("subj=%d kind=%s open=%d", idx, s.Kind, open))
		}
		if s.Kind == "reopen" {
			if st.Reopened[key] && st.Terminal[key] == "" {
				if open != 1 {
					return tearhost.Assert("reopen-restores-one-open", fmt.Sprintf("subj=%d open=%d", idx, open))
				}
				if resolved < 1 {
					return tearhost.Assert("reopen-keeps-history", fmt.Sprintf("subj=%d resolved=%d want >=1 kept", idx, resolved))
				}
				var catID *string
				var dec []byte
				if err := a.pool.QueryRow(ctx, `SELECT category_id::text,decision FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE t.id=$1 AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY ri.created_at DESC LIMIT 1`, s.TxID).Scan(&catID, &dec); err != nil {
					return err
				}
				if catID != nil {
					return tearhost.Assert("reopen-clears-category", fmt.Sprintf("subj=%d category still set", idx))
				}
				stored := proposalFacts(dec)
				if !rxContainsFact(stored.MissingFacts, "category") {
					return tearhost.Assert("reopen-decision-missing-category", fmt.Sprintf("subj=%d missing=%v", idx, stored.MissingFacts))
				}
				if _, known := stored.KnownFacts["category"]; known {
					return tearhost.Assert("reopen-no-known-category", fmt.Sprintf("subj=%d knownFacts has category", idx))
				}
			}
			continue
		}
		if s.Kind == "protected" {
			var txStatus, itemStatus string
			if err := a.pool.QueryRow(ctx, `SELECT (SELECT status FROM transaction WHERE id=$1),(SELECT status FROM review_item WHERE id=$2)`, s.TxID, s.ReviewID).Scan(&txStatus, &itemStatus); err != nil {
				return err
			}
			if txStatus != "NEEDS_REVIEW" || itemStatus != "OPEN" {
				return tearhost.Assert("merge-target-unchanged", fmt.Sprintf("tx=%s item=%s", txStatus, itemStatus))
			}
			if st.Terminal[key] != "" {
				return tearhost.Assert("merge-target-unchanged", "terminal recorded for protected target by reject/ignore")
			}
			continue
		}
		if s.Kind == "dispute" {
			var txStatus string
			var merges int
			if err := a.pool.QueryRow(ctx, `SELECT (SELECT status FROM transaction WHERE id=$1),(SELECT count(*) FROM reconciliation_merge WHERE source_transaction_id=$1)`, s.TxID).Scan(&txStatus, &merges); err != nil {
				return err
			}
			if merges != 0 {
				return tearhost.Assert("dispute-no-mutation", fmt.Sprintf("tx=%s merges=%d", txStatus, merges))
			}
			if st.Terminal[key] == "" && txStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("dispute-no-mutation", fmt.Sprintf("tx=%s merges=%d", txStatus, merges))
			}
			continue
		}
		if st.Unmerged[key] && st.Terminal[key] == "" {
			var txStatus, srcStatus, mergeStatus string
			var copied int
			var copiedLink string
			if err := a.pool.QueryRow(ctx, `SELECT (SELECT status FROM transaction WHERE id=$1),(SELECT processing_status FROM source_event WHERE id=$2),(SELECT status FROM reconciliation_merge WHERE household_id=$3 AND source_transaction_id=$1 ORDER BY created_at DESC LIMIT 1)`, s.TxID, s.SourceID, a.households["main"]).Scan(&txStatus, &srcStatus, &mergeStatus); err != nil {
				return err
			}
			if txStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("unmerge-revives-source", fmt.Sprintf("subj=%d tx=%s", idx, txStatus))
			}
			if mergeStatus != "REVERSED" {
				return tearhost.Assert("unmerge-merge-reversed", fmt.Sprintf("subj=%d merge=%s", idx, mergeStatus))
			}
			if open != 1 {
				return tearhost.Assert("unmerge-fresh-open", fmt.Sprintf("subj=%d open=%d want 1", idx, open))
			}
			if err := a.pool.QueryRow(ctx, `SELECT count(*),COALESCE((SELECT metadata_json->>'link_status' FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2 ORDER BY created_at DESC LIMIT 1),'') FROM reconciliation_merge_evidence rme JOIN reconciliation_merge rm ON rm.id=rme.merge_id WHERE rm.source_transaction_id=$1 AND rm.household_id=$3`, s.TxID, s.SourceID, a.households["main"]).Scan(&copied, &copiedLink); err != nil {
				return err
			}
			if copied < 1 {
				return tearhost.Assert("unmerge-evidence-link-kept", fmt.Sprintf("subj=%d copied links=%d", idx, copied))
			}
			if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2 AND COALESCE(metadata_json->>'link_status','ACTIVE')='REVERSED'`, s.TargetID, s.SourceID).Scan(&copied); err != nil {
				return err
			}
			if copied != 1 {
				return tearhost.Assert("unmerge-copied-reversed", fmt.Sprintf("subj=%d copied REVERSED=%d want 1", idx, copied))
			}
			continue
		}
		term := st.Terminal[key]
		if term == "" {
			if s.TxID != "" {
				var status string
				if err := a.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, s.TxID).Scan(&status); err != nil {
					return err
				}
				if status != "NEEDS_REVIEW" {
					return tearhost.Assert("no-silent-terminal", fmt.Sprintf("subj=%d kind=%s tx=%s without terminal reply", idx, s.Kind, status))
				}
				if st.Blocked[key] {
					var catID *string
					if err := a.pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, s.TxID).Scan(&catID); err != nil {
						return err
					}
					if catID != nil {
						return tearhost.Assert("partial-confirm-no-mutation", fmt.Sprintf("subj=%d category set %s despite refused partial confirm", idx, *catID))
					}
				}
			}
			continue
		}
		var txStatus, txType, purpose string
		var txCategory, txWealth, txMerchant *string
		var confirmedAt, voidedAt *time.Time
		if err := a.pool.QueryRow(ctx, `SELECT status,type,purpose,category_id::text,related_wealth_account_id::text,merchant_id::text,confirmed_at,voided_at FROM transaction WHERE id=$1`, s.TxID).Scan(&txStatus, &txType, &purpose, &txCategory, &txWealth, &txMerchant, &confirmedAt, &voidedAt); err != nil {
			return err
		}
		facts := st.Facts[key]
		if term == "CONFIRMED" || term == "CLASSIFIED" {
			if confirmedAt == nil && txStatus == "CONFIRMED" {
				return tearhost.Assert("confirmed-timestamp", fmt.Sprintf("subj=%d", idx))
			}
		}
		if (term == "VOIDED" || term == "MERGED") && voidedAt == nil {
			return tearhost.Assert("voided-timestamp", fmt.Sprintf("subj=%d", idx))
		}
		switch term {
		case "CONFIRMED":
			if txStatus != "CONFIRMED" {
				return tearhost.Assert("confirmed-state", fmt.Sprintf("subj=%d kind=%s tx=%s", idx, s.Kind, txStatus))
			}
			if s.Kind == "merchant" {
				var aliases int
				suppliedName := strings.TrimSpace(facts.MerchantName)
				merchantScope := s.MerchantID
				if facts.Remember && txMerchant != nil {
					merchantScope = *txMerchant
				}
				if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND normalized_merchant_id=$2 AND auto_apply AND created_from_user_confirmation AND (lower(btrim(raw_name)) = lower($3) OR ($3='' AND lower(btrim(raw_name)) <> 'recall merchant'))`, a.households["main"], merchantScope, suppliedName).Scan(&aliases); err != nil {
					return err
				}
				baseline := 0
				if suppliedName == "Recall Merchant" {
					baseline = 1
				}
				if facts.Remember {
					if aliases <= baseline && suppliedName != "Recall Merchant" {
						return tearhost.Assert("merchant-learning-on-opt-in", fmt.Sprintf("subj=%d remember=true aliases=%d want >%d", idx, aliases, baseline))
					}
					if suppliedName == "Recall Merchant" && aliases < 1 {
						return tearhost.Assert("merchant-learning-on-opt-in", fmt.Sprintf("subj=%d remember=true aliases=%d want >=1", idx, aliases))
					}
				} else {
					if aliases != baseline {
						return tearhost.Assert("merchant-learning-off-by-default", fmt.Sprintf("subj=%d remember=false aliases=%d want %d", idx, aliases, baseline))
					}
				}
				if txCategory == nil {
					return tearhost.Assert("merchant-confirm-category-set", fmt.Sprintf("subj=%d category nil after merchant confirm", idx))
				}
				if facts.Category == "own" && *txCategory != a.categories["own"] {
					return tearhost.Assert("merchant-explicit-category-wins", fmt.Sprintf("subj=%d explicit own but stored %s", idx, *txCategory))
				}
				if facts.Category == "none" && s.RecallCategory != "" && *txCategory != s.RecallCategory {
					return tearhost.Assert("merchant-recall-category", fmt.Sprintf("subj=%d recall want %s got %s", idx, s.RecallCategory, *txCategory))
				}
			}
			if s.Kind == "expense" && facts.DateSupplied {
				var txAt string
				if err := a.pool.QueryRow(ctx, `SELECT (transaction_at AT TIME ZONE 'Asia/Jakarta')::date::text FROM transaction WHERE id=$1`, s.TxID).Scan(&txAt); err != nil {
					return err
				}
				if txAt != "2026-10-03" {
					return tearhost.Assert("confirm-on-supplied-date", fmt.Sprintf("subj=%d transaction_at=%s want 2026-10-03", idx, txAt))
				}
			}
		case "VOIDED":
			if txStatus != "VOIDED" {
				return tearhost.Assert("voided-state", fmt.Sprintf("subj=%d kind=%s tx=%s", idx, s.Kind, txStatus))
			}
			if s.ProposalID != "" {
				var propStatus, srcStatus string
				if err := a.pool.QueryRow(ctx, `SELECT (SELECT proposal_status FROM transaction_proposal WHERE id=$1),(SELECT processing_status FROM source_event WHERE id=$2)`, s.ProposalID, s.SourceID).Scan(&propStatus, &srcStatus); err != nil {
					return err
				}
				if propStatus == "NEEDS_REVIEW" || propStatus == "PENDING" {
					return tearhost.Assert("reject-proposal-settled", fmt.Sprintf("subj=%d proposal=%s", idx, propStatus))
				}
				if srcStatus != "IGNORED" && srcStatus != "PROCESSED" {
					return tearhost.Assert("reject-source-settled", fmt.Sprintf("subj=%d source=%s", idx, srcStatus))
				}
			}
			var reqStatus string
			var reqFound bool
			if err := a.pool.QueryRow(ctx, `SELECT status FROM review_request WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, s.TxID).Scan(&reqStatus); err == nil {
				reqFound = true
			}
			if reqFound && reqStatus != "CANCELLED" && reqStatus != "RESOLVED" {
				return tearhost.Assert("reject-request-cancelled", fmt.Sprintf("subj=%d request=%s want CANCELLED", idx, reqStatus))
			}
			if open != 0 {
				return tearhost.Assert("reject-no-open-item", fmt.Sprintf("subj=%d open=%d", idx, open))
			}
		case "MERGED":
			if txStatus != "VOIDED" {
				return tearhost.Assert("merged-source-voided", fmt.Sprintf("subj=%d tx=%s", idx, txStatus))
			}
			var activeMerges, targetCopied int
			if err := a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'),(SELECT count(*) FROM transaction_evidence WHERE transaction_id=$3 AND source_event_id=$4)`, a.households["main"], s.TxID, s.TargetID, s.SourceID).Scan(&activeMerges, &targetCopied); err != nil {
				return err
			}
			if activeMerges != 1 {
				return tearhost.Assert("one-active-merge", fmt.Sprintf("subj=%d active=%d", idx, activeMerges))
			}
			if targetCopied != 1 {
				return tearhost.Assert("merge-copies-evidence-exactly-one", fmt.Sprintf("subj=%d copied=%d want 1", idx, targetCopied))
			}
			var targetStatus string
			if err := a.pool.QueryRow(ctx, `SELECT status FROM transaction WHERE id=$1`, s.TargetID).Scan(&targetStatus); err != nil {
				return err
			}
			if targetStatus != "CONFIRMED" {
				return tearhost.Assert("merge-target-kept", fmt.Sprintf("target=%s", targetStatus))
			}
			if s.ProposalID != "" {
				var propStatus string
				if err := a.pool.QueryRow(ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, s.ProposalID).Scan(&propStatus); err != nil {
					return err
				}
				if propStatus != "MERGED" {
					return tearhost.Assert("merge-proposal-merged", fmt.Sprintf("subj=%d proposal=%s", idx, propStatus))
				}
			}
		case "CLASSIFIED":
			if txStatus != "CONFIRMED" && txStatus != "VOIDED" {
				return tearhost.Assert("classified-terminal", fmt.Sprintf("subj=%d tx=%s", idx, txStatus))
			}
			cls := facts.Classification
			switch cls {
			case "EXPENSE":
				if txType != "EXPENSE" || purpose != "GENERAL" {
					return tearhost.Assert("classify-expense-type-purpose", fmt.Sprintf("subj=%d type=%s purpose=%s", idx, txType, purpose))
				}
				if txCategory == nil {
					return tearhost.Assert("classify-expense-category-set", fmt.Sprintf("subj=%d category nil", idx))
				}
			case "OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT":
				if txType != "TRANSFER" || purpose != "INTERNAL_TRANSFER" {
					return tearhost.Assert("classify-internal-type-purpose", fmt.Sprintf("subj=%d class=%s type=%s purpose=%s", idx, cls, txType, purpose))
				}
			case "INVESTMENT_ACCOUNT":
				if txType != "TRANSFER" || purpose != "INVESTMENT_CONTRIBUTION" {
					return tearhost.Assert("classify-investment-type-purpose", fmt.Sprintf("subj=%d type=%s purpose=%s", idx, txType, purpose))
				}
				if txWealth == nil {
					return tearhost.Assert("classify-investment-wealth-set", fmt.Sprintf("subj=%d wealth nil", idx))
				}
			case "ASSET_PURCHASE":
				if txType != "TRANSFER" || purpose != "ASSET_PURCHASE" {
					return tearhost.Assert("classify-asset-type-purpose", fmt.Sprintf("subj=%d type=%s purpose=%s", idx, txType, purpose))
				}
				if txWealth == nil {
					return tearhost.Assert("classify-asset-wealth-set", fmt.Sprintf("subj=%d wealth nil", idx))
				}
			case "IGNORE":
				if txStatus != "VOIDED" || txType != "UNCLASSIFIED" {
					return tearhost.Assert("ignore-keeps-unclassified", fmt.Sprintf("subj=%d tx=%s type=%s", idx, txStatus, txType))
				}
			}
			if s.ProposalID != "" {
				var propStatus string
				if err := a.pool.QueryRow(ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, s.ProposalID).Scan(&propStatus); err != nil {
					return err
				}
				wantProp := "ACCEPTED"
				if cls == "IGNORE" {
					wantProp = "REJECTED"
				}
				if propStatus != wantProp {
					return tearhost.Assert("classify-proposal-lockstep", fmt.Sprintf("subj=%d class=%s proposal=%s want %s", idx, cls, propStatus, wantProp))
				}
			}
			if open != 0 {
				return tearhost.Assert("classify-item-resolved", fmt.Sprintf("subj=%d open=%d want 0", idx, open))
			}
			var known int
			if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM known_account WHERE household_id=$1`, a.households["main"]).Scan(&known); err != nil {
				return err
			}
			wantKnown := facts.Remember && (cls == "OWN_ACCOUNT" || cls == "HOUSEHOLD_ACCOUNT" || cls == "INVESTMENT_ACCOUNT")
			if wantKnown && known < 1 {
				return tearhost.Assert("classify-remember-upserts-known", fmt.Sprintf("subj=%d class=%s remember=%v known=%d", idx, cls, facts.Remember, known))
			}
			if !wantKnown && known != 0 {
				return tearhost.Assert("classify-no-known-for-nonremember", fmt.Sprintf("subj=%d class=%s remember=%v known=%d want 0", idx, cls, facts.Remember, known))
			}
		}
	}
	return nil
}

func (a *rxApp) seedSubjects(ctx context.Context) error {
	mk := func(kind string) (rxSubject, error) {
		a.stamp++
		s := rxSubject{Kind: kind}
		var sourceID string
		if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.households["main"], fmt.Sprintf("%s-%d-%s", a.prefix, a.stamp, kind), []byte(fmt.Sprintf("%s-%d", a.prefix, a.stamp))).Scan(&sourceID); err != nil {
			return s, err
		}
		s.SourceID = sourceID
		at := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
		switch kind {
		case "expense":
			var tx, prop string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description) VALUES($1,'EXPENSE','NEEDS_REVIEW',25000,'IDR',$2,'Model expense') RETURNING id`, a.households["main"], at).Scan(&tx); err != nil {
				return s, err
			}
			s.TxID = tx
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,counterparty_raw,confidence,proposal_status) VALUES($1,$2,'EXPENSE',25000,$3,'Warung Model',.99,'NEEDS_REVIEW') RETURNING id`, a.households["main"], sourceID, at).Scan(&prop); err != nil {
				return s, err
			}
			s.ProposalID = prop
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'BANK_EMAIL',jsonb_build_object('proposal_id',$3::uuid))`, tx, sourceID, prop); err != nil {
				return s, err
			}
			dec := []byte(`{"version":1,"reasonCode":"TRANSACTION_FACTS_MISSING","knownFacts":{"amount_idr":"25000"},"missingFacts":["category","transaction_at"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}`)
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN',$3) RETURNING id`, a.households["main"], tx, dec).Scan(&s.ReviewID); err != nil {
				return s, err
			}
		case "transfer":
			var tx, prop string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name) VALUES($1,'UNCLASSIFIED','NEEDS_REVIEW',1000000,'IDR',$2,'BCA ****1234') RETURNING id`, a.households["main"], at).Scan(&tx); err != nil {
				return s, err
			}
			s.TxID = tx
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,counterparty_raw,confidence,proposal_status) VALUES($1,$2,'UNCLASSIFIED',1000000,$3,'BCA ****1234',.99,'NEEDS_REVIEW') RETURNING id`, a.households["main"], sourceID, at).Scan(&prop); err != nil {
				return s, err
			}
			s.ProposalID = prop
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'BANK_EMAIL',jsonb_build_object('proposal_id',$3::uuid))`, tx, sourceID, prop); err != nil {
				return s, err
			}
			dec := []byte(`{"version":1,"reasonCode":"TRANSFER_CLASSIFICATION","missingFacts":["transfer_relationship"],"allowedActions":["CLASSIFY_TRANSFER","IGNORE"]}`)
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'TRANSFER_CLASSIFICATION','OPEN',$3) RETURNING id`, a.households["main"], tx, dec).Scan(&s.ReviewID); err != nil {
				return s, err
			}
		case "duplicate":
			var tx, target, prop string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description) VALUES($1,'EXPENSE','NEEDS_REVIEW',57500,'IDR',$2,'Receipt dup') RETURNING id`, a.households["main"], at).Scan(&tx); err != nil {
				return s, err
			}
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',57500,'IDR',$2,$3,'Existing',now()) RETURNING id`, a.households["main"], at.Add(-30*time.Minute), a.categories["own"]).Scan(&target); err != nil {
				return s, err
			}
			s.TxID, s.TargetID = tx, target
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,counterparty_raw,confidence,proposal_status) VALUES($1,$2,'EXPENSE',57500,$3,'Receipt',.99,'NEEDS_REVIEW') RETURNING id`, a.households["main"], sourceID, at).Scan(&prop); err != nil {
				return s, err
			}
			s.ProposalID = prop
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'RECEIPT_IMAGE',jsonb_build_object('proposal_id',$3::uuid))`, tx, sourceID, prop); err != nil {
				return s, err
			}
			dec := []byte(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}`)
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3) RETURNING id`, a.households["main"], tx, dec).Scan(&s.ReviewID); err != nil {
				return s, err
			}
		case "reopen":
			var tx, prop string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',9000,'IDR',$2,$3,'Riwayat',now()) RETURNING id`, a.households["main"], at, a.categories["own"]).Scan(&tx); err != nil {
				return s, err
			}
			s.TxID = tx
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,counterparty_raw,confidence,proposal_status) VALUES($1,$2,'EXPENSE',9000,$3,'Riwayat',.99,'ACCEPTED') RETURNING id`, a.households["main"], sourceID, at).Scan(&prop); err != nil {
				return s, err
			}
			s.ProposalID = prop
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'BANK_EMAIL',jsonb_build_object('proposal_id',$3::uuid))`, tx, sourceID, prop); err != nil {
				return s, err
			}
			dec := []byte(`{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","knownFacts":{},"missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}`)
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision,resolution_action,resolved_at) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',$3,'CONFIRM_REVIEW',now()) RETURNING id`, a.households["main"], tx, dec).Scan(&s.ReviewID); err != nil {
				return s, err
			}
		case "merchant":
			var merch, tx string
			if err := a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, a.households["main"], fmt.Sprintf("ModelMerchant %d", a.stamp)).Scan(&merch); err != nil {
				return s, err
			}
			s.MerchantID = merch
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,merchant_id,description) VALUES($1,'EXPENSE','NEEDS_REVIEW',125000,'IDR',$2,$3,'Model merchant') RETURNING id`, a.households["main"], at, merch).Scan(&tx); err != nil {
				return s, err
			}
			s.TxID = tx
			s.RecallCategory = a.categories["own"]
			if _, err := a.pool.Exec(ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) VALUES($1,'Recall Merchant',$2,$3,true,true)`, a.households["main"], merch, a.categories["own"]); err != nil {
				return s, err
			}
			dec := []byte(`{"version":1,"reasonCode":"UNKNOWN_MERCHANT","missingFacts":[],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}`)
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'UNKNOWN_MERCHANT','OPEN',$3) RETURNING id`, a.households["main"], tx, dec).Scan(&s.ReviewID); err != nil {
				return s, err
			}
		case "dispute":
			var tx, target string
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',7500,'IDR',$2,$3) RETURNING id`, a.households["main"], at, a.categories["own"]).Scan(&tx); err != nil {
				return s, err
			}
			if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',$2,now()) RETURNING id`, a.households["main"], at).Scan(&target); err != nil {
				return s, err
			}
			s.TxID, s.TargetID = tx, target
			if _, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TELEGRAM_REVIEW_REPLY','{"evidence_link_dispute":true}')`, tx, sourceID); err != nil {
				return s, err
			}
			dec := []byte(`{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"decisionProvenance":{"evidence_link_dispute":true}}`)
			if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3) RETURNING id`, a.households["main"], tx, dec).Scan(&s.ReviewID); err != nil {
				return s, err
			}
		}
		return s, nil
	}
	for _, kind := range []string{"expense", "transfer", "duplicate", "reopen", "merchant", "dispute", "expense", "transfer"} {
		s, err := mk(kind)
		if err != nil {
			return err
		}
		a.subjects = append(a.subjects, s)
	}
	a.stamp++
	var target, dup, item string
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,counterparty_name) VALUES($1,'EXPENSE','NEEDS_REVIEW',75000,now(),'Toko') RETURNING id`, a.households["main"]).Scan(&target); err != nil {
		return err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.households["main"], target).Scan(&item); err != nil {
		return err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,counterparty_name,voided_at) VALUES($1,'EXPENSE','VOIDED',75000,now(),'Toko',now()) RETURNING id`, a.households["main"]).Scan(&dup); err != nil {
		return err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, a.households["main"], dup, target, a.users["u1"]); err != nil {
		return err
	}
	a.subjects = append(a.subjects, rxSubject{Kind: "protected", TxID: target, ReviewID: item, SourceID: dup})
	return nil
}
