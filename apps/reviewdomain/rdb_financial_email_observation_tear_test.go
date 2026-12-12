package reviewdomain

import (
	"fmt"
	"testing"
)

func rdbFECases() []rdbCase {
	rows := feFixtureRows()
	cases := make([]rdbCase, 0, len(rows)+5)
	for i, row := range rows {
		row := row
		cases = append(cases, rdbCase{
			name: fmt.Sprintf("row/%d", i),
			run: func(t *testing.T, app *rdaApp) {
				f := newFEBendFixture(t, app.pool)
				rdbFECase(t, f, row)
			},
		})
	}
	names := rdbTerminalCases(nil)
	for i := range names {
		i := i
		cases = append(cases, rdbCase{
			name: "terminal/" + names[i].name,
			run: func(t *testing.T, app *rdaApp) {
				f := newFEBendFixture(t, app.pool)
				rdbRunTerminalCase(t, f, rdbTerminalCases(f)[i])
			},
		})
	}
	return cases
}

func init() {
	RegisterTear(rdbCaseDef("rdb-fe-observation", rdbFECases(), 100))
}
