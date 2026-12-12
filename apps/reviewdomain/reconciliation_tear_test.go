package reviewdomain

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func rdaReconciliationCases() []rdaCase {
	var cases []rdaCase
	for _, line := range rdaLines("reconciliation", "events.txt") {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			panic(fmt.Sprintf("malformed event line %q", line))
		}
		name, pre, want := fields[0], fields[1], fields[2]
		if strings.HasPrefix(name, "process") {
			continue
		}
		cases = append(cases, rdaCase{"events/" + name, func(t *testing.T, app *rdaApp) {
			f := newRFixture(t, app)
			f.materialise(parseRWorld(t, pre))
			f.apply(eventName(name))
			if got := f.snapshot(); got != want {
				t.Fatalf("%s: sql=%q bend=%q", name, got, want)
			}
		}})
	}
	for _, line := range rdaLines("reconciliation", "sequences.txt") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			panic(fmt.Sprintf("malformed sequence line %q", line))
		}
		id, pre, steps := fields[0], fields[1], fields[2:]
		cases = append(cases, rdaCase{"sequences/" + id, func(t *testing.T, app *rdaApp) {
			f := newRFixture(t, app)
			f.materialise(parseRWorld(t, pre))
			for _, step := range steps {
				parts := strings.SplitN(step, ">", 2)
				if len(parts) != 2 {
					t.Fatalf("malformed step %q", step)
				}
				f.apply(parts[0])
				if got := f.snapshot(); got != parts[1] {
					t.Fatalf("%s after %s: sql=%q bend=%q", id, parts[0], got, parts[1])
				}
			}
		}})
	}
	now := time.Now().UTC().Truncate(time.Second)
	seed := func(t *testing.T, app *rdaApp, hh string, at time.Time, merchant string) {
		if _, err := app.pool.Exec(app.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',10000,'IDR',$2,$3,now())`, hh, at, merchant); err != nil {
			t.Fatal(err)
		}
	}
	matchCases := []struct {
		name string
		run  func(t *testing.T, app *rdaApp, hh string)
		want string
	}{
		{"create", func(*testing.T, *rdaApp, string) {}, "create"},
		{"merge", func(t *testing.T, app *rdaApp, hh string) { seed(t, app, hh, now, "Toko A") }, "merge"},
		{"weak", func(t *testing.T, app *rdaApp, hh string) { seed(t, app, hh, now.Add(-30*time.Hour), "Toko A") }, "review"},
		{"ambiguous", func(t *testing.T, app *rdaApp, hh string) {
			seed(t, app, hh, now, "Toko A")
			seed(t, app, hh, now.Add(-30*time.Minute), "Toko A")
		}, "ambiguous"},
	}
	for _, tc := range matchCases {
		tc := tc
		cases = append(cases, rdaCase{"match/" + tc.name, func(t *testing.T, app *rdaApp) {
			stamp := testsupport.UniqueStamp()
			var hh string
			if err := app.pool.QueryRow(app.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend match %d", stamp)).Scan(&hh); err != nil {
				t.Fatal(err)
			}
			tc.run(t, app, hh)
			matches, err := FindLedgerMatches(app.ctx, app.pool, LedgerMatchQuery{HouseholdID: hh, Type: "EXPENSE", AmountIDR: "10000", At: now, Merchant: "Toko A"})
			if err != nil {
				t.Fatal(err)
			}
			got := "create"
			if strong := StrongLedgerMatch(matches); strong != nil {
				got = "merge"
			} else if len(matches) > 1 {
				got = "ambiguous"
			} else if len(matches) == 1 {
				got = "review"
			}
			if got != tc.want {
				t.Fatalf("%s: decision=%q want %q (matches=%d)", tc.name, got, tc.want, len(matches))
			}
		}})
	}
	return cases
}

func init() {
	RegisterTear(rdaGoldenDef("rda-reconciliation", rdaReconciliationCases(), 4))
}
