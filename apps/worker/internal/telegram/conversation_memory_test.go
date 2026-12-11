package telegram

import (
	"fmt"
	"strings"
)

func turnsOf(n int) []PublicTurn {
	var turns []PublicTurn
	for i := 0; i < n; i++ {
		turns = append(turns,
			PublicTurn{Role: "USER", Text: fmt.Sprintf("pertanyaan %d %s", i, strings.Repeat("x", 400))},
			PublicTurn{Role: "TOOL", Tool: "get_cycle_changes", Context: map[string]any{"rows": strings.Repeat("d", 5000)}},
			PublicTurn{Role: "ASSISTANT", Text: fmt.Sprintf("jawaban %d %s", i, strings.Repeat("y", 600))},
		)
	}
	return turns
}

func verbatimStart(turns []PublicTurn) int {
	seen := 0
	for index := len(turns) - 1; index >= 0; index-- {
		if turns[index].Role == "USER" {
			seen++
			if seen == verbatimExchanges {
				return index
			}
		}
	}
	return 0
}
