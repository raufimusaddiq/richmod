package telegram

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func tg7TurnCount(f *terminalFixture, where string, args ...any) int {
	var count int
	query := `SELECT count(*) FROM telegram_conversation_turn WHERE household_id=$1 AND ` + where
	if err := f.pool.QueryRow(f.ctx, query, append([]any{f.householdID}, args...)...).Scan(&count); err != nil {
		f.t.Fatal(err)
	}
	return count
}

func tg7UpdateFor(f *terminalFixture, messageID int64) telegramUpdate {
	var u telegramUpdate
	u.Message.MessageID, u.Message.Chat.ID, u.Message.From.ID = messageID, f.chatID, f.chatID
	return u
}

func tg7CaseRetriedTurn() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		event := f.event(61)
		update := tg7UpdateFor(f, 61)
		save := func(role, text, tool string) {
			tg7Chk(processor.persistTurn(f.ctx, f.householdID, event, update, role, text, tool, map[string]any{"k": "v"}))
		}
		for attempt := 0; attempt < 2; attempt++ {
			save("USER", "makan di luar lumayan gede juga?", "")
			save("TOOL", "", "get_cycle_changes")
			save("ASSISTANT", "Makan di Luar Rp413.392.", "")
		}
		tg7Require(tg7TurnCount(f, `source_event_id=$2::uuid AND role='USER'`, event) == 1, "a retried message must be saved once")
		tg7Require(tg7TurnCount(f, `source_event_id=$2::uuid AND role='ASSISTANT'`, event) == 1, "a retried answer must be saved once")
		tg7Require(tg7TurnCount(f, `source_event_id=$2::uuid AND role='TOOL'`, event) == 2, "each tool call is its own row")
		for i := 0; i < 2; i++ {
			tg7Chk(processor.persistTurn(f.ctx, f.householdID, "", update, "USER", "tanpa sumber", "", nil))
		}
		tg7Require(tg7TurnCount(f, `source_event_id IS NULL AND role='USER'`) == 2, "rows without a source event are always inserted")
	})
}

func tg7CaseRecentWindow() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		insert := func(event, role, text, tool string, minutesAgo int, context string) {
			_, err := f.pool.Exec(f.ctx, `INSERT INTO telegram_conversation_turn(household_id,telegram_user_id,telegram_chat_id,source_event_id,role,message_text,tool_name,public_context_json,created_at)
				VALUES($1,$2,$2,$3::uuid,$4,NULLIF($5,''),NULLIF($6,''),$7::jsonb,now()-make_interval(mins => $8))`,
				f.householdID, f.chatID, event, role, text, tool, context, minutesAgo)
			tg7Chk(err)
		}
		tooOld, earlier, midA, midB, latest := f.event(71), f.event(72), f.event(74), f.event(75), f.event(73)
		insert(tooOld, "USER", "terlalu lama", "", 30*60, `{}`)
		insert(earlier, "USER", "tadi pagi "+strings.Repeat("a", 400), "", 10*60, `{}`)
		insert(earlier, "ASSISTANT", "jawaban pagi "+strings.Repeat("b", 600), "", 10*60-1, `{}`)
		insert(midA, "USER", "pertanyaan tengah satu "+strings.Repeat("c", 400), "", 40, `{}`)
		insert(midA, "ASSISTANT", "jawaban tengah satu", "", 39, `{}`)
		insert(midB, "USER", "pertanyaan tengah dua", "", 20, `{}`)
		insert(midB, "ASSISTANT", "jawaban tengah dua", "", 19, `{}`)
		insert(latest, "USER", "kenapa siklus ini 6juta?", "", 6, `{}`)
		insert(latest, "TOOL", "", "get_cycle_changes", 5, `{"rows":"data penting untuk follow-up"}`)
		insert(latest, "ASSISTANT", "Pengeluaran Rp6.312.512.", "", 4, `{}`)

		got, err := processor.recentConversation(f.ctx, f.householdID, f.chatID, "")
		tg7Chk(err)
		var texts []string
		for _, turn := range got {
			texts = append(texts, turn.Role+":"+turn.Text)
			if strings.Contains(turn.Text, "terlalu lama") {
				tg7Failf("a turn older than the window must not be loaded: %+v", turn)
			}
		}
		tg7Require(len(got) == 9, "expected the 9 turns inside the window, got %d: %v", len(got), texts)
		if !strings.HasPrefix(got[0].Text, untrustedUser("tadi pagi")[:len(untrustedUserTag)+2+len("tadi pagi")]) || got[len(got)-1].Text != "Pengeluaran Rp6.312.512." {
			tg7Failf("turns must be oldest first, got %v", texts)
		}
		cut := verbatimStart(got)
		for i, turn := range got {
			if i < cut {
				limit := olderUserChars
				if turn.Role == "ASSISTANT" {
					limit = olderAssistantChars
				}
				plain := strings.TrimSuffix(strings.TrimPrefix(turn.Text, "<"+untrustedUserTag+">"), "</"+untrustedUserTag+">")
				if !turn.Compacted || len([]rune(plain)) > limit {
					tg7Failf("older turn %d must be compacted and clipped: %+v", i, turn)
				}
			} else if turn.Compacted {
				tg7Failf("turn %d is among the newest and must stay whole: %+v", i, turn)
			}
		}
		var toolContext any
		for _, turn := range got {
			if turn.Role == "TOOL" {
				toolContext = turn.Context["rows"]
			}
		}
		tg7Require(toolContext == "data penting untuk follow-up", "the newest exchange must keep its tool result, got %v", toolContext)
	})
}

func tg7CaseRecentBounded() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		event := f.event(81)
		for i := 0; i < conversationScanRows*3; i++ {
			role := "USER"
			if i%2 == 1 {
				role = "ASSISTANT"
			}
			_, err := f.pool.Exec(f.ctx, `INSERT INTO telegram_conversation_turn(household_id,telegram_user_id,telegram_chat_id,source_event_id,role,message_text,created_at)
				VALUES($1,$2,$2,$3::uuid,$4,$5,now()-make_interval(secs => $6::double precision))`, f.householdID, f.chatID, event, role, fmt.Sprintf("turn %03d", i), float64((conversationScanRows*3-i)*30))
			tg7Chk(err)
		}
		got, err := processor.recentConversation(f.ctx, f.householdID, f.chatID, "")
		tg7Chk(err)
		tg7Require(len(got) != 0 && len(got) <= conversationScanRows, "a long chat must load at most %d rows, got %d", conversationScanRows, len(got))
		tg7Require(got[len(got)-1].Text == fmt.Sprintf("turn %03d", conversationScanRows*3-1), "the newest turn must be present and last, got %q", got[len(got)-1].Text)
	})
}

func tg7CaseConcurrentSaves() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		event := f.event(91)
		update := tg7UpdateFor(f, 91)
		var wg sync.WaitGroup
		errs := make(chan error, 32)
		for i := 0; i < 16; i++ {
			for _, role := range []string{"USER", "ASSISTANT"} {
				wg.Add(1)
				go func(role string) {
					defer wg.Done()
					errs <- processor.persistTurn(f.ctx, f.householdID, event, update, role, "teks "+role, "", nil)
				}(role)
			}
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			tg7Chk(err)
		}
		for _, role := range []string{"USER", "ASSISTANT"} {
			tg7Require(tg7TurnCount(f, `source_event_id=$2::uuid AND role=$3`, event, role) == 1, "concurrent saves must leave one %s row", role)
		}
	})
}

func tg7CaseReplayCategoryRefs() error {
	return tg7Do(func(t *testing.T) {
		f := tg7Term(t)
		processor := NewProcessor(f.pool, nil)
		event := f.event(95)
		update := tg7UpdateFor(f, 95)
		context := map[string]any{"categories": []any{map[string]any{"ref": "category.5", "name": "Makan di Luar", "amount": "413392"}}, "transactions": []any{map[string]any{"ref": "tx_2"}}}
		tg7Chk(processor.persistTurn(f.ctx, f.householdID, event, update, "TOOL", "", "get_cycle_changes", context))
		got, err := processor.recentConversation(f.ctx, f.householdID, f.chatID, "")
		tg7Chk(err)
		var encoded string
		for _, turn := range got {
			if turn.Role == "TOOL" {
				encoded = fmt.Sprint(turn.Context)
			}
		}
		tg7Require(encoded != "", "the tool turn must be replayed")
		tg7Require(!strings.Contains(encoded, "category.5"), "an expired analytics ref must not be replayed: %s", encoded)
		tg7Require(strings.Contains(encoded, "Makan di Luar") && strings.Contains(encoded, "413392") && strings.Contains(encoded, "tx_2"), "names, figures, and tx refs must survive: %s", encoded)
	})
}
