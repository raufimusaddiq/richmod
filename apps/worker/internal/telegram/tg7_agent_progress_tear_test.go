package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-agent-progress", []string{"progress", "progress-keeps-terminal", "progress-lookback", "dead-button", "dead-typed"},
		func(name string) error {
			switch name {
			case "progress":
				return tg7CaseProgress()
			case "progress-keeps-terminal":
				return tg7CaseProgressKeepsTerminal()
			case "progress-lookback":
				return tg7CaseProgressLookback()
			case "dead-button":
				return tg7CaseDeadButton()
			case "dead-typed":
				return tg7CaseDeadTyped()
			}
			tg7Failf("unknown tg7 progress case %q", name)
			return nil
		}, 2))
}
