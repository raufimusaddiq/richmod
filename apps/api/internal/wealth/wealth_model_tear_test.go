package wealth

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type wmApp struct {
	pool      *pgxpool.Pool
	h         *Handler
	owner     auth.Principal
	member    auth.Principal
	foreign   auth.Principal
	household string
	otherHH   string
	seedSrc   string
	mu        sync.Mutex
	accounts  []wmAcc
	snapshots []wmSnap
}

type wmAcc struct {
	ID   string `json:"id"`
	Side string `json:"side"`
}

type wmSnap struct {
	ID        string            `json:"id"`
	Observed  string            `json:"observed"`
	Members   []string          `json:"members"`
	Values    map[string]string `json:"values"`
	ItemIDs   map[string]string `json:"itemIds"`
	ObsID     string            `json:"obsId"`
	ObsStatus string            `json:"obsStatus"`
}

type wmState struct {
	Snaps    []wmSnap          `json:"snaps"`
	Accounts map[string]string `json:"accounts"`
}

type wmAction struct {
	Op       string `json:"op"`
	Actor    string `json:"actor"`
	Name     string `json:"name"`
	Side     string `json:"side"`
	Type     string `json:"type"`
	Role     string `json:"role"`
	Idx      int    `json:"idx"`
	Mode     string `json:"mode"`
	Value    string `json:"value"`
	Quantity string `json:"quantity"`
	Source   string `json:"source"`
	ObsMode  string `json:"obsmode"`
}

type wmReply struct {
	Op     string `json:"op"`
	ID     string `json:"id,omitempty"`
	Status int    `json:"status"`
	Body   string `json:"body,omitempty"`
}

var wmMoney = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func init() {
	RegisterTear(wealthModelDef())
}

func wealthModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "wealth-model",
			Description: "manual snapshots over the complete active set, exact IDR totals, observation settlement",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &wmState{Accounts: map[string]string{}, Snaps: []wmSnap{}} },
		Open:     wmOpen,
		Close: func(app any) error {
			app.(*wmApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: wmChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := wmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: wmRound,
		Check: wmCheck,
	}
}

func wmOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "wealth-model")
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
	user, err := mustRow(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("wm-%s@example.test", trial.Prefix))
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
		pool.Close()
		return nil, err
	}
	memberID, err := mustRow(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, fmt.Sprintf("wm-m-%s@example.test", trial.Prefix))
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
	foreignUser, err := mustRow(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Foreign','unused') RETURNING id`, fmt.Sprintf("wm-f-%s@example.test", trial.Prefix))
	if err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, otherHH, foreignUser); err != nil {
		pool.Close()
		return nil, err
	}
	brokerID, err := mustRow(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Seed Broker','ASSET','BROKERAGE','INVESTMENT') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	cashID, err := mustRow(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Seed Cash','ASSET','CASH','TRANSACTIONAL') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	loanID, err := mustRow(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Seed Loan','LIABILITY','LOAN','OTHER') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	seedLedger, err := mustRow(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Seed Ledger','BANK','FULL_LEDGER') RETURNING id`, household)
	if err != nil {
		pool.Close()
		return nil, err
	}
	_ = seedLedger
	seedSrc, err := mustRow(`INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,default_wealth_account_id,status,created_by_user_id) VALUES($1,'Blocked Provider','blocked@example.test',ARRAY['CASH_MOVEMENT']::text[],$2,'ACTIVE',$3) RETURNING id`, household, brokerID, user)
	if err != nil {
		pool.Close()
		return nil, err
	}
	p := func(uid, hh, role string) auth.Principal {
		return auth.Principal{UserID: uid, HouseholdID: hh, HasHousehold: true, HouseholdRole: role}
	}
	return &wmApp{
		pool: pool, h: NewHandler(pool),
		owner: p(user, household, "OWNER"), member: p(memberID, household, "MEMBER"), foreign: p(foreignUser, otherHH, "OWNER"),
		household: household, otherHH: otherHH, seedSrc: seedSrc,
		accounts: []wmAcc{{ID: brokerID, Side: "ASSET"}, {ID: cashID, Side: "ASSET"}, {ID: loanID, Side: "LIABILITY"}},
	}, nil
}

func (a *wmApp) principal(actor string) auth.Principal {
	switch actor {
	case "member":
		return a.member
	case "foreign":
		return a.foreign
	default:
		return a.owner
	}
}

func (a *wmApp) serve(p auth.Principal, method, path, id string, body []byte, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	if id != "" {
		r.SetPathValue("id", id)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	rec := httptest.NewRecorder()
	handle(rec, r)
	return rec
}

func (a *wmApp) activeIDs() []wmAcc {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []wmAcc
	for _, acc := range a.accounts {
		var active bool
		if err := a.pool.QueryRow(context.Background(), `SELECT active FROM wealth_account WHERE id=$1 AND household_id=$2`, acc.ID, a.household).Scan(&active); err == nil && active {
			out = append(out, acc)
		}
	}
	return out
}

func wmChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*wmApp)
	a.mu.Lock()
	na := len(a.accounts)
	ns := len(a.snapshots)
	a.mu.Unlock()
	actor := tearhost.GenField{Name: "actor", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 6, Gen: tearhost.GConst("owner")}, tearhost.GenWeighted{Weight: 2, Gen: tearhost.GConst("member")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("foreign")})}
	f := func(name string, fields ...tearhost.GenField) tearhost.Choice {
		return tearhost.Generated(name, tearhost.GObject(fields...), 1)
	}
	vals := tearhost.GElement("0", "1", "150", "1000", "42700000", "9223372036854775807", "99999999999999999999", "-1", "01", "1.5", " 7", "")
	choices := []tearhost.Choice{
		f("create-account", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-account")}, actor,
			tearhost.GenField{Name: "name", Gen: tearhost.GElement("Tear Wealth", "Seed Broker", "", "  Trim Wealth  ")},
			tearhost.GenField{Name: "side", Gen: tearhost.GElement("ASSET", "LIABILITY", "BROKEN")},
			tearhost.GenField{Name: "type", Gen: tearhost.GElement("BANK", "CASH", "BROKERAGE", "MUTUAL_FUND", "GOLD", "LOAN", "OTHER", "BROKEN")},
			tearhost.GenField{Name: "role", Gen: tearhost.GElement("TRANSACTIONAL", "SAVINGS", "INVESTMENT", "OTHER", "BROKEN")}),
		f("create-snapshot", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-snapshot")}, actor,
			tearhost.GenField{Name: "value", Gen: vals},
			tearhost.GenField{Name: "quantity", Gen: tearhost.GElement("", "1", "1.5", "-1", "abc", "0.00000000001")},
			tearhost.GenField{Name: "source", Gen: tearhost.GElement("MANUAL", "DOCUMENT", "SYSTEM", "BROKEN")},
			tearhost.GenField{Name: "mode", Gen: tearhost.GElement("complete", "missing", "extra")},
			tearhost.GenField{Name: "obsmode", Gen: tearhost.GElement("none", "match", "mismatch")}),
	}
	if na > 0 {
		choices = append(choices, f("patch-account", tearhost.GenField{Name: "op", Gen: tearhost.GConst("patch-account")}, actor,
			tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(na-1))},
			tearhost.GenField{Name: "mode", Gen: tearhost.GElement("deactivate", "rename", "empty", "immutable")},
			tearhost.GenField{Name: "side", Gen: tearhost.GElement("ASSET", "LIABILITY")},
			tearhost.GenField{Name: "type", Gen: tearhost.GElement("BANK", "LOAN")}))
	}
	if ns > 0 {
		choices = append(choices, f("correct-snapshot", tearhost.GenField{Name: "op", Gen: tearhost.GConst("correct-snapshot")}, actor,
			tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(ns-1))},
			tearhost.GenField{Name: "mode", Gen: tearhost.GElement("values", "observed-shift", "membership-shift")},
			tearhost.GenField{Name: "value", Gen: vals}))
	}
	return choices, nil
}

func wmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*wmApp)
	st := w.State.(*wmState)
	acts := make([]wmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]smReply2, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = wmDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range acts {
		if err := wmJudge(a, st, acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func wmDo(a *wmApp, act wmAction) smReply2 {
	p := a.principal(act.Actor)
	switch act.Op {
	case "create-account":
		b, _ := json.Marshal(map[string]any{"name": act.Name, "side": act.Side, "wealthType": act.Type, "usageRole": act.Role})
		rec := a.serve(p, http.MethodPost, "/api/v1/wealth/accounts", "", b, a.h.Accounts)
		r := smReply2{Op: act.Op, Status: rec.Code, Body: rec.Body.String()}
		if rec.Code == http.StatusCreated {
			var c struct{ ID string `json:"id"` }
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			if act.Actor == "owner" {
				a.mu.Lock()
				a.accounts = append(a.accounts, wmAcc{ID: c.ID, Side: act.Side})
				a.mu.Unlock()
			}
		}
		return r
	case "patch-account":
		a.mu.Lock()
		id := a.accounts[act.Idx].ID
		a.mu.Unlock()
		var b []byte
		switch act.Mode {
		case "deactivate":
			off := false
			b, _ = json.Marshal(map[string]any{"active": &off})
		case "rename":
			b, _ = json.Marshal(map[string]any{"name": "Renamed Wealth"})
		case "immutable":
			b, _ = json.Marshal(map[string]any{"side": act.Side, "wealthType": act.Type, "name": "Renamed Wealth"})
		default:
			b = []byte(`{}`)
		}
		rec := a.serve(p, http.MethodPatch, "/api/v1/wealth/accounts/"+id, id, b, a.h.PatchAccount)
		return smReply2{Op: act.Op, ID: id, Status: rec.Code, Body: rec.Body.String()}
	case "create-snapshot":
		active := a.activeIDs()
		items := snapshotItems(active, act.Value, act.Quantity, act.Source, act.Mode, a)
		observed := fmt.Sprintf("2026-08-%02dT00:00:00+07:00", 1+int(time.Now().UnixNano()%27))
		var obsID *string
		if act.ObsMode != "none" && len(active) > 0 {
			oid, _ := a.seedObservation(active[0], act)
			obsID = &oid
		}
		body := map[string]any{"observedAt": observed, "items": items}
		if obsID != nil {
			body["observationId"] = *obsID
		}
		b, _ := json.Marshal(body)
		rec := a.serve(p, http.MethodPost, "/api/v1/wealth/snapshots", "", b, a.h.Snapshots)
		r := smReply2{Op: act.Op, Status: rec.Code, Body: rec.Body.String(), Observed: observed}
		if rec.Code == http.StatusCreated {
			var c struct{ ID string `json:"id"` }
			_ = json.Unmarshal(rec.Body.Bytes(), &c)
			r.ID = c.ID
			a.mu.Lock()
			members := make([]string, len(items))
			for i, it := range items {
				members[i] = it["wealthAccountId"].(string)
			}
			values := map[string]string{}
			for i := range items {
				values[items[i]["wealthAccountId"].(string)] = items[i]["valueIdr"].(string)
			}
			a.snapshots = append(a.snapshots, wmSnap{ID: c.ID, Observed: observed, Members: members, Values: values})
			a.mu.Unlock()
		}
		return r
	case "correct-snapshot":
		a.mu.Lock()
		snap := a.snapshots[act.Idx]
		a.mu.Unlock()
		observed := snap.Observed
		if act.Mode == "observed-shift" {
			observed = "2026-09-15T00:00:00+07:00"
		}
		items := make([]map[string]any, 0, len(snap.Members))
		for _, mid := range snap.Members {
			v := snap.Values[mid]
			if act.Mode == "values" {
				v = act.Value
			}
			items = append(items, map[string]any{"wealthAccountId": mid, "valueIdr": v, "source": "MANUAL"})
		}
		if act.Mode == "membership-shift" && len(items) > 0 {
			items = items[:len(items)-1]
		}
		b, _ := json.Marshal(map[string]any{"observedAt": observed, "items": items})
		rec := a.serve(p, http.MethodPut, "/api/v1/wealth/snapshots/"+snap.ID, snap.ID, b, a.h.CorrectSnapshot)
		return smReply2{Op: act.Op, ID: snap.ID, Status: rec.Code, Body: rec.Body.String(), Observed: observed}
	}
	return smReply2{Op: act.Op, Status: -1}
}

type smReply2 struct {
	Op       string `json:"op"`
	ID       string `json:"id,omitempty"`
	Status   int    `json:"status"`
	Body     string `json:"body,omitempty"`
	Observed string `json:"observed,omitempty"`
}

func snapshotItems(active []wmAcc, value, quantity, source, mode string, a *wmApp) []map[string]any {
	items := make([]map[string]any, 0, len(active))
	for _, acc := range active {
		it := map[string]any{"wealthAccountId": acc.ID, "valueIdr": value, "source": source}
		if quantity != "" {
			it["quantity"] = quantity
		}
		items = append(items, it)
	}
	switch mode {
	case "missing":
		if len(items) > 1 {
			items = items[:len(items)-1]
		}
	case "extra":
		items = append(items, map[string]any{"wealthAccountId": "00000000-0000-4000-8000-000000000099", "valueIdr": value, "source": source})
	}
	return items
}

func (a *wmApp) seedObservation(acc wmAcc, act wmAction) (string, error) {
	bg := context.Background()
	var id string
	val := act.Value
	if act.ObsMode == "mismatch" {
		val = "999"
	}
	status := "PENDING"
	hint := "Hint"
	if act.Value == "1" {
		status = "APPLIED"
		hint = "TerminalSeed"
	}
	err := a.pool.QueryRow(bg, `INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,status) VALUES($1,$2,'Tear',$5,$3,$4) RETURNING id`, a.household, acc.ID, val, status, hint).Scan(&id)
	return id, err
}

func wmValidSide(side, typ, role string) bool {
	assets := map[string]bool{"BANK": true, "CASH": true, "EWALLET": true, "MUTUAL_FUND": true, "GOLD": true, "BROKERAGE": true, "DEPOSIT": true, "CRYPTO": true, "OTHER": true}
	roles := map[string]bool{"TRANSACTIONAL": true, "SAVINGS": true, "INVESTMENT": true, "OTHER": true}
	return side == "ASSET" && assets[typ] && roles[role] || side == "LIABILITY" && (typ == "LOAN" || typ == "OTHER") && role == "OTHER"
}

func wmJudge(a *wmApp, st *wmState, act wmAction, r smReply2) error {
	if r.Status >= 500 {
		return tearhost.Assert("wealth-no-5xx", fmt.Sprintf("%s actor=%s got %d body=%s", act.Op, act.Actor, r.Status, r.Body))
	}
	acctWrites := act.Op == "create-account" || act.Op == "patch-account"
	if act.Actor == "foreign" && act.Op == "patch-account" && r.Status == 204 {
		return tearhost.Assert("household-isolation", "patch-account of own-household row by foreign succeeded")
	}
	if acctWrites && act.Actor == "member" && r.Status < 400 {
		return tearhost.Assert("owner-gated-wealth", fmt.Sprintf("%s by member succeeded (%d)", act.Op, r.Status))
	}
	if act.Actor != "owner" {
		return nil
	}
	switch act.Op {
	case "create-account":
		valid := strings.TrimSpace(act.Name) != "" && wmValidSide(act.Side, act.Type, act.Role)
		if valid && r.Status != 201 {
			if r.Status == 409 {
				return nil
			}
			return tearhost.Assert("wealth-account-valid", fmt.Sprintf("name=%q side=%s type=%s role=%s got %d %s", act.Name, act.Side, act.Type, act.Role, r.Status, r.Body))
		}
		if !valid && r.Status == 201 {
			return tearhost.Assert("wealth-account-invalid", fmt.Sprintf("name=%q side=%s type=%s role=%s accepted", act.Name, act.Side, act.Type, act.Role))
		}
		if r.Status == 201 {
			st.Accounts[r.ID] = act.Side
		}
	case "patch-account":
		if act.Mode == "immutable" && r.Status == 204 {
			return tearhost.Assert("wealth-side-type-immutable", "side/wealthType patch accepted via 204")
		}
		if act.Mode == "empty" && r.Status == 204 {
			return tearhost.Assert("wealth-patch-needs-change", "empty patch succeeded")
		}
		if act.Mode == "deactivate" && r.Status == 204 {
			var active bool
			_ = a.pool.QueryRow(context.Background(), `SELECT active FROM wealth_account WHERE id=$1`, r.ID).Scan(&active)
			if !active {
				var blocked int
				_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM financial_email_source WHERE household_id=$1 AND default_wealth_account_id=$2 AND status='ACTIVE'`, a.household, r.ID).Scan(&blocked)
				if blocked > 0 {
					return tearhost.Assert("active-source-blocks-deactivation", "deactivated account still defaults an ACTIVE source")
				}
			}
		}
	case "create-snapshot":
		complete := act.Mode == "complete"
		valsOK := wmMoneyValid(act.Value)
		qOK := act.Quantity == "" || wmDecimalValid(act.Quantity)
		srcOK := act.Source == "MANUAL" || act.Source == "DOCUMENT" || act.Source == "SYSTEM"
		obsOK := act.ObsMode != "mismatch" && !(act.ObsMode == "match" && act.Value == "1")
		if !(complete && valsOK && qOK && srcOK && obsOK) && r.Status == 201 {
			return tearhost.Assert("snapshot-create-invalid", fmt.Sprintf("mode=%s value=%q qty=%q source=%s obs=%s accepted", act.Mode, act.Value, act.Quantity, act.Source, act.ObsMode))
		}
		if r.Status == 201 {
			a.mu.Lock()
			for _, s := range a.snapshots {
				if s.ID == r.ID {
					st.Snaps = append(st.Snaps, s)
				}
			}
			a.mu.Unlock()
		}
	case "correct-snapshot":
		if act.Mode == "observed-shift" && r.Status == 204 {
			return tearhost.Assert("snapshot-observed-immutable", "observedAt change accepted")
		}
		if act.Mode == "membership-shift" && r.Status == 204 {
			return tearhost.Assert("snapshot-membership-frozen", "membership change accepted")
		}
		if act.Mode == "values" && r.Status == 204 && !wmMoneyValid(act.Value) {
			return tearhost.Assert("snapshot-correct-invalid", fmt.Sprintf("value %q accepted on correct", act.Value))
		}
		if act.Mode == "values" && r.Status == 204 && wmMoneyValid(act.Value) {
			a.mu.Lock()
			for i := range a.snapshots {
				if a.snapshots[i].ID == r.ID {
					for k := range a.snapshots[i].Values {
						a.snapshots[i].Values[k] = act.Value
					}
				}
			}
			a.mu.Unlock()
		}
	}
	return nil
}

func wmMoneyValid(v string) bool {
	if !wmMoney.MatchString(v) || len(v) > 20 {
		return false
	}
	n, ok := new(big.Int).SetString(v, 10)
	return ok && n.Sign() >= 0 && n.String() == v
}

func wmDecimalValid(v string) bool {
	if v == "" || strings.HasPrefix(v, "-") {
		return false
	}
	parts := strings.Split(v, ".")
	if len(parts) > 2 || len(parts[0]) == 0 || len(parts[0]) > 20 {
		return false
	}
	if len(parts) == 2 && (len(parts[1]) == 0 || len(parts[1]) > 10) {
		return false
	}
	for _, p := range parts {
		if _, ok := new(big.Int).SetString(p, 10); !ok {
			return false
		}
	}
	return true
}

func wmCheck(w *tearhost.World) error {
	a := w.App.(*wmApp)
	bg := context.Background()
	active := a.activeIDs()
	activeSet := map[string]bool{}
	for _, acc := range active {
		activeSet[acc.ID] = true
	}
	var snapCount int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_snapshot WHERE household_id=$1`, a.household).Scan(&snapCount); err != nil {
		return err
	}
	a.mu.Lock()
	known := map[string]wmSnap{}
	for _, s := range a.snapshots {
		known[s.ID] = s
	}
	a.mu.Unlock()
	if snapCount != len(known) {
		return tearhost.Mismatch("snapshot-count", len(known), snapCount)
	}
	for id, snap := range known {
		var observed time.Time
		if err := a.pool.QueryRow(bg, `SELECT observed_at FROM wealth_snapshot WHERE id=$1 AND household_id=$2`, id, a.household).Scan(&observed); err != nil {
			return tearhost.Assert("snapshot-household-owned", "snapshot "+id+" missing")
		}
		var nItems int
		if err := a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_snapshot_item WHERE snapshot_id=$1`, id).Scan(&nItems); err != nil {
			return err
		}
		if nItems != len(snap.Members) {
			return tearhost.Mismatch("snapshot-items", len(snap.Members), nItems)
		}
		if err := checkSnapshotTotals(a, id, snap); err != nil {
			return err
		}
		for mid, want := range snap.Values {
			var got string
			if err := a.pool.QueryRow(bg, `SELECT value_idr::text FROM wealth_snapshot_item WHERE snapshot_id=$1 AND wealth_account_id=$2`, id, mid).Scan(&got); err != nil {
				return tearhost.Assert("snapshot-item-kept", fmt.Sprintf("snapshot %s lost item for %s", id, mid))
			}
			cur := want
			if got != cur {
				return tearhost.Mismatch("snapshot-value-exact", cur, got)
			}
		}
	}
	var orphanObs int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_observation o WHERE o.household_id=$1 AND o.status='APPLIED' AND o.account_hint<>'TerminalSeed' AND NOT EXISTS(SELECT 1 FROM wealth_snapshot_item i JOIN wealth_snapshot s ON s.id=i.snapshot_id WHERE i.wealth_account_id=o.resolved_wealth_account_id AND s.household_id=$1)`, a.household).Scan(&orphanObs); err != nil {
		return err
	}
	if orphanObs != 0 {
		return tearhost.Assert("observation-settles-only-with-match", fmt.Sprintf("%d APPLIED observations have no snapshot containing their account", orphanObs))
	}
	var crossSnap int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_snapshot s JOIN wealth_account wa ON wa.id IN (SELECT wealth_account_id FROM wealth_snapshot_item WHERE snapshot_id=s.id) WHERE s.household_id=$1 AND wa.household_id<>$1`, a.household).Scan(&crossSnap); err != nil {
		return err
	}
	if crossSnap != 0 {
		return tearhost.Assert("household-isolation", "snapshot references foreign wealth account")
	}
	return nil
}

func checkSnapshotTotals(a *wmApp, id string, snap wmSnap) error {
	bg := context.Background()
	rows, err := a.pool.Query(bg, `SELECT a.side,i.value_idr::text FROM wealth_snapshot_item i JOIN wealth_account a ON a.id=i.wealth_account_id WHERE i.snapshot_id=$1`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	assets, liabilities := big.NewInt(0), big.NewInt(0)
	for rows.Next() {
		var side, val string
		if err := rows.Scan(&side, &val); err != nil {
			return err
		}
		n, _ := new(big.Int).SetString(val, 10)
		if side == "ASSET" {
			assets.Add(assets, n)
		} else {
			liabilities.Add(liabilities, n)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/wealth/snapshots/"+id, nil)
	req.SetPathValue("id", id)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.owner))
	a.h.Snapshot(rec, req)
	if rec.Code != 200 {
		return tearhost.Assert("snapshot-readable", fmt.Sprintf("snapshot %s read got %d", id, rec.Code))
	}
	var out struct {
		AssetTotal     string `json:"assetTotalIdr"`
		LiabilityTotal string `json:"liabilityTotalIdr"`
		NetWorth       string `json:"netWorthIdr"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return err
	}
	if out.AssetTotal != assets.String() {
		return tearhost.Mismatch("asset-total-exact", assets.String(), out.AssetTotal)
	}
	if out.LiabilityTotal != liabilities.String() {
		return tearhost.Mismatch("liability-total-exact", liabilities.String(), out.LiabilityTotal)
	}
	wantNet := new(big.Int).Sub(assets, liabilities).String()
	if out.NetWorth != wantNet {
		return tearhost.Mismatch("net-worth-exact", wantNet, out.NetWorth)
	}
	return nil
}
