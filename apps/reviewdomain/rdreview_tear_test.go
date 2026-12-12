package reviewdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
}

type rdrReply struct {
	Op     string `json:"op"`
	Status string `json:"status,omitempty"`
	Err    string `json:"err,omitempty"`
	Tx     string `json:"tx,omitempty"`
	Target string `json:"target,omitempty"`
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
					tearhost.GenField{Name: "offsetH", Gen: tearhost.GInt(0, 2)},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GElement("Toko A", "Toko B", "")},
					tearhost.GenField{Name: "dateKnown", Gen: tearhost.GBool()},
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
				), 3),
				tearhost.Generated("reopen", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reopen")},
					tearhost.GenField{Name: "subject", Gen: idx},
					tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
				), 2),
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
	return a.seedTx(hh, typ, "NEEDS_REVIEW", "NEEDS_REVIEW", amt, at, act.Merchant, "", meta, "", true)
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
		return rdrReply{Op: act.Op, Status: "NEEDS_REVIEW", Tx: id}, nil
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
		return rdrReply{Op: act.Op, Status: st, Err: errString(err), Tx: id}, nil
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
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id}, nil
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
		if act.Carried == "foreign" {
			targetID = a.foreignHH
			_ = targetID
			targetID = a.insertTx(a.foreignHH, "EXPENSE", "CONFIRMED", 10000, time.Now().UTC(), "Foreign shop", "")
		}
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: hh, ActorUserID: actor, TransactionID: src, TargetTransactionID: targetID, ReviewItemID: itemID})
			return err
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(src), Err: errString(err), Tx: src, Target: targetID}, nil
	case "reopen":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		if a.txStatus(id) == "CONFIRMED" && a.countWhere(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, id) == 0 && act.Foreign == false {
			func() {
				defer func() { _ = recover() }()
				a.insertSalaryEvent(a.household, id, "2026-03", "CONFIRMED")
			}()
		}
		var itemID string
		func() {
			defer func() { _ = recover() }()
			if a.txStatus(id) == "CONFIRMED" && act.Foreign == false {
				_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status='RESOLVED' ORDER BY resolved_at DESC LIMIT 1`, id).Scan(&itemID)
				if itemID == "" {
					itemID = a.insertItemTx(a.household, id, "")
					a.exec(`UPDATE review_item SET status='RESOLVED',resolution_action='CONFIRM_REVIEW',resolved_at=now() WHERE id=$1`, itemID)
				}
			}
		}()
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status='RESOLVED' ORDER BY resolved_at DESC NULLS LAST, created_at DESC LIMIT 1`, id).Scan(&itemID)
		if itemID == "" {
			_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		}
		var newID string
		err := a.inTx(func(tx pgx.Tx) error {
			var err error
			newID, err = ReopenReview(a.ctx, tx, ReopenCommand{HouseholdID: hh, ActorUserID: actor, ReviewItemID: itemID})
			return err
		})
		_ = newID
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id}, nil
	case "resolve-item":
		id := a.txAt(act.Subject)
		if id == "" {
			return rdrReply{Op: act.Op}, nil
		}
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		target := id
		if itemID == "" {
			_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status='RESOLVED' ORDER BY created_at DESC LIMIT 1`, id).Scan(&itemID)
		}
		err := a.inTx(func(tx pgx.Tx) error {
			return ResolveByID(a.ctx, tx, Command{HouseholdID: a.household, ActorUserID: a.user, ReviewItemID: itemID, SubjectID: target, Action: "CONFIRM_REVIEW"})
		})
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id}, nil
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
		_ = merch
		matches, err := FindLedgerMatches(a.ctx, a.pool, LedgerMatchQuery{HouseholdID: a.household, Type: typ, AmountIDR: amt, At: at, Merchant: act.Merchant})
		if err != nil {
			return rdrReply{Op: act.Op, Err: errString(err), Tx: id}, nil
		}
		for _, m := range matches {
			if m.ID == a.foreignHH {
				return rdrReply{}, tearhost.Assert("ledger-household-scoped", "foreign match returned")
			}
			var mhh string
			if err := a.pool.QueryRow(a.ctx, `SELECT household_id::text FROM transaction WHERE id=$1`, m.ID).Scan(&mhh); err == nil && mhh != a.household {
				return rdrReply{}, tearhost.Assert("ledger-household-scoped", "match from another household")
			}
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
		return rdrReply{Op: act.Op, Status: a.txStatus(id), Err: errString(err), Tx: id}, nil
	}
	return rdrReply{Op: act.Op}, nil
}

func rdrCheckRound(a *rdmApp, acts []rdrAction, results []rdrResult, before map[string]string) error {
	for i, r := range results {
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
		}
		if act.Op == "reject" && rep.Err == "" && prev != "NEEDS_REVIEW" {
			return tearhost.Assert("reject-only-from-review", fmt.Sprintf("reject moved %s %s->%s", rep.Tx, prev, a.txStatus(rep.Tx)))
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
		}
		if act.Op == "reopen" && rep.Err == "" {
			if prev == "VOIDED" {
				return tearhost.Assert("reopen-does-not-revive", "voided revived by reopen")
			}
			if a.countWhere(`SELECT count(*) FROM salary_event WHERE transaction_id=$1`, rep.Tx) > 0 {
				return tearhost.Assert("reopen-refuses-salary", "salary transaction reopened")
			}
		}
		if act.Op == "transfer" && rep.Err == "" {
			var typ string
			_ = a.pool.QueryRow(a.ctx, `SELECT type FROM transaction WHERE id=$1`, rep.Tx).Scan(&typ)
			if act.Kind == "IGNORE" && typ != "UNCLASSIFIED" && a.txStatus(rep.Tx) != "VOIDED" {
				return tearhost.Assert("transfer-ignore-voids", "IGNORE did not void")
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
		var evCount int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1`, id).Scan(&evCount); err != nil {
			return err
		}
		_ = evCount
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
	return nil
}

var _ = errors.Is
var _ = strings.Contains
