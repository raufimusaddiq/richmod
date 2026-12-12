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
	pool         *pgxpool.Pool
	svc          *Service
	handler      *Handler
	trial        testsupport.Trial
	household    string
	ownerID      string
	ownerEmail   string
	ownerPass    string
	memberID     string
	memberMail   string
	otherMail    string
	otherPass    string
	inactiveMail string
	inactivePass string
	mu           sync.Mutex
	tokens       []string
	memberHash   string
	seeded       bool
	resetCount   int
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
	Op             string `json:"op"`
	Status         int    `json:"status"`
	Valid          bool   `json:"valid"`
	Switch         string `json:"switch"`
	Tag            string `json:"tag"`
	Cookie         bool   `json:"cookie"`
	Code           string `json:"code"`
	OldOK          bool   `json:"oldOK"`
	CookieHTTPOnly bool   `json:"cookieHTTPOnly"`
	CookieSecure   bool   `json:"cookieSecure"`
	CookieSameSite string `json:"cookieSameSite"`
	CookiePath     string `json:"cookiePath"`
	CookieMaxAge   int    `json:"cookieMaxAge"`
	CookieCleared  bool   `json:"cookieCleared"`
	Slid           bool   `json:"slid"`
	PreStatus      string `json:"preStatus"`
	PreExpired     bool   `json:"preExpired"`
	PreActive      bool   `json:"preActive"`
	PostSessions   int    `json:"postSessions"`
	Token          string `json:"token"`
	ResetDone      bool   `json:"resetDone"`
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
		NewState: func() any { return &authState{} },
		Open:     authOpen,
		Close:    func(app any) error { app.(*authApp).pool.Close(); return nil },
		Observe:  func(app any, _ tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices:  authChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := authRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: authRound,
		Check: authCheck,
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
		pool:         pool,
		svc:          NewService(pool),
		trial:        trial,
		ownerEmail:   fmt.Sprintf("owner-%s@example.test", suffix),
		ownerPass:    "owner-password-1234",
		memberMail:   fmt.Sprintf("member-%s@example.test", suffix),
		otherMail:    fmt.Sprintf("other-%s@example.test", suffix),
		otherPass:    "other-password-1234",
		inactiveMail: fmt.Sprintf("inactive-%s@example.test", suffix),
		inactivePass: "inactive-password-1234",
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
	oid, err := a.seedUser(a.ownerEmail, a.ownerPass, true, "OWNER")
	if err != nil {
		return err
	}
	a.ownerID = oid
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
	ih, err := HashPassword(a.inactivePass)
	if err != nil {
		return err
	}
	if _, err := a.pool.Exec(ctx, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at,active) VALUES($1,'Inactive',$2,now(),FALSE)`, a.inactiveMail, ih); err != nil {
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
	ownerPass := a.ownerPass
	a.mu.Unlock()
	choices := []tearhost.Choice{
		tearhost.Generated("login", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("login")},
			tearhost.GenField{Name: "switch", Gen: tearhost.GElement("owner", "member", "other", "unknown", "inactive")},
			tearhost.GenField{Name: "guess", Gen: tearhost.GElement(ownerPass, "other-password-1234", "wrong-password-123", "", "inactive-password-1234", "owner-password-1234")},
		), 3),
		tearhost.Generated("login-owner-current", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("login")},
			tearhost.GenField{Name: "switch", Gen: tearhost.GConst("owner")},
			tearhost.GenField{Name: "guess", Gen: tearhost.GConst(ownerPass)},
		), 3),
		tearhost.Generated("reset-password", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("reset-password")},
		), 2),
		tearhost.Generated("login-case", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("login-case")},
			tearhost.GenField{Name: "guess", Gen: tearhost.GConst(ownerPass)},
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
	resetInRound := false
	resetOK := false
	for i, act := range acts {
		if act.Op == "reset-password" {
			resetInRound = true
			if replies[i].ResetDone {
				resetOK = true
			}
		}
	}
	for i, r := range replies {
		act := acts[i]
		switch act.Op {
		case "login":
			if act.Switch == "member" {
				if r.Status == http.StatusOK {
					return tearhost.Assert("uninitialized-login-refused", "uninitialized member signed in")
				}
			}
			if act.Switch == "inactive" {
				if r.Status == http.StatusOK {
					return tearhost.Assert("inactive-login-refused", "inactive user signed in")
				}
			}
			if r.Cookie && r.Status == http.StatusOK {
				if !r.CookieHTTPOnly || !r.CookieSecure || r.CookieSameSite != fmt.Sprint(int(http.SameSiteLaxMode)) || r.CookiePath != "/" || r.CookieMaxAge != int(SessionIdleTimeout.Seconds()) {
					return tearhost.Assert("session-cookie-attributes", fmt.Sprintf("httpOnly=%v secure=%v sameSite=%q path=%q maxAge=%d", r.CookieHTTPOnly, r.CookieSecure, r.CookieSameSite, r.CookiePath, r.CookieMaxAge))
				}
			}
			if resetOK && act.Switch == "owner" && r.Status == http.StatusOK && r.Token != "" {
				var resetTok string
				for j, ra := range replies {
					if acts[j].Op == "reset-password" && ra.ResetDone {
						resetTok = ra.Token
					}
				}
				if r.Token != resetTok {
					if _, _, err := a.svc.Authenticate(context.Background(), r.Token); err == nil {
						return tearhost.Assert("no-stale-hash-session", "a session minted around a password reset survived it")
					}
				}
			}
			if act.Guess != "" && !resetInRound {
				_, want := a.mailFor(act.Switch)
				wantOK := act.Guess == want
				if wantOK && act.Switch != "member" && act.Switch != "inactive" && r.Status != http.StatusOK {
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
			if !resetInRound && r.Status != http.StatusOK {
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
			case "live":
				if r.Valid && !r.Slid {
					return tearhost.Assert("session-slides-expiry", "Authenticate did not extend session expiry")
				}
			}
		case "authenticate-live":
			if r.Valid && !r.Slid {
				return tearhost.Assert("session-slides-expiry", "Authenticate did not extend session expiry")
			}
		case "logout":
			if r.OldOK {
				return tearhost.Assert("logout-revokes-session", "session still authenticates after logout")
			}
			if r.Status == http.StatusNoContent && !r.CookieCleared {
				return tearhost.Assert("logout-clears-cookie", "logout did not clear the session cookie")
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
	case "inactive":
		return a.inactiveMail, a.inactivePass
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
			a.mu.Lock()
			pass = a.ownerPass
			a.mu.Unlock()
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
				r.CookieHTTPOnly = c.HttpOnly
				r.CookieSecure = c.Secure
				r.CookieSameSite = fmt.Sprint(int(c.SameSite))
				r.CookiePath = c.Path
				r.CookieMaxAge = c.MaxAge
				r.Token = c.Value
			}
		}
		if w.Code == http.StatusOK && r.Cookie {
			token := r.Token
			a.mu.Lock()
			a.tokens = append(a.tokens, token)
			a.mu.Unlock()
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
		before := a.sessionExpiry(tok)
		_, exp, err := a.svc.Authenticate(ctx, tok)
		valid := err == nil
		slid := valid && !before.IsZero() && exp.After(before)
		return authReply{Op: act.Op, Status: httpStatusForAuth(err), Valid: valid, Slid: slid}
	case "authenticate-live":
		tok := a.tokenAt(act.TokIdx)
		before := a.sessionExpiry(tok)
		_, exp, err := a.svc.Authenticate(ctx, tok)
		slid := err == nil && !before.IsZero() && exp.After(before)
		return authReply{Op: act.Op, Status: httpStatusForAuth(err), Valid: err == nil, Slid: slid}
	case "logout":
		tok := a.tokenAt(act.TokIdx)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", strings.NewReader(""))
		if tok != "" {
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
		}
		a.handler.Logout(w, req)
		_, _, authErr := a.svc.Authenticate(ctx, tok)
		cleared := false
		for _, c := range w.Result().Cookies() {
			if c.Name == SessionCookieName && c.Value == "" && c.MaxAge < 0 {
				cleared = true
			}
		}
		return authReply{Op: act.Op, Status: w.Code, OldOK: authErr == nil, CookieCleared: cleared}
	case "reset-password":
		return a.doReset()
	}
	return authReply{Op: act.Op, Status: -1}
}

func (a *authApp) sessionExpiry(token string) time.Time {
	if token == "" {
		return time.Time{}
	}
	var exp time.Time
	_ = a.pool.QueryRow(context.Background(), `SELECT expires_at FROM session WHERE token_hash=$1`, hashToken(token)).Scan(&exp)
	return exp
}

func (a *authApp) doReset() authReply {
	ctx := context.Background()
	a.mu.Lock()
	a.resetCount++
	n := a.resetCount
	a.mu.Unlock()
	newPass := fmt.Sprintf("owner-password-reset-%d", n)
	tok := fmt.Sprintf("reset-token-%d-%d", a.trial.Stamp, n)
	if _, err := a.pool.Exec(ctx, `INSERT INTO dashboard_account_invite(household_id,user_id,token_hash,status,expires_at,created_by_user_id) VALUES($1,$2,$3,'PENDING',now()+interval '1 hour',$2)`, a.household, a.ownerID, hashToken(tok)); err != nil {
		return authReply{Op: "reset-password", Status: -1}
	}
	_, sessionTok, _, err := a.svc.AcceptDashboardInvite(ctx, tok, newPass)
	if err != nil {
		return authReply{Op: "reset-password", Status: -1}
	}
	a.mu.Lock()
	a.ownerPass = newPass
	if sessionTok != "" {
		a.tokens = append(a.tokens, sessionTok)
	}
	a.mu.Unlock()
	return authReply{Op: "reset-password", Status: http.StatusNoContent, ResetDone: true, Token: sessionTok}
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
	a.mu.Lock()
	pw := a.ownerPass
	a.mu.Unlock()
	_, token, _, err := a.svc.Login(ctx, a.ownerEmail, pw)
	if err != nil {
		return ""
	}
	_, _ = a.pool.Exec(ctx, `UPDATE session SET expires_at=now()-interval '1 hour' WHERE token_hash=$1`, hashToken(token))
	return token
}

func authCheck(w *tearhost.World) error {
	a := w.App.(*authApp)
	ctx := context.Background()
	var live int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM session s JOIN "user" u ON u.id=s.user_id WHERE s.revoked_at IS NULL AND s.expires_at>now() AND (u.email=$1 OR u.email=$2 OR u.email=$3)`, a.ownerEmail, a.memberMail, a.otherMail).Scan(&live); err != nil {
		return err
	}
	a.mu.Lock()
	nTok := len(a.tokens)
	a.mu.Unlock()
	if live > nTok {
		return tearhost.Assert("no-phantom-sessions", fmt.Sprintf("live sessions %d exceed issued tokens %d", live, nTok))
	}
	var bad int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM session s JOIN "user" u ON u.id=s.user_id WHERE s.revoked_at IS NULL AND u.email=$1`, a.inactiveMail).Scan(&bad); err != nil {
		return err
	}
	if bad > 0 {
		return tearhost.Assert("inactive-no-session", "inactive user holds a live session")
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
		NewState: func() any { return &authState{} },
		Open:     inviteOpen,
		Close:    func(app any) error { app.(*inviteApp).pool.Close(); return nil },
		Observe:  func(any, tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices:  inviteChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := inviteRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: inviteRound,
		Check: inviteCheck,
	}
}

type inviteApp struct {
	pool        *pgxpool.Pool
	svc         *Service
	handler     *Handler
	household   string
	ownerID     string
	members     []string
	tokens      []string
	statuses    map[int]string
	priorTokens map[int]string
	mu          sync.Mutex
	stamp       int64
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
	ia := &inviteApp{pool: pool, svc: NewService(pool), statuses: map[int]string{}, priorTokens: map[int]string{}, stamp: trial.Stamp}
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
		tearhost.Generated("fixture-expired", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("fixture-expired")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
		), 1),
		tearhost.Generated("fixture-revoked", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("fixture-revoked")},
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
		tearhost.Generated("seed-prior-session", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-prior-session")},
			tearhost.GenField{Name: "member", Gen: tearhost.GInt(0, 1)},
		), 1),
		tearhost.Generated("set-password", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("set-password")},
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

func (ia *inviteApp) preState(member string) authReply {
	r := authReply{}
	_ = ia.pool.QueryRow(context.Background(), `SELECT status, expires_at<=now() FROM dashboard_account_invite WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, member).Scan(&r.PreStatus, &r.PreExpired)
	_ = ia.pool.QueryRow(context.Background(), `SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2`, ia.household, member).Scan(&r.PreActive)
	return r
}

func (ia *inviteApp) do(act inviteAction) authReply {
	ctx := context.Background()
	member := ia.memberByIdx(act.Member)
	token := ia.tokenByIdx(act.Member)
	switch act.Op {
	case "accept":
		pre := ia.preState(member)
		_, tok, _, err := ia.svc.AcceptDashboardInvite(ctx, token, act.Pass)
		pre.Op = act.Op
		pre.Status = statusForInviteErr(err)
		pre.Valid = err == nil
		pre.Switch = fmt.Sprint(act.Member)
		pre.Tag = pre.PreStatus
		pre.Token = tok
		_ = ia.pool.QueryRow(context.Background(), `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL`, member).Scan(&pre.PostSessions)
		return pre
	case "accept-google":
		pre := ia.preState(member)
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
		_, tok, _, err := ia.svc.AcceptDashboardInviteWithGoogle(ctx, token, GoogleClaims{Subject: sub, Email: mail})
		pre.Op = act.Op
		pre.Status = statusForInviteErr(err)
		pre.Valid = err == nil
		pre.Switch = fmt.Sprint(act.Member)
		pre.Tag = pre.PreStatus
		pre.Token = tok
		_ = ia.pool.QueryRow(context.Background(), `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL`, member).Scan(&pre.PostSessions)
		return pre
	case "accept-unknown":
		_, _, _, err := ia.svc.AcceptDashboardInvite(ctx, "no-such-token", "a-long-enough-password")
		return authReply{Op: act.Op, Status: statusForInviteErr(err), Valid: err == nil, PreStatus: "UNKNOWN"}
	case "fixture-expired":
		_, _ = ia.pool.Exec(ctx, `UPDATE dashboard_account_invite SET expires_at=now()-interval '1 minute' WHERE user_id=$1 AND status='PENDING'`, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "fixture-revoked":
		_, _ = ia.pool.Exec(ctx, `UPDATE dashboard_account_invite SET status='REVOKED',revoked_at=now() WHERE user_id=$1 AND status='PENDING'`, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "deactivate-member":
		_, _ = ia.pool.Exec(ctx, `UPDATE household_member SET active=false,deactivated_at=now() WHERE household_id=$1 AND user_id=$2`, ia.household, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "reactivate-member":
		_, _ = ia.pool.Exec(ctx, `UPDATE household_member SET active=true,deactivated_at=NULL WHERE household_id=$1 AND user_id=$2`, ia.household, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent}
	case "seed-prior-session":
		_, tok, _, err := ia.svc.Login(ctx, ia.mailForMember(act.Member), "existing-member-password")
		if err == nil && tok != "" {
			ia.mu.Lock()
			ia.priorTokens[act.Member] = tok
			ia.mu.Unlock()
		}
		return authReply{Op: act.Op, Status: statusForInviteErr(err), Valid: err == nil, Switch: fmt.Sprint(act.Member), Token: tok}
	case "set-password":
		hash, herr := HashPassword("existing-member-password")
		if herr != nil {
			return authReply{Op: act.Op, Status: -1, Switch: fmt.Sprint(act.Member)}
		}
		_, _ = ia.pool.Exec(ctx, `UPDATE "user" SET password_hash=$1, password_initialized_at=now() WHERE id=$2`, hash, member)
		return authReply{Op: act.Op, Status: http.StatusNoContent, Switch: fmt.Sprint(act.Member)}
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
	for _, n := range winners {
		if n > 1 {
			return tearhost.Assert("invite-consumed-at-most-once", "two concurrent accepts both consumed one invite")
		}
	}
	deactivatedInRound := map[int]bool{}
	perturbedInRound := map[int]bool{}
	for _, act := range acts {
		if act.Op == "deactivate-member" {
			deactivatedInRound[act.Member] = true
		}
		if act.Op == "deactivate-member" || act.Op == "fixture-expired" || act.Op == "fixture-revoked" || act.Op == "reactivate-member" {
			perturbedInRound[act.Member] = true
		}
	}
	for i, r := range replies {
		act := acts[i]
		if act.Op == "accept-unknown" {
			if r.Valid {
				return tearhost.Assert("invite-unknown-refused", "an unknown invite token was accepted")
			}
			continue
		}
		if act.Op != "accept" && act.Op != "accept-google" {
			continue
		}
		member := ia.memberByIdx(act.Member)
		st := ia.inviteStatus(member)
		eligible := r.PreStatus == "PENDING" && !r.PreExpired && r.PreActive
		if act.Op == "accept" {
			eligible = eligible && len(act.Pass) >= 12
		} else {
			eligible = eligible && act.State != "mismatch"
		}
		if deactivatedInRound[act.Member] {
			eligible = false
		}
		if perturbedInRound[act.Member] {
			eligible = false
		}
		if r.PreExpired && r.Valid {
			return tearhost.Assert("invite-expired-refused", "an expired invite was consumed")
		}
		if r.PreStatus == "REVOKED" && r.Valid {
			return tearhost.Assert("invite-revoked-refused", "a revoked invite was consumed")
		}
		if !r.PreActive && r.Valid {
			return tearhost.Assert("invite-deactivated-member-refused", "a deactivated member consumed an invite")
		}
		if act.Op == "accept" && r.Valid && len(act.Pass) < 12 {
			return tearhost.Assert("invite-short-password-refused", "a short password was accepted through an invite")
		}
		if eligible && !r.Valid && winners[act.Member] == 0 {
			return tearhost.Assert("invite-eligible-accepted", fmt.Sprintf("post=%s exp=%v act=%v passLen=%d state=%s", r.PreStatus, r.PreExpired, r.PreActive, len(act.Pass), act.State))
		}
		if r.Valid {
			if st != "CONSUMED" {
				return tearhost.Assert("invite-consumed-on-accept", fmt.Sprintf("accept succeeded but invite status=%s", st))
			}
			ia.mu.Lock()
			ia.statuses[act.Member] = "CONSUMED"
			ia.mu.Unlock()
			if r.PostSessions < 1 {
				return tearhost.Assert("invite-accept-issues-session", "a successful accept issued no session")
			}
			ia.mu.Lock()
			priorTok := ia.priorTokens[act.Member]
			ia.mu.Unlock()
			if priorTok != "" {
				if _, _, authErr := ia.svc.Authenticate(context.Background(), priorTok); authErr == nil {
					return tearhost.Assert("invite-accept-revokes-prior-sessions", "a session predating the accept survived it")
				}
			}
		} else if winners[act.Member] == 0 && st == "CONSUMED" && ia.statuses[act.Member] != "CONSUMED" {
			return tearhost.Assert("invite-not-consumed-on-refusal", "a refused accept still consumed the invite")
		}
		if deactivatedInRound[act.Member] && r.PreStatus == "PENDING" {
			var memberActive bool
			_ = ia.pool.QueryRow(context.Background(), `SELECT active FROM household_member WHERE household_id=$1 AND user_id=$2`, ia.household, member).Scan(&memberActive)
			if !memberActive {
				if r.Valid {
					if st != "CONSUMED" {
						return tearhost.Assert("deactivation-wins-over-accept", "accept succeeded after deactivation without consuming the invite")
					}
					if !r.PreActive {
						return tearhost.Assert("deactivation-wins-over-accept", "accept succeeded for an already-deactivated member")
					}
				} else if winners[act.Member] == 0 {
					if st != "PENDING" {
						return tearhost.Assert("deactivation-wins-over-accept", "failed accept under deactivation left invite status="+st)
					}
					var live int
					_ = ia.pool.QueryRow(context.Background(), `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL`, member).Scan(&live)
					if live > r.PostSessions {
						return tearhost.Assert("deactivation-wins-over-accept", "failed accept under deactivation minted a session")
					}
				}
			}
		}
	}
	ia.mu.Lock()
	for idx, member := range ia.members {
		if st := ia.inviteStatus(member); st == "REVOKED" || st == "EXPIRED" {
			ia.statuses[idx] = st
		}
	}
	ia.mu.Unlock()
	return nil
}

func inviteCheck(w *tearhost.World) error {
	ia := w.App.(*inviteApp)
	ctx := context.Background()
	ia.mu.Lock()
	defer ia.mu.Unlock()
	for idx, member := range ia.members {
		var status string
		if err := ia.pool.QueryRow(ctx, `SELECT status FROM dashboard_account_invite WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, member).Scan(&status); err != nil {
			return err
		}
		want := ia.statuses[idx]
		if want != "PENDING" && status != want {
			return tearhost.Mismatch("invite-status-sticky", want, status)
		}
		if status == "CONSUMED" && want != "CONSUMED" {
			return tearhost.Assert("invite-status-sticky", "invite consumed without a recorded winning accept")
		}
		if want == "PENDING" && status != "PENDING" && status != "CONSUMED" && status != "REVOKED" && status != "EXPIRED" {
			return tearhost.Assert("invite-status-sticky", "invite has unexpected status "+status)
		}
		if want == "REVOKED" && status == "PENDING" {
			return tearhost.Assert("invite-revoked-never-revives", "a revoked invite returned to PENDING")
		}
	}
	return nil
}
