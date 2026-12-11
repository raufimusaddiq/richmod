package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-bank-callback", []string{"category-keeps-proposal-date"}, func(string) error { return tg7CaseBankCategoryKeepsProposalDate() }, 1))
}
