package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type qRedactedTimeout struct{}

func (qRedactedTimeout) Error() string { return "generate insight: gateway_timeout" }
func (qRedactedTimeout) Unwrap() error { return context.DeadlineExceeded }

type qPerm struct{ msg string }

func (e qPerm) Error() string        { return e.msg }
func (e qPerm) Permanent() bool      { return true }
type qRate struct{ wait time.Duration }

func (e qRate) Error() string             { return "rate limited" }
func (e qRate) RetryAfter() time.Duration { return e.wait }

type qpAction struct {
	Op     string `json:"op"`
	Att    int    `json:"att"`
	Max    int    `json:"max"`
	Def    int    `json:"def"`
	Hint   int    `json:"hint"`
	Kind   string `json:"kind"`
	Delay  int    `json:"delay"`
	Msg    string `json:"msg"`
	Cancel bool   `json:"cancel"`
}

type qpReply struct {
	Op        string `json:"op"`
	Att       int    `json:"att"`
	Max       int    `json:"max"`
	Def       int    `json:"def"`
	Hint      int    `json:"hint"`
	Kind      string `json:"kind"`
	Final     bool   `json:"final"`
	Perm      bool   `json:"perm"`
	Exhausted bool   `json:"exhausted"`
	Lane      string `json:"lane"`
	Class     string `json:"class"`
	DelaySec  int    `json:"delay_sec"`
	DeferSec  int    `json:"defer_sec"`
	BaseSec   int    `json:"base_sec"`
	JitterSec int    `json:"jitter_sec"`
	Err       bool   `json:"err"`
}

func init() { RegisterTear(qpDef()) }

func qpDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "queue-pure",
			Description: "finality, permanence, exhaustion, lane, error class, backoff shapes for every generated input",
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
			return tearhost.Raw(`{"ok":true}`)
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("finality", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("finality")},
					tearhost.GenField{Name: "att", Gen: tearhost.GInt(0, 6)},
					tearhost.GenField{Name: "max", Gen: tearhost.GInt(1, 5)},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("transient", "perm", "lease", "redacted")},
				), 3),
				tearhost.Generated("laneclass", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("laneclass")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("deterministic", "model", "interactive", "unknown")},
					tearhost.GenField{Name: "msg", Gen: tearhost.GElement("timeout", "db", "telegram", "llm", "network", "other")},
				), 2),
				tearhost.Generated("backoff", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("backoff")},
					tearhost.GenField{Name: "att", Gen: tearhost.GInt(0, 10)},
					tearhost.GenField{Name: "hint", Gen: tearhost.GElement(-1, 0, 1, 37, 3600, 10800, 259200)},
					tearhost.GenField{Name: "def", Gen: tearhost.GInt(0, 12)},
					tearhost.GenField{Name: "delay", Gen: tearhost.GElement(0, 1, 60, 600)},
				), 3),
				tearhost.Generated("permanent", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("permanent")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("plain", "wrapped", "join", "nil")},
					tearhost.GenField{Name: "att", Gen: tearhost.GInt(0, 3)},
				), 2),
				tearhost.Generated("finalize", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("finalize")},
					tearhost.GenField{Name: "cancel", Gen: tearhost.GBool()},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := qpRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: qpRound,
		Check: func(w *tearhost.World) error { return nil },
	}
}

func qpErr(kind string) error {
	switch kind {
	case "perm":
		return qPerm{msg: "permanent model failure"}
	case "lease":
		return LeaseExpiredError{Attempts: 3, MaxAttempts: 2}
	case "redacted":
		return qRedactedTimeout{}
	default:
		return errors.New("temporary")
	}
}

func qpRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	acts := make([]qpAction, len(raws))
	for i, raw := range raws {
		if err := decodeQP(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]qpReply, len(raws))
	for i, act := range acts {
		replies[i] = qpDo(act)
	}
	for i, act := range acts {
		r := replies[i]
		if err := qpJudge(act, r); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		b, _ := marshalQP(r)
		out[i] = b
	}
	return out, nil
}

func decodeQP(raw tearhost.Raw, v *qpAction) error {
	return json.Unmarshal(raw, v)
}

func marshalQP(v any) ([]byte, error) { return json.Marshal(v) }

func qpDo(act qpAction) qpReply {
	defJobType := map[string]string{"deterministic": "GENERATE_CYCLE_RESIDUAL_REVIEW", "model": "GENERATE_INSIGHT", "interactive": "PROCESS_TELEGRAM_CALLBACK", "unknown": "NOPE_UNKNOWN"}
	switch act.Op {
	case "finality":
		job := Job{Attempts: act.Att, MaxAttempts: act.Max}
		e := qpErr(act.Kind)
		return qpReply{Op: act.Op, Att: act.Att, Max: act.Max, Kind: act.Kind, Final: Final(job, e), Exhausted: Exhausted(job), Perm: isPermanent(e)}
	case "permanent":
		var e error
		cause := errors.New("HTTP 400")
		switch act.Kind {
		case "wrapped":
			e = fmt.Errorf("extract: %w", Permanent(cause))
		case "join":
			e = errors.Join(errors.New("outer"), qPerm{msg: "perm"})
		case "nil":
			e = Permanent(nil)
		default:
			e = Permanent(cause)
		}
		perm := false
		isCause := false
		if e != nil {
			perm = isPermanent(e)
			isCause = errors.Is(e, cause) || errors.Is(e, qPerm{msg: "perm"})
		}
		return qpReply{Op: act.Op, Att: act.Att, Kind: act.Kind, Perm: perm, Final: e != nil && Final(Job{Attempts: act.Att, MaxAttempts: 5}, e), Err: isCause}
	case "laneclass":
		jt := defJobType[act.Kind]
		if jt == "" {
			jt = "GENERATE_INSIGHT"
		}
		var e error
		switch act.Msg {
		case "timeout":
			e = fmt.Errorf("wrap: %w", context.DeadlineExceeded)
		case "db":
			e = errors.New("pg: SQLSTATE 23505 duplicate")
		case "telegram":
			e = errors.New("Telegram send failed")
		case "llm":
			e = errors.New("LLM gateway Structured output invalid")
		case "network":
			e = errors.New("dial connection refused")
		default:
			e = errors.New("something else")
		}
		return qpReply{Op: act.Op, Kind: act.Kind, Lane: classifyLane(jt), Class: classifyError(e)}
	case "backoff":
		job := Job{Attempts: act.Att}
		var e error
		if act.Hint > 0 {
			e = fmt.Errorf("send: %w", qRate{wait: time.Duration(act.Hint) * time.Second})
		} else {
			e = errors.New("temporary")
		}
		return qpReply{Op: act.Op, Att: act.Att, Hint: act.Hint, Def: act.Def, DelaySec: retryDelaySeconds(job, e), DeferSec: int(deferralDelayFor(act.Def, e).Seconds()), BaseSec: int(DeferralDelay(act.Def).Seconds())}
	case "finalize":
		parent := context.Background()
		var cancel context.CancelFunc
		if act.Cancel {
			parent, cancel = context.WithCancel(parent)
			cancel()
		}
		ctx, release := finalizeContext(parent)
		defer release()
		deadline, ok := ctx.Deadline()
		errNow := ctx.Err()
		_ = deadline
		_ = ok
		return qpReply{Op: act.Op, Final: errNow == nil && ok && time.Until(deadline) <= finalizeTimeout && time.Until(deadline) > 0}
	}
	return qpReply{Op: act.Op}
}

func qpJudge(act qpAction, r qpReply) error {
	switch act.Op {
	case "finality":
		if act.Att > act.Max && !r.Exhausted {
			return tearhost.Assert("exhausted-when-over-max", fmt.Sprintf("att=%d max=%d exhausted=false", act.Att, act.Max))
		}
		if act.Att <= act.Max && r.Exhausted {
			return tearhost.Assert("exhausted-when-over-max", fmt.Sprintf("att=%d max=%d exhausted=true", act.Att, act.Max))
		}
		wantFinal := act.Att >= act.Max || act.Kind == "perm" || act.Kind == "lease"
		if act.Kind == "redacted" {
			wantFinal = act.Att >= act.Max
		}
		if r.Final != wantFinal {
			return tearhost.Assert("final-last-or-permanent", fmt.Sprintf("att=%d max=%d kind=%s final=%v want %v", act.Att, act.Max, act.Kind, r.Final, wantFinal))
		}
		if (act.Kind == "perm" || act.Kind == "lease") && !r.Perm {
			return tearhost.Assert("permanent-recognized", fmt.Sprintf("kind=%s perm=%v", act.Kind, r.Perm))
		}
	case "permanent":
		if act.Kind == "nil" {
			if r.Perm || r.Final {
				return tearhost.Assert("permanent-nil-safe", fmt.Sprintf("nil permanent perm=%v final=%v", r.Perm, r.Final))
			}
		} else {
			if !r.Perm {
				return tearhost.Assert("permanent-wraps", fmt.Sprintf("kind=%s not permanent", act.Kind))
			}
			if !r.Final {
				return tearhost.Assert("permanent-final-first-attempt", fmt.Sprintf("kind=%s att=%d final=false", act.Kind, act.Att))
			}
		}
	case "laneclass":
		if act.Kind == "deterministic" && r.Lane != "DETERMINISTIC" {
			return tearhost.Assert("deterministic-lane-isolation", fmt.Sprintf("lane=%s", r.Lane))
		}
		if act.Kind == "model" && (r.Lane == "DETERMINISTIC" || r.Lane == "INTERACTIVE") {
			return tearhost.Assert("model-not-deterministic-lane", fmt.Sprintf("model lane=%s", r.Lane))
		}
		if act.Kind == "interactive" && r.Lane != "INTERACTIVE" {
			return tearhost.Assert("interactive-lane", fmt.Sprintf("lane=%s", r.Lane))
		}
		wantClass := map[string]string{"timeout": "TIMEOUT", "db": "DATABASE", "telegram": "TELEGRAM_API", "llm": "LLM_GATEWAY", "network": "NETWORK", "other": "OTHER"}[act.Msg]
		if wantClass != "" && r.Class != wantClass {
			return tearhost.Assert("error-class", fmt.Sprintf("msg=%s class=%s want %s", act.Msg, r.Class, wantClass))
		}
		if classifyError(nil) != "UNKNOWN" {
			return tearhost.Assert("error-class-nil", "nil class")
		}
	case "backoff":
		if act.Hint > 3600 {
			if r.DelaySec != 3600 {
				return tearhost.Assert("retry-hint-capped-1h", fmt.Sprintf("hint=%d delay=%d", act.Hint, r.DelaySec))
			}
		} else if act.Hint > 0 {
			if r.DelaySec != act.Hint {
				return tearhost.Assert("retry-hint-exact", fmt.Sprintf("hint=%d delay=%d", act.Hint, r.DelaySec))
			}
		} else {
			base := 1 << min(act.Att, 8)
			if r.DelaySec < base || r.DelaySec > base+base/5+1 {
				return tearhost.Assert("retry-backoff-jitter-range", fmt.Sprintf("att=%d delay=%d base=%d", act.Att, r.DelaySec, base))
			}
		}
		baseD, _ := DeferralDelay(act.Def), 0
		_ = baseD
		if r.BaseSec < 300 || r.BaseSec > 3600 {
			return tearhost.Assert("deferral-base-bounds", fmt.Sprintf("def=%d base=%d", act.Def, r.BaseSec))
		}
		if act.Def >= 4 && r.BaseSec != 3600 {
			return tearhost.Assert("deferral-cap-1h", fmt.Sprintf("def=%d base=%d", act.Def, r.BaseSec))
		}
		if act.Hint > 0 && act.Hint < r.BaseSec {
			if r.DeferSec != r.BaseSec {
				return tearhost.Assert("deferral-hint-floor", fmt.Sprintf("hint=%d base=%d defer=%d", act.Hint, r.BaseSec, r.DeferSec))
			}
		}
		if act.Hint > 86400 && r.DeferSec != 86400 {
			return tearhost.Assert("deferral-hint-cap-24h", fmt.Sprintf("hint=%d defer=%d", act.Hint, r.DeferSec))
		}
		if strings.Contains(fmt.Sprintf("%v", act), "x") {
			_ = 0
		}
	case "finalize":
		if !r.Final {
			return tearhost.Assert("finalize-survives-cancel", fmt.Sprintf("cancel=%v final=%v", act.Cancel, r.Final))
		}
	}
	return nil
}
