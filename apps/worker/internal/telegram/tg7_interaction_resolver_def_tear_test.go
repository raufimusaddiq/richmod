package telegram

func init() {
	cases := []string{"reply-to-card", "reply-to-follow-up", "reply-to-own-answer", "reply-chain-stops-at-merchant-learning", "reply-chain-closed-card", "reply-chain-nothing", "plain-single", "plain-two-cards", "amount-answer-or-new", "amount-new-note", "exact-button-label", "repeated-input", "replay-salary-label", "replay-plain-yes", "tap-and-card-delivery", "review-resolved-on-web"}
	RegisterTear(tg7ExactDef("tg7-interaction-resolver", cases, tg7CaseResolver, 4))
}
