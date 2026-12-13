package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/queue"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

type wm2Action struct {
	Op       string `json:"op"`
	Job      string `json:"job"`
	Kind     string `json:"kind"`
	Att      int    `json:"att"`
	Max      int    `json:"max"`
	Def      int    `json:"def"`
	Stopping bool   `json:"stopping"`
	Env      string `json:"env"`
	Stuck    bool   `json:"stuck"`
}

type wm2Reply struct {
	Op       string `json:"op"`
	Action   string `json:"action"`
	Perm     bool   `json:"perm"`
	FinalQ   bool   `json:"finalq"`
	Same     bool   `json:"same"`
	Enabled  bool   `json:"enabled"`
	Drained  bool   `json:"drained"`
	TermNil  bool   `json:"term_nil"`
	DimsOK   bool   `json:"dims_ok"`
	UUIDOK   bool   `json:"uuid_ok"`
	Kind     string `json:"kind"`
}

func init() { RegisterTear(wm2Def()) }

func wm2Def() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "worker-settle-model",
			Description: "settle defer/fail/release policy, permanent on rejection, terminal steps exist, phaseMetric + envEnabled shapes",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return map[string]any{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			return &struct{}{}, nil
		},
		Close: func(any) error { return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("settle", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("settle")},
					tearhost.GenField{Name: "job", Gen: tearhost.GElement("PROCESS_BANK_EMAIL", "PROCESS_FINANCIAL_EMAIL_PREVIEW", "PROCESS_DOCUMENT", "GENERATE_INSIGHT", "GENERATE_CYCLE_RESIDUAL_REVIEW", "PROCESS_TELEGRAM_TEXT", "PROCESS_RECEIPT", "SEND_TELEGRAM_MESSAGE")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("down503", "unreach", "reject400", "timeout408", "ordinary", "cancel", "gatedef")},
					tearhost.GenField{Name: "att", Gen: tearhost.GInt(0, 5)},
					tearhost.GenField{Name: "def", Gen: tearhost.GInt(0, 31)},
					tearhost.GenField{Name: "stopping", Gen: tearhost.GBool()},
				), 4),
				tearhost.Generated("terminal", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("terminal")},
					tearhost.GenField{Name: "job", Gen: tearhost.GElement("PROCESS_TELEGRAM_TEXT", "PROCESS_TELEGRAM_CARD_ANSWER", "PROCESS_TELEGRAM_CALLBACK", "SEND_TELEGRAM_MESSAGE", "PROCESS_BANK_EMAIL", "PROCESS_FINANCIAL_EMAIL", "PROCESS_FINANCIAL_EMAIL_PREVIEW", "PROCESS_DOCUMENT", "PROCESS_PAYSLIP", "PROCESS_RECEIPT", "PROCESS_TRANSACTION_SCREENSHOT", "GENERATE_INSIGHT")},
				), 2),
				tearhost.Generated("env", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("env")},
					tearhost.GenField{Name: "env", Gen: tearhost.GElement("", "1", "true", "yes", "0", "false", "OFF", "no", "disabled", " disabled ", "junk")},
				), 1),
				tearhost.Generated("phase", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("phase")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("bogus", "valid", "empty")},
				), 1),
				tearhost.Generated("wait", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("wait")},
					tearhost.GenField{Name: "stuck", Gen: tearhost.GBool()},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := wm2Round(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: wm2Round,
		Check: func(w *tearhost.World) error { return nil },
	}
}

func wm2Err(kind string) error {
	switch kind {
	case "down503":
		return fmt.Errorf("extract: %w", &gateway.StatusError{StatusCode: 503, Endpoint: "responses"})
	case "unreach":
		return &gateway.UnavailableError{Err: errors.New("connection refused")}
	case "reject400":
		return &gateway.StatusError{StatusCode: 400}
	case "timeout408":
		return &gateway.StatusError{StatusCode: 408}
	case "gatedef":
		return &telegram.GatewayDeferral{Err: errors.New("gateway down")}
	case "cancel":
		return fmt.Errorf("process: %w", context.Canceled)
	default:
		return errors.New("database is locked")
	}
}

func wm2Round(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	acts := make([]wm2Action, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]wm2Reply, len(raws))
	for i, act := range acts {
		replies[i] = wm2Do(act)
	}
	for i, act := range acts {
		if err := wm2Judge(act, replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func isPermErr(err error) bool {
	var p interface{ Permanent() bool }
	return errors.As(err, &p) && p.Permanent()
}

func wm2Do(act wm2Action) wm2Reply {
	switch act.Op {
	case "settle":
		job := queue.Job{Type: act.Job, Attempts: act.Att, MaxAttempts: 5, Deferrals: act.Def}
		cause := wm2Err(act.Kind)
		action, effective := settle(act.Stopping, job, cause)
		name := "fail"
		if action == settleDefer {
			name = "defer"
		} else if action == settleRelease {
			name = "release"
		}
		_ = errors.Is(effective, cause)
		return wm2Reply{Op: act.Op, Action: name, Perm: isPermErr(effective), FinalQ: queue.Final(job, effective), Same: effective == cause || errors.Is(effective, cause), Kind: act.Kind}
	case "terminal":
		payload := "{}"
		if act.Job == "SEND_TELEGRAM_MESSAGE" {
			payload = `{"chat_id":1,"text":"retired"}`
		}
		job := queue.Job{ID: "60000000-0000-4000-8000-000000000001", Type: act.Job, Payload: json.RawMessage(payload)}
		step := terminalStep(job, errors.New("model failure"), nil, nil, nil, nil, nil)
		return wm2Reply{Op: act.Op, TermNil: step == nil, Kind: act.Job}
	case "env":
		os.Setenv("RICHMOD_TEAR_SWITCH", act.Env)
		return wm2Reply{Op: act.Op, Enabled: envEnabled("RICHMOD_TEAR_SWITCH"), Kind: act.Env}
	case "phase":
		var src string
		if act.Kind == "valid" {
			src = "6f1d3c0e-0000-4000-8000-000000000001"
		} else if act.Kind == "bogus" {
			src = "preview:6f1d3c0e-0000-4000-8000-000000000001"
		}
		p := phaseMetric(gateway.CallMetric{Capability: "GENERATIVE", Dimensions: []string{"category"}}, src)
		dimsOK := p.Dimensions != nil && p.AnsweredDimensions != nil && p.ResidualDimensions != nil
		uuidOK := true
		if act.Kind == "bogus" && p.SourceEventID != "" {
			uuidOK = false
		}
		if act.Kind == "valid" && p.SourceEventID != src {
			uuidOK = false
		}
		return wm2Reply{Op: act.Op, DimsOK: dimsOK, UUIDOK: uuidOK, Kind: act.Kind}
	case "wait":
		var wg sync.WaitGroup
		if act.Stuck {
			release := make(chan struct{})
			wg.Go(func() { <-release })
			drained := waitForLanes(&wg, 20*time.Millisecond)
			close(release)
			return wm2Reply{Op: act.Op, Drained: drained}
		}
		wg.Go(func() {})
		return wm2Reply{Op: act.Op, Drained: waitForLanes(&wg, time.Second)}
	}
	return wm2Reply{Op: act.Op}
}

func wm2Judge(act wm2Action, r wm2Reply) error {
	switch act.Op {
	case "settle":
		isPreview := act.Job == "PROCESS_FINANCIAL_EMAIL_PREVIEW"
		isModel := modelJobTypes[act.Job]
		if act.Job == "PROCESS_TELEGRAM_TEXT" {
			if act.Kind == "gatedef" {
				if r.Action != "defer" {
					return tearhost.Assert("text-gateway-deferral-defers", fmt.Sprintf("att=%d action=%s", act.Att, r.Action))
				}
				return nil
			}
			if act.Kind == "down503" || act.Kind == "unreach" {
				if r.Action != "fail" {
					return tearhost.Assert("text-settle-policy", fmt.Sprintf("att=%d action=%s", act.Att, r.Action))
				}
				if act.Att >= 2 && !r.Perm {
					return tearhost.Assert("text-terminal-attempt2", fmt.Sprintf("att=%d action=%s perm=%v", act.Att, r.Action, r.Perm))
				}
				if act.Att < 2 && r.Perm {
					return tearhost.Assert("text-terminal-attempt2", fmt.Sprintf("att=%d perm before cap", act.Att))
				}
			}
			if act.Kind == "reject400" && !r.Perm {
				return tearhost.Assert("text-reject-permanent", fmt.Sprintf("action=%s", r.Action))
			}
			return nil
		}
		if act.Stopping && act.Kind == "cancel" {
			if r.Action != "release" {
				return tearhost.Assert("shutdown-release", fmt.Sprintf("action=%s", r.Action))
			}
			return nil
		}
		if !act.Stopping && act.Kind == "cancel" && r.Action == "release" {
			return tearhost.Assert("cancel-not-release-while-running", "released without stopping")
		}
		if act.Kind == "down503" || act.Kind == "unreach" {
			if isModel && !isPreview {
				if act.Def < maxModelJobDeferrals {
					if r.Action != "defer" {
						return tearhost.Assert("model-defer-gateway-down", fmt.Sprintf("job=%s def=%d action=%s", act.Job, act.Def, r.Action))
					}
				} else if r.Action != "fail" {
					return tearhost.Assert("defer-budget-exhausted-fails", fmt.Sprintf("job=%s def=%d action=%s", act.Job, act.Def, r.Action))
				}
			}
			if isPreview && r.Action != "fail" {
				return tearhost.Assert("preview-fails-fast", fmt.Sprintf("action=%s", r.Action))
			}
			if !isModel && r.Action == "defer" {
				return tearhost.Assert("deterministic-never-defers", fmt.Sprintf("job=%s action=defer", act.Job))
			}
		}
		if act.Kind == "reject400" && isModel {
			if r.Action != "fail" || !r.Perm {
				return tearhost.Assert("reject-permanent-fail", fmt.Sprintf("job=%s action=%s perm=%v", act.Job, r.Action, r.Perm))
			}
			if !r.FinalQ && act.Att < 5 {
				return tearhost.Assert("reject-final-first-attempt", fmt.Sprintf("att=%d final=%v", act.Att, r.FinalQ))
			}
		}
		if act.Kind == "timeout408" && r.Perm {
			return tearhost.Assert("408-retryable", "408 marked permanent")
		}
		if act.Kind == "ordinary" {
			if r.Action != "fail" {
				return tearhost.Assert("ordinary-fails-on-budget", fmt.Sprintf("action=%s", r.Action))
			}
		}
	case "terminal":
		if r.TermNil {
			return tearhost.Assert("terminal-step-exists", fmt.Sprintf("job=%s has no terminal step", act.Job))
		}
	case "env":
		off := map[string]bool{"0": true, "false": true, "OFF": true, "no": true, "disabled": true, " disabled ": true}
		want := !off[act.Env]
		if act.Env == "" {
			want = true
		}
		if r.Enabled != want {
			return tearhost.Assert("env-enabled-default-on", fmt.Sprintf("env=%q got %v want %v", act.Env, r.Enabled, want))
		}
	case "phase":
		if !r.DimsOK {
			return tearhost.Assert("phase-dims-nonnull", "nil dimension slice")
		}
		if !r.UUIDOK {
			return tearhost.Assert("phase-source-uuid-only", fmt.Sprintf("kind=%s", act.Kind))
		}
	case "wait":
		if act.Stuck && r.Drained {
			return tearhost.Assert("wait-stuck-times-out", "stuck loop reported drained")
		}
		if !act.Stuck && !r.Drained {
			return tearhost.Assert("wait-finished-drains", "finished loop did not drain")
		}
	}
	return nil
}
