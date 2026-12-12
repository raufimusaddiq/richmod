package document

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-screenshot-identity", []string{
		"legacy-time-conflict",
		"f02-identityless-payments-distinct",
		"different-close-events",
		"repeat-and-canonical-boundaries",
		"evidence-binding",
	}, func(app *doc2App, c string) error {
		ctx := app.ctx
		switch c {
		case "legacy-time-conflict":
			f, err := app.seedScreenshot("Synthetic legacy screenshot identity")
			if err != nil {
				return err
			}
			at := screenshotRowTime()
			id, err := app.seedIdentityCandidate(f, `{"date_known":true}`, at.Add(-10*time.Minute))
			if err != nil {
				return err
			}
			row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("7500"), Merchant: "Synthetic Store"}, Type: "EXPENSE", TransactionAt: at, DateKnown: true}
			matches, err := (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
			if err != nil {
				return err
			}
			if len(matches) != 1 || matches[0].ID != id || matches[0].Score > .80 {
				return tearhost.Mismatch("different printed times retain review", "one match <= .80", matches)
			}
			return nil
		case "f02-identityless-payments-distinct":
			for _, precision := range []string{"DATE", "TIME", ""} {
				f, err := app.seedScreenshot("Synthetic identityless payments")
				if err != nil {
					return err
				}
				at := screenshotRowTime()
				metadata, err := json.Marshal(map[string]any{"date_known": true, "transaction_time_precision": precision})
				if err != nil {
					return err
				}
				first, err := app.seedIdentityCandidate(f, string(metadata), at)
				if err != nil {
					return err
				}
				if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',now(),$2,'PROCESSING') RETURNING id`, f.householdID, []byte("synthetic second payment")).Scan(&f.sourceID); err != nil {
					return err
				}
				if _, err := app.pool.Exec(ctx, `UPDATE document SET source_event_id=$2 WHERE id=$1`, f.documentID, f.sourceID); err != nil {
					return err
				}
				row := screenshotDataRow("EXPENSE", "7500", "Synthetic Store")
				row.Value.Direction, row.Value.TransactionTimePrecision = "OUT", precision
				row.CategoryID, row.CategoryDecided = &f.categoryID, true
				row.Candidates, err = (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
				if err != nil {
					return err
				}
				if len(row.Candidates) != 1 || row.Candidates[0].ID != first || row.Candidates[0].Score >= .90 {
					return tearhost.Mismatch("identityless cannot auto-link", "one candidate < .90", row.Candidates)
				}
				if err := app.persistScreenshot(f, []validatedScreenshotRow{row}); err != nil {
					return err
				}
				var confirmed, pending, merged, reviews int
				if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'),(SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'),(SELECT count(*) FROM transaction_proposal WHERE source_event_id=$2 AND proposal_status='MERGED'),(SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND'))`, f.householdID, f.sourceID).Scan(&confirmed, &pending, &merged, &reviews); err != nil {
					return err
				}
				if confirmed != 1 || pending != 1 || merged != 0 || reviews != 1 {
					return tearhost.Mismatch("identityless precision "+precision, "1 1 0 1", []int{confirmed, pending, merged, reviews})
				}
			}
			return nil
		case "different-close-events":
			f, err := app.seedScreenshot("Synthetic distinct screenshot identities")
			if err != nil {
				return err
			}
			at := screenshotRowTime()
			if _, err := app.seedIdentityCandidate(f, `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-A"}],"date_known":true,"transaction_time_precision":"TIME"}`, at.Add(-10*time.Minute)); err != nil {
				return err
			}
			row := screenshotDataRow("EXPENSE", "7500", "Synthetic Store")
			row.Value.Direction, row.Value.TransactionIdentifiers = "OUT", []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-B"}}
			row.Value.TransactionTimePrecision, row.Value.TransactionAt = "TIME", ptr(at.Format(time.RFC3339))
			row.CategoryID, row.CategoryDecided = &f.categoryID, true
			row.Candidates, err = (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
			if err != nil {
				return err
			}
			if len(row.Candidates) != 0 {
				return tearhost.Mismatch("conflicting identifiers no candidates", 0, row.Candidates)
			}
			if err := app.persistScreenshot(f, []validatedScreenshotRow{row}); err != nil {
				return err
			}
			var count int
			var ids []byte
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.householdID).Scan(&count); err != nil {
				return err
			}
			if count != 2 {
				return tearhost.Mismatch("distinct events separate", 2, count)
			}
			if err := app.pool.QueryRow(ctx, `SELECT metadata_json->'transaction_identifiers' FROM transaction_proposal WHERE source_event_id=$1 AND proposal_key='row-001'`, f.sourceID).Scan(&ids); err != nil {
				return err
			}
			var observed []screenshotIdentifier
			if err := json.Unmarshal(ids, &observed); err != nil || len(observed) != 1 || observed[0].Value != "SYNTHETIC-B" {
				return tearhost.Mismatch("identity persisted on proposal", "SYNTHETIC-B", string(ids))
			}
			return nil
		case "repeat-and-canonical-boundaries":
			f, err := app.seedScreenshot("Synthetic repeat screenshot identity")
			if err != nil {
				return err
			}
			other, err := app.seedScreenshot("Synthetic other household identity")
			if err != nil {
				return err
			}
			at := screenshotRowTime()
			metadata := `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-REPEAT"}],"date_known":true,"transaction_time_precision":"TIME"}`
			id, err := app.seedIdentityCandidate(f, metadata, at)
			if err != nil {
				return err
			}
			if _, err := app.seedIdentityCandidate(other, metadata, at); err != nil {
				return err
			}
			row := screenshotDataRow("EXPENSE", "7500", "Synthetic Store")
			row.Value.TransactionIdentifiers = []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-REPEAT"}}
			row.Value.TransactionTimePrecision = "TIME"
			p := &Processor{pool: app.pool}
			for _, test := range []struct {
				name      string
				amount    string
				kind      string
				dateKnown bool
				at        time.Time
				want      int
			}{
				{"exact repeat", "7500", "EXPENSE", true, at, 1},
				{"identity outside fuzzy window", "7500", "EXPENSE", true, at.Add(96 * time.Hour), 1},
				{"no printed time", "7500", "EXPENSE", false, at.Add(96 * time.Hour), 1},
				{"different amount", "7501", "EXPENSE", true, at, 0},
				{"different type", "7500", "INCOME", true, at, 0},
			} {
				current := row
				current.Value.Amount, current.Type, current.DateKnown, current.TransactionAt = &test.amount, test.kind, test.dateKnown, test.at
				matches, err := p.findScreenshotMatches(ctx, f.householdID, current)
				if err != nil {
					return err
				}
				if len(matches) != test.want || (test.want == 1 && (matches[0].ID != id || matches[0].Score != 1)) {
					return tearhost.Mismatch("canonical boundary "+test.name, test.want, matches)
				}
			}
			matches, err := p.findScreenshotMatches(ctx, f.householdID, row)
			if err != nil {
				return err
			}
			row.Candidates, row.Matched = matches, &matches[0]
			if err := app.persistScreenshot(f, []validatedScreenshotRow{row}); err != nil {
				return err
			}
			var transactions, linked int
			if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_proposal WHERE household_id=$1 AND proposal_status='MERGED' AND metadata_json->'transaction_identifiers' IS NOT NULL)`, f.householdID).Scan(&transactions, &linked); err != nil {
				return err
			}
			if transactions != 1 || linked != 1 {
				return tearhost.Mismatch("repeat links without new transaction", "1 1", []int{transactions, linked})
			}
			return nil
		case "evidence-binding":
			for _, mode := range []string{"superseded", "foreign proposal", "foreign source", "unbound proposal"} {
				f, err := app.seedScreenshot(fmt.Sprintf("Synthetic %s identity", mode))
				if err != nil {
					return err
				}
				other, err := app.seedScreenshot("Synthetic foreign identity facts")
				if err != nil {
					return err
				}
				at := screenshotRowTime()
				metadata := `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-BOUND"}],"date_known":true}`
				id, err := app.seedIdentityCandidate(f, metadata, at)
				if err != nil {
					return err
				}
				foreign, err := app.seedIdentityCandidate(other, metadata, at)
				if err != nil {
					return err
				}
				var execErr error
				switch mode {
				case "superseded":
					_, execErr = app.pool.Exec(ctx, `UPDATE transaction_evidence SET metadata_json=metadata_json || '{"link_status":"SUPERSEDED"}'::jsonb WHERE transaction_id=$1`, id)
				case "foreign proposal":
					_, execErr = app.pool.Exec(ctx, `UPDATE transaction_evidence SET metadata_json=jsonb_build_object('proposal_id',(SELECT metadata_json->>'proposal_id' FROM transaction_evidence WHERE transaction_id=$2)) WHERE transaction_id=$1`, id, foreign)
				case "foreign source":
					_, execErr = app.pool.Exec(ctx, `UPDATE transaction_evidence SET source_event_id=$2 WHERE transaction_id=$1`, id, other.sourceID)
				case "unbound proposal":
					_, execErr = app.pool.Exec(ctx, `UPDATE transaction_evidence SET metadata_json='{}'::jsonb WHERE transaction_id=$1`, id)
				}
				if execErr != nil {
					return execErr
				}
				row := screenshotDataRow("EXPENSE", "7500", "Synthetic Store")
				row.TransactionAt, row.DateKnown = at.Add(96*time.Hour), false
				row.Value.TransactionIdentifiers = []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-BOUND"}}
				matches, err := (&Processor{pool: app.pool}).findScreenshotMatches(ctx, f.householdID, row)
				if err != nil || len(matches) != 0 {
					return tearhost.Mismatch("unbound identity never links "+mode, 0, matches)
				}
			}
			return nil
		}
		return nil
	}))
}
