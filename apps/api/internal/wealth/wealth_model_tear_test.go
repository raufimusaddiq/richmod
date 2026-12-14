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
	pool        *pgxpool.Pool
	h           *Handler
	owner       auth.Principal
	member      auth.Principal
	foreign     auth.Principal
	household   string
	otherHH     string
	seedSrc     string
	userID      string
	foreignUID  string
	ledgerID    string
	otherLedger string
	mu          sync.Mutex
	accounts    []wmAcc
	snapshots   []wmSnap
	written     map[string]map[string]bool
	roundRace   bool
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
	Day      int    `json:"day"`
	OwnerRef string `json:"ownerref"`
	LinkRef  string `json:"linkref"`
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
	otherLedger, err := mustRow(`INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,'Foreign Ledger','BANK','FULL_LEDGER') RETURNING id`, otherHH)
	if err != nil {
		pool.Close()
		return nil, err
	}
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
		household: household, otherHH: otherHH, seedSrc: seedSrc, userID: user, foreignUID: foreignUser, ledgerID: seedLedger, otherLedger: otherLedger,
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
	vals := tearhost.GFrequency(
		tearhost.GenWeighted{Weight: 6, Gen: tearhost.GElement("0", "150", "1000", "42700000", "9223372036854775807")},
		tearhost.GenWeighted{Weight: 2, Gen: tearhost.GElement("1", "99999999999999999999")},
		tearhost.GenWeighted{Weight: 2, Gen: tearhost.GElement("-1", "01", "1.5", " 7", "")},
	)
	choices := []tearhost.Choice{
		f("create-account", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-account")}, actor,
			tearhost.GenField{Name: "name", Gen: tearhost.GElement("Tear Wealth", "Seed Broker", "", "  Trim Wealth  ")},
			tearhost.GenField{Name: "side", Gen: tearhost.GElement("ASSET", "LIABILITY", "BROKEN")},
			tearhost.GenField{Name: "type", Gen: tearhost.GElement("BANK", "CASH", "BROKERAGE", "MUTUAL_FUND", "GOLD", "LOAN", "OTHER", "BROKEN")},
			tearhost.GenField{Name: "role", Gen: tearhost.GElement("TRANSACTIONAL", "SAVINGS", "INVESTMENT", "OTHER", "BROKEN")},
			tearhost.GenField{Name: "ownerref", Gen: tearhost.GElement("none", "own", "foreign", "random")},
			tearhost.GenField{Name: "linkref", Gen: tearhost.GElement("none", "own", "foreign", "random")}),
		f("create-snapshot", tearhost.GenField{Name: "op", Gen: tearhost.GConst("create-snapshot")}, actor,
			tearhost.GenField{Name: "value", Gen: vals},
			tearhost.GenField{Name: "quantity", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GElement("", "1", "1.5")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("-1", "abc", "0.00000000001")})},
			tearhost.GenField{Name: "source", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GElement("MANUAL", "DOCUMENT", "SYSTEM")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("BROKEN")})},
			tearhost.GenField{Name: "mode", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 6, Gen: tearhost.GConst("complete")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("missing", "extra")})},
			tearhost.GenField{Name: "day", Gen: tearhost.GInt(1, 3)},
			tearhost.GenField{Name: "obsmode", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 3, Gen: tearhost.GElement("none", "match")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("mismatch", "matchdoc", "matchfin", "matchfinignored")})}),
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
			tearhost.GenField{Name: "mode", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 4, Gen: tearhost.GConst("values")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("observed-shift", "membership-shift", "add-later-account")})},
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
	corrVals := map[string]map[string]bool{}
	for i := range acts {
		if acts[i].Op == "correct-snapshot" && acts[i].Mode == "values" && replies[i].Status == 204 {
			if corrVals[replies[i].ID] == nil {
				corrVals[replies[i].ID] = map[string]bool{}
			}
			corrVals[replies[i].ID][acts[i].Value] = true
		}
	}
	for i := range acts {
		if acts[i].Op == "correct-snapshot" && acts[i].Mode == "values" && replies[i].Status == 204 && len(corrVals[replies[i].ID]) > 1 {
			replies[i].ObsVal = "multi-corr"
		}
	}
	a.mu.Lock()
	a.written = map[string]map[string]bool{}
	a.roundRace = false
	for i := range acts {
		if acts[i].Actor == "owner" && ((acts[i].Op == "create-account" && replies[i].Status == 201) || (acts[i].Op == "patch-account" && acts[i].Mode == "deactivate" && replies[i].Status == 204)) {
			a.roundRace = true
		}
	}
	for i := range acts {
		if acts[i].Op == "correct-snapshot" && acts[i].Mode == "values" && replies[i].Status == 204 {
			if a.written[replies[i].ID] == nil {
				a.written[replies[i].ID] = map[string]bool{}
			}
			a.written[replies[i].ID][acts[i].Value] = true
		}
	}
	a.mu.Unlock()
	for i := range acts {
		if err := wmJudge(a, st, acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	for snapID, vals := range corrVals {
		if len(vals) <= 1 {
			continue
		}
		a.mu.Lock()
		for si := range a.snapshots {
			if a.snapshots[si].ID == snapID && len(a.snapshots[si].Members) > 0 {
				var dbVal string
				_ = a.pool.QueryRow(context.Background(), `SELECT value_idr::text FROM wealth_snapshot_item WHERE snapshot_id=$1 AND wealth_account_id=$2`, snapID, a.snapshots[si].Members[0]).Scan(&dbVal)
				if dbVal != "" {
					for k := range a.snapshots[si].Values {
						a.snapshots[si].Values[k] = dbVal
					}
				}
			}
		}
		a.mu.Unlock()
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
		m := map[string]any{"name": act.Name, "side": act.Side, "wealthType": act.Type, "usageRole": act.Role}
		if ref, ok := a.ownerRefID(act.OwnerRef); ok {
			m["ownerUserId"] = ref
		}
		if ref, ok := a.refID(act.LinkRef); ok {
			m["linkedAccountId"] = ref
		}
		b, _ := json.Marshal(m)
		var preExists int
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM wealth_account WHERE household_id=$1 AND name=$2`, a.household, strings.TrimSpace(act.Name)).Scan(&preExists)
		rec := a.serve(p, http.MethodPost, "/api/v1/wealth/accounts", "", b, a.h.Accounts)
		r := smReply2{Op: act.Op, Status: rec.Code, Body: rec.Body.String(), Exists: preExists > 0}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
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
		day := act.Day
		if day < 1 || day > 28 {
			day = 1
		}
		observed := fmt.Sprintf("2026-08-%02dT00:00:00+07:00", day)
		var obsID *string
		var obs *wmObsSeed
		if act.ObsMode != "none" && len(active) > 0 {
			obs = a.seedObservation(active[0], act)
			if obs != nil {
				obsID = &obs.ID
			}
		}
		body := map[string]any{"observedAt": observed, "items": items}
		if obsID != nil {
			body["observationId"] = *obsID
		}
		b, _ := json.Marshal(body)
		rec := a.serve(p, http.MethodPost, "/api/v1/wealth/snapshots", "", b, a.h.Snapshots)
		r := smReply2{Op: act.Op, Status: rec.Code, Body: rec.Body.String(), Observed: observed}
		if obs != nil {
			r.ObsID = obs.ID
			r.FinID = obs.FinID
			r.RevID = obs.RevID
			r.DocID = obs.DocID
			r.SrcID = obs.SrcID
			r.ObsVal = obs.Value
		}
		if rec.Code == http.StatusCreated {
			var c struct {
				ID string `json:"id"`
			}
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
			snap := wmSnap{ID: c.ID, Observed: observed, Members: members, Values: values, ItemIDs: map[string]string{}}
			if obs != nil {
				snap.ObsID = obs.ID
			}
			a.snapshots = append(a.snapshots, snap)
			a.mu.Unlock()
			a.captureItemIDs(c.ID)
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
		if act.Mode == "add-later-account" {
			extra := ""
			for _, acc := range a.activeIDs() {
				inSnap := false
				for _, mid := range snap.Members {
					if mid == acc.ID {
						inSnap = true
					}
				}
				if !inSnap {
					extra = acc.ID
				}
			}
			if extra != "" {
				items = append(items, map[string]any{"wealthAccountId": extra, "valueIdr": act.Value, "source": "MANUAL"})
			}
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
	ObsID    string `json:"obsId,omitempty"`
	FinID    string `json:"finId,omitempty"`
	RevID    string `json:"revId,omitempty"`
	DocID    string `json:"docId,omitempty"`
	SrcID    string `json:"srcId,omitempty"`
	ObsVal   string `json:"obsVal,omitempty"`
	Exists   bool   `json:"exists,omitempty"`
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

type wmObsSeed struct {
	ID    string
	FinID string
	RevID string
	DocID string
	SrcID string
	Value string
}

func (a *wmApp) refID(kind string) (string, bool) {
	switch kind {
	case "own":
		return a.ledgerID, a.ledgerID != ""
	case "foreign":
		return a.otherLedger, a.otherLedger != ""
	case "random":
		return "00000000-0000-4000-8000-000000000099", true
	}
	return "", false
}

func (a *wmApp) ownerRefID(kind string) (string, bool) {
	switch kind {
	case "own":
		return a.userID, a.userID != ""
	case "foreign":
		return a.foreignUID, a.foreignUID != ""
	case "random":
		return "00000000-0000-4000-8000-000000000099", true
	}
	return "", false
}

func (a *wmApp) captureItemIDs(snapshotID string) {
	rows, err := a.pool.Query(context.Background(), `SELECT wealth_account_id::text,id::text FROM wealth_snapshot_item WHERE snapshot_id=$1`, snapshotID)
	if err != nil {
		return
	}
	defer rows.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.snapshots {
		if a.snapshots[i].ID == snapshotID {
			for rows.Next() {
				var acc, item string
				if err := rows.Scan(&acc, &item); err == nil {
					a.snapshots[i].ItemIDs[acc] = item
				}
			}
		}
	}
}

func (a *wmApp) seedObservation(acc wmAcc, act wmAction) *wmObsSeed {
	bg := context.Background()
	val := act.Value
	if act.ObsMode == "mismatch" {
		val = "999"
	}
	terminal := act.ObsMode == "match" && act.Value == "1"
	status := "PENDING"
	hint := "Hint"
	if terminal {
		status = "APPLIED"
		hint = "TerminalSeed"
	}
	var finID, revID, docID, srcID string
	isFin := act.ObsMode == "matchfin" || act.ObsMode == "matchfinignored"
	isDoc := act.ObsMode == "matchdoc"
	if isFin || act.ObsMode == "matchfinignored" {
		if err := a.pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2||$1::text),'hex'),'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("wm-fin-%d", time.Now().UnixNano())).Scan(&srcID); err != nil {
			return nil
		}
		finStatus := "PENDING"
		if act.ObsMode == "matchfinignored" {
			finStatus = "IGNORED"
		}
		if err := a.pool.QueryRow(bg, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'WEALTH_VALUE','{}',$3) RETURNING id`, a.household, srcID, finStatus).Scan(&finID); err != nil {
			return nil
		}
	}
	if isDoc {
		var attID string
		if err := a.pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),decode(md5($2||$1::text),'hex'),'NEEDS_REVIEW') RETURNING id`, a.household, fmt.Sprintf("wm-doc-%d", time.Now().UnixNano())).Scan(&srcID); err != nil {
			return nil
		}
		if err := a.pool.QueryRow(bg, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,decode(md5($2||$1::text),'hex'),'image/png',100,10,10,$3) RETURNING id`, a.household, fmt.Sprintf("h-%d", time.Now().UnixNano()), fmt.Sprintf("%s/%d.png", a.household, time.Now().UnixNano())).Scan(&attID); err != nil {
			return nil
		}
		if err := a.pool.QueryRow(bg, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'WEALTH_OBSERVATION','NEEDS_REVIEW') RETURNING id`, a.household, srcID, attID).Scan(&docID); err != nil {
			return nil
		}
	}
	var wobs string
	var finArg any
	if finID != "" {
		finArg = finID
	}
	var docArg any
	if docID != "" {
		docArg = docID
	}
	if err := a.pool.QueryRow(bg, `INSERT INTO wealth_observation(household_id,document_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,status,financial_email_observation_id) VALUES($1,$2,$3,'Tear',$6,$4,$5,$7) RETURNING id`, a.household, docArg, acc.ID, val, status, hint, finArg).Scan(&wobs); err != nil {
		return nil
	}
	if isDoc || isFin || act.ObsMode == "match" {
		_ = a.pool.QueryRow(bg, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN','{"version":1,"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}'::jsonb) RETURNING id`, a.household, wobs).Scan(&revID)
	}
	return &wmObsSeed{ID: wobs, FinID: finID, RevID: revID, DocID: docID, SrcID: srcID, Value: val}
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
	if act.Actor == "foreign" && act.Op == "correct-snapshot" && r.Status == 204 {
		return tearhost.Assert("household-isolation", "foreign correct-snapshot succeeded")
	}
	if act.Actor == "foreign" && act.Op == "create-snapshot" && r.Status == 201 {
		return tearhost.Assert("household-isolation", "foreign create-snapshot succeeded in own household")
	}
	if acctWrites && act.Actor == "member" && r.Status < 400 {
		return tearhost.Assert("owner-gated-wealth", fmt.Sprintf("%s by member succeeded (%d)", act.Op, r.Status))
	}
	if act.Actor == "foreign" {
		return nil
	}
	if acctWrites && act.Actor == "member" {
		return nil
	}
	if act.Actor == "member" {
		if err := wmJudgeSnapshot(a, st, act, r, true); err != nil {
			return err
		}
		if act.Op == "correct-snapshot" && act.Mode == "values" && wmMoneyValid(act.Value) && r.Status != 204 {
			return tearhost.Assert("snapshot-correct-historical-members", fmt.Sprintf("member valid correction refused %d body=%s", r.Status, r.Body))
		}
		if act.Op == "correct-snapshot" && act.Mode == "values" && r.Status == 204 {
			var audits int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='wealth_snapshot' AND entity_id=$2 AND action='WEALTH_SNAPSHOT_UPDATE'`, a.household, r.ID).Scan(&audits)
			if audits < 1 {
				return tearhost.Assert("snapshot-correction-audited", "no WEALTH_SNAPSHOT_UPDATE audit for member correction "+r.ID)
			}
		}
		if act.Op == "correct-snapshot" && act.Mode == "values" && r.Status == 204 && wmMoneyValid(act.Value) && r.ObsVal != "multi-corr" {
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
		return nil
	}
	switch act.Op {
	case "create-account":
		valid := strings.TrimSpace(act.Name) != "" && wmValidSide(act.Side, act.Type, act.Role) && act.OwnerRef != "foreign" && act.OwnerRef != "random" && act.LinkRef != "foreign" && act.LinkRef != "random"
		if valid && r.Exists {
			if r.Status != 409 {
				return tearhost.Assert("wealth-account-duplicate-name", fmt.Sprintf("duplicate name %q got %d, want 409", strings.TrimSpace(act.Name), r.Status))
			}
			return nil
		}
		if valid && r.Status != 201 {
			if r.Status == 409 {
				return nil
			}
			return tearhost.Assert("wealth-account-valid", fmt.Sprintf("name=%q side=%s type=%s role=%s owner=%s link=%s got %d %s", act.Name, act.Side, act.Type, act.Role, act.OwnerRef, act.LinkRef, r.Status, r.Body))
		}
		if !valid && r.Status == 201 {
			return tearhost.Assert("wealth-account-invalid", fmt.Sprintf("name=%q side=%s type=%s role=%s owner=%s link=%s accepted", act.Name, act.Side, act.Type, act.Role, act.OwnerRef, act.LinkRef))
		}
		if r.Status == 201 {
			st.Accounts[r.ID] = act.Side
			var audits int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='wealth_account' AND entity_id=$2 AND action='WEALTH_ACCOUNT_CREATE'`, a.household, r.ID).Scan(&audits)
			if audits != 1 {
				return tearhost.Assert("wealth-account-audited-once", fmt.Sprintf("account %s has %d CREATE audits", r.ID, audits))
			}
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
		if err := wmJudgeSnapshot(a, st, act, r, false); err != nil {
			return err
		}
	case "correct-snapshot":
		if act.Mode == "observed-shift" && r.Status == 204 {
			return tearhost.Assert("snapshot-observed-immutable", "observedAt change accepted")
		}
		if act.Mode == "membership-shift" || act.Mode == "add-later-account" {
			a.mu.Lock()
			var members []string
			for _, s := range a.snapshots {
				if s.ID == r.ID {
					members = s.Members
				}
			}
			a.mu.Unlock()
			var dbMembers []string
			rows, err := a.pool.Query(context.Background(), `SELECT wealth_account_id::text FROM wealth_snapshot_item WHERE snapshot_id=$1`, r.ID)
			if err == nil {
				for rows.Next() {
					var m string
					_ = rows.Scan(&m)
					dbMembers = append(dbMembers, m)
				}
				_ = rows.Err()
				rows.Close()
			}
			if len(dbMembers) != len(members) {
				return tearhost.Assert("snapshot-membership-frozen", fmt.Sprintf("%s changed membership %v -> %v (status %d)", act.Mode, members, dbMembers, r.Status))
			}
		}
		if act.Mode == "values" && r.Status == 204 && !wmMoneyValid(act.Value) {
			return tearhost.Assert("snapshot-correct-invalid", fmt.Sprintf("value %q accepted on correct", act.Value))
		}
		if act.Mode == "values" && wmMoneyValid(act.Value) && r.Status != 204 {
			return tearhost.Assert("snapshot-correct-historical-members", fmt.Sprintf("valid correction of original members refused %d body=%s", r.Status, r.Body))
		}
		if act.Mode == "values" && r.Status == 204 {
			var audits int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_type='wealth_snapshot' AND entity_id=$2 AND action='WEALTH_SNAPSHOT_UPDATE'`, a.household, r.ID).Scan(&audits)
			if audits < 1 {
				return tearhost.Assert("snapshot-correction-audited", "no WEALTH_SNAPSHOT_UPDATE audit for "+r.ID)
			}
			a.mu.Lock()
			var snap *wmSnap
			for i := range a.snapshots {
				if a.snapshots[i].ID == r.ID {
					snap = &a.snapshots[i]
				}
			}
			a.mu.Unlock()
			if snap != nil && len(snap.ItemIDs) > 0 {
				for accID, itemID := range snap.ItemIDs {
					var got string
					_ = a.pool.QueryRow(context.Background(), `SELECT id::text FROM wealth_snapshot_item WHERE snapshot_id=$1 AND wealth_account_id=$2`, r.ID, accID).Scan(&got)
					if got != itemID {
						return tearhost.Assert("snapshot-item-ids-preserved", fmt.Sprintf("item for %s changed %s -> %s", accID, itemID, got))
					}
				}
			}
		}
		if act.Mode == "values" && r.Status == 204 && wmMoneyValid(act.Value) && r.ObsVal != "multi-corr" {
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

func wmJudgeSnapshot(a *wmApp, st *wmState, act wmAction, r smReply2, member bool) error {
	bg := context.Background()
	complete := act.Mode == "complete"
	valsOK := wmMoneyValid(act.Value)
	qOK := act.Quantity == "" || wmDecimalValid(act.Quantity)
	srcOK := act.Source == "MANUAL" || act.Source == "DOCUMENT" || act.Source == "SYSTEM"
	terminalEll := act.ObsMode == "match" && act.Value == "1"
	obsOK := act.ObsMode != "mismatch" && !terminalEll
	valid := complete && valsOK && qOK && srcOK && obsOK
	if !valid && r.Status == 201 {
		return tearhost.Assert("snapshot-create-invalid", fmt.Sprintf("mode=%s value=%q qty=%q source=%s obs=%s accepted", act.Mode, act.Value, act.Quantity, act.Source, act.ObsMode))
	}
	if r.ObsID != "" {
		var ostatus string
		_ = a.pool.QueryRow(bg, `SELECT status FROM wealth_observation WHERE id=$1`, r.ObsID).Scan(&ostatus)
		if terminalEll {
			if ostatus != "APPLIED" {
				return tearhost.Assert("terminal-observation-unchanged", fmt.Sprintf("terminal observation became %s", ostatus))
			}
			if r.Status == 201 {
				return tearhost.Assert("terminal-observation-not-reapplied", "snapshot created against terminal observation")
			}
		} else if act.ObsMode != "none" {
			if r.Status == 201 && (act.ObsMode == "match" || act.ObsMode == "matchdoc" || act.ObsMode == "matchfin" || act.ObsMode == "matchfinignored") {
				if ostatus != "APPLIED" {
					return tearhost.Assert("observation-settled-once", fmt.Sprintf("observation %s is %s after matched snapshot, want APPLIED", r.ObsID, ostatus))
				}
				if r.RevID != "" {
					var rstatus, raction string
					_ = a.pool.QueryRow(bg, `SELECT status,COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, r.RevID).Scan(&rstatus, &raction)
					if rstatus != "RESOLVED" || raction != "SNAPSHOT_CREATED" {
						return tearhost.Assert("observation-review-resolved", fmt.Sprintf("review %s is %s/%s", r.RevID, rstatus, raction))
					}
				}
				if r.DocID != "" {
					var dstatus string
					_ = a.pool.QueryRow(bg, `SELECT status FROM document WHERE id=$1`, r.DocID).Scan(&dstatus)
					if dstatus != "EXTRACTED" {
						return tearhost.Assert("document-observation-settled", fmt.Sprintf("document %s is %s after matched snapshot", r.DocID, dstatus))
					}
				}
				if r.SrcID != "" {
					var sstatus string
					_ = a.pool.QueryRow(bg, `SELECT processing_status FROM source_event WHERE id=$1`, r.SrcID).Scan(&sstatus)
					if sstatus != "PROCESSED" {
						return tearhost.Assert("document-observation-settled", fmt.Sprintf("source %s is %s after matched snapshot", r.SrcID, sstatus))
					}
				}
				if r.FinID != "" {
					var fstatus string
					_ = a.pool.QueryRow(bg, `SELECT status FROM financial_email_observation WHERE id=$1`, r.FinID).Scan(&fstatus)
					if act.ObsMode == "matchfinignored" {
						if fstatus != "IGNORED" {
							return tearhost.Assert("terminal-financial-observation-kept", fmt.Sprintf("financial observation rewritten to %s", fstatus))
						}
					} else if fstatus != "APPLIED" {
						return tearhost.Assert("financial-observation-settled", fmt.Sprintf("financial observation %s is %s", r.FinID, fstatus))
					}
				}
			} else if r.Status != 201 && ostatus == "APPLIED" && !terminalEll {
				return tearhost.Assert("observation-unchanged-on-refusal", fmt.Sprintf("observation %s applied despite refused snapshot (%d)", r.ObsID, r.Status))
			}
		}
	}
	if r.Status == 201 {
		a.mu.Lock()
		for _, s := range a.snapshots {
			if s.ID == r.ID {
				st.Snaps = append(st.Snaps, s)
			}
		}
		a.mu.Unlock()
		var dup int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_snapshot WHERE household_id=$1 AND observed_at=$2`, a.household, r.Observed).Scan(&dup)
		if dup > 1 {
			return tearhost.Assert("one-snapshot-per-observed-at", fmt.Sprintf("%d snapshots at %s", dup, r.Observed))
		}
	} else if valid {
		var pre int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_snapshot WHERE household_id=$1 AND observed_at=$2`, a.household, r.Observed).Scan(&pre)
		a.mu.Lock()
		race := a.roundRace
		a.mu.Unlock()
		if pre == 0 && !member && !(race && strings.Contains(r.Body, "exactly every active")) {
			return tearhost.Assert("snapshot-create-valid", fmt.Sprintf("valid snapshot at %s refused %d body=%s", r.Observed, r.Status, r.Body))
		}
		if pre == 0 {
			var itemsAt int
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM wealth_snapshot_item i JOIN wealth_snapshot s ON s.id=i.snapshot_id WHERE s.household_id=$1 AND s.observed_at=$2`, a.household, r.Observed).Scan(&itemsAt)
			if itemsAt != 0 {
				return tearhost.Assert("snapshot-no-partial-rows", "refused snapshot left items")
			}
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
				a.mu.Lock()
				okVals := a.written != nil && a.written[id] != nil && a.written[id][got]
				a.mu.Unlock()
				if !okVals {
					return tearhost.Mismatch("snapshot-value-exact", cur, got)
				}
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
