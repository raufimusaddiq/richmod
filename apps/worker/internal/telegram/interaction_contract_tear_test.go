package telegram

import (
	"encoding/json"
	"fmt"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tg1Op struct {
	Op   string `json:"op"`
	Case string `json:"case"`
	From int    `json:"from"`
	To   int    `json:"to"`
}

type tg1State struct {
	Done   []string `json:"done"`
	Next   int      `json:"next"`
	Seen   []bool   `json:"seen"`
	HasSaw bool     `json:"has_saw"`
}

func tg1Cases() []tg1Row {
	var all []tg1Row
	all = append(all, tg1EngineRows()...)
	all = append(all, tg1TransferRows()...)
	all = append(all, tg1SalaryRows()...)
	all = append(all, tg1CycleRows()...)
	return all
}

func tg1RunRow(row tg1Row) error {
	return tg1Recover(func() error {
		h, err := tg1NewHarness(row.kind, row.options...)
		if err != nil {
			return err
		}
		defer func() {
			if h != nil && h.f.pool != nil {
				h.f.pool.Close()
			}
		}()
		row.run(h)
		h.deliver()
		h.wantNoBoundPrompt()
		return nil
	})
}

func tg1ContractDef(id string, rows func() []tg1Row) tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, MaxSteps: 2, Hosts: []string{"app"}},
		NewState: func() any { return &tg1State{} },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			rs := rows()
			choices := make([]tearhost.Choice, 0, len(rs)+1)
			for i, r := range rs {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "case", "case": fmt.Sprintf("%s/%d/%s", id, i, r.name)}, 1))
			}
			st, _ := w.State.(*tg1State)
			if st != nil {
				unseen := 0
				if st.HasSaw {
					for _, seen := range st.Seen {
						if !seen {
							unseen++
						}
					}
				} else {
					unseen = len(rs)
				}
				if unseen > 0 {
					choices = append(choices, tearhost.Exact(map[string]any{"op": "next"}, 8))
				}
			} else {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "next"}, 8))
			}
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op tg1Op
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			st := w.State.(*tg1State)
			rs := rows()
			runOne := func(r tg1Row) error {
				if err := tg1RunRow(r); err != nil {
					return err
				}
				st.Done = append(st.Done, r.name)
				return nil
			}
			if !st.HasSaw {
				st.Seen = make([]bool, len(rs))
				st.HasSaw = true
			}
			if op.Op == "next" {
				idx := -1
				for i := st.Next; i < len(rs); i++ {
					if !st.Seen[i] {
						idx = i
						break
					}
				}
				if idx < 0 {
					for i := 0; i < len(rs); i++ {
						if !st.Seen[i] {
							idx = i
							break
						}
					}
				}
				if idx < 0 {
					return nil, fmt.Errorf("next: all %d rows already seen", len(rs))
				}
				st.Next = idx + 1
				r := rs[idx]
				if err := runOne(r); err != nil {
					return nil, err
				}
				st.Seen[idx] = true
				b, _ := json.Marshal(map[string]any{"op": "next", "idx": idx, "case": r.name, "next": st.Next})
				return b, nil
			}
			matched := false
			for i, r := range rs {
				if op.Case == fmt.Sprintf("%s/%d/%s", id, i, r.name) {
					if err := runOne(r); err != nil {
						return nil, err
					}
					st.Seen[i] = true
					if i+1 > st.Next {
						st.Next = i + 1
					}
					matched = true
					break
				}
			}
			if !matched {
				return nil, fmt.Errorf("no contract row matches case %q", op.Case)
			}
			b, _ := json.Marshal(map[string]any{"op": op.Op, "case": op.Case})
			return b, nil
		},
	}
}

func tg1IndexOf(rs []tg1Row, target tg1Row) int {
	for i, r := range rs {
		if r.name == target.name && r.kind == target.kind {
			return i
		}
	}
	return -1
}

func init() {
	RegisterTear(
		tg1ContractDef("tg1-engine-contract", tg1EngineRows),
		tg1ContractDef("tg1-transfer-contract", tg1TransferRows),
		tg1ContractDef("tg1-salary-contract", tg1SalaryRows),
		tg1ContractDef("tg1-cycle-contract", tg1CycleRows),
	)
}
