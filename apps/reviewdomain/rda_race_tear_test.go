package reviewdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func rdaParallel(fns ...func() error) []error {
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

func rdaCountSuccesses(errs []error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}

func rdaRaceDoubleConfirm(t *testing.T, app *rdaApp) {
	f := newStatusModelFixture(t, "rda race confirm", app)
	tx := f.transaction("NEEDS_REVIEW", "INCOME")
	f.priorMatchReview(tx)
	run := func() error {
		return f.inTx(func(ptx pgx.Tx) error {
			_, err := ConfirmTransactionReview(f.ctx, ptx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: tx, Action: "CONFIRM_REVIEW", ResolveReview: true})
			return err
		})
	}
	errs := rdaParallel(run, run)
	if got := rdaCountSuccesses(errs); got != 1 {
		t.Fatalf("double confirm: %d successes, want 1 (errs %v)", got, errs)
	}
	if got := f.status(tx); got != "CONFIRMED" {
		t.Fatalf("double confirm left status %s", got)
	}
	var resolved int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1 AND status='RESOLVED'`, tx).Scan(&resolved))
	if resolved != 1 {
		t.Fatalf("double confirm resolved %d review items, want 1", resolved)
	}
}

func rdaRaceDoubleMerge(t *testing.T, app *rdaApp) {
	f := newStatusModelFixture(t, "rda race merge", app)
	a, b := f.transaction("NEEDS_REVIEW", "INCOME"), f.transaction("NEEDS_REVIEW", "INCOME")
	item := f.priorMatchReview(a, b)
	run := func() error {
		return f.inTx(func(ptx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, ptx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: a, TargetTransactionID: b, ReviewItemID: item})
			return err
		})
	}
	errs := rdaParallel(run, run)
	if got := rdaCountSuccesses(errs); got != 1 {
		t.Fatalf("double merge: %d successes, want 1 (errs %v)", got, errs)
	}
	rdaAssertMergeShape(t, f, a, b)
}

func rdaRaceCrossMerge(t *testing.T, app *rdaApp) {
	f := newStatusModelFixture(t, "rda race cross merge", app)
	a, b := f.transaction("NEEDS_REVIEW", "INCOME"), f.transaction("NEEDS_REVIEW", "INCOME")
	itemA := f.priorMatchReview(a, b)
	itemB := f.priorMatchReview(b, a)
	ab := func() error {
		return f.inTx(func(ptx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, ptx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: a, TargetTransactionID: b, ReviewItemID: itemA})
			return err
		})
	}
	ba := func() error {
		return f.inTx(func(ptx pgx.Tx) error {
			_, err := MergeDuplicateReview(f.ctx, ptx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: b, TargetTransactionID: a, ReviewItemID: itemB})
			return err
		})
	}
	errs := rdaParallel(ab, ba)
	for _, err := range errs {
		if err != nil && !errors.Is(err, ErrDuplicateTargetInvalid) && !isSerializationError(err) {
			t.Fatalf("cross merge: unexpected error %v", err)
		}
	}
	if got := rdaCountSuccesses(errs); got > 1 {
		t.Fatalf("cross merge: %d successes, want at most 1", got)
	}
	rdaAssertMergeShape(t, f, a, b)
}

func isSerializationError(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		code := pgErr.SQLState()
		return code == "40001" || code == "40P01"
	}
	return false
}

func rdaAssertMergeShape(t *testing.T, f *statusModelFixture, a, b string) {
	var active, cyclic int
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE'`, f.household).Scan(&active))
	if active > 1 {
		t.Fatalf("%d active merges in one household", active)
	}
	f.must(f.pool.QueryRow(f.ctx, `SELECT count(*) FROM reconciliation_merge m1 JOIN reconciliation_merge m2 ON m1.source_transaction_id=m2.target_transaction_id AND m1.target_transaction_id=m2.source_transaction_id WHERE m1.household_id=$1 AND m1.status='ACTIVE' AND m2.status='ACTIVE'`, f.household).Scan(&cyclic))
	if cyclic != 0 {
		t.Fatalf("merge cycle: %d", cyclic)
	}
	if active == 1 {
		var source, target, sourceStatus string
		f.must(f.pool.QueryRow(f.ctx, `SELECT source_transaction_id,target_transaction_id FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE'`, f.household).Scan(&source, &target))
		f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM transaction WHERE id=$1`, source).Scan(&sourceStatus))
		if sourceStatus != "VOIDED" {
			t.Fatalf("active merge source %s has status %s", source, sourceStatus)
		}
		if source != a && source != b {
			t.Fatalf("active merge source %s is not one of the raced rows", source)
		}
		if target == source {
			t.Fatalf("merge %s into itself", source)
		}
	}
}

func rdaRaceCase(name string, t *testing.T, app *rdaApp) {
	switch name {
	case "double-confirm":
		rdaRaceDoubleConfirm(t, app)
	case "double-merge":
		rdaRaceDoubleMerge(t, app)
	case "cross-merge":
		rdaRaceCrossMerge(t, app)
	default:
		t.Fatalf("unknown race case %q", name)
	}
}

func rdaRunRaceNames(t *testing.T, app *rdaApp, name string) {
	names := rdaRaceNames
	if name != "all" {
		names = []string{name}
	}
	for _, n := range names {
		rdaRaceCase(n, t, app)
	}
}

var rdaRaceNames = []string{"double-confirm", "double-merge", "cross-merge"}

func rdaRaceDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:  tearhost.TestInfo{ID: "rda-race", MaxSteps: 1, Hosts: []string{"app"}, Concurrency: 2},
		Open:  rdaOpen,
		Close: rdaClose,
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(rdaRaceNames)+1)
			for _, name := range rdaRaceNames {
				out = append(out, tearhost.Exact(map[string]any{"op": "race", "case": name}, 1))
			}
			out = append(out, tearhost.Exact(map[string]any{"op": "race", "case": "all"}, 8))
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a rdaAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			app := w.App.(*rdaApp)
			if err := rdaRun(func(t *testing.T) { rdaRunRaceNames(t, app, a.Case) }); err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return raw, nil
		},
		Round: func(w *tearhost.World, actions []tearhost.Raw) ([]tearhost.Raw, error) {
			app := w.App.(*rdaApp)
			results := make([]tearhost.Raw, len(actions))
			errs := make([]error, len(actions))
			var wg sync.WaitGroup
			for i, raw := range actions {
				wg.Add(1)
				go func(i int, raw tearhost.Raw) {
					defer wg.Done()
					var a rdaAction
					if err := json.Unmarshal(raw, &a); err != nil {
						errs[i] = err
						return
					}
					results[i] = raw
					errs[i] = rdaRun(func(t *testing.T) { rdaRunRaceNames(t, app, a.Case) })
				}(i, raw)
			}
			wg.Wait()
			for _, err := range errs {
				if err != nil {
					return nil, err
				}
			}
			for _, raw := range actions {
				w.Send("app", raw)
			}
			for i := range results {
				if results[i] == nil {
					results[i] = tearhost.Raw(fmt.Sprintf(`{"case":%q}`, "round"))
				}
			}
			return results, nil
		},
	}
}

func init() {
	RegisterTear(rdaRaceDef())
}
