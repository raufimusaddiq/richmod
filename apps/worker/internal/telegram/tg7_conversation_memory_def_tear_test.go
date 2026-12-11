package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-conversation-memory", []string{"retried-turn", "recent-window", "recent-bounded", "concurrent-saves", "replay-category-refs"},
		func(name string) error {
			switch name {
			case "retried-turn":
				return tg7CaseRetriedTurn()
			case "recent-window":
				return tg7CaseRecentWindow()
			case "recent-bounded":
				return tg7CaseRecentBounded()
			case "concurrent-saves":
				return tg7CaseConcurrentSaves()
			case "replay-category-refs":
				return tg7CaseReplayCategoryRefs()
			}
			tg7Failf("unknown tg7 conversation memory case %q", name)
			return nil
		}, 2))
}
