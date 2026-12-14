package telegram

import (
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

var tg9ChainSrcSeq atomic.Int64

type tg9ChainWrites struct {
	ev, audit, txs, jobs int
	conv, txSt, item     string
}

func tg9ChainWritesOf(a *tg9App, req, tx string) tg9ChainWrites {
	var w tg9ChainWrites
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND evidence_type='TELEGRAM_REVIEW_REPLY' AND metadata_json->>'review_request_id'=$2 AND metadata_json->>'classification'='CONFIRM'`, tx, req).Scan(&w.ev))
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='RESOLVE_REVIEW'`, tx).Scan(&w.audit))
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction t JOIN review_request r ON r.transaction_id=t.id WHERE r.id=$1`, req).Scan(&w.txs))
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT count(*) FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'review_request_id'=$1 OR payload_json->>'outcome_request_id'=$1)`, req).Scan(&w.jobs))
	w.item, _, w.conv, w.txSt = tg9ChainRead(a, req)
	return w
}

func tg9ChainWritesDiff(before, after tg9ChainWrites) string {
	return fmt.Sprintf("evidence %d->%d audit %d->%d transactions %d->%d jobs %d->%d conversation %s->%s item %s->%s tx %s->%s",
		before.ev, after.ev, before.audit, after.audit, before.txs, after.txs, before.jobs, after.jobs, before.conv, after.conv, before.item, after.item, before.txSt, after.txSt)
}

func tg9ChainDoConfirm(a *tg9App, act tg9ChainAct, req, tx, catID, merchID string) (bool, error) {
	ctx := a.ctx
	tg9Exec(a, `UPDATE transaction SET category_id=$2,merchant_id=NULLIF($3,'')::uuid WHERE id=$1`, tx, catID, merchID)
	var srcEv string
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("tg9-confirm-%s-%d-%d", req, time.Now().UnixNano(), tg9ChainSrcSeq.Add(1)), []byte(req)).Scan(&srcEv))
	tx2, err := a.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx2.Rollback(ctx)
	ask, err := finishConfirmedReview(ctx, tx2, confirmedReview{
		HouseholdID: a.household, UserID: a.user, ReviewID: req, TransactionID: tx,
		CategoryID: catID, SourceEventID: srcEv, MerchantID: merchID, Confidence: 1,
		OfferLearning: act.Offer,
	})
	if err != nil {
		return false, err
	}
	if err := tx2.Commit(ctx); err != nil {
		return false, err
	}
	return ask, nil
}

func tg9ChainSeed(a *tg9App, txStatus string) (item, req, tx string) {
	ctx := a.ctx
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at,voided_at) VALUES($1,'EXPENSE',$2,15000,'IDR',now(),CASE WHEN $2='CONFIRMED' THEN now() END,CASE WHEN $2='VOIDED' THEN now() END) RETURNING id`, a.household, txStatus).Scan(&tx))
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, tx).Scan(&item))
	tg9Must(a.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','PENDING_SEND') RETURNING id`, item, a.household, tx).Scan(&req))
	_, err := a.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, req)
	tg9Must(err)
	return item, req, tx
}

func tg9ChainRead(a *tg9App, req string) (itemSt, reqSt, conv, txSt string) {
	tg9Must(a.pool.QueryRow(a.ctx, `SELECT ri.status,r.status,COALESCE(c.state,''),t.status FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id JOIN transaction t ON t.id=r.transaction_id LEFT JOIN review_conversation c ON c.review_request_id=r.id WHERE r.id=$1`, req).Scan(&itemSt, &reqSt, &conv, &txSt))
	return itemSt, reqSt, conv, txSt
}

func tg9Exec(a *tg9App, sql string, args ...any) {
	_, err := a.pool.Exec(a.ctx, sql, args...)
	tg9Must(err)
}

func tg9ChainInvariants(a *tg9App, req string) error {
	itemSt, reqSt, conv, txSt := tg9ChainRead(a, req)
	liveItem := itemSt == "OPEN" || itemSt == "PENDING_SEND"
	liveReq := reqSt == "PENDING_SEND" || reqSt == "OPEN"
	if itemSt != "OPEN" && itemSt != "PENDING_SEND" && itemSt != "RESOLVED" {
		return tearhost.Assert("no-dead-item-status", fmt.Sprintf("item=%s", itemSt))
	}
	if itemSt == "RESOLVED" && liveReq {
		return tearhost.Assert("closed-item-request-closed", fmt.Sprintf("item RESOLVED request=%s", reqSt))
	}
	if liveReq && !liveItem {
		return tearhost.Assert("live-request-live-item", fmt.Sprintf("request=%s item=%s", reqSt, itemSt))
	}
	if conv == "AWAITING_CATEGORY" && !(liveReq || reqSt == "EXPIRED") {
		return tearhost.Assert("awaiting-implies-request-live-or-expired", fmt.Sprintf("conv=AWAITING_CATEGORY request=%s", reqSt))
	}
	if conv == "AWAITING_MERCHANT_DECISION" && txSt != "CONFIRMED" {
		return tearhost.Assert("merchant-question-needs-confirmed-tx", fmt.Sprintf("conv=MERCHANT tx=%s", txSt))
	}
	if reqSt == "EXPIRED" && !liveItem {
		return tearhost.Assert("expired-request-live-item", fmt.Sprintf("item=%s", itemSt))
	}
	return nil
}

type tg9ChainAct struct {
	Op        string `json:"op"`
	Req       int    `json:"req"`
	Category  string `json:"category"`
	Merchant  string `json:"merchant"`
	Offer     bool   `json:"offer"`
	Answer    string `json:"answer"`
	ConfirmTx string `json:"confirmTx"`
}

type tg9ChainState struct {
	Seeded bool     `json:"seeded"`
	Reqs   []string `json:"reqs"`
	Txs    []string `json:"txs"`
}

func tg9ChainDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg9-review-chain",
			Description: "review chain agreement: confirm/cancel/expire/revive/void/answer on generated merchant/category/tx mixes",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &tg9ChainState{} },
		Open:     tg9Open,
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*tg9ChainState)
			n := len(st.Reqs)
			base := []tearhost.Choice{
				tearhost.Generated("seed", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed")},
					tearhost.GenField{Name: "confirmTx", Gen: tearhost.GElement("CONFIRMED", "CONFIRMED", "NEEDS_REVIEW")},
					tearhost.GenField{Name: "offer", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "category", Gen: tearhost.GElement("none", "cat")},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("none", "merch")},
					tearhost.GenField{Name: "answer", Gen: tearhost.GElement("remember", "once")},
					tearhost.GenField{Name: "req", Gen: tearhost.GConst(0)},
				), 2),
			}
			if n == 0 {
				return base, nil
			}
			idx := tearhost.GInt(0, int64(n-1))
			mk := func(op string, weight int) tearhost.Choice {
				return tearhost.Generated(op, tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst(op)},
					tearhost.GenField{Name: "req", Gen: idx},
					tearhost.GenField{Name: "offer", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "category", Gen: tearhost.GElement("none", "cat")},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("none", "merch")},
					tearhost.GenField{Name: "answer", Gen: tearhost.GElement("remember", "once")},
					tearhost.GenField{Name: "confirmTx", Gen: tearhost.GElement("CONFIRMED", "NEEDS_REVIEW", "VOIDED")},
				), weight)
			}
			base = append(base, mk("confirm", 3), mk("twice", 2), mk("cancel", 1), mk("expire", 1), mk("revive", 2), mk("void", 1), mk("answer", 2), mk("unconfirm", 1))
			return base, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act tg9ChainAct
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*tg9App)
			st := w.State.(*tg9ChainState)
			out, err := tg9ChainStep(a, st, act)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			a := w.App.(*tg9App)
			st := w.State.(*tg9ChainState)
			acts := make([]tg9ChainAct, len(raws))
			for i, raw := range raws {
				if err := json.Unmarshal(raw, &acts[i]); err != nil {
					return nil, err
				}
			}
			outs := make([]tearhost.Raw, len(acts))
			errs := make([]error, len(acts))
			var wg sync.WaitGroup
			var mu sync.Mutex
			for i := range acts {
				wg.Add(1)
				go func(j int) {
					defer wg.Done()
					mu.Lock()
					outs[j], errs[j] = tg9ChainStep(a, st, acts[j])
					mu.Unlock()
				}(i)
			}
			wg.Wait()
			for i := range errs {
				if errs[i] != nil {
					return nil, errs[i]
				}
			}
			for _, raw := range raws {
				w.Send("app", raw)
			}
			return outs, nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*tg9App)
			st := w.State.(*tg9ChainState)
			for _, req := range st.Reqs {
				if err := tg9ChainInvariants(a, req); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

func tg9ChainStep(a *tg9App, st *tg9ChainState, act tg9ChainAct) (tearhost.Raw, error) {
	ctx := a.ctx
	var catID, merchID string
	_ = a.pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Kopi','kopi') ON CONFLICT DO NOTHING RETURNING id`, a.household).Scan(&catID)
	if catID == "" {
		tg9Must(a.pool.QueryRow(ctx, `SELECT id::text FROM category WHERE household_id=$1 AND slug='kopi' LIMIT 1`, a.household).Scan(&catID))
	}
	if act.Merchant == "merch" {
		tg9Must(a.pool.QueryRow(ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'Warung') ON CONFLICT (household_id,(lower(regexp_replace(btrim(normalized_name), '[[:space:]]+', ' ', 'g')))) DO UPDATE SET normalized_name=EXCLUDED.normalized_name RETURNING id`, a.household).Scan(&merchID))
	}
	out, _ := json.Marshal(map[string]any{"op": act.Op})
	switch act.Op {
	case "seed":
		_, req, tx := tg9ChainSeed(a, act.ConfirmTx)
		if act.Category == "cat" {
			tg9Exec(a, `UPDATE transaction SET category_id=$2 WHERE id=$1`, tx, catID)
		}
		if merchID != "" {
			tg9Exec(a, `UPDATE transaction SET merchant_id=$2 WHERE id=$1`, tx, merchID)
		}
		tg9Exec(a, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,17+(SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$2),'Pilih kategori')`, req, a.chat)
		st.Reqs = append(st.Reqs, req)
		st.Txs = append(st.Txs, tx)
		st.Seeded = true
	case "confirm":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req, tx := st.Reqs[act.Req], st.Txs[act.Req]
		before := tg9ChainWritesOf(a, req, tx)
		ask, err := tg9ChainDoConfirm(a, act, req, tx, catID, merchID)
		if err != nil {
			return nil, err
		}
		after := tg9ChainWritesOf(a, req, tx)
		if before.txSt != "CONFIRMED" {
			if after.ev != before.ev {
				return nil, tearhost.Assert("confirm-on-unconfirmed-no-evidence", fmt.Sprintf("evidence=%d->%d tx=%s ask=%v conv=%s", before.ev, after.ev, before.txSt, ask, after.conv))
			}
			if ask || (after.conv == "AWAITING_MERCHANT_DECISION" && before.conv != "AWAITING_MERCHANT_DECISION") {
				return nil, tearhost.Assert("confirm-on-unconfirmed-no-question", fmt.Sprintf("ask=%v conv=%s tx=%s", ask, after.conv, before.txSt))
			}
			return out, nil
		}
		if before.item != "OPEN" && before.item != "PENDING_SEND" {
			if after != before {
				return nil, tearhost.Assert("confirm-twice-writes-nothing", tg9ChainWritesDiff(before, after))
			}
			return out, nil
		}
		if after.ev < 1 {
			return nil, tearhost.Assert("confirm-writes-evidence", fmt.Sprintf("evidence=%d ask=%v conv=%s", after.ev, ask, after.conv))
		}
		if after.audit < 1 {
			return nil, tearhost.Assert("confirm-writes-audit", fmt.Sprintf("audit=%d", after.audit))
		}
		if ask {
			if after.conv != "AWAITING_MERCHANT_DECISION" {
				return nil, tearhost.Assert("ask-merchant-after-resolution", fmt.Sprintf("conv=%s", after.conv))
			}
		} else if after.conv != "RESOLVED" {
			return nil, tearhost.Assert("resolved-without-merchant-question", fmt.Sprintf("conv=%s ask=%v", after.conv, ask))
		}
	case "twice":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req, tx := st.Reqs[act.Req], st.Txs[act.Req]
		if _, err := tg9ChainDoConfirm(a, act, req, tx, catID, merchID); err != nil {
			return nil, err
		}
		s1 := tg9ChainWritesOf(a, req, tx)
		if _, err := tg9ChainDoConfirm(a, act, req, tx, catID, merchID); err != nil {
			return nil, err
		}
		s2 := tg9ChainWritesOf(a, req, tx)
		if s2 != s1 {
			return nil, tearhost.Assert("confirm-twice-writes-nothing", tg9ChainWritesDiff(s1, s2))
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i := range 2 {
			wg.Add(1)
			go func(j int) {
				defer wg.Done()
				<-start
				_, errs[j] = tg9ChainDoConfirm(a, act, req, tx, catID, merchID)
			}(i)
		}
		close(start)
		wg.Wait()
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		s3 := tg9ChainWritesOf(a, req, tx)
		if s3 != s1 {
			return nil, tearhost.Assert("confirm-twice-writes-nothing", tg9ChainWritesDiff(s1, s3))
		}
	case "cancel":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req := st.Reqs[act.Req]
		tg9Exec(a, `UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, req)
		tg9Exec(a, `UPDATE review_request SET status='CANCELLED',resolved_at=now() WHERE id=$1 AND resolved_at IS NULL`, req)
		tg9Exec(a, `UPDATE review_conversation SET state='RESOLVED' WHERE review_request_id=$1 AND state='AWAITING_CATEGORY'`, req)
	case "expire":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req := st.Reqs[act.Req]
		tg9Exec(a, `UPDATE review_request SET status='EXPIRED' WHERE id=$1 AND status IN ('PENDING_SEND','OPEN')`, req)
		tg9Exec(a, `UPDATE review_request SET expires_at=now()-interval '1 day' WHERE id=$1`, req)
	case "revive":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req := st.Reqs[act.Req]
		var recip string
		err := a.pool.QueryRow(ctx, `SELECT id::text FROM review_request_recipient WHERE review_request_id=$1 AND telegram_chat_id=$2 ORDER BY created_at DESC LIMIT 1`, req, a.chat).Scan(&recip)
		if err != nil {
			return tearhost.Raw("null"), nil
		}
		_, reqBefore, _, _ := tg9ChainRead(a, req)
		var revived bool
		tg9Must(a.pool.QueryRow(ctx, `SELECT revive_review_card($1::uuid)`, recip).Scan(&revived))
		_, reqAfter, _, _ := tg9ChainRead(a, req)
		if (reqBefore == "RESOLVED" || reqBefore == "CANCELLED") && reqAfter != reqBefore {
			return nil, tearhost.Assert("revival-never-touches-closed", fmt.Sprintf("%s -> %s", reqBefore, reqAfter))
		}
		if reqBefore == "EXPIRED" {
			var future bool
			tg9Must(a.pool.QueryRow(ctx, `SELECT expires_at>now() FROM review_request WHERE id=$1`, req).Scan(&future))
			if !future {
				return nil, tearhost.Assert("revival-extends-live-request", fmt.Sprintf("request past expiry after revive (was %s)", reqBefore))
			}
		}
	case "void":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req := st.Reqs[act.Req]
		tx := st.Txs[act.Req]
		_, _, convBefore, txBefore := tg9ChainRead(a, req)
		tg9Exec(a, `UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now() WHERE id=$1 AND status='CONFIRMED'`, tx)
		_, _, convAfter, _ := tg9ChainRead(a, req)
		if txBefore == "CONFIRMED" && convBefore == "AWAITING_MERCHANT_DECISION" && convAfter == "AWAITING_MERCHANT_DECISION" {
			return nil, tearhost.Assert("merchant-question-never-outlives-tx", "void left conversation in merchant decision")
		}
	case "unconfirm":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req := st.Reqs[act.Req]
		tx := st.Txs[act.Req]
		_, _, convBefore, txBefore := tg9ChainRead(a, req)
		tg9Exec(a, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL WHERE id=$1 AND status='CONFIRMED'`, tx)
		_, _, convAfter, _ := tg9ChainRead(a, req)
		if txBefore == "CONFIRMED" && convBefore == "AWAITING_MERCHANT_DECISION" && convAfter == "AWAITING_MERCHANT_DECISION" {
			return nil, tearhost.Assert("merchant-question-never-outlives-tx", "unconfirm left conversation in merchant decision")
		}
	case "answer":
		if act.Req >= len(st.Reqs) {
			return tearhost.Raw("null"), nil
		}
		req := st.Reqs[act.Req]
		var state string
		tg9Must(a.pool.QueryRow(ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, req).Scan(&state))
		if state == "AWAITING_MERCHANT_DECISION" {
			var eligible bool
			tg9Must(a.pool.QueryRow(ctx, `SELECT merchant_id IS NOT NULL AND category_id IS NOT NULL AND status='CONFIRMED' FROM transaction WHERE id=$1`, st.Txs[act.Req]).Scan(&eligible))
			if act.Answer == "remember" && !eligible {
				return nil, tearhost.Assert("answer-remember-needs-eligible-tx", fmt.Sprintf("tx=%s eligible=%v", st.Txs[act.Req], eligible))
			}
			var srcEv string
			tg9Must(a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, a.household, fmt.Sprintf("tg9-answer-%s-%s-%d", req, act.Answer, time.Now().UnixNano()), []byte(req+act.Answer)).Scan(&srcEv))
			tx2, err := a.pool.Begin(ctx)
			tg9Must(err)
			defer tx2.Rollback(ctx)
			err = commitMerchantLearning(ctx, tx2, a.household, a.user, req, st.Txs[act.Req], srcEv, act.Answer == "remember")
			if err != nil {
				return nil, err
			}
			tg9Must(tx2.Commit(ctx))
		} else {
			var bound int
			tg9Must(a.pool.QueryRow(ctx, `SELECT count(*) FROM review_request r JOIN transaction t ON t.id=r.transaction_id AND t.status='CONFIRMED' JOIN review_conversation c ON c.review_request_id=r.id WHERE r.id=$1 AND c.state='AWAITING_MERCHANT_DECISION'`, req).Scan(&bound))
			if bound != 0 {
				return nil, tearhost.Assert("merchant-question-never-outlives-tx", "this request still in merchant decision after resolution")
			}
		}
	}
	return out, nil
}

func init() { RegisterTear(tg9ChainDef()) }
