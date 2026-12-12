package document

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type doc1PagesGateway struct {
	pages    []string
	category string
	calls    int
}

func (g *doc1PagesGateway) NativeToolCall(_ context.Context, _ string, _ string, input any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	g.calls++
	if len(tools) != 1 || tools[0].Name != "extract_transaction_screenshot" {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected extraction tool")
	}
	content := input.([]map[string]any)
	if len(content) != len(g.pages)+1 {
		return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("extraction received %d images; want %d", len(content)-1, len(g.pages))
	}
	at := doc1PrintedAt.Format(time.RFC3339)
	var rows []screenshotRow
	for i, page := range g.pages {
		if content[i+1]["image_url"] != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString([]byte(page)) {
			return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("page %d missing or out of order", i)
		}
		amount := fmt.Sprint(1000 + i)
		rows = append(rows, screenshotRow{Direction: "OUT", Amount: &amount, Currency: "IDR", TransactionAt: &at, Merchant: fmt.Sprintf("Synthetic page %d", i), CategorySlug: &g.category, CategoryConfidence: .99, Confidence: .99})
	}
	args, err := json.Marshal(screenshotExtraction{Transactions: rows, Confidence: .99})
	return gateway.ToolCall{Name: "extract_transaction_screenshot", Arguments: args}, gateway.Metadata{Model: "synthetic"}, err
}

func doc1RunPagesCase(app *doc1App, c string) error {
	if c != "TestScreenshotExtractionReadsEveryPage" {
		return tearhost.Assert("unknown_pages_case", c)
	}
	for _, mode := range []string{"web_multipage", "telegram_album", "legacy_primary", "unreadable_secondary"} {
		f, err := app.seedScreenshot("Synthetic screenshot pages")
		if err != nil {
			return err
		}
		ctx := app.ctx
		dir, err := os.MkdirTemp("", "doc1-storage")
		if err != nil {
			return err
		}
		storage, err := blob.NewLocal(dir)
		if err != nil {
			return err
		}
		pages := []string{"synthetic first page", "synthetic second page"}
		if mode == "legacy_primary" {
			pages = pages[:1]
		}
		for i, page := range pages {
			ref := fmt.Sprintf("synthetic/%s/page-%d.jpg", f.documentID, i)
			if mode != "unreadable_secondary" || i == 0 {
				if err := storage.Put(ctx, ref, []byte(page), "image/jpeg"); err != nil {
					return err
				}
			}
			var attachment string
			if err := app.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',$3,1,1,$4) RETURNING id`, f.householdID, []byte(page), len(page), ref).Scan(&attachment); err != nil {
				return err
			}
			if i == 0 {
				if err := f.exec(`UPDATE document SET attachment_id=$2 WHERE id=$1`, f.documentID, attachment); err != nil {
					return err
				}
			}
			source := f.sourceID
			if mode == "telegram_album" && i > 0 {
				if err := app.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',now(),$2,'PROCESSING') RETURNING id`, f.householdID, []byte(page)).Scan(&source); err != nil {
					return err
				}
			}
			if mode != "legacy_primary" {
				if _, err := app.pool.Exec(ctx, `INSERT INTO document_page(document_id,source_event_id,attachment_id,page_index) VALUES($1,$2,$3,$4)`, f.documentID, source, attachment, i); err != nil {
					return err
				}
			}
		}
		gw := &doc1PagesGateway{pages: pages, category: f.categorySlug}
		err = (&Processor{pool: app.pool, gateway: gw, storage: storage}).ProcessScreenshot(ctx, f.documentID)
		if mode == "unreadable_secondary" {
			if err == nil || gw.calls != 0 {
				return tearhost.Assert("unreadable_fails_before_extraction", fmt.Sprint(err, gw.calls))
			}
		} else if err != nil {
			return err
		}
		var transactions, proposals, linked int
		if err := app.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1),(SELECT count(*) FROM transaction_proposal WHERE source_event_id=$2),(SELECT count(*) FROM transaction_evidence WHERE source_event_id=$2 AND metadata_json->>'document_id'=$3)`, f.householdID, f.sourceID, f.documentID).Scan(&transactions, &proposals, &linked); err != nil {
			return err
		}
		want := len(pages)
		if mode == "unreadable_secondary" {
			want = 0
		}
		if err := doc1Fail("transactions/"+mode, transactions, want); err != nil {
			return err
		}
		if err := doc1Fail("proposals/"+mode, proposals, want); err != nil {
			return err
		}
		if err := doc1Fail("linked/"+mode, linked, want); err != nil {
			return err
		}
		if mode == "telegram_album" {
			var unfinished int
			if err := app.pool.QueryRow(ctx, `SELECT count(*) FROM document_page dp JOIN source_event s ON s.id=dp.source_event_id WHERE dp.document_id=$1 AND s.processing_status<>'PROCESSED'`, f.documentID).Scan(&unfinished); err != nil {
				return err
			}
			if err := doc1Fail("album_finished", unfinished, 0); err != nil {
				return err
			}
		}
	}
	return nil
}

func init() {
	RegisterTear(doc1CaseDef("doc1-pages", []string{"TestScreenshotExtractionReadsEveryPage"}, 1, doc1RunPagesCase))
}
