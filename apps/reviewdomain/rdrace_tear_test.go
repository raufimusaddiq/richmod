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

type rdrcAction struct {
	Op      string `json:"op"`
	Variant string `json:"variant"`
}

type rdrcReply struct {
	Op      string   `json:"op"`
	Variant string   `json:"variant"`
	Success []string `json:"success"`
	Errs    []string `json:"errs"`
}

func init() {
	RegisterTear(rdrcDef())
}

func rdrcDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-race",
			Description: "concurrent confirm, merge, cross-merge, dispute resolve on same review",
			MaxSteps:    6,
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
			return []tearhost.Choice{
				tearhost.Generated("race", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("race")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GElement("double-confirm", "double-merge", "cross-merge", "confirm-reject", "confirm-merge", "reject-merge", "dispute-double-resolve")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rdrcRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rdrcRound,
		Check: rdrcCheck,
	}
}

func rdrcErrKind(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrAlreadyResolved) {
		return "already-resolved"
	}
	if errors.Is(err, ErrDuplicateTargetInvalid) {
		return "target-invalid"
	}
	if errors.Is(err, ErrAlreadyMerged) {
		return "already-merged"
	}
	if errors.Is(err, ErrReopenNotReversible) {
		return "not-reversible"
	}
	msg := err.Error()
	if strings.Contains(msg, "40001") || strings.Contains(msg, "40P01") || strings.Contains(msg, "deadlock") || strings.Contains(msg, "serialization") {
		return "serialization"
	}
	return "other"
}

func rdrcRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rdmApp)
	acts := make([]rdrcAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	type res struct {
		reply rdrcReply
		err   error
	}
	results := make([]res, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i].reply, results[i].err = rdrcDo(w, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range results {
		if results[i].err != nil {
			return nil, results[i].err
		}
	}
	out := make([]tearhost.Raw, len(results))
	for i, r := range results {
		out[i], _ = json.Marshal(r.reply)
	}
	_ = a
	return out, nil
}

func rdrcDo(w *tearhost.World, act rdrcAction) (rdrcReply, error) {
	a := w.App.(*rdmApp)
	now := time.Now().UTC()
	rep := rdrcReply{Op: act.Op, Variant: act.Variant}
	runParallel := func(fns ...func() error) []error {
		errs := make([]error, len(fns))
		var wg sync.WaitGroup
		for i, fn := range fns {
			wg.Add(1)
			go func(i int, fn func() error) {
				defer wg.Done()
				errs[i] = fn()
			}(i, fn)
		}
		wg.Wait()
		return errs
	}
	record := func(errs []error) {
		for i, err := range errs {
			if err == nil {
				rep.Success = append(rep.Success, fmt.Sprint(i))
			} else {
				rep.Errs = append(rep.Errs, rdrcErrKind(err))
			}
		}
	}
	switch act.Variant {
	case "double-confirm":
		txID := a.seedTx(a.household, "INCOME", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, rdmPriorDecision(), true)
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, txID).Scan(&itemID)
		run := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID, ReviewItemID: itemID, Action: "CONFIRM_REVIEW", ResolveReview: true})
				return err
			})
		}
		errs := runParallel(run, run)
		record(errs)
		if len(rep.Success) != 1 {
			return rep, tearhost.Assert("race-double-confirm-once", fmt.Sprintf("successes=%d errs=%v", len(rep.Success), rep.Errs))
		}
		if a.txStatus(txID) != "CONFIRMED" {
			return rep, tearhost.Assert("race-double-confirm-status", a.txStatus(txID))
		}
		if n := a.countWhere(`SELECT count(*) FROM review_item WHERE transaction_id=$1 AND status='RESOLVED'`, txID); n != 1 {
			return rep, tearhost.Assert("race-double-confirm-resolved-once", fmt.Sprint(n))
		}
	case "double-merge":
		src := a.seedTx(a.household, "INCOME", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		tgt := a.seedTx(a.household, "INCOME", "CONFIRMED", "ACCEPTED", 10000, now, "", "", `{"date_known":true}`, "", false)
		decision := rdmPriorDecision(tgt)
		a.exec(`UPDATE review_item SET decision=$2::jsonb WHERE transaction_id=$1`, src, decision)
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		run := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: src, TargetTransactionID: tgt, ReviewItemID: itemID})
				return err
			})
		}
		errs := runParallel(run, run)
		record(errs)
		if len(rep.Success) != 1 {
			return rep, tearhost.Assert("race-double-merge-once", fmt.Sprintf("successes=%d errs=%v", len(rep.Success), rep.Errs))
		}
		if err := rdrcAssertMergeShape(a, src, tgt); err != nil {
			return rep, err
		}
	case "cross-merge":
		xa := a.seedTx(a.household, "INCOME", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		xb := a.seedTx(a.household, "INCOME", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		a.exec(`UPDATE review_item SET decision=$2::jsonb WHERE transaction_id=$1`, xa, rdmPriorDecision(xb))
		a.exec(`UPDATE review_item SET decision=$2::jsonb WHERE transaction_id=$1`, xb, rdmPriorDecision(xa))
		var itemA, itemB string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, xa).Scan(&itemA)
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, xb).Scan(&itemB)
		ab := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: xa, TargetTransactionID: xb, ReviewItemID: itemA})
				return err
			})
		}
		ba := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: xb, TargetTransactionID: xa, ReviewItemID: itemB})
				return err
			})
		}
		errs := runParallel(ab, ba)
		record(errs)
		for _, err := range errs {
			if err != nil && rdrcErrKind(err) != "target-invalid" && rdrcErrKind(err) != "already-merged" && rdrcErrKind(err) != "serialization" && rdrcErrKind(err) != "other" {
				return rep, tearhost.Assert("race-cross-merge-errors", err.Error())
			}
			if err != nil && rdrcErrKind(err) == "other" && !strings.Contains(err.Error(), "23514") && !strings.Contains(err.Error(), "23505") {
				return rep, tearhost.Assert("race-cross-merge-errors", err.Error())
			}
		}
		if len(rep.Success) > 1 {
			return rep, tearhost.Assert("race-cross-merge-at-most-one", fmt.Sprint(len(rep.Success)))
		}
		if err := rdrcAssertMergeShape(a, xa, xb); err != nil {
			return rep, err
		}
	case "confirm-reject":
		txID := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, txID).Scan(&itemID)
		conf := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID, ReviewItemID: itemID, Action: "CONFIRM_REVIEW", CategorySupplied: true, CategoryID: a.category, ResolveReview: true})
				return err
			})
		}
		rej := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				return RejectTransactionReview(a.ctx, tx, RejectCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID, ReviewItemID: itemID, Action: "REJECT_REVIEW"})
			})
		}
		errs := runParallel(conf, rej)
		record(errs)
		if len(rep.Success) != 1 {
			return rep, tearhost.Assert("race-confirm-reject-once", fmt.Sprintf("successes=%d errs=%v", len(rep.Success), rep.Errs))
		}
		final := a.txStatus(txID)
		if final != "CONFIRMED" && final != "VOIDED" {
			return rep, tearhost.Assert("race-confirm-reject-final", final)
		}
		var resolved int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1 AND status='RESOLVED'`, txID).Scan(&resolved)
		if resolved != 1 {
			return rep, tearhost.Assert("race-confirm-reject-resolved-once", fmt.Sprint(resolved))
		}
		ps := a.proposalStatusFor(txID)
		if final == "CONFIRMED" && ps == "REJECTED" {
			return rep, tearhost.Assert("race-confirm-reject-proposal-agrees", fmt.Sprintf("tx=%s proposal=%s", final, ps))
		}
		if final == "VOIDED" && ps == "ACCEPTED" {
			return rep, tearhost.Assert("race-confirm-reject-proposal-agrees", fmt.Sprintf("tx=%s proposal=%s", final, ps))
		}
	case "confirm-merge":
		src := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		tgt := a.seedTx(a.household, "EXPENSE", "CONFIRMED", "ACCEPTED", 10000, now, "", "", `{"date_known":true}`, "", false)
		a.exec(`UPDATE review_item SET decision=$2::jsonb WHERE transaction_id=$1`, src, rdmPriorDecision(tgt))
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		conf := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: src, ReviewItemID: itemID, Action: "CONFIRM_REVIEW", CategorySupplied: true, CategoryID: a.category, ResolveReview: true})
				return err
			})
		}
		mer := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: src, TargetTransactionID: tgt, ReviewItemID: itemID})
				return err
			})
		}
		errs := runParallel(conf, mer)
		record(errs)
		if len(rep.Success) != 1 {
			return rep, tearhost.Assert("race-confirm-merge-once", fmt.Sprintf("successes=%d errs=%v", len(rep.Success), rep.Errs))
		}
		final := a.txStatus(src)
		ps := a.proposalStatusFor(src)
		if errs[0] == nil && final != "CONFIRMED" {
			return rep, tearhost.Assert("race-confirm-merge-final", fmt.Sprintf("confirm won status=%s", final))
		}
		if errs[1] == nil && final != "VOIDED" {
			return rep, tearhost.Assert("race-confirm-merge-final", fmt.Sprintf("merge won status=%s", final))
		}
		if final == "CONFIRMED" && ps == "MERGED" {
			return rep, tearhost.Assert("race-confirm-merge-proposal-agrees", fmt.Sprintf("tx=%s proposal=%s", final, ps))
		}
		if final == "VOIDED" && ps == "ACCEPTED" {
			return rep, tearhost.Assert("race-confirm-merge-proposal-agrees", fmt.Sprintf("tx=%s proposal=%s", final, ps))
		}
		if err := rdrcAssertMergeShape(a, src, tgt); err != nil {
			return rep, err
		}
	case "reject-merge":
		src := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		tgt := a.seedTx(a.household, "EXPENSE", "CONFIRMED", "ACCEPTED", 10000, now, "", "", `{"date_known":true}`, "", false)
		a.exec(`UPDATE review_item SET decision=$2::jsonb WHERE transaction_id=$1`, src, rdmPriorDecision(tgt))
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		rej := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				return RejectTransactionReview(a.ctx, tx, RejectCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: src, ReviewItemID: itemID, Action: "REJECT_REVIEW"})
			})
		}
		mer := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				_, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: src, TargetTransactionID: tgt, ReviewItemID: itemID})
				return err
			})
		}
		errs := runParallel(rej, mer)
		record(errs)
		if len(rep.Success) != 1 {
			return rep, tearhost.Assert("race-reject-merge-once", fmt.Sprintf("successes=%d errs=%v", len(rep.Success), rep.Errs))
		}
		final := a.txStatus(src)
		ps := a.proposalStatusFor(src)
		if errs[0] == nil && (final != "VOIDED" || ps == "MERGED") {
			return rep, tearhost.Assert("race-reject-merge-final", fmt.Sprintf("reject won status=%s proposal=%s", final, ps))
		}
		if errs[1] == nil && (final != "VOIDED" || ps == "REJECTED") {
			return rep, tearhost.Assert("race-reject-merge-final", fmt.Sprintf("merge won status=%s proposal=%s", final, ps))
		}
		if err := rdrcAssertMergeShape(a, src, tgt); err != nil {
			return rep, err
		}
	case "dispute-double-resolve":
		f := rdxSeedDispute(a, rdxAction{Rows: 1, Kind: "EXPENSE"})
		staged, item, req, err := rdxStageForRace(a, f)
		if err != nil {
			return rep, tearhost.Assert("race-dispute-stage", err.Error())
		}
		run := func() error {
			return a.inTx(func(tx pgx.Tx) error {
				return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: req}, true)
			})
		}
		errs := runParallel(run, run)
		record(errs)
		if len(rep.Success) != 1 {
			return rep, tearhost.Assert("race-dispute-once", fmt.Sprintf("successes=%d errs=%v", len(rep.Success), rep.Errs))
		}
		if a.txStatus(staged.TransactionID) != "CONFIRMED" {
			return rep, tearhost.Assert("race-dispute-status", a.txStatus(staged.TransactionID))
		}
		if n := a.countWhere(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household); n != 2 {
			return rep, tearhost.Assert("race-dispute-confirmed-count", fmt.Sprint(n))
		}
	}
	return rep, nil
}

func rdrcAssertMergeShape(a *rdmApp, x, y string) error {
	active := a.countWhere(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE' AND (source_transaction_id IN ($2,$3) OR target_transaction_id IN ($2,$3))`, a.household, x, y)
	if active > 1 {
		return tearhost.Assert("race-merge-shape", fmt.Sprintf("%d active merges for pair", active))
	}
	cyclic := a.countWhere(`SELECT count(*) FROM reconciliation_merge m1 JOIN reconciliation_merge m2 ON m1.source_transaction_id=m2.target_transaction_id AND m1.target_transaction_id=m2.source_transaction_id WHERE m1.household_id=$1 AND m1.status='ACTIVE' AND m2.status='ACTIVE'`, a.household)
	if cyclic != 0 {
		return tearhost.Assert("race-merge-acyclic", fmt.Sprint(cyclic))
	}
	if active == 1 {
		var source string
		_ = a.pool.QueryRow(a.ctx, `SELECT source_transaction_id::text FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE' AND source_transaction_id IN ($2,$3) LIMIT 1`, a.household, x, y).Scan(&source)
		if source != "" && a.txStatus(source) != "VOIDED" {
			return tearhost.Assert("race-merge-source-voided", a.txStatus(source))
		}
	}
	return nil
}

func rdrcCheck(w *tearhost.World) error {
	a := w.App.(*rdmApp)
	snap := a.txSnapshot()
	for id, status := range snap {
		var active int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND source_transaction_id=$2 AND status='ACTIVE'`, a.household, id).Scan(&active); err != nil {
			return err
		}
		if active > 0 && status != "VOIDED" {
			return tearhost.Assert("merge-source-voided", fmt.Sprintf("%s status=%s", id, status))
		}
	}
	var cyclic int
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM reconciliation_merge m1 JOIN reconciliation_merge m2 ON m1.source_transaction_id=m2.target_transaction_id AND m1.target_transaction_id=m2.source_transaction_id WHERE m1.household_id=$1 AND m1.status='ACTIVE' AND m2.status='ACTIVE'`, a.household).Scan(&cyclic); err != nil {
		return err
	}
	if cyclic > 0 {
		return tearhost.Assert("merge-acyclic", fmt.Sprint(cyclic))
	}
	return nil
}
