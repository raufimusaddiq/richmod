package document

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(doc2CaseDef("doc2-screenshot-recipient", []string{
		"active_member", "inactive_identity", "inactive_member", "no_identities",
		"source_active_member", "source_inactive_member", "source_inactive_identity",
		"source_missing_identity", "source_no_eligible", "source_foreign_household",
	}, func(app *doc2App, mode string) error {
		f, err := app.seedScreenshot("Screenshot recipient " + mode)
		if err != nil {
			return err
		}
		foreign, err := app.seedScreenshot("Foreign screenshot recipient")
		if err != nil {
			return err
		}
		ctx := app.ctx
		if strings.HasPrefix(mode, "source_") {
			chat := f.chatID
			if mode == "source_foreign_household" {
				chat = foreign.chatID
			}
			if _, err := app.pool.Exec(ctx, `UPDATE source_event SET telegram_chat_id=$2 WHERE id=$1`, f.sourceID, chat); err != nil {
				return err
			}
		}
		var execErr error
		switch mode {
		case "inactive_identity", "source_inactive_identity":
			_, execErr = app.pool.Exec(ctx, `UPDATE telegram_identity SET active=false WHERE household_id=$1`, f.householdID)
		case "inactive_member", "source_inactive_member", "source_no_eligible":
			_, execErr = app.pool.Exec(ctx, `UPDATE household_member SET active=false WHERE household_id=$1`, f.householdID)
		case "no_identities", "source_missing_identity":
			_, execErr = app.pool.Exec(ctx, `DELETE FROM telegram_identity WHERE household_id=$1`, f.householdID)
		}
		if execErr != nil {
			return execErr
		}
		var wantCards, wantSummary []int64
		if mode == "active_member" || mode == "source_active_member" || mode == "source_foreign_household" {
			wantCards, wantSummary = []int64{f.chatID}, []int64{f.chatID}
		}
		if strings.HasPrefix(mode, "source_") && mode != "source_no_eligible" {
			chatID := time.Now().UnixNano() % 9_000_000_000
			var user string
			if err := app.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Fallback','test-only-hash') RETURNING id`, app.unique("screenshot-fallback")+"@test.invalid").Scan(&user); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, f.householdID, user); err != nil {
				return err
			}
			if _, err := app.pool.Exec(ctx, `INSERT INTO telegram_identity(household_id,user_id,telegram_user_id,created_at) VALUES($1,$2,$3,now()-interval '1 day')`, f.householdID, user, chatID); err != nil {
				return err
			}
			wantCards = append(wantCards, chatID)
			if mode != "source_active_member" {
				wantSummary = []int64{chatID}
			}
		}
		slices.Sort(wantCards)
		row := screenshotDataRow("EXPENSE", "54000", "Warung")
		if err := app.persistScreenshot(f, []validatedScreenshotRow{row}); err != nil {
			return err
		}
		var reviews, requests int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')`, f.householdID).Scan(&reviews); err != nil {
			return err
		}
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_request WHERE household_id=$1`, f.householdID).Scan(&requests); err != nil {
			return err
		}
		wantRequests := 0
		if len(wantCards) > 0 {
			wantRequests = 1
		}
		if reviews != 1 || requests != wantRequests {
			return tearhost.Mismatch("reviews/requests", fmt.Sprintf("1/%d", wantRequests), fmt.Sprintf("%d/%d", reviews, requests))
		}
		rows, err := app.pool.Query(ctx, `SELECT (payload_json->>'chat_id')::bigint,payload_json ? 'bind_document_id' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'bind_document_id'=$1 OR payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE household_id=$2)) ORDER BY 1`, f.documentID, f.householdID)
		if err != nil {
			return err
		}
		defer rows.Close()
		var cards, summaries []int64
		for rows.Next() {
			var chat int64
			var summary bool
			if err := rows.Scan(&chat, &summary); err != nil {
				return err
			}
			if summary {
				summaries = append(summaries, chat)
			} else {
				cards = append(cards, chat)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if !slices.Equal(cards, wantCards) || !slices.Equal(summaries, wantSummary) {
			return tearhost.Mismatch("recipients", fmt.Sprintf("cards=%v summary=%v", wantCards, wantSummary), fmt.Sprintf("cards=%v summary=%v", cards, summaries))
		}
		return nil
	}))
}
