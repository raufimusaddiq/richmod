package telegram

func init() {
	RegisterTear(tg7ExactDef("tg7-sql-guard", []string{"one-command-per-sql-string"}, func(string) error { return tg7SQLGuard() }, 1))
}
