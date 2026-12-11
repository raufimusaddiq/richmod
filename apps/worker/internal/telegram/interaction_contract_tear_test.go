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
	Done []string `json:"done"`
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
			for start := 0; start < len(rs); start += 1 {
				end := start + 1
				if end > len(rs) {
					end = len(rs)
				}
				choices = append(choices, tearhost.Exact(map[string]any{"op": "chunk", "from": start, "to": end}, 8))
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
			if op.Op == "chunk" {
				if op.From < 0 || op.To > len(rs) || op.From >= op.To {
					return nil, fmt.Errorf("bad chunk %d:%d of %d", op.From, op.To, len(rs))
				}
				for _, r := range rs[op.From:op.To] {
					if err := runOne(r); err != nil {
						return nil, err
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "chunk", "from": op.From, "to": op.To})
				return b, nil
			}
			for _, r := range rs {
				if op.Case == fmt.Sprintf("%s/%d/%s", id, indexOf(rs, r), r.name) {
					if err := runOne(r); err != nil {
						return nil, err
					}
					break
				}
			}
			b, _ := json.Marshal(map[string]any{"op": op.Op, "case": op.Case})
			return b, nil
		},
	}
}

func indexOf(rs []tg1Row, target tg1Row) int {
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
