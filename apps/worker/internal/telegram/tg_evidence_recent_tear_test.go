package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

const (
	tgRecentImmediateMinutes = 10
	tgRecentWindowMinutes    = 60
	tgRecentOfferCap         = 3
)

var tgRecentFacts = []struct{ merchant, amount string }{
	{"Mirota", "125000"},
	{"Gacoan", "83000"},
}

type tgRecentAct struct {
	Op    string `json:"op"`
	Age   string `json:"age"`
	Scope string `json:"scope"`
}

type tgRecentSeed struct {
	document  string
	merchant  string
	amount    string
	chat      int64
	household string
	userID    int64
	failed    bool
	ageMin    int
}

type tgRecentGateway struct {
	*tgRestModel
	mu   sync.Mutex
	reqs map[string]gateway.AgentRequest
}

func (g *tgRecentGateway) AgentTurn(ctx context.Context, source string, request gateway.AgentRequest) (gateway.AgentResponse, error) {
	g.mu.Lock()
	g.reqs[source] = request
	g.mu.Unlock()
	return g.tgRestModel.AgentTurn(ctx, source, request)
}

func (g *tgRecentGateway) request(source string) gateway.AgentRequest {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.reqs[source]
}

type tgRecentApp struct {
	app            *tgRestApp
	gw             *tgRecentGateway
	proc           *Processor
	memberChat     int64
	otherChat      int64
	otherHousehold string
	mu             sync.Mutex
	seeds          []tgRecentSeed
	texts          []string
	textN          int
}

func tgRecentOpen(tearhost.Ctx) (any, error) {
	app, err := tgRestNewApp("recent")
	if err != nil {
		return nil, err
	}
	a := &tgRecentApp{app: app, memberChat: app.addMember()}
	a.gw = &tgRecentGateway{tgRestModel: app.model, reqs: map[string]gateway.AgentRequest{}}
	a.proc = NewProcessor(app.pool, a.gw)
	var otherUser string
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Lain','unused') RETURNING id`, fmt.Sprintf("recent-lain-%d@example.test", app.stamp)).Scan(&otherUser))
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("lain %d", app.stamp)).Scan(&a.otherHousehold))
	a.otherChat = app.stamp + 100
	tgRestMust(app.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.otherHousehold, otherUser))
	tgRestMust(app.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, a.otherChat, a.otherHousehold, otherUser))
	return a, nil
}

func tgRecentClose(any) error { return nil }

func (a *tgRecentApp) photo(act tgRecentAct) {
	app := a.app
	age := 0
	switch act.Age {
	case "older":
		age = 30
	case "expired":
		age = 61
	}
	chat, household := app.chat, app.household
	userID := int64(0)
	payloadUser := chat
	switch act.Scope {
	case "other-chat":
		chat = a.memberChat
	case "other-household":
		chat, household = a.otherChat, a.otherHousehold
	case "other-user":
		userID, payloadUser = app.chat+9, app.chat+9
	}
	a.mu.Lock()
	fact := tgRecentFacts[len(a.seeds)%len(tgRecentFacts)]
	a.mu.Unlock()
	message := app.nextMessage()
	payload := map[string]any{"caption": "struk " + fact.merchant}
	if act.Scope != "no-sender" {
		payload["telegram_user_id"] = payloadUser
	}
	source := a.seedPhotoSource(chat, household, message, payload)
	serial := app.seq.Add(1)
	var attachment string
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, household, []byte(fmt.Sprintf("recent-%d-%d", app.stamp, serial)), fmt.Sprintf("recent/%d-%d.jpg", app.stamp, serial)).Scan(&attachment))
	status := "EXTRACTED"
	if act.Scope == "failed" {
		status = "FAILED"
	}
	var document string
	tgRestMust(app.pool.QueryRow(app.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'RECEIPT',$4) RETURNING id`, household, source, attachment, status).Scan(&document))
	tgRestMust(app.exec(`INSERT INTO transaction_proposal(household_id,source_event_id,proposed_type,amount,transaction_at,merchant_raw,description,confidence,proposal_status) VALUES($1,$2,'EXPENSE',$3,now(),$4,'belanja',0.9,'NEEDS_REVIEW')`, household, source, fact.amount, fact.merchant))
	if age > 0 {
		tgRestMust(app.exec(`UPDATE document SET created_at=now()-make_interval(mins => $2) WHERE id=$1`, document, age))
	}
	a.mu.Lock()
	a.seeds = append(a.seeds, tgRecentSeed{document: document, merchant: fact.merchant, amount: fact.amount, chat: chat, household: household, userID: userID, failed: status == "FAILED", ageMin: age})
	a.mu.Unlock()
	tgRestRequire("recent-photo-stored", app.num(`SELECT count(*) FROM document WHERE source_event_id=$1`, source) == 1, "a photo wrote %d documents", app.num(`SELECT count(*) FROM document WHERE source_event_id=$1`, source))
}

func (a *tgRecentApp) seedPhotoSource(chat int64, household string, messageID int64, payload map[string]any) string {
	raw, err := json.Marshal(payload)
	tgRestMust(err)
	stamp := testsupport.UniqueStamp()
	var sourceID string
	tgRestMust(a.app.pool.QueryRow(a.app.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_message_id,telegram_chat_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSED',$4,$5) RETURNING id`,
		household, fmt.Sprintf("photo-%d-%d", a.app.stamp, stamp), []byte(fmt.Sprintf("photo-%d-%d", a.app.stamp, stamp)), messageID, chat).Scan(&sourceID))
	tgRestMust(a.app.exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(raw)))
	return sourceID
}

func (a *tgRecentApp) refsFor(source string) map[string]string {
	out := map[string]string{}
	rows, err := a.app.pool.Query(a.app.ctx, `SELECT r.ref_key,r.entity_id::text FROM telegram_turn_reference r JOIN telegram_conversation_turn t ON t.id=r.turn_id WHERE t.source_event_id=$1 AND r.entity_type='EVIDENCE'`, source)
	if err != nil {
		tgRestMust(err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ref, document string
		tgRestMust(rows.Scan(&ref, &document))
		out[ref] = document
	}
	tgRestMust(rows.Err())
	return out
}

func (a *tgRecentApp) ceuCounts(source string) map[string]int {
	out := map[string]int{}
	rows, err := a.app.pool.Query(a.app.ctx, `SELECT action,count(*) FROM product_telemetry_event WHERE household_id=$1 AND source_event_id=$2 AND event_type='CEU_BINDING' GROUP BY action`, a.app.household, source)
	if err != nil {
		tgRestMust(err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var action string
		var n int
		tgRestMust(rows.Scan(&action, &n))
		out[action] = n
	}
	tgRestMust(rows.Err())
	return out
}

func tgRecentExpect(a *tgRecentApp, seeds []tgRecentSeed) (*tgRecentSeed, []*tgRecentSeed) {
	var fresh, older []*tgRecentSeed
	for i := range seeds {
		s := &seeds[i]
		if s.household != a.app.household || s.chat != a.app.chat || s.failed {
			continue
		}
		if s.userID != 0 && s.userID != a.app.chat {
			continue
		}
		if s.ageMin > tgRecentWindowMinutes {
			continue
		}
		if s.ageMin <= tgRecentImmediateMinutes {
			fresh = append(fresh, s)
		} else {
			older = append(older, s)
		}
	}
	switch {
	case len(fresh) == 1:
		return fresh[0], nil
	case len(fresh) == 0 && len(older) == 1:
		return older[0], nil
	case len(fresh) >= 2 || len(older) >= 2:
		return nil, append(append([]*tgRecentSeed{}, fresh...), older...)
	}
	return nil, nil
}

func tgRecentBool(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (a *tgRecentApp) runText() {
	app := a.app
	a.mu.Lock()
	seeds := append([]tgRecentSeed(nil), a.seeds...)
	a.textN++
	n := a.textN
	a.mu.Unlock()
	message := app.nextMessage()
	update := tgRestText(app.chat, message, 0, fmt.Sprintf("tolong catat pengeluaran #%d", n))
	source := app.seedSource(app.chat, message, "TELEGRAM_TEXT", update, "")
	a.mu.Lock()
	a.texts = append(a.texts, source)
	a.mu.Unlock()
	tgRestMust(a.proc.ProcessAgent(app.ctx, source))
	tgRestRequire("recent-text-processed", app.sourceStatus(source) == "PROCESSED", "text ended %s", app.sourceStatus(source))
	replies := app.replyTexts(app.chat, message)
	tgRestRequire("recent-text-answered", len(replies) == 1, "text got %d replies", len(replies))

	bound, candidates := tgRecentExpect(a, seeds)
	refDoc := a.refsFor(source)
	request := a.gw.request(source)
	content, _ := request.Content.(map[string]any)
	turn, _ := content["turn_context"].(map[string]any)
	boundCtx, hasBound := turn["bound_evidence"].(map[string]any)
	recentList, _ := turn["recent_evidence"].([]map[string]any)
	ambiguousFlag, _ := turn["evidence_ambiguous"].(bool)
	recentDocs := make([]string, 0, len(recentList))
	for _, entry := range recentList {
		ref, _ := entry["evidence_ref"].(string)
		recentDocs = append(recentDocs, refDoc[ref])
	}
	counts := a.ceuCounts(source)

	switch {
	case bound != nil:
		ref, _ := boundCtx["evidence_ref"].(string)
		doc := refDoc[ref]
		kind := evidenceBindingRecent
		if bound.ageMin <= tgRecentImmediateMinutes {
			kind = evidenceBindingImmediate
		}
		tgRestRequire("recent-offered-matches-intent", hasBound && doc == bound.document && len(recentList) == 0,
			"a text turn offered %v instead of the in-window receipt %q", recentDocs, bound.document)
		tgRestRequire("recent-binding-kind", hasBound && boundCtx["binding"] == kind, "binding = %v, want %s", boundCtx["binding"], kind)
	case len(candidates) > 0:
		wanted := map[string]bool{}
		for _, s := range candidates {
			wanted[s.document] = true
		}
		offered := !hasBound && len(recentList) > 0
		if len(candidates) > tgRecentOfferCap {
			offered = offered && len(recentList) == tgRecentOfferCap
		} else {
			seen := map[string]bool{}
			for _, document := range recentDocs {
				if !wanted[document] || seen[document] {
					offered = false
				}
				seen[document] = true
			}
			offered = offered && len(seen) == len(candidates)
		}
		tgRestRequire("recent-offered-matches-intent", offered, "a text turn offered %v, want the %d in-window candidates", recentDocs, len(candidates))
		tgRestRequire("recent-ambiguous-asks", ambiguousFlag, "an ambiguous turn did not ask: evidence_ambiguous=%v", ambiguousFlag)
		byDocument := map[string]tgRecentSeed{}
		for _, s := range seeds {
			byDocument[s.document] = s
		}
		named := len(recentList) > 0
		for position, entry := range recentList {
			seed := byDocument[recentDocs[position]]
			observed, _ := entry["observed"].(map[string]any)
			merchant, _ := observed["merchant"].(string)
			amount, _ := observed["amount_idr"].(string)
			named = named && strings.Contains(merchant, seed.merchant) && amount == seed.amount
		}
		tgRestRequire("recent-ambiguous-names-facts", named, "the clarification hides a merchant or amount for %v", recentDocs)
		tgRestRequire("recent-ambiguity-guesses-nothing",
			app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, app.household) == 0 &&
				app.num(`SELECT count(*) FROM review_item WHERE household_id=$1`, app.household) == 0,
			"ambiguity created financial rows")
	default:
		tgRestRequire("recent-offered-matches-intent", !hasBound && len(recentList) == 0,
			"a text turn offered evidence (%v) when nothing was in the window", recentDocs)
	}

	tgRestRequire("recent-telemetry-once",
		counts["RECENT_CONTEXT_BINDING"] == tgRecentBool(bound != nil) &&
			counts["AMBIGUOUS_CONTEXT"] == tgRecentBool(len(candidates) > 0),
		"CEU telemetry for the turn: RECENT=%d AMBIGUOUS=%d, want %d/%d",
		counts["RECENT_CONTEXT_BINDING"], counts["AMBIGUOUS_CONTEXT"], tgRecentBool(bound != nil), tgRecentBool(len(candidates) > 0))
}

func tgRecentReadCall(ref string) (gateway.ToolCall, map[string]any) {
	raw, _ := json.Marshal(map[string]any{"evidence_ref": ref})
	call := gateway.ToolCall{CallID: "read-evidence", Name: "get_evidence_context", Arguments: raw}
	args, err := ValidateNativeToolCall(call)
	tgRestMust(err)
	return call, args
}

func (a *tgRecentApp) financialState() string {
	return fmt.Sprintf("%d/%d",
		a.app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, a.app.household),
		a.app.num(`SELECT count(*) FROM review_item WHERE household_id=$1`, a.app.household))
}

func (a *tgRecentApp) runRead() {
	app := a.app
	var refKey, docID, sourceID string
	err := app.pool.QueryRow(app.ctx, `SELECT r.ref_key,r.entity_id::text,COALESCE(t.source_event_id::text,'') FROM telegram_turn_reference r JOIN telegram_conversation_turn t ON t.id=r.turn_id WHERE r.household_id=$1 AND r.entity_type='EVIDENCE' ORDER BY t.created_at DESC,r.id DESC LIMIT 1`, app.household).Scan(&refKey, &docID, &sourceID)
	if err != nil {
		return
	}
	tgRestMust(app.exec(`UPDATE telegram_turn_reference SET expires_at=now()+interval '60 minutes' WHERE household_id=$1 AND entity_type='EVIDENCE'`, app.household))
	class, known := agentToolClassFor("get_evidence_context")
	tgRestRequire("recent-read-tool-readonly", known && class == agentToolRead, "get_evidence_context class = %s, known = %v", class, known)
	found := false
	for _, tool := range readOnlyAgentTools(NativeFinanceTools(nil, false, false)) {
		found = found || tool.Name == "get_evidence_context"
	}
	tgRestRequire("recent-read-tool-readonly", found, "get_evidence_context is missing from the read-only catalog")
	for _, bad := range []string{docID, sourceID, "ev_1", "", "tx_1", "'; DROP TABLE document;--"} {
		raw, _ := json.Marshal(map[string]any{"evidence_ref": bad})
		if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "get_evidence_context", Arguments: raw}); err == nil {
			tgRestFail("recent-read-refs-validated", "evidence_ref %q was accepted", bad)
		}
	}
	if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "get_evidence_context", Arguments: json.RawMessage(`{"evidence_ref":"` + refKey + `","document_id":"x"}`)}); err == nil {
		tgRestFail("recent-read-refs-validated", "an extra document_id argument was accepted")
	}
	state := &agentState{SourceEventID: sourceID, HouseholdID: app.household, Update: tgRestText(app.chat, app.nextMessage(), 0, "cek dulu")}
	before := a.financialState()
	call, args := tgRecentReadCall(refKey)
	result, err := a.proc.executeAgentRead(app.ctx, state, call, args, "p1r1")
	tgRestMust(err)
	tgRestRequire("recent-read-ok", result.Status == "OK" && result.Facts["evidence"] != nil, "read result = %+v", result)
	rawResult, _ := json.Marshal(result)
	tgRestRequire("recent-read-no-canonical-leak", !strings.Contains(string(rawResult), docID) && !strings.Contains(string(rawResult), sourceID), "tool result leaks a canonical id: %s", rawResult)
	tgRestMust(app.exec(`UPDATE telegram_turn_reference SET expires_at=now()-interval '1 minute' WHERE household_id=$1 AND entity_type='EVIDENCE'`, app.household))
	result, err = a.proc.executeAgentRead(app.ctx, state, call, args, "p1r2")
	tgRestMust(err)
	tgRestRequire("recent-read-expired-refused", result.Status == "REFERENCE_EXPIRED", "expired read status = %s, want REFERENCE_EXPIRED", result.Status)
	foreign := &agentState{HouseholdID: a.otherHousehold, Update: tgRestText(a.otherChat, app.nextMessage(), 0, "cek dulu")}
	result, err = a.proc.executeAgentRead(app.ctx, foreign, call, args, "p1r3")
	tgRestMust(err)
	if result.Status != "REFERENCE_INVALID" {
		var foreignRows int
		tgRestMust(app.pool.QueryRow(app.ctx, `SELECT count(*) FROM telegram_turn_reference r JOIN telegram_conversation_turn t ON t.id=r.turn_id WHERE r.household_id=$1 AND r.telegram_user_id=$2 AND r.telegram_chat_id=$3 AND r.ref_key=$4 AND r.entity_type='EVIDENCE'`, a.otherHousehold, a.otherChat, a.otherChat, refKey).Scan(&foreignRows))
		var rows string
		tgRestMust(app.pool.QueryRow(app.ctx, `SELECT COALESCE(string_agg(r.ref_key||' hh='||r.household_id::text||' u='||r.telegram_user_id::text||' c='||r.telegram_chat_id::text||' src='||COALESCE(t.source_event_id::text,''),' | '),'') FROM telegram_turn_reference r JOIN telegram_conversation_turn t ON t.id=r.turn_id WHERE r.household_id=$1 AND r.entity_type='EVIDENCE'`, app.household).Scan(&rows))
		tgRestFail("recent-read-foreign-refused", "foreign read status = %s, want REFERENCE_INVALID (ref %s doc %s src %s foreignRows=%d rows: %s)", result.Status, refKey, docID, sourceID, foreignRows, rows)
	}
	tgRestRequire("recent-read-writes-nothing", a.financialState() == before, "a read changed financial state: %s -> %s", before, a.financialState())
}

func tgRecentRun(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	var act tgRecentAct
	if err := json.Unmarshal(raw, &act); err != nil {
		return nil, err
	}
	a := w.App.(*tgRecentApp)
	switch act.Op {
	case "photo":
		a.photo(act)
	case "text":
		a.runText()
	case "read":
		a.runRead()
	}
	return tearhost.Raw(`{"ok":true}`), nil
}

func tgRecentSafeRun(w *tearhost.World, action tearhost.Raw) (res tearhost.Raw, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	return tgRecentRun(w, action)
}

func tgRecentChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	a := w.App.(*tgRecentApp)
	out := []tearhost.Choice{
		tearhost.Generated("photo", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("photo")},
			tearhost.GenField{Name: "age", Gen: tearhost.GElement("fresh", "fresh", "fresh", "older", "older", "expired", "expired")},
			tearhost.GenField{Name: "scope", Gen: tearhost.GElement("owner", "owner", "owner", "owner", "other-chat", "other-household", "other-user", "no-sender", "failed")},
		), 8),
		tearhost.Generated("text", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
		), 6),
	}
	if a.app.num(`SELECT count(*) FROM telegram_turn_reference WHERE household_id=$1 AND entity_type='EVIDENCE'`, a.app.household) > 0 {
		out = append(out, tearhost.Exact(map[string]any{"op": "read"}, 2))
	}
	return out, nil
}

func tgRecentRound(w *tearhost.World, actions []tearhost.Raw) ([]tearhost.Raw, error) {
	results := make([]tearhost.Raw, len(actions))
	var texts []int
	for i, action := range actions {
		var act tgRecentAct
		if json.Unmarshal(action, &act) == nil && act.Op == "text" {
			texts = append(texts, i)
			continue
		}
		r, err := tgRecentSafeRun(w, action)
		if err != nil {
			return nil, err
		}
		results[i] = r
	}
	if len(texts) > 1 {
		errs := make([]error, len(texts))
		var wg sync.WaitGroup
		for pos, i := range texts {
			wg.Add(1)
			go func(pos, i int) {
				defer wg.Done()
				results[i], errs[pos] = tgRecentSafeRun(w, actions[i])
			}(pos, i)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
	} else if len(texts) == 1 {
		r, err := tgRecentSafeRun(w, actions[texts[0]])
		if err != nil {
			return nil, err
		}
		results[texts[0]] = r
	}
	return results, nil
}

func tgRecentDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "tg-evidence-recent",
			Description: "recent evidence binding: a receipt binds only inside its time window (fresh binds immediately, 11-60 minutes binds as recent, older never binds), two plausible candidates ask instead of guessing, foreign chats and households never bind, and get_evidence_context refuses expired and foreign refs without writing",
			MaxSteps:    10,
			Concurrency: 2,
			Hosts:       []string{"app"},
		},
		Open:    tgRecentOpen,
		Close:   tgRecentClose,
		Choices: tgRecentChoices,
		Round:   tgRecentRound,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			return tgRecentRun(w, raw)
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*tgRecentApp)
			a.mu.Lock()
			seeds := append([]tgRecentSeed(nil), a.seeds...)
			texts := append([]string(nil), a.texts...)
			a.mu.Unlock()
			for _, s := range seeds {
				if s.household != a.app.household {
					continue
				}
				if a.app.num(`SELECT count(*) FROM document WHERE id=$1 AND household_id=$2`, s.document, a.app.household) != 1 {
					return tearhost.Assert("recent-evidence-never-deleted", fmt.Sprintf("the seeded receipt %s is gone", s.document))
				}
			}
			for _, source := range texts {
				counts := a.ceuCounts(source)
				if counts["RECENT_CONTEXT_BINDING"] > 1 || counts["AMBIGUOUS_CONTEXT"] > 1 {
					return tearhost.Assert("recent-bound-once-per-message", fmt.Sprintf("source %s bound twice: RECENT=%d AMBIGUOUS=%d", source, counts["RECENT_CONTEXT_BINDING"], counts["AMBIGUOUS_CONTEXT"]))
				}
			}
			if a.app.num(`SELECT count(*) FROM transaction WHERE household_id=$1`, a.app.household) != 0 ||
				a.app.num(`SELECT count(*) FROM review_item WHERE household_id=$1`, a.app.household) != 0 {
				return tearhost.Assert("recent-binding-creates-no-transaction", "binding or reading created financial rows")
			}
			return nil
		},
	}
}

func init() { RegisterTear(tgRecentDef()) }
