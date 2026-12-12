package reviewdomain

import (
	"fmt"

	"github.com/jackc/pgx/v5"
)

func rdcLifecycleCases() []rdcCase {
	return []rdcCase{
		{"confirm-without-resolve-keeps-review-open", func(t *rdcT, app *rdaApp) {
			f := rdcNewFixture(t, app)
			category := f.id(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan','food') RETURNING id`, f.household)
			transaction := f.id(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',7500,'IDR',now()) RETURNING id`, f.household)
			item := f.id(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN','{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, f.household, transaction)
			f.inTx(func(tx pgx.Tx) error {
				_, err := ConfirmTransactionReview(f.ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: transaction, CategorySupplied: true, CategoryID: category})
				return err
			})
			var transactionStatus, itemStatus string
			f.must(f.pool.QueryRow(f.ctx, `SELECT t.status,ri.status FROM transaction t JOIN review_item ri ON ri.transaction_id=t.id WHERE ri.id=$1`, item).Scan(&transactionStatus, &itemStatus))
			if transactionStatus != "CONFIRMED" || itemStatus != "OPEN" {
				t.Fatalf("partial confirm left transaction=%s review=%s, want CONFIRMED with the review still OPEN", transactionStatus, itemStatus)
			}
			f.inTx(func(tx pgx.Tx) error {
				return ResolveByID(f.ctx, tx, Command{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: item, SubjectID: transaction, Action: "CONFIRM_REVIEW"})
			})
			f.must(f.pool.QueryRow(f.ctx, `SELECT status FROM review_item WHERE id=$1`, item).Scan(&itemStatus))
			if itemStatus != "RESOLVED" {
				t.Fatalf("resolving the item afterwards left review %s, want RESOLVED", itemStatus)
			}
		}},
		{"document-ignore-settles-document-and-source", func(t *rdcT, app *rdaApp) {
			f := rdcSeedMergedScreenshot(t, app.ctx, app.pool, "ignore-document")
			_, err := app.pool.Exec(app.ctx, `DELETE FROM transaction_evidence WHERE id=$1`, f.evidence)
			if err != nil {
				t.Fatal(err)
			}
			_, err = app.pool.Exec(app.ctx, `DELETE FROM transaction_proposal WHERE id=$1`, f.proposal)
			if err != nil {
				t.Fatal(err)
			}
			_, err = app.pool.Exec(app.ctx, `UPDATE document SET status='NEEDS_REVIEW' WHERE id=$1`, f.document)
			if err != nil {
				t.Fatal(err)
			}
			_, err = app.pool.Exec(app.ctx, `UPDATE source_event SET processing_status='NEEDS_REVIEW' WHERE id=$1`, f.source)
			if err != nil {
				t.Fatal(err)
			}
			var item string
			err = app.pool.QueryRow(app.ctx, `INSERT INTO review_item(household_id,document_id,source_event_id,review_type,status,decision)
				VALUES($1,$2,$3,'DOCUMENT_EXTRACTION_LOW_CONFIDENCE','OPEN',$4::jsonb) RETURNING id::text`,
				f.household, f.document, f.source, `{"version":1,"reasonCode":"LOW_CONFIDENCE_EXTRACTION","allowedActions":["REPROCESS_DOCUMENT","IGNORE"]}`).Scan(&item)
			if err != nil {
				t.Fatal(err)
			}
			tx, err := app.pool.Begin(app.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(app.ctx)
			result, err := ResolveDocumentReview(app.ctx, tx, DocumentReviewCommand{HouseholdID: f.household, UserID: f.user, ReviewItemID: item, DocumentID: f.document, ActorType: "USER", Action: "IGNORE"})
			if err != nil {
				t.Fatalf("ignore failed: %v", err)
			}
			if err := tx.Commit(app.ctx); err != nil {
				t.Fatal(err)
			}
			if result.SourceEventID != f.source {
				t.Fatalf("source event %s; want %s", result.SourceEventID, f.source)
			}
			var itemStatus, resolution, documentStatus, sourceStatus string
			err = app.pool.QueryRow(app.ctx, `SELECT ri.status,ri.resolution_action,d.status,s.processing_status FROM review_item ri
				JOIN document d ON d.id=ri.document_id JOIN source_event s ON s.id=d.source_event_id WHERE ri.id=$1`, item).Scan(&itemStatus, &resolution, &documentStatus, &sourceStatus)
			if err != nil {
				t.Fatal(err)
			}
			if itemStatus != "RESOLVED" || resolution != "IGNORE" || documentStatus != "EXTRACTED" || sourceStatus != "IGNORED" {
				t.Fatalf("item=%s/%s document=%s source=%s; want RESOLVED/IGNORE EXTRACTED IGNORED", itemStatus, resolution, documentStatus, sourceStatus)
			}
		}},
		{"financial-email-ignore-settles-lifecycle", func(t *rdcT, app *rdaApp) {
			for _, tt := range []struct{ sibling, want string }{{"", "IGNORED"}, {"APPLIED", "PROCESSED"}, {"REVIEW", "NEEDS_REVIEW"}} {
				tt := tt
				rdcSub(t, "sibling "+tt.sibling, func(t *rdcT) {
					f := rdcNewFixture(t, app)
					source := f.id(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, f.household, fmt.Sprint(f.user), []byte(fmt.Sprint(f.user)))
					observation := f.id(`INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'CASH_MOVEMENT','{}'::jsonb,'REVIEW') RETURNING id`, f.household, source)
					if tt.sibling != "" {
						_, err := f.pool.Exec(f.ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,1,'CASH_MOVEMENT','{}'::jsonb,$3)`, f.household, source, tt.sibling)
						f.must(err)
					}
					item := f.id(`INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,'FINANCIAL_EMAIL_RESOLUTION','OPEN','{"version":1,"reasonCode":"FINANCIAL_EMAIL_RESOLUTION","allowedActions":["SET_FINANCIAL_EMAIL_ENTITIES","IGNORE"]}'::jsonb) RETURNING id`, f.household, observation)
					f.inTx(func(tx pgx.Tx) error {
						_, err := ResolveFinancialEmailReview(f.ctx, tx, FinancialEmailCommand{HouseholdID: f.household, ObservationID: observation, ReviewItemID: item, ActorUserID: f.user, Ignore: true})
						return err
					})
					var status string
					f.must(f.pool.QueryRow(f.ctx, `SELECT processing_status FROM source_event WHERE id=$1`, source).Scan(&status))
					if status != tt.want {
						t.Fatalf("source=%s want %s", status, tt.want)
					}
				})
			}
		}},
		{"dismissed-wealth-observation-settles-both-origins", func(t *rdcT, app *rdaApp) {
			f := rdcNewFixture(t, app)
			decision := `{"version":1,"reasonCode":"WEALTH_OBSERVATION_CONFIRMATION","knownFacts":{},"missingFacts":["wealth_snapshot_confirmation"],"allowedActions":["SET_WEALTH_ACCOUNT","IGNORE"]}`
			documentSource := f.source("TELEGRAM_IMAGE")
			attachment := f.id(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, f.household, []byte(documentSource), f.household+"/"+documentSource+".png")
			document := f.id(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'WEALTH_OBSERVATION','NEEDS_REVIEW') RETURNING id`, f.household, documentSource, attachment)
			documentObservation := f.id(`INSERT INTO wealth_observation(household_id,document_id,institution,account_hint,observed_value_idr) VALUES($1,$2,'Bibit','Reksadana',1000) RETURNING id`, f.household, document)
			documentItem := f.id(`INSERT INTO review_item(household_id,wealth_observation_id,review_type,status,decision) VALUES($1,$2,'WEALTH_OBSERVATION_CONFIRMATION','OPEN',$3::jsonb) RETURNING id`, f.household, documentObservation, decision)
			emailSource := f.source("FINANCIAL_EMAIL")
			emailObservation := f.id(`INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,'WEALTH_VALUE','{}'::jsonb,'REVIEW') RETURNING id`, f.household, emailSource)
			emailWealth := f.id(`INSERT INTO wealth_observation(household_id,financial_email_observation_id,institution,account_hint,observed_value_idr) VALUES($1,$2,'Bibit','Reksadana',1000) RETURNING id`, f.household, emailObservation)
			emailItem := f.id(`INSERT INTO review_item(household_id,wealth_observation_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,$3,'WEALTH_OBSERVATION_CONFIRMATION','OPEN',$4::jsonb) RETURNING id`, f.household, emailWealth, emailObservation, decision)
			for _, item := range []string{documentItem, emailItem} {
				f.inTx(func(tx pgx.Tx) error {
					return IgnoreReviewItem(f.ctx, tx, IgnoreCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: item})
				})
			}
			if got, want := f.status(emailSource), f.status(documentSource); got != "IGNORED" || want != "IGNORED" {
				t.Fatalf("a dismissed wealth observation must settle both origins alike: email=%s document=%s", got, want)
			}
			var ignored string
			f.must(f.pool.QueryRow(f.ctx, `INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,1,'CASH_MOVEMENT','{}'::jsonb,'APPLIED') RETURNING id`, f.household, emailSource).Scan(&ignored))
			f.inTx(func(tx pgx.Tx) error { return RefreshSourceLifecycle(f.ctx, tx, f.household, emailSource) })
			if got := f.status(emailSource); got != "PROCESSED" {
				t.Fatalf("accepted provider evidence must win over a dismissed wealth value: %s", got)
			}
		}},
		{"reopened-source-review-settled-by-shared-refresh", func(t *rdcT, app *rdaApp) {
			f := rdcNewFixture(t, app)
			for _, bound := range []string{"source_event", "document"} {
				bound := bound
				rdcSub(t, bound, func(t *rdcT) {
					source := f.source("TELEGRAM_IMAGE")
					column, subject, kind := "source_event_id", source, "UNKNOWN_BANK_TEMPLATE"
					if bound == "document" {
						attachment := f.id(`INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/png',100,10,10,$3) RETURNING id`, f.household, []byte(source), f.household+"/"+source+".png")
						column, kind = "document_id", "DOCUMENT_CLASSIFICATION"
						subject = f.id(`INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'OTHER_FINANCIAL_DOCUMENT','NEEDS_REVIEW') RETURNING id`, f.household, source, attachment)
					}
					item := f.id(`INSERT INTO review_item(household_id,`+column+`,review_type,status,decision) VALUES($1,$2,$3,'OPEN',jsonb_build_object('version',1,'reasonCode',$3::text,'knownFacts','{}'::jsonb,'missingFacts','[]'::jsonb,'allowedActions','["IGNORE"]'::jsonb)) RETURNING id`, f.household, subject, kind)
					f.inTx(func(tx pgx.Tx) error {
						return IgnoreReviewItem(f.ctx, tx, IgnoreCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: item})
					})
					if got := f.status(source); got != "IGNORED" {
						t.Fatalf("dismissed source=%s", got)
					}
					var reopened string
					f.inTx(func(tx pgx.Tx) error {
						var err error
						reopened, err = ReopenReview(f.ctx, tx, ReopenCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: item})
						return err
					})
					if reopened == "" || f.status(source) != "NEEDS_REVIEW" {
						t.Fatalf("reopened=%q source=%s", reopened, f.status(source))
					}
					f.inTx(func(tx pgx.Tx) error {
						return IgnoreReviewItem(f.ctx, tx, IgnoreCommand{HouseholdID: f.household, ActorUserID: f.user, ReviewItemID: reopened})
					})
					if got := f.status(source); got != "IGNORED" {
						t.Fatalf("re-dismissed source=%s", got)
					}
				})
			}
		}},
	}
}

func rdcAuditLifecycleCase(t *rdcT, app *rdaApp, scenario string) {
	ctx := app.ctx
	pool := app.pool
	f := rdcSeedMergedScreenshot(t, ctx, pool, scenario)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := pool.Exec(ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL,category_id=$2 WHERE id=$1`, f.original, f.category)
	must(err)
	_, err = pool.Exec(ctx, `UPDATE transaction_proposal SET proposal_status='NEEDS_REVIEW' WHERE id=$1`, f.proposal)
	must(err)
	_, err = pool.Exec(ctx, `UPDATE document SET status='NEEDS_REVIEW' WHERE id=$1`, f.document)
	must(err)
	_, err = pool.Exec(ctx, `UPDATE source_event SET processing_status='NEEDS_REVIEW' WHERE id=$1`, f.source)
	must(err)
	var secondary string
	if scenario == "proposal_sibling" {
		_, err = pool.Exec(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-002','EXPENSE',NULL,now(),.9,'NEEDS_REVIEW',jsonb_build_object('document_id',$3::uuid))`, f.household, f.source, f.document)
		must(err)
	}
	if scenario == "document_sibling" || scenario == "transfer_sibling" {
		var sibling string
		must(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'INCOME','NEEDS_REVIEW',101,now()) RETURNING id`, f.household).Scan(&sibling))
		_, err = pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',jsonb_build_object('document_id',$3::uuid))`, sibling, f.source, f.document)
		must(err)
	}
	if scenario == "album_member" {
		must(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',now(),'synthetic-secondary','PROCESSING') RETURNING id`, f.household).Scan(&secondary))
		_, err = pool.Exec(ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) SELECT id,$2,attachment_id,1 FROM document WHERE id=$1`, f.document, secondary)
		must(err)
	}
	tx, err := pool.Begin(ctx)
	must(err)
	defer tx.Rollback(ctx)
	if scenario == "transfer_sibling" {
		_, err = tx.Exec(ctx, `UPDATE transaction SET type='INCOME',category_id=NULL WHERE id=$1`, f.original)
		must(err)
		_, err = ClassifyTransferReview(ctx, tx, TransferCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, Classification: "HOUSEHOLD_ACCOUNT"})
		must(err)
	} else {
		_, err = ConfirmTransactionReview(ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: f.original, ResolveReview: true})
		must(err)
		if scenario == "document_sibling" {
			must(PromoteEvidenceDocuments(ctx, tx, f.household, f.original))
		}
	}
	must(tx.Commit(ctx))
	var sourceStatus, documentStatus string
	must(pool.QueryRow(ctx, `SELECT s.processing_status,d.status FROM source_event s JOIN document d ON d.source_event_id=s.id WHERE s.id=$1`, f.source).Scan(&sourceStatus, &documentStatus))
	wantSource, wantDocument := "PROCESSED", "EXTRACTED"
	if scenario == "proposal_sibling" || scenario == "document_sibling" || scenario == "transfer_sibling" {
		wantSource, wantDocument = "NEEDS_REVIEW", "NEEDS_REVIEW"
	}
	if secondary != "" {
		must(pool.QueryRow(ctx, `SELECT processing_status FROM source_event WHERE id=$1`, secondary).Scan(&sourceStatus))
	}
	if sourceStatus != wantSource || documentStatus != wantDocument {
		t.Fatalf("source=%s document=%s; want %s/%s", sourceStatus, documentStatus, wantSource, wantDocument)
	}
}

func rdcLifecycleScopingCase(t *rdcT, app *rdaApp) {
	ctx := app.ctx
	pool := app.pool
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner := rdcSeedMergedScreenshot(t, ctx, pool, "lifecycle-owner")
	foreign := rdcSeedMergedScreenshot(t, ctx, pool, "lifecycle-foreign")
	for _, f := range []rdcDisputeFixture{owner, foreign} {
		_, err := pool.Exec(ctx, `UPDATE source_event SET processing_status='PROCESSING' WHERE id=$1`, f.source)
		must(err)
		_, err = pool.Exec(ctx, `UPDATE document SET status='NEEDS_REVIEW' WHERE id=$1`, f.document)
		must(err)
	}
	for _, pair := range [][2]string{{owner.document, foreign.source}, {foreign.document, owner.source}} {
		_, err := pool.Exec(ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) SELECT id,$2,attachment_id,0 FROM document WHERE id=$1`, pair[0], pair[1])
		must(err)
	}
	tx, err := pool.Begin(ctx)
	must(err)
	defer tx.Rollback(ctx)
	must(RefreshSourceLifecycle(ctx, tx, owner.household, foreign.source))
	must(RefreshTransactionLifecycle(ctx, tx, owner.household, foreign.original))
	must(RefreshTransactionLifecycle(ctx, tx, owner.household, owner.original))
	must(tx.Commit(ctx))
	for _, f := range []rdcDisputeFixture{owner, foreign} {
		var sourceStatus, documentStatus string
		must(pool.QueryRow(ctx, `SELECT s.processing_status,d.status FROM source_event s JOIN document d ON d.source_event_id=s.id WHERE s.id=$1`, f.source).Scan(&sourceStatus, &documentStatus))
		wantSource, wantDocument := "PROCESSED", "EXTRACTED"
		if f.household == foreign.household {
			wantSource, wantDocument = "PROCESSING", "NEEDS_REVIEW"
		}
		if sourceStatus != wantSource || documentStatus != wantDocument {
			t.Fatalf("foreign=%v source=%s document=%s; want %s/%s", f.household == foreign.household, sourceStatus, documentStatus, wantSource, wantDocument)
		}
	}
}

func init() {
	cases := rdcLifecycleCases()
	for _, scenario := range []string{"proposal_sibling", "document_complete", "document_sibling", "transfer_sibling", "album_member"} {
		scenario := scenario
		cases = append(cases, rdcCase{"audit-lifecycle/" + scenario, func(t *rdcT, app *rdaApp) { rdcAuditLifecycleCase(t, app, scenario) }})
	}
	cases = append(cases, rdcCase{"lifecycle-refresh-household-scoped", rdcLifecycleScopingCase})
	RegisterTear(rdcCaseDef("rdc-lifecycle", cases, 4, 10))
}
