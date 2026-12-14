package telegram

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgRouteAct struct {
	Op     string `json:"op"`
	Kind   string `json:"kind"`
	Sender string `json:"sender"`
	Replay bool   `json:"replay"`
}

type tgRouteSeen struct {
	Source  string
	Chat    int64
	Message int64
	Replies int
}

type tgRouteApp struct {
	app  *tgRestApp
	mu   sync.Mutex
	seen []tgRouteSeen
	last string
}

const tgRouteStaleCopy = staleActionMessage
const tgRouteEmptyCopy = "Pesan kosong diabaikan."

func tgRouteOpen(tearhost.Ctx) (any, error) {
	app, err := tgRestNewApp("route")
	if err != nil {
		return nil, err
	}
	app.addMember()
	return &tgRouteApp{app: app}, nil
}

func (r *tgRouteApp) sender(kind string) (int64, bool) {
	switch kind {
	case "stranger":
		return r.app.stamp + 2, false
	case "member":
		return r.app.stamp + 1, true
	}
	return r.app.chat, true
}

func (r *tgRouteApp) record(source string, chat, message int64) {
	r.mu.Lock()
	r.seen = append(r.seen, tgRouteSeen{Source: source, Chat: chat, Message: message, Replies: len(r.app.replyTexts(chat, message))})
	r.last = source
	r.mu.Unlock()
}

func tgRouteChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	r := w.App.(*tgRouteApp)
	choices := []tearhost.Choice{
		tearhost.Generated("text", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("general", "general", "help", "start", "help-at", "empty", "spaces")},
			tearhost.GenField{Name: "sender", Gen: tearhost.GElement("owner", "owner", "member", "stranger")},
			tearhost.GenField{Name: "replay", Gen: tearhost.GBool()},
		), 6),
		tearhost.Generated("tap", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("unknown", "unknown", "ignore")},
			tearhost.GenField{Name: "sender", Gen: tearhost.GElement("owner", "owner", "member")},
			tearhost.GenField{Name: "replay", Gen: tearhost.GBool()},
		), 3),
	}
	r.mu.Lock()
	last := r.last
	r.mu.Unlock()
	if last != "" {
		choices = append(choices, tearhost.Generated("replay", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("replay")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GConst("last")},
			tearhost.GenField{Name: "sender", Gen: tearhost.GConst("owner")},
			tearhost.GenField{Name: "replay", Gen: tearhost.GConst(false)},
		), 2))
	}
	return choices, nil
}

func tgRouteText(kind string) string {
	switch kind {
	case "general":
		return "makan siang 25rb"
	case "help":
		return "/help"
	case "start":
		return "/start"
	case "help-at":
		return "/help@RichmodBot"
	case "empty":
		return ""
	case "spaces":
		return "   \n  "
	}
	return ""
}

func (r *tgRouteApp) runText(act tgRouteAct) {
	app := r.app
	chat, authorized := r.sender(act.Sender)
	message := app.nextMessage()
	update := tgRestText(chat, message, 0, tgRouteText(act.Kind))
	source := app.seedSource(chat, message, "TELEGRAM_TEXT", update, "")
	before := app.model.count(source)
	tgRestMust(app.p.Process(app.ctx, source))
	r.record(source, chat, message)
	status := app.sourceStatus(source)
	tgRestRequire("routing-update-final", isFinalSourceStatus(status), "text %q from %s ended %q", act.Kind, act.Sender, status)
	replies := app.replyTexts(chat, message)
	modelCalls := app.model.count(source) - before
	switch {
	case !authorized:
		tgRestRequire("routing-stranger-ignored", status == "IGNORED", "%s ended %q", act.Sender, status)
		tgRestRequire("routing-stranger-no-reply", len(replies) == 0, "%s got %d replies, first %q", act.Sender, len(replies), firstReply(replies))
		tgRestRequire("routing-stranger-no-model", modelCalls == 0, "%s reached the model %d times", act.Sender, modelCalls)
	case act.Kind == "help" || act.Kind == "start" || act.Kind == "help-at":
		tgRestRequire("routing-help-processed", status == "PROCESSED", "help ended %q", status)
		tgRestRequire("routing-help-answered", len(replies) == 1 && replies[0] == clean(helpMessage, 4000), "help replied %q", firstReply(replies))
		tgRestRequire("routing-help-no-model", modelCalls == 0, "help reached the model %d times", modelCalls)
	case act.Kind == "empty" || act.Kind == "spaces":
		tgRestRequire("routing-empty-ignored", status == "IGNORED", "empty text ended %q", status)
		tgRestRequire("routing-empty-answered", len(replies) == 1 && replies[0] == tgRouteEmptyCopy, "empty text replied %q", firstReply(replies))
		tgRestRequire("routing-empty-no-model", modelCalls == 0, "empty text reached the model %d times", modelCalls)
	default:
		tgRestRequire("routing-agent-processed", status == "PROCESSED", "text ended %q", status)
		tgRestRequire("routing-agent-model-called", modelCalls == 1, "text reached the model %d times", modelCalls)
		tgRestRequire("routing-agent-answered", len(replies) == 1, "text got %d replies, first %q", len(replies), firstReply(replies))
	}
	if act.Replay {
		beforeReplay := app.model.count(source)
		tgRestMust(app.p.Process(app.ctx, source))
		tgRestRequire("routing-replay-no-reply", len(app.replyTexts(chat, message)) == len(replies), "a replay changed the reply count to %d", len(app.replyTexts(chat, message)))
		tgRestRequire("routing-replay-no-model", app.model.count(source) == beforeReplay, "a replay reached the model again")
	}
}

func (r *tgRouteApp) runTap(act tgRouteAct) {
	app := r.app
	chat, _ := r.sender(act.Sender)
	message := app.nextMessage()
	data := fmt.Sprintf("review:stale:%d", message)
	if act.Kind == "ignore" {
		data = callbackIgnore
	}
	source := app.seedSource(chat, message, "TELEGRAM_CALLBACK", tgRestTap(chat, message, data, "Kartu lama"), "")
	tgRestMust(app.p.Process(app.ctx, source))
	r.record(source, chat, message)
	status := app.sourceStatus(source)
	tgRestRequire("routing-stale-final", status == "IGNORED", "a stale tap ended %q", status)
	replies := app.replyTexts(chat, message)
	tgRestRequire("routing-stale-answered", len(replies) == 1 && replies[0] == tgRouteStaleCopy, "a stale tap replied %q", firstReply(replies))
	tgRestRequire("routing-stale-audited-once", app.num(`SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='STALE_REVIEW_ACTION' AND entity_id=$2`, app.household, source) == 1, "a stale tap was not audited once")
	want := app.str(`SELECT user_id::text FROM telegram_identity WHERE telegram_user_id=$1 AND household_id=$2`, chat, app.household)
	got := app.str(`SELECT COALESCE(actor_id::text,'') FROM audit_log WHERE household_id=$1 AND action='STALE_REVIEW_ACTION' AND entity_id=$2`, app.household, source)
	tgRestRequire("routing-stale-attributed", got != "" && got == want, "a stale tap was attributed to %q, want %q", got, want)
	if act.Replay {
		tgRestMust(app.p.Process(app.ctx, source))
		tgRestRequire("routing-stale-replay-inert", len(app.replyTexts(chat, message)) == 1, "a replayed stale tap replied again")
	}
}

func (r *tgRouteApp) runReplay() {
	app := r.app
	r.mu.Lock()
	last := r.last
	r.mu.Unlock()
	if last == "" {
		return
	}
	var message int64
	var chat int64
	tgRestMust(app.pool.QueryRow(app.ctx, `SELECT COALESCE(telegram_message_id,0),COALESCE(telegram_chat_id,0) FROM source_event WHERE id=$1`, last).Scan(&message, &chat))
	before := len(app.replyTexts(chat, message))
	modelBefore := app.model.count(last)
	tgRestMust(app.p.Process(app.ctx, last))
	tgRestRequire("routing-replay-inert", len(app.replyTexts(chat, message)) == before, "a replay replied again")
	tgRestRequire("routing-replay-model-inert", app.model.count(last) == modelBefore, "a replay reached the model again")
}

func firstReply(replies []string) string {
	if len(replies) == 0 {
		return ""
	}
	return replies[0]
}

func isFinalSourceStatus(status string) bool {
	return status == "PROCESSED" || status == "IGNORED" || status == "NEEDS_REVIEW"
}

func tgRouteDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-bot-routing",
			Description: "update routing: authorized members only, help/empty answered without a model, every update final, one reply per update, stale taps audited once",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open:    tgRouteOpen,
		Choices: tgRouteChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgRouteAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tgRouteApp)
			switch act.Op {
			case "text":
				app.runText(act)
			case "tap":
				app.runTap(act)
			case "replay":
				app.runReplay()
			}
			return tearhost.Raw(`{"ok":true}`), nil
		},
		Check: func(w *tearhost.World) error {
			app := w.App.(*tgRouteApp)
			app.mu.Lock()
			seen := append([]tgRouteSeen(nil), app.seen...)
			app.mu.Unlock()
			for _, rec := range seen {
				status := app.app.sourceStatus(rec.Source)
				if !isFinalSourceStatus(status) {
					return tearhost.Assert("routing-update-final", fmt.Sprintf("source %s is %q", rec.Source, status))
				}
				if rec.Replies > 1 {
					return tearhost.Assert("routing-one-reply", fmt.Sprintf("message %d got %d replies", rec.Message, rec.Replies))
				}
			}
			return nil
		},
	}
}

func init() { RegisterTear(tgRouteDef()) }
