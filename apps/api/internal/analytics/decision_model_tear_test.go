package analytics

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

type dmApp struct {
	pool        *pgxpool.Pool
	h           *Handler
	household   string
	other       string
	user        string
	foreignUser string
	source      string
	now         time.Time
	mu          sync.Mutex
	ids         []string
	saved       map[string]string
	revoked     map[string]bool
	txBefore    int
	deactivated bool
}

type dmState struct {
	Kept map[string]bool `json:"kept"`
}

type dmAction struct {
	Op     string `json:"op"`
	Target int    `json:"target"`
	Query  string `json:"query"`
	Body   string `json:"body"`
}

func init() {
	RegisterTear(dmDef())
}

func dmDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "decisions-model",
			Description: "decisions save only on closed cycles, list with previous, revoke once, never touch ledger",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &dmState{Kept: map[string]bool{}} },
		Open:     dmOpen,
		Close: func(app any) error {
			app.(*dmApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*dmApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"decisions": len(a.ids)})
			return b
		},
		Choices: dmChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := dmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: dmRound,
		Check: dmCheck,
	}
}

func dmOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "decisions-model")
	var household, other, user, foreignUser, source, salarySource string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-other").Scan(&other); err != nil {
		pool.Close()
		return nil, err
	}
	for _, target := range []*string{&user, &foreignUser} {
		if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, time.Now().UnixNano())).Scan(target); err != nil {
			pool.Close()
			return nil, err
		}
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, other, foreignUser); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,now(),decode(md5($2),'hex'),'PROCESSED') RETURNING id`, household, trial.Prefix+"-src").Scan(&source); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Model','model',true) RETURNING id`, household, user).Scan(&salarySource); err != nil {
		pool.Close()
		return nil, err
	}
	for _, date := range []string{"2026-07-01", "2026-08-01", "2026-09-01"} {
		var txID string
		if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3) RETURNING id`, household, date, user).Scan(&txID); err != nil {
			pool.Close()
			return nil, err
		}
		if _, err := pool.Exec(bg, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,source_event_id,status) VALUES($1,$2,$3::date,$3::date,10000000,$4,$5,'CONFIRMED')`, salarySource, household, date, txID, source); err != nil {
			pool.Close()
			return nil, err
		}
	}
	var txBefore int
	if err := pool.QueryRow(bg, `SELECT count(*) FROM transaction WHERE household_id=$1`, household).Scan(&txBefore); err != nil {
		pool.Close()
		return nil, err
	}
	now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	a := &dmApp{
		pool: pool, household: household, other: other, user: user, foreignUser: foreignUser,
		source: source, now: now, saved: map[string]string{}, revoked: map[string]bool{}, txBefore: txBefore,
	}
	a.h = NewCycleHandler(pool, func() time.Time { return a.now })
	return a, nil
}

func (a *dmApp) principal(foreign bool) auth.Principal {
	if foreign {
		return auth.Principal{UserID: a.foreignUser, HouseholdID: a.other, HasHousehold: true}
	}
	return auth.Principal{UserID: a.user, HouseholdID: a.household, HasHousehold: true}
}

func dmChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*dmApp)
	a.mu.Lock()
	n := len(a.ids)
	a.mu.Unlock()
	cycles := []any{"2026-07-01", "2026-08-01", "2026-09-01", "2026-08-02"}
	bodies := []any{"Catatan keluarga", "  Bukan transaksi.  ", "", " ", strings.Repeat("a", 2001), "__NUL__", strings.Repeat("字", 2001)}
	create := tearhost.Generated("create", tearhost.GObject(
		tearhost.GenField{Name: "op", Gen: tearhost.GConst("create")},
		tearhost.GenField{Name: "query", Gen: tearhost.GElement(cycles...)},
		tearhost.GenField{Name: "body", Gen: tearhost.GElement(bodies...)},
	), 4)
	createForeign := tearhost.Generated("create-foreign", tearhost.GObject(
		tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-foreign")},
		tearhost.GenField{Name: "query", Gen: tearhost.GElement(cycles...)},
		tearhost.GenField{Name: "body", Gen: tearhost.GElement(bodies...)},
	), 1)
	list := tearhost.Generated("list", tearhost.GObject(
		tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
		tearhost.GenField{Name: "query", Gen: tearhost.GElement("2026-07-01", "2026-08-01", "2026-09-01")},
	), 2)
	choices := []tearhost.Choice{create, createForeign, list,
		tearhost.Exact(map[string]any{"op": "deactivate"}, 1),
		tearhost.Exact(map[string]any{"op": "raw", "query": "unknown-field"}, 1),
		tearhost.Exact(map[string]any{"op": "raw", "query": "double-json"}, 1),
		tearhost.Exact(map[string]any{"op": "raw", "query": "oversize"}, 1),
	}
	if n > 0 {
		choices = append(choices,
			tearhost.Generated("revoke", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("revoke")},
				tearhost.GenField{Name: "target", Gen: tearhost.GInt(0, int64(n-1))},
			), 2),
			tearhost.Generated("revoke-foreign", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("revoke-foreign")},
				tearhost.GenField{Name: "target", Gen: tearhost.GInt(0, int64(n-1))},
			), 1),
		)
	}
	return choices, nil
}

func dmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*dmApp)
	st := w.State.(*dmState)
	acts := make([]dmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]dmReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = dmDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i, r := range replies {
		act := acts[i]
		if act.Op == "raw" && r.Status != 400 {
			return nil, tearhost.Assert("decision-raw-rejected", fmt.Sprintf("%s got %d want 400", act.Query, r.Status))
		}
		if act.Op == "deactivate" && r.Status != 404 {
			return nil, tearhost.Assert("deactivated-member-404", fmt.Sprintf("got %d want 404", r.Status))
		}
		if (act.Op == "create") && act.Body == "__NUL__" && r.Status != 400 {
			return nil, tearhost.Assert("decision-nul-rejected", fmt.Sprintf("got %d want 400", r.Status))
		}
		if r.Status >= 500 {
			return nil, tearhost.Assert("decision-no-5xx", fmt.Sprintf("%s got %d %s", act.Op, r.Status, r.Body))
		}
		st.Kept[r.ID] = r.Status == 201
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

type dmReply struct {
	Op     string `json:"op"`
	ID     string `json:"id,omitempty"`
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

func (a *dmApp) request(p auth.Principal, method, query, payload, id string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/analytics/cycle-decisions"+query, strings.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	if id != "" {
		r.SetPathValue("id", id)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	w := httptest.NewRecorder()
	switch {
	case id != "":
		a.h.RevokeDecision(w, r)
	case method == http.MethodPost:
		a.h.CreateDecision(w, r)
	default:
		a.h.Decisions(w, r)
	}
	return w
}

func dmDo(a *dmApp, act dmAction) dmReply {
	switch act.Op {
	case "raw":
		var payload string
		switch act.Query {
		case "unknown-field":
			payload = `{"cycleStart":"2026-08-01","body":"note","householdId":"another"}`
		case "double-json":
			payload = `{"cycleStart":"2026-08-01","body":"note"} {}`
		case "oversize":
			over, _ := json.Marshal(map[string]string{"cycleStart": "2026-08-01", "body": strings.Repeat("a", 17000)})
			payload = string(over)
		}
		w := a.request(a.principal(false), http.MethodPost, "", payload, "")
		return dmReply{Op: act.Op, Status: w.Code, Body: w.Body.String()}
	case "deactivate":
		_, _ = a.pool.Exec(context.Background(), `UPDATE household_member SET active=false WHERE household_id=$1 AND user_id=$2`, a.household, a.user)
		a.mu.Lock()
		a.deactivated = true
		a.mu.Unlock()
		payload, _ := json.Marshal(map[string]string{"cycleStart": "2026-08-01", "body": "Stale membership"})
		w := a.request(a.principal(false), http.MethodPost, "", string(payload), "")
		return dmReply{Op: act.Op, Status: w.Code, Body: w.Body.String()}
	case "create", "create-foreign":
		body := act.Body
		if body == "__NUL__" {
			body = "note\u0000x"
		}
		payload, _ := json.Marshal(map[string]string{"cycleStart": act.Query, "body": body})
		if act.Body == "__NUL__" {
			payload = []byte(`{"cycleStart":"` + act.Query + `","body":"note\u0000x"}`)
		}
		w := a.request(a.principal(act.Op == "create-foreign"), http.MethodPost, "", string(payload), "")
		reply := dmReply{Op: act.Op, Status: w.Code}
		if w.Code == 201 {
			var d struct{ ID string }
			_ = json.Unmarshal(w.Body.Bytes(), &d)
			reply.ID = d.ID
			a.mu.Lock()
			a.ids = append(a.ids, d.ID)
			a.saved[d.ID] = act.Query
			a.mu.Unlock()
		}
		reply.Body = w.Body.String()
		return reply
	case "revoke", "revoke-foreign":
		a.mu.Lock()
		var id string
		if act.Target >= 0 && act.Target < len(a.ids) {
			id = a.ids[act.Target]
		}
		a.mu.Unlock()
		if id == "" {
			return dmReply{Op: act.Op, Status: 404}
		}
		w := a.request(a.principal(act.Op == "revoke-foreign"), http.MethodPost, "", "", id)
		reply := dmReply{Op: act.Op, ID: id, Status: w.Code, Body: w.Body.String()}
		if w.Code == 200 {
			a.mu.Lock()
			a.revoked[id] = true
			a.mu.Unlock()
		}
		return reply
	case "list":
		w := a.request(a.principal(false), http.MethodGet, "?cycle_start="+act.Query, "", "")
		var list struct{ Items []struct{ ID string } }
		_ = json.Unmarshal(w.Body.Bytes(), &list)
		return dmReply{Op: act.Op, Status: w.Code, Body: fmt.Sprintf("%d", len(list.Items))}
	}
	return dmReply{Op: act.Op, Status: -1}
}

func dmCheck(w *tearhost.World) error {
	a := w.App.(*dmApp)
	ctx := context.Background()
	var txAfter int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, a.household).Scan(&txAfter); err != nil {
		return err
	}
	if txAfter != a.txBefore {
		return tearhost.Assert("decisions-never-ledger", fmt.Sprintf("transactions %d -> %d", a.txBefore, txAfter))
	}
	a.mu.Lock()
	ids := make([]string, len(a.ids))
	copy(ids, a.ids)
	saved := map[string]string{}
	for k, v := range a.saved {
		saved[k] = v
	}
	revoked := map[string]bool{}
	for k, v := range a.revoked {
		revoked[k] = v
	}
	a.mu.Unlock()
	for _, id := range ids {
		var deleted bool
		var body string
		if err := a.pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL,body FROM cycle_decision WHERE id=$1 AND household_id=$2`, id, a.household).Scan(&deleted, &body); err != nil {
			return tearhost.Assert("decision-kept", "saved decision missing: "+id)
		}
		if deleted != revoked[id] {
			return tearhost.Assert("revoke-once", fmt.Sprintf("%s deleted=%v want revoked=%v", id, deleted, revoked[id]))
		}
		if body == "" {
			return tearhost.Assert("decision-body-kept", "empty stored body "+id)
		}
		var creates, revokes int
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action='CYCLE_DECISION_CREATE'),count(*) FILTER (WHERE action='CYCLE_DECISION_REVOKE') FROM audit_log WHERE entity_id=$1`, id).Scan(&creates, &revokes); err != nil {
			return err
		}
		if creates != 1 {
			return tearhost.Assert("decision-create-audited-once", fmt.Sprintf("%s creates=%d", id, creates))
		}
		wantRevokes := 0
		if revoked[id] {
			wantRevokes = 1
		}
		if revokes != wantRevokes {
			return tearhost.Assert("decision-revoke-audited-once", fmt.Sprintf("%s revokes=%d want %d", id, revokes, wantRevokes))
		}
	}
	w2 := a.request(a.principal(false), http.MethodGet, "?cycle_start=2026-08-01", "", "")
	if w2.Code != 200 {
		return tearhost.Assert("decision-list-ok", fmt.Sprintf("status %d", w2.Code))
	}
	var list struct {
		Items              []struct{ ID string } `json:"items"`
		Previous           []struct{ ID string } `json:"previous"`
		PreviousCycleStart *string               `json:"previousCycleStart"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &list); err != nil {
		return err
	}
	for _, it := range list.Items {
		if saved[it.ID] != "2026-08-01" || revoked[it.ID] {
			return tearhost.Assert("decision-list-scoped", "item from wrong cycle or revoked: "+it.ID)
		}
	}
	hasPrev := false
	for _, id := range ids {
		if saved[id] == "2026-07-01" && !revoked[id] {
			hasPrev = true
		}
	}
	if hasPrev {
		if list.PreviousCycleStart == nil || *list.PreviousCycleStart != "2026-07-01" {
			return tearhost.Assert("decision-previous-start", fmt.Sprintf("previousCycleStart=%v", list.PreviousCycleStart))
		}
		if len(list.Previous) == 0 {
			return tearhost.Assert("decision-previous-start", "previous decisions missing")
		}
	}
	for _, it := range list.Previous {
		if saved[it.ID] != "2026-07-01" || revoked[it.ID] {
			return tearhost.Assert("decision-list-scoped", "previous from wrong cycle or revoked: "+it.ID)
		}
	}
	pos := map[string]int{}
	for i, id := range ids {
		pos[id] = i
	}
	for _, seq := range [][]struct{ ID string }{list.Items, list.Previous} {
		for i := 1; i < len(seq); i++ {
			if pos[seq[i-1].ID] > pos[seq[i].ID] {
				return tearhost.Assert("decision-oldest-first", "list not oldest-first")
			}
		}
	}
	fw := a.request(a.principal(true), http.MethodGet, "?cycle_start=2026-08-01", "", "")
	var flist struct {
		Items    []any `json:"items"`
		Previous []any `json:"previous"`
	}
	_ = json.Unmarshal(fw.Body.Bytes(), &flist)
	if len(flist.Items)+len(flist.Previous) != 0 {
		return tearhost.Assert("decision-isolation", "foreign household saw decisions")
	}
	return nil
}
