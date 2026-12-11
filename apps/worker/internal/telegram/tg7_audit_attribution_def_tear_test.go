package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-audit-attribution", []string{"f05-distinct-duplicate", "f06-date-then-category", "f07-income-fallback-date", "transfer-date/own", "transfer-date/household"},
		func(name string) error {
			switch name {
			case "f05-distinct-duplicate":
				return tg7CaseDistinctDuplicate()
			case "f06-date-then-category":
				return tg7CaseDateThenCategory()
			case "f07-income-fallback-date":
				return tg7CaseIncomeFallbackDate()
			case "transfer-date/own":
				return tg7CaseTransferSurvivesDate(tg7TransferChoices["own"])
			case "transfer-date/household":
				return tg7CaseTransferSurvivesDate(tg7TransferChoices["household"])
			}
			tg7Failf("unknown tg7 audit case %q", name)
			return nil
		}, 2))
}
