package reviewdomain

import (
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func rdbSourceLifecycleRows() []string {
	raw, err := testsupport.ReadGolden("source_lifecycle", "fixture.txt")
	if err != nil {
		panic(err)
	}
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(rows) != 240 {
		panic(fmt.Sprintf("fixture has %d rows, want 240", len(rows)))
	}
	return rows
}

func rdbSourceLifecycleCases() []rdbCase {
	rows := rdbSourceLifecycleRows()
	cases := make([]rdbCase, 0, len(rows)+4)
	for i, row := range rows {
		i, row := i, row
		cases = append(cases, rdbCase{
			name: fmt.Sprintf("row/%d", i),
			run: func(t *testing.T, app *rdaApp) {
				f := newSourceLifecycleModelFixture(t, app.pool)
				fields := strings.Fields(row)
				if len(fields) != 7 {
					t.Fatalf("bad fixture row %q", row)
				}
				gotSource, gotDocument := f.apply(fields[0], fields[1], fields[2] == "true", fields[3] == "true", fields[4] == "true", fmt.Sprintf("%d-%d", f.stamp, i))
				if gotSource != fields[5] || gotDocument != fields[6] {
					t.Errorf("%s: database (%s,%s), Bend (%s,%s)", row, gotSource, gotDocument, fields[5], fields[6])
				}
				if gotSource == "IGNORED" && gotDocument == "NEEDS_REVIEW" {
					t.Errorf("%s: ignored source has a NEEDS_REVIEW document", row)
				}
			},
		})
	}
	extra := []struct {
		name                      string
		pending, accepted, reject bool
		wantSource                string
	}{
		{"refresh/rejected-proposal", false, false, true, "FAILED"},
		{"refresh/open-review", true, false, false, "FAILED"},
		{"refresh/accepted-evidence", false, true, false, "PROCESSED"},
	}
	for _, tc := range extra {
		tc := tc
		cases = append(cases, rdbCase{
			name: tc.name,
			run: func(t *testing.T, app *rdaApp) {
				f := newSourceLifecycleModelFixture(t, app.pool)
				gotSource, _ := f.apply("FAILED", "CLASSIFIED", tc.pending, tc.accepted, tc.reject, fmt.Sprintf("%d-%s", f.stamp, tc.name))
				if gotSource != tc.wantSource {
					t.Fatalf("source after refresh = %s, want %s", gotSource, tc.wantSource)
				}
			},
		})
	}
	cases = append(cases, rdbCase{"ignore/ignore-failed-source", rdbIgnoreFailedSourceCase})
	cases = append(cases, rdbCase{"ignore/ignoring-wealth-observation", rdbIgnoringWealthObservationCase})
	return cases
}

func rdbIgnoreFailedSourceCase(t *testing.T, app *rdaApp) {
	f := newSourceLifecycleModelFixture(t, app.pool)
	var source string
	f.must(f.pool.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'FAILED') RETURNING id`, f.household, fmt.Sprintf("ext-%d-ignore", f.stamp), []byte(fmt.Sprintf("payload-%d-ignore", f.stamp))).Scan(&source))
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	ignored, err := IgnoreFailedSource(f.ctx, tx, f.household, source)
	f.must(err)
	if !ignored {
		t.Fatal("IgnoreFailedSource did not change the failed source")
	}
	f.must(tx.Commit(f.ctx))
	var status string
	f.must(f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&status))
	if status != "IGNORED" {
		t.Fatalf("source after IgnoreFailedSource = %s, want IGNORED", status)
	}
}

func rdbIgnoringWealthObservationCase(t *testing.T, app *rdaApp) {
	f := newSourceLifecycleModelFixture(t, app.pool)
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	unique := fmt.Sprintf("%d-wealth", f.stamp)
	var source, attachment, document, observation, item string
	f.must(tx.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.household, "ext-"+unique, []byte("payload-"+unique)).Scan(&source))
	f.must(tx.QueryRow(f.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, f.household, []byte("content-"+unique), "storage-"+unique).Scan(&attachment))
	f.must(tx.QueryRow(f.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'WEALTH_OBSERVATION','NEEDS_REVIEW') RETURNING id`, f.household, source, attachment).Scan(&document))
	f.must(tx.QueryRow(f.ctx, `INSERT INTO wealth_observation(household_id,document_id,institution,account_hint,observed_value_idr,status) VALUES($1,$2,'Fixture Bank','Savings',1000,'PENDING') RETURNING id`, f.household, document).Scan(&observation))
	f.must(tx.QueryRow(f.ctx, `INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN','{"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","allowedActions":["IGNORE"]}'::jsonb) RETURNING id`, f.household, observation).Scan(&item))
	f.must(IgnoreReviewItem(f.ctx, tx, IgnoreCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: item}))
	f.must(tx.Commit(f.ctx))
	var sourceStatus, documentStatus string
	f.must(f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&sourceStatus))
	f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM document WHERE id=$1`, document).Scan(&documentStatus))
	if sourceStatus != "IGNORED" || documentStatus != "EXTRACTED" {
		t.Fatalf("after ignoring the wealth observation: source %s document %s, want source IGNORED document EXTRACTED", sourceStatus, documentStatus)
	}
}

func init() {
	RegisterTear(rdbCaseDef("rdb-source-lifecycle", rdbSourceLifecycleCases(), 60))
}
