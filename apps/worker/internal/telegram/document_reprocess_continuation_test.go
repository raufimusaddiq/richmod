package telegram_test

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/document"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

func (p *pipe) readableExtraction(category string) json.RawMessage {
	return p.extraction(category, fmt.Sprintf(`[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-REPROCESS-%d"}]`, time.Now().UnixNano()))
}

func (p *pipe) extraction(category, identifiers string) json.RawMessage {
	at := time.Now().Add(-30 * time.Minute).In(time.FixedZone("WIB", 7*3600)).Truncate(time.Minute).Format(time.RFC3339)
	slug := "null"
	confidence := "0.2"
	if category != "" {
		slug, confidence = fmt.Sprintf("%q", category), "0.96"
	}
	return json.RawMessage(fmt.Sprintf(`{"account_hint":"","payment_status":"PAID","confidence":0.97,"transactions":[{"direction":"OUT","amount":"7500","currency":"IDR","transaction_at":%q,"merchant":"Toko Contoh","description":"Pembayaran","category_slug":%s,"category_confidence":%s,"confidence":0.97,"transaction_identifiers":%s,"transaction_time_precision":"TIME"}]}`, at, slug, confidence, identifiers))
}

func (p *pipe) unreadableUpload() (upload, string, int64) {
	p.t.Helper()
	p.gw.extraction = p.extraction("food-and-drink", `[{"kind":"ACCOUNT_NUMBER","value":"123456"},{"kind":"REFERENCE_NUMBER","value":"a"},{"kind":"REFERENCE_NUMBER","value":"b"}]`)
	u := p.upload()
	item := p.str(`SELECT id::text FROM review_item WHERE document_id=$1::uuid AND review_type='DOCUMENT_EXTRACTION_LOW_CONFIDENCE'`, u.document)
	tx, err := p.pool.Begin(p.ctx)
	p.must(err)
	p.must(telegram.ProjectReviewItem(p.ctx, tx, p.household, item, u.message, "", p.chat))
	p.must(tx.Commit(p.ctx))
	request := p.str(`SELECT r.id::text FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE ri.document_id=$1::uuid AND ri.review_type='DOCUMENT_EXTRACTION_LOW_CONFIDENCE'`, u.document)
	if request == "" {
		p.t.Fatal("an unreadable screenshot produced no review card")
	}
	p.seq += 2
	p.must(p.tg.BindReviewMessage(p.ctx, request, p.chat, p.seq, "Dokumen belum terbaca"))
	return u, request, p.seq
}

func (p *pipe) lastEdit(message int64) string {
	return p.str(`SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, p.chat, message)
}

type classifyingGW struct {
	documentType string
	observation  string
}

func (g classifyingGW) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	switch tools[0].Name {
	case "classify_financial_document":
		return gateway.ToolCall{Name: tools[0].Name, Arguments: json.RawMessage(fmt.Sprintf(`{"document_type":%q,"confidence":0.98,"reason":"synthetic"}`, g.documentType))}, gateway.Metadata{Model: "synthetic"}, nil
	case "extract_wealth_observation":
		return gateway.ToolCall{Name: tools[0].Name, Arguments: json.RawMessage(g.observation)}, gateway.Metadata{Model: "synthetic"}, nil
	}
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected tool %s", tools[0].Name)
}

func (p *pipe) rereadAfterTap(documentType, observation string) (string, int64) {
	p.t.Helper()
	u, _, message := p.unreadableUpload()
	if _, err := p.press("review:reprocess", message, p.tgUser); err != nil {
		p.t.Fatal(err)
	}
	sends := p.n(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat)
	reader := document.NewProcessorWithStorage(p.pool, classifyingGW{documentType: documentType, observation: observation}, p.storage)
	p.must(reader.Process(p.ctx, u.document))
	if after := p.n(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat); after != sends {
		p.t.Fatalf("the result came as %d loose message(s)", after-sends)
	}
	return u.document, message
}
