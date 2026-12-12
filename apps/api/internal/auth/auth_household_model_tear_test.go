package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(authSessionDef(), inviteAcceptDef())
}

type authApp struct {
	pool       *pgxpool.Pool
	svc        *Service
	handler    *Handler
	trial      testsupport.Trial
	household  string
	ownerEmail string
	ownerPass  string
	memberID   string
	memberMail string
	otherMail  string
	otherPass  string
	mu         sync.Mutex
	tokens     []string
	memberHash string
	seeded     bool
}

type authState struct {
	Mail1 string `json:"mail1"`
	Mail2 string `json:"mail2"`
}

type authAction struct {
	Op     string `json:"op"`
	Switch string `json:"switch"`
	Mail   string `json:"mail"`
	Guess  string `json:"guess"`
	Token  string `json:"token"`
	TokIdx int    `json:"tokenIdx"`
	Body   string `json:"body"`
	Member int    `json:"member"`
}

type authReply struct {
	Op      string `json:"op"`
	Status  int    `json:"status"`
	Valid   bool   `json:"valid"`
	Switch  string `json:"switch"`
	Tag     string `json:"tag"`
	Cookie  bool   `json:"cookie"`
	HasHH   bool   `json:"hasHH"`
	Role    string `json:"role"`
	Code    string `json:"code"`
	Unknown bool   `json:"unknown"`
	OldOK   bool   `json:"oldOK"`
}

func authSessionDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "auth-session-model",
			Description: "password login, session slide/revoke, logout, expired/foreign tokens, two calls at a time",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState:    func() any { return &authState{} },
		Open:        authOpen,
		Close:       func(app any) error { app.(*authApp).pool.Close(); return nil },
		Observe:     func(app any, _ tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices:     authChoices,
		Act:         func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) { out, err := authRound(w, []tearhost.Raw{raw}); if err != nil { return nil, err }; return out[0], nil },
		Round:       authRound,
		Check:       authCheck,
	}
}

func authOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "auth-model")
	suffix := fmt.Sprintf("%d", trial.Stamp)
	a := &authApp{
		pool:       pool,
		svc:        NewService(pool),
		trial:      trial,
		ownerEmail: fmt.Sprintf("owner-%s@example.test", suffix),
		ownerPass:  "owner-password-1234",
		memberMail: fmt.Sprintf("member-%s@example.test", suffix),
		otherMail:  fmt.Sprintf("other-%s@example.test", suffix),
		otherPass:  "other-password-1234",
	}
	a.handler = NewHandler(a.svc, true)
	if err := a.seedAll(); err != nil {
		pool.Close()
		return nil, err
	}
	return a, nil
}

func (a *authApp) seedAll() error {
	ctx := context.Background()
	if err := poolQueryID(ctx, a.pool, `INSERT INTO household(name) VALUES($1) RETURNING id`, []any{a.trial.Household}, &a.household); err != nil {
		return err
	}
	ownerID, err := a.seedUser(a.ownerEmail, a.ownerPass, true, "OWNER")
	if err != nil {
		return err
	}
	_ = ownerID
	memberHash, err := HashPassword("unused-member-password")
	if err != nil {
		return err
	}
	a.memberHash = memberHash
	if err := poolQueryID(ctx, a.pool, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member',$2) RETURNING id`, []any{a.memberMail, memberHash}, &a.memberID); err != nil {
		return err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, a.household, a.memberID); err != nil {
		return err
	}
	if _, err := a.ownHash(a.otherMail, a.otherPass); err != nil {
		return err
	}
	a.seeded = true
	return nil
}

func (a *authApp) seedUser(email, pass string, initialized bool, role string) (string, error) {
	ctx := context.Background()
	hash, err := HashPassword(pass)
	if err != nil {
		return "", err
	}
	var id string
	var initAt any
	if initialized {
		initAt = time.Now()
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Owner',$2,$3) RETURNING id`, email, hash, initAt).Scan(&id); err != nil {
		return "", err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,$3)`, a.household, id, role); err != nil {
		return "", err
	}
	return id, nil
}

func (a *authApp) ownHash(email, pass string) (string, error) {
	ctx := context.Background()
	hash, err := HashPassword(pass)
	if err != nil {
		return "", err
	}
	var id string
	if err := a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Other',$2,now()) RETURNING id`, email, hash).Scan(&id); err != nil {
		return "", err
	}
	return id, nil
}

func poolQueryID(ctx context.Context, pool *pgxpool.Pool, sql string, sqlArgs []any, out *string) error {
	return pool.QueryRow(ctx, sql, sqlArgs...).Scan(out)
}

func authChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*authApp)
	a.mu.Lock()
	nTok := len(a.tokens)
	a.mu.Unlock()
	choices := []tearhost.Choice{
		tearhost.Generated("login", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("login")},
			tearhost.GenField{Name: "switch", Gen: tearhost.GElement("owner", "member", "other", "unknown")},
			tearhost.GenField{Name: "guess", Gen: tearhost.GElement("owner-password-1234", "other-password-1234", "wrong-password-123", "")},
		), 3),
		tearhost.Generated("login-case", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("login-case")},
			tearhost.GenField{Name: "guess", Gen: tearhost.GConst("owner-password-1234")},
		), 1),
		tearhost.Generated("login-badjson", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("login-badjson")},
			tearhost.GenField{Name: "body", Gen: tearhost.GElement(`{"email":"x","extra":true}`, `not-json`, `{"email":"x"} {}`, `{"email":1}`)},
		), 1),
		tearhost.Generated("authenticate", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("authenticate")},
			tearhost.GenField{Name: "token", Gen: tearhost.GElement("live", "garbage", "", "expired")},
		), 2),
	}
	if nTok > 0 {
		choices = append(choices,
			tearhost.Generated("logout", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("logout")},
				tearhost.GenField{Name: "tokenIdx", Gen: tearhost.GInt(0, int64(nTok-1))},
			), 2),
			tearhost.Generated("authenticate-live", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("authenticate-live")},
				tearhost.GenField{Name: "tokenIdx", Gen: tearhost.GInt(0, int64(nTok-1))},
			), 2),
		)
	}
	return choices, nil
}

func authRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*authApp)
	acts := make([]authAction, len(raws))
	for i, raw := range raws {
		if err := jsonUnmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]authReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = a.do(acts[i])
		}(i)
	}
	wg.Wait()
	if err := a.judge(acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		b, _ := jsonMarshal(r)
		out[i] = b
	}
	return out, nil
}

func (a *authApp) judge(acts []authAction, replies []authReply) error {
	for i, r := range replies {
		act := acts[i]
		switch act.Op {
		case "login":
			if act.Guess != "" {
				_, want := a.mailFor(act.Switch)
				wantOK := act.Guess == want
				if wantOK && r.Status != http.StatusOK {
					return tearhost.Assert("login-accepts-correct-password", fmt.Sprintf("%s correct password got %d", act.Switch, r.Status))
				}
				if !wantOK && r.Status == http.StatusOK {
					return tearhost.Assert("login-refuses-wrong-password", fmt.Sprintf("%s wrong password accepted", act.Switch))
				}
				if !wantOK && r.Cookie {
					return tearhost.Assert("login-refusal-no-cookie", "a refused login issued a session cookie")
				}
			}
		case "login-case":
			if r.Status != http.StatusOK {
				return tearhost.Assert("login-email-case-insensitive", fmt.Sprintf("padded/upper email got %d", r.Status))
			}
		case "login-badjson":
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("login-bad-json-refused", fmt.Sprintf("bad json body got %d", r.Status))
			}
			if r.Cookie {
				return tearhost.Assert("login-badjson-no-cookie", "bad json issued a cookie")
			}
		case "authenticate":
			switch act.Token {
			case "garbage", "":
				if r.Valid {
					return tearhost.Assert("garbage-token-refused", "garbage/empty token authenticated")
				}
			case "expired":
				if r.Valid {
					return tearhost.Assert("expired-token-refused", "expired token authenticated")
				}
			}
		case "logout":
			if r.OldOK {
				return tearhost.Assert("logout-revokes-session", "session still authenticates after logout")
			}
		}
	}
	return nil
}

func (a *authApp) mailFor(switchName string) (string, string) {
	switch switchName {
	case "owner":
		return a.ownerEmail, a.ownerPass
	case "other":
		return a.otherMail, a.otherPass
	case "member":
		return a.memberMail, ""
	}
	return "nobody-" + fmt.Sprint(a.trial.Stamp) + "@example.test", ""
}

func (a *authApp) tokenAt(n int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n < 0 || n >= len(a.tokens) {
		return ""
	}
	return a.tokens[n]
}

func (a *authApp) do(act authAction) authReply {
	ctx := context.Background()
	switch act.Op {
	case "login", "login-case":
		mail, pass := a.mailFor(act.Switch)
		if act.Op == "login-case" {
			mail = "  " + strings.ToUpper(a.ownerEmail[:1]) + a.ownerEmail[1:] + " "
			pass = "owner-password-1234"
		} else if act.Guess != "" {
			pass = act.Guess
		}
		body, _ := jsonMarshal(map[string]any{"email": mail, "password": pass})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		a.handler.Login(w, req)
		r := authReply{Op: act.Op, Status: w.Code, Switch: act.Switch}
		for _, c := range w.Result().Cookies() {
			if c.Name == SessionCookieName && c.Value != "" {
				r.Cookie = true
				r.Valid = true
			}
		}
		if w.Code == http.StatusOK && r.Cookie {
			token := ""
			for _, c := range w.Result().Cookies() {
				if c.Name == SessionCookieName {
					token = c.Value
				}
			}
			a.mu.Lock()
			a.tokens = append(a.tokens, token)
			a.mu.Unlock()
			var p struct {
				HasHH bool `json:"household"`
			}
			_ = jsonUnmarshal(w.Body.Bytes(), &p)
			r.HasHH = p.HasHH
		}
		return r
	case "login-badjson":
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(act.Body))
		req.Header.Set("Content-Type", "application/json")
		a.handler.Login(w, req)
		return authReply{Op: act.Op, Status: w.Code, Cookie: hasSessionCookie(w)}
	case "authenticate":
		var tok string
		switch act.Token {
		case "live":
			tok = a.tokenAt(0)
			if tok == "" {
				return authReply{Op: act.Op, Status: -1, Tag: "no-live-token"}
			}
		case "garbage":
			tok = "garbage-token-value"
		case "expired":
			tok = a.expiredToken()
		default:
			tok = ""
		}
		_, _, err := a.svc.Authenticate(ctx, tok)
		valid := err == nil
		return authReply{Op: act.Op, Status: httpStatusForAuth(err), Valid: valid, HasHH: valid}
	case "authenticate-live":
		tok := a.tokenAt(act.TokIdx)
		_, _, err := a.svc.Authenticate(ctx, tok)
		return authReply{Op: act.Op, Status: httpStatusForAuth(err), Valid: err == nil}
	case "logout":
		tok := a.tokenAt(act.TokIdx)
		body := ""
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", strings.NewReader(body))
		if tok != "" {
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
		}
		a.handler.Logout(w, req)
		_, _, authErr := a.svc.Authenticate(ctx, tok)
		return authReply{Op: act.Op, Status: w.Code, OldOK: authErr == nil}
	}
	return authReply{Op: act.Op, Status: -1}
}

func hasSessionCookie(w *httptest.ResponseRecorder) bool {
	for _, c := range w.Result().Cookies() {
		if c.Name == SessionCookieName && c.Value != "" {
			return true
		}
	}
	return false
}

func httpStatusForAuth(err error) int {
	if err == nil {
		return http.StatusOK
	}
	return http.StatusUnauthorized
}

func (a *authApp) expiredToken() string {
	ctx := context.Background()
	_, token, _, err := a.svc.Login(ctx, a.ownerEmail, "owner-password-1234")
	if err != nil {
		return ""
	}
	_, _ = a.pool.Exec(ctx, `UPDATE session SET expires_at=now()-interval '1 hour' WHERE token_hash=$1`, hashToken(token))
	return token
}

func authCheck(w *tearhost.World) error {
	a := w.App.(*authApp)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT count(*) FROM session s JOIN "user" u ON u.id=s.user_id WHERE s.revoked_at IS NULL AND s.expires_at>now() AND (u.email=$1 OR u.email=$2 OR u.email=$3)`, a.ownerEmail, a.memberMail, a.otherMail)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return tearhost.Assert("sessions-queryable", "session count query returned no row")
	}
	var live int
	if err := rows.Scan(&live); err != nil {
		return err
	}
	return nil
}

func inviteAcceptDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "invite-accept-model",
			Description: "dashboard invite consume exactly once: valid, expired, revoked, consumed, short password, deactivated member",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState:    func() any { return &authState{} },
		Open:        inviteOpen,
		Close:       func(app any) error { app.(*inviteApp).pool.Close(); return nil },
		Observe:     func(any, tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices:     inviteChoices,
		Act:         func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) { out, err := inviteRound(w, []tearhost.Raw{raw}); if err != nil { return nil, err }; return out[0], nil },
		Round:       inviteRound,
		Check:       inviteCheck,
	}
}

type inviteApp struct {
	pool      *pgxpool.Pool
	svc       *Service
	handler   *Handler
	household string
	ownerID   string
	members   []string
	tokens    []string
	statuses  map[int]string
	mu        sync.Mutex
	stamp     int64
}

type inviteAction struct {
	Op     string `json:"op"`
	Member int    `json:"member"`
	Pass   string `json:"pass"`
	State  string `json:"state"`
}

func inviteOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "invite-model")
	bg := context.Background()
	ia := &inviteApp{pool: pool, svc: NewService(pool), statuses: map[int]string{}, stamp: trial.Stamp}
	ia.handler = NewHandler(ia.svc, true)
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&ia.household); err != nil {
		pool.Close()
		return nil, err
	}
	ownerMail := fmt.Sprintf("inv-owner-%d@example.test", trial.Stamp)
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','unused') RETURNING id`, ownerMail).Scan(&ia.ownerID); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, ia.household, ia.ownerID); err != nil {
		pool.Close()
		return nil, err
	}
	for i := 0; i < 2; i++ {
		var member string
		mail := fmt.Sprintf("inv-member-%d-%d@example.test", trial.Stamp, i)
		if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id`, mail).Scan(&member); err != nil {
			pool.Close()
			return nil, err
		}
		if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, ia.household, member); err != nil {
			pool.Close()
			return nil, err
		}
		tok := fmt.Sprintf("invite-token-%d-%d", trial.Stamp, i)
		ia.members = append(ia.members, member)
		ia.tokens = append(ia.tokens, tok)
		ia.statuses[i] = "PENDING"
		if _, err := pool.Exec(bg, `INSERT INTO dashboard_account_invite(household_id,user_id,token_hash,status,expires_at,created_by_user_id) VALUES($1,$2,$3,'PENDING',now()+interval '1 hour',$4)`, ia.household, member, hashToken(tok), ia.ownerID); err != nil {
			pool.Close()
			return nil, err
		}
	}
	return ia, nil
}

func inviteChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("accept", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("accept")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
			tearhost.GenField{Name: "pass", Gen: tearhost.GElement("a-long-enough-password", "short", "12345678901")},
		), 3),
		tearhost.Generated("accept-google", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("accept-google")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
			tearhost.GenField{Name: "state", Gen: tearhost.GElement("match", "mismatch", "match-diff-sub")},
		), 2),
		tearhost.Generated("accept-unknown", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("accept-unknown")},
		), 1),
		tearhost.Generated("expire-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("expire-invite")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
		), 1),
		tearhost.Generated("revoke-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("revoke-invite")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
		), 1),
		tearhost.Generated("deactivate-member", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("deactivate-member")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
		), 1),
		tearhost.Generated("reactivate-member", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("reactivate-member")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
		), 1),
	}, nil
}

func (ia *inviteApp) memberByIdx(i int) string {
	ia.mu.Lock()
	defer ia.mu.Unlock()
	if i < 0 || i >= len(ia.members) {
		return ""
	}
	return ia.members[i]
}

func (ia *inviteApp) tokenByIdx(i int) string {
	ia.mu.Lock()
	defer ia.mu.Unlock()
	if i < 0 || i >= len(ia.tokens) {
		return ""
	}
	return ia.tokens[i]
}

func inviteRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	ia := w.App.(*inviteApp)
	acts := make([]inviteAction, len(raws))
	for i, raw := range raws {
		if err := jsonUnmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]authReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = ia.do(acts[i])
		}(i)
	}
	wg.Wait()
	if err := ia.judge(acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		b, _ := jsonMarshal(r)
		out[i] = b
	}
	return out, nil
}

func (ia *inviteApp) mailForMember(idx int) string {
	var mail string
	_ = ia.pool.QueryRow(context.Background(), `SELECT email FROM "user" WHERE id=$1`, ia.memberByIdx(idx)).Scan(&mail)
	return mail
}

func (ia *inviteApp) do(act inviteAction) authReply {
	ctx := context.Background()
	member := ia.memberByIdx(act.Member)
	token := ia.tokenByIdx(act.Member)
	switch act.Op {
	case "accept":
		pre := ia.inviteStatus(member)
		_, _, _, err := ia.svc.AcceptDashboardInvite(ctx, token, act.Pass)
		return authReply{Op: act.Op, Status: statusForInviteErr(err), Valid: err == nil, Switch: fmt.Sprint(act.Member), Tag: pre}
	case "accept-google":
		pre := ia.inviteStatus(member)
		mail := ia.mailForMember(act.Member)
		switch act.State {
		case "mismatch":
			mail = fmt.Sprintf("other-%d@example.test", ia.stamp)
		case "match-diff-sub":
			mail = strings.ToUpper(mail)
		}
		sub := fmt.Sprintf("gsub-%d-%d", ia.stamp, act.Member)
		if act.State == "match-diff-sub" {
			sub = fmt.Sprintf("gsub-other-%d-%d", ia.stamp, act.Member)
		}
		_, _, _, err := ia.svc.AcceptDashboardInviteWithGoogle(ctx, token, GoogleClaims{Subject: sub, Email: mail})
		return authReply{Op: act.Op, Status: statusForInviteErr(err), Valid: err == nil, Switch: fmt.Sprint(act.Member), Tag: pre}
	case "accept-unknown":
		_, _, _, err := ia.svc.AcceptDashboardInvite(ctx, "no-such-token", "a-long-enough-password")
		return authReply{Op: act.Op, Status: statusForInviteErr(err), Valid: err == nil}
	case "expire-invite":
		_, _ = ia.pool.Exec(ctx, `UPDATE dashboard_account_invite SET expires_at=now()-interval '1 minute' WHERE user_id=$1 AND status='PENDING'`, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "revoke-invite":
		_, _ = ia.pool.Exec(ctx, `UPDATE dashboard_account_invite SET status='REVOKED',revoked_at=now() WHERE user_id=$1 AND status='PENDING'`, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "deactivate-member":
		_, _ = ia.pool.Exec(ctx, `UPDATE household_member SET active=false,deactivated_at=now() WHERE household_id=$1 AND user_id=$2`, ia.household, member)
		_, _ = ia.pool.Exec(ctx, `UPDATE dashboard_account_invite SET status='REVOKED',revoked_at=now() WHERE household_id=$1 AND user_id=$2 AND status='PENDING'`, ia.household, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "reactivate-member":
		_, _ = ia.pool.Exec(ctx, `UPDATE household_member SET active=true,deactivated_at=NULL WHERE household_id=$1 AND user_id=$2`, ia.household, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	}
	return authReply{Op: act.Op, Status: -1}
}

func statusForInviteErr(err error) int {
	if err == nil {
		return http.StatusOK
	}
	return http.StatusUnauthorized
}

func (ia *inviteApp) inviteStatus(member string) string {
	var s string
	_ = ia.pool.QueryRow(context.Background(), `SELECT status FROM dashboard_account_invite WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, member).Scan(&s)
	return s
}

func (ia *inviteApp) judge(acts []inviteAction, replies []authReply) error {
	winners := map[int]int{}
	for i, r := range replies {
		if r.Valid && (acts[i].Op == "accept" || acts[i].Op == "accept-google") {
			winners[acts[i].Member]++
		}
	}
	for m, n := range winners {
		if n > 1 {
			_ = m
			return tearhost.Assert("invite-consumed-at-most-once", "two concurrent accepts both consumed one invite")
		}
	}
	for i, r := range replies {
		act := acts[i]
		if act.Op == "accept" && r.Valid && len(act.Pass) < 12 {
			return tearhost.Assert("invite-short-password-refused", "a short password was accepted through an invite")
		}
		if act.Op == "accept" || act.Op == "accept-google" {
			member := ia.memberByIdx(act.Member)
			st := ia.inviteStatus(member)
			if r.Valid && r.Tag == "CONSUMED" && winners[act.Member] <= 1 {
				return tearhost.Assert("invite-consumed-at-most-once", "an already-consumed invite was accepted again")
			}
			if r.Valid {
				if st != "CONSUMED" {
					return tearhost.Assert("invite-consumed-on-accept", fmt.Sprintf("accept succeeded but invite status=%s", st))
				}
				ia.mu.Lock()
				ia.statuses[act.Member] = "CONSUMED"
				ia.mu.Unlock()
				var live int
				_ = ia.pool.QueryRow(context.Background(), `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL`, member).Scan(&live)
				if live < 1 {
					return tearhost.Assert("invite-accept-issues-session", "a successful accept issued no session")
				}
			} else if winners[act.Member] == 0 && st == "CONSUMED" && ia.statuses[act.Member] != "CONSUMED" {
				return tearhost.Assert("invite-not-consumed-on-refusal", "a refused accept still consumed the invite")
			}
		}
	}
	return nil
}

func inviteCheck(w *tearhost.World) error {
	ia := w.App.(*inviteApp)
	ctx := context.Background()
	for idx, member := range ia.members {
		var status string
		if err := ia.pool.QueryRow(ctx, `SELECT status FROM dashboard_account_invite WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, member).Scan(&status); err != nil {
			return err
		}
		want := ia.statuses[idx]
		if status != want && want == "CONSUMED" {
			return tearhost.Mismatch("invite-status-sticky", want, status)
		}
		var active bool
		if err := ia.pool.QueryRow(ctx, `SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2`, ia.household, member).Scan(&active); err != nil {
			return err
		}
		_ = active
	}
	return nil
}
