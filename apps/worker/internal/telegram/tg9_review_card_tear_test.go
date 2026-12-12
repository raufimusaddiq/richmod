package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var tg9LiveSeq atomic.Int64
var tg9CardSeq atomic.Int64

func tg9Must(err error) {
	if err != nil {
		panic(err)
	}
}

func tg9Pool() *pgxpool.Pool {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		panic(fmt.Errorf("TEST_DATABASE_URL is not configured"))
	}
	cfg, err := pgxpool.ParseConfig(url)
	tg9Must(err)
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	tg9Must(err)
	return pool
}

type tg9App struct {
	pool      *pgxpool.Pool
	ctx       context.Context
	household string
	user      string
	chat      int64
	other     int64
	stamp     int64
	sources   int
}

var tg9PoolInst *pgxpool.Pool

func tg9Open(_ tearhost.Ctx) (any, error) {
	if tg9PoolInst == nil {
		tg9PoolInst = tg9Pool()
	}
	ctx := context.Background()
	stamp := testsupport.UniqueStamp()
	a := &tg9App{pool: tg9PoolInst, ctx: ctx, chat: stamp, other: stamp + 1, stamp: stamp}
	var household, user string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("tg9 %d", stamp)).Scan(&household))
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Pemilik','unused') RETURNING id`, fmt.Sprintf("tg9-%d@example.test", stamp)).Scan(&user))
	_, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, household, user)
	tg9Must(err)
	_, err = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.chat, household, user)
	tg9Must(err)
	a.household, a.user = household, user
	return a, nil
}

func tg9Tx(a *tg9App, status string) string {
	a.sources++
	var txID, src string
	tg9Must(a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE',$2,42000,now()) RETURNING id`, a.household, status).Scan(&txID))
	tg9Must(a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, a.household, fmt.Sprintf("tg9-%d-%d", a.stamp, a.sources), []byte(fmt.Sprint(a.stamp, a.sources))).Scan(&src))
	_, err := a.pool.Exec(a.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, txID, src)
	tg9Must(err)
	return txID
}

func tg9Tracked(a *tg9App) (reqs, recips, items []string) {
	rows, err := a.pool.Query(a.ctx, `SELECT rr.review_request_id::text,rr.id::text,r.review_item_id::text FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.household_id=$1 AND rr.telegram_chat_id=$2 ORDER BY r.created_at,r.id`, a.household, a.chat)
	tg9Must(err)
	defer rows.Close()
	for rows.Next() {
		var rq, rc, it string
		tg9Must(rows.Scan(&rq, &rc, &it))
		reqs, recips, items = append(reqs, rq), append(recips, rc), append(items, it)
	}
	tg9Must(rows.Err())
	return reqs, recips, items
}

func tg9Admit(a *tg9App) {
	txID := tg9Tx(a, "NEEDS_REVIEW")
	tx, err := a.pool.Begin(a.ctx)
	tg9Must(err)
	defer tx.Rollback(a.ctx)
	tg9Must(EnqueueReviewRequest(a.ctx, tx, txID, "UNKNOWN_PURPOSE", a.chat, 0, "Perlu ditinjau Nominal: Rp42.000"))
	tg9Must(tx.Commit(a.ctx))
}

func tg9Row(a *tg9App, recip string) (string, string, bool) {
	var d, r string
	var m bool
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT rr.delivery_status,r.status,rr.telegram_message_id IS NOT NULL FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.id=$1`, recip).Scan(&d, &r, &m))
	return d, r, m
}

func tg9RowOfReq(a *tg9App, req string) (string, string, bool) {
	var d, r string
	var m bool
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT rr.delivery_status,r.status,rr.telegram_message_id IS NOT NULL FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE r.id=$1 AND rr.telegram_chat_id=$2 ORDER BY rr.created_at DESC LIMIT 1`, req, a.chat).Scan(&d, &r, &m))
	return d, r, m
}

func tg9PendingSend(a *tg9App, req string) (queuedSend, bool) {
	var id, raw string
	err := a.pool.QueryRow(a.ctx, `SELECT id::text,payload_json::text FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND status IN ('PENDING','RUNNING') AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at DESC,id LIMIT 1`, req, a.chat).Scan(&id, &raw)
	if err != nil {
		return queuedSend{}, false
	}
	payload, err := DecodeSendPayload(json.RawMessage(raw))
	tg9Must(err)
	return queuedSend{JobID: id, Payload: payload}, true
}

func tg9Bot(fn func(*Bot)) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, 70000+tg9LiveSeq.Add(1))))
	}))
	defer server.Close()
	bot := NewBot("token")
	bot.base = server.URL
	fn(bot)
}

func tg9FinishJob(a *tg9App, id, status string) {
	_, err := a.pool.Exec(a.ctx, `UPDATE job SET status=$2,finished_at=now() WHERE id=$1`, id, status)
	tg9Must(err)
}

func tg9Processor(a *tg9App) *Processor { return NewProcessor(a.pool, boundReviewGateway{}) }

func tg9Deliver(a *tg9App, req, recip string) {
	d, _, _ := tg9Row(a, recip)
	if d != "PENDING" {
		return
	}
	send, ok := tg9PendingSend(a, req)
	if !ok {
		return
	}
	p := tg9Processor(a)
	tg9Bot(func(bot *Bot) { tg9Must(p.DeliverSend(a.ctx, bot, send.JobID, a.household, send.Payload)) })
	tg9FinishJob(a, send.JobID, "SUCCEEDED")
}

func tg9FailSendJob(a *tg9App, req, recip string) {
	d, _, _ := tg9Row(a, recip)
	if d != "PENDING" {
		return
	}
	send, ok := tg9PendingSend(a, req)
	if !ok {
		return
	}
	tx, err := a.pool.Begin(a.ctx)
	tg9Must(err)
	defer tx.Rollback(a.ctx)
	tg9Must(ReviewDeliveryFailedTx(a.ctx, tx, send.JobID, send.Payload, fmt.Errorf("send failed")))
	tg9Must(tx.Commit(a.ctx))
	tg9FinishJob(a, send.JobID, "FAILED")
}

func tg9ClaimSend(a *tg9App, req string) queuedSend {
	send, ok := tg9PendingSend(a, req)
	if !ok {
		panic(fmt.Errorf("card %s has no pending send", req))
	}
	_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='RUNNING' WHERE id=$1`, send.JobID)
	tg9Must(err)
	return send
}

func tg9CompleteSend(a *tg9App, send queuedSend) {
	p := tg9Processor(a)
	tg9Bot(func(bot *Bot) { tg9Must(p.DeliverSend(a.ctx, bot, send.JobID, a.household, send.Payload)) })
	tg9FinishJob(a, send.JobID, "SUCCEEDED")
}

func tg9Active(status string) bool { return status == "PENDING_SEND" || status == "OPEN" }

func tg9Close(a *tg9App, req, item string) {
	if _, r, _ := tg9RowOfReq(a, req); !tg9Active(r) {
		return
	}
	_, err := a.pool.Exec(a.ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolved_by_user_id=$2,resolution_action='TELEGRAM_CONFIRM' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, item, a.user)
	tg9Must(err)
	_, err = a.pool.Exec(a.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, req)
	tg9Must(err)
}

func tg9ExpireReq(a *tg9App, req string) {
	_, err := a.pool.Exec(a.ctx, `UPDATE review_request SET status='EXPIRED' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, req)
	tg9Must(err)
}

func tg9ExpireCopy(a *tg9App, req, recip string) {
	d, r, _ := tg9Row(a, recip)
	if d != "SENT" || !tg9Active(r) {
		return
	}
	_, err := a.pool.Exec(a.ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,card_expires_at) VALUES($1,$2,'SENT',now()+interval '7 days') ON CONFLICT (review_request_id,telegram_chat_id) DO NOTHING`, req, a.other)
	tg9Must(err)
	_, err = a.pool.Exec(a.ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE id=$1`, recip)
	tg9Must(err)
	var done bool
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT expire_review_card_recipient($1::uuid)`, recip).Scan(&done))
	if !done {
		panic(fmt.Errorf("copy %s did not expire", recip))
	}
}

func tg9Renew(a *tg9App, recip string) {
	var mid int64
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT COALESCE(telegram_message_id,0) FROM review_request_recipient WHERE id=$1`, recip).Scan(&mid))
	if mid == 0 {
		return
	}
	reply := telegramUpdate{}
	reply.Message.Chat.ID, reply.Message.From.ID, reply.Message.MessageID = a.chat, a.chat, 80000+tg9LiveSeq.Add(1)
	reply.Message.ReplyToMessage = &struct {
		MessageID int64 `json:"message_id"`
	}{MessageID: mid}
	tg9Must(tg9Processor(a).renewExpiredReviewProjection(a.ctx, a.household, reply))
}

func tg9Continue(a *tg9App, req, item string) {
	d, r, _ := tg9RowOfReq(a, req)
	if d != "SENT" || r != "OPEN" {
		return
	}
	txID := tg9Tx(a, "NEEDS_REVIEW")
	tx, err := a.pool.Begin(a.ctx)
	tg9Must(err)
	defer tx.Rollback(a.ctx)
	_, err = tx.Exec(a.ctx, `UPDATE review_item SET status='RESOLVED',resolved_at=now(),resolution_action='COMPLETE_BANK_FACTS',updated_at=now() WHERE id=$1 AND status IN ('OPEN','PENDING_SEND')`, item)
	tg9Must(err)
	_, err = tx.Exec(a.ctx, `UPDATE review_request SET status='RESOLVED',resolved_at=now() WHERE review_item_id=$1 AND status IN ('PENDING_SEND','OPEN')`, item)
	tg9Must(err)
	_, _, copies, err := loadCardCopies(a.ctx, tx, item)
	tg9Must(err)
	newItem, err := CreateTransactionReviewItem(a.ctx, tx, txID, "UNKNOWN_PURPOSE", "OPEN")
	tg9Must(err)
	var newReq string
	tg9Must(tx.QueryRow(a.ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'UNKNOWN_PURPOSE','OPEN') RETURNING id::text`, newItem, a.household, txID).Scan(&newReq))
	tg9Must(moveCardsToRequest(a.ctx, tx, req, newReq, copies, "Perlu ditinjau", nil))
	tg9Must(tx.Commit(a.ctx))
}

func tg9SweepPool(a *tg9App) (*pgxpool.Pool, func(), error) {
	schema := fmt.Sprintf("tg9_%d_%d", a.stamp, tg9CardSeq.Add(1))
	stmts := []string{
		"CREATE SCHEMA " + schema,
		fmt.Sprintf(`CREATE VIEW %s.review_request AS SELECT * FROM public.review_request WHERE household_id='%s'`, schema, a.household),
		fmt.Sprintf(`CREATE VIEW %s.review_item AS SELECT * FROM public.review_item WHERE household_id='%s'`, schema, a.household),
		fmt.Sprintf(`CREATE VIEW %s.review_request_recipient AS SELECT * FROM public.review_request_recipient WHERE review_request_id IN (SELECT id FROM public.review_request WHERE household_id='%s')`, schema, a.household),
		fmt.Sprintf(`CREATE VIEW %s.job AS SELECT * FROM public.job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM public.review_request WHERE household_id='%s')`, schema, a.household),
	}
	for _, s := range stmts {
		if _, err := a.pool.Exec(a.ctx, s); err != nil {
			return nil, nil, err
		}
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		return nil, nil, err
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	sp, err := pgxpool.NewWithConfig(a.ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		sp.Close()
		_, _ = a.pool.Exec(a.ctx, "DROP SCHEMA "+schema+" CASCADE")
	}
	return sp, cleanup, nil
}

func tg9Sweep(a *tg9App) {
	sp, cleanup, err := tg9SweepPool(a)
	tg9Must(err)
	defer cleanup()
	_, _, err = (&Processor{pool: sp}).SweepReviewProjections(a.ctx, 1000)
	tg9Must(err)
}

type tg9CardAct struct {
	Op    string `json:"op"`
	I     int    `json:"i"`
	Other int    `json:"other"`
}

type tg9CardState struct {
	Seeded bool `json:"seeded"`
	N      int  `json:"n"`
}

func tg9Event(a *tg9App, ev tg9CardAct, st *tg9CardState) error {
	reqs, recips, items := tg9Tracked(a)
	if ev.Op == "admit" {
		tg9Admit(a)
		st.Seeded = true
		r2, _, _ := tg9Tracked(a)
		st.N = len(r2)
		return nil
	}
	if ev.Op == "sweep" {
		tg9Sweep(a)
		return nil
	}
	i := ev.I
	if i < 0 || i >= len(recips) {
		return nil
	}
	req, recip, item := reqs[i], recips[i], items[i]
	switch ev.Op {
	case "deliver":
		tg9Deliver(a, req, recip)
	case "fail":
		tg9FailSendJob(a, req, recip)
	case "close":
		tg9Close(a, req, item)
	case "expire-request":
		tg9ExpireReq(a, req)
	case "expire-copy":
		tg9ExpireCopy(a, req, recip)
	case "renew":
		tg9Renew(a, recip)
	case "continue":
		tg9Continue(a, req, item)
	case "claim":
		if d, _, _ := tg9Row(a, recip); d == "PENDING" {
			if send, ok := tg9PendingSend(a, req); ok {
				_, err := a.pool.Exec(a.ctx, `UPDATE job SET status='RUNNING' WHERE id=$1 AND status='PENDING'`, send.JobID)
				tg9Must(err)
			}
		}
	case "claim-deliver":
		if d, _, _ := tg9Row(a, recip); d == "PENDING" {
			send := tg9ClaimSend(a, req)
			if ev.Other >= 0 && ev.Other < len(recips) {
				tg9Renew(a, recips[ev.Other])
			}
			tg9CompleteSend(a, send)
		}
	case "sweep-deliver":
		tg9Sweep(a)
		tg9Deliver(a, req, recip)
	default:
		return fmt.Errorf("unknown op %q", ev.Op)
	}
	return nil
}

func tg9Live(a *tg9App, chat int64) int {
	var n int
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT review_card_live_count($1)`, chat).Scan(&n))
	return n
}

func tg9Waiting(a *tg9App) int {
	var n int
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id JOIN review_item ri ON ri.id=r.review_item_id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status='QUEUED' AND r.status IN ('PENDING_SEND','OPEN','EXPIRED') AND ri.status IN ('PENDING_SEND','OPEN')`, a.chat).Scan(&n))
	return n
}

func tg9CheckCard(a *tg9App) error {
	live, waiting := tg9Live(a, a.chat), tg9Waiting(a)
	if live > 1 {
		return tearhost.Assert("one-live-card", fmt.Sprintf("chat has %d live cards", live))
	}
	if live == 0 && waiting > 0 {
		return tearhost.Assert("waiting-implies-live", fmt.Sprintf("chat has 0 live and %d waiting cards", waiting))
	}
	return nil
}

func tg9CardDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-card-admission",
			Description: "one live card per chat under admit/deliver/fail/close/expire/renew/continue/claim/sweep events, two calls at a time",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &tg9CardState{} },
		Open:     tg9Open,
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*tg9CardState)
			n := st.N
			ops := []tearhost.Choice{
				tearhost.Generated("admit", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("admit")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 2),
				tearhost.Generated("sweep", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")},
					tearhost.GenField{Name: "i", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "other", Gen: tearhost.GConst(-1)},
				), 1),
			}
			if n > 0 {
				idx := tearhost.GInt(0, int64(n-1))
				other := tearhost.GInt(-1, int64(n-1))
				grp := func(op string, weight int, withOther bool) tearhost.Choice {
					og := tearhost.GConst(-1)
					if withOther {
						og = other
					}
					return tearhost.Generated(op, tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst(op)},
						tearhost.GenField{Name: "i", Gen: idx},
						tearhost.GenField{Name: "other", Gen: og},
					), weight)
				}
				ops = append(ops,
					grp("deliver", 3, false), grp("fail", 1, false), grp("close", 2, false),
					grp("expire-request", 1, false), grp("expire-copy", 2, false), grp("renew", 2, false),
					grp("continue", 1, false), grp("claim", 1, false), grp("claim-deliver", 2, true),
					grp("sweep-deliver", 1, false),
				)
			}
			return ops, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tg9CardAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*tg9App)
			st := w.State.(*tg9CardState)
			if err := tg9Event(a, act, st); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return raw, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			a := w.App.(*tg9App)
			st := w.State.(*tg9CardState)
			acts := make([]tg9CardAct, len(raws))
			for i, raw := range raws {
				if err := json.Unmarshal(raw, &acts[i]); err != nil {
					return nil, err
				}
			}
			errs := make([]error, len(acts))
			done := make(chan int)
			var mu sync.Mutex
			for i := range acts {
				go func(j int) {
					mu.Lock()
					errs[j] = tg9Event(a, acts[j], st)
					mu.Unlock()
					done <- j
				}(i)
			}
			for range acts {
				<-done
			}
			out := make([]tearhost.Raw, len(acts))
			for i := range acts {
				if errs[i] != nil {
					return nil, errs[i]
				}
				out[i] = raws[i]
				w.Send("app", raws[i])
			}
			return out, nil
		},
		Check: func(w *tearhost.World) error {
			return tg9CheckCard(w.App.(*tg9App))
		},
	}
}

func tg9SweepDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-sweep-bounded",
			Description: "sweep does no work at limit 0 or under cancelled context",
			MaxSteps:    6,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open: tg9Open,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("zero", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("zero")}), 1),
				tearhost.Generated("cancel", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("cancel")}), 1),
				tearhost.Generated("expire", tearhost.GObject(tearhost.GenField{Name: "op", Gen: tearhost.GConst("expire")}), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op string `json:"op"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			a := w.App.(*tg9App)
			p := NewProcessor(a.pool, nil)
			if in.Op == "zero" {
				expired, released, err := p.SweepReviewProjections(a.ctx, 0)
				if err != nil || expired != 0 || released != 0 {
					return nil, tearhost.Assert("sweep-zero-noop", fmt.Sprintf("zero sweep expired=%d released=%d err=%v", expired, released, err))
				}
			} else if in.Op == "expire" {
				sp, cleanup, err := tg9SweepPool(a)
				tg9Must(err)
				defer cleanup()
				tg9Admit(a)
				reqs, recips, _ := tg9Tracked(a)
				if len(reqs) > 0 {
					tg9Deliver(a, reqs[len(reqs)-1], recips[len(recips)-1])
					_, e2 := a.pool.Exec(a.ctx, `UPDATE review_request_recipient SET card_expires_at=now()-interval '1 minute' WHERE id=$1`, recips[len(recips)-1])
					tg9Must(e2)
					expired, _, serr := (&Processor{pool: sp}).SweepReviewProjections(a.ctx, 1000)
					if serr != nil || expired < 1 {
						return nil, tearhost.Assert("sweep-expires-due-copy", fmt.Sprintf("expired=%d err=%v", expired, serr))
					}
					var st string
					tg9Must(a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, recips[len(recips)-1]).Scan(&st))
					if st == "SENT" {
						return nil, tearhost.Assert("sweep-expires-due-copy", "due SENT copy still SENT after sweep")
					}
				}
			} else {
				ctx, cancel := context.WithCancel(a.ctx)
				cancel()
				expired, released, err := p.SweepReviewProjections(ctx, 1000)
				if err == nil || expired != 0 || released != 0 {
					return nil, tearhost.Assert("sweep-cancel-noop", fmt.Sprintf("cancelled sweep expired=%d released=%d err=%v", expired, released, err))
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func init() {
	RegisterTear(tg9CardDef(), tg9SweepDef())
}
