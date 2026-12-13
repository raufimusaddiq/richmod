package telegram

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type tgDeliveryAct struct {
	Op    string `json:"op"`
	State string `json:"state"`
	Bot   string `json:"bot"`
}

type tgDeliveryApp struct {
	app    *tgRestApp
	review string
	txID   string
	card   int64
	mu     sync.Mutex
	sent   map[string]int64
}

const (
	tgDeliveryCardMessage int64 = 9001
	tgDeliveryCardText          = "Pilih kategori untuk transaksi ini."
)

func tgDeliveryOpen(tearhost.Ctx) (any, error) {
	app, err := tgRestNewApp("delivery")
	if err != nil {
		return nil, err
	}
	a := &tgDeliveryApp{app: app, card: tgDeliveryCardMessage, sent: map[string]int64{}}
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',25000,'IDR',now()) RETURNING id`, app.household).Scan(&a.txID))
	var item, recipient string
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, app.household, a.txID).Scan(&item))
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,telegram_chat_id,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY',$4,'OPEN') RETURNING id`, item, app.household, a.txID, app.chat).Scan(&a.review))
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivery_status,delivered_text) VALUES($1,$2,$3,'SENT',$4) RETURNING id`, a.review, app.chat, a.card, tgDeliveryCardText).Scan(&recipient))
	tgRestMust(app.exec(`INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,$3,$4,$5,$6)`, app.household, a.review, recipient, app.chat, a.card, tgDeliveryCardText))
	return a, nil
}

func tgDeliveryClose(any) error { return nil }

func tgDeliveryChoices(*tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("send", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("send")},
			tearhost.GenField{Name: "state", Gen: tearhost.GElement("open", "open", "open", "closed", "unauth")},
			tearhost.GenField{Name: "bot", Gen: tearhost.GElement("ok", "ok", "ok", "servererror", "ratelimit")},
		), 5),
		tearhost.Generated("edit", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("edit")},
			tearhost.GenField{Name: "state", Gen: tearhost.GElement("card", "card", "card", "plain", "closed")},
			tearhost.GenField{Name: "bot", Gen: tearhost.GElement("ok", "ok", "notmodified", "finished", "forbidden", "servererror", "ratelimit")},
		), 5),
	}, nil
}

func tgDeliveryBot(kind string) *tgRestBot {
	bot := tgRestNewBot()
	bot.setSend(200, "")
	bot.setEdit(200, "")
	switch kind {
	case "servererror":
		bot.setSend(500, "internal error")
		bot.setEdit(500, "internal error")
	case "ratelimit":
		bot.setSend(429, "Too Many Requests: retry after 3")
		bot.setEdit(429, "Too Many Requests: retry after 3")
	case "notmodified":
		bot.setEdit(400, "Bad Request: message is not modified")
	case "finished":
		bot.setEdit(400, "Bad Request: message to edit not found")
	case "forbidden":
		bot.setEdit(403, "Forbidden: bot was blocked by the user")
	}
	return bot
}

func (a *tgDeliveryApp) newSendJob(text string) tgRestQueued {
	app := a.app
	var id string
	payload := map[string]any{"chat_id": app.chat, "text": text, "review_request_id": a.review}
	raw, err := json.Marshal(payload)
	tgRestMust(err)
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO job(type,payload_json,status) VALUES('SEND_TELEGRAM_MESSAGE',$1::jsonb,'RUNNING') RETURNING id::text`, string(raw)).Scan(&id))
	return tgRestQueued{JobID: id, Payload: SendPayload{ChatID: app.chat, Text: text, ReviewRequestID: a.review}}
}

func (a *tgDeliveryApp) deliveries(jobID string) int {
	return a.app.num(`SELECT count(*) FROM telegram_outbound_delivery WHERE job_id=$1`, jobID)
}

func (a *tgDeliveryApp) recipient() (status string, messageID int64, text string) {
	_ = a.app.pool.QueryRow(a.app.ctx, `SELECT delivery_status,COALESCE(telegram_message_id,0),COALESCE(delivered_text,'') FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, a.review, a.app.chat).Scan(&status, &messageID, &text)
	return status, messageID, text
}

func (a *tgDeliveryApp) runSend(act tgDeliveryAct) {
	app := a.app
	bot := tgDeliveryBot(act.Bot)
	defer bot.close()
	a.reset()
	job := a.newSendJob("Kartu baru untuk transaksi ini.")
	switch act.State {
	case "closed":
		tgRestMust(app.exec(`UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, a.review))
	case "unauth":
		tgRestMust(app.exec(`UPDATE telegram_identity SET active=false WHERE telegram_user_id=$1`, app.chat))
	}
	err := app.p.DeliverSend(app.ctx, bot.bot, job.JobID, app.household, job.Payload)
	status, messageID, _ := a.recipient()
	calls := bot.count("sendMessage")
	switch act.State {
	case "closed":
		tgRestRequire("delivery-closed-skipped", err == nil && calls == 0, "a closed card send err=%v calls=%d", err, calls)
		tgRestRequire("delivery-closed-status", status == "SKIPPED", "a closed card send left the recipient %q", status)
		tgRestRequire("delivery-closed-no-record", a.deliveries(job.JobID) == 0, "a closed card send was recorded")
		return
	case "unauth":
		tgRestRequire("delivery-unauthorized-skipped", err == nil && calls == 0, "an unauthorized send err=%v calls=%d", err, calls)
		tgRestRequire("delivery-unauthorized-status", status == "SKIPPED", "an unauthorized send left the recipient %q", status)
		return
	}
	switch act.Bot {
	case "servererror", "ratelimit":
		tgRestRequire("delivery-failed-propagates", err != nil, "a %s send returned no error", act.Bot)
		tgRestRequire("delivery-failed-no-record", a.deliveries(job.JobID) == 0, "a failed send was recorded")
		return
	}
	tgRestRequire("delivery-send-answered", err == nil && calls == 1, "a send err=%v calls=%d", err, calls)
	tgRestRequire("delivery-recorded-once", a.deliveries(job.JobID) == 1, "a send recorded %d deliveries", a.deliveries(job.JobID))
	tgRestRequire("delivery-bound", status == "SENT" && messageID != 0, "a send left the recipient %q / %d", status, messageID)
	redelivered := app.p.DeliverSend(app.ctx, bot.bot, job.JobID, app.household, job.Payload)
	tgRestRequire("delivery-redeliver-quiet", redelivered == nil && bot.count("sendMessage") == 1, "a redelivery called Telegram again: %d", bot.count("sendMessage"))
	status, again, _ := a.recipient()
	tgRestRequire("delivery-redeliver-same-message", status == "SENT" && again == messageID, "a redelivery rebound the card to %d, want %d", again, messageID)
}

func (a *tgDeliveryApp) newEditJob(message int64, text string, review string) string {
	app := a.app
	var id string
	payload := map[string]any{"chat_id": app.chat, "message_id": message, "text": text}
	if review != "" {
		payload["review_request_id"] = review
	}
	raw, err := json.Marshal(payload)
	tgRestMust(err)
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO job(type,payload_json,status) VALUES('EDIT_TELEGRAM_MESSAGE',$1::jsonb,'RUNNING') RETURNING id::text`, string(raw)).Scan(&id))
	return id
}

func (a *tgDeliveryApp) reset() {
	app := a.app
	tgRestMust(app.exec(`UPDATE review_request SET status='OPEN',resolved_at=NULL,expires_at=now()+interval '7 days' WHERE id=$1`, a.review))
	tgRestMust(app.exec(`UPDATE review_request_recipient SET delivery_status='PENDING',telegram_message_id=NULL,delivered_text=NULL WHERE review_request_id=$1 AND telegram_chat_id=$2`, a.review, app.chat))
	tgRestMust(app.exec(`UPDATE telegram_identity SET active=true WHERE telegram_user_id=$1`, app.chat))
}

func (a *tgDeliveryApp) runEdit(act tgDeliveryAct) {
	app := a.app
	bot := tgDeliveryBot(act.Bot)
	defer bot.close()
	a.reset()
	message := a.app.nextMessage()
	review := a.review
	text := "Kategori sudah dipilih."
	if act.State == "plain" {
		review = ""
	} else {
		recipient := app.str(`SELECT id::text FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2`, a.review, app.chat)
		tgRestMust(app.exec(`INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, app.household, a.review, recipient, app.chat, message, tgDeliveryCardText))
	}
	if act.State == "closed" {
		tgRestMust(app.exec(`UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1`, a.review))
	}
	jobID := a.newEditJob(message, text, review)
	payload := EditPayload{ChatID: app.chat, MessageID: message, Text: text, ReviewRequestID: review}
	err := app.p.DeliverEdit(app.ctx, bot.bot, jobID, app.household, payload)
	edits := bot.count("editMessageText")
	sends := bot.count("sendMessage")
	switch {
	case act.State == "closed":
		tgRestRequire("delivery-edit-closed-skipped", err == nil && edits == 0, "a closed card edit err=%v calls=%d", err, edits)
	case act.Bot == "ok":
		tgRestRequire("delivery-edit-answered", err == nil && edits == 1, "an edit err=%v calls=%d", err, edits)
		if act.State == "card" {
			tgRestRequire("delivery-edit-text-recorded", app.str(`SELECT COALESCE(delivered_text,'') FROM review_request_message WHERE telegram_chat_id=$1 AND telegram_message_id=$2`, app.chat, message) == text, "an edit did not record the new text")
		}
	case act.Bot == "notmodified":
		tgRestRequire("delivery-edit-notmodified-quiet", err == nil && edits == 1, "a not-modified edit err=%v calls=%d", err, edits)
	case act.Bot == "forbidden":
		tgRestRequire("delivery-edit-unreachable-quiet", err == nil && edits == 1 && sends == 0, "an unreachable edit err=%v edits=%d sends=%d", err, edits, sends)
	case act.Bot == "finished":
		if act.State == "plain" {
			tgRestRequire("delivery-edit-finished-quiet", err == nil && sends == 0, "a finished plain edit err=%v sends=%d", err, sends)
		} else {
			tgRestRequire("delivery-edit-resends", err == nil && sends == 1, "a rejected card edit err=%v sends=%d", err, sends)
		}
	case act.Bot == "servererror", act.Bot == "ratelimit":
		tgRestRequire("delivery-edit-retries", err != nil && sends == 0, "a %s edit err=%v sends=%d", act.Bot, err, sends)
	}
}

func tgDeliveryDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-delivery",
			Description: "card delivery: a send is recorded once and never repeated, closed and unauthorized recipients are skipped, and edits only retry the failures Telegram can retry",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open:    tgDeliveryOpen,
		Close:   tgDeliveryClose,
		Choices: tgDeliveryChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tgDeliveryAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			app := w.App.(*tgDeliveryApp)
			switch act.Op {
			case "send":
				app.runSend(act)
			case "edit":
				app.runEdit(act)
			}
			return tearhost.Raw(`{"ok":true}`), nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*tgDeliveryApp)
			if dup := a.app.num(`SELECT count(*) FROM (SELECT job_id FROM telegram_outbound_delivery WHERE household_id=$1 GROUP BY job_id HAVING count(*)>1) x`, a.app.household); dup != 0 {
				return tearhost.Assert("delivery-one-row-per-job", fmt.Sprintf("%d jobs were recorded twice", dup))
			}
			return nil
		},
	}
}

func init() { RegisterTear(tgDeliveryDef()) }
