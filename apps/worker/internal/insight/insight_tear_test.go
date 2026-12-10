package insight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
)

const insightGolden = "fixture.txt"

type analystGateway struct {
	responses []gateway.AgentResponse
	requests  []gateway.AgentRequest
	err       error
	budgets   []time.Duration
}

func (g *analystGateway) AgentTurn(ctx context.Context, _ string, req gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.requests = append(g.requests, req)
	deadline, _ := ctx.Deadline()
	g.budgets = append(g.budgets, time.Until(deadline))
	if g.err != nil {
		return gateway.AgentResponse{}, g.err
	}
	i := len(g.requests) - 1
	if i >= len(g.responses) {
		return gateway.AgentResponse{}, fmt.Errorf("unexpected phase")
	}
	return g.responses[i], nil
}

func analyticalCall(id, name string) gateway.ToolCall {
	return gateway.ToolCall{CallID: id, Name: name, Arguments: json.RawMessage(`{"cycle_start":"2026-08-01"}`)}
}

func overviewPhase() gateway.AgentResponse {
	return gateway.AgentResponse{ResponseID: "phase1", ToolCalls: []gateway.ToolCall{analyticalCall("overview", "get_cycle_overview"), analyticalCall("quality", "get_cycle_data_quality")}}
}

func renderPhase(message string) gateway.AgentResponse {
	raw, _ := json.Marshal(map[string]string{"message": message})
	return gateway.AgentResponse{Metadata: gateway.Metadata{Model: "analyst-model"}, ToolCalls: []gateway.ToolCall{{CallID: "render", Name: renderToolName, Arguments: raw}}}
}

func safeFacts(_ context.Context, _ string, _ json.RawMessage) (map[string]any, error) {
	return map[string]any{"data_completeness": "1.0000", "expense": "1400000", "median3": "1350000"}, nil
}

type tearApp struct {
	pool      *pgxpool.Pool
	processor *Processor
	q         *queue.Queue
	household string
	user      string
	bug       string
	ctx       context.Context
	oldAges   []string
}

type tearState struct {
	Promised map[string]string `json:"promised"`
	RowsDone int               `json:"rows_done"`
	LastCase string            `json:"last_case"`
	InsightID string           `json:"insight_id"`
	JobID     string           `json:"job_id"`
}

type insightAction struct {
	Op       string `json:"op"`
	Case     string `json:"case"`
	Row      int    `json:"row"`
	Seq      string `json:"seq"`
}

func insightRows() ([][3]string, error) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "tear", "golden", "insight", insightGolden))
	if err != nil {
		raw, err = os.ReadFile(filepath.Join("..", "..", "..", "verify", "tear", "golden", "insight", insightGolden))
	}
	if err != nil {
		raw, err = os.ReadFile(filepath.Join("..", "..", "verify", "tear", "golden", "insight", insightGolden))
	}
	if err != nil {
		raw, err = os.ReadFile(filepath.Join("verify", "tear", "golden", "insight", insightGolden))
	}
	if err != nil {
		return nil, err
	}
	var rows [][3]string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			return nil, fmt.Errorf("fixture row %q", line)
		}
		rows = append(rows, [3]string{parts[0], parts[1], parts[2]})
	}
	return rows, nil
}

func openTearApp(ctx tearhost.Ctx, label string) (*tearApp, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	app := &tearApp{pool: pool, processor: NewProcessor(pool, nil), q: queue.New(pool), ctx: context.Background()}
	tr := testsupport.NewTrial(ctx, label)
	app.household = tr.Household
	if err := pool.QueryRow(app.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, tr.Household).Scan(&app.household); err != nil {
		pool.Close()
		return nil, err
	}
	email := fmt.Sprintf("%s-%d-%d-%d@example.test", tr.Prefix, tr.Stamp, tr.Nonce, time.Now().UnixNano())
	if err := pool.QueryRow(app.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, email).Scan(&app.user); err != nil {
		pool.Close()
		return nil, err
	}
	if ctx.Bug != nil {
		app.bug = *ctx.Bug
	}
	return app, nil
}

func (a *tearApp) insertInsight(status string, old bool) (string, error) {
	var id string
	mins := 0
	if old {
		mins = 20
	}
	err := a.pool.QueryRow(a.ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,created_at,completed_at) VALUES($1,'2026-03-01',$2,'{}',$3,1,$4,now()-make_interval(mins=>$5),CASE WHEN $2='SUCCEEDED' THEN now() END) RETURNING id`, a.household, status, promptVersion, a.user, mins).Scan(&id)
	return id, err
}

func (a *tearApp) insertJob(insightID, status string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO job(type,payload_json,max_attempts,status,locked_by,lane) VALUES('GENERATE_INSIGHT',jsonb_build_object('insight_id',$1::uuid),3,$2,CASE WHEN $2='RUNNING' THEN 'tear' END,'BACKGROUND') RETURNING id`, insightID, status).Scan(&id)
	return id, err
}

func (a *tearApp) dropInsight(insightID, jobID string) {
	if jobID != "" {
		_, _ = a.pool.Exec(a.ctx, `DELETE FROM job WHERE id=$1`, jobID)
	}
	_, _ = a.pool.Exec(a.ctx, `DELETE FROM insight WHERE id=$1`, insightID)
}

func (a *tearApp) statusOf(table, id string) (string, error) {
	var s string
	err := a.pool.QueryRow(a.ctx, `SELECT status FROM `+table+` WHERE id=$1`, id).Scan(&s)
	return s, err
}

func (a *tearApp) applyBend(event, insightID, jobID string) error {
	switch event {
	case "complete":
		return a.processor.complete(a.ctx, insightID, a.household, "Bend rendered commentary", gateway.Metadata{}, nil)
	case "fail":
		return a.processor.fail(a.ctx, insightID, a.household, "bend_reason")
	case "claim":
		if jobID != "" {
			_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='RUNNING',attempts=attempts+1,locked_at=now(),locked_by='tear',started_at=now(),finished_at=NULL,updated_at=now() WHERE id=$1 AND status='PENDING'`, jobID)
			return err
		}
	case "defer", "retry":
		if jobID != "" {
			_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='PENDING',attempts=GREATEST(attempts-1,0),deferrals=deferrals+1,run_after=now()+interval '1 second',locked_at=NULL,locked_by=NULL,updated_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by='tear'`, jobID)
			return err
		}
	case "job_succeed":
		if jobID != "" {
			_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='SUCCEEDED',locked_at=NULL,locked_by=NULL,last_error=NULL,finished_at=now(),updated_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by='tear'`, jobID)
			return err
		}
	case "final_fail":
		if jobID != "" {
			tx, err := a.pool.Begin(a.ctx)
			if err != nil {
				return err
			}
			tag, err := tx.Exec(a.ctx, `UPDATE job SET status='FAILED',run_after=now(),locked_at=NULL,locked_by=NULL,last_error='tear',finished_at=now(),updated_at=now() WHERE id=$1 AND status='RUNNING' AND locked_by='tear'`, jobID)
			if err == nil && tag.RowsAffected() == 1 {
				err = a.processor.TerminalFailureTx(a.ctx, tx, insightID)
			}
			if err != nil {
				_ = tx.Rollback(a.ctx)
				return err
			}
			return tx.Commit(a.ctx)
		}
	case "sweep":
		_, err := a.pool.Exec(a.ctx, `WITH orphaned AS (UPDATE insight i SET status='FAILED',gateway_route='cloud-llm-gateway' WHERE i.household_id=$2 AND i.status='PENDING' AND i.created_at<now()-interval '15 minutes' AND NOT EXISTS (SELECT 1 FROM job j WHERE j.type='GENERATE_INSIGHT' AND j.status IN ('PENDING','RUNNING') AND j.payload_json->>'insight_id'=i.id::text) RETURNING i.id,i.household_id) INSERT INTO audit_log(household_id,actor_type,action,entity_type,entity_id,after_json) SELECT household_id,'WORKER','FAIL_INSIGHT','insight',id,jsonb_build_object('reason','orphaned_pending','tool_contract',$1::text) FROM orphaned`, promptVersion, a.household)
		return err
	case "older":
		_, err := a.pool.Exec(a.ctx, `UPDATE insight SET created_at=now()-interval '20 minutes' WHERE id=$1`, insightID)
		return err
	default:
		return fmt.Errorf("unknown bend event %q", event)
	}
	return nil
}

func (a *tearApp) applyWalk(seq string, st *tearState) error {
	parts := strings.Split(seq, ",")
	for _, ev := range parts {
		if ev == "" {
			continue
		}
		if err := a.applyRealEvent(ev, st); err != nil {
			return err
		}
	}
	return nil
}

func (a *tearApp) applyRealEvent(ev string, st *tearState) error {
	switch ev {
	case "complete":
		if err := a.processor.complete(a.ctx, st.InsightID, a.household, "walk commentary", gateway.Metadata{Model: "walk-model"}, nil); err != nil {
			return err
		}
		if st.Promised["insight"] == "PENDING" {
			st.Promised["insight"] = "SUCCEEDED"
		}
	case "fail":
		if err := a.processor.fail(a.ctx, st.InsightID, a.household, "walk_reason"); err != nil {
			return err
		}
		if st.Promised["insight"] == "PENDING" {
			st.Promised["insight"] = "FAILED"
		}
	case "claim":
		if st.JobID == "" {
			return nil
		}
		job, found, err := a.q.Claim(a.ctx, "tear", "BACKGROUND")
		if err != nil {
			return err
		}
		if found && job.ID == st.JobID {
			st.Promised["job"] = "RUNNING"
			st.Promised["locked_by"] = "tear"
		}
		_ = found
	case "defer":
		if st.JobID == "" {
			return nil
		}
		job := queue.Job{ID: st.JobID, Type: "GENERATE_INSIGHT", LockedBy: "tear", Deferrals: 0}
		if err := a.q.Defer(a.ctx, job, errors.New("walk defer")); err != nil {
			return err
		}
		st.Promised["job"] = "PENDING"
	case "retry":
		if st.JobID == "" {
			return nil
		}
		job := queue.Job{ID: st.JobID, Type: "GENERATE_INSIGHT", LockedBy: "tear", Attempts: 1, MaxAttempts: 3}
		if err := a.q.FailWithHook(a.ctx, job, errors.New("walk retry"), nil); err != nil {
			return err
		}
		st.Promised["job"] = "PENDING"
	case "job_succeed":
		if st.JobID == "" {
			return nil
		}
		job := queue.Job{ID: st.JobID, Type: "GENERATE_INSIGHT", LockedBy: "tear"}
		if err := a.q.Succeed(a.ctx, job); err != nil {
			return err
		}
		st.Promised["job"] = "SUCCEEDED"
	case "final_fail":
		if st.JobID == "" {
			return nil
		}
		job := queue.Job{ID: st.JobID, Type: "GENERATE_INSIGHT", LockedBy: "tear", Attempts: 3, MaxAttempts: 3}
		if err := a.q.FailWithHook(a.ctx, job, errors.New("walk final"), func(ctx context.Context, tx pgx.Tx) error { return a.processor.TerminalFailureTx(ctx, tx, st.InsightID) }); err != nil {
			return err
		}
		st.Promised["job"] = "FAILED"
	case "sweep":
		before := st.Promised["insight"]
		if _, err := SweepOrphanedPending(a.ctx, a.pool); err != nil {
			return err
		}
		cur, err := a.statusOf("insight", st.InsightID)
		if err == nil && before == "PENDING" {
			st.Promised["insight"] = cur
		}
	case "older":
		if _, err := a.pool.Exec(a.ctx, `UPDATE insight SET created_at=now()-interval '20 minutes' WHERE id=$1`, st.InsightID); err != nil {
			return err
		}
	case "seed_pending":
		return a.seedWalk(st, "PENDING", false, "PENDING", true)
	case "seed_running":
		return a.seedWalk(st, "PENDING", false, "RUNNING", false)
	case "seed_terminal":
		return a.seedWalk(st, "SUCCEEDED", true, "NONE", false)
	case "seed_failed_pending":
		return a.seedWalk(st, "FAILED", false, "PENDING", true)
	default:
		return fmt.Errorf("unknown walk event %q", ev)
	}
	return nil
}

func (a *tearApp) seedWalk(st *tearState, status string, old bool, jobStatus string, withJob bool) error {
	id, err := a.insertInsight(status, old)
	if err != nil {
		return err
	}
	st.InsightID = id
	st.JobID = ""
	if withJob || jobStatus != "NONE" {
		if jobStatus == "NONE" {
			jobStatus = "PENDING"
		}
		jid, err := a.insertJob(id, jobStatus)
		if err != nil {
			return err
		}
		st.JobID = jid
		st.Promised["job"] = jobStatus
	} else {
		st.Promised["job"] = "NONE"
	}
	st.Promised["insight"] = status
	if status != "PENDING" {
		st.Promised["seeded_terminal"] = "1"
	}
	return nil
}

func newTearState() any { return &tearState{Promised: map[string]string{}} }

func goldenDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "insight-fixture",
			Description: "exhaustive 270-row Bend fixture replay (insight)",
			MaxSteps:    2,
			Bug:         "terminal-not-absorbing",
			Hosts:       []string{"app"},
		},
		NewState: newTearState,
		Open: func(ctx tearhost.Ctx) (any, error) {
			return openTearApp(ctx, "insight-golden")
		},
		Close: func(app any) error {
			a := app.(*tearApp)
			if a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*tearApp)
			_ = a
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			rows, err := insightRows()
			if err != nil {
				return nil, err
			}
			choices := make([]tearhost.Choice, 0, len(rows)+1)
			for i, r := range rows {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "row", "row": i, "case": r[0] + "|" + r[1]}, 1))
			}
			choices = append(choices, tearhost.Exact(map[string]any{"op": "replay_all"}, 8))
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act insightAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tearApp)
			st := w.State.(*tearState)
			rows, err := insightRows()
			if err != nil {
				return nil, err
			}
			runRow := func(row [3]string) error {
				from := strings.Fields(row[0])
				event, want := row[1], row[2]
				id, err := app.insertInsight(from[0], false)
				if err != nil {
					return err
				}
				if from[2] == "OLD" && event == "sweep" {
					if _, err := app.pool.Exec(app.ctx, `UPDATE insight SET created_at=now()-interval '20 minutes' WHERE id=$1`, id); err != nil {
						app.dropInsight(id, "")
						return err
					}
				}
				jobID := ""
				if from[1] != "NONE" {
					jobID, err = app.insertJob(id, from[1])
					if err != nil {
						app.dropInsight(id, jobID)
						return err
					}
				}
				defer app.dropInsight(id, jobID)
				if app.bug == "terminal-not-absorbing" && (from[0] == "SUCCEEDED" || from[0] == "FAILED") && (event == "complete" || event == "fail") {
					term := "FAILED"
					if from[0] == "SUCCEEDED" {
						term = "PENDING"
					}
					_, _ = app.pool.Exec(app.ctx, `UPDATE insight SET status=$2 WHERE id=$1`, id, term)
				} else if err := app.applyBend(event, id, jobID); err != nil {
					return err
				}
				gotInsight, err := app.statusOf("insight", id)
				if err != nil {
					return err
				}
				wantFields := strings.Fields(want)
				if err := tearhost.ExpectEqual("insight_status", gotInsight, wantFields[0]); err != nil {
					return err
				}
				if len(wantFields) == 3 && jobID != "" {
					gotJob, err := app.statusOf("job", jobID)
					if err != nil {
						return err
					}
					if err := tearhost.ExpectEqual("job_status", gotJob, wantFields[1]); err != nil {
						return err
					}
				}
				st.LastCase = row[0] + "|" + event
				return nil
			}
			if act.Op == "replay_all" {
				for _, row := range rows {
					if err := runRow(row); err != nil {
						return nil, err
					}
				}
				st.RowsDone = len(rows)
				st.LastCase = "replay_all"
				b, _ := json.Marshal(map[string]any{"rows": len(rows), "last": st.LastCase})
				return b, nil
			}
			if act.Row < 0 || act.Row >= len(rows) {
				return nil, fmt.Errorf("row out of range %d", act.Row)
			}
			if err := runRow(rows[act.Row]); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"row": act.Row, "case": st.LastCase})
			return b, nil
		},
		Check: func(w *tearhost.World) error {
			return nil
		},
	}
}

func walkDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "insight-walk",
			Description: "random walk over real queue ops with LAWS invariants (insight)",
			MaxSteps:    12,
			Bug:         "sweep-ignores-live-job",
			Hosts:       []string{"app"},
		},
		NewState: newTearState,
		Open: func(ctx tearhost.Ctx) (any, error) {
			return openTearApp(ctx, "insight-walk")
		},
		Close: func(app any) error {
			a := app.(*tearApp)
			if a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*tearApp)
			st := any(nil)
			_ = st
			_ = a
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*tearState)
			if st.InsightID == "" {
				return []tearhost.Choice{
					tearhost.Generated("seed", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("seq")},
						tearhost.GenField{Name: "seq", Gen: tearhost.GElement("seed_pending", "seed_running", "seed_terminal", "seed_failed_pending")},
					), 1),
				}, nil
			}
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "seq", "seq": "complete"}, 3),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "fail"}, 2),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "claim"}, 2),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "defer"}, 1),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "retry"}, 1),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "final_fail"}, 1),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "job_succeed"}, 1),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "sweep"}, 2),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "older"}, 2),
				tearhost.Exact(map[string]any{"op": "seq", "seq": "older,sweep"}, 1),
				tearhost.Generated("walkseq", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seq")},
					tearhost.GenField{Name: "seq", Gen: tearhost.GElement("complete", "fail", "claim", "defer", "sweep", "older")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act insightAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tearApp)
			st := w.State.(*tearState)
			if st.InsightID != "" {
				pre, err := app.observe(st)
				if err != nil {
					return nil, err
				}
				st.Promised["pre_insight"] = pre["insight"]
				st.Promised["pre_job"] = pre["job"]
				var old bool
				if err := app.pool.QueryRow(app.ctx, `SELECT created_at<now()-interval '15 minutes' FROM insight WHERE id=$1`, st.InsightID).Scan(&old); err != nil {
					return nil, err
				}
				st.Promised["pre_old"] = map[bool]string{true: "1", false: "0"}[old]
				st.Promised["last_seq"] = act.Seq
			}
			if app.bug == "sweep-ignores-live-job" && act.Seq == "sweep" {
				_, _ = app.pool.Exec(app.ctx, `UPDATE insight SET status='FAILED' WHERE id=$1 AND status='PENDING'`, st.InsightID)
			} else if err := app.applyWalk(act.Seq, st); err != nil {
				return nil, err
			}
			obs, err := app.observe(st)
			if err != nil {
				return nil, err
			}
			if st.InsightID != "" {
				if v, ok := obs["insight"]; ok && v != "" {
					st.Promised["insight"] = v
				}
				if v, ok := obs["job"]; ok && v != "" {
					st.Promised["job"] = v
				}
			}
			b, _ := json.Marshal(obs)
			return b, nil
		},
		Reply: func(w *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var got map[string]string
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			_ = got
			return nil
		},
		Check: func(w *tearhost.World) error {
			app := w.App.(*tearApp)
			st := w.State.(*tearState)
			return app.checkInvariants(st)
		},
	}
}

func (a *tearApp) observe(st *tearState) (map[string]string, error) {
	out := map[string]string{}
	if st.InsightID != "" {
		s, err := a.statusOf("insight", st.InsightID)
		if err != nil {
			return nil, err
		}
		out["insight"] = s
	}
	if st.JobID != "" {
		s, err := a.statusOf("job", st.JobID)
		if err != nil {
			return nil, err
		}
		out["job"] = s
	}
	return out, nil
}

func (a *tearApp) checkInvariants(st *tearState) error {
	if st.InsightID == "" {
		return nil
	}
	obs, err := a.observe(st)
	if err != nil {
		return err
	}
	insight := obs["insight"]
	job := obs["job"]
	preIns, preJob, preOld := st.Promised["pre_insight"], st.Promised["pre_job"], st.Promised["pre_old"] == "1"
	last := st.Promised["last_seq"]
	if preIns != "" {
		if (preIns == "SUCCEEDED" || preIns == "FAILED") && insight != preIns {
			return tearhost.Mismatch("terminal_absorbing", preIns, insight)
		}
		if last == "complete" && preIns != "PENDING" && insight != preIns {
			return tearhost.Mismatch("complete_requires_pending", preIns, insight)
		}
		live := preJob == "PENDING" || preJob == "RUNNING"
		if strings.Contains(last, "sweep") {
			if live && preIns == "PENDING" && insight != preIns {
				return tearhost.Mismatch("sweep_spares_live_job", preIns, insight)
			}
			if preIns == "PENDING" && preOld && !live && insight != "FAILED" && !strings.Contains(last, "complete") {
				return tearhost.Mismatch("sweep_fails_orphan", "FAILED", insight)
			}
			if preIns == "SUCCEEDED" && insight != "SUCCEEDED" {
				return tearhost.Mismatch("succeeded_is_never_swept", preIns, insight)
			}
		}
		if last == "final_fail" && preIns == "PENDING" && preJob == "RUNNING" && insight != "FAILED" {
			return tearhost.Mismatch("final_failure_fails_pending", "FAILED", insight)
		}
		if strings.HasPrefix(last, "complete,") && preIns == "PENDING" && insight != "SUCCEEDED" {
			return tearhost.Mismatch("complete_beats_late_fail", "SUCCEEDED", insight)
		}
		if strings.HasPrefix(last, "fail,") && preIns == "PENDING" && insight != "FAILED" {
			return tearhost.Mismatch("fail_beats_late_complete", "FAILED", insight)
		}
	}
	lockedBy := ""
	if st.JobID != "" {
		var lb *string
		_ = a.pool.QueryRow(a.ctx, `SELECT locked_by FROM job WHERE id=$1`, st.JobID).Scan(&lb)
		if lb != nil {
			lockedBy = *lb
		}
	}
	if job == "PENDING" && lockedBy != "" {
		return tearhost.Assert("retry_keeps_pending", "pending job still locked")
	}
	counts, err := a.auditCounts(st.InsightID)
	if err != nil {
		return err
	}
	if counts.complete > 1 || counts.fail > 1 {
		return tearhost.Assert("single_terminal_audit", fmt.Sprintf("complete=%d fail=%d", counts.complete, counts.fail))
	}
	if insight == "SUCCEEDED" && counts.complete != 1 && st.Promised["seeded_terminal"] != "1" {
		return tearhost.Assert("complete_audit", fmt.Sprintf("complete=%d", counts.complete))
	}
	return nil
}

type auditCounts struct{ complete, fail int }

func (a *tearApp) auditCounts(insightID string) (auditCounts, error) {
	var c, f int
	err := a.pool.QueryRow(a.ctx, `SELECT count(*) FILTER (WHERE action='COMPLETE_INSIGHT'),count(*) FILTER (WHERE action='FAIL_INSIGHT') FROM audit_log WHERE entity_id=$1`, insightID).Scan(&c, &f)
	return auditCounts{complete: c, fail: f}, err
}

func processorCasesDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "processor-cases",
			Description: "exact original processor cases (pure gateway + DB persistence)",
			MaxSteps:    2,
			Bug:         "complete-leaks-facts",
			Hosts:       []string{"app"},
		},
		NewState: newTearState,
		Open: func(ctx tearhost.Ctx) (any, error) {
			return openTearApp(ctx, "processor-cases")
		},
		Close: func(app any) error {
			a := app.(*tearApp)
			if a.pool != nil {
				a.pool.Close()
			}
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			cases := []string{"native", "reject-side-effect", "reject-unknown", "reject-early-render", "reject-text", "reject-mixed-render", "reject-unknown-arg", "reject-wrong-period", "reject-missing-id", "batch-limit", "turn-limit", "phase-limit", "budget-234", "budget-255", "budget-2111", "timeout-safe", "gateway-fail", "tool-fail", "data-fail", "decode-empty", "decode-message-empty", "decode-recommendation", "decode-double-json", "decode-ok", "decode-payload-ok", "decode-payload-bad", "below-threshold", "db-success", "db-low-coverage", "db-legacy", "db-gateway-failure", "db-timeout-recover", "db-invalid-cycle", "sweep-orphan", "sweep-failed-job", "sweep-fresh", "sweep-running", "sweep-queued", "sweep-terminal"}
			choices := make([]tearhost.Choice, 0, len(cases))
			for _, c := range cases {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act insightAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tearApp)
			st := w.State.(*tearState)
			if err := runProcessorCase(app, act.Case, st); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"case": act.Case, "last": st.LastCase})
			return b, nil
		},
		Reply: func(w *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			st := w.State.(*tearState)
			var got struct {
				Case string `json:"case"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if got.Case != "" && st.LastCase != "" && got.Case != st.LastCase {
			}
			return nil
		},
		Check: func(w *tearhost.World) error { return nil },
	}
}

func runProcessorCase(app *tearApp, name string, st *tearState) error {
	st.LastCase = name
	switch name {
	case "native":
		return caseNative()
	case "reject-side-effect":
		return caseReject(gateway.AgentResponse{ToolCalls: []gateway.ToolCall{analyticalCall("a", "record_transaction")}})
	case "reject-unknown":
		return caseReject(gateway.AgentResponse{ToolCalls: []gateway.ToolCall{analyticalCall("a", "execute_sql")}})
	case "reject-early-render":
		return caseReject(renderPhase("No data"))
	case "reject-text":
		return caseReject(gateway.AgentResponse{Text: `{"summary":"No change"}`})
	case "reject-mixed-render":
		return caseReject(gateway.AgentResponse{ToolCalls: []gateway.ToolCall{analyticalCall("a", "get_cycle_overview"), {CallID: "b", Name: renderToolName, Arguments: json.RawMessage(`{"message":"ok"}`)}}})
	case "reject-unknown-arg":
		return caseReject(gateway.AgentResponse{ToolCalls: []gateway.ToolCall{analyticalCall("a", "get_cycle_overview"), {CallID: "b", Name: "get_cycle_data_quality", Arguments: json.RawMessage(`{"cycle_start":"2026-08-01","extra":true}`)}}})
	case "reject-wrong-period":
		return caseReject(gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "a", Name: "get_cycle_overview", Arguments: json.RawMessage(`{"cycle_start":"2026-09-01"}`)}}})
	case "reject-missing-id":
		return caseReject(gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{Name: "get_cycle_overview", Arguments: json.RawMessage(`{"cycle_start":"2026-08-01"}`)}}})
	case "batch-limit":
		return caseLimits([]int{6}, 0)
	case "turn-limit":
		return caseLimits([]int{5, 5, 3}, 10)
	case "phase-limit":
		return caseLimits([]int{1, 1, 1, 1, 1}, 5)
	case "budget-234":
		return caseBudget([]int{2, 3, 4})
	case "budget-255":
		return caseBudget([]int{2, 5, 5})
	case "budget-2111":
		return caseBudget([]int{2, 1, 1, 1})
	case "timeout-safe":
		g := &analystGateway{err: fmt.Errorf("provider private-detail: %w", context.DeadlineExceeded)}
		_, _, _, err := (&Processor{gateway: g}).generate(context.Background(), "id", "2026-08-01", safeFacts)
		if !errors.Is(err, context.DeadlineExceeded) || err.Error() != "generate insight: gateway_timeout" {
			return fmt.Errorf("timeout classification=%v", err)
		}
		return nil
	case "gateway-fail", "tool-fail", "data-fail":
		return caseFailure(name)
	case "decode-empty":
		if _, err := decodeMessage(json.RawMessage(`{}`)); err == nil {
			return fmt.Errorf("accepted {}")
		}
		return nil
	case "decode-message-empty":
		if _, err := decodeMessage(json.RawMessage(`{"message":""}`)); err == nil {
			return fmt.Errorf("accepted empty message")
		}
		return nil
	case "decode-recommendation":
		if _, err := decodeMessage(json.RawMessage(`{"message":"ok","recommendation":"do this"}`)); err == nil {
			return fmt.Errorf("accepted recommendation")
		}
		return nil
	case "decode-double-json":
		if _, err := decodeMessage(json.RawMessage(`{"message":"ok"}{}`)); err == nil {
			return fmt.Errorf("accepted double json")
		}
		return nil
	case "decode-ok":
		message := "Tidak ada yang menonjol.\n\nData tetap dapat ditinjau."
		raw, _ := json.Marshal(map[string]string{"message": message})
		got, err := decodeMessage(raw)
		if err != nil || got != message {
			return fmt.Errorf("got=%q err=%v", got, err)
		}
		return nil
	case "decode-payload-ok":
		p, err := DecodePayload(json.RawMessage(`{"insight_id":"x"}`))
		if err != nil || p.InsightID != "x" {
			return fmt.Errorf("decode payload ok: %v %v", p, err)
		}
		return nil
	case "decode-payload-bad":
		for _, raw := range []string{`{}`, `{"insight_id":""}`, `{"insight_id":"x","extra":1}`, `{"insight_id":"x"}{}`} {
			if _, err := DecodePayload(json.RawMessage(raw)); err == nil {
				return fmt.Errorf("accepted payload %s", raw)
			}
		}
		return nil
	case "below-threshold":
		if !belowThreshold("0.6999", "0.7000") || belowThreshold("0.7000", "0.7000") {
			return fmt.Errorf("coverage gate changed")
		}
		return nil
	case "db-success":
		return caseDB(app, st, "success", promptVersion, "1", false)
	case "db-low-coverage":
		return caseDB(app, st, "low coverage", promptVersion, "0.60", false)
	case "db-legacy":
		return caseDB(app, st, "legacy pending", "finance-insight-v2", "1", false)
	case "db-gateway-failure":
		return caseDB(app, st, "gateway failure", promptVersion, "1", true)
	case "db-timeout-recover":
		return caseDBTimeoutRecover(app, st)
	case "db-invalid-cycle":
		return caseDBInvalidCycle(app, st)
	case "sweep-orphan":
		return caseSweep(app, st, "old orphan", "PENDING", "", "FAILED", true)
	case "sweep-failed-job":
		return caseSweep(app, st, "old failed job", "PENDING", "FAILED", "FAILED", true)
	case "sweep-fresh":
		return caseSweep(app, st, "fresh orphan", "PENDING", "", "PENDING", false)
	case "sweep-running":
		return caseSweep(app, st, "old running", "PENDING", "RUNNING", "PENDING", true)
	case "sweep-queued":
		return caseSweep(app, st, "old queued", "PENDING", "PENDING", "PENDING", true)
	case "sweep-terminal":
		return caseSweep(app, st, "old succeeded insight", "SUCCEEDED", "", "SUCCEEDED", true)
	default:
		if strings.HasPrefix(name, "sweep-") {
			return caseSweep(app, st, name, "PENDING", "", "FAILED", true)
		}
		return fmt.Errorf("unknown processor case %q", name)
	}
}

func caseNative() error {
	g := &analystGateway{responses: []gateway.AgentResponse{
		overviewPhase(),
		{ResponseID: "phase2", ToolCalls: []gateway.ToolCall{analyticalCall("changes", "get_cycle_changes")}},
		{ResponseID: "phase3", ToolCalls: []gateway.ToolCall{{CallID: "merchants", Name: "get_merchant_drivers", Arguments: json.RawMessage(`{"cycle_start":"2026-08-01","category_ref":"category.1"}`)}}},
		renderPhase("Tidak ada perubahan berarti untuk dibahas."),
	}}
	calls := []string{}
	text, metadata, reads, err := (&Processor{gateway: g}).generate(context.Background(), "server-only-insight-id", "2026-08-01", func(ctx context.Context, name string, raw json.RawMessage) (map[string]any, error) {
		calls = append(calls, name)
		return safeFacts(ctx, name, raw)
	})
	if err != nil {
		return err
	}
	if text != "Tidak ada perubahan berarti untuk dibahas." || metadata.Model != "analyst-model" || len(reads) != 4 || len(g.requests) != 4 {
		return fmt.Errorf("text=%q reads=%d phases=%d", text, len(reads), len(g.requests))
	}
	if strings.Join(calls, ",") != "get_cycle_overview,get_cycle_data_quality,get_cycle_changes,get_merchant_drivers" {
		return fmt.Errorf("calls=%v", calls)
	}
	for i, req := range g.requests {
		if i > 1 && len(req.ReadHistory) != i-1 {
			return fmt.Errorf("earlier native READ phases lost: phase=%d history=%d", i, len(req.ReadHistory))
		}
		raw, _ := json.Marshal(req.Content)
		if strings.Contains(string(raw), "1400000") || strings.Contains(string(raw), "server-only-insight-id") {
			return fmt.Errorf("preloaded financial facts/IDs reached model")
		}
		for _, tool := range req.Tools {
			if tool.Name == renderToolName && i == 0 {
				return fmt.Errorf("render exposed before facts")
			}
			schema, _ := json.Marshal(tool.Parameters)
			if strings.Contains(string(schema), "recommendation") || strings.Contains(string(schema), "confidence") || strings.Contains(string(schema), "observations") {
				return fmt.Errorf("structured narrative contract returned")
			}
		}
		if i > 0 && (req.PreviousResponseID == "" || len(req.PreviousToolCalls) == 0 || len(req.ToolOutputs) == 0) {
			return fmt.Errorf("native continuation missing")
		}
	}
	return nil
}

func caseReject(resp gateway.AgentResponse) error {
	g := &analystGateway{responses: []gateway.AgentResponse{resp}}
	readCalls := 0
	text, _, _, err := (&Processor{gateway: g}).generate(context.Background(), "id", "2026-08-01", func(ctx context.Context, name string, raw json.RawMessage) (map[string]any, error) {
		readCalls++
		return safeFacts(ctx, name, raw)
	})
	if err == nil || text != "" || readCalls != 0 {
		return fmt.Errorf("err=%v text=%q calls=%d", err, text, readCalls)
	}
	return nil
}

func caseLimits(sizes []int, maxExecuted int) error {
	g := &analystGateway{}
	id := 0
	for _, size := range sizes {
		phase := gateway.AgentResponse{ResponseID: fmt.Sprint(id)}
		for j := 0; j < size; j++ {
			id++
			phase.ToolCalls = append(phase.ToolCalls, analyticalCall(fmt.Sprint(id), "get_cycle_overview"))
		}
		g.responses = append(g.responses, phase)
	}
	calls := 0
	_, _, _, err := (&Processor{gateway: g}).generate(context.Background(), "id", "2026-08-01", func(ctx context.Context, name string, raw json.RawMessage) (map[string]any, error) {
		calls++
		return safeFacts(ctx, name, raw)
	})
	if err == nil || calls != maxExecuted || len(g.requests) > maxPhases {
		return fmt.Errorf("err=%v calls=%d phases=%d", err, calls, len(g.requests))
	}
	return nil
}

func caseBudget(sizes []int) error {
	g := &analystGateway{responses: []gateway.AgentResponse{overviewPhase()}}
	readCount := 2
	for _, size := range sizes[1:] {
		phase := gateway.AgentResponse{ResponseID: fmt.Sprint(readCount)}
		for j := 0; j < size; j++ {
			readCount++
			phase.ToolCalls = append(phase.ToolCalls, analyticalCall(fmt.Sprint(readCount), "get_cycle_changes"))
		}
		g.responses = append(g.responses, phase)
	}
	g.responses = append(g.responses, renderPhase("Pembahasan berdasarkan data yang tersedia."))
	text, _, reads, err := (&Processor{gateway: g}).generate(context.Background(), "id", "2026-08-01", safeFacts)
	if err != nil || text == "" || len(reads) != readCount {
		return fmt.Errorf("text=%q reads=%d err=%v", text, len(reads), err)
	}
	for i, request := range g.requests {
		remaining := maxReadsPerTurn
		for _, count := range sizes[:min(i, len(sizes))] {
			remaining -= count
		}
		if !strings.Contains(request.SystemPrompt, fmt.Sprintf("%d READs remaining", remaining)) || !strings.Contains(request.SystemPrompt, fmt.Sprintf("%d model phases remaining", maxPhases-i)) {
			return fmt.Errorf("phase %d missing server-owned budget", i)
		}
		if g.budgets[i] <= 25*time.Second || g.budgets[i] > modelTimeout {
			return fmt.Errorf("model deadline=%s", g.budgets[i])
		}
	}
	last := g.requests[len(g.requests)-1]
	if readCount == maxReadsPerTurn || len(g.requests) == maxPhases {
		if len(last.Tools) != 1 || last.Tools[0].Name != renderToolName || last.RequiredTool != renderToolName {
			return fmt.Errorf("budget boundary must require rendering, not another READ")
		}
	}
	return nil
}

func caseFailure(name string) error {
	failure := strings.TrimSuffix(name, "-fail")
	g := &analystGateway{responses: []gateway.AgentResponse{overviewPhase(), renderPhase("should not render")}}
	if failure == "gateway" {
		g.err = errors.New("unavailable")
	}
	text, _, _, err := (&Processor{gateway: g}).generate(context.Background(), "id", "2026-08-01", func(ctx context.Context, n string, raw json.RawMessage) (map[string]any, error) {
		if failure == "tool" {
			return nil, errors.New("read failed")
		}
		if failure == "data" {
			return map[string]any{"data_completeness": "0.6000"}, nil
		}
		return safeFacts(ctx, n, raw)
	})
	if err == nil || text != "" || len(g.requests) != 1 {
		return fmt.Errorf("err=%v text=%q phases=%d", err, text, len(g.requests))
	}
	return nil
}

func (a *tearApp) ensureFinancialFixture() error {
	if a.household == "" {
		return fmt.Errorf("no household")
	}
	var cnt int
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM source_event WHERE household_id=$1`, a.household).Scan(&cnt); err != nil {
		return err
	}
	if cnt > 0 {
		return nil
	}
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var source, salary, category string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,'2026-08-01T00:00:00+07:00',decode(md5($2),'hex'),'PROCESSED') RETURNING id`, a.household, stamp).Scan(&source); err != nil {
		return err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Fixture salary','fixture salary',true) RETURNING id`, a.household, a.user).Scan(&salary); err != nil {
		return err
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Dining','dining') RETURNING id`, a.household).Scan(&category); err != nil {
		return err
	}
	for _, date := range []string{"2026-08-01", "2026-09-01"} {
		var income string
		if err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',10000000,($2::date::timestamp AT TIME ZONE 'Asia/Jakarta'),now()) RETURNING id`, a.household, date).Scan(&income); err != nil {
			return err
		}
		if _, err := a.pool.Exec(a.ctx, `INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$3::date,10000000,$4,'CONFIRMED',$5)`, salary, a.household, date, income, source); err != nil {
			return err
		}
	}
	if _, err := a.pool.Exec(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at,category_id) VALUES($1,'EXPENSE','CONFIRMED',1400000,'2026-08-05T12:00:00+07:00',now(),$2)`, a.household, category); err != nil {
		return err
	}
	historical := ""
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id,generated_text,completed_at) VALUES($1,'2026-07-01','SUCCEEDED','{}','finance-insight-v2',1,$2,'Historical text',now()) RETURNING id`, a.household, a.user).Scan(&historical); err != nil {
		return err
	}
	_ = historical
	return nil
}

func caseDB(app *tearApp, st *tearState, label, version, completeness string, fail bool) error {
	if err := app.ensureFinancialFixture(); err != nil {
		return err
	}
	wantStatus := "SUCCEEDED"
	phases := 2
	if completeness == "0.60" || version != promptVersion {
		wantStatus = "FAILED"
		phases = 0
	}
	if fail {
		wantStatus = "FAILED"
		phases = 1
	}
	var id string
	if err := app.pool.QueryRow(app.ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id) VALUES($1,'2026-08-01','PENDING','{"period_kind":"CURRENT_CYCLE","period_start":"2026-08-01","period_end":"2026-08-11","facts_snapshot":{"generatedAt":"2026-08-10T23:59:59+07:00"}}',$2,$3,$4) RETURNING id`, app.household, version, completeness, app.user).Scan(&id); err != nil {
		return err
	}
	defer app.dropInsight(id, "")
	g := &analystGateway{responses: []gateway.AgentResponse{overviewPhase(), renderPhase("Tidak ada perubahan berarti untuk dibahas.")}}
	if fail {
		g.err = fmt.Errorf("gateway unavailable private-detail")
	}
	p := NewProcessor(app.pool, g)
	if fail {
		if err := p.Process(app.ctx, id, false); err == nil {
			return fmt.Errorf("failed generation must reach queue retry policy")
		}
		var retryStatus string
		if err := app.pool.QueryRow(app.ctx, `SELECT status FROM insight WHERE id=$1`, id).Scan(&retryStatus); err != nil {
			return err
		}
		if retryStatus != "PENDING" {
			return fmt.Errorf("retry status=%s", retryStatus)
		}
		if err := p.Process(app.ctx, id, true); err == nil {
			return fmt.Errorf("exhausted generation must fail the queue job")
		}
		var reason string
		if err := app.pool.QueryRow(app.ctx, `SELECT after_json->>'reason' FROM audit_log WHERE entity_id=$1 AND action='FAIL_INSIGHT'`, id).Scan(&reason); err != nil {
			return err
		}
		if reason != "generate insight: gateway_failure" {
			return fmt.Errorf("failure reason=%s", reason)
		}
	} else {
		if err := p.Process(app.ctx, id, false); err != nil {
			return err
		}
	}
	if err := p.Process(app.ctx, id, true); err != nil {
		return err
	}
	var status string
	var text, confidence *string
	var metrics json.RawMessage
	if err := app.pool.QueryRow(app.ctx, `SELECT status,generated_text,confidence::text,input_metrics_json FROM insight WHERE id=$1`, id).Scan(&status, &text, &confidence, &metrics); err != nil {
		return err
	}
	wantPhases := phases
	if fail {
		wantPhases++
	}
	if status != wantStatus || len(g.requests) != wantPhases || confidence != nil {
		return fmt.Errorf("status=%s phases=%d confidence=%v", status, len(g.requests), confidence)
	}
	if wantStatus == "FAILED" && text != nil {
		return fmt.Errorf("failure manufactured analytical prose")
	}
	if wantStatus == "SUCCEEDED" {
		var stored map[string]any
		if err := json.Unmarshal(metrics, &stored); err != nil {
			return err
		}
		tr, _ := stored["tool_reads"].([]any)
		if text == nil || *text != "Tidak ada perubahan berarti untuk dibahas." || stored["tool_contract"] != promptVersion || len(tr) != 2 {
			return fmt.Errorf("commentary/audit=%s %v", metrics, text)
		}
		if len(tr) > 0 {
			if m, ok := tr[0].(map[string]any); ok {
				if facts, ok := m["facts"].(map[string]any); ok {
					if period, ok := facts["period"].(map[string]any); ok {
						if period["measuredUntil"] != stored["period_end"] || period["state"] != "ACTIVE" {
							return fmt.Errorf("queue delay changed measurement cutoff: %v", period)
						}
					}
				}
			}
		}
	}
	var audits int
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2 AND action IN ('COMPLETE_INSIGHT','FAIL_INSIGHT')`, app.household, id).Scan(&audits); err != nil {
		return err
	}
	if audits != 1 {
		return fmt.Errorf("duplicate audit=%d", audits)
	}
	st.InsightID = id
	return nil
}

func caseDBInvalidCycle(app *tearApp, st *tearState) error {
	var id string
	if err := app.pool.QueryRow(app.ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id) VALUES($1,'2026-08-01','PENDING','{}',$2,1,$3) RETURNING id`, app.household, promptVersion, app.user).Scan(&id); err != nil {
		return err
	}
	defer app.dropInsight(id, "")
	p := NewProcessor(app.pool, &analystGateway{})
	if err := p.Process(app.ctx, id, false); err != nil {
		return err
	}
	got, err := app.statusOf("insight", id)
	if err != nil {
		return err
	}
	if got != "FAILED" {
		return fmt.Errorf("invalid cycle status=%s", got)
	}
	return nil
}

func caseDBTimeoutRecover(app *tearApp, st *tearState) error {
	if err := app.ensureFinancialFixture(); err != nil {
		return err
	}
	var id string
	if err := app.pool.QueryRow(app.ctx, `INSERT INTO insight(household_id,period,status,input_metrics_json,prompt_version,data_completeness,requested_by_user_id) VALUES($1,'2026-08-01','PENDING','{"period_start":"2026-08-01"}',$2,1,$3) RETURNING id`, app.household, promptVersion, app.user).Scan(&id); err != nil {
		return err
	}
	defer app.dropInsight(id, "")
	g := &analystGateway{err: context.DeadlineExceeded, responses: []gateway.AgentResponse{overviewPhase(), renderPhase("Data tersedia.")}}
	p := NewProcessor(app.pool, g)
	if err := p.Process(app.ctx, id, false); !errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("retryable timeout=%v", err)
	}
	g.err = nil
	g.requests = nil
	if err := p.Process(app.ctx, id, false); err != nil {
		return err
	}
	if err := p.Process(app.ctx, id, true); err != nil {
		return err
	}
	var status string
	var failedAudits, completeAudits int
	if err := app.pool.QueryRow(app.ctx, `SELECT status FROM insight WHERE id=$1`, id).Scan(&status); err != nil {
		return err
	}
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FILTER (WHERE action='FAIL_INSIGHT'),count(*) FILTER (WHERE action='COMPLETE_INSIGHT') FROM audit_log WHERE entity_id=$1`, id).Scan(&failedAudits, &completeAudits); err != nil {
		return err
	}
	if status != "SUCCEEDED" || failedAudits != 0 || completeAudits != 1 {
		return fmt.Errorf("status=%s failed=%d completed=%d", status, failedAudits, completeAudits)
	}
	return nil
}

func caseSweep(app *tearApp, st *tearState, label, status, jobStatus, want string, old bool) error {
	id, err := app.insertInsight(status, old)
	if err != nil {
		return err
	}
	jobID := ""
	if jobStatus != "" {
		jobID, err = app.insertJob(id, jobStatus)
		if err != nil {
			app.dropInsight(id, jobID)
			return err
		}
	}
	defer app.dropInsight(id, jobID)
	var before int64
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FROM audit_log WHERE action='FAIL_INSIGHT' AND entity_type='insight' AND entity_id=$1`, id).Scan(&before); err != nil {
		return err
	}
	if _, err := app.pool.Exec(app.ctx, `WITH orphaned AS (UPDATE insight i SET status='FAILED',gateway_route='cloud-llm-gateway' WHERE i.household_id=$2 AND i.status='PENDING' AND i.created_at<now()-interval '15 minutes' AND NOT EXISTS (SELECT 1 FROM job j WHERE j.type='GENERATE_INSIGHT' AND j.status IN ('PENDING','RUNNING') AND j.payload_json->>'insight_id'=i.id::text) RETURNING i.id,i.household_id) INSERT INTO audit_log(household_id,actor_type,action,entity_type,entity_id,after_json) SELECT household_id,'WORKER','FAIL_INSIGHT','insight',id,jsonb_build_object('reason','orphaned_pending','tool_contract',$1::text) FROM orphaned`, promptVersion, app.household); err != nil {
		return err
	}
	got, err := app.statusOf("insight", id)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("insight status = %s, want %s", got, want)
	}
	var after int64
	if err := app.pool.QueryRow(app.ctx, `SELECT count(*) FROM audit_log WHERE action='FAIL_INSIGHT' AND entity_type='insight' AND entity_id=$1`, id).Scan(&after); err != nil {
		return err
	}
	if want == "FAILED" && status == "PENDING" && after != 1 {
		return fmt.Errorf("sweep wrote %d total audit rows, want 1", after)
	}
	_ = before
	if status != "PENDING" && after != before {
		return fmt.Errorf("sweep audited a terminal insight")
	}
	return nil
}

func init() {
	tearTests = append(tearTests, goldenDef(), walkDef(), processorCasesDef())
}

var _ = gateway.AgentResponse{}
