package telegram

import (
	"time"
)

func newRecordState(text string) *agentState {
	state := &agentState{
		SourceEventID: "src",
		HouseholdID:   "hh",
		Now:           time.Date(2026, 9, 24, 12, 0, 0, 0, jakartaLocation()),
	}
	state.Update.Message.Text = text
	state.Update.Message.From.ID = 1
	state.Update.Message.Chat.ID = 1
	return state
}
