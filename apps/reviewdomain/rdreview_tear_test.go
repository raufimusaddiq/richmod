package reviewdomain

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdrAction struct {
	Op        string `json:"op"`
	Subject   int    `json:"subject"`
	Target    int    `json:"target"`
	Kind      string `json:"kind"`
	Amount    int64  `json:"amount"`
	OffsetH   int    `json:"offsetH"`
	Merchant  string `json:"merchant"`
	Category  string `json:"category"`
	Foreign   bool   `json:"foreign"`
	Carried   string `json:"carried"`
	Resolve   bool   `json:"resolve"`
	DateKnown bool   `json:"dateKnown"`
	At        string `json:"at,omitempty"`
	Salary    bool   `json:"salary"`
	IsTarget  bool   `json:"isTarget"`
	TargetSt  string `json:"targetSt"`
	Drift     string `json:"drift"`
	WasTarget bool   `json:"wasTarget,omitempty"`
}

type rdrReply struct {
	Op     string `json:"op"`
	Status string `json:"status,omitempty"`
	Err    string `json:"err,omitempty"`
	Tx     string `json:"tx,omitempty"`
	Target string `json:"target,omitempty"`
	Item   string `json:"item,omitempty"`
}

func init() {
	RegisterTear(rdrDef())
}

func rdrDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-review",
			Description: "confirm, reject, reopen, resolve, merge, ledger match, transfer classify",
			MaxSteps:    14,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &rdmState{} },
		Open:     rdmOpen,
		Close:    rdmClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"tx": app.(*rdmApp).txCount()})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*rdmApp)
			n := a.txCount()
			choices := []tearhost.Choice{
				tearhost.Generated("seed-review", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-review")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("EXPENSE", "INCOME", "UNCLASSIFIED")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GInt(1, 3)},
					tearhost.GenField{Name: "offsetH", Gen: tearhost.GElement(0, 1, 71, 72, 73, 200)},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("Toko A", "Toko B", "")},
					tearhost.GenField{Name: "dateKnown", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "targetSt", Gen: tearhost.GElement("NEEDS_REVIEW", "CONFIRMED")},
				), 3),
			}
			if n == 0 {
				return choices, nil
			}
			idx := tearhost.GInt(0, int64(n-1))
			choices = append(choices,
				tearhost.Generated("confirm", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("confirm")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "category", Gen: tearhost.GElement("household", "foreign", "none", "missing")},
					tearhost.GenField{Name: "resolve", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "at", Gen: tearhost.GElement("", "chosen")},
				), 3),
				tearhost.Generated("reject", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reject")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("merge", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("merge")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "target", Gen: idx},
					tearhost.GenField{Name: "carried", Gen: tearhost.GElement("none", "carried", "foreign")},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "drift", Gen: tearhost.GElement("amount", "window", "both")},
				), 3),
				tearhost.Generated("reopen", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reopen")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "salary", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "isTarget", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("resolve-item", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolve-item")},
					tearhost.GenField{Name: "subject", Gen: idx},
				), 1),
				tearhost.Generated("ledger", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("ledger")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("Toko A", "Toko B", "")},
				), 1),
				tearhost.Generated("transfer", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("transfer")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("OWN_ACCOUNT", "EXPENSE", "IGNORE", "ASSET_PURCHASE", "INVESTMENT_ACCOUNT")},
					tearhost.GenField{Name: "at", Gen: tearhost.GElement("", "chosen")},
				), 2),
			)
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rdrRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rdrRound,
		Check: rdrCheck,
	}
}

type rdrResult struct {
	reply rdrReply
	err   error
}

func rdrRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rdmApp)
	acts := make([]rdrAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
		if acts[i].Op == "reopen" && !acts[i].Foreign {
			if id := a.txAt(acts[i].Subject); id != "" && a.txStatus(id) == "CONFIRMED" {
				acts[i].WasTarget = a.countWhere(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND target_transaction_id=$2 AND status='ACTIVE'`, a.household, id) > 0
			}
		}
	}
	before := a.txSnapshot()
	results := make([]rdrResult, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i].reply, results[i].err = rdrDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range results {
		if results[i].err != nil {
			return nil, results[i].err
		}
	}
	if err := rdrCheckRound(a, acts, results, before); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(results))
	for i, r := range results {
		out[i], _ = json.Marshal(r.reply)
	}
	return out, nil
}

func rdrSeed(a *rdmApp, act rdrAction) string {
	hh := a.household
	now := time.Now().UTC()
	amounts := []int64{10000, 7500, 25000}
	amt := amounts[0]
	if act.Amount >= 0 && int(act.Amount) < len(amounts) {
		amt = amounts[act.Amount]
	}
	at := now.Add(-time.Duration(act.OffsetH) * time.Hour)
	typ := act.Kind
	if typ == "" {
		typ = "EXPENSE"
	}
	meta := `{"date_known":true}`
	if !act.DateKnown {
		meta = `{"date_known":false}`
	}
	st := act.TargetSt
	if st != "CONFIRMED" {
		st = "NEEDS_REVIEW"
	}
	propSt := "NEEDS_REVIEW"
	if st == "CONFIRMED" {
		propSt = "ACCEPTED"
	}
	return a.seedTx(hh, typ, st, propSt, amt, at, act.Merchant, "", meta, "", true)
}

func rdrDo(a *rdmApp, act rdrAction) (rdrReply, error) {
	hh := a.household
	actor := a.user
	if act.Foreign {
		hh = a.foreignHH
		actor = a.foreignUs
	}
	switch act.Op {
	case "seed-review":
		id := rdrSeed(a, act)
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Tx: id}, nil
	case "confirm":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		cat := ""
		supplied := false
		switch act.Category {
		case "household":
			cat, supplied = a.category, true
		case "foreign":
			cat, supplied = a.foreignCt, true
		case "missing":
			cat, supplied = "00000000-0000-0000-0000-000000000000", true
		}
		var at *time.Time
		if act.At == "chosen" {
			t := time.Now().UTC()
			at = &t
		}
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: hh, ActorUserID: actor, TransactionID: id, ReviewItemID: itemID, Action: "CONFIRM_REVIEW", CategorySupplied: supplied, CategoryID: cat, ResolveReview: act.Resolve, TransactionAt: at})
			return err
		})
		st := a.txStatus(id)
		return rdrReply{Op: act.Op, Status: st, Err: errString(err), Tx: id, Item: itemID}, nil
	case "reject":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		err := a.inTx(func(tx pgx.Tx) error {
			return RejectTransactionReview(a.ctx, tx, RejectCommand{HouseholdID: hh, ActorUserID: actor, TransactionID: id, ReviewItemID: itemID, Action: "REJECT_REVIEW"})
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id, Item: itemID}, nil
	case "merge":
		src := a.txAt(act.Subject)
		tgt := a.txAt(act.Target)
		if src == "" || tgt == "" {
			return rdrReply{Op: act.Op}, nil
		}
		if act.Carried == "carried" {
			decision := rdmPriorDecision(tgt)
			a.exec(`UPDATE review_item SET decision=$2::jsonb WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND')`, src, decision)
		}
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		targetID := tgt
		if act.Carried == "none" && !act.Foreign {
			func() {
				defer func() { _ = recover() }()
				var styp, samt string
				var sat time.Time
				_ = a.pool.QueryRow(a.ctx, `SELECT type,amount::text,transaction_at FROM transaction WHERE id=$1`, src).Scan(&styp, &samt, &sat)
				amt := int64(10000)
				if samt == "10000" {
					amt = 7500
				}
				driftAt := sat
				if act.Drift != "amount" {
					driftAt = sat.Add(-200 * time.Hour)
				}
				if act.Drift == "window" {
					var srcAmt int64
					_, _ = fmt.Sscan(samt, &srcAmt)
					amt = srcAmt
				}
				driftTgt := a.seedTx(a.household, styp, "CONFIRMED", "ACCEPTED", amt, driftAt, "", "", `{"date_known":true}`, "", false)
				a.mu.Lock()
				targetID = driftTgt
				a.mu.Unlock()
			}()
		}
		if act.Carried == "foreign" {
			targetID = a.insertTx(a.foreignHH, "EXPENSE", "CONFIRMED", 10000, time.Now().UTC(), "Foreign shop", "")
		}
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: hh, ActorUserID: actor, TransactionID: src, TargetTransactionID: targetID, ReviewItemID: itemID})
			return err
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(src), Err: errString(err), Tx: src, Target: targetID, Item: itemID}, nil
	case "reopen":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		if act.Salary && a.txStatus(id) == "CONFIRMED" && a.countWhere(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, id) == 0 && act.Foreign == false {
			func() {
				defer func() { _ = recover() }()
				a.insertSalaryEvent(a.household, id, "2026-03", "CONFIRMED")
			}()
		}
		if act.IsTarget && a.txStatus(id) == "CONFIRMED" && act.Foreign == false {
			func() {
				defer func() { _ = recover() }()
				srcTx := a.insertTx(a.household, "EXPENSE", "VOIDED", 10000, time.Now().UTC(), "Merge source", "")
				a.exec(`INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, a.household, srcTx, id, a.user)
			}()
		}
		var itemID string
		func() {
			defer func() { _ = recover() }()
			if a.txStatus(id) == "CONFIRMED" && act.Foreign == false {
				a.exec(`UPDATE transaction SET category_id=$2 WHERE id=$1 AND category_id IS NULL`, id, a.category)
			}
		}()
		func() {
			defer func() { _ = recover() }()
			if a.txStatus(id) == "CONFIRMED" && act.Foreign == false {
				_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status='RESOLVED' ORDER BY resolved_at DESC LIMIT 1`, id).Scan(&itemID)
				if itemID == "" {
					dec := ""
					if act.Subject%2 == 0 {
						dec = `{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}`
					}
					itemID = a.insertItemTx(a.household, id, dec)
					a.exec(`UPDATE review_item SET status='RESOLVED',resolution_action='CONFIRM_REVIEW',resolved_at=now(),review_type='AMBIGUOUS_CATEGORY' WHERE id=$1`, itemID)
				}
			}
		}()
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status='RESOLVED' ORDER BY resolved_at DESC NULLS LAST, created_at DESC LIMIT 1`, id).Scan(&itemID)
		if itemID == "" {
			_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		}
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ReopenReview(a.ctx, tx, ReopenCommand{HouseholdID: hh, ActorUserID: actor, ReviewItemID: itemID})
			return err
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id, Item: itemID}, nil
	case "resolve-item":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		func() {
			defer func() { _ = recover() }()
			var sibItem string
			src := a.insertSource(a.household, "NEEDS_REVIEW")
			if err := a.pool.QueryRow(a.ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'DOCUMENT_CLASSIFICATION','OPEN','{"version":1,"reasonCode":"DOCUMENT_CLASSIFICATION","allowedActions":["IGNORE"]}'::jsonb) RETURNING id`, a.household, src).Scan(&sibItem); err != nil {
				return
			}
			a.insertRequest(sibItem, a.household, id, "DOCUMENT_CLASSIFICATION", "OPEN", "AWAITING_DETAIL")
		}()
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		target := id
		if itemID == "" {
			_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status='RESOLVED' ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		}
		err := a.inTx(func(tx pgx.Tx) error {
			return ResolveByID(a.ctx, tx, Command{HouseholdID: a.household, ActorUserID: a.user, ReviewItemID: itemID, SubjectID: target, Action: "CONFIRM_REVIEW"})
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id, Item: itemID}, nil
	case "ledger":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		var typ, amt, merch string
		var at time.Time
		if err := a.pool.QueryRow(a.ctx, `SELECT type,amount::text,COALESCE(counterparty_name,''),transaction_at FROM transaction WHERE id=$1`, id).Scan(&typ, &amt, &merch, &at); err != nil {
			return rdrReply{Op: act.Op, Tx: id}, nil
		}
		matches, err := FindLedgerMatches(a.ctx, a.pool, LedgerMatchQuery{HouseholdID: a.household, Type: typ, AmountIDR: amt, At: at, Merchant: act.Merchant})
		if err != nil {
			return rdrReply{Op: act.Op, Err: errString(err), Tx: id}, nil
		}
		prevHours := -1.0
		for _, m := range matches {
			if m.ID == a.foreignHH {
				return rdrReply{}, tearhost.Assert("ledger-household-scoped", "foreign match returned")
			}
			mtyp, mcur, mstatus, mamt, mat, _ := a.txFacts(m.ID)
			var mhh string
			if err := a.pool.QueryRow(a.ctx, `SELECT household_id::text FROM transaction WHERE id=$1`, m.ID).Scan(&mhh); err == nil && mhh != a.household {
				return rdrReply{}, tearhost.Assert("ledger-household-scoped", "match from another household")
			}
			if mtyp != typ || mamt != amt || mcur != "IDR" || (mstatus != "CONFIRMED" && mstatus != "NEEDS_REVIEW") {
				return rdrReply{}, tearhost.Assert("ledger-same-shape", fmt.Sprintf("match %s/%s/%s/%s query %s/%s", mtyp, mamt, mcur, mstatus, typ, amt))
			}
			if diffHours(at, mat) > 72 {
				return rdrReply{}, tearhost.Assert("ledger-window", fmt.Sprintf("match dh=%.2f", diffHours(at, mat)))
			}
			if !m.MerchantMatch && m.Hours > 1 {
				return rdrReply{}, tearhost.Assert("ledger-merchant-gate", fmt.Sprintf("incompatible merchant hours=%.2f", m.Hours))
			}
			if m.Hours < prevHours {
				return rdrReply{}, tearhost.Assert("ledger-order", fmt.Sprintf("hours %.2f after %.2f", m.Hours, prevHours))
			}
			prevHours = m.Hours
			if m.Score < 0 || m.Score > 0.95 {
				return rdrReply{}, tearhost.Assert("ledger-score-range", fmt.Sprintf("score %v", m.Score))
			}
		}
		if strong := StrongLedgerMatch(matches); strong != nil {
			var cnt int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE id=$1 AND household_id=$2 AND status IN ('CONFIRMED','NEEDS_REVIEW')`, strong.ID, a.household).Scan(&cnt)
			if cnt != 1 {
				return rdrReply{}, tearhost.Assert("strong-match-household", "strong match outside household")
			}
		}
		return rdrReply{Op: act.Op, Status: fmt.Sprint(len(matches)), Tx: id}, nil
	case "transfer":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		cat := a.category
		wid := ""
		switch act.Kind {
		case "ASSET_PURCHASE":
			wid = a.wealthAst
		case "INVESTMENT_ACCOUNT":
			wid = a.wealthInv
		}
		var at *time.Time
		if act.At == "chosen" {
			t := time.Now().UTC()
			at = &t
		}
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ClassifyTransferReview(a.ctx, tx, TransferCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: id, ReviewItemID: itemID, Classification: act.Kind, CategoryID: cat, WealthAccountID: wid, TransactionAt: at})
			return err
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id, Item: itemID}, nil
	}
	return rdrReply{Op: act.Op}, nil
}

func diffHours(a, b time.Time) float64 {
	d := a.Sub(b).Hours()
	if d < 0 {
		return -d
	}
	return d
}

func (a *rdmApp) proposalStatusFor(txID string) string {
	var st string
	_ = a.pool.QueryRow(a.ctx, `SELECT p.proposal_status FROM transaction_proposal p JOIN transaction_evidence e ON NULLIF(e.metadata_json->>'proposal_id','')::uuid=p.id WHERE e.transaction_id=$1 AND COALESCE(e.metadata_json->>'link_status','ACTIVE')='ACTIVE' ORDER BY p.created_at DESC LIMIT 1`, txID).Scan(&st)
	return st
}

func (a *rdmApp) itemStatus(id string) string {
	if id == "" {
		return ""
	}
	var st string
	_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_item WHERE id=$1`, id).Scan(&st)
	return st
}

func (a *rdmApp) requestStatusesFor(txID string) []string {
	rows, err := a.pool.Query(a.ctx, `SELECT status FROM review_request WHERE transaction_id=$1 ORDER BY created_at`, txID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var st string
		_ = rows.Scan(&st)
		out = append(out, st)
	}
	return out
}

func (a *rdmApp) conversationStatesFor(txID string) []string {
	rows, err := a.pool.Query(a.ctx, `SELECT c.state FROM review_conversation c JOIN review_request r ON r.id=c.review_request_id WHERE r.transaction_id=$1 ORDER BY c.created_at`, txID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var st string
		_ = rows.Scan(&st)
		out = append(out, st)
	}
	return out
}

func (a *rdmApp) txFacts(id string) (typ, currency, status, amount string, at time.Time, catID string) {
	var cat *string
	_ = a.pool.QueryRow(a.ctx, `SELECT type,currency,status,amount::text,transaction_at,category_id::text FROM transaction WHERE id=$1`, id).Scan(&typ, &currency, &status, &amount, &at, &cat)
	if cat != nil {
		catID = *cat
	}
	return
}

func (a *rdmApp) carriedInSourceReview(sourceID, targetID string) bool {
	var ok bool
	_ = a.pool.QueryRow(a.ctx, `SELECT EXISTS(SELECT 1 FROM review_item ri WHERE ri.household_id=(SELECT household_id FROM transaction WHERE id=$1) AND ri.transaction_id=$1 AND jsonb_typeof(ri.decision->'knownFacts'->'prior_match_transaction_ids')='array' AND ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $2)`, sourceID, targetID).Scan(&ok)
	return ok
}

func (a *rdmApp) resolvedDecision(itemID string) (kind string, missingCategory, hasCategoryFact bool) {
	var dec []byte
	_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(decision,'{}'::jsonb),review_type FROM review_item WHERE id=$1`, itemID).Scan(&dec, &kind)
	var stored struct {
		MissingFacts []string       `json:"missingFacts"`
		KnownFacts   map[string]any `json:"knownFacts"`
	}
	_ = json.Unmarshal(dec, &stored)
	for _, f := range stored.MissingFacts {
		if f == "category" {
			missingCategory = true
		}
	}
	_, hasCategoryFact = stored.KnownFacts["category"]
	return
}

func rdrCheckRound(a *rdmApp, acts []rdrAction, results []rdrResult, before map[string]string) error {
	sameTx := map[string]int{}
	for _, r := range results {
		if r.reply.Tx != "" {
			sameTx[r.reply.Tx]++
		}
	}
	for i, r := range results {
		if len(results) > 1 && sameTx[r.reply.Tx] > 1 {
			continue
		}
		act := acts[i]
		rep := r.reply
		if rep.Tx == "" {
			continue
		}
		prev, had := before[rep.Tx]
		if !had {
			continue
		}
		isForeign := act.Foreign
		if isForeign && rep.Err == "" && (act.Op == "confirm" || act.Op == "reject" || act.Op == "merge" || act.Op == "reopen") {
			if prev != a.txStatus(rep.Tx) {
				return tearhost.Assert("cross-household-refused", fmt.Sprintf("foreign %s changed %s %s->%s", act.Op, rep.Tx, prev, a.txStatus(rep.Tx)))
			}
			if act.Op == "confirm" && a.txStatus(rep.Tx) == "CONFIRMED" && prev != "CONFIRMED" {
				return tearhost.Assert("cross-household-refused", "foreign confirm succeeded")
			}
			if act.Op == "reject" && a.txStatus(rep.Tx) == "VOIDED" && prev != "VOIDED" {
				return tearhost.Assert("cross-household-refused", "foreign reject succeeded")
			}
		}
		if act.Op == "confirm" && rep.Err == "" {
			if prev != "NEEDS_REVIEW" {
				if a.txStatus(rep.Tx) != prev {
					return tearhost.Assert("confirm-only-from-review", fmt.Sprintf("confirm moved %s %s->%s", rep.Tx, prev, a.txStatus(rep.Tx)))
				}
			}
			if act.Category == "foreign" || act.Category == "missing" {
				return tearhost.Assert("category-household-valid", fmt.Sprintf("confirm accepted category=%s err empty", act.Category))
			}
			kind := a.txKindOf(rep.Tx)
			if kind == "EXPENSE" && act.Category == "none" {
				return tearhost.Assert("expense-needs-category", "expense confirmed without category")
			}
			if kind == "UNCLASSIFIED" {
				return tearhost.Assert("unclassified-needs-transfer", "unclassified confirmed via confirm")
			}
			if prev == "NEEDS_REVIEW" {
				if a.txStatus(rep.Tx) != "CONFIRMED" {
					return tearhost.Assert("confirm-effects-confirmed", fmt.Sprintf("status=%s", a.txStatus(rep.Tx)))
				}
				if got := a.proposalStatusFor(rep.Tx); got == "NEEDS_REVIEW" || got == "PENDING" {
					return tearhost.Assert("confirm-effects-proposal-accepted", fmt.Sprintf("proposal=%s", got))
				}
				if !act.Resolve && rep.Item != "" {
					if st := a.itemStatus(rep.Item); st == "RESOLVED" {
						return tearhost.Assert("confirm-without-resolve-keeps-review-open", fmt.Sprintf("item=%s", st))
					}
				}
				if act.Resolve && rep.Item != "" {
					if st := a.itemStatus(rep.Item); st != "RESOLVED" {
						return tearhost.Assert("confirm-resolves-review", fmt.Sprintf("item=%s", st))
					}
				}
			}
		}
		if act.Op == "reject" && rep.Err == "" {
			if prev != "NEEDS_REVIEW" {
				return tearhost.Assert("reject-only-from-review", fmt.Sprintf("reject moved %s %s->%s", rep.Tx, prev, a.txStatus(rep.Tx)))
			}
			if a.txStatus(rep.Tx) != "VOIDED" {
				return tearhost.Assert("reject-effects-voided", a.txStatus(rep.Tx))
			}
			if got := a.proposalStatusFor(rep.Tx); got == "NEEDS_REVIEW" || got == "PENDING" {
				return tearhost.Assert("reject-effects-proposal-rejected", fmt.Sprintf("proposal=%s", got))
			}
			for _, st := range a.requestStatusesFor(rep.Tx) {
				if st == "OPEN" || st == "PENDING_SEND" {
					return tearhost.Assert("reject-effects-request-cancelled", fmt.Sprintf("request=%s", st))
				}
			}
			for _, st := range a.conversationStatesFor(rep.Tx) {
				if st != "RESOLVED" && st != "AWAITING_MERCHANT_DECISION" {
					return tearhost.Assert("reject-effects-conversation-resolved", fmt.Sprintf("conversation=%s", st))
				}
			}
		}
		if act.Op == "merge" && rep.Err == "" {
			if rep.Tx == rep.Target {
				return tearhost.Assert("merge-no-self", "merge into self accepted")
			}
			if a.txStatus(rep.Tx) != "VOIDED" {
				return tearhost.Assert("merge-source-voided", "successful merge left source not voided")
			}
			if prev == "CONFIRMED" || prev == "VOIDED" {
				return tearhost.Assert("merge-source-needs-review", fmt.Sprintf("merge accepted from %s", prev))
			}
			if n := a.countWhere(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND target_transaction_id=$3 AND status='ACTIVE'`, a.household, rep.Tx, rep.Target); n != 1 {
				return tearhost.Assert("merge-effects-row", fmt.Sprintf("active merges=%d", n))
			}
			if got := a.proposalStatusFor(rep.Tx); got != "MERGED" && got != "" {
				return tearhost.Assert("merge-effects-proposal-merged", fmt.Sprintf("proposal=%s", got))
			}
			if n := a.countWhere(`SELECT count(*) FROM transaction_proposal p JOIN transaction_evidence e ON NULLIF(e.metadata_json->>'proposal_id','')::uuid=p.id WHERE e.transaction_id=$1 AND COALESCE(e.metadata_json->>'link_status','ACTIVE')='ACTIVE' AND p.metadata_json->>'merged_into'=$2`, rep.Tx, rep.Target); n == 0 {
				if c := a.countWhere(`SELECT count(*) FROM transaction_proposal p JOIN transaction_evidence e ON NULLIF(e.metadata_json->>'proposal_id','')::uuid=p.id WHERE e.transaction_id=$1 AND p.proposal_status='MERGED'`, rep.Tx); c > 0 {
					return tearhost.Assert("merge-effects-merged-into", fmt.Sprintf("no proposal merged_into %s", rep.Target))
				}
			}
			if n := a.countWhere(`SELECT count(*) FROM transaction_evidence e JOIN reconciliation_merge_evidence m ON m.original_evidence_id=e.id WHERE e.transaction_id=$1`, rep.Tx); n == 0 {
				if c := a.countWhere(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, rep.Tx); c > 0 {
					return tearhost.Assert("merge-effects-evidence-copied", "no merge_evidence rows for successful merge")
				}
			}
			if n := a.countWhere(`SELECT count(*) FROM transaction_evidence e JOIN reconciliation_merge_evidence m ON m.copied_evidence_id=e.id JOIN reconciliation_merge rm ON rm.id=m.merge_id WHERE rm.source_transaction_id=$1 AND rm.target_transaction_id=$2 AND e.transaction_id=$2`, rep.Tx, rep.Target); n == 0 {
				if c := a.countWhere(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, rep.Tx); c > 0 {
					return tearhost.Assert("merge-effects-evidence-copied", "no copied evidence on target")
				}
			}
			for _, st := range a.requestStatusesFor(rep.Tx) {
				if st == "OPEN" || st == "PENDING_SEND" {
					return tearhost.Assert("merge-effects-request-cancelled", fmt.Sprintf("source request=%s", st))
				}
			}
			if c := a.countWhere(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, rep.Tx); c == 0 {
				return tearhost.Assert("merge-evidence-preserved", "original evidence deleted by merge")
			}
			styp, scur, _, samt, sat, _ := a.txFacts(rep.Tx)
			ttyp, tcur, tstatus, tamt, tat, _ := a.txFacts(rep.Target)
			if styp != ttyp || scur != tcur {
				return tearhost.Assert("merge-same-type-currency", fmt.Sprintf("src %s/%s tgt %s/%s", styp, scur, ttyp, tcur))
			}
			if samt != tamt || diffHours(sat, tat) > 72 {
				if !a.carriedInSourceReview(rep.Tx, rep.Target) {
					return tearhost.Assert("merge-drift-requires-carried", fmt.Sprintf("amt %s->%s dh=%.1f not carried", samt, tamt, diffHours(sat, tat)))
				}
			}
			if tstatus != "CONFIRMED" && tstatus != "NEEDS_REVIEW" {
				return tearhost.Assert("merge-target-eligible", fmt.Sprintf("target status=%s", tstatus))
			}
			if tstatus == "NEEDS_REVIEW" && !a.carriedInSourceReview(rep.Tx, rep.Target) {
				return tearhost.Assert("merge-target-eligible", "NEEDS_REVIEW target not carried")
			}
			if tstatus == "VOIDED" {
				return tearhost.Assert("merge-target-eligible", "voided target accepted")
			}
		}
		if act.Op == "reopen" && rep.Err == "" {
			if act.WasTarget && !act.Foreign {
				return tearhost.Assert("reopen-refuses-merge-target", fmt.Sprintf("live merge target %s reopened successfully", rep.Tx))
			}
			if prev == "VOIDED" {
				return tearhost.Assert("reopen-does-not-revive", "voided revived by reopen")
			}
			if a.countWhere(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, rep.Tx) > 0 {
				return tearhost.Assert("reopen-refuses-salary", "salary transaction reopened")
			}
			if prev == "CONFIRMED" {
				if a.txStatus(rep.Tx) != "NEEDS_REVIEW" {
					return tearhost.Assert("reopen-effects-review", fmt.Sprintf("status=%s", a.txStatus(rep.Tx)))
				}
				openN := a.countWhere(`SELECT count(*) FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND')`, rep.Tx)
				if openN < 1 {
					return tearhost.Assert("reopen-effects-new-open-item", fmt.Sprint(openN))
				}
				if rep.Item != "" {
					kind, missingCat, _ := a.resolvedDecision(rep.Item)
					clear := kind == "AMBIGUOUS_CATEGORY" || kind == "UNKNOWN_MERCHANT" || kind == "TRANSACTION_FACTS_MISSING" || missingCat
					_, _, _, _, _, catID := a.txFacts(rep.Tx)
					if clear && catID != "" {
						return tearhost.Assert("reopen-clears-category", fmt.Sprintf("kind=%s missingCat=%v cat=%s kept", kind, missingCat, catID))
					}
					if !clear && catID == "" {
						if a.countWhere(`SELECT count(*) FROM transaction WHERE id=$1 AND category_id IS NOT NULL`, rep.Tx) == 0 {
							if kind == "POSSIBLE_DUPLICATE" {
								return tearhost.Assert("reopen-clears-category", fmt.Sprintf("kind=%s unexpectedly cleared", kind))
							}
						}
					}
				}
			}
		}
		if act.Op == "reopen" && rep.Err != "" && act.IsTarget && act.Foreign == false && prev == "CONFIRMED" {
			if rep.Err != ErrReopenNotReversible.Error() {
				return tearhost.Assert("reopen-refuses-merge-target", fmt.Sprintf("err=%v status=%s", rep.Err, a.txStatus(rep.Tx)))
			}
			if a.txStatus(rep.Tx) != "CONFIRMED" {
				return tearhost.Assert("reopen-refuses-merge-target", "target tx left CONFIRMED on refused reopen")
			}
		}
		if act.Op == "reopen" && rep.Err != "" && act.WasTarget && !act.Foreign && prev == "CONFIRMED" {
			if rep.Err != ErrReopenNotReversible.Error() {
				return tearhost.Assert("reopen-refuses-merge-target", fmt.Sprintf("err=%v want=%v", rep.Err, ErrReopenNotReversible))
			}
			if a.txStatus(rep.Tx) != "CONFIRMED" {
				return tearhost.Assert("reopen-refuses-merge-target", "merge-target tx left CONFIRMED on refused reopen")
			}
		}
		if act.Op == "reopen" && rep.Err != "" && act.Salary && prev == "CONFIRMED" {
			if a.txStatus(rep.Tx) != "CONFIRMED" {
				return tearhost.Assert("reopen-refuses-salary", "salary tx left CONFIRMED on refused reopen")
			}
		}
		if act.Op == "transfer" && rep.Err == "" {
			var typ, purpose, status string
			_ = a.pool.QueryRow(a.ctx, `SELECT type,purpose,status FROM transaction WHERE id=$1`, rep.Tx).Scan(&typ, &purpose, &status)
			switch act.Kind {
			case "IGNORE":
				if typ != "UNCLASSIFIED" || status != "VOIDED" {
					return tearhost.Assert("transfer-ignore-voids", fmt.Sprintf("type=%s status=%s", typ, status))
				}
				if got := a.proposalStatusFor(rep.Tx); got != "REJECTED" && got != "" {
					return tearhost.Assert("transfer-ignore-proposal-rejected", got)
				}
			case "EXPENSE":
				if prev == "NEEDS_REVIEW" && status == "CONFIRMED" && (typ != "EXPENSE" || purpose != "GENERAL") {
					return tearhost.Assert("transfer-expense-effects", fmt.Sprintf("type=%s purpose=%s", typ, purpose))
				}
			case "OWN_ACCOUNT":
				if prev == "NEEDS_REVIEW" && status == "CONFIRMED" && (typ != "TRANSFER" || purpose != "INTERNAL_TRANSFER") {
					return tearhost.Assert("transfer-own-account-effects", fmt.Sprintf("type=%s purpose=%s", typ, purpose))
				}
			case "ASSET_PURCHASE":
				if prev == "NEEDS_REVIEW" && status == "CONFIRMED" && (typ != "TRANSFER" || purpose != "ASSET_PURCHASE") {
					return tearhost.Assert("transfer-asset-effects", fmt.Sprintf("type=%s purpose=%s", typ, purpose))
				}
			case "INVESTMENT_ACCOUNT":
				if prev == "NEEDS_REVIEW" && status == "CONFIRMED" && (typ != "TRANSFER" || purpose != "INVESTMENT_CONTRIBUTION") {
					return tearhost.Assert("transfer-investment-effects", fmt.Sprintf("type=%s purpose=%s", typ, purpose))
				}
			}
		}
		if act.Op == "resolve-item" && rep.Err == "" && rep.Item != "" {
			if st := a.itemStatus(rep.Item); st != "RESOLVED" {
				return tearhost.Assert("resolve-item-effects", fmt.Sprintf("item=%s", st))
			}
			var sibReqOpen int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_request WHERE transaction_id=$1 AND review_item_id<>$2 AND status IN ('OPEN','PENDING_SEND')`, rep.Tx, rep.Item).Scan(&sibReqOpen)
			if sibReqOpen < 1 {
				return tearhost.Assert("resolve-item-sibling-untouched", "sibling transaction-bound request was closed by item resolve")
			}
		}
	}
	return nil
}

func (a *rdmApp) txKindOf(id string) string {
	var typ string
	_ = a.pool.QueryRow(a.ctx, `SELECT type FROM transaction WHERE id=$1`, id).Scan(&typ)
	return typ
}

func rdrCheck(w *tearhost.World) error {
	a := w.App.(*rdmApp)
	snap := a.txSnapshot()
	for id, status := range snap {
		var voidedAt, confirmedAt bool
		if err := a.pool.QueryRow(a.ctx, `SELECT voided_at IS NOT NULL,confirmed_at IS NOT NULL FROM transaction WHERE id=$1`, id).Scan(&voidedAt, &confirmedAt); err != nil {
			return err
		}
		if status == "VOIDED" && confirmedAt {
			return tearhost.Assert("voided-timestamps", fmt.Sprintf("%s voided with confirmed_at", id))
		}
		if status == "CONFIRMED" && voidedAt {
			return tearhost.Assert("confirmed-timestamps", fmt.Sprintf("%s confirmed with voided_at", id))
		}
		var activeMerges int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, id).Scan(&activeMerges); err != nil {
			return err
		}
		if activeMerges > 0 && status != "VOIDED" {
			return tearhost.Assert("merge-source-voided", fmt.Sprintf("active source %s status=%s", id, status))
		}
	}
	var cyclic int
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge m1 JOIN reconciliation_merge m2 ON m1.source_transaction_id=m2.target_transaction_id AND m1.target_transaction_id=m2.source_transaction_id WHERE m1.household_id=$1 AND m1.status='ACTIVE' AND m2.status='ACTIVE'`, a.household).Scan(&cyclic); err != nil {
		return err
	}
	if cyclic > 0 {
		return tearhost.Assert("merge-acyclic", fmt.Sprintf("%d cyclic pairs", cyclic))
	}
	var dupSource int
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM (SELECT source_transaction_id FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE' GROUP BY source_transaction_id HAVING count(*)>1) s`, a.household).Scan(&dupSource); err != nil {
		return err
	}
	if dupSource > 0 {
		return tearhost.Assert("merge-source-single-active", fmt.Sprintf("%d sources with two active merges", dupSource))
	}
	rows2, err := a.pool.Query(a.ctx, `SELECT source_transaction_id::text FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE'`, a.household)
	if err != nil {
		return err
	}
	defer rows2.Close()
	for rows2.Next() {
		var srcID string
		if err := rows2.Scan(&srcID); err != nil {
			return err
		}
		var st string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM transaction WHERE id=$1`, srcID).Scan(&st)
		if st != "VOIDED" {
			return tearhost.Assert("merge-target-actions-keep-source", fmt.Sprintf("source %s status=%s", srcID, st))
		}
		ps := a.proposalStatusFor(srcID)
		if ps != "" && ps != "MERGED" {
			return tearhost.Assert("merge-target-actions-keep-source", fmt.Sprintf("source %s proposal=%s", srcID, ps))
		}
	}
	return nil
}
