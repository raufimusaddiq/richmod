package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-duplicate-transfer", []string{"transfer-chooser", "duplicate-chooser"},
		func(name string) error {
			switch name {
			case "transfer-chooser":
				return tg7CaseTransferChooser()
			case "duplicate-chooser":
				return tg7CaseDuplicateChooser()
			}
			tg7Failf("unknown tg7 duplicate/transfer case %q", name)
			return nil
		}, 2))
}
