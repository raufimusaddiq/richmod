package telegram_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/document"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

func tg6ExtFail(format string, args ...any) {
	panic(fmt.Errorf(format, args...))
}

func tg6ExtChk(err error) {
	if err != nil {
		panic(err)
	}
}

func tg6ExtRecover(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	return fn()
}

type tg6Pipe struct {
	ctx                   context.Context
	pool                  *pgxpool.Pool
	gw                    *tg6ScriptGW
	docs                  *document.Processor
	tg                    *telegram.Processor
	household, user       string
	tgUser, chat          int64
	catFood, catGroceries string
	seq                   int64
	storage               *blob.Store
}

type tg6Upload struct {
	source, document string
	message          int64
}

type tg6ScriptGW struct {
	mu         sync.Mutex
	extraction json.RawMessage
	agent      func(call int, request gateway.AgentRequest) gateway.AgentResponse
	calls      int
}

func (g *tg6ScriptGW) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{CallID: "extract", Name: "extract_transaction_screenshot", Arguments: g.extraction}, gateway.Metadata{Model: "stub-vision"}, nil
}

func (g *tg6ScriptGW) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.mu.Lock()
	call := g.calls
	g.calls++
	g.mu.Unlock()
	if g.agent != nil {
		return g.agent(call, request), nil
	}
	return gateway.AgentResponse{Text: "Baik."}, nil
}

func tg6DisputeCall(call int, _ gateway.AgentRequest) gateway.AgentResponse {
	if call%2 == 0 {
		return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: fmt.Sprintf("dispute-%d", call), Name: "dispute_evidence_link", Arguments: []byte(`{}`)}}}
	}
	return gateway.AgentResponse{Text: "Baik."}
}

func tg6NewPipe() *tg6Pipe {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		tg6ExtFail("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	tg6ExtChk(err)
	stamp := testsupport.UniqueStamp()
	p := &tg6Pipe{ctx: ctx, pool: pool, tgUser: stamp % 7_000_000_000_000, seq: 100}
	p.chat = p.tgUser
	tg6ExtChk(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id::text`, fmt.Sprintf("Dispute pipeline %d", stamp)).Scan(&p.household))
	tg6ExtChk(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id::text`, fmt.Sprintf("pipe-%d@example.test", stamp)).Scan(&p.user))
	p.tg6Exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, p.household, p.user)
	p.tg6Exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, p.tgUser, p.household, p.user)
	tg6ExtChk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-and-drink') RETURNING id::text`, p.household).Scan(&p.catFood))
	tg6ExtChk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id::text`, p.household).Scan(&p.catGroceries))
	dir, err := os.MkdirTemp("", "tg6pipe-*")
	tg6ExtChk(err)
	store, err := blob.NewLocal(dir)
	tg6ExtChk(err)
	at := time.Now().Add(-30 * time.Minute).In(time.FixedZone("WIB", 7*3600)).Truncate(time.Minute).Format(time.RFC3339)
	extraction := fmt.Sprintf(`{"account_hint":"","payment_status":"PAID","confidence":0.97,"transactions":[{"direction":"OUT","amount":"7500","currency":"IDR","transaction_at":%q,"merchant":"Synthetic Store","description":"Payment to Synthetic Store","category_slug":"food-and-drink","category_confidence":0.96,"confidence":0.97,"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-DISPUTE-REPEAT"}],"transaction_time_precision":"TIME"}]}`, at)
	p.gw = &tg6ScriptGW{extraction: json.RawMessage(extraction), agent: tg6DisputeCall}
	p.docs = document.NewProcessorWithStorage(pool, p.gw, store)
	p.tg = telegram.NewProcessor(pool, p.gw)
	p.storage = store
	return p
}

func (p *tg6Pipe) tg6Exec(sql string, args ...any) {
	_, err := p.pool.Exec(p.ctx, sql, args...)
	tg6ExtChk(err)
}

func (p *tg6Pipe) tg6Str(sql string, args ...any) string {
	var v *string
	if err := p.pool.QueryRow(p.ctx, sql, args...).Scan(&v); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		tg6ExtChk(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func (p *tg6Pipe) tg6N(sql string, args ...any) int {
	var v int
	tg6ExtChk(p.pool.QueryRow(p.ctx, sql, args...).Scan(&v))
	return v
}

func (p *tg6Pipe) tg6Upload() tg6Upload {
	p.seq += 2
	stamp := testsupport.UniqueStamp()
	u := tg6Upload{message: p.seq}
	tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id::text`, p.household, fmt.Sprintf("img-%d", stamp), []byte(fmt.Sprintf("img-%d", stamp)), u.message, p.chat).Scan(&u.source))
	ref := fmt.Sprintf("%s/%d.jpg", p.household, stamp)
	tg6ExtChk(p.storage.Put(p.ctx, ref, []byte("synthetic"), "image/jpeg"))
	var attachment string
	tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',9,1,1,$3) RETURNING id::text`, p.household, []byte(fmt.Sprintf("h-%d", stamp)), ref).Scan(&attachment))
	tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','EWALLET_SCREENSHOT') RETURNING id::text`, p.household, u.source, attachment).Scan(&u.document))
	tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
	return u
}

func (p *tg6Pipe) tg6Text(body string, replyTo int64, from int64) (string, error) {
	p.gw.mu.Lock()
	p.gw.calls = 0
	p.gw.mu.Unlock()
	p.seq += 2
	update := map[string]any{"message": map[string]any{"message_id": p.seq, "text": body, "from": map[string]any{"id": from}, "chat": map[string]any{"id": from}}}
	if replyTo != 0 {
		update["message"].(map[string]any)["reply_to_message"] = map[string]any{"message_id": replyTo}
	}
	raw, _ := json.Marshal(update)
	stamp := testsupport.UniqueStamp()
	var source string
	tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id::text`, p.household, fmt.Sprintf("txt-%d", stamp), []byte(fmt.Sprintf("txt-%d", stamp))).Scan(&source))
	p.tg6Exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, source, string(raw))
	return source, p.tg.Process(p.ctx, source)
}

var tg6PressSeq atomic.Int64

func (p *tg6Pipe) tg6Press(data string, message int64, from int64) (string, error) {
	key := fmt.Sprintf("cb-%d-%d", testsupport.UniqueStamp(), tg6PressSeq.Add(1))
	raw, _ := json.Marshal(map[string]any{"callback_query": map[string]any{"id": key, "data": data, "from": map[string]any{"id": from}, "message": map[string]any{"message_id": message, "chat": map[string]any{"id": p.chat}}}})
	var source string
	tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id::text`, p.household, key, []byte(key)).Scan(&source))
	p.tg6Exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, source, string(raw))
	return source, p.tg.Process(p.ctx, source)
}

func (p *tg6Pipe) tg6Confirmed() int {
	return p.tg6N(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, p.household)
}

func (p *tg6Pipe) tg6Staged() int {
	return p.tg6N(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, p.household)
}

func (p *tg6Pipe) tg6MergedPair() (first, second tg6Upload, originalTx string) {
	first = p.tg6Upload()
	second = p.tg6Upload()
	if got := p.tg6Str(`SELECT proposal_status FROM transaction_proposal WHERE source_event_id=$1::uuid`, second.source); got != "MERGED" {
		tg6ExtFail("second screenshot proposal = %q, want MERGED (real pipeline)", got)
	}
	originalTx = p.tg6Str(`SELECT transaction_id::text FROM transaction_evidence WHERE source_event_id=$1::uuid`, first.source)
	return first, second, originalTx
}

type tg6TxSnap struct{ status, category, merchant, updated, amount string }

func (p *tg6Pipe) tg6Snapshot(id string) tg6TxSnap {
	return tg6TxSnap{
		status:   p.tg6Str(`SELECT status FROM transaction WHERE id=$1::uuid`, id),
		category: p.tg6Str(`SELECT category_id::text FROM transaction WHERE id=$1::uuid`, id),
		merchant: p.tg6Str(`SELECT merchant_id::text FROM transaction WHERE id=$1::uuid`, id),
		updated:  p.tg6Str(`SELECT updated_at::text FROM transaction WHERE id=$1::uuid`, id),
		amount:   p.tg6Str(`SELECT amount::text FROM transaction WHERE id=$1::uuid`, id),
	}
}

func (p *tg6Pipe) tg6ReadableExtraction(category string) json.RawMessage {
	return p.tg6Extraction(category, fmt.Sprintf(`[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-REPROCESS-%d"}]`, time.Now().UnixNano()))
}

func (p *tg6Pipe) tg6Extraction(category, identifiers string) json.RawMessage {
	at := time.Now().Add(-30 * time.Minute).In(time.FixedZone("WIB", 7*3600)).Truncate(time.Minute).Format(time.RFC3339)
	slug := "null"
	confidence := "0.2"
	if category != "" {
		slug, confidence = fmt.Sprintf("%q", category), "0.96"
	}
	return json.RawMessage(fmt.Sprintf(`{"account_hint":"","payment_status":"PAID","confidence":0.97,"transactions":[{"direction":"OUT","amount":"7500","currency":"IDR","transaction_at":%q,"merchant":"Toko Contoh","description":"Pembayaran","category_slug":%s,"category_confidence":%s,"confidence":0.97,"transaction_identifiers":%s,"transaction_time_precision":"TIME"}]}`, at, slug, confidence, identifiers))
}

func (p *tg6Pipe) tg6UnreadableUpload() (tg6Upload, string, int64) {
	p.gw.extraction = p.tg6Extraction("food-and-drink", `[{"kind":"ACCOUNT_NUMBER","value":"123456"},{"kind":"REFERENCE_NUMBER","value":"a"},{"kind":"REFERENCE_NUMBER","value":"b"}]`)
	u := p.tg6Upload()
	item := p.tg6Str(`SELECT id::text FROM review_item WHERE document_id=$1::uuid AND review_type='DOCUMENT_EXTRACTION_LOW_CONFIDENCE'`, u.document)
	tx, err := p.pool.Begin(p.ctx)
	tg6ExtChk(err)
	tg6ExtChk(telegram.ProjectReviewItem(p.ctx, tx, p.household, item, u.message, "", p.chat))
	tg6ExtChk(tx.Commit(p.ctx))
	request := p.tg6Str(`SELECT r.id::text FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE ri.document_id=$1::uuid AND ri.review_type='DOCUMENT_EXTRACTION_LOW_CONFIDENCE'`, u.document)
	if request == "" {
		tg6ExtFail("an unreadable screenshot produced no review card")
	}
	p.seq += 2
	tg6ExtChk(p.tg.BindReviewMessage(p.ctx, request, p.chat, p.seq, "Dokumen belum terbaca"))
	return u, request, p.seq
}

func (p *tg6Pipe) tg6LastEdit(message int64) string {
	return p.tg6Str(`SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, p.chat, message)
}

type tg6ClassifyingGW struct {
	documentType string
	observation  string
}

func (g tg6ClassifyingGW) NativeToolCall(_ context.Context, _ string, _ string, _ any, tools []gateway.ToolDefinition, _ ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	switch tools[0].Name {
	case "classify_financial_document":
		return gateway.ToolCall{Name: tools[0].Name, Arguments: json.RawMessage(fmt.Sprintf(`{"document_type":%q,"confidence":0.98,"reason":"synthetic"}`, g.documentType))}, gateway.Metadata{Model: "synthetic"}, nil
	case "extract_wealth_observation":
		return gateway.ToolCall{Name: tools[0].Name, Arguments: json.RawMessage(g.observation)}, gateway.Metadata{Model: "synthetic"}, nil
	}
	return gateway.ToolCall{}, gateway.Metadata{}, fmt.Errorf("unexpected tool %s", tools[0].Name)
}

func (p *tg6Pipe) tg6RereadAfterTap(documentType, observation string) (string, int64) {
	u, _, message := p.tg6UnreadableUpload()
	if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
		tg6ExtFail("%v", err)
	}
	sends := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat)
	reader := document.NewProcessorWithStorage(p.pool, tg6ClassifyingGW{documentType: documentType, observation: observation}, p.storage)
	tg6ExtChk(reader.Process(p.ctx, u.document))
	if after := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat); after != sends {
		tg6ExtFail("the result came as %d loose message(s)", after-sends)
	}
	return u.document, message
}

func tg6DocCase(name string) error {
	return tg6ExtRecover(func() error {
		p := tg6NewPipe()
		defer p.pool.Close()
		switch name {
		case "finishes-same-card":
			u, request, message := p.tg6UnreadableUpload()
			sendsBefore := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat)
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Dokumen sedang dibaca ulang") {
				return fmt.Errorf("the tapped card says %q", got)
			}
			if p.tg6N(`SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1`, u.document) != 1 {
				return fmt.Errorf("the reprocess job was not queued once")
			}
			p.gw.extraction = p.tg6ReadableExtraction("food-and-drink")
			tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "1 transaksi ditemukan") || !tg6ContainsSub(got, "1 tersimpan") {
				return fmt.Errorf("the finished card says %q", got)
			}
			if after := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat); after != sendsBefore {
				return fmt.Errorf("the result came as %d loose message(s)", after-sendsBefore)
			}
			if p.tg6N(`SELECT count(*) FROM review_conversation WHERE review_request_id=$1::uuid AND context_json->'reprocess'->>'continued' IS NOT NULL`, request) != 1 {
				return fmt.Errorf("the reprocess was not marked as continued")
			}
			if p.tg6Confirmed() != 1 {
				return fmt.Errorf("confirmed transactions = %d, want the reread record", p.tg6Confirmed())
			}
			return nil
		case "continues-next-review":
			u, request, message := p.tg6UnreadableUpload()
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			sendsBefore := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat)
			p.gw.extraction = p.tg6ReadableExtraction("")
			tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
			next := p.tg6Str(`SELECT r.id::text FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE rr.telegram_message_id=$1 AND rr.telegram_chat_id=$2 AND r.id<>$3::uuid AND rr.delivery_status='SENT'`, message, p.chat, request)
			if next == "" {
				return fmt.Errorf("the card did not move to the review of the reread row")
			}
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Masuk kategori apa?") || !tg6ContainsSub(got, "Rp7.500") {
				return fmt.Errorf("the continued card says %q", got)
			}
			if after := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat); after != sendsBefore {
				return fmt.Errorf("the next question came as %d loose message(s)", after-sendsBefore)
			}
			if _, err := p.tg6Press("review:ignore", message, p.tgUser); err != nil {
				return err
			}
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Diabaikan") {
				return fmt.Errorf("the continued card does not answer its new step: %q", got)
			}
			return nil
		case "cannot-read-again":
			u, _, message := p.tg6UnreadableUpload()
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			p.tg6Exec(`UPDATE document SET status='CLASSIFIED' WHERE id=$1::uuid`, u.document)
			tx, err := p.pool.Begin(p.ctx)
			tg6ExtChk(err)
			tg6ExtChk(p.docs.TerminalDownstreamFailureTx(p.ctx, tx, u.document))
			tg6ExtChk(tx.Commit(p.ctx))
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Dokumen ini belum bisa dibaca") {
				return fmt.Errorf("the card says %q", got)
			}
			return nil
		case "falls-back-notice":
			u, _, message := p.tg6UnreadableUpload()
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			p.tg6Exec(`UPDATE review_request_recipient SET delivery_status='EXPIRED' WHERE telegram_message_id=$1 AND telegram_chat_id=$2`, message, p.chat)
			sendsBefore := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1`, p.chat)
			p.gw.extraction = p.tg6ReadableExtraction("food-and-drink")
			tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
			if after := p.tg6N(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%1 transaksi ditemukan%'`, p.chat); after != 1 {
				return fmt.Errorf("with no live card the result must still reach the user as the summary, got %d (sends before %d)", after, sendsBefore)
			}
			return nil
		case "later-notice-not-swallowed":
			u, request, message := p.tg6UnreadableUpload()
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			p.gw.extraction = p.tg6ReadableExtraction("food-and-drink")
			tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
			if p.tg6N(`SELECT count(*) FROM review_conversation WHERE review_request_id=$1::uuid AND context_json->'reprocess'->>'continued' IS NOT NULL`, request) != 1 {
				return fmt.Errorf("the first result did not take over the card")
			}
			tx, err := p.pool.Begin(p.ctx)
			tg6ExtChk(err)
			handled, err := telegram.ContinueDocumentCard(p.ctx, tx, u.document, "Satu catatan lagi.")
			tg6ExtChk(err)
			tg6ExtChk(tx.Commit(p.ctx))
			if handled {
				return fmt.Errorf("a notice from a later run was dropped because an earlier run had used the card")
			}
			return nil
		case "reread-nonfinancial":
			_, message := p.tg6RereadAfterTap("NON_FINANCIAL_OR_UNSUPPORTED", "")
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Ini bukan dokumen keuangan, jadi tidak ada yang dicatat.") {
				return fmt.Errorf("the card says %q", got)
			}
			return nil
		case "reread-wealth":
			p.tg6Exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Emas Contoh','ASSET','GOLD','OTHER')`, p.household)
			_, message := p.tg6RereadAfterTap("WEALTH_OBSERVATION", `{"institution":"Bank Contoh","account_hint":"Emas Contoh","observed_value_idr":"15000000","quantity":null,"unit":null,"unit_price_idr":null,"observed_date":null,"confidence":0.98}`)
			got := p.tg6LastEdit(message)
			if !tg6ContainsSub(got, "✅ Saldo tersimpan: Emas Contoh · Rp15.000.000") || !tg6ContainsSub(got, "bukan transaksi") {
				return fmt.Errorf("the card says %q", got)
			}
			return nil
		case "reread-classify-fails":
			u, _, message := p.tg6UnreadableUpload()
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			tg6ExtChk(p.docs.HandleTerminalFailure(p.ctx, u.document, fmt.Errorf("gateway unavailable")))
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Dokumen ini belum bisa dibaca") {
				return fmt.Errorf("the card says %q", got)
			}
			return nil
		case "reread-unpaid-invoice":
			u, _, message := p.tg6UnreadableUpload()
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			p.tg6Exec(`UPDATE document SET document_type='BILL_OR_INVOICE' WHERE id=$1::uuid`, u.document)
			p.gw.extraction = json.RawMessage(`{"account_hint":"","payment_status":"UNPAID","confidence":0.9,"transactions":[]}`)
			tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
			if got := p.tg6LastEdit(message); !tg6ContainsSub(got, "Dokumen ini belum bisa dibaca") {
				return fmt.Errorf("the card says %q", got)
			}
			return nil
		case "takes-live-slot":
			u, _, message := p.tg6UnreadableUpload()
			var transactionID, sourceID string
			tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',42000,now()) RETURNING id`, p.household).Scan(&transactionID))
			tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,'PROCESSED') RETURNING id`, p.household, fmt.Sprintf("queued-%d", p.chat), []byte(fmt.Sprint(p.chat))).Scan(&sourceID))
			_, err := p.pool.Exec(p.ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, transactionID, sourceID)
			tg6ExtChk(err)
			tx, err := p.pool.Begin(p.ctx)
			tg6ExtChk(err)
			tg6ExtChk(telegram.EnqueueReviewRequest(p.ctx, tx, transactionID, "UNKNOWN_PURPOSE", p.chat, 0, "Perlu ditinjau"))
			tg6ExtChk(tx.Commit(p.ctx))
			if p.tg6N(`SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'`, p.chat) != 1 {
				return fmt.Errorf("the second card must wait behind the live card")
			}
			if _, err := p.tg6Press("review:reprocess", message, p.tgUser); err != nil {
				return err
			}
			p.gw.extraction = p.tg6ReadableExtraction("")
			tg6ExtChk(p.docs.ProcessScreenshot(p.ctx, u.document))
			if live := p.tg6N(`SELECT review_card_live_count($1)`, p.chat); live != 1 {
				return fmt.Errorf("%d live cards in one chat after the reprocessed card continued", live)
			}
			if got := p.tg6Str(`SELECT delivery_status FROM review_request_recipient WHERE telegram_chat_id=$1 AND telegram_message_id=$2`, p.chat, message); got != "SENT" {
				return fmt.Errorf("the continued card is %s, want SENT", got)
			}
			if p.tg6N(`SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='QUEUED'`, p.chat) != 1 {
				return fmt.Errorf("the displaced card is not waiting")
			}
			return nil
		}
		return fmt.Errorf("unknown doc case %q", name)
	})
}

func tg6ContainsSub(s, sub string) bool { return tg6ContainsAny(s, sub) }
func tg6ContainsAny(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

type tg6DisputeScene struct {
	p        *tg6Pipe
	original string
	request  string
	message  int64
	otherTG  int64
	other    int64
}

func (p *tg6Pipe) tg6AddMember() int64 {
	stamp := testsupport.UniqueStamp()
	var userID string
	tg6ExtChk(p.pool.QueryRow(p.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id::text`, fmt.Sprintf("dispute-member-%d@example.test", stamp)).Scan(&userID))
	p.tg6Exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, p.household, userID)
	chat := 2_000_000_000 + stamp%1_000_000_000
	p.tg6Exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, p.household, userID)
	return chat
}

func tg6NewDisputeScene(twoMembers bool) *tg6DisputeScene {
	p := tg6NewPipe()
	s := &tg6DisputeScene{p: p}
	if twoMembers {
		s.otherTG = p.tg6AddMember()
	}
	_, second, original := p.tg6MergedPair()
	s.original = original
	if _, err := p.tg6Text("tapi ini transaksi baru", second.message, p.tgUser); err != nil {
		tg6ExtChk(err)
	}
	s.request = p.tg6Str(`SELECT r.id::text FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.household_id=$1 AND ri.decision->'decisionProvenance'->>'evidence_link_dispute'='true' ORDER BY r.created_at DESC LIMIT 1`, p.household)
	if s.request == "" {
		tg6ExtFail("the dispute produced no card")
	}
	p.seq += 2
	s.message = p.seq
	tg6ExtChk(p.tg.BindReviewMessage(p.ctx, s.request, p.chat, s.message, s.tg6CardText(p.chat)))
	if twoMembers {
		p.seq += 2
		s.other = p.seq
		tg6ExtChk(p.tg.BindReviewMessage(p.ctx, s.request, s.otherTG, s.other, s.tg6CardText(s.otherTG)))
	}
	return s
}

func (s *tg6DisputeScene) tg6CardText(chat int64) string {
	return s.p.tg6Str(`SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at LIMIT 1`, s.request, chat)
}

func (s *tg6DisputeScene) tg6CardMarkup() string {
	return s.p.tg6Str(`SELECT payload_json->>'reply_markup' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at LIMIT 1`, s.request, s.p.chat)
}

func (s *tg6DisputeScene) tg6Edit(chat, message int64) string {
	return s.p.tg6Str(`SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, chat, message)
}

func (s *tg6DisputeScene) tg6Latest() string {
	return s.p.tg6Str(`SELECT payload_json->>'text' FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'review_request_id'=$1 OR payload_json->>'outcome_request_id'=$1) ORDER BY created_at DESC,id DESC LIMIT 1`, s.request)
}

func (s *tg6DisputeScene) tg6PressIn(chat int64, data string, message int64) (string, error) {
	key := fmt.Sprintf("cb-%d-%d", testsupport.UniqueStamp(), tg6PressSeq.Add(1))
	raw := fmt.Sprintf(`{"callback_query":{"id":%q,"data":%q,"from":{"id":%d},"message":{"message_id":%d,"chat":{"id":%d}}}}`, key, data, chat, message, chat)
	var source string
	tg6ExtChk(s.p.pool.QueryRow(s.p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id::text`, s.p.household, key, []byte(key)).Scan(&source))
	s.p.tg6Exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, source, raw)
	return source, s.p.tg.Process(s.p.ctx, source)
}

func (s *tg6DisputeScene) tg6Item() string {
	return s.p.tg6Str(`SELECT ri.status FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.id=$1::uuid`, s.request)
}

func tg6DisputeCase(name string) error {
	return tg6ExtRecover(func() error {
		switch name {
		case "plain-card":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			text := s.tg6CardText(s.p.chat)
			for _, want := range []string{"Screenshot ini transaksi yang berbeda?", "Alasan: ", "Pilih Ya hanya kalau ini memang transaksi lain."} {
				if !tg6ContainsSub(text, want) {
					return fmt.Errorf("card lacks %q: %s", want, text)
				}
			}
			markup := s.tg6CardMarkup()
			for _, want := range []string{"Ya, transaksi berbeda", "review:dispute:confirm", "Batalkan koreksi", "review:dispute:reject"} {
				if !tg6ContainsSub(markup, want) {
					return fmt.Errorf("markup lacks %q: %s", want, markup)
				}
			}
			if tg6ContainsSub(markup, "Abaikan") || tg6ContainsSub(text, "Balas pesan ini") {
				return fmt.Errorf("the dispute card offers ignoring or a reply instruction: %s %s", text, markup)
			}
			return nil
		case "confirm-tap":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			if _, err := s.tg6PressIn(s.p.chat, "review:dispute:confirm", s.message); err != nil {
				return err
			}
			if got := s.tg6Edit(s.p.chat, s.message); !tg6ContainsSub(got, "✅ Tersimpan sebagai transaksi berbeda.") {
				return fmt.Errorf("the card says %q", got)
			}
			if s.p.tg6Confirmed() != 2 || s.p.tg6Staged() != 0 || s.tg6Item() != "RESOLVED" {
				return fmt.Errorf("confirmed=%d staged=%d item=%s", s.p.tg6Confirmed(), s.p.tg6Staged(), s.tg6Item())
			}
			return nil
		case "cancel-tap":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			before := s.p.tg6Snapshot(s.original)
			if _, err := s.tg6PressIn(s.p.chat, "review:dispute:reject", s.message); err != nil {
				return err
			}
			if got := s.tg6Edit(s.p.chat, s.message); !tg6ContainsSub(got, "✅ Koreksi dibatalkan.") {
				return fmt.Errorf("the card says %q", got)
			}
			if s.p.tg6Confirmed() != 1 || s.p.tg6Staged() != 0 || s.p.tg6Snapshot(s.original) != before {
				return fmt.Errorf("a cancel changed records: confirmed=%d staged=%d", s.p.tg6Confirmed(), s.p.tg6Staged())
			}
			return nil
		case "cancel-label-typed":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			if _, err := s.p.tg6Text("Batalkan koreksi", s.message, s.p.tgUser); err != nil {
				return err
			}
			if !tg6ContainsSub(s.tg6Latest(), "Koreksi dibatalkan.") || s.p.tg6Staged() != 0 {
				return fmt.Errorf("typed label did not cancel: %q", s.tg6Latest())
			}
			return nil
		case "confirm-label-typed":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			if _, err := s.p.tg6Text("ya, transaksi berbeda", 0, s.p.tgUser); err != nil {
				return err
			}
			if s.p.tg6Confirmed() != 2 {
				return fmt.Errorf("typed label did not confirm: confirmed=%d", s.p.tg6Confirmed())
			}
			return nil
		case "plain-yes-reshows":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			if _, err := s.p.tg6Text("ya", 0, s.p.tgUser); err != nil {
				return err
			}
			if got := s.tg6Latest(); !tg6ContainsSub(got, "Maaf, aku belum menangkap itu. Screenshot ini transaksi yang berbeda?") {
				return fmt.Errorf("the card says %q", got)
			}
			if s.p.tg6Confirmed() != 1 || s.p.tg6Staged() != 1 {
				return fmt.Errorf("a plain yes resolved the dispute: confirmed=%d staged=%d", s.p.tg6Confirmed(), s.p.tg6Staged())
			}
			return nil
		case "question-to-assistant":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			if _, err := s.p.tg6Text("kenapa harus dikonfirmasi?", s.message, s.p.tgUser); err != nil {
				return err
			}
			s.p.gw.mu.Lock()
			calls := s.p.gw.calls
			s.p.gw.mu.Unlock()
			if calls == 0 {
				return fmt.Errorf("the question never reached the assistant")
			}
			if got := s.tg6Edit(s.p.chat, s.message); got != "" {
				return fmt.Errorf("the card changed: %q", got)
			}
			if s.p.tg6Confirmed() != 1 || s.p.tg6Staged() != 1 {
				return fmt.Errorf("a question resolved the dispute")
			}
			return nil
		case "two-cards-plain-chat":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			s.p.tg6Exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',9000,now())`, s.p.household)
			if _, err := s.p.tg6Text("berapa pengeluaranku minggu ini?", 0, s.p.tgUser); err != nil {
				return err
			}
			s.p.gw.mu.Lock()
			calls := s.p.gw.calls
			s.p.gw.mu.Unlock()
			if calls == 0 || s.p.tg6Confirmed() != 1 {
				return fmt.Errorf("plain chat was swallowed: calls=%d", calls)
			}
			return nil
		case "foreign-button-refused":
			s := tg6NewDisputeScene(false)
			defer s.p.pool.Close()
			for _, data := range []string{"review:dup:new", "review:dupm:1000", "review:confirm", "review:ignore"} {
				if _, err := s.tg6PressIn(s.p.chat, data, s.message); err != nil {
					return fmt.Errorf("%s: %v", data, err)
				}
			}
			if got := s.tg6Edit(s.p.chat, s.message); !tg6ContainsSub(got, "Screenshot ini transaksi yang berbeda?") || !tg6ContainsSub(got, "tidak") {
				return fmt.Errorf("the card says %q", got)
			}
			if s.p.tg6Confirmed() != 1 || s.p.tg6Staged() != 1 || s.tg6Item() == "RESOLVED" {
				return fmt.Errorf("a foreign button resolved the dispute")
			}
			return nil
		case "other-member-copy":
			s := tg6NewDisputeScene(true)
			defer s.p.pool.Close()
			if _, err := s.tg6PressIn(s.p.chat, "review:dispute:confirm", s.message); err != nil {
				return err
			}
			if s.p.tg6N(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2`, s.otherTG, s.other) != 1 {
				return fmt.Errorf("the other member's copy was not closed")
			}
			if _, err := s.tg6PressIn(s.otherTG, "review:dispute:confirm", s.other); err != nil {
				return err
			}
			if s.p.tg6Confirmed() != 2 {
				return fmt.Errorf("a late tap recorded again: confirmed=%d", s.p.tg6Confirmed())
			}
			return nil
		case "two-members-race":
			s := tg6NewDisputeScene(true)
			defer s.p.pool.Close()
			var wg sync.WaitGroup
			errCh := make(chan error, 2)
			for _, target := range []struct {
				chat, message int64
			}{{s.p.chat, s.message}, {s.otherTG, s.other}} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					if _, err := s.tg6PressIn(target.chat, "review:dispute:confirm", target.message); err != nil {
						errCh <- err
					}
				}()
			}
			wg.Wait()
			close(errCh)
			for e := range errCh {
				return e
			}
			if s.p.tg6Confirmed() != 2 || s.p.tg6Staged() != 0 || s.p.tg6N(`SELECT count(*) FROM audit_log WHERE entity_type='transaction' AND action='CONFIRM_EVIDENCE_DISPUTE' AND household_id=$1`, s.p.household) != 1 {
				return fmt.Errorf("a double answer recorded twice: confirmed=%d staged=%d", s.p.tg6Confirmed(), s.p.tg6Staged())
			}
			return nil
		}
		return fmt.Errorf("unknown dispute case %q", name)
	})
}

func init() {
	telegram.RegisterTear(tg6ExtDef())
}

var tg6DocCases = []string{"finishes-same-card", "continues-next-review", "cannot-read-again", "falls-back-notice", "later-notice-not-swallowed", "reread-nonfinancial", "reread-wealth", "reread-classify-fails", "reread-unpaid-invoice", "takes-live-slot"}

var tg6DisputeCases = []string{"plain-card", "confirm-tap", "cancel-tap", "cancel-label-typed", "confirm-label-typed", "plain-yes-reshows", "question-to-assistant", "two-cards-plain-chat", "foreign-button-refused", "other-member-copy", "two-members-race"}

func tg6ExtBatches() [][][2]string {
	var all [][2]string
	for _, n := range tg6DocCases {
		all = append(all, [2]string{"doc", n})
	}
	for _, n := range tg6DisputeCases {
		all = append(all, [2]string{"dispute", n})
	}
	var groups [][][2]string
	for len(all) > 0 {
		n := 4
		if len(all) < n {
			n = len(all)
		}
		groups = append(groups, all[:n])
		all = all[n:]
	}
	return groups
}

func tg6ExtDef() tearhost.TestDef {
	runOne := func(op, name string) error {
		switch op {
		case "doc":
			return tg6DocCase(name)
		case "dispute":
			return tg6DisputeCase(name)
		}
		return fmt.Errorf("unknown ext op %q", op)
	}
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "tg6-ext", MaxSteps: 4, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			var ch []tearhost.Choice
			for _, n := range tg6DocCases {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "doc", "case": n}, 1))
			}
			for _, n := range tg6DisputeCases {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "dispute", "case": n}, 1))
			}
			for i := range tg6ExtBatches() {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "chunk", "case": fmt.Sprint(i)}, 8))
			}
			return ch, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op struct {
				Op   string `json:"op"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			if op.Op == "chunk" {
				var idx int
				if _, err := fmt.Sscanf(op.Case, "%d", &idx); err != nil {
					return nil, fmt.Errorf("bad chunk %q", op.Case)
				}
				groups := tg6ExtBatches()
				if idx < 0 || idx >= len(groups) {
					return nil, fmt.Errorf("bad chunk %d", idx)
				}
				for _, b := range groups[idx] {
					if err := runOne(b[0], b[1]); err != nil {
						return nil, fmt.Errorf("%s/%s: %w", b[0], b[1], err)
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "chunk", "case": op.Case})
				return b, nil
			}
			if err := runOne(op.Op, op.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": op.Op, "case": op.Case})
			return b, nil
		},
	}
}
