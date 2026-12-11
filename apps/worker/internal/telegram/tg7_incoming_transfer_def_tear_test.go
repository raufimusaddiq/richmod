package telegram

func init() {
	cases := map[string]struct{ wantType, wantStatus string }{
		"review:income":     {"INCOME", "CONFIRMED"},
		"review:own":        {"TRANSFER", "CONFIRMED"},
		"review:household":  {"TRANSFER", "CONFIRMED"},
		"review:ignore":     {"INCOME", "VOIDED"},
		"review:expense":    {"INCOME", "NEEDS_REVIEW"},
		"review:investment": {"INCOME", "NEEDS_REVIEW"},
	}
	names := []string{"review:income", "review:own", "review:household", "review:ignore", "review:expense", "review:investment"}
	RegisterTear(tg7ExactDef("tg7-incoming-transfer", names, func(name string) error {
		c, ok := cases[name]
		if !ok {
			tg7Failf("unknown tg7 incoming case %q", name)
		}
		return tg7CaseIncoming(name, c.wantType, c.wantStatus)
	}, 2))
}
