package telegram_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/blob"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/document"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

type scriptGW struct {
	mu         sync.Mutex
	extraction json.RawMessage
	agent      func(call int, request gateway.AgentRequest) gateway.AgentResponse
	calls      int
}

func (g *scriptGW) NativeToolCall(context.Context, string, string, any, []gateway.ToolDefinition, ...gateway.NativeToolOptions) (gateway.ToolCall, gateway.Metadata, error) {
	return gateway.ToolCall{CallID: "extract", Name: "extract_transaction_screenshot", Arguments: g.extraction}, gateway.Metadata{Model: "stub-vision"}, nil
}

func (g *scriptGW) AgentTurn(_ context.Context, _ string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.mu.Lock()
	call := g.calls
	g.calls++
	g.mu.Unlock()
	if g.agent != nil {
		return g.agent(call, request), nil
	}
	return gateway.AgentResponse{Text: "Baik."}, nil
}

func disputeCall(call int, _ gateway.AgentRequest) gateway.AgentResponse {
	if call%2 == 0 {
		return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: fmt.Sprintf("dispute-%d", call), Name: "dispute_evidence_link", Arguments: []byte(`{}`)}}}
	}
	return gateway.AgentResponse{Text: "Baik."}
}

type pipe struct {
	t                     *testing.T
	ctx                   context.Context
	pool                  *pgxpool.Pool
	gw                    *scriptGW
	docs                  *document.Processor
	tg                    *telegram.Processor
	household, user       string
	tgUser, chat          int64
	catFood, catGroceries string
	seq                   int64
	storage               *blob.Store
}

type upload struct {
	source, document string
	message          int64
}

func newPipe(t *testing.T) *pipe {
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
	stamp := testsupport.UniqueStamp()
	p := &pipe{t: t, ctx: ctx, pool: pool, tgUser: 1_000_000_000 + stamp%1_000_000_000, seq: 100}
	p.chat = p.tgUser
	p.must(pool.QueryRow(ctx, `INSERT INTO household(name) VALUES($1) RETURNING id::text`, fmt.Sprintf("Dispute pipeline %d", stamp)).Scan(&p.household))
	p.must(pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id::text`, fmt.Sprintf("pipe-%d@example.test", stamp)).Scan(&p.user))
	p.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, p.household, p.user)
	p.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, p.tgUser, p.household, p.user)
	p.must(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-and-drink') RETURNING id::text`, p.household).Scan(&p.catFood))
	p.must(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id::text`, p.household).Scan(&p.catGroceries))
	store, err := blob.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-30 * time.Minute).In(time.FixedZone("WIB", 7*3600)).Truncate(time.Minute).Format(time.RFC3339)
	extraction := fmt.Sprintf(`{"account_hint":"","payment_status":"PAID","confidence":0.97,"transactions":[{"direction":"OUT","amount":"7500","currency":"IDR","transaction_at":%q,"merchant":"Synthetic Store","description":"Payment to Synthetic Store","category_slug":"food-and-drink","category_confidence":0.96,"confidence":0.97,"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-DISPUTE-REPEAT"}],"transaction_time_precision":"TIME"}]}`, at)
	p.gw = &scriptGW{extraction: json.RawMessage(extraction), agent: disputeCall}
	p.docs = document.NewProcessorWithStorage(pool, p.gw, store)
	p.tg = telegram.NewProcessor(pool, p.gw)
	p.storage = store
	return p
}

func (p *pipe) must(err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatal(err)
	}
}

func (p *pipe) exec(sql string, args ...any) {
	p.t.Helper()
	_, err := p.pool.Exec(p.ctx, sql, args...)
	p.must(err)
}

func (p *pipe) str(sql string, args ...any) string {
	p.t.Helper()
	var v *string
	if err := p.pool.QueryRow(p.ctx, sql, args...).Scan(&v); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		p.t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func (p *pipe) n(sql string, args ...any) int {
	p.t.Helper()
	var v int
	p.must(p.pool.QueryRow(p.ctx, sql, args...).Scan(&v))
	return v
}

func (p *pipe) upload() upload {
	p.t.Helper()
	p.seq += 2
	stamp := testsupport.UniqueStamp()
	u := upload{message: p.seq}
	p.must(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'RECEIVED',$4,$5) RETURNING id::text`, p.household, fmt.Sprintf("img-%d", stamp), []byte(fmt.Sprintf("img-%d", stamp)), u.message, p.chat).Scan(&u.source))
	ref := fmt.Sprintf("%s/%d.jpg", p.household, stamp)
	p.must(p.storage.Put(p.ctx, ref, []byte("synthetic"), "image/jpeg"))
	var attachment string
	p.must(p.pool.QueryRow(p.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',9,1,1,$3) RETURNING id::text`, p.household, []byte(fmt.Sprintf("h-%d", stamp)), ref).Scan(&attachment))
	p.must(p.pool.QueryRow(p.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','EWALLET_SCREENSHOT') RETURNING id::text`, p.household, u.source, attachment).Scan(&u.document))
	p.must(p.docs.ProcessScreenshot(p.ctx, u.document))
	return u
}

func (p *pipe) text(body string, replyTo int64, from int64) (string, error) {
	p.t.Helper()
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
	p.must(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id::text`, p.household, fmt.Sprintf("txt-%d", stamp), []byte(fmt.Sprintf("txt-%d", stamp))).Scan(&source))
	p.exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, source, string(raw))
	return source, p.tg.Process(p.ctx, source)
}

var pressSequence atomic.Int64

func (p *pipe) press(data string, message int64, from int64) (string, error) {
	p.t.Helper()
	key := fmt.Sprintf("cb-%d-%d", testsupport.UniqueStamp(), pressSequence.Add(1))
	raw, _ := json.Marshal(map[string]any{"callback_query": map[string]any{"id": key, "data": data, "from": map[string]any{"id": from}, "message": map[string]any{"message_id": message, "chat": map[string]any{"id": p.chat}}}})
	var source string
	p.must(p.pool.QueryRow(p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id::text`, p.household, key, []byte(key)).Scan(&source))
	p.exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, source, string(raw))
	return source, p.tg.Process(p.ctx, source)
}

func (p *pipe) card() int64 {
	p.t.Helper()
	request := p.str(`SELECT r.id::text FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.household_id=$1 AND r.status IN ('OPEN','PENDING_SEND') AND ri.decision->'decisionProvenance'->>'evidence_link_dispute'='true' ORDER BY r.created_at DESC LIMIT 1`, p.household)
	if request == "" {
		p.t.Fatal("no open dispute card")
	}
	p.seq += 2
	p.exec(`UPDATE review_request_recipient SET telegram_message_id=$2 WHERE review_request_id=$1::uuid AND telegram_chat_id=$3`, request, p.seq, p.chat)
	p.exec(`UPDATE review_request SET status='OPEN' WHERE id=$1::uuid AND status='PENDING_SEND'`, request)
	return p.seq
}

func (p *pipe) markupOf(request string) string {
	return p.str(`SELECT COALESCE(string_agg(payload_json->>'reply_markup',' '),'') FROM job WHERE payload_json->>'review_request_id'=$1`, request)
}

func (p *pipe) confirmed() int {
	return p.n(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, p.household)
}

func (p *pipe) staged() int {
	return p.n(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'`, p.household)
}

func (p *pipe) stagedID() string {
	return p.str(`SELECT id::text FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW' ORDER BY created_at DESC LIMIT 1`, p.household)
}

func (p *pipe) toolStatus(source string) string {
	return p.str(`SELECT public_context_json->>'status' FROM telegram_conversation_turn WHERE source_event_id=$1::uuid AND tool_name='dispute_evidence_link' ORDER BY created_at DESC LIMIT 1`, source)
}

func (p *pipe) mergedPair() (first, second upload, originalTx string) {
	p.t.Helper()
	first = p.upload()
	second = p.upload()
	if got := p.str(`SELECT proposal_status FROM transaction_proposal WHERE source_event_id=$1::uuid`, second.source); got != "MERGED" {
		p.t.Fatalf("second screenshot proposal = %q, want MERGED (real pipeline)", got)
	}
	originalTx = p.str(`SELECT transaction_id::text FROM transaction_evidence WHERE source_event_id=$1::uuid`, first.source)
	return first, second, originalTx
}

type txSnapshot struct{ status, category, merchant, updated, amount string }

func (p *pipe) snapshot(id string) txSnapshot {
	p.t.Helper()
	return txSnapshot{
		status:   p.str(`SELECT status FROM transaction WHERE id=$1::uuid`, id),
		category: p.str(`SELECT category_id::text FROM transaction WHERE id=$1::uuid`, id),
		merchant: p.str(`SELECT merchant_id::text FROM transaction WHERE id=$1::uuid`, id),
		updated:  p.str(`SELECT updated_at::text FROM transaction WHERE id=$1::uuid`, id),
		amount:   p.str(`SELECT amount::text FROM transaction WHERE id=$1::uuid`, id),
	}
}
