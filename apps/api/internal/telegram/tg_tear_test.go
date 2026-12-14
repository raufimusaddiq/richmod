package telegram

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(tgDef())
}

type tgApp struct {
	pool    *pgxpool.Pool
	h       *Handler
	store   *PostgreSQLStore
	hh      string
	foreign string
	user    string
	tgID    int64
	chatID  int64
	stamp   string
	mu      sync.Mutex
	fake    *tgFake
}

type tgFake struct {
	mu    sync.Mutex
	err   error
	kind  string
	calls int
	input CaptureInput
	image ImageInput
	cb    string
	token string
}

func (f *tgFake) Link(_ context.Context, in CaptureInput, tok string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "link"
	f.input = in
	f.token = tok
	return true, f.err
}
func (f *tgFake) CaptureImage(_ context.Context, in ImageInput) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "image"
	f.image = in
	return true, f.err
}
func (f *tgFake) Capture(_ context.Context, in CaptureInput) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "text"
	f.input = in
	return true, f.err
}
func (f *tgFake) CaptureCallback(_ context.Context, in CaptureInput, cb string, _, _ int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "callback"
	f.cb = cb
	return true, f.err
}

func (f *tgFake) muLock() {}

type tgAction struct {
	Op        string `json:"op"`
	Secret    string `json:"secret"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	TokenLen  int    `json:"tokenLen"`
	Data      string `json:"data"`
	UserState string `json:"userState"`
	ReplyTo   int64  `json:"replyTo"`
	FailErr   bool   `json:"failErr"`
	Unauth    bool   `json:"unauth"`
}

type tgReply struct {
	Op     string `json:"op"`
	Status int    `json:"status"`
	Kind   string `json:"kind,omitempty"`
	Body   string `json:"body,omitempty"`
}

type tgFull struct {
	mu sync.Mutex
	tgFake
}

func (f *tgFull) Link(c context.Context, in CaptureInput, tok string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "link"
	f.input = in
	f.token = tok
	return true, f.err
}
func (f *tgFull) CaptureImage(c context.Context, in ImageInput) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "image"
	f.image = in
	return true, f.err
}
func (f *tgFull) Capture(c context.Context, in CaptureInput) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "text"
	f.input = in
	return true, f.err
}
func (f *tgFull) CaptureCallback(c context.Context, in CaptureInput, cb string, _, _ int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.kind = "callback"
	f.cb = cb
	return true, f.err
}

func (f *tgFull) reset(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
	f.calls = 0
	f.kind = ""
	f.token = ""
	f.cb = ""
}

func tgDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "telegram-model", Description: "webhook secret, routing (start/photo/document/callback/text), replay dedupe, live-card reply job, link lifecycle, unauthorized hides identity", MaxSteps: 12, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &struct{}{} },
		Open:     tgOpen,
		Close:    func(app any) error { app.(*tgApp).pool.Close(); return nil },
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"hh": app.(*tgApp).hh})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("webhook-route", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("webhook-route")},
					tearhost.GenField{Name: "secret", Gen: tearhost.GElement("ok", "wrong", "")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("text", "start", "photo", "document-jpeg", "document-pdf", "callback-valid", "callback-invalid", "group", "no-from", "malformed", "zero-update")},
					tearhost.GenField{Name: "tokenLen", Gen: tearhost.GElement(10, 19, 20, 25, 128, 129)},
					tearhost.GenField{Name: "data", Gen: tearhost.GElement("review:own", "review:catpage:12", "admin:delete", "review:cat:../../x", "review:catpage:-1", "review:catpage:99999", "pending:action:maybe")},
					tearhost.GenField{Name: "failErr", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "unauth", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("store-capture", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("store-capture")},
					tearhost.GenField{Name: "userState", Gen: tearhost.GElement("active", "inactive-user", "inactive-member", "inactive-identity", "unknown")},
					tearhost.GenField{Name: "replyTo", Gen: tearhost.GElement(0, 99, 5555)},
				), 2),
				tearhost.Generated("store-replay", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("store-replay")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("text", "image")},
				), 1),
				tearhost.Generated("link-lifecycle", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("link-lifecycle")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("valid", "expired", "revoked", "bound-id", "fresh-after-consume")},
				), 1),
				tearhost.Generated("live-card-reply", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("live-card-reply")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("live-recipient", "live-message-row", "finished", "unrelated", "awaiting-merchant")},
				), 1),
				tearhost.Generated("callback-validity", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("callback-validity")},
					tearhost.GenField{Name: "data", Gen: tearhost.GElement("review:expense", "review:cat:8a97e069-0278-4f49-9195-fbbfe81fdfd5", "review:cat:", "review:catpage:0", "review:catpage:99999", "pending:batch:yes", "pending:action:maybe", "review:bank:a/b", "")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := tgRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: tgRound,
	}
}

func tgOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "telegram-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	bg := context.Background()
	a := &tgApp{pool: pool, stamp: stamp, tgID: int64(900000000 + time.Now().UnixNano()%9000000000), chatID: 777001}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&a.hh); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'TG','unused') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)).Scan(&a.user); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.hh, a.user); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.tgID, a.hh, a.user); err != nil {
		return fail(err)
	}
	a.store = NewPostgreSQLStore(pool)
	a.fake = &tgFake{}
	a.h = NewHandler(a.fake, "webhook-secret")
	return a, nil
}

func tgBody(a *tgApp, act tgAction) (string, string) {
	switch act.Kind {
	case "text":
		return fmt.Sprintf(`{"update_id":9001,"message":{"message_id":7,"from":{"id":%d},"chat":{"id":%d,"type":"private"},"text":"makan siang 50rb"}}`, a.tgID, a.chatID), "text"
	case "start":
		tok := strings.Repeat("t", act.TokenLen)
		return fmt.Sprintf(`{"update_id":9002,"message":{"from":{"id":%d},"chat":{"type":"private"},"text":%q}}`, a.tgID, "/start "+tok), "start"
	case "photo":
		return fmt.Sprintf(`{"update_id":9003,"message":{"message_id":55,"from":{"id":%d},"chat":{"id":%d,"type":"private"},"photo":[{"file_id":"small","width":100,"height":100},{"file_id":"large","width":1000,"height":1000}]}}`, a.tgID, a.chatID), "image"
	case "document-jpeg":
		return fmt.Sprintf(`{"update_id":9004,"message":{"from":{"id":%d},"chat":{"id":%d,"type":"private"},"document":{"file_id":"doc1","file_name":"slip.jpg","mime_type":"image/jpeg"}}}`, a.tgID, a.chatID), "image"
	case "document-pdf":
		return fmt.Sprintf(`{"update_id":9005,"message":{"from":{"id":%d},"chat":{"id":%d,"type":"private"},"document":{"file_id":"doc1","file_name":"x.pdf","mime_type":"application/pdf"},"text":"hi"}}`, a.tgID, a.chatID), "text"
	case "callback-valid", "callback-invalid":
		return fmt.Sprintf(`{"update_id":9006,"callback_query":{"id":"cb1","from":{"id":%d},"data":%q,"message":{"message_id":99,"chat":{"id":%d,"type":"private"}}}}`, a.tgID, act.Data, a.chatID), "callback"
	case "group":
		return fmt.Sprintf(`{"update_id":9007,"message":{"from":{"id":%d},"chat":{"type":"group"},"text":"hi"}}`, a.tgID), "none"
	case "no-from":
		return `{"update_id":9008,"message":{"chat":{"type":"private"},"text":"hi"}}`, "none"
	case "malformed":
		return `not json`, "none"
	case "zero-update":
		return `{"update_id":0}`, "none"
	}
	return "", "none"
}

func tgExpectedKind(act tgAction) (string, int) {
	switch act.Kind {
	case "malformed", "zero-update":
		return "", http.StatusBadRequest
	case "group", "no-from":
		return "", http.StatusNoContent
	case "start":
		if act.TokenLen < 20 || act.TokenLen > 128 {
			return "text", http.StatusNoContent
		}
		return "link", http.StatusNoContent
	case "photo", "document-jpeg":
		return "image", http.StatusNoContent
	case "document-pdf":
		return "text", http.StatusNoContent
	case "text":
		return "text", http.StatusNoContent
	case "callback-valid":
		if validCallbackAction(act.Data) {
			return "callback", http.StatusOK
		}
		return "", http.StatusOK
	case "callback-invalid":
		return "", http.StatusOK
	}
	return "", http.StatusNoContent
}

func tgRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*tgApp)
	acts := make([]tgAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]tgReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = tgDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i, r := range replies {
		if err := tgJudge(a, acts[i], r); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func tgDo(a *tgApp, act tgAction) tgReply {
	ctx := context.Background()
	switch act.Op {
	case "webhook-route":
		var err error
		if act.FailErr {
			err = errors.New("database unavailable")
		} else if act.Unauth {
			err = ErrUnauthorized
		}
		fake := &tgFake{err: err}
		h := NewHandler(fake, "webhook-secret")
		body, _ := tgBody(a, act)
		secretVal := "webhook-secret"
		if act.Secret == "wrong" {
			secretVal = "wrong"
		} else if act.Secret == "" {
			secretVal = ""
		}
		req := httptest.NewRequest(http.MethodPost, "/webhooks/telegram", strings.NewReader(body))
		if secretVal != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", secretVal)
		}
		rec := httptest.NewRecorder()
		h.Webhook(rec, req)
		fake.mu.Lock()
		kind := fake.kind
		fimg := fake.image.FileID
		fake.mu.Unlock()
		return tgReply{Op: act.Op, Status: rec.Code, Kind: kind + "|" + fimg, Body: rec.Body.String()}
	case "callback-validity":
		ok := validCallbackAction(act.Data)
		return tgReply{Op: act.Op, Status: boolInt(ok), Kind: act.Data}
	case "store-replay":
		var created1, created2 bool
		var err error
		uid := int64(910000 + time.Now().UnixNano()%100000)
		raw := []byte(fmt.Sprintf(`{"update_id":%d}`, uid))
		if act.Kind == "image" {
			_, err = a.store.CaptureImage(ctx, ImageInput{CaptureInput: CaptureInput{UpdateID: uid, TelegramUserID: a.tgID, RawPayload: raw}, FileID: "f1", FileName: "p.jpg", MIMEType: "image/jpeg"})
			created2, err = a.store.CaptureImage(ctx, ImageInput{CaptureInput: CaptureInput{UpdateID: uid, TelegramUserID: a.tgID, RawPayload: raw}, FileID: "f1", FileName: "p.jpg", MIMEType: "image/jpeg"})
			_ = created1
			if err != nil {
				return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
			}
			return tgReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("%v", created2)}
		}
		created1, err = a.store.Capture(ctx, CaptureInput{UpdateID: uid, TelegramUserID: a.tgID, RawPayload: raw})
		created2, err = a.store.Capture(ctx, CaptureInput{UpdateID: uid, TelegramUserID: a.tgID, RawPayload: raw})
		if err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		return tgReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("%v/%v", created1, created2)}
	case "store-capture":
		return tgStoreCapture(a, act)
	case "link-lifecycle":
		return tgLinkLifecycle(a, act)
	case "live-card-reply":
		return tgLiveCardReply(a, act)
	}
	return tgReply{Op: act.Op, Status: -1}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func tgJudge(a *tgApp, act tgAction, r tgReply) error {
	switch act.Op {
	case "webhook-route":
		if act.Secret == "wrong" {
			if r.Status != http.StatusUnauthorized || strings.SplitN(r.Kind, "|", 2)[0] != "" {
				return tearhost.Assert("tg-secret-required", "wrong secret accepted")
			}
			return nil
		}
		if act.Secret == "" {
			if r.Status != http.StatusUnauthorized || strings.SplitN(r.Kind, "|", 2)[0] != "" {
				return tearhost.Assert("tg-secret-required", "missing secret accepted")
			}
			return nil
		}
		wantKind, wantStatus := tgExpectedKind(act)
		if act.Unauth && !act.FailErr && wantKind != "" && act.Kind != "callback-valid" {
			if r.Status != http.StatusNoContent || r.Body != "" {
				return tearhost.Assert("tg-unauth-hides-identity", "unauthorized leaked body/status")
			}
			return nil
		}
		if act.FailErr && wantKind != "" {
			if act.Kind == "callback-valid" && !validCallbackAction(act.Data) {
				wantKind = ""
			}
			if wantKind != "" {
				if r.Status != http.StatusInternalServerError || strings.Contains(r.Body, "answerCallbackQuery") || strings.Contains(r.Body, "database") {
					return tearhost.Assert("tg-store-error-500-no-leak", fmt.Sprintf("kind=%s status=%d body=%s", act.Kind, r.Status, r.Body))
				}
				return nil
			}
		}
		if act.Kind == "callback-valid" || act.Kind == "callback-invalid" {
			if r.Status != http.StatusOK || (validCallbackAction(act.Data) && act.Kind == "callback-valid" && !strings.HasPrefix(r.Kind, "callback")) {
				return tearhost.Assert("tg-callback-routing", fmt.Sprintf("data=%q kind=%s status=%d", act.Data, r.Kind, r.Status))
			}
			if act.Kind == "callback-valid" && validCallbackAction(act.Data) && !strings.Contains(r.Body, "answerCallbackQuery") {
				return tearhost.Assert("tg-callback-answered", "valid callback not answered")
			}
			return nil
		}
		gotKind := strings.SplitN(r.Kind, "|", 2)[0]
		if gotKind != wantKind || r.Status != wantStatus {
			return tearhost.Assert("tg-webhook-routing", fmt.Sprintf("kind=%s tokenLen=%d got kind=%q status=%d want %q/%d", act.Kind, act.TokenLen, r.Kind, r.Status, wantKind, wantStatus))
		}
		if act.Kind == "photo" && !strings.HasSuffix(r.Kind, "|large") {
			return tearhost.Assert("tg-photo-largest", "file="+r.Kind)
		}
	case "callback-validity":
		want := tgCallbackWant(act.Data)
		if (r.Status == 1) != want {
			return tearhost.Assert("tg-callback-validity", act.Data)
		}
	case "store-replay":
		if r.Status != 200 {
			return tearhost.Assert("tg-replay", r.Body)
		}
		if act.Kind == "image" {
			if r.Kind != "false" {
				return tearhost.Assert("tg-replay", "image replay created second: "+r.Kind)
			}
		} else if !strings.HasSuffix(r.Kind, "/false") {
			return tearhost.Assert("tg-replay", "text replay created second: "+r.Kind)
		}
	case "store-capture":
		if act.UserState == "active" {
			if r.Status != 200 {
				return tearhost.Assert("tg-store-capture", r.Body)
			}
		} else if r.Status != 401 {
			return tearhost.Assert("tg-unauthorized-store", fmt.Sprintf("state=%s status=%d", act.UserState, r.Status))
		}
	case "link-lifecycle":
		if act.Kind == "valid" || act.Kind == "fresh-after-consume" {
			if r.Status != 200 {
				return tearhost.Assert("tg-link-binds", fmt.Sprintf("kind=%s %s", act.Kind, r.Body))
			}
		} else if r.Status != 401 {
			return tearhost.Assert("tg-link-refused", fmt.Sprintf("kind=%s status=%d body=%s", act.Kind, r.Status, r.Body))
		}
	case "live-card-reply":
		want := "PROCESS_TELEGRAM_TEXT"
		if act.Kind == "live-recipient" || act.Kind == "live-message-row" || act.Kind == "awaiting-merchant" {
			want = "PROCESS_TELEGRAM_CARD_ANSWER"
		}
		if r.Kind != want {
			return tearhost.Assert("tg-live-card-job", fmt.Sprintf("kind=%s got %q want %s status=%d body=%s", act.Kind, r.Kind, want, r.Status, r.Body))
		}
	}
	return nil
}

func tgCallbackWant(s string) bool {
	switch s {
	case "review:expense", "review:cat:8a97e069-0278-4f49-9195-fbbfe81fdfd5", "review:catpage:0", "pending:batch:yes":
		return true
	}
	return false
}

func tgStoreCapture(a *tgApp, act tgAction) tgReply {
	ctx := context.Background()
	uid := int64(920000 + time.Now().UnixNano()%100000)
	raw := []byte(fmt.Sprintf(`{"update_id":%d,"message":{"message_id":1,"reply_to_message":{"message_id":%d},"chat":{"id":%d},"text":"hi"}}`, uid, act.ReplyTo, a.chatID))
	switch act.UserState {
	case "unknown":
		_, err := a.store.Capture(ctx, CaptureInput{UpdateID: uid, TelegramUserID: a.tgID + 999999, RawPayload: raw})
		if errors.Is(err, ErrUnauthorized) {
			return tgReply{Op: act.Op, Status: 401}
		}
		return tgReply{Op: act.Op, Status: 500, Body: fmt.Sprint(err)}
	case "inactive-user", "inactive-member", "inactive-identity":
		bad := a.tgID + int64(time.Now().UnixNano()%1000000) + 777
		email := fmt.Sprintf("inactive-%d@example.test", bad)
		userActive := act.UserState != "inactive-user"
		memberActive := act.UserState != "inactive-member"
		identityActive := act.UserState != "inactive-identity"
		var badUser string
		if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,active) VALUES($1,'X','x',$2) RETURNING id`, email, userActive).Scan(&badUser); err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role,active) VALUES($1,$2,'MEMBER',$3)`, a.hh, badUser, memberActive)
		_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,$4)`, bad, a.hh, badUser, identityActive)
		_, err := a.store.Capture(ctx, CaptureInput{UpdateID: uid, TelegramUserID: bad, RawPayload: raw})
		if errors.Is(err, ErrUnauthorized) {
			return tgReply{Op: act.Op, Status: 401}
		}
		if err == nil {
			return tgReply{Op: act.Op, Status: 200}
		}
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	default:
		created, err := a.store.Capture(ctx, CaptureInput{UpdateID: uid, TelegramUserID: a.tgID, RawPayload: raw})
		if err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		_ = created
		return tgReply{Op: act.Op, Status: 200}
	}
}

func tgLinkLifecycle(a *tgApp, act tgAction) tgReply {
	ctx := context.Background()
	uid := int64(930000 + time.Now().UnixNano()%100000)
	token := fmt.Sprintf("linktok-%d-%s", uid, act.Kind)
	digest := sha256.Sum256([]byte(token))
	freshTG := a.tgID + int64(time.Now().UnixNano()%500000) + 31337
	status := "PENDING"
	expiry := "now()+interval '1 hour'"
	if act.Kind == "expired" {
		expiry = "now()-interval '1 hour'"
	}
	if act.Kind == "revoked" {
		status = "REVOKED"
	}
	if act.Kind == "bound-id" {
		freshTG = a.tgID
	}
	var invitee string
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Inv','unused') RETURNING id`, fmt.Sprintf("tg-invitee-%d-%d@example.test", uid, time.Now().UnixNano())).Scan(&invitee); err != nil {
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, a.hh, invitee); err != nil {
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO telegram_link_invite(token_hash,household_id,user_id,status,expires_at,created_by_user_id) VALUES($1,$2,$3,$4,`+expiry+`,$5)`, digest[:], a.hh, invitee, status, a.user); err != nil {
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	raw := []byte(fmt.Sprintf(`{"update_id":%d}`, uid))
	linked, err := a.store.Link(ctx, CaptureInput{UpdateID: uid, TelegramUserID: freshTG, RawPayload: raw}, token)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			return tgReply{Op: act.Op, Status: 401}
		}
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	_ = struct{}{}
	_, err2 := a.store.Link(ctx, CaptureInput{UpdateID: uid + 1, TelegramUserID: freshTG, RawPayload: raw}, token)
	if act.Kind == "valid" || act.Kind == "fresh-after-consume" {
		if !linked || !errors.Is(err2, ErrUnauthorized) {
			return tgReply{Op: act.Op, Status: 500, Body: fmt.Sprintf("linked=%v secondErr=%v", linked, err2)}
		}
		var st string
		_ = a.pool.QueryRow(ctx, `SELECT status FROM telegram_link_invite WHERE token_hash=$1`, digest[:]).Scan(&st)
		if st != "CONSUMED" {
			return tgReply{Op: act.Op, Status: 500, Body: "invite status=" + st}
		}
	}
	return tgReply{Op: act.Op, Status: 200}
}

func tgLiveCardReply(a *tgApp, act tgAction) tgReply {
	ctx := context.Background()
	uid := int64(940000000 + time.Now().UnixNano()%90000000)
	msgID := int64(880000000 + time.Now().UnixNano()%90000000)
	replyTo := int64(0)
	var itemID, reqID, srcID string
	_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("tg-live-%d", uid), []byte(fmt.Sprint(uid))).Scan(&srcID)
	itemStatus := "OPEN"
	if act.Kind == "finished" {
		itemStatus = "RESOLVED"
	}
	resolvedAt := "NULL"
	if itemStatus == "RESOLVED" {
		resolvedAt = "now()"
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY',$3,`+resolvedAt+`,'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.hh, srcID, itemStatus).Scan(&itemID); err != nil {
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	reqStatus := "OPEN"
	if act.Kind == "finished" {
		reqStatus = "RESOLVED"
	}
	reqResolved := "NULL"
	if reqStatus == "RESOLVED" {
		reqResolved = "now()"
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status,resolved_at) VALUES($1,$2,'AMBIGUOUS_CATEGORY',$3,`+reqResolved+`) RETURNING id`, itemID, a.hh, reqStatus).Scan(&reqID); err != nil {
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	var recipID string
	if act.Kind == "live-message-row" {
		if err := a.pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id) VALUES($1,$2) RETURNING id`, reqID, a.chatID).Scan(&recipID); err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3,$4,$5)`, a.hh, reqID, recipID, a.chatID, msgID); err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		replyTo = msgID
	} else if act.Kind == "awaiting-merchant" {
		if _, err := a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reqID, a.chatID, msgID); err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_MERCHANT_DECISION')`, reqID); err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		replyTo = msgID
	} else {
		if _, err := a.pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id) VALUES($1,$2,$3)`, reqID, a.chatID, msgID); err != nil {
			return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
		}
		if act.Kind == "live-recipient" {
			replyTo = msgID

		} else if act.Kind == "unrelated" {
			replyTo = msgID + 424242
		} else {
			replyTo = msgID
		}
	}
	raw := []byte(fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"reply_to_message":{"message_id":%d},"chat":{"id":%d},"text":"jawaban"}}`, uid, replyTo+1, replyTo, a.chatID))
	if _, err := a.store.Capture(ctx, CaptureInput{UpdateID: uid, TelegramUserID: a.tgID, RawPayload: raw}); err != nil {
		return tgReply{Op: act.Op, Status: 500, Body: err.Error()}
	}
	var jobType string
	var srcID2 string
	_ = a.pool.QueryRow(ctx, `SELECT id::text FROM source_event WHERE external_id=$1 ORDER BY created_at DESC LIMIT 1`, "telegram:update:"+strconv.FormatInt(uid, 10)).Scan(&srcID2)
	if srcID2 != "" {
		_ = a.pool.QueryRow(ctx, `SELECT type FROM job WHERE payload_json->>'source_event_id'=$1 ORDER BY created_at DESC LIMIT 1`, srcID2).Scan(&jobType)
	}
	if jobType == "" {
		var cnt int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE payload_json->>'source_event_id'=$1`, srcID2).Scan(&cnt)
		var raw2 string
		_ = a.pool.QueryRow(ctx, `SELECT payload_json::text FROM source_event_payload WHERE source_event_id=$1`, srcID2).Scan(&raw2)
		return tgReply{Op: act.Op, Status: 500, Body: fmt.Sprintf("no job uid=%d src=%s cnt=%d raw=%s update=%s", uid, srcID2, cnt, raw2[:min(120, len(raw2))], string(raw))}
	}
	return tgReply{Op: act.Op, Status: 200, Kind: jobType}
}

var _ = sha256.Sum256
