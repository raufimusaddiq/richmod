package telegram

func init() {
	cases := []string{"single-fresh", "two-recent", "window/one-older", "window/fresh-wins", "window/two-old", "window/expired", "window/bounded", "scoped", "tool-readonly", "sending-user", "broken"}
	RegisterTear(tg7ExactDef("tg7-evidence-recent", cases, tg7CaseRecent, 3))
}
