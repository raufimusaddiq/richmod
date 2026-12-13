package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type qtApp struct {
	pool *pgxpool.Pool
	hh   string
	src  string
}

type qtState struct {
	Seeded bool `json:"seeded"`
}

type qtAction struct {
	Op   string `json:"op"`
	Type string `json:"type"`
	Kind string `json:"kind"`
}

type qtReply struct {
	Op       string `json:"op"`
	Lane     string `json:"lane"`
	WantLane string `json:"want_lane"`
	HH       string `json:"hh"`
	WantHH   string `json:"want_hh"`
	Err      bool   `json:"err"`
	Kind     string `json:"kind"`
	Type     string `json:"type"`
}

func init() { RegisterTear(qtDef()) }

func qtDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "queue-trigger",
			Description: "DB lane trigger matches Go classifyLane; household derived from payload anchor; overflow chat_id nulls",
			MaxSteps:    8,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &qtState{} },
		Open:     qtOpen,
		Close: func(app any) error {
			app.(*qtApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			types := []any{
				"PROCESS_TELEGRAM_CALLBACK", "PROCESS_TELEGRAM_CARD_ANSWER", "PROCESS_TELEGRAM_TEXT",
				"SEND_TELEGRAM_MESSAGE", "EDIT_TELEGRAM_MESSAGE", "RETIRE_TELEGRAM_REVIEW_CARD",
				"FETCH_TELEGRAM_IMAGE", "COMPLETE_BANK_REVIEW", "PROJECT_TELEGRAM_REVIEW",
				"PROCESS_BANK_EMAIL", "PROCESS_FINANCIAL_EMAIL", "PROCESS_FINANCIAL_EMAIL_PREVIEW",
				"PROCESS_DOCUMENT", "PROCESS_PAYSLIP", "PROCESS_RECEIPT", "PROCESS_TRANSACTION_SCREENSHOT",
				"GENERATE_INSIGHT", "GENERATE_CYCLE_RESIDUAL_REVIEW", "EXPIRE_UBAH_BUTTON",
			}
			return []tearhost.Choice{
				tearhost.Generated("lane", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("lane")},
					tearhost.GenField{Name: "type", Gen: tearhost.GElement(types...)},
				), 3),
				tearhost.Generated("anchor", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("anchor")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("anchored", "unanchored", "overflow")},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := qtRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: qtRound,
		Check: func(w *tearhost.World) error { return nil },
	}
}

func qtOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "queue-trigger")
	a := &qtApp{pool: pool}
	if a.hh, err = func() (string, error) {
		var id string
		err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&id)
		return id, err
	}(); err != nil {
		return fail(err)
	}
	if a.src, err = func() (string, error) {
		var id string
		err := pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'\x00','RECEIVED') RETURNING id`, a.hh, trial.Prefix).Scan(&id)
		return id, err
	}(); err != nil {
		return fail(err)
	}
	return a, nil
}

func qtRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*qtApp)
	bg := context.Background()
	tx, err := a.pool.Begin(bg)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(bg)
	acts := make([]qtAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]qtReply, len(raws))
	for i, act := range acts {
		replies[i] = qtDo(bg, tx, a, act)
	}
	for i, act := range acts {
		if err := qtJudge(act, replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func qtDo(bg context.Context, tx pgx.Tx, a *qtApp, act qtAction) qtReply {
	switch act.Op {
	case "lane":
		var lane string
		if err := tx.QueryRow(bg, `INSERT INTO job(type,payload_json,run_after) VALUES($1,'{}'::jsonb,now()+interval '1 day') RETURNING lane`, act.Type).Scan(&lane); err != nil {
			return qtReply{Op: act.Op, Type: act.Type, Err: true, WantLane: classifyLane(act.Type)}
		}
		return qtReply{Op: act.Op, Type: act.Type, Lane: lane, WantLane: classifyLane(act.Type)}
	case "anchor":
		var typ, payload string
		switch act.Kind {
		case "anchored":
			typ = "PROCESS_TELEGRAM_TEXT"
			payload = fmt.Sprintf(`{"source_event_id":%q}`, a.src)
		case "overflow":
			typ = "SEND_TELEGRAM_MESSAGE"
			payload = `{"chat_id":"9999999999999999999"}`
		default:
			typ = "SEND_TELEGRAM_MESSAGE"
			payload = `{"chat_id":"not-a-number"}`
		}
		var hh *string
		if err := tx.QueryRow(bg, `INSERT INTO job(type,payload_json,run_after) VALUES($1,$2::jsonb,now()+interval '1 day') RETURNING household_id::text`, typ, payload).Scan(&hh); err != nil {
			return qtReply{Op: act.Op, Kind: act.Kind, Type: typ, Err: true}
		}
		got := ""
		if hh != nil {
			got = *hh
		}
		want := ""
		if act.Kind == "anchored" {
			want = a.hh
		}
		return qtReply{Op: act.Op, Kind: act.Kind, Type: typ, HH: got, WantHH: want}
	}
	return qtReply{Op: act.Op}
}

func qtJudge(act qtAction, r qtReply) error {
	if act.Op == "lane" {
		if r.Err {
			return tearhost.Assert("db-lane-trigger", fmt.Sprintf("type=%s insert err", act.Type))
		}
		if r.Lane != r.WantLane {
			return tearhost.Assert("db-lane-trigger", fmt.Sprintf("type=%s dbLane=%s goLane=%s", act.Type, r.Lane, r.WantLane))
		}
	}
	if act.Op == "anchor" {
		if r.Err {
			return tearhost.Assert("db-household-anchor", fmt.Sprintf("kind=%s insert err", act.Kind))
		}
		if r.HH != r.WantHH {
			return tearhost.Assert("db-household-anchor", fmt.Sprintf("kind=%s hh=%q want=%q", act.Kind, r.HH, r.WantHH))
		}
	}
	return nil
}
