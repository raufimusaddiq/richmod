package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(googleModelDef(), oidcPropsDef())
}

const (
	tcClientID     = "tear-client.apps.googleusercontent.com"
	tcClientSecret = "tear-client-secret"
	tcWebOrigin    = "https://finance.example.test"
)

type fakeIdP struct {
	server *httptest.Server
	key    *rsa.PrivateKey
	kid    string
	mu     sync.Mutex
	codes  map[string]struct {
		claims    map[string]any
		challenge string
	}
	extraKeys []map[string]string
}

func newFakeIdP() *fakeIdP {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeIdP{key: key, kid: "tear-key-1", codes: map[string]struct {
		claims    map[string]any
		challenge string
	}{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/jwks", f.serveJWKS)
	mux.HandleFunc("/token", f.serveToken)
	f.server = httptest.NewServer(mux)
	return f
}

func (f *fakeIdP) close() { f.server.Close() }

func (f *fakeIdP) endpoints() Endpoints {
	return Endpoints{
		Issuer: "https://accounts.google.com",
		Auth:   f.server.URL + "/auth",
		Token:  f.server.URL + "/token",
		JWKS:   f.server.URL + "/jwks",
		Issued: []string{"https://accounts.google.com", "accounts.google.com"},
	}
}

func (f *fakeIdP) publicJWK(kid string) map[string]string {
	return map[string]string{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": kid,
		"n": base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(f.key.E)).Bytes()),
	}
}

func (f *fakeIdP) serveJWKS(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	keys := []map[string]string{f.publicJWK(f.kid)}
	keys = append(keys, f.extraKeys...)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
}

func (f *fakeIdP) serveToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	code := r.PostForm.Get("code")
	f.mu.Lock()
	entry, ok := f.codes[code]
	delete(f.codes, code)
	f.mu.Unlock()
	digest := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	valid := ok &&
		r.PostForm.Get("grant_type") == "authorization_code" &&
		r.PostForm.Get("client_id") == tcClientID &&
		r.PostForm.Get("client_secret") == tcClientSecret &&
		r.PostForm.Get("redirect_uri") == tcWebOrigin+GoogleCallbackPath &&
		challenge == entry.challenge
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"id_token": f.sign(entry.claims)})
}

func (f *fakeIdP) signWith(key *rsa.PrivateKey, header map[string]any, claims map[string]any) string {
	hb, _ := json.Marshal(header)
	cb, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb)
	digest := sha256.Sum256([]byte(input))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (f *fakeIdP) sign(claims map[string]any) string {
	return f.signWith(f.key, map[string]any{"alg": "RS256", "typ": "JWT", "kid": f.kid}, claims)
}

func tearBaseClaims(sub, email, nonce string, now time.Time) map[string]any {
	return map[string]any{
		"iss": "https://accounts.google.com", "aud": tcClientID, "azp": tcClientID,
		"sub": sub, "email": email, "email_verified": true, "name": "Tear User",
		"nonce": nonce, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
}

func (f *fakeIdP) approve(location, sub, email string, tweak func(map[string]any)) string {
	parsed, _ := url.Parse(location)
	q := parsed.Query()
	claims := tearBaseClaims(sub, email, q.Get("nonce"), time.Now())
	if tweak != nil {
		tweak(claims)
	}
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	code := base64.RawURLEncoding.EncodeToString(raw)
	f.mu.Lock()
	f.codes[code] = struct {
		claims    map[string]any
		challenge string
	}{claims: claims, challenge: q.Get("code_challenge")}
	f.mu.Unlock()
	return code
}

type flowRec struct {
	state    string
	location string
	cookie   string
	used     bool
}

type gApp struct {
	pool                  *pgxpool.Pool
	svc                   *Service
	handler               *Handler
	idp                   *fakeIdP
	trial                 testsupport.Trial
	mu                    sync.Mutex
	flows                 []flowRec
	tokens                []string
	mailSeq               int
	linkedID              string
	linkedMail            string
	linkedSub             string
	plainID               string
	plainMail             string
	pendingID             string
	pendingMail           string
	conflictID            string
	conflictMail          string
	conflictSub           string
	inactiveID            string
	inactiveMail          string
	inactiveSubID         string
	inactiveSubMail       string
	inactiveSub           string
	household             string
	inviteTok             string
	inviteMember          string
	inviteHH              string
	knownSub              map[string]string
	inviteConsumedByMatch bool
}

type gAction struct {
	Op       string `json:"op"`
	Flow     int    `json:"flow"`
	Variant  string `json:"variant"`
	Who      string `json:"who"`
	SubMode  string `json:"subMode"`
	MailMode string `json:"mailMode"`
}

type gReply struct {
	Op       string `json:"op"`
	Variant  string `json:"variant"`
	Status   int    `json:"status"`
	Location string `json:"location,omitempty"`
	Session  bool   `json:"session"`
	FlowClr  bool   `json:"flowClr"`
	SignedIn bool   `json:"signedIn"`
	Code     string `json:"code,omitempty"`
	Who      string `json:"who,omitempty"`
	Flow     int    `json:"flow"`
}

func googleModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "google-oidc-model",
			Description: "google start/callback flows, single-use state, browser binding, bad tokens, google login linking",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return map[string]any{} },
		Open:     gOpen,
		Close: func(app any) error {
			a := app.(*gApp)
			a.idp.close()
			a.pool.Close()
			return nil
		},
		Observe: func(any, tearhost.Ctx) tearhost.Raw { return tearhost.Raw(`{"ok":true}`) },
		Choices: gChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := gRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: gRound,
		Check: gCheck,
	}
}

func gOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "google-model")
	a := &gApp{pool: pool, trial: trial, knownSub: map[string]string{}}
	a.svc = NewService(pool)
	a.idp = newFakeIdP()
	a.handler = NewHandler(a.svc, true).WithGoogle(GoogleConfig{
		Endpoints: a.idp.endpoints(), ClientID: tcClientID, ClientSecret: tcClientSecret, WebOrigin: tcWebOrigin,
	})
	if err := a.seed(); err != nil {
		a.idp.close()
		pool.Close()
		return nil, err
	}
	return a, nil
}

func (a *gApp) seedUser(email string, initialized, active bool, sub string, household string, role string) (string, error) {
	bg := context.Background()
	var initAt any
	if initialized {
		initAt = time.Now()
	}
	var subV, linkedAt any
	if sub != "" {
		subV, linkedAt = sub, time.Now()
	}
	var id string
	if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at,active,google_sub,google_linked_at) VALUES($1,'Seed','unused-seed-hash',$2,$3,$4,$5) RETURNING id`,
		email, initAt, active, subV, linkedAt).Scan(&id); err != nil {
		return "", err
	}
	if household != "" {
		if _, err := a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,$3)`, household, id, role); err != nil {
			return "", err
		}
	}
	a.mu.Lock()
	a.knownSub[id] = sub
	a.mu.Unlock()
	return id, nil
}

func (a *gApp) seed() error {
	bg := context.Background()
	stamp := a.trial.Stamp
	if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, a.trial.Household).Scan(&a.household); err != nil {
		return err
	}
	a.linkedMail = fmt.Sprintf("linked-%d@example.test", stamp)
	a.linkedSub = fmt.Sprintf("sub-linked-%d", stamp)
	id, err := a.seedUser(a.linkedMail, true, true, a.linkedSub, a.household, "OWNER")
	if err != nil {
		return err
	}
	a.linkedID = id
	a.plainMail = fmt.Sprintf("plain-%d@example.test", stamp)
	id, err = a.seedUser(a.plainMail, true, true, "", "", "")
	if err != nil {
		return err
	}
	a.plainID = id
	a.pendingMail = fmt.Sprintf("pending-%d@example.test", stamp)
	id, err = a.seedUser(a.pendingMail, false, true, "", a.household, "MEMBER")
	if err != nil {
		return err
	}
	a.pendingID = id
	a.conflictMail = fmt.Sprintf("conflict-%d@example.test", stamp)
	a.conflictSub = fmt.Sprintf("sub-original-%d", stamp)
	id, err = a.seedUser(a.conflictMail, true, true, a.conflictSub, "", "")
	if err != nil {
		return err
	}
	a.conflictID = id
	a.inactiveMail = fmt.Sprintf("inactive-%d@example.test", stamp)
	id, err = a.seedUser(a.inactiveMail, true, false, "", "", "")
	if err != nil {
		return err
	}
	a.inactiveID = id
	a.inactiveSubMail = fmt.Sprintf("inactive-sub-%d@example.test", stamp)
	a.inactiveSub = fmt.Sprintf("sub-inactive-%d", stamp)
	id, err = a.seedUser(a.inactiveSubMail, true, false, a.inactiveSub, "", "")
	if err != nil {
		return err
	}
	a.inactiveSubID = id
	a.inviteTok = fmt.Sprintf("google-invite-%d", stamp)
	if _, err := a.pool.Exec(bg, `INSERT INTO dashboard_account_invite(household_id,user_id,token_hash,status,expires_at,created_by_user_id) VALUES($1,$2,$3,'PENDING',now()+interval '1 hour',$4)`, a.household, a.pendingID, hashToken(a.inviteTok), a.linkedID); err != nil {
		return err
	}
	a.inviteMember = a.pendingID
	a.inviteHH = a.household
	return nil
}

func (a *gApp) nextMail(label string) string {
	a.mu.Lock()
	a.mailSeq++
	n := a.mailSeq
	a.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d@example.test", label, a.trial.Stamp, n)
}

func gChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*gApp)
	a.mu.Lock()
	nFlows := len(a.flows)
	a.mu.Unlock()
	choices := []tearhost.Choice{
		tearhost.Generated("start", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("start")},
		), 2),
		tearhost.Generated("callback", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("callback")},
			tearhost.GenField{Name: "variant", Gen: tearhost.GElement("valid", "bad-state", "bad-browser", "bad-token", "error-param", "valid-prev-session")},
		), 3),
		tearhost.Generated("svc-login", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("svc-login")},
			tearhost.GenField{Name: "who", Gen: tearhost.GElement("linked", "plain", "pending", "conflict", "inactive", "inactive-sub", "fresh")},
			tearhost.GenField{Name: "subMode", Gen: tearhost.GElement("same", "other", "empty")},
			tearhost.GenField{Name: "mailMode", Gen: tearhost.GElement("same", "changed", "upper")},
		), 3),
		tearhost.Generated("invite-google", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("invite-google")},
			tearhost.GenField{Name: "variant", Gen: tearhost.GElement("match", "mismatch")},
		), 1),
		tearhost.Generated("prepare-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("prepare-invite")},
			tearhost.GenField{Name: "variant", Gen: tearhost.GElement("token", "blank", "padded")},
		), 1),
	}
	if nFlows > 0 {
		choices = append(choices,
			tearhost.Generated("callback-flow", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("callback")},
				tearhost.GenField{Name: "flow", Gen: tearhost.GInt(0, int64(nFlows-1))},
				tearhost.GenField{Name: "variant", Gen: tearhost.GElement("valid", "bad-token", "bad-browser")},
			), 3),
		)
	}
	return choices, nil
}

func gRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*gApp)
	acts := make([]gAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]gReply, len(acts))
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
		b, _ := json.Marshal(r)
		out[i] = b
	}
	return out, nil
}

func (a *gApp) startFlow() flowRec {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/start", nil)
	rec := httptest.NewRecorder()
	a.handler.GoogleStart(rec, req)
	loc := rec.Header().Get("Location")
	parsed, _ := url.Parse(loc)
	cookie := ""
	for _, c := range rec.Result().Cookies() {
		if c.Name == OIDCFlowCookieName {
			cookie = c.Value
		}
	}
	fr := flowRec{state: parsed.Query().Get("state"), location: loc, cookie: cookie}
	a.mu.Lock()
	a.flows = append(a.flows, fr)
	a.mu.Unlock()
	return fr
}

func (a *gApp) do(act gAction) gReply {
	switch act.Op {
	case "start":
		fr := a.startFlow()
		return gReply{Op: act.Op, Status: http.StatusFound, Location: fr.location}
	case "callback":
		return a.doCallback(act)
	case "svc-login":
		return a.doSvcLogin(act)
	case "invite-google":
		return a.doInviteGoogle(act)
	case "prepare-invite":
		tok := a.inviteTok
		switch act.Variant {
		case "blank":
			tok = "   "
		case "padded":
			tok = "  " + tok + " "
		}
		body, _ := json.Marshal(map[string]any{"token": tok})
		req := httptest.NewRequest(http.MethodPost, GoogleInvitePath, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.handler.GooglePrepareInvite(rec, req)
		r := gReply{Op: act.Op, Variant: act.Variant, Status: rec.Code}
		for _, c := range rec.Result().Cookies() {
			if c.Name == OIDCInviteCookieName && c.HttpOnly {
				r.FlowClr = true
			}
		}
		return r
	}
	return gReply{Op: act.Op, Status: -1}
}

func (a *gApp) flowAt(i int) (flowRec, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.flows) {
		return flowRec{}, false
	}
	return a.flows[i], true
}

func (a *gApp) markUsed(i int) {
	a.mu.Lock()
	if i >= 0 && i < len(a.flows) {
		a.flows[i].used = true
	}
	a.mu.Unlock()
}

func (a *gApp) doCallback(act gAction) gReply {
	fr, ok := a.flowAt(act.Flow)
	if !ok {
		fr = a.startFlow()
		act.Flow = len(a.flows) - 1
	}
	r := gReply{Op: act.Op, Variant: act.Variant, Flow: act.Flow}
	if fr.used {
		r.Code = "flow-reused"
	}
	state := fr.state
	cookie := fr.cookie
	presentsFlow := true
	if act.Variant == "bad-state" {
		state = "bogus-state"
		presentsFlow = false
	}
	if act.Variant == "bad-browser" {
		cookie = "bogus-browser"
	}
	mail := a.nextMail("cb")
	sub := fmt.Sprintf("cb-sub-%d", a.trial.Stamp)
	var tweak func(map[string]any)
	switch act.Variant {
	case "bad-token":
		tweak = func(c map[string]any) { c["aud"] = "another-client" }
	}
	code := a.idp.approve(fr.location, sub, mail, tweak)
	params := url.Values{"state": {state}, "code": {code}}
	if act.Variant == "error-param" {
		params.Set("error", "access_denied")
	}
	req := httptest.NewRequest(http.MethodGet, GoogleCallbackPath+"?"+params.Encode(), nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: OIDCFlowCookieName, Value: cookie})
	}
	if act.Variant == "valid-prev-session" {
		_, prevTok, _, lerr := a.svc.LoginWithGoogle(context.Background(), GoogleClaims{Subject: a.linkedSub, Email: a.linkedMail})
		if lerr == nil && prevTok != "" {
			req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: prevTok})
			r.Code = "prev:" + prevTok
		}
	}
	rec := httptest.NewRecorder()
	a.handler.GoogleCallback(rec, req)
	r.Status = rec.Code
	r.Location = rec.Header().Get("Location")
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName && c.Value != "" {
			r.Session = true
			a.mu.Lock()
			a.tokens = append(a.tokens, c.Value)
			a.mu.Unlock()
		}
		if c.Name == OIDCFlowCookieName && c.MaxAge < 0 {
			r.FlowClr = true
		}
	}
	if presentsFlow {
		a.markUsed(act.Flow)
	}
	r.SignedIn = r.Session && r.Location == "/"
	return r
}

func (a *gApp) whoData(who string) (id, mail, initSub string) {
	switch who {
	case "linked":
		return a.linkedID, a.linkedMail, a.linkedSub
	case "plain":
		return a.plainID, a.plainMail, ""
	case "pending":
		return a.pendingID, a.pendingMail, ""
	case "conflict":
		return a.conflictID, a.conflictMail, a.conflictSub
	case "inactive":
		return a.inactiveID, a.inactiveMail, ""
	case "inactive-sub":
		return a.inactiveSubID, a.inactiveSubMail, a.inactiveSub
	case "fresh":
		return "", a.nextMail("fresh"), ""
	}
	return "", "", ""
}

func (a *gApp) doSvcLogin(act gAction) gReply {
	_, mail, initSub := a.whoData(act.Who)
	sub := initSub
	switch act.SubMode {
	case "other":
		sub = fmt.Sprintf("sub-other-%d-%s", a.trial.Stamp, act.Who)
	case "empty":
		sub = ""
	case "same":
		if sub == "" {
			sub = fmt.Sprintf("sub-new-%d-%s-%s", a.trial.Stamp, act.Who, a.nextMail("subseq"))
		}
	}
	switch act.MailMode {
	case "changed":
		mail = a.nextMail("changed")
	case "upper":
		mail = strings.ToUpper(mail)
	}
	before := a.userCountBySub(sub)
	p, token, _, err := a.svc.LoginWithGoogle(context.Background(), GoogleClaims{Subject: sub, Email: mail, Name: "Tear"})
	r := gReply{Op: act.Op, Who: act.Who, Variant: act.SubMode + "/" + act.MailMode}
	r.Code = p.UserID
	_ = before
	if err != nil {
		r.Code = googleErr(err)
		r.Status = http.StatusUnauthorized
		return r
	}
	r.SignedIn = true
	r.Status = http.StatusOK
	if token != "" {
		a.mu.Lock()
		a.tokens = append(a.tokens, token)
		a.mu.Unlock()
	}
	return r
}

func googleErr(err error) string {
	switch {
	case err == ErrInviteRequired:
		return "invite_required"
	case err == ErrGoogleEmailMismatch:
		return "google_email_mismatch"
	case err == ErrInvalidCredentials:
		return "google_failed"
	}
	return "other:" + err.Error()
}

func (a *gApp) doInviteGoogle(act gAction) gReply {
	mail := a.pendingMail
	if act.Variant == "mismatch" {
		mail = a.nextMail("mismatch")
	}
	sub := fmt.Sprintf("inv-sub-%d", a.trial.Stamp)
	if act.Variant == "mismatch" {
		sub = fmt.Sprintf("inv-sub-other-%d", a.trial.Stamp)
	}
	_, token, _, err := a.svc.AcceptDashboardInviteWithGoogle(context.Background(), a.inviteTok, GoogleClaims{Subject: sub, Email: mail})
	r := gReply{Op: act.Op, Variant: act.Variant}
	if err != nil {
		r.Code = googleErr(err)
		r.Status = http.StatusUnauthorized
		return r
	}
	r.SignedIn = true
	r.Status = http.StatusOK
	if token != "" {
		a.mu.Lock()
		a.tokens = append(a.tokens, token)
		a.mu.Unlock()
	}
	return r
}

func (a *gApp) userCountBySub(sub string) int {
	if sub == "" {
		return 0
	}
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM "user" WHERE google_sub=$1`, sub).Scan(&n)
	return n
}

func (a *gApp) sessionCount(userID string) int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM session WHERE user_id=$1 AND revoked_at IS NULL`, userID).Scan(&n)
	return n
}

func (a *gApp) storedSub(userID string) string {
	var sub *string
	_ = a.pool.QueryRow(context.Background(), `SELECT google_sub FROM "user" WHERE id=$1`, userID).Scan(&sub)
	if sub == nil {
		return ""
	}
	return *sub
}

func (a *gApp) judge(acts []gAction, replies []gReply) error {
	flowWinners := map[int]int{}
	flowConsumed := map[int]int{}
	for i, r := range replies {
		if acts[i].Op == "callback" && acts[i].Variant != "bad-state" {
			flowConsumed[acts[i].Flow]++
		}
		if r.SignedIn && acts[i].Op == "callback" {
			flowWinners[acts[i].Flow]++
		}
	}
	for _, n := range flowWinners {
		if n > 1 {
			return tearhost.Assert("flow-single-use", "one flow produced two sessions")
		}
	}
	for i, r := range replies {
		act := acts[i]
		if act.Op == "callback" {
			if r.Code == "flow-reused" && r.SignedIn {
				return tearhost.Assert("flow-single-use", "an already-used flow signed in again")
			}
			if !r.FlowClr {
				return tearhost.Assert("flow-cookie-always-cleared", "flow cookie not cleared on callback")
			}
			if r.Session && r.Location != "/" {
				return tearhost.Assert("session-only-on-success-redirect", "session issued without success redirect")
			}
			switch act.Variant {
			case "valid", "valid-prev-session":
				if r.Code != "flow-reused" && !strings.HasPrefix(r.Code, "prev:") && !r.SignedIn && flowWinners[act.Flow] == 0 && flowConsumed[act.Flow] <= 1 {
					return tearhost.Assert("valid-callback-signs-in", fmt.Sprintf("valid callback location=%s session=%v", r.Location, r.Session))
				}
				if act.Variant == "valid-prev-session" && strings.HasPrefix(r.Code, "prev:") {
					prevTok := strings.TrimPrefix(r.Code, "prev:")
					if r.SignedIn {
						if _, _, authErr := a.svc.Authenticate(context.Background(), prevTok); authErr == nil {
							return tearhost.Assert("google-callback-revokes-previous-session", "previous session survived a Google sign-in")
						}
					}
				}
			case "bad-state", "bad-browser", "bad-token", "error-param":
				if r.Session {
					return tearhost.Assert("bad-callback-no-session", act.Variant+" issued a session")
				}
				if r.Location != "/login?error=google_failed" && r.Location != "/login?error=google_denied" {
					return tearhost.Assert("bad-callback-redirect", fmt.Sprintf("%s location=%s", act.Variant, r.Location))
				}
			}
		}
		if act.Op == "svc-login" {
			id, _, initSub := a.whoData(act.Who)
			stored := a.storedSub(id)
			a.mu.Lock()
			known := a.knownSub[id]
			a.mu.Unlock()
			if known != "" && stored != known {
				return tearhost.Assert("google-sub-never-replaced", fmt.Sprintf("user %s sub %q -> %q", act.Who, known, stored))
			}
			if r.SignedIn {
				if act.Who == "inactive" && act.MailMode == "same" {
					return tearhost.Assert("inactive-google-refused", "inactive user signed in via google")
				}
				if act.Who == "inactive-sub" && (act.SubMode == "same" || act.MailMode == "same") {
					return tearhost.Assert("inactive-google-refused-by-sub", "inactive user signed in via google sub")
				}
				if act.Who == "pending" && act.MailMode != "changed" {
					return tearhost.Assert("unenrolled-needs-invite", "unenrolled member linked without invite")
				}
				if act.SubMode == "empty" {
					return tearhost.Assert("empty-sub-refused", "empty google sub signed in")
				}
				if act.Who == "conflict" && act.SubMode == "other" && act.MailMode == "same" {
					var other int
					_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM "user" WHERE google_sub=$1 AND id<>$2`, fmt.Sprintf("sub-other-%d-%s", a.trial.Stamp, act.Who), a.conflictID).Scan(&other)
					if other == 0 {
						return tearhost.Assert("google-sub-conflict-refused", "conflicting google sub signed in")
					}
				}
				if act.Who == "linked" && act.MailMode == "changed" && act.SubMode == "same" {
					if r.Code != "" && r.Code != id {
						return tearhost.Assert("google-sub-reuses-account-on-email-change", fmt.Sprintf("principal %s want linked %s", r.Code, id))
					}
					var n int
					_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM "user" WHERE google_sub=$1`, a.linkedSub).Scan(&n)
					if n != 1 {
						return tearhost.Assert("google-sub-reuses-account-on-email-change", "duplicate user for linked sub")
					}
				}
				if act.Who == "fresh" && act.SubMode != "empty" {
					uid := r.Code
					if uid == "" {
						return tearhost.Assert("google-fresh-creates-householdless-user", "no principal for fresh google login")
					}
					var hasHH, isAdmin, initialized bool
					var sub2 *string
					if err := a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM household_member WHERE user_id=$1 AND active),is_super_admin,password_initialized_at IS NOT NULL,google_sub FROM "user" WHERE id=$1`, uid).Scan(&hasHH, &isAdmin, &initialized, &sub2); err != nil {
						return tearhost.Assert("google-fresh-creates-householdless-user", "fresh user row missing: "+err.Error())
					}
					if hasHH || isAdmin || initialized || sub2 == nil {
						return tearhost.Assert("google-fresh-creates-householdless-user", fmt.Sprintf("hasHH=%v admin=%v init=%v sub=%v", hasHH, isAdmin, initialized, sub2))
					}
				}
				if known == "" && stored != "" && id != "" {
					a.mu.Lock()
					a.knownSub[id] = stored
					a.mu.Unlock()
				}
				_ = initSub
			} else {
				if act.Who == "inactive-sub" && act.SubMode == "same" && r.SignedIn {
					return tearhost.Assert("inactive-google-refused-by-sub", "inactive user signed in via google sub")
				}
				_ = r.Code
			}
		}
		if act.Op == "prepare-invite" {
			if act.Variant == "blank" {
				if r.Status != http.StatusBadRequest {
					return tearhost.Assert("prepare-invite-blank-refused", fmt.Sprintf("blank token got %d", r.Status))
				}
			} else if r.Status != http.StatusNoContent || !r.FlowClr {
				return tearhost.Assert("prepare-invite-cookie", fmt.Sprintf("token variant got %d cookie=%v", r.Status, r.FlowClr))
			}
		}
		if act.Op == "invite-google" {
			var status string
			_ = a.pool.QueryRow(context.Background(), `SELECT status FROM dashboard_account_invite WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1`, a.pendingID).Scan(&status)
			if r.SignedIn && status != "CONSUMED" {
				return tearhost.Assert("google-invite-consumed", "signed in but invite status="+status)
			}
			if act.Variant == "mismatch" && !a.inviteConsumedByMatch {
				if status == "CONSUMED" {
					return tearhost.Assert("google-invite-not-consumed-on-mismatch", "mismatch consumed the invite")
				}
				if r.SignedIn {
					return tearhost.Assert("google-invite-email-match", "mismatched google email accepted an invite")
				}
			}
			if act.Variant == "match" && r.SignedIn {
				a.inviteConsumedByMatch = true
			}
		}
	}
	return nil
}

func gCheck(w *tearhost.World) error {
	a := w.App.(*gApp)
	var dup int
	if err := a.pool.QueryRow(context.Background(), `SELECT count(*) FROM (SELECT google_sub FROM "user" WHERE google_sub IS NOT NULL GROUP BY google_sub HAVING count(*)>1) d JOIN "user" u ON u.google_sub=d.google_sub WHERE u.email LIKE $1`, fmt.Sprintf("%%-%d%%", a.trial.Stamp)).Scan(&dup); err != nil {
		return err
	}
	if dup > 0 {
		return tearhost.Assert("one-user-per-google-sub", "duplicate users share a google sub")
	}
	return nil
}

func oidcPropsDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "auth-oidc-props",
			Description: "id-token verification rules, pkce vector, flow store capacity",
			MaxSteps:    8,
		},
		NewState: func() any { return nil },
		Open: func(_ tearhost.Ctx) (any, error) {
			return &struct{}{}, nil
		},
		Close: func(any) error { return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			return tearhost.Raw(`{}`)
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("verify", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("verify")},
					tearhost.GenField{Name: "expOff", Gen: tearhost.GInt(-180, 3600)},
					tearhost.GenField{Name: "iatOff", Gen: tearhost.GInt(-3600, 300)},
					tearhost.GenField{Name: "audMode", Gen: tearhost.GElement("single-good", "single-bad", "list-azp-good", "list-azp-missing", "list-azp-foreign", "list-only-good-noazp")},
					tearhost.GenField{Name: "evMode", Gen: tearhost.GElement("true-bool", "true-string", "false-bool", "false-string", "missing")},
					tearhost.GenField{Name: "subLen", Gen: tearhost.GInt(0, 260)},
					tearhost.GenField{Name: "nonceEq", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "issGood", Gen: tearhost.GElement(true, false)},
				), 2),
				tearhost.Generated("forged", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("forged")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("foreign-key", "alg-none", "alg-hs")},
				), 1),
				tearhost.Generated("pkce", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("pkce")},
					tearhost.GenField{Name: "verifier", Gen: tearhost.GElement("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk", "another-verifier-value", "x")},
				), 1),
				tearhost.Generated("flowstore", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("flowstore")},
					tearhost.GenField{Name: "expired", Gen: tearhost.GBool()},
				), 1),
			}, nil
		},
		Act: oidcAct,
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r struct {
				Op      string `json:"op"`
				Kind    string `json:"kind"`
				OK      bool   `json:"ok"`
				Got     string `json:"got"`
				Want    string `json:"want"`
				PutOK   bool   `json:"putOK"`
				Within  bool   `json:"within"`
				Fixed   string `json:"fixed"`
				ExpOff  int64  `json:"expOff"`
				IatOff  int64  `json:"iatOff"`
				AudMode string `json:"audMode"`
				EvMode  string `json:"evMode"`
				SubLen  int64  `json:"subLen"`
				NonceEq bool   `json:"nonceEq"`
				IssGood bool   `json:"issGood"`
			}
			if err := json.Unmarshal(reply, &r); err != nil {
				return err
			}
			switch r.Op {
			case "verify":
				expOK := r.ExpOff > -60
				iatOK := r.IatOff <= 60
				audOK := r.AudMode == "single-good" || r.AudMode == "list-azp-good" || r.AudMode == "list-only-good-noazp"
				evOK := r.EvMode == "true-bool" || r.EvMode == "true-string"
				subOK := r.SubLen >= 1 && r.SubLen <= 255
				want := expOK && iatOK && audOK && evOK && subOK && r.NonceEq && r.IssGood
				if r.OK != want {
					return tearhost.Assert("oidc-verify-rules", fmt.Sprintf("ok=%v want=%v expOff=%d iatOff=%d aud=%s ev=%s subLen=%d nonceEq=%v issGood=%v", r.OK, want, r.ExpOff, r.IatOff, r.AudMode, r.EvMode, r.SubLen, r.NonceEq, r.IssGood))
				}
			case "forged":
				if r.OK {
					return tearhost.Assert("oidc-forged-refused", r.Kind+" token accepted")
				}
			case "pkce":
				if len(r.Got) != 43 {
					return tearhost.Assert("pkce-challenge", fmt.Sprintf("challenge length %d want 43", len(r.Got)))
				}
				for _, ch := range r.Got {
					if !(ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
						return tearhost.Assert("pkce-challenge", "challenge not base64url")
					}
				}
				if r.Fixed != "" && r.Got != r.Fixed {
					return tearhost.Assert("pkce-challenge", "RFC7636 vector mismatch")
				}
			case "flowstore":
				if r.Within && !r.PutOK {
					return tearhost.Assert("flowstore-evicts-expired", "expired flows not evicted when full")
				}
				if !r.Within && r.PutOK {
					return tearhost.Assert("flowstore-refuses-when-full", "put accepted beyond capacity with only live flows")
				}
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func oidcAct(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	var in struct {
		Op       string `json:"op"`
		ExpOff   int64  `json:"expOff"`
		IatOff   int64  `json:"iatOff"`
		AudMode  string `json:"audMode"`
		EvMode   string `json:"evMode"`
		SubLen   int64  `json:"subLen"`
		NonceEq  bool   `json:"nonceEq"`
		IssGood  bool   `json:"issGood"`
		Kind     string `json:"kind"`
		Verifier string `json:"verifier"`
		Expired  bool   `json:"expired"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out := map[string]any{"op": in.Op, "kind": in.Kind}
	switch in.Op {
	case "verify":
		idp := newFakeIdP()
		defer idp.close()
		ks := newKeySet(http.DefaultClient, idp.endpoints().JWKS, time.Now)
		now := time.Now()
		nonce := "nonce-1"
		claims := tearBaseClaims(strings.Repeat("s", int(in.SubLen)), "someone@example.test", nonce, now)
		claims["exp"] = now.Add(time.Duration(in.ExpOff) * time.Second).Unix()
		claims["iat"] = now.Add(time.Duration(in.IatOff) * time.Second).Unix()
		if !in.IssGood {
			claims["iss"] = "https://evil.example"
		}
		if !in.NonceEq {
			claims["nonce"] = "someone-elses"
		}
		switch in.AudMode {
		case "single-bad":
			claims["aud"] = "another-client"
		case "list-azp-good":
			claims["aud"] = []string{tcClientID, "another-client"}
		case "list-azp-missing":
			claims["aud"] = []string{tcClientID, "another-client"}
			delete(claims, "azp")
		case "list-azp-foreign":
			claims["aud"] = []string{tcClientID, "another-client"}
			claims["azp"] = "another-client"
		case "list-only-good-noazp":
			claims["aud"] = []string{tcClientID}
			delete(claims, "azp")
		}
		switch in.EvMode {
		case "true-string":
			claims["email_verified"] = "true"
		case "false-bool":
			claims["email_verified"] = false
		case "false-string":
			claims["email_verified"] = "false"
		case "missing":
			delete(claims, "email_verified")
		}
		if in.SubLen == 0 {
			delete(claims, "sub")
		}
		_, err := ks.verify(context.Background(), idp.endpoints(), tcClientID, idp.sign(claims), nonce)
		out["ok"] = err == nil
		out["expOff"] = in.ExpOff
		out["iatOff"] = in.IatOff
		out["audMode"] = in.AudMode
		out["evMode"] = in.EvMode
		out["subLen"] = in.SubLen
		out["nonceEq"] = in.NonceEq
		out["issGood"] = in.IssGood
	case "forged":
		idp := newFakeIdP()
		defer idp.close()
		attacker := newFakeIdP()
		defer attacker.close()
		ks := newKeySet(http.DefaultClient, idp.endpoints().JWKS, time.Now)
		claims := tearBaseClaims("sub-1", "someone@example.test", "nonce-1", time.Now())
		var tok string
		switch in.Kind {
		case "foreign-key":
			tok = attacker.signWith(attacker.key, map[string]any{"alg": "RS256", "kid": idp.kid}, claims)
		case "alg-none":
			hb, _ := json.Marshal(map[string]any{"alg": "none", "kid": idp.kid})
			cb, _ := json.Marshal(claims)
			tok = base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb) + "."
		case "alg-hs":
			tok = idp.signWith(idp.key, map[string]any{"alg": "HS256", "kid": idp.kid}, claims)
		}
		_, err := ks.verify(context.Background(), idp.endpoints(), tcClientID, tok, "nonce-1")
		out["ok"] = err == nil
	case "pkce":
		got := pkceChallenge(in.Verifier)
		out["got"] = got
		if in.Verifier == "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" {
			out["fixed"] = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
		}
	case "flowstore":
		store := newFlowStore()
		now := time.Now()
		for i := 0; i < maxFlows; i++ {
			var key [32]byte
			key[0], key[1] = byte(i), byte(i>>8)
			exp := now.Add(time.Hour)
			if in.Expired {
				exp = now.Add(-time.Minute)
			}
			store.flows[key] = googleFlow{expires: exp}
		}
		ok := store.put(sha256Of("new-state"), googleFlow{expires: now.Add(time.Hour)}, now)
		out["putOK"] = ok
		out["within"] = in.Expired
	}
	b, _ := json.Marshal(out)
	return tearhost.Raw(b), nil
}
