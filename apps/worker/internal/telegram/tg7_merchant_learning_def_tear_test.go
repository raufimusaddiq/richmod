package telegram

func init() {
	cases := map[string]struct {
		history string
		asks    bool
	}{
		"no-history":     {"", true},
		"auto-other":     {"auto", true},
		"auto-corrected": {"corrected", false},
		"manual-other":   {"manual", false},
	}
	names := []string{"no-history", "auto-other", "auto-corrected", "manual-other"}
	RegisterTear(tg7ExactDef("tg7-merchant-learning", names, func(name string) error {
		c, ok := cases[name]
		if !ok {
			tg7Failf("unknown tg7 merchant learning case %q", name)
		}
		return tg7CaseMerchantLearningHistory(c.history, c.asks)
	}, 2))
}
