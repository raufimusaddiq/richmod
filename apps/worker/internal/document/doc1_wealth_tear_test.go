package document

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type doc1WealthGateway struct {
	extraction json.RawMessage
}

func (g *doc1WealthGateway) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	if len(tools) == 1 && tools[0].Name == "classify_financial_document" {
		return gateway.ToolCall{Name: "classify_financial_document", Arguments: json.RawMessage(`{"document_type":"WEALTH_OBSERVATION","confidence":0.99,"reason":"visible balance"}`)}, gateway.Metadata{Model: "vision-model"}, nil
	}
	if len(tools) == 1 && tools[0].Name == "extract_wealth_observation" {
		return gateway.ToolCall{Name: "extract_wealth_observation", Arguments: g.extraction}, gateway.Metadata{Model: "vision-model"}, nil
	}
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected tool set")
}

func doc1SeedWealthDocument(app *doc1App, pool *pgxpool.Pool, householdID string) (documentID, wealthAccountID string, err error) {
	ctx := app.ctx
	uniq := app.unique("wealth")
	var sourceID, attachmentID string
	if err := pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'WEB_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, householdID, uniq, []byte(uniq)).Scan(&sourceID); err != nil {
		return "", "", err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, householdID, []byte(uniq), "test/"+uniq+".jpg").Scan(&attachmentID); err != nil {
		return "", "", err
	}
	if err := pool.QueryRow(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Bibit Reksadana','Bibit','ASSET','MUTUAL_FUND','INVESTMENT') RETURNING id`, householdID).Scan(&wealthAccountID); err != nil {
		return "", "", err
	}
	err = pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status) VALUES($1,$2,$3,'RECEIVED') RETURNING id`, householdID, sourceID, attachmentID).Scan(&documentID)
	return documentID, wealthAccountID, err
}

func doc1RunWealthCase(app *doc1App, c string) error {
	ctx := app.ctx
	householdID, err := app.household("Wealth doc")
	if err != nil {
		return err
	}
	documentID, wealthAccountID, err := doc1SeedWealthDocument(app, app.pool, householdID)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "doc1-wealth")
	if err != nil {
		return err
	}
	storage, err := blob.NewLocal(dir)
	if err != nil {
		return err
	}
	var ref string
	if err := app.pool.QueryRow(ctx, `SELECT storage_ref FROM attachment WHERE id=(SELECT attachment_id FROM document WHERE id=$1)`, documentID).Scan(&ref); err != nil {
		return err
	}
	if err := storage.Put(ctx, ref, []byte("img"), "image/jpeg"); err != nil {
		return err
	}
	var extraction string
	switch c {
	case "TestWealthObservationAppliesWithoutReviewWhenAccountResolves":
		extraction = `{"institution":"Bibit","account_hint":"Reksadana","observed_value_idr":"42700000","quantity":null,"unit":null,"unit_price_idr":null,"observed_date":"2026-09-01","confidence":0.5}`
	case "TestUnresolvedWealthObservationCreatesOnlyAccountResolutionReview":
		if _, err := app.pool.Exec(ctx, `INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role) VALUES($1,'Bibit Cash','Bibit','ASSET','BANK','SAVINGS')`, householdID); err != nil {
			return err
		}
		extraction = `{"institution":"Provider","account_hint":"Bibit","observed_value_idr":"42700000","quantity":null,"unit":null,"unit_price_idr":null,"observed_date":null,"confidence":0.5}`
	default:
		return tearhost.Assert("unknown_wealth_case", c)
	}
	if err := (&Processor{pool: app.pool, gateway: &doc1WealthGateway{extraction: json.RawMessage(extraction)}, storage: storage}).Process(ctx, documentID); err != nil {
		return err
	}
	var observationStatus, documentStatus, resolvedAccount string
	if err := app.pool.QueryRow(ctx, `SELECT status,COALESCE(resolved_wealth_account_id::text,'') FROM wealth_observation WHERE document_id=$1`, documentID).Scan(&observationStatus, &resolvedAccount); err != nil {
		return err
	}
	if err := app.pool.QueryRow(ctx, `SELECT status FROM document WHERE id=$1`, documentID).Scan(&documentStatus); err != nil {
		return err
	}
	if c == "TestWealthObservationAppliesWithoutReviewWhenAccountResolves" {
		var reviews int
		if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE wealth_observation_id=(SELECT id FROM wealth_observation WHERE document_id=$1)`, documentID).Scan(&reviews); err != nil {
			return err
		}
		if err := doc1Fail("observation_status", observationStatus, "ACCEPTED"); err != nil {
			return err
		}
		if err := doc1Fail("resolved_account", resolvedAccount, wealthAccountID); err != nil {
			return err
		}
		if err := doc1Fail("no_review", reviews, 0); err != nil {
			return err
		}
		return doc1Fail("document", documentStatus, "EXTRACTED")
	}
	var reviews int
	if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM review_item WHERE wealth_observation_id=(SELECT id FROM wealth_observation WHERE document_id=$1) AND review_type='WEALTH_OBSERVATION_CONFIRMATION' AND status IN ('OPEN','PENDING_SEND')`, documentID).Scan(&reviews); err != nil {
		return err
	}
	if err := doc1Fail("observation_status", observationStatus, "PENDING"); err != nil {
		return err
	}
	return doc1Fail("one_account_resolution_review", reviews, 1)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-wealth", []string{"TestWealthObservationAppliesWithoutReviewWhenAccountResolves", "TestUnresolvedWealthObservationCreatesOnlyAccountResolutionReview"}, 1, doc1RunWealthCase))
}
