package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-review-item-contract", []string{"create-contract-once", "decision-trigger-new-rows"},
		func(name string) error {
			switch name {
			case "create-contract-once":
				return tg7CaseCreateContractOnce()
			case "decision-trigger-new-rows":
				return tg7CaseDecisionTrigger()
			}
			tg7Failf("unknown tg7 review item case %q", name)
			return nil
		}, 2))
}
