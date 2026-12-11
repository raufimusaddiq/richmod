package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-new-expense", []string{"open-review-general-catalog"}, func(string) error { return tg7CaseNewExpenseGeneralCatalog() }, 1))
}
