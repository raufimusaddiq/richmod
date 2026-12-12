package document

import (
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func doc1SeedIdentityCandidate(app *doc1App, f *doc1Fixture, metadata string, at time.Time) (string, error) {
	ctx := app.ctx
	var transactionID, proposalID string
	if err := app.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',$2,'Synthetic Store',now()) RETURNING id`, f.householdID, at).Scan(&transactionID); err != nil {
		return "", err
	}
	if err := app.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,$3,'EXPENSE',7500,'IDR',$4,'Synthetic Store',.95,'ACCEPTED',$5::jsonb) RETURNING id`, f.householdID, f.sourceID, transactionID, at, metadata).Scan(&proposalID); err != nil {
		return "", err
	}
	_, err := app.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.95,jsonb_build_object('proposal_id',$3::uuid))`, transactionID, f.sourceID, proposalID)
	return transactionID, err
}

func doc1RunF2Case(app *doc1App, c string) error {
	if c != "TestScreenshotF2DisputedPairMustNotAutoLink" {
		return tearhost.Assert("unknown_f2_case", c)
	}
	ctx := app.ctx
	at := screenshotRowTime()
	for _, tc := range []struct {
		name        string
		priorFacts  string
		identifiers []screenshotIdentifier
	}{
		{"legacy evidence without identifiers", `{"date_known":true}`, nil},
		{"distinct printed identifiers", `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-A"}],"date_known":true,"transaction_time_precision":"TIME"}`, []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-B"}}},
	} {
		f, err := app.seedScreenshot("Synthetic F2 pair " + tc.name)
		if err != nil {
			return err
		}
		first, err := doc1SeedIdentityCandidate(app, f, tc.priorFacts, at.Add(-10*time.Minute))
		if err != nil {
			return err
		}
		row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("7500"), Merchant: "Synthetic Store", TransactionIdentifiers: tc.identifiers, TransactionTimePrecision: "TIME"}, Type: "EXPENSE", TransactionAt: at, DateKnown: true}
		matches, err := (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
		if err != nil {
			return err
		}
		for _, candidate := range matches {
			if candidate.ID == first && candidate.Score >= .90 {
				return tearhost.Assert("f2_autolink/"+tc.name, "second distinct payment reaches the auto-link threshold")
			}
		}
	}
	return nil
}

func init() {
	RegisterTear(doc1CaseDef("doc1-f2", []string{"TestScreenshotF2DisputedPairMustNotAutoLink"}, 1, doc1RunF2Case))
}
