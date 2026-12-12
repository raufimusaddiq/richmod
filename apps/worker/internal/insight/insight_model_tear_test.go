package insight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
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
}

type wmState struct {
	IDs map[string]bool `json:"ids"`
}

type wmAction struct {
	Op        string `json:"op"`
	Slot      int    `json:"slot"`
	Health    int    `json:"health"`
	Completeness string `json:"completeness"`
	Version   string `json:"version"`
}

var wmTools = []string{"get_cycle_overview", "get_cycle_data_quality", "get_cycle_changes", "get_merchant_drivers", "get_category_drivers", "bogus_tool"}

type wmGateway struct {
	mu       sync.Mutex
	turns    int
	content  []any
}

func (g *wmGateway) AgentTurn(_ context.Context, _ string, req gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.turns++
	g.content = append(g.content, req.Content)
	raw := func(body map[string]any) json.RawMessage {
		b, _ := json.Marshal(body)
		return b
	}
	seen := map[string]bool{}
	for _, phase := range req.ReadHistory {
		for _, c := range phase.ToolCalls {
			seen[c.Name] = true
		}
	}
	for _, c := range req.PreviousToolCalls {
		seen[c.Name] = true
	}
	if seen["get_cycle_overview"] && seen["get_cycle_data_quality"] {
		msg, _ := json.Marshal(map[string]string{"message": "Tidak ada perubahan berarti untuk dibahas."})
		return gateway.AgentResponse{ResponseID: fmt.Sprintf("wm-%d", g.turns), Metadata: gateway.Metadata{Model: "wm-model"}, ToolCalls: []gateway.ToolCall{{CallID: fmt.Sprintf("wm-render-%d", g.turns), Name: renderToolName, Arguments: msg}}}, nil
	}
	calls := []gateway.ToolCall{}
	tools := []string{"get_cycle_overview", "get_cycle_data_quality"}
	if seen["get_cycle_overview"] {
		tools = []string{"get_cycle_data_quality"}
	}
	if seen["get_cycle_data_quality"] {
		tools = []string{"get_cycle_overview"}
	}
	for i, name := range tools {
		calls = append(calls, gateway.ToolCall{CallID: fmt.Sprintf("wm-call-%d-%d", g.turns, i), Name: name, Arguments: raw(map[string]any{"cycle_start": "2026-08-01"})})
	}
	return gateway.AgentResponse{ResponseID: fmt.Sprintf("wm-%d", g.turns), ToolCalls: calls}, nil
}

func init() {
	RegisterTear(wmDef())
}

func wmDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "insight-worker-model",
			Description: "pending insights complete once, terminal states absorb, sweep fails only orphans",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &wmState{IDs: map[string]bool{}} },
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
	return &wmApp{pool: pool, household: household, user: user, q: queue.New(pool)}, nil
}

func wmChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	st := w.State.(*wmState)
	count := len(st.IDs)
	choices := []tearhost.Choice{
		tearhost.Generated("seed", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
			tearhost.GenField{Name: "health", Gen: tearhost.GInt(0, 4)},
			tearhost.GenField{Name: "completeness", Gen: tearhost.GElement("1", "0.6999", "0.7000", "0.60")},
			tearhost.GenField{Name: "version", Gen: tearhost.GElement("current", "legacy")},
			tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 3)},
		), 3),
	}
	if count > 0 {
		choices = append(choices,
			tearhost.Generated("process", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("process")},
				tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 3)},
				tearhost.GenField{Name: "health", Gen: tearhost.GInt(0, 4)},
			), 4),
			tearhost.Generated("sweep", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")},
				tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 3)},
			), 2),
		)
	}
	return choices, nil
}

func (a *wmApp) slotID(slot int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.next++
	return fmt.Sprintf("%s-slot%d-%d", a.household, slot, a.next)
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
			replies[i] = wmDo(a, acts[i], st)
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

type wmReply struct {
	Op     string `json:"op"`
	ID     string `json:"id,omitempty"`
	Status int    `json:"status"`
}

func wmDo(a *wmApp, act wmAction, st *wmState) wmReply {
	ctx := context.Background()
	switch act.Op {
	case "seed":
		version := promptVersion
		if act.Version == "legacy" {
			version = "finance-insight-v2"
		}
		old := act.Slot == 2 || act.Slot == 3
		status := "PENDING"
		if act.Health == 4 {
			status = "SUCCEEDED"
		}
		var id string
		mins := 0
		if old {
			mins = 20
		}
		tx, err := a.pool.Begin(ctx)
		if err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		defer tx.Rollback(ctx)
		err = tx.QueryRow(ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,created_at,completed_at) VALUES($1,'2026-08-01',$2,'{"period_kind":"CURRENT_CYCLE","period_start":"2026-08-01","period_end":"2026-08-11","facts_snapshot":{"generatedAt":"2026-08-10T23:59:59+07:00"}}',$3,$4,$5,now()-make_interval(mins=>$6),CASE WHEN $2='SUCCEEDED' THEN now() END) RETURNING id`, a.household, status, version, act.Completeness, a.user, mins).Scan(&id)
		if err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		if status == "PENDING" && (act.Slot == 0 || act.Slot == 3) {
			if _, err := tx.Exec(ctx, `INSERT INTO job(type,payload_json,max_attempts,status,lane) VALUES('GENERATE_INSIGHT',jsonb_build_object('insight_id',$1::uuid),3,'PENDING','BACKGROUND')`, id); err != nil {
				return wmReply{Op: act.Op, ID: id, Status: 500}
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		st.IDs[id] = true
		return wmReply{Op: act.Op, ID: id, Status: 201}
	case "process":
		var id string
		err := a.pool.QueryRow(ctx, `SELECT id FROM insight WHERE household_id=$1 ORDER BY created_at,id OFFSET $2 LIMIT 1`, a.household, act.Slot).Scan(&id)
		if err != nil {
			return wmReply{Op: act.Op, Status: 404}
		}
		gw := &wmGateway{}
		p := NewProcessor(a.pool, gw)
		final := act.Health == 2 || act.Health == 3
		if act.Health == 1 || act.Health == 2 {
			p.gateway = &failingGateway{err: fmt.Errorf("private upstream detail")}
		}
		if act.Health == 3 {
			p.gateway = &failingGateway{err: &gateway.UnavailableError{Err: fmt.Errorf("private upstream detail")}}
		}
		if act.Health == 4 {
			p.gateway = &bogusGateway{}
		}
		err = p.Process(ctx, id, final)
		for _, c := range gw.content {
			data, _ := json.Marshal(c)
			if strings.Contains(string(data), "1400000") {
				return wmReply{Op: act.Op, ID: id, Status: 503}
			}
		}
		if err != nil {
			return wmReply{Op: act.Op, ID: id, Status: 502}
		}
		return wmReply{Op: act.Op, ID: id, Status: 200}
	case "sweep":
		if _, err := SweepOrphanedPending(ctx, a.pool); err != nil {
			return wmReply{Op: act.Op, Status: 500}
		}
		return wmReply{Op: act.Op, Status: 200}
	}
	return wmReply{Op: act.Op, Status: -1}
}

type bogusGateway struct{}

func (g *bogusGateway) AgentTurn(_ context.Context, _ string, _ gateway.AgentRequest) (gateway.AgentResponse, error) {
	raw := json.RawMessage(`{"cycle_start":"2026-08-01"}`)
	return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "b1", Name: "bogus_tool", Arguments: raw}}}, nil
}

type failingGateway struct{ err error }

func (g *failingGateway) AgentTurn(context.Context, string, gateway.AgentRequest) (gateway.AgentResponse, error) {
	return gateway.AgentResponse{}, g.err
}

func wmCheck(w *tearhost.World) error {
	a := w.App.(*wmApp)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT i.id,i.status,count(*) FILTER (WHERE l.action='COMPLETE_INSIGHT'),count(*) FILTER (WHERE l.action='FAIL_INSIGHT'),count(*) FILTER (WHERE l.action='FAIL_INSIGHT' AND l.after_json->>'reason' LIKE '%private%'),count(*) FILTER (WHERE l.action='FAIL_INSIGHT' AND l.after_json->>'reason'='orphaned_pending'),i.created_at FROM insight i LEFT JOIN audit_log l ON l.entity_id=i.id AND l.household_id=i.household_id WHERE i.household_id=$1 GROUP BY i.id,i.status`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status string
		var complete, fail, leaked, orphanFails int
		var createdAt time.Time
		if err := rows.Scan(&id, &status, &complete, &fail, &leaked, &orphanFails, &createdAt); err != nil {
			return err
		}
		if complete > 1 || fail > 1 {
			return tearhost.Assert("single-terminal-audit", fmt.Sprintf("%s complete=%d fail=%d", id, complete, fail))
		}
		if complete+fail > 1 {
			return tearhost.Assert("single-terminal-outcome", fmt.Sprintf("%s complete=%d fail=%d", id, complete, fail))
		}
		if leaked != 0 {
			return tearhost.Assert("failure-reason-sanitized", id)
		}
		if orphanFails > 0 {
			var live bool
			if err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM job WHERE type='GENERATE_INSIGHT' AND status IN ('PENDING','RUNNING') AND payload_json->>'insight_id'=$1)`, id).Scan(&live); err != nil {
				return err
			}
			if live {
				return tearhost.Assert("sweep-spares-live-job", id)
			}
			if time.Since(createdAt) < 15*time.Minute {
				return tearhost.Assert("sweep-respects-age", id)
			}
		}
		if status == "FAILED" && fail == 0 {
			return tearhost.Assert("failure-audited", id)
		}
		if status == "PENDING" && complete+fail > 0 {
			return tearhost.Assert("pending-not-audited", id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_ = strings.Contains
	_ = errors.Is
	_ = pgx.ErrNoRows
	return nil
}
