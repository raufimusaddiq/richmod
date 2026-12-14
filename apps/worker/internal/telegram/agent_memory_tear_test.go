package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgAgentMemoryRead struct {
	Target string
	Turns  []PublicTurn
}

type tgAgentMemoryApp struct {
	mu             sync.Mutex
	ctx            context.Context
	f              agentIntegrationFixture
	p              *Processor
	otherHousehold string
	chatA          int64
	userB          int64
	sourceA        string
	sourceB        string
	aSaved         []string
	bSaved         []string
	cSaved         []string
	aTools         []string
	bTools         []string
	repeat         []string
	reads          []tgAgentMemoryRead
	step           int
}

func tgAgentMemoryOpen(_ tearhost.Ctx) (any, error) {
	app := &tgAgentMemoryApp{ctx: context.Background()}
	var setupErr error
	tg5Shim(func(t *testing.T) {
		app.f = newAgentIntegrationFixture(t, "agent-memory")
		app.chatA = app.f.chatID
		app.sourceA = app.f.sourceID
		if _, err := app.f.pool.Exec(app.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status)
			SELECT $1,'TELEGRAM_TEXT','mem-seed-'||$2::bigint::text||'-'||g,now(),convert_to('mem-seed-'||$2::bigint::text||'-'||g,'UTF8'),'PROCESSED' FROM generate_series(0,99) g`, app.f.householdID, app.chatA); err != nil {
			setupErr = err
			return
		}
		if _, err := app.f.pool.Exec(app.ctx, `INSERT INTO telegram_conversation_turn(household_id,telegram_user_id,telegram_chat_id,source_event_id,role,message_text,created_at)
			SELECT $1,$2,$2,s.id,CASE WHEN g%2=0 THEN 'USER' ELSE 'ASSISTANT' END,'seed-'||lpad(g::text,3,'0'),now()-make_interval(mins => 100-g)
			FROM generate_series(0,99) g JOIN source_event s ON s.external_id='mem-seed-'||$2::bigint::text||'-'||g AND s.household_id=$1`, app.f.householdID, app.chatA); err != nil {
			setupErr = err
			return
		}
		var userB string
		if err := app.f.pool.QueryRow(app.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("memory other %d", app.chatA)).Scan(&app.otherHousehold); err != nil {
			setupErr = err
			return
		}
		if err := app.f.pool.QueryRow(app.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Other','unused') RETURNING id`, fmt.Sprintf("memory-other-%d@example.test", app.chatA)).Scan(&userB); err != nil {
			setupErr = err
			return
		}
		app.userB = app.chatA + 11
		if err := app.f.pool.QueryRow(app.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED') RETURNING id`, app.otherHousehold, fmt.Sprintf("memory-b-%d", app.chatA), []byte("memory-b")).Scan(&app.sourceB); err != nil {
			setupErr = err
			return
		}
		var oldSource string
		if err := app.f.pool.QueryRow(app.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),convert_to($2,'UTF8'),'PROCESSED') RETURNING id`, app.f.householdID, fmt.Sprintf("mem-old-%d", app.chatA)).Scan(&oldSource); err != nil {
			setupErr = err
			return
		}
		if _, err := app.f.pool.Exec(app.ctx, `INSERT INTO telegram_conversation_turn(household_id,telegram_user_id,telegram_chat_id,source_event_id,role,message_text,created_at)
			VALUES($1,$2,$2,$3::uuid,'USER','lama-sekali',now()-interval '25 hours')`, app.f.householdID, app.chatA, oldSource); err != nil {
			setupErr = err
			return
		}
		if _, err := app.f.pool.Exec(app.ctx, `INSERT INTO telegram_conversation_turn(household_id,telegram_user_id,telegram_chat_id,source_event_id,role,tool_name,public_context_json,created_at)
			VALUES($1,$2,$2,$3::uuid,'TOOL','agent_transaction_refs','{"transaction_refs":["x"]}'::jsonb,now()-interval '1 minute')`, app.f.householdID, app.chatA, oldSource); err != nil {
			setupErr = err
		}
	})
	if setupErr != nil {
		return nil, setupErr
	}
	app.p = NewProcessor(app.f.pool, nil)
	return app, nil
}

func (a *tgAgentMemoryApp) close() { a.f.pool.Close() }

func (a *tgAgentMemoryApp) update(target string) telegramUpdate {
	var update telegramUpdate
	switch target {
	case "B":
		update.Message.Chat.ID = a.chatA
		update.Message.From.ID = a.userB
	case "C":
		update.Message.Chat.ID = a.chatA + 1
		update.Message.From.ID = a.chatA
	default:
		update.Message.Chat.ID = a.chatA
		update.Message.From.ID = a.chatA
	}
	a.mu.Lock()
	a.step++
	update.Message.MessageID = int64(a.step)
	a.mu.Unlock()
	return update
}

func (a *tgAgentMemoryApp) freshSource(household string) string {
	var id string
	_ = a.f.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),convert_to($2,'UTF8'),'PROCESSED') RETURNING id`, household, fmt.Sprintf("mem-save-%d-%d", household[0], a.step)).Scan(&id)
	return id
}

func (a *tgAgentMemoryApp) save(target, role, text string) {
	household := a.f.householdID
	known := &a.aSaved
	switch target {
	case "B":
		household = a.otherHousehold
		known = &a.bSaved
	case "C":
		known = &a.cSaved
	}
	update := a.update(target)
	a.mu.Lock()
	text = fmt.Sprintf("%s-%d", text, a.step)
	a.mu.Unlock()
	source := a.freshSource(household)
	a.mu.Lock()
	*known = append(*known, text)
	a.mu.Unlock()
	_ = a.p.persistTurn(a.ctx, household, source, update, role, text, "", nil)
}

func (a *tgAgentMemoryApp) saveTool(target string) {
	household := a.f.householdID
	known := &a.aTools
	if target == "B" {
		household = a.otherHousehold
		known = &a.bTools
	}
	update := a.update(target)
	source := a.freshSource(household)
	text := tgAgentToolText + "-" + target
	a.mu.Lock()
	*known = append(*known, text)
	a.mu.Unlock()
	_ = a.p.persistTurn(a.ctx, household, source, update, "TOOL", text, tgAgentToolName, tgAgentToolTurnContext())
}

func (a *tgAgentMemoryApp) repeatSave(role string) {
	update := a.update("A")
	a.mu.Lock()
	a.repeat = append(a.repeat, "ulang-satu", "ulang-dua")
	a.mu.Unlock()
	_ = a.p.persistTurn(a.ctx, a.f.householdID, a.sourceA, update, role, "ulang-satu", "", nil)
	_ = a.p.persistTurn(a.ctx, a.f.householdID, a.sourceA, update, role, "ulang-dua", "", nil)
}

func (a *tgAgentMemoryApp) read(target string) {
	household := a.f.householdID
	if target == "B" {
		household = a.otherHousehold
	}
	turns, _ := a.p.recentConversation(a.ctx, household, a.chatA, "")
	a.mu.Lock()
	a.reads = append(a.reads, tgAgentMemoryRead{Target: target, Turns: turns})
	a.mu.Unlock()
}

type tgAgentMemoryAction struct {
	Op     string `json:"op"`
	Target string `json:"target"`
	Role   string `json:"role"`
	Text   string `json:"text"`
}

func tgAgentMemoryChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("save", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("save")},
			tearhost.GenField{Name: "target", Gen: tearhost.GElement("A", "B", "C")},
			tearhost.GenField{Name: "role", Gen: tearhost.GElement("USER", "ASSISTANT", "TOOL")},
			tearhost.GenField{Name: "text", Gen: tearhost.GElement("alpha", "beta", "gamma", "delta", strings.Repeat("panjang-", 80))},
		), 6),
		tearhost.Generated("repeat", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("repeat")},
			tearhost.GenField{Name: "target", Gen: tearhost.GConst("A")},
			tearhost.GenField{Name: "role", Gen: tearhost.GElement("USER", "ASSISTANT")},
			tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
		), 2),
		tearhost.Generated("tool", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("tool")},
			tearhost.GenField{Name: "target", Gen: tearhost.GElement("A", "B")},
			tearhost.GenField{Name: "role", Gen: tearhost.GConst("TOOL")},
			tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
		), 3),
		tearhost.Generated("read", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("read")},
			tearhost.GenField{Name: "target", Gen: tearhost.GElement("A", "B")},
			tearhost.GenField{Name: "role", Gen: tearhost.GConst("")},
			tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
		), 4),
	}, nil
}

func tgAgentMemoryAct(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	var act tgAgentMemoryAction
	if err := json.Unmarshal(raw, &act); err != nil {
		return nil, err
	}
	app := w.App.(*tgAgentMemoryApp)
	switch act.Op {
	case "save":
		app.save(act.Target, act.Role, act.Target+":"+act.Text)
	case "repeat":
		app.repeatSave(act.Role)
	case "tool":
		app.saveTool(act.Target)
	case "read":
		app.read(act.Target)
	}
	return tearhost.Raw(fmt.Sprintf(`{"op":%q,"target":%q}`, act.Op, act.Target)), nil
}

func tgAgentMemoryRound(w *tearhost.World, actions []tearhost.Raw) ([]tearhost.Raw, error) {
	results := make([]tearhost.Raw, len(actions))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for index, raw := range actions {
		wg.Add(1)
		go func(index int, raw tearhost.Raw) {
			defer wg.Done()
			<-start
			result, _ := tgAgentMemoryAct(w, raw)
			results[index] = result
		}(index, raw)
	}
	close(start)
	wg.Wait()
	return results, nil
}

func tgAgentMemoryCheck(w *tearhost.World) error {
	app := w.App.(*tgAgentMemoryApp)
	app.mu.Lock()
	reads := append([]tgAgentMemoryRead(nil), app.reads...)
	aSaved := append([]string(nil), app.aSaved...)
	bSaved := append([]string(nil), app.bSaved...)
	repeat := append([]string(nil), app.repeat...)
	cSaved := append([]string(nil), app.cSaved...)
	aTools := append([]string(nil), app.aTools...)
	bTools := append([]string(nil), app.bTools...)
	app.mu.Unlock()

	knownA := map[string]bool{}
	for index := 0; index < 100; index++ {
		knownA[fmt.Sprintf("seed-%03d", index)] = true
	}
	for _, text := range aSaved {
		knownA[text] = true
	}
	for _, text := range aTools {
		knownA[text] = true
	}
	for _, text := range repeat {
		knownA[text] = true
	}
	bSaved = append(bSaved, bTools...)
	for _, read := range reads {
		if len(read.Turns) > 40 {
			return tearhost.Assert("memory-scan-bounded", fmt.Sprintf("read %s returned %d turns", read.Target, len(read.Turns)))
		}
		var sawSeed, sawOld, sawToolContext, hasTool bool
		for _, turn := range read.Turns {
			plain := strings.TrimSuffix(strings.TrimPrefix(turn.Text, "<"+untrustedUserTag+">"), "</"+untrustedUserTag+">")
			if turn.Role == "USER" && !strings.HasPrefix(turn.Text, "<"+untrustedUserTag+">") {
				return tearhost.Assert("memory-user-wrapped", "a user turn reached the model unwrapped: "+turn.Text)
			}
			if turn.Role == "TOOL" && strings.Contains(turn.Text, untrustedUserTag) {
				return tearhost.Assert("memory-tool-not-wrapped", "a tool turn was wrapped as user text")
			}
			if turn.Compacted {
				limit := olderUserChars
				if turn.Role == "ASSISTANT" {
					limit = olderAssistantChars
				}
				if len([]rune(plain)) > limit {
					return tearhost.Assert("memory-compacted-clipped", fmt.Sprintf("%s kept %d runes", turn.Role, len([]rune(plain))))
				}
			} else if len([]rune(plain)) > verbatimTurnChars {
				return tearhost.Assert("memory-verbatim-bounded", fmt.Sprintf("%s kept %d runes", turn.Role, len([]rune(plain))))
			}
			if plain == "lama-sekali" {
				sawOld = true
			}
			if plain == "seed-099" {
				sawSeed = true
			}
			if plain == "seed-000" {
				return tearhost.Assert("memory-window-newest", "the oldest seeded turn was loaded past the scan bound")
			}
			if turn.Tool == "agent_transaction_refs" {
				return tearhost.Assert("memory-bookkeeping-excluded", "an internal reference turn was loaded")
			}
			if turn.Role == "TOOL" {
				hasTool = true
				if len(turn.Context) > 0 {
					sawToolContext = true
					if turn.Context["keep_marker"] != tgAgentKeepMarker {
						return tearhost.Assert("memory-tool-context", "a tool turn lost the context fields it must keep")
					}
					encoded, _ := json.Marshal(turn.Context)
					if tgAgentExpiredRefToken.MatchString(string(encoded)) {
						return tearhost.Assert("memory-tool-refs-dropped", "an expired analytics ref survived into tool context: "+string(encoded))
					}
				}
			}
			if read.Target == "A" {
				if !knownA[plain] {
					return tearhost.Assert("memory-chat-isolated", "household A loaded a turn it never saved: "+plain)
				}
				for _, text := range bSaved {
					if plain == text {
						return tearhost.Assert("memory-household-isolated", "another household's turn leaked into the read: "+plain)
					}
				}
				for _, text := range cSaved {
					if plain == text {
						return tearhost.Assert("memory-chat-isolated", "another chat's turn leaked into the read: "+plain)
					}
				}
			}
		}
		if sawOld {
			return tearhost.Assert("memory-window-24h", "a turn older than the window was loaded")
		}
		if read.Target == "A" && !sawSeed {
			texts := make([]string, 0, len(read.Turns))
			for _, turn := range read.Turns {
				texts = append(texts, turn.Role+":"+strings.TrimSuffix(strings.TrimPrefix(turn.Text, "<"+untrustedUserTag+">"), "</"+untrustedUserTag+">"))
			}
			return tearhost.Assert("memory-window-newest", fmt.Sprintf("%d turns %v", len(read.Turns), texts))
		}
		if read.Target == "A" && hasTool && !sawToolContext {
			return tearhost.Assert("memory-tool-context", "tool context was dropped when it should survive")
		}
		if read.Target == "B" {
			for _, turn := range read.Turns {
				plain := strings.TrimSuffix(strings.TrimPrefix(turn.Text, "<"+untrustedUserTag+">"), "</"+untrustedUserTag+">")
				found := false
				for _, text := range bSaved {
					if plain == text {
						found = true
						break
					}
				}
				if !found {
					return tearhost.Assert("memory-household-read", "household B loaded a turn it never saved: "+plain)
				}
			}
		}
		if read.Target == "A" && len(aSaved) >= 2 {
			position := map[string]int{}
			for index, turn := range read.Turns {
				plain := strings.TrimSuffix(strings.TrimPrefix(turn.Text, "<"+untrustedUserTag+">"), "</"+untrustedUserTag+">")
				if _, exists := position[plain]; !exists {
					position[plain] = index
				}
			}
			first, second := aSaved[len(aSaved)-2], aSaved[len(aSaved)-1]
			if p1, ok1 := position[first]; ok1 {
				if p2, ok2 := position[second]; ok2 && p2 < p1 {
					return tearhost.Assert("memory-order-oldest-first", "a newer turn was returned before an older one")
				}
			}
		}
		if read.Target == "A" && len(aSaved) > 0 {
			last := aSaved[len(aSaved)-1]
			for _, turn := range read.Turns {
				plain := strings.TrimSuffix(strings.TrimPrefix(turn.Text, "<"+untrustedUserTag+">"), "</"+untrustedUserTag+">")
				if plain == last && turn.Compacted {
					return tearhost.Assert("memory-newest-verbatim", "the newest turn was compacted: "+last)
				}
			}
		}
	}
	return tgAgentMemoryDedupe(app)
}

func tgAgentMemoryDedupe(app *tgAgentMemoryApp) error {
	var dupes int
	if err := app.f.pool.QueryRow(app.ctx, `SELECT count(*) FROM (SELECT source_event_id,role FROM telegram_conversation_turn WHERE source_event_id=$1 AND role IN ('USER','ASSISTANT') GROUP BY 1,2 HAVING count(*)>1) d`, app.sourceA).Scan(&dupes); err != nil {
		return tearhost.Assert("memory-dedupe-read", err.Error())
	}
	if dupes != 0 {
		return tearhost.Assert("memory-dedupe", fmt.Sprintf("%d source/role pairs stored more than once", dupes))
	}
	var repeatText int
	if err := app.f.pool.QueryRow(app.ctx, `SELECT count(*) FROM telegram_conversation_turn WHERE source_event_id=$1 AND message_text='ulang-dua'`, app.sourceA).Scan(&repeatText); err != nil {
		return tearhost.Assert("memory-repeat-read", err.Error())
	}
	if repeatText != 0 {
		return tearhost.Assert("memory-repeat-once", "a retried turn overwrote the stored answer")
	}
	return nil
}

func tgAgentMemoryDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg-agent-memory", Description: "conversation memory: window, order, compaction, dedupe, chat and household isolation",
			MaxSteps: 12, Concurrency: 2, Hosts: []string{"app"},
		},
		Open:    tgAgentMemoryOpen,
		Close:   func(app any) error { app.(*tgAgentMemoryApp).close(); return nil },
		Choices: tgAgentMemoryChoices,
		Act:     tgAgentMemoryAct,
		Round:   tgAgentMemoryRound,
		Check:   tgAgentMemoryCheck,
	}
}

func init() {
	RegisterTear(tgAgentMemoryDef())
}
