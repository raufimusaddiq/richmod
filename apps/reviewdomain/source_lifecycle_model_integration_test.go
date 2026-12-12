package reviewdomain

import (
	"context"
	"fmt"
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

func newSourceLifecycleModelFixture(t *testing.T, pool *pgxpool.Pool) *sourceLifecycleModelFixture {
	t.Helper()
	ctx := context.Background()
	f := &sourceLifecycleModelFixture{t: t, ctx: ctx, pool: pool}
	f.stamp = testsupport.UniqueStamp()
	f.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("bend source lifecycle %d", f.stamp)).Scan(&f.household))
	f.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, fmt.Sprintf("bend-source-%d@example.test", f.stamp)).Scan(&f.user))
	_, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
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
