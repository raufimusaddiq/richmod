package insight

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

type wmApp struct {
	pool      *pgxpool.Pool
	household string
	user      string
	q         *queue.Queue
	mu        sync.Mutex
	next      int
	ids       []string
	seedInfo  map[string]wmSeedInfo
}

type wmSeedInfo struct {
	Version      string `json:"version"`
	Completeness string `json:"completeness"`
	BadCycle     bool   `json:"bad_cycle"`
	SeedStatus   string `json:"seed_status"`
	Cutoff       string `json:"cutoff"`
	LateExpense  string `json:"late_expense"`
}

type wmState struct {
	IDs         map[string]bool   `json:"ids"`
	LastOutcome map[string]string `json:"last_outcome"`
	LastTurns   map[string]int    `json:"last_turns"`
	Terminal    map[string]string `json:"terminal"`
	HookFailed  map[string]bool   `json:"hook_failed"`
}

type wmAction struct {
	Op           string `json:"op"`
	Slot         int    `json:"slot"`
	Health       int    `json:"health"`
	Completeness string `json:"completeness"`
	Version      string `json:"version"`
	Query        string `json:"query"`
}

func init() {
	RegisterTear(wmDef())
}

func wmDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "insight-worker-model",
			Description: "pending insights complete once, terminal states absorb, sweep fails only orphans, model stays read-only",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any {
			return &wmState{IDs: map[string]bool{}, LastOutcome: map[string]string{}, LastTurns: map[string]int{}, Terminal: map[string]string{}, HookFailed: map[string]bool{}}
		},
		Open: wmOpen,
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
	trial := testsupport.NewTrial(ctx, "insight-worker-model")
	var household, user, source, salarySource string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, time.Now().UnixNano())).Scan(&user); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user); err != nil {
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
	for _, date := range []string{"2026-08-01", "2026-09-01"} {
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
	var cat string
	if err := pool.QueryRow(bg, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, household).Scan(&cat); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,category_id,created_by_user_id,purpose) VALUES($1,'EXPENSE','CONFIRMED',1400000,'2026-08-05T12:00:00+07:00',now(),$2,$3,'GENERAL')`, household, cat, user); err != nil {
		pool.Close()
		return nil, err
	}
	return &wmApp{pool: pool, household: household, user: user, q: queue.New(pool), seedInfo: map[string]wmSeedInfo{}}, nil
}

func wmChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	st := w.State.(*wmState)
	choices := []tearhost.Choice{
		tearhost.Generated("seed", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "health", Gen: tearhost.GInt(0, 4)},
			tearhost.GenField{Name: "completeness", Gen: tearhost.GElement("1", "0.6999", "0.7000", "0.60")},
			tearhost.GenField{Name: "version", Gen: tearhost.GElement("current", "legacy")},
			tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 3)},
			tearhost.GenField{Name: "query", Gen: tearhost.GElement("ok", "badcycle", "frozen")},
		), 3),
	}
	if len(st.IDs) > 0 {
		choices = append(choices,
			tearhost.Generated("process", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("process")},
				tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 5)},
				tearhost.GenField{Name: "health", Gen: tearhost.GInt(0, 4)},
			), 4),
			tearhost.Generated("script", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("script")},
				tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 5)},
				tearhost.GenField{Name: "query", Gen: tearhost.GElement("text", "early-render", "side-effect", "mixed", "unknown-arg", "wrong-cycle", "missing-id", "dup-id", "batch-limit", "turn-limit", "phase-limit", "oversize-render", "empty-render", "double-json", "render-extra-field", "budget", "timeout-recover")},
			), 3),
			tearhost.Generated("sweep", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")},
				tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 3)},
			), 2),
			tearhost.Generated("termfail", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("termfail")},
				tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 5)},
				tearhost.GenField{Name: "query", Gen: tearhost.GElement("uuid", "nonuuid")},
			), 1),
		)
	}
	return choices, nil
}

func (a *wmApp) insightAt(slot int) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if slot < 0 || slot >= len(a.ids) {
		return "", false
	}
	return a.ids[slot], true
}

func (a *wmApp) infoOf(id string) wmSeedInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seedInfo[id]
}

type wmReply struct {
	Op          string `json:"op"`
	ID          string `json:"id,omitempty"`
	Status      int    `json:"status"`
	Kind        string `json:"kind,omitempty"`
	Turns       int    `json:"turns"`
	Leaked      bool   `json:"leaked,omitempty"`
	BudgetBad   bool   `json:"budget_bad,omitempty"`
	RenderCalls int    `json:"render_calls"`
	Before      string `json:"before,omitempty"`
	After       string `json:"after,omitempty"`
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
	replies := make([]wmReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = wmDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i, r := range replies {
		act := acts[i]
		if r.Leaked {
			return nil, tearhost.Assert("no-preloaded-facts", fmt.Sprintf("%s %s leaked financial facts into model content", act.Op, r.ID))
		}
		if r.BudgetBad && (r.Kind == "happy" || r.Kind == "script-budget") {
			return nil, tearhost.Assert("budget-matches-counters", fmt.Sprintf("%s %s stated budgets diverged from server counters", act.Op, r.ID))
		}
		if act.Op == "termfail" && r.ID != "" {
			delete(st.LastOutcome, r.ID)
			delete(st.LastTurns, r.ID)
			if err := wmJudgeHook(a, act, r); err != nil {
				return nil, err
			}
			if act.Query == "uuid" && r.Before == "PENDING" {
				st.HookFailed[r.ID] = true
			}
		}
		if r.ID != "" && r.Kind != "" && r.Kind != "noop" && act.Op != "seed" {
			st.LastOutcome[r.ID] = r.Kind
			st.LastTurns[r.ID] = r.Turns
		}
		if act.Op == "sweep" {
			for id := range st.LastOutcome {
				delete(st.LastOutcome, id)
				delete(st.LastTurns, id)
			}
		}
		if act.Op == "seed" && r.Status == 201 {
			st.IDs[r.ID] = true
		}
	}
	if err := wmRecordTerminals(a, st); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func wmJudgeHook(a *wmApp, act wmAction, r wmReply) error {
	if act.Query == "nonuuid" {
		if r.After != r.Before {
			return tearhost.Assert("terminal-failure-uuid-only", fmt.Sprintf("non-UUID changed %s %s -> %s", r.ID, r.Before, r.After))
		}
		return nil
	}
	if r.Before == "PENDING" && r.After != "FAILED" {
		return tearhost.Assert("terminal-failure-uuid-only", fmt.Sprintf("UUID hook left %s %s", r.ID, r.After))
	}
	if r.Before != "PENDING" && r.After != r.Before {
		return tearhost.Assert("terminal-failure-uuid-only", fmt.Sprintf("UUID hook changed terminal %s %s -> %s", r.ID, r.Before, r.After))
	}
	return nil
}

func wmRecordTerminals(a *wmApp, st *wmState) error {
	ctx := context.Background()
	a.mu.Lock()
	ids := make([]string, len(a.ids))
	copy(ids, a.ids)
	a.mu.Unlock()
	for _, id := range ids {
		var status string
		if err := a.pool.QueryRow(ctx, `SELECT status FROM insight WHERE id=$1`, id).Scan(&status); err != nil {
			continue
		}
		if status == "SUCCEEDED" || status == "FAILED" {
			if seen, ok := st.Terminal[id]; ok && seen != status {
				return tearhost.Assert("terminal-absorbing", fmt.Sprintf("%s was %s now %s", id, seen, status))
			}
			st.Terminal[id] = status
		}
	}
	return nil
}

func wmStatusOf(a *wmApp, id string) string {
	var s string
	_ = a.pool.QueryRow(context.Background(), `SELECT status FROM insight WHERE id=$1`, id).Scan(&s)
	return s
}

func wmDo(a *wmApp, act wmAction) wmReply {
	ctx := context.Background()
	switch act.Op {
	case "seed":
		version := promptVersion
		if act.Version == "legacy" {
			version = "finance-insight-v2"
		}
		start := "2026-08-01"
		if act.Query == "badcycle" {
			start = "bad"
		}
		old := act.Slot == 2 || act.Slot == 3
		status := "PENDING"
		if act.Health == 4 {
			status = "SUCCEEDED"
		}
		cutoff := "2026-08-10T23:59:59+07:00"
		late := ""
		if act.Query == "frozen" {
			cutoff = "2026-08-06T12:00:00+07:00"
			late = "2026-08-20"
		}
		if act.Query == "open" {
			cutoff = "2026-08-06T12:00:00+07:00"
		}
		metrics := fmt.Sprintf(`{"period_kind":"CURRENT_CYCLE","period_start":%q,"period_end":"2026-08-11","facts_snapshot":{"generatedAt":%q}}`, start, cutoff)
		a.mu.Lock()
		a.next++
		period := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC).AddDate(0, a.next, 0).Format("2006-01-02")
		a.mu.Unlock()
		mins := 0
		if old {
			mins = 20
		}
		tx, err := a.pool.Begin(ctx)
		if err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		defer tx.Rollback(ctx)
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,created_at,completed_at) VALUES($1,$2::date,$3,$4::jsonb,$5,$6,$7,now()-make_interval(mins=>$8),CASE WHEN $3='SUCCEEDED' THEN now() END) RETURNING id`, a.household, period, status, metrics, version, act.Completeness, a.user, mins).Scan(&id); err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		if status == "PENDING" && (act.Slot == 0 || act.Slot == 3) {
			if _, err := tx.Exec(ctx, `INSERT INTO job(type,payload_json,max_attempts,status,lane) VALUES('GENERATE_INSIGHT',jsonb_build_object('insight_id',$1::uuid),3,'PENDING','BACKGROUND')`, id); err != nil {
				return wmReply{Op: act.Op, ID: id, Status: 500}
			}
		}
		if late != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,created_by_user_id,purpose) VALUES($1,'EXPENSE','CONFIRMED',777777,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now(),$3,'GENERAL')`, a.household, late, a.user); err != nil {
				return wmReply{Op: act.Op, Status: 500}
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		a.mu.Lock()
		a.ids = append(a.ids, id)
		a.seedInfo[id] = wmSeedInfo{Version: version, Completeness: act.Completeness, BadCycle: act.Query == "badcycle", SeedStatus: status, Cutoff: cutoff, LateExpense: late}
		a.mu.Unlock()
		return wmReply{Op: act.Op, ID: id, Status: 201}
	case "process":
		id, ok := a.insightAt(act.Slot)
		if !ok {
			return wmReply{Op: act.Op, Status: 404}
		}
		before := wmStatusOf(a, id)
		if before != "PENDING" {
			return wmReply{Op: act.Op, ID: id, Status: 200, Kind: "noop", Before: before}
		}
		info := a.infoOf(id)
		gw := wmHappyGateway()
		p := NewProcessor(a.pool, gw)
		final := act.Health == 2 || act.Health == 3
		kind := "happy"
		switch act.Health {
		case 1:
			p.gateway = &failingGateway{err: fmt.Errorf("private upstream detail")}
			kind = "nonfinal"
		case 2:
			p.gateway = &failingGateway{err: fmt.Errorf("private upstream detail")}
			kind = "finalfail"
		case 3:
			p.gateway = &failingGateway{err: &gateway.UnavailableError{Err: fmt.Errorf("private upstream detail")}}
			kind = "unavailable"
		case 4:
			p.gateway = wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{{ToolCalls: []gateway.ToolCall{wmCall("b1", "bogus_tool", "2026-08-01")}}}}}
			kind = "bogus"
		}
		if wmGateReason(info) != "" {
			kind = "gate"
		}
		err := p.Process(ctx, id, final)
		reply := wmReply{Op: act.Op, ID: id, Kind: kind, Before: before, After: wmStatusOf(a, id)}
		reply.Turns, reply.Leaked, reply.BudgetBad, reply.RenderCalls = gw.stats()
		if err != nil {
			reply.Status = 502
		} else {
			reply.Status = 200
		}
		return reply
	case "script":
		id, ok := a.insightAt(act.Slot)
		if !ok {
			return wmReply{Op: act.Op, Status: 404}
		}
		before := wmStatusOf(a, id)
		if before != "PENDING" {
			return wmReply{Op: act.Op, ID: id, Status: 200, Kind: "noop", Before: before}
		}
		info := a.infoOf(id)
		gw, kind := wmBuildScript(act.Query)
		p := NewProcessor(a.pool, gw)
		reply := wmReply{Op: act.Op, ID: id, Before: before}
		if wmGateReason(info) != "" {
			reply.Kind = "gate"
			_ = p.Process(ctx, id, false)
			reply.Turns, reply.Leaked, reply.BudgetBad, reply.RenderCalls = gw.stats()
			reply.After = wmStatusOf(a, id)
			reply.Status = 502
			return reply
		}
		reply.Kind = kind
		if act.Query == "timeout-recover" {
			_ = p.Process(ctx, id, false)
			err := p.Process(ctx, id, false)
			reply.Turns, reply.Leaked, reply.BudgetBad, reply.RenderCalls = gw.stats()
			reply.After = wmStatusOf(a, id)
			if err != nil {
				reply.Status = 502
			} else {
				reply.Status = 200
			}
			return reply
		}
		err := p.Process(ctx, id, false)
		reply.Turns, reply.Leaked, reply.BudgetBad, reply.RenderCalls = gw.stats()
		reply.After = wmStatusOf(a, id)
		if err != nil {
			reply.Status = 502
		} else {
			reply.Status = 200
		}
		return reply
	case "sweep":
		if _, err := SweepOrphanedPending(ctx, a.pool); err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		return wmReply{Op: act.Op, Status: 200}
	case "termfail":
		target, ok := a.insightAt(act.Slot)
		if !ok {
			return wmReply{Op: act.Op, Status: 404}
		}
		before := wmStatusOf(a, target)
		arg := target
		if act.Query == "nonuuid" {
			arg = "not-a-uuid"
		}
		tx, err := a.pool.Begin(ctx)
		if err != nil {
			return wmReply{Op: act.Op, ID: target, Status: 500, Before: before}
		}
		defer tx.Rollback(ctx)
		p := NewProcessor(a.pool, nil)
		if err := p.TerminalFailureTx(ctx, tx, arg); err != nil {
			return wmReply{Op: act.Op, ID: target, Status: 500, Before: before, After: wmStatusOf(a, target)}
		}
		if err := tx.Commit(ctx); err != nil {
			return wmReply{Op: act.Op, ID: target, Status: 500, Before: before}
		}
		return wmReply{Op: act.Op, ID: target, Status: 200, Before: before, After: wmStatusOf(a, target)}
	}
	return wmReply{Op: act.Op, Status: -1}
}

func wmGateReason(info wmSeedInfo) string {
	if info.Version != "" && info.Version != promptVersion {
		return "superseded_contract"
	}
	if info.Completeness != "" {
		value, ok := new(big.Rat).SetString(info.Completeness)
		if !ok || value.Cmp(big.NewRat(7, 10)) < 0 {
			return "insufficient_data"
		}
	}
	if info.BadCycle {
		return "invalid_cycle"
	}
	return ""
}

func wmCall(id, name, cycle string) gateway.ToolCall {
	raw, _ := json.Marshal(map[string]any{"cycle_start": cycle})
	return gateway.ToolCall{CallID: id, Name: name, Arguments: raw}
}

func wmCallArgs(id, name string, args map[string]any) gateway.ToolCall {
	raw, _ := json.Marshal(args)
	return gateway.ToolCall{CallID: id, Name: name, Arguments: raw}
}

func wmRender(id, message string) gateway.ToolCall {
	raw, _ := json.Marshal(map[string]string{"message": message})
	return gateway.ToolCall{CallID: id, Name: renderToolName, Arguments: raw}
}

func wmPhase(id string, calls ...gateway.ToolCall) gateway.AgentResponse {
	return gateway.AgentResponse{ResponseID: id, ToolCalls: calls}
}

func wmOverviewQuality(prefix string) []gateway.ToolCall {
	return []gateway.ToolCall{wmCall(prefix+"-ov", "get_cycle_overview", "2026-08-01"), wmCall(prefix+"-dq", "get_cycle_data_quality", "2026-08-01")}
}

type wmScript struct {
	responses   []gateway.AgentResponse
	firstErr    error
	checkBudget bool
}

type wmGatewayState struct {
	turns       int
	readsIssued int
	budgetBad   bool
	renderCalls int
	contents    []any
}

func (g *wmGatewayState) stats() (int, bool, bool, int) {
	leaked := false
	for _, c := range g.contents {
		data, _ := json.Marshal(c)
		text := string(data)
		if strings.Contains(text, "1400000") || strings.Contains(text, "facts_snapshot") {
			leaked = true
		}
	}
	return g.turns, leaked, g.budgetBad, g.renderCalls
}

func (g *wmGatewayState) serve(script wmScript, req gateway.AgentRequest) (gateway.AgentResponse, error) {
	if script.checkBudget {
		wantReads := fmt.Sprintf("%d READs remaining", maxReadsPerTurn-g.readsIssued)
		wantPhases := fmt.Sprintf("%d model phases remaining", maxPhases-g.turns)
		if !strings.Contains(req.SystemPrompt, wantReads) || !strings.Contains(req.SystemPrompt, wantPhases) {
			g.budgetBad = true
		}
	}
	g.contents = append(g.contents, req.Content)
	idx := g.turns
	g.turns++
	if idx == 0 && script.firstErr != nil {
		return gateway.AgentResponse{}, script.firstErr
	}
	if idx >= len(script.responses) {
		return gateway.AgentResponse{}, fmt.Errorf("unexpected phase")
	}
	resp := script.responses[idx]
	for _, call := range resp.ToolCalls {
		if call.Name == renderToolName {
			g.renderCalls++
		} else {
			g.readsIssued++
		}
	}
	return resp, nil
}

type wmScriptGateway struct {
	script wmScript
	state  *wmGatewayState
}

func (g wmScriptGateway) AgentTurn(_ context.Context, _ string, req gateway.AgentRequest) (gateway.AgentResponse, error) {
	return g.state.serve(g.script, req)
}

func (g wmScriptGateway) stats() (int, bool, bool, int) { return g.state.stats() }

func wmHappyGateway() wmScriptGateway {
	return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{checkBudget: true, responses: []gateway.AgentResponse{
		wmPhase("wm-1", wmOverviewQuality("wm")...),
		wmPhase("wm-2", wmRender("wm-render", "Tidak ada perubahan berarti untuk dibahas.")),
	}}}
}

func wmBuildScript(name string) (wmScriptGateway, string) {
	okRender := wmRender("r1", "Tidak ada perubahan berarti untuk dibahas.")
	switch name {
	case "text":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{{Text: "hello"}}}}, "script-reject"
	case "early-render":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", okRender)}}}, "script-reject"
	case "side-effect":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmCall("a", "record_transaction", "2026-08-01"))}}}, "script-reject"
	case "mixed":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmCall("a", "get_cycle_overview", "2026-08-01"), okRender)}}}, "script-reject"
	case "unknown-arg":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmCallArgs("a", "get_cycle_overview", map[string]any{"cycle_start": "2026-08-01", "extra": true}))}}}, "script-reject"
	case "wrong-cycle":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmCall("a", "get_cycle_overview", "2026-09-01"))}}}, "script-reject"
	case "missing-id":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", gateway.ToolCall{Name: "get_cycle_overview", Arguments: json.RawMessage(`{"cycle_start":"2026-08-01"}`)})}}}, "script-reject"
	case "dup-id":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmCall("dup", "get_cycle_overview", "2026-08-01"), wmCall("dup", "get_cycle_data_quality", "2026-08-01"))}}}, "script-reject"
	case "batch-limit":
		calls := []gateway.ToolCall{}
		for i := 0; i < 6; i++ {
			calls = append(calls, wmCall(fmt.Sprintf("b%d", i), "get_cycle_overview", "2026-08-01"))
		}
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", calls...)}}}, "script-reject"
	case "turn-limit":
		batch := func(prefix string, n int) gateway.AgentResponse {
			calls := []gateway.ToolCall{}
			for i := 0; i < n; i++ {
				calls = append(calls, wmCall(fmt.Sprintf("%s-%d", prefix, i), "get_cycle_overview", "2026-08-01"))
			}
			return wmPhase(prefix, calls...)
		}
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{batch("t1", 5), batch("t2", 5), batch("t3", 3)}}}, "script-reject"
	case "phase-limit":
		responses := []gateway.AgentResponse{}
		for i := 0; i < 6; i++ {
			responses = append(responses, wmPhase(fmt.Sprintf("p%d", i), wmCall(fmt.Sprintf("p%d", i), "get_cycle_overview", "2026-08-01")))
		}
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: responses}}, "script-reject"
	case "oversize-render":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmOverviewQuality("s")...), wmPhase("s2", wmRender("r1", strings.Repeat("a", 4001)))}}}, "script-renderbad"
	case "empty-render":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmOverviewQuality("s")...), wmPhase("s2", wmRender("r1", "   "))}}}, "script-renderbad"
	case "double-json":
		bad := gateway.ToolCall{CallID: "r1", Name: renderToolName, Arguments: json.RawMessage(`{"message":"ok"}{}`)}
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmOverviewQuality("s")...), wmPhase("s2", bad)}}}, "script-renderbad"
	case "render-extra-field":
		bad := gateway.ToolCall{CallID: "r1", Name: renderToolName, Arguments: json.RawMessage(`{"message":"ok","recommendation":"do this"}`)}
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmOverviewQuality("s")...), wmPhase("s2", bad)}}}, "script-renderbad"
	case "budget":
		changes := []gateway.ToolCall{}
		for i := 0; i < 3; i++ {
			changes = append(changes, wmCall(fmt.Sprintf("c%d", i), "get_cycle_changes", "2026-08-01"))
		}
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{checkBudget: true, responses: []gateway.AgentResponse{wmPhase("s1", wmOverviewQuality("s")...), wmPhase("s2", changes...), wmPhase("s3", okRender)}}}, "script-budget"
	case "timeout-recover":
		return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{firstErr: fmt.Errorf("provider: %w", context.DeadlineExceeded), responses: []gateway.AgentResponse{
			wmPhase("s1", wmOverviewQuality("s")...),
			wmPhase("s2", wmRender("r1", "Data tersedia.")),
		}}}, "timeout-recover"
	}
	return wmScriptGateway{state: &wmGatewayState{}, script: wmScript{responses: []gateway.AgentResponse{wmPhase("s1", wmCall("a", "bogus_tool", "2026-08-01"))}}}, "script-reject"
}

type failingGateway struct{ err error }

func (g *failingGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	return gateway.AgentResponse{}, g.err
}

func (g *failingGateway) stats() (int, bool, bool, int) { return 1, false, false, 0 }

func wmJudgeFrozen(info wmSeedInfo, readsText string) error {
	if info.LateExpense == "" {
		return nil
	}
	if !strings.Contains(readsText, `"grossExpense": "1400000"`) || strings.Contains(readsText, "2177777") || strings.Contains(readsText, `"amount": "777777"`) {
		return tearhost.Assert("measurements-frozen-at-cutoff", "reads do not freeze at cutoff gross 1400000: "+readsText)
	}
	if !strings.Contains(readsText, "measuredUntil") {
		return tearhost.Assert("measurements-frozen-at-cutoff", "reads carry no measuredUntil")
	}
	return nil
}

func wmCheck(w *tearhost.World) error {
	a := w.App.(*wmApp)
	st := w.State.(*wmState)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT i.id,i.status,i.generated_text,i.confidence IS NULL,COALESCE(bool_or(l.action='COMPLETE_INSIGHT'),false),COALESCE(bool_or(l.action='FAIL_INSIGHT'),false),count(*) FILTER (WHERE l.action='COMPLETE_INSIGHT'),count(*) FILTER (WHERE l.action='FAIL_INSIGHT'),count(*) FILTER (WHERE l.action='FAIL_INSIGHT' AND l.after_json->>'reason' LIKE '%private%'),count(*) FILTER (WHERE l.action='FAIL_INSIGHT' AND l.after_json->>'reason'='orphaned_pending'),(SELECT after_json->>'reason' FROM audit_log WHERE entity_id=i.id AND action='FAIL_INSIGHT' ORDER BY created_at DESC LIMIT 1),i.input_metrics_json->'tool_reads' IS NOT NULL,jsonb_array_length(COALESCE(i.input_metrics_json->'tool_reads','[]'::jsonb)),i.input_metrics_json->>'tool_contract',i.created_at,COALESCE((i.input_metrics_json->'tool_reads')::text,'') FROM insight i LEFT JOIN audit_log l ON l.entity_id=i.id AND l.household_id=i.household_id WHERE i.household_id=$1 GROUP BY i.id,i.status,i.generated_text,i.confidence,i.input_metrics_json,i.created_at`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	type wmRow struct {
		id, status, reason, contract        string
		text                                *string
		confNull                            bool
		hasComplete, hasFail                bool
		complete, fail, leaked, orphanFails int
		hasReads                            bool
		readsLen, createdUnix               int
		readsText                           string
	}
	byID := map[string]wmRow{}
	for rows.Next() {
		var r wmRow
		var reason, contract *string
		var createdAt time.Time
		r.readsText = ""
		if err := rows.Scan(&r.id, &r.status, &r.text, &r.confNull, &r.hasComplete, &r.hasFail, &r.complete, &r.fail, &r.leaked, &r.orphanFails, &reason, &r.hasReads, &r.readsLen, &contract, &createdAt, &r.readsText); err != nil {
			return err
		}
		if reason != nil {
			r.reason = *reason
		}
		if contract != nil {
			r.contract = *contract
		}
		r.createdUnix = int(createdAt.Unix())
		byID[r.id] = r
		if r.complete > 1 || r.fail > 1 || r.complete+r.fail > 1 {
			return tearhost.Assert("single-terminal-audit", fmt.Sprintf("%s complete=%d fail=%d", r.id, r.complete, r.fail))
		}
		if r.leaked != 0 {
			return tearhost.Assert("failure-reason-sanitized", r.id)
		}
		if r.orphanFails > 0 {
			var live bool
			if err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM job WHERE type='GENERATE_INSIGHT' AND status IN ('PENDING','RUNNING') AND payload_json->>'insight_id'=$1)`, r.id).Scan(&live); err != nil {
				return err
			}
			if live {
				return tearhost.Assert("sweep-spares-live-job", r.id)
			}
			if time.Unix(int64(r.createdUnix), 0).After(time.Now().Add(-14 * time.Minute)) {
				return tearhost.Assert("sweep-respects-age", r.id)
			}
		}
		if r.status == "FAILED" && r.fail == 0 && !st.HookFailed[r.id] {
			return tearhost.Assert("failure-audited", r.id)
		}
		if r.status == "PENDING" && r.hasComplete || r.status == "PENDING" && r.hasFail {
			if r.complete+r.fail > 0 {
				return tearhost.Assert("pending-not-audited", r.id)
			}
		}
		if r.complete >= 1 {
			if r.text == nil || strings.TrimSpace(*r.text) == "" || !r.hasReads || r.readsLen == 0 || r.contract != promptVersion || !r.confNull {
				return tearhost.Assert("success-stored", fmt.Sprintf("%s text=%v reads=%v len=%d contract=%q confNull=%v", r.id, r.text != nil, r.hasReads, r.readsLen, r.contract, r.confNull))
			}
			if info := a.infoOf(r.id); info.Cutoff != "" {
				if err := wmJudgeFrozen(info, r.readsText); err != nil {
					return err
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for id, seen := range st.Terminal {
		if r, ok := byID[id]; ok && r.status != seen {
			return tearhost.Assert("terminal-absorbing", fmt.Sprintf("%s was %s now %s", id, seen, r.status))
		}
	}
	for id, kind := range st.LastOutcome {
		r, ok := byID[id]
		if !ok {
			continue
		}
		switch kind {
		case "unavailable":
			if r.status != "PENDING" || r.fail != 0 {
				return tearhost.Assert("unavailable-never-terminal", fmt.Sprintf("%s status=%s fail=%d", id, r.status, r.fail))
			}
		case "nonfinal":
			if r.status != "PENDING" || r.fail != 0 {
				return tearhost.Assert("non-final-failure-stays-pending", fmt.Sprintf("%s status=%s fail=%d", id, r.status, r.fail))
			}
		case "finalfail":
			if r.status != "FAILED" || r.fail != 1 || r.reason != "generate insight: gateway_failure" {
				return tearhost.Assert("final-failure-fails-once", fmt.Sprintf("%s status=%s fail=%d reason=%q", id, r.status, r.fail, r.reason))
			}
		case "gate":
			want := wmGateReason(a.infoOf(id))
			if r.status != "FAILED" || r.fail != 1 || r.reason != want || st.LastTurns[id] != 0 {
				return tearhost.Assert("gate-failure-exact", fmt.Sprintf("%s status=%s fail=%d reason=%q want=%q turns=%d", id, r.status, r.fail, r.reason, want, st.LastTurns[id]))
			}
		case "script-reject", "bogus":
			if r.status != "PENDING" || r.complete != 0 || r.hasReads {
				return tearhost.Assert("model-read-only", fmt.Sprintf("%s status=%s complete=%d reads=%v", id, r.status, r.complete, r.hasReads))
			}
		case "script-renderbad":
			if r.status != "PENDING" || r.complete != 0 {
				return tearhost.Assert("render-once-bounded", fmt.Sprintf("%s status=%s complete=%d", id, r.status, r.complete))
			}
		case "script-budget", "happy":
			if r.status != "SUCCEEDED" || r.complete != 1 {
				return tearhost.Assert("render-once-bounded", fmt.Sprintf("%s status=%s complete=%d", id, r.status, r.complete))
			}
		case "timeout-recover":
			if r.status != "SUCCEEDED" || r.complete != 1 || r.fail != 0 {
				return tearhost.Assert("timeout-recover", fmt.Sprintf("%s status=%s complete=%d fail=%d", id, r.status, r.complete, r.fail))
			}
		}
	}
	return nil
}
