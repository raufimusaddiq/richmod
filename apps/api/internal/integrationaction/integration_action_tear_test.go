package integrationaction

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type iaApp struct {
	mu      sync.Mutex
	pool    *pgxpool.Pool
	h       *Handler
	hh      string
	hhB     string
	owner   auth.Principal
	member  auth.Principal
	ownerB  auth.Principal
	noHH    auth.Principal
	stamp   string
	sources []iaSource
	actions []iaActionRow
}

type iaSource struct {
	ID     string
	Status string
	Jobs   []string
}

type iaActionRow struct {
	ID       string
	SourceID string
	Type     string
	Kind     string
	Status   string
}

type iaState struct {
	Resolved map[string]bool `json:"resolved"`
}

type iaAct struct {
	Op     string `json:"op"`
	Idx    int    `json:"idx"`
	Who    string `json:"who"`
	Source string `json:"source"`
	Job    string `json:"job"`
	Kind   string `json:"kind"`
	Type   string `json:"type"`
}

type iaReply struct {
	Op           string   `json:"op"`
	Status       int      `json:"status"`
	Count        int      `json:"count"`
	IDs          []string `json:"ids,omitempty"`
	HasURL       *bool    `json:"hasUrl,omitempty"`
	HasCode      *bool    `json:"hasCode,omitempty"`
	SrcStatus    string   `json:"srcStatus,omitempty"`
	Audit        int      `json:"audit"`
	ResolveAudit int      `json:"resolveAudit"`
	AutoAudit    int      `json:"autoAudit"`
	SrcID        string   `json:"srcId,omitempty"`
	ActionID     string   `json:"actionId,omitempty"`
}

func iaNewState() *iaState {
	return &iaState{Resolved: map[string]bool{}}
}

func (a *iaApp) principal(who string) auth.Principal {
	switch who {
	case "member":
		return a.member
	case "ownerB":
		return a.ownerB
	case "nohh":
		return a.noHH
	default:
		return a.owner
	}
}

func (a *iaApp) serve(p auth.Principal, method, path, id string, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if id != "" {
		r.SetPathValue("id", id)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	rec := httptest.NewRecorder()
	handle(rec, r)
	return rec
}

func (a *iaApp) addSource(status string, jobs []string) (string, error) {
	bg := context.Background()
	ext := fmt.Sprintf("ia-src-%s-%d", a.stamp, time.Now().UnixNano())
	var id string
	if err := a.pool.QueryRow(bg, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),$3,$4) RETURNING id`, a.hh, ext, []byte(ext), status).Scan(&id); err != nil {
		return "", err
	}
	for _, js := range jobs {
		if _, err := a.pool.Exec(bg, `INSERT INTO job(type,payload_json,status,max_attempts) VALUES('PROCESS_TELEGRAM_TEXT',jsonb_build_object('source_event_id',$1::text),$2,3)`, id, js); err != nil {
			return "", err
		}
	}
	a.sources = append(a.sources, iaSource{ID: id, Status: status, Jobs: jobs})
	return id, nil
}

func (a *iaApp) recordAction(srcID, status, kind string) (string, error) {
	return a.recordActionTyped(srcID, status, reviewdomain.FailedSourceIntegrationType, kind)
}

func (a *iaApp) recordActionTyped(srcID, status, itype, kind string) (string, error) {
	bg := context.Background()
	var id string
	err := a.pool.QueryRow(bg, `INSERT INTO integration_action(household_id,integration_type,action_type,status,title,description,action_url,action_code,dedupe_key,metadata_json) VALUES($1,$2,$3,$4,'Action','Desc','https://example.invalid/act','123456',$5,jsonb_build_object('source_event_id',$5::text)) RETURNING id`, a.hh, itype, kind, status, srcID).Scan(&id)
	if err != nil {
		return "", err
	}
	a.actions = append(a.actions, iaActionRow{ID: id, SourceID: srcID, Type: itype, Kind: kind, Status: status})
	return id, nil
}

func (a *iaApp) srcStatus(id string) string {
	var s string
	_ = a.pool.QueryRow(context.Background(), `SELECT processing_status FROM source_event WHERE id=$1`, id).Scan(&s)
	return s
}

func (a *iaApp) actionStatus(id string) string {
	var s string
	_ = a.pool.QueryRow(context.Background(), `SELECT status FROM integration_action WHERE id=$1`, id).Scan(&s)
	return s
}

func (a *iaApp) auditCount(entityID, action string) int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2::uuid AND action=$3`, a.hh, entityID, action).Scan(&n)
	return n
}

func (a *iaApp) resolveAuditCount(actionID string) int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2::uuid AND action='RESOLVE_INTEGRATION_ACTION' AND actor_type='USER'`, a.hh, actionID).Scan(&n)
	return n
}

func (a *iaApp) autoAuditCount(actionID string) int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE household_id=$1 AND entity_id=$2::uuid AND action='AUTO_RESOLVE_INTEGRATION_ACTION' AND actor_type='SYSTEM'`, a.hh, actionID).Scan(&n)
	return n
}

func iaOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) {
		pool.Close()
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "integration-action")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	var hh, hhB, owner, member, ownerB string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&hh); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-b").Scan(&hhB); err != nil {
		return fail(err)
	}
	for _, u := range []struct {
		label string
		out   *string
	}{{"owner", &owner}, {"member", &member}, {"ownerb", &ownerB}} {
		if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,$2,'unused') RETURNING id`, fmt.Sprintf("%s-%s-%s@example.test", trial.Prefix, u.label, stamp), u.label).Scan(u.out); err != nil {
			return fail(err)
		}
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'MEMBER'),($4,$5,'OWNER')`, hh, owner, member, hhB, ownerB); err != nil {
		return fail(err)
	}
	a := &iaApp{
		pool: pool, h: NewHandler(pool), hh: hh, hhB: hhB, stamp: stamp,
		owner:  auth.Principal{UserID: owner, Household: &auth.Membership{HouseholdID: hh, Role: "OWNER"}},
		member: auth.Principal{UserID: member, Household: &auth.Membership{HouseholdID: hh, Role: "MEMBER"}},
		ownerB: auth.Principal{UserID: ownerB, Household: &auth.Membership{HouseholdID: hhB, Role: "OWNER"}},
		noHH:   auth.Principal{UserID: owner},
	}
	specs := []struct {
		status string
		jobs   []string
	}{
		{"FAILED", nil},
		{"RECEIVED", []string{"FAILED"}},
		{"PROCESSING", []string{"FAILED"}},
		{"RECEIVED", nil},
		{"PROCESSED", []string{"FAILED"}},
		{"FAILED", []string{"PENDING"}},
		{"RECEIVED", []string{"RUNNING"}},
		{"IGNORED", nil},
	}
	for _, sp := range specs {
		_, err := a.addSource(sp.status, sp.jobs)
		if err != nil {
			return fail(err)
		}
	}
	procSrc := a.sources[4].ID
	if _, err := a.recordAction(procSrc, "RESOLVED", reviewdomain.FailedSourceActionType); err != nil {
		return fail(err)
	}
	return a, nil
}

func iaEnsureSeeds(a *iaApp, st *iaState) {
	if len(st.Resolved) > 0 {
		return
	}
	for _, row := range a.actions {
		if row.Status == "RESOLVED" {
			st.Resolved[row.ID] = true
		}
	}
}

func iaDo(a *iaApp, act iaAct) iaReply {
	bg := context.Background()
	switch act.Op {
	case "list":
		p := a.principal(act.Who)
		rec := a.serve(p, http.MethodGet, "/api/v1/integration-actions", "", a.h.List)
		if rec.Code != 200 {
			return iaReply{Op: act.Op, Status: rec.Code}
		}
		var items []Action
		_ = json.Unmarshal(rec.Body.Bytes(), &items)
		r := iaReply{Op: act.Op, Status: rec.Code, Count: len(items)}
		for _, it := range items {
			r.IDs = append(r.IDs, it.ID)
			if it.ActionURL != nil {
				v := true
				r.HasURL = &v
			}
			if it.ActionCode != nil {
				v := true
				r.HasCode = &v
			}
		}
		if len(items) == 0 {
			f := false
			r.HasURL = &f
			r.HasCode = &f
		}
		return r
	case "resolve":
		if act.Idx < 0 || act.Idx >= len(a.actions) {
			return iaReply{Op: act.Op, Status: -1}
		}
		row := a.actions[act.Idx]
		p := a.principal(act.Who)
		rec := a.serve(p, http.MethodPost, "/api/v1/integration-actions/"+row.ID+"/resolve", row.ID, a.h.Resolve)
		r := iaReply{Op: act.Op, Status: rec.Code, ActionID: row.ID, SrcID: row.SourceID}
		if rec.Code == 403 || rec.Code == 404 || rec.Code == 204 {
			r.SrcStatus = a.srcStatus(row.SourceID)
		}
		if rec.Code == 204 {
			r.Audit = a.auditCount(row.SourceID, "IGNORE_FAILED_SOURCE")
			r.ResolveAudit = a.resolveAuditCount(row.ID)
		}
		return r
	case "sweep":
		n, err := reviewdomain.SweepFailedSources(bg, a.pool, 1000)
		if err != nil {
			return iaReply{Op: act.Op, Status: 500, Count: n}
		}
		var cnt int
		_ = a.pool.QueryRow(bg, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND integration_type=$2 AND action_type=$3 AND status='OPEN'`, a.hh, reviewdomain.FailedSourceIntegrationType, reviewdomain.FailedSourceActionType).Scan(&cnt)
		return iaReply{Op: act.Op, Status: 200, Count: cnt}
	case "auto":
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return iaReply{Op: act.Op, Status: 500}
		}
		defer tx.Rollback(bg)
		n, err := AutoResolve(bg, tx, a.hh, reviewdomain.FailedSourceIntegrationType, reviewdomain.FailedSourceActionType, "tear")
		if err != nil {
			return iaReply{Op: act.Op, Status: 500}
		}
		if err := tx.Commit(bg); err != nil {
			return iaReply{Op: act.Op, Status: 500}
		}
		return iaReply{Op: act.Op, Status: 200, Count: n}
	case "refail":
		if act.Idx < 0 || act.Idx >= len(a.sources) {
			return iaReply{Op: act.Op, Status: -1}
		}
		src := a.sources[act.Idx]
		_, _ = a.pool.Exec(bg, `UPDATE source_event SET processing_status='FAILED' WHERE id=$1 AND household_id=$2 AND processing_status='IGNORED'`, src.ID, a.hh)
		return iaReply{Op: act.Op, Status: 200, SrcID: src.ID, SrcStatus: a.srcStatus(src.ID)}
	case "add-action":
		if act.Idx < 0 || act.Idx >= len(a.sources) {
			return iaReply{Op: act.Op, Status: -1}
		}
		src := a.sources[act.Idx]
		kind := act.Kind
		if kind == "" {
			kind = reviewdomain.FailedSourceActionType
		}
		itype := act.Type
		if itype == "" {
			itype = reviewdomain.FailedSourceIntegrationType
		}
		id, err := a.recordActionTyped(src.ID, "OPEN", itype, kind)
		if err != nil {
			return iaReply{Op: act.Op, Status: 500, SrcID: src.ID}
		}
		return iaReply{Op: act.Op, Status: 201, ActionID: id, SrcID: src.ID}
	}
	return iaReply{Op: act.Op, Status: -1}
}

func iaRefailedInRound(a *iaApp, roundActs []iaAct, srcID string) bool {
	for _, ra := range roundActs {
		if ra.Op == "refail" && ra.Idx >= 0 && ra.Idx < len(a.sources) && a.sources[ra.Idx].ID == srcID {
			return true
		}
	}
	return false
}

func iaJudge(a *iaApp, st *iaState, act iaAct, r iaReply, preResolved, preSource map[string]string, preActionCount, preOpenCount map[string]int, roundActs []iaAct) error {
	switch act.Op {
	case "list":
		if act.Who == "nohh" && r.Status != 403 {
			return tearhost.Assert("nohh-list-forbidden", fmt.Sprintf("got %d want 403", r.Status))
		}
		if act.Who == "ownerB" && r.Count != 0 {
			return tearhost.Assert("foreign-list-empty", fmt.Sprintf("foreign owner saw %d actions", r.Count))
		}
		if act.Who == "member" && r.HasURL != nil && *r.HasURL {
			return tearhost.Assert("member-hides-url-code", "member saw action URL/code")
		}
		if act.Who == "owner" && r.Count > 0 && r.HasURL != nil && !*r.HasURL {
			return tearhost.Assert("owner-sees-url-code", "owner did not see action URL/code")
		}
		for _, id := range r.IDs {
			if preResolved[id] == "RESOLVED" {
				return tearhost.Assert("list-only-open", "list showed a resolved action")
			}
			found := false
			for _, row := range a.actions {
				if row.ID == id {
					found = true
				}
			}
			if !found {
				return tearhost.Assert("list-household-scoped", "list showed unknown action "+id)
			}
		}
	case "resolve":
		if act.Idx < 0 || act.Idx >= len(a.actions) {
			return nil
		}
		row := a.actions[act.Idx]
		if act.Who == "member" {
			if r.Status != 403 {
				return tearhost.Assert("member-cannot-resolve", fmt.Sprintf("got %d want 403", r.Status))
			}
			return nil
		}
		if act.Who == "nohh" {
			if r.Status != 403 {
				return tearhost.Assert("nohh-resolve-forbidden", fmt.Sprintf("got %d want 403", r.Status))
			}
			return nil
		}
		if act.Who == "ownerB" {
			if r.Status != 404 {
				return tearhost.Assert("foreign-resolve-404", fmt.Sprintf("got %d want 404", r.Status))
			}
			if preSource[row.SourceID] != "" && r.SrcStatus != preSource[row.SourceID] {
				return tearhost.Assert("foreign-resolve-untouched", fmt.Sprintf("source changed %s -> %s", preSource[row.SourceID], r.SrcStatus))
			}
			return nil
		}
		if preResolved[row.ID] == "RESOLVED" {
			if r.Status != 404 {
				return tearhost.Assert("settled-never-rewritten", fmt.Sprintf("re-resolve got %d want 404", r.Status))
			}
			return nil
		}
		if r.Status == 204 {
			if r.ResolveAudit != 1 {
				return tearhost.Assert("resolve-audited-once", fmt.Sprintf("action %s resolve audits=%d", row.ID, r.ResolveAudit))
			}
			st.Resolved[row.ID] = true
			if row.Kind == reviewdomain.FailedSourceActionType {
				now := r.SrcStatus
				pre := preSource[row.SourceID]
				if pre == "RECEIVED" || pre == "PROCESSING" || pre == "FAILED" {
					if now != "IGNORED" {
						return tearhost.Assert("resolve-ignores-live-source", fmt.Sprintf("source %s -> %s want IGNORED", pre, now))
					}
					if r.Audit != 1 {
						return tearhost.Assert("ignore-audited-once", fmt.Sprintf("audit=%d want 1", r.Audit))
					}
				} else if pre != "" {
					if now != pre {
						return tearhost.Assert("resolve-keeps-finished-source", fmt.Sprintf("source %s -> %s", pre, now))
					}
					if r.Audit != 0 {
						return tearhost.Assert("no-audit-without-ignore", fmt.Sprintf("audit=%d want 0", r.Audit))
					}
				}
			}
		} else if r.Status == 404 {
			if a.actionStatus(row.ID) == "OPEN" {
				return tearhost.Assert("resolve-open-succeeds", "open action resolve returned 404")
			}
		} else {
			return tearhost.Assert("resolve-status", fmt.Sprintf("got %d", r.Status))
		}
	case "sweep":
		for _, s := range a.sources {
			cur := preSource[s.ID]
			if cur == "" {
				cur = a.srcStatus(s.ID)
			}
			live := cur == "RECEIVED" || cur == "PROCESSING" || cur == "FAILED"
			hasPending := false
			hasFailedJob := false
			for _, j := range s.Jobs {
				if j == "PENDING" || j == "RUNNING" {
					hasPending = true
				}
				if j == "FAILED" {
					hasFailedJob = true
				}
			}
			eligible := live && !hasPending && (cur == "FAILED" || hasFailedJob)
			before := preActionCount[s.ID]
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.hh, s.ID).Scan(&n)
			if !eligible && cur == "IGNORED" && before == 0 && n != 0 && !iaRefailedInRound(a, roundActs, s.ID) {
				return tearhost.Assert("ignored-source-absorbing", fmt.Sprintf("source %s status=%s created %d actions", s.ID, cur, n))
			}
			if !eligible && before == 0 && n != 0 && !iaRefailedInRound(a, roundActs, s.ID) {
				return tearhost.Assert("sweep-creates-only-from-live-source", fmt.Sprintf("source %s status=%s created %d actions", s.ID, cur, n))
			}
			if eligible && before == 0 && n != 1 {
				return tearhost.Assert("sweep-creates-open-for-live-failed", fmt.Sprintf("source %s status=%s actions=%d want 1", s.ID, cur, n))
			}
			if eligible && before > 0 && n < before {
				return tearhost.Assert("sweep-keeps-existing-action", fmt.Sprintf("source %s actions %d -> %d", s.ID, before, n))
			}
			autoInRound := false
			for _, ra := range roundActs {
				if ra.Op == "auto" {
					autoInRound = true
				}
			}
			if n > before && !autoInRound {
				var openNow, openBefore int
				_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2 AND status='OPEN'`, a.hh, s.ID).Scan(&openNow)
				openBefore = preOpenCount[s.ID]
				if openNow-openBefore != n-before {
					return tearhost.Assert("sweep-new-actions-open", fmt.Sprintf("source %s new=%d openDelta=%d", s.ID, n-before, openNow-openBefore))
				}
			}
			if cur == "IGNORED" && !iaRefailedInRound(a, roundActs, s.ID) && a.srcStatus(s.ID) != "IGNORED" {
				return tearhost.Assert("ignored-source-absorbing", fmt.Sprintf("source %s left IGNORED after sweep", s.ID))
			}
		}
		for _, row := range a.actions {
			if st.Resolved[row.ID] && a.actionStatus(row.ID) != "RESOLVED" {
				return tearhost.Assert("settled-survives-sweep", "resolved action changed by sweep")
			}
		}
	case "auto":
		if r.Status != 200 {
			return tearhost.Assert("auto-status", fmt.Sprintf("got %d", r.Status))
		}
		for _, row := range a.actions {
			if preResolved[row.ID] == "RESOLVED" && a.actionStatus(row.ID) != "RESOLVED" {
				return tearhost.Assert("auto-never-rewrites-settled", "settled action rewritten by auto-resolve")
			}
			matching := row.Kind == reviewdomain.FailedSourceActionType && row.Type == reviewdomain.FailedSourceIntegrationType
			if matching && preResolved[row.ID] == "OPEN" && a.actionStatus(row.ID) == "RESOLVED" {
				st.Resolved[row.ID] = true
				siblingUserResolved := false
				for _, ra := range roundActs {
					if ra.Op == "resolve" && ra.Idx >= 0 && ra.Idx < len(a.actions) && a.actions[ra.Idx].ID == row.ID {
						siblingUserResolved = true
					}
				}
				if siblingUserResolved {
					continue
				}
				if n := a.autoAuditCount(row.ID); n != 1 {
					return tearhost.Assert("auto-audited-once", fmt.Sprintf("action %s auto audits=%d", row.ID, n))
				}
				if n := a.resolveAuditCount(row.ID); n != 0 {
					return tearhost.Assert("auto-not-user-audited", fmt.Sprintf("action %s resolve audits=%d", row.ID, n))
				}
			}
			if !matching && preResolved[row.ID] == "OPEN" && a.actionStatus(row.ID) != "OPEN" {
				siblingResolved2 := false
				for _, ra := range roundActs {
					if ra.Op == "resolve" && ra.Idx >= 0 && ra.Idx < len(a.actions) && a.actions[ra.Idx].ID == row.ID {
						siblingResolved2 = true
					}
				}
				if !siblingResolved2 {
					return tearhost.Assert("auto-skips-non-matching", fmt.Sprintf("action %s (%s/%s) touched by auto-resolve", row.ID, row.Type, row.Kind))
				}
			}
		}
		for _, s := range a.sources {
			siblingResolved := false
			for _, ra := range roundActs {
				if ra.Op == "resolve" && ra.Idx >= 0 && ra.Idx < len(a.actions) && a.actions[ra.Idx].SourceID == s.ID {
					siblingResolved = true
				}
			}
			if siblingResolved {
				continue
			}
			if before, ok := preSource[s.ID]; ok && before != "" && !iaRefailedInRound(a, roundActs, s.ID) {
				if after := a.srcStatus(s.ID); after != before {
					return tearhost.Assert("auto-never-changes-sources", fmt.Sprintf("source %s %s -> %s", s.ID, before, after))
				}
			}
		}
	case "refail":
		if act.Idx >= 0 && act.Idx < len(a.sources) {
			src := a.sources[act.Idx]

			for _, row := range a.actions {
				if row.SourceID == src.ID && st.Resolved[row.ID] && a.actionStatus(row.ID) != "RESOLVED" {
					return tearhost.Assert("refail-never-reopens-settled", "settled action reopened by source refail")
				}
			}
		}
	}
	return nil
}

func iaRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*iaApp)
	st := w.State.(*iaState)
	iaEnsureSeeds(a, st)
	acts := make([]iaAct, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
		if acts[i].Who == "" {
			acts[i].Who = "owner"
		}
	}
	preResolved := map[string]string{}
	preSource := map[string]string{}
	for _, row := range a.actions {
		preResolved[row.ID] = a.actionStatus(row.ID)
	}
	for _, s := range a.sources {
		preSource[s.ID] = a.srcStatus(s.ID)
	}
	preActionCount := map[string]int{}
	preOpenCount := map[string]int{}
	for _, s := range a.sources {
		var n, on int
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2`, a.hh, s.ID).Scan(&n)
		preActionCount[s.ID] = n
		_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM integration_action WHERE household_id=$1 AND dedupe_key=$2 AND status='OPEN'`, a.hh, s.ID).Scan(&on)
		preOpenCount[s.ID] = on
	}
	replies := make([]iaReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = iaDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	delivered := map[string]int{}
	for _, r := range replies {
		if r.Op == "resolve" && r.Status == 204 && r.ActionID != "" {
			delivered[r.ActionID]++
		}
	}
	for id, n := range delivered {
		if n > 1 {
			return nil, tearhost.Assert("concurrent-resolve-once", fmt.Sprintf("action %s resolved %d times in one round", id, n))
		}
	}
	a.muRefresh()
	siblingAdded := map[string]int{}
	for i, r := range replies {
		if acts[i].Op == "add-action" && r.Status == 201 && r.SrcID != "" {
			siblingAdded[r.SrcID]++
		}
	}
	for srcID, n := range siblingAdded {
		preActionCount[srcID] += n
		preOpenCount[srcID] += n
	}
	for i, r := range replies {
		if acts[i].Op == "resolve" && r.Status == 204 && r.SrcID != "" {
			preOpenCount[r.SrcID]--
		}
	}
	for i := range acts {
		if err := iaJudge(a, st, acts[i], replies[i], preResolved, preSource, preActionCount, preOpenCount, acts); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		b, _ := json.Marshal(r)
		out[i] = b
	}
	return out, nil
}

func (a *iaApp) muRefresh() {
	rows, err := a.pool.Query(context.Background(), `SELECT id::text, COALESCE(metadata_json->>'source_event_id',''), status, integration_type, action_type FROM integration_action WHERE household_id=$1 ORDER BY created_at`, a.hh)
	if err != nil {
		return
	}
	defer rows.Close()
	seen := map[string]bool{}
	for _, r := range a.actions {
		seen[r.ID] = true
	}
	for rows.Next() {
		var id, src, status, itype, atype string
		if err := rows.Scan(&id, &src, &status, &itype, &atype); err != nil {
			continue
		}
		if !seen[id] {
			a.actions = append(a.actions, iaActionRow{ID: id, SourceID: src, Type: itype, Kind: atype, Status: status})
			seen[id] = true
		}
	}
}

func iaCheck(w *tearhost.World) error {
	a := w.App.(*iaApp)
	st := w.State.(*iaState)
	for _, row := range a.actions {
		cur := a.actionStatus(row.ID)
		if st.Resolved[row.ID] && cur != "RESOLVED" {
			return tearhost.Assert("settled-action-never-rewritten", fmt.Sprintf("action %s settled but now %s", row.ID, cur))
		}
		if cur == "DISMISSED" || cur == "EXPIRED" {
			return tearhost.Assert("no-dismiss-expire-created", fmt.Sprintf("action %s is %s", row.ID, cur))
		}
	}
	return nil
}

func init() {
	RegisterTear(iaDef())
}

func iaDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "integration-action-model",
			Description: "household isolation, owner/member roles, resolve finalises failed source, sweep and auto-resolve never rewrite settled actions, concurrency 2",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return iaNewState() },
		Open:     iaOpen,
		Close: func(app any) error {
			app.(*iaApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*iaApp)
			var n int
			_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM integration_action WHERE household_id=$1`, a.hh).Scan(&n)
			b, _ := json.Marshal(map[string]any{"actions": n, "sources": len(a.sources)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*iaApp)
			nSrc := len(a.sources)
			nAct := len(a.actions)
			idx := tearhost.GInt(0, int64(max(nSrc-1, 0)))
			actIdx := tearhost.GInt(0, int64(max(nAct-1, 0)))
			choices := []tearhost.Choice{
				tearhost.Generated("list", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
					tearhost.GenField{Name: "who", Gen: tearhost.GElement("owner", "member", "ownerB", "nohh")},
				), 2),
				tearhost.Generated("sweep", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("sweep")},
					tearhost.GenField{Name: "who", Gen: tearhost.GConst("owner")},
				), 2),
				tearhost.Generated("auto", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("auto")},
					tearhost.GenField{Name: "who", Gen: tearhost.GConst("owner")},
				), 1),
				tearhost.Generated("refail", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("refail")},
					tearhost.GenField{Name: "idx", Gen: idx},
					tearhost.GenField{Name: "who", Gen: tearhost.GConst("owner")},
				), 1),
				tearhost.Generated("add-action", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("add-action")},
					tearhost.GenField{Name: "idx", Gen: idx},
					tearhost.GenField{Name: "who", Gen: tearhost.GConst("owner")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("", reviewdomain.FailedSourceActionType, "OTHER_ACTION")},
					tearhost.GenField{Name: "type", Gen: tearhost.GElement("", reviewdomain.FailedSourceIntegrationType, "OTHER_TYPE")},
				), 1),
			}
			if nAct > 0 {
				choices = append(choices, tearhost.Generated("resolve", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolve")},
					tearhost.GenField{Name: "idx", Gen: actIdx},
					tearhost.GenField{Name: "who", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst("owner")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("member")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("ownerB")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("nohh")})},
				), 3))
			}
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := iaRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: iaRound,
		Check: iaCheck,
	}
}
