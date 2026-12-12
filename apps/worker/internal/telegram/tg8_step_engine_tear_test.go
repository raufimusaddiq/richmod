package telegram

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func tg8Golden(model string) ([]string, error) {
	raw, err := testsupport.ReadGolden(model, "fixture.txt")
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n"), nil
}

func tg8Run(fn func(t *testing.T)) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case tg5Fail:
				err = v
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	tg5Shim(fn)
	return nil
}

func tg8StepRows() ([]string, error) {
	lines, err := tg8Golden("step_engine")
	if err != nil {
		return nil, err
	}
	for i, line := range lines {
		if len(strings.Fields(line)) != 3 {
			return lines[:i], nil
		}
	}
	return lines, nil
}

func tg8StepQFlowRow(line string) error {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return fmt.Errorf("malformed step row %q", line)
	}
	flowName, phase, want := fields[0], fields[1], fields[2]
	flow, ok := stepEngineFlows[flowName]
	if !ok {
		return fmt.Errorf("no Go flow for %q", flowName)
	}
	if phase == "DONE" || phase == "QUEUED" {
		return nil
	}
	state, ok := stepEnginePhases[phase]
	if !ok || !contains(flow.reachable, phase) {
		return nil
	}
	card := agentReviewBinding{
		Kind: flow.kind, ReviewType: flow.reviewType, ConversationState: state,
		MerchantID: flow.merchantID, TargetID: "x", ReviewRequestID: "r",
	}
	step, ok := stepForBinding(card)
	if !ok {
		return fmt.Errorf("%s %s has no Go step, model asks %q", flowName, phase, want)
	}
	if got := stepEngineAsk(step.Kind); got != want {
		return fmt.Errorf("%s %s: Go asks %q (kind=%q fact=%q state=%q), model asks %q", flowName, phase, got, step.Kind, step.Fact, step.State, want)
	}
	return nil
}

func tg8StepStructure(rows []string) error {
	lines, err := tg8Golden("step_engine")
	if err != nil {
		return err
	}
	if replayed := len(lines) - len(rows); replayed != 12 {
		return fmt.Errorf("fixture replays %d rows, want 12", replayed)
	}
	ubah := 0
	for _, line := range lines[len(rows):] {
		switch strings.SplitN(line, "|", 2)[0] {
		case "BEFORE", "AT", "AFTER":
			ubah++
		}
	}
	if ubah != 4 {
		return fmt.Errorf("fixture has %d ubah window rows, want 4", ubah)
	}
	return nil
}

func tg8StepQFlowAll(rows []string) error {
	if len(rows) != 66 {
		return fmt.Errorf("step table has %d rows, want 66", len(rows))
	}
	compared, terminal, unreachable := 0, 0, 0
	for _, line := range rows {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return fmt.Errorf("malformed step row %q", line)
		}
		if fields[1] == "DONE" || fields[1] == "QUEUED" {
			terminal++
			continue
		}
		flow := stepEngineFlows[fields[0]]
		if _, ok := stepEnginePhases[fields[1]]; !ok || !contains(flow.reachable, fields[1]) {
			unreachable++
			continue
		}
		if err := tg8StepQFlowRow(line); err != nil {
			return err
		}
		compared++
	}
	if compared != 16 || terminal != 12 || unreachable != 38 {
		return fmt.Errorf("compared=%d terminal=%d unreachable=%d, want 16/12/38", compared, terminal, unreachable)
	}
	return nil
}

func tg8StepQFlowDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "tg8-step-qflow", MaxSteps: 1, Hosts: []string{"app"}},
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			rows, err := tg8StepRows()
			if err != nil {
				return nil, err
			}
			out := make([]tearhost.Choice, 0, len(rows)+1)
			for i := range rows {
				out = append(out, tearhost.Exact(map[string]any{"op": "row", "i": i}, 1))
			}
			out = append(out, tearhost.Exact(map[string]any{"op": "all"}, 8))
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
				I  int    `json:"i"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			rows, err := tg8StepRows()
			if err != nil {
				return nil, err
			}
			if in.Op == "all" {
				if err := tg8StepStructure(rows); err != nil {
					return nil, err
				}
				if err := tg8StepQFlowAll(rows); err != nil {
					return nil, err
				}
			} else {
				if in.I < 0 || in.I >= len(rows) {
					return nil, fmt.Errorf("bad row %d", in.I)
				}
				if err := tg8StepQFlowRow(rows[in.I]); err != nil {
					return nil, err
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func tg8StepCycleDef() tearhost.TestDef {
	chunks := 4
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "tg8-step-cycle", MaxSteps: 1, Hosts: []string{"app"}},
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			lines, err := tg8CycleLines()
			if err != nil {
				return nil, err
			}
			out := make([]tearhost.Choice, 0, len(lines)+chunks)
			for i := range lines {
				out = append(out, tearhost.Exact(map[string]any{"op": "row", "i": i}, 1))
			}
			for c := 0; c < chunks; c++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "i": c}, 8))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
				I  int    `json:"i"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			lines, err := tg8CycleLines()
			if err != nil {
				return nil, err
			}
			run := func(line string) error {
				return tg8Run(func(t *testing.T) {
					got := replayStepEngineCycle(t, line)
					if stepEngineCycleCanonical(got) != stepEngineCycleCanonical(line) {
						t.Fatalf("model and Go disagree\nmodel: %s\nreal:  %s", line, got)
					}
				})
			}
			if in.Op == "chunk" {
				size := (len(lines) + chunks - 1) / chunks
				lo := in.I * size
				hi := lo + size
				if lo > len(lines) {
					lo = len(lines)
				}
				if hi > len(lines) {
					hi = len(lines)
				}
				for _, line := range lines[lo:hi] {
					if err := run(line); err != nil {
						return nil, err
					}
				}
			} else {
				if in.I < 0 || in.I >= len(lines) {
					return nil, fmt.Errorf("bad row %d", in.I)
				}
				if err := run(lines[in.I]); err != nil {
					return nil, err
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func tg8CycleLines() ([]string, error) {
	lines, err := tg8Golden("step_engine")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range lines {
		phase, _, _ := strings.Cut(line, "|")
		switch phase {
		case "DETAIL", "ACCOUNT", "AMOUNT", "DONE":
			out = append(out, line)
		}
	}
	return out, nil
}

func init() {
	RegisterTear(tg8StepQFlowDef(), tg8StepCycleDef())
}
