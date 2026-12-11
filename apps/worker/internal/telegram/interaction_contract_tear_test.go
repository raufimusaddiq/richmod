package telegram

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tg1Op struct {
	Op  string `json:"op"`
	Idx int    `json:"idx"`
}

const tg1ChunkSize = 2
const tg1MaxParallel = 2

func tg1Chunks(rs []tg1Row) [][]tg1Row {
	var chunks [][]tg1Row
	for start := 0; start < len(rs); start += tg1ChunkSize {
		end := start + tg1ChunkSize
		if end > len(rs) {
			end = len(rs)
		}
		chunks = append(chunks, rs[start:end])
	}
	return chunks
}

func tg1RunRow(row tg1Row) error {
	err := tg1Recover(func() error {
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
	if err == nil {
		if path := os.Getenv("TG1_ROW_LOG"); path != "" {
			if f, openErr := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); openErr == nil {
				fmt.Fprintln(f, row.kind+"|"+row.name)
				f.Close()
			}
		}
	}
	return err
}

func tg1ContractDef(id string, maxSteps int, rows func() []tg1Row) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: maxSteps, Hosts: []string{"app"}},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			rs := rows()
			chunks := tg1Chunks(rs)
			choices := make([]tearhost.Choice, 0, len(rs)+1)
			for i := range rs {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "row", "idx": i}, 1))
			}
			idx := int((w.Ctx.Seed + uint64(w.Step)) % uint64(len(chunks)))
			choices = append(choices, tearhost.Exact(map[string]any{"op": "chunk", "idx": idx}, 8))
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op tg1Op
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			rs := rows()
			if op.Op == "row" {
				if op.Idx < 0 || op.Idx >= len(rs) {
					return nil, fmt.Errorf("bad contract row %d of %d", op.Idx, len(rs))
				}
				if err := tg1RunRow(rs[op.Idx]); err != nil {
					return nil, err
				}
				b, _ := json.Marshal(map[string]any{"op": "row", "idx": op.Idx})
				return b, nil
			}
			chunks := tg1Chunks(rs)
			if op.Op != "chunk" || op.Idx < 0 || op.Idx >= len(chunks) {
				return nil, fmt.Errorf("bad contract chunk %q/%d of %d", op.Op, op.Idx, len(chunks))
			}
			chunk := chunks[op.Idx]
			errs := make([]error, len(chunk))
			var wg sync.WaitGroup
			sem := make(chan struct{}, tg1MaxParallel)
			for i, row := range chunk {
				wg.Add(1)
				go func(i int, row tg1Row) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					errs[i] = tg1RunRow(row)
				}(i, row)
			}
			wg.Wait()
			for _, err := range errs {
				if err != nil {
					return nil, err
				}
			}
			b, _ := json.Marshal(map[string]any{"op": "chunk", "idx": op.Idx})
			return b, nil
		},
	}
}

func init() {
	RegisterTear(
		tg1ContractDef("tg1-engine-contract", 3, tg1EngineRows),
		tg1ContractDef("tg1-transfer-contract", 5, tg1TransferRows),
		tg1ContractDef("tg1-salary-contract", 3, tg1SalaryRows),
		tg1ContractDef("tg1-cycle-contract", 3, tg1CycleRows),
	)
}
