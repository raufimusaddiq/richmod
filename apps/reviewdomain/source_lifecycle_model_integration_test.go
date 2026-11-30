package reviewdomain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type sourceLifecycleModelFixture struct {
	t         *testing.T
	ctx       context.Context
	pool      *pgxpool.Pool
	household string
	user      string
	stamp     int64
}

func newSourceLifecycleModelFixture(t *testing.T) *sourceLifecycleModelFixture {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := &sourceLifecycleModelFixture{t: t, ctx: ctx, pool: pool}
	f.stamp = testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend source lifecycle %d", f.stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-source-%d@example.test", f.stamp)).Scan(&f.user))
	_, err = pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.must(err)
	return f
}

func (f *sourceLifecycleModelFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *sourceLifecycleModelFixture) apply(sourceStatus, documentStatus string, pending, accepted, rejected bool, unique string) (string, string) {
	f.t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	f.must(err)
	defer tx.Rollback(f.ctx)
	var source, attachment, document, transaction string
	f.must(tx.QueryRow(f.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,$4) RETURNING id`, f.household, "ext-"+unique, []byte("payload-"+unique), sourceStatus).Scan(&source))
	f.must(tx.QueryRow(f.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',1024,64,64,$3) RETURNING id`, f.household, []byte("content-"+unique), "storage-"+unique).Scan(&attachment))
	f.must(tx.QueryRow(f.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,$4) RETURNING id`, f.household, source, attachment, documentStatus).Scan(&document))
	if pending {
		_, err := tx.Exec(f.ctx, `INSERT INTO review_item(household_id,source_event_id,document_id,review_type,status,decision) VALUES($1,$2,$3,'DOCUMENT_CLASSIFICATION','OPEN','{"reasonCode":"DOCUMENT_CLASSIFICATION","allowedActions":["IGNORE"]}'::jsonb)`, f.household, source, document)
		f.must(err)
	}
	if accepted {
		f.must(tx.QueryRow(f.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000,'IDR',now(),'Fixture shop',now()) RETURNING id`, f.household).Scan(&transaction))
		_, err := tx.Exec(f.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'RECEIPT')`, transaction, source)
		f.must(err)
	}
	if rejected {
		_, err := tx.Exec(f.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,confidence,proposal_status) VALUES($1,$2,'EXPENSE',1000,now(),0.5,'REJECTED')`, f.household, source)
		f.must(err)
	}
	f.must(RefreshSourceLifecycle(f.ctx, tx, f.household, source))
	var sourceAfter, documentAfter string
	f.must(tx.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&sourceAfter))
	f.must(tx.QueryRow(f.ctx, `SELECT status FROM document WHERE id=$1`, document).Scan(&documentAfter))
	return sourceAfter, documentAfter
}

func TestSourceLifecycleRefreshMatchesBendModel(t *testing.T) {
	f := newSourceLifecycleModelFixture(t)
	raw, err := os.ReadFile(filepath.Join("..", "..", "verify", "bend", "source_lifecycle", "fixture.txt"))
	f.must(err)
	rows := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(rows) != 240 {
		t.Fatalf("fixture has %d rows, want 240", len(rows))
	}
	for i, row := range rows {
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
	}
}

func TestRefreshKeepsFailedSourceFailedWithoutAcceptedEvidence(t *testing.T) {
	f := newSourceLifecycleModelFixture(t)
	cases := []struct {
		name                      string
		pending, accepted, reject bool
		wantSource                string
	}{
		{"rejected proposal", false, false, true, "FAILED"},
		{"open review", true, false, false, "FAILED"},
		{"accepted evidence", false, true, false, "PROCESSED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotSource, _ := f.apply("FAILED", "CLASSIFIED", tc.pending, tc.accepted, tc.reject, fmt.Sprintf("%d-%s", f.stamp, tc.name))
			if gotSource != tc.wantSource {
				t.Fatalf("source after refresh = %s, want %s", gotSource, tc.wantSource)
			}
		})
	}
}

func TestIgnoreFailedSourceStillIgnoresFailedSource(t *testing.T) {
	f := newSourceLifecycleModelFixture(t)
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

func TestIgnoringWealthObservationKeepsDocumentExtractedAndSourceIgnored(t *testing.T) {
	f := newSourceLifecycleModelFixture(t)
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
