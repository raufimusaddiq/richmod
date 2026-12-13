package salary

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type smApp struct {
	pool      *pgxpool.Pool
	h         *Handler
	owner     auth.Principal
	member    auth.Principal
	household string
	sources   map[string]string
	employers map[string]string
	paySource string
}

type smState struct {
	SelectOK bool `json:"selectOK"`
}

type smAction struct {
	Op     string `json:"op"`
	Source string `json:"source"`
	Role   string `json:"role"`
}

type smReply struct {
	Op     string `json:"op"`
	Source string `json:"source"`
	Role   string `json:"role"`
	Status int    `json:"status"`
	Leak   bool   `json:"leak,omitempty"`
	Err    string `json:"err,omitempty"`
}

type smSnap struct {
	sources string
	audits  int
}

func init() {
	RegisterTear(smDef())
}

func smDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "salary-model",
			Description: "owner-only primary salary selection scoped to the household's active sources, audited once per success, two calls at a time, racing the payslip salary-mark path on the same household",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &smState{} },
		Open:     smOpen,
		Close: func(app any) error {
			app.(*smApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			source := tearhost.GFrequency(
				tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst("own0")},
				tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst("own1")},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("inactive")},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("foreign")},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("malformed")},
			)
			role := tearhost.GFrequency(
				tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst("owner")},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("member")},
			)
			markSource := tearhost.GFrequency(
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("own0")},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("own1")},
			)
			return []tearhost.Choice{
				tearhost.Generated("select", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("select")},
					tearhost.GenField{Name: "source", Gen: source},
					tearhost.GenField{Name: "role", Gen: role},
				), 5),
				tearhost.Generated("list", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list")},
				), 1),
				tearhost.Generated("mark", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("mark")},
					tearhost.GenField{Name: "source", Gen: markSource},
				), 4),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := smRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: smRound,
		Check: smCheck,
	}
}

func smOpen(ctx tearhost.Ctx) (any, error) {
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
	trial := testsupport.NewTrial(ctx, "salary-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	a := &smApp{pool: pool, h: NewHandler(pool), sources: map[string]string{}, employers: map[string]string{}}
	var household, foreignHH, user string
	if household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
		return fail(err)
	}
	if foreignHH, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign"); err != nil {
		return fail(err)
	}
	if user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-%s@example.test", trial.Prefix, stamp)); err != nil {
		return fail(err)
	}
	a.household = household
	a.owner = auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true, HouseholdRole: "OWNER"}
	a.member = auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true, HouseholdRole: "MEMBER"}
	a.employers["own0"] = "PT Satu " + stamp
	a.employers["own1"] = "PT Dua " + stamp
	src := func(hh, employer string, primary, active bool) (string, error) {
		return q(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary,active) VALUES($1,$2,$3,lower($3),$4,$5) RETURNING id`, hh, user, employer, primary, active)
	}
	if a.sources["own0"], err = src(household, a.employers["own0"], true, true); err != nil {
		return fail(err)
	}
	if a.sources["own1"], err = src(household, a.employers["own1"], false, true); err != nil {
		return fail(err)
	}
	if a.sources["inactive"], err = src(household, "PT Lama "+stamp, false, false); err != nil {
		return fail(err)
	}
	if a.sources["foreign"], err = src(foreignHH, "PT Asing "+stamp, true, true); err != nil {
		return fail(err)
	}
	if a.paySource, err = q(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'SYSTEM',$2,now(),'\x01','PROCESSED') RETURNING id`, household, trial.Prefix+"-pay-src"); err != nil {
		return fail(err)
	}
	return a, nil
}

func smSnapshot(a *smApp) (smSnap, error) {
	bg := context.Background()
	rows, err := a.pool.Query(bg, `SELECT id,is_primary,active FROM salary_source WHERE household_id=$1 ORDER BY id`, a.household)
	if err != nil {
		return smSnap{}, err
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var id string
		var primary, active bool
		if err := rows.Scan(&id, &primary, &active); err != nil {
			return smSnap{}, err
		}
		fmt.Fprintf(&sb, "%s:%v:%v;", id, primary, active)
	}
	var audits int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='SELECT_PRIMARY_SALARY_SOURCE'`, a.household).Scan(&audits); err != nil {
		return smSnap{}, err
	}
	return smSnap{sources: sb.String(), audits: audits}, nil
}

func smDo(a *smApp, act smAction) smReply {
	if act.Op == "mark" {
		return smMark(a, a.employers[act.Source])
	}
	if act.Op == "list" {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/salary/sources", nil)
		r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.owner))
		rec := httptest.NewRecorder()
		a.h.Sources(rec, r)
		return smReply{Op: act.Op, Status: rec.Code, Leak: strings.Contains(rec.Body.String(), "Asing")}
	}
	id := a.sources[act.Source]
	if act.Source == "malformed" {
		id = "not-a-uuid"
	}
	body, _ := json.Marshal(map[string]any{"sourceId": id})
	p := a.owner
	if act.Role == "member" {
		p = a.member
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/salary/sources", strings.NewReader(string(body)))
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), p))
	rec := httptest.NewRecorder()
	a.h.Sources(rec, r)
	return smReply{Op: act.Op, Source: act.Source, Role: act.Role, Status: rec.Code}
}

func smMark(a *smApp, employer string) smReply {
	bg := context.Background()
	var txnID string
	if err := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'INCOME','CONFIRMED',1000000,'IDR',now(),now()) RETURNING id`, a.household).Scan(&txnID); err != nil {
		return smReply{Op: "mark", Source: employer, Status: 500, Err: err.Error()}
	}
	tx, err := a.pool.Begin(bg)
	if err != nil {
		return smReply{Op: "mark", Source: employer, Status: 500, Err: err.Error()}
	}
	defer tx.Rollback(bg)
	if _, err := tx.Exec(bg, `SELECT pg_advisory_xact_lock(hashtext($1::text),0)`, a.household); err != nil {
		return smReply{Op: "mark", Source: employer, Status: 500, Err: err.Error()}
	}
	if _, err := reviewdomain.RecordSalaryEvent(bg, tx, reviewdomain.SalaryCommand{
		HouseholdID: a.household,
		UserID:      a.owner.UserID,
		Employer:    employer,
		Period:      "2025-01",
		PayDate:     time.Date(2025, 1, 31, 0, 0, 0, 0, time.UTC),
		NetPay:      "1000000",
		Transaction: txnID,
		SourceEvent: a.paySource,
		MakePrimary: true,
	}); err != nil {
		return smReply{Op: "mark", Source: employer, Status: 500, Err: err.Error()}
	}
	if err := tx.Commit(bg); err != nil {
		return smReply{Op: "mark", Source: employer, Status: 500, Err: err.Error()}
	}
	return smReply{Op: "mark", Source: employer, Status: 200}
}

func smRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*smApp)
	st := w.State.(*smState)
	acts := make([]smAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	pre, err := smSnapshot(a)
	if err != nil {
		return nil, err
	}
	replies := make([]smReply, len(raws))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = smDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	post, err := smSnapshot(a)
	if err != nil {
		return nil, err
	}
	if err := smJudge(a, st, acts, replies, pre, post); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func smJudge(a *smApp, st *smState, acts []smAction, replies []smReply, pre, post smSnap) error {
	n2xx := 0
	memberSeen, scopedSeen := false, false
	hasMark := false
	for _, r := range replies {
		if r.Op == "mark" {
			hasMark = true
		}
	}
	for i, r := range replies {
		if r.Op == "mark" {
			if r.Status >= 500 {
				return tearhost.Assert("salary-select-payslip-no-deadlock", "select/payslip race produced an error")
			}
			st.SelectOK = true
			continue
		}
		if r.Status >= 500 {
			if hasMark {
				return tearhost.Assert("salary-select-payslip-no-deadlock", "select/payslip race produced an error")
			}
			return tearhost.Assert("salary-no-5xx", "a concurrent round produced a 500")
		}
		if r.Op == "list" {
			if r.Leak {
				return tearhost.Assert("salary-household-scoped", "list leaked a foreign salary source")
			}
			continue
		}
		act := acts[i]
		if act.Role == "member" {
			memberSeen = true
			if r.Status != http.StatusForbidden {
				return tearhost.Assert("salary-owner-only", fmt.Sprintf("member select %s got %d want 403", act.Source, r.Status))
			}
			continue
		}
		switch act.Source {
		case "inactive", "foreign", "malformed":
			scopedSeen = true
			if r.Status != http.StatusBadRequest {
				return tearhost.Assert("salary-household-scoped", fmt.Sprintf("select %s got %d want 400", act.Source, r.Status))
			}
		default:
			if r.Status != http.StatusOK {
				if hasMark {
					return tearhost.Assert("salary-select-payslip-no-deadlock", "select/payslip race produced an error")
				}
				return tearhost.Assert("salary-select-audited-once", fmt.Sprintf("owner select %s got %d want 2xx", act.Source, r.Status))
			}
		}
		if r.Status/100 == 2 {
			n2xx++
			st.SelectOK = true
		}
	}
	if post.audits-pre.audits != n2xx {
		return tearhost.Assert("salary-select-audited-once", fmt.Sprintf("audit delta %d want %d", post.audits-pre.audits, n2xx))
	}
	if n2xx == 0 && !hasMark && pre.sources != post.sources {
		if memberSeen {
			return tearhost.Assert("salary-owner-only", fmt.Sprintf("member select changed sources %s -> %s", pre.sources, post.sources))
		}
		if scopedSeen {
			return tearhost.Assert("salary-household-scoped", fmt.Sprintf("scoped select changed sources %s -> %s", pre.sources, post.sources))
		}
	}
	return nil
}

func smCheck(w *tearhost.World) error {
	a := w.App.(*smApp)
	st := w.State.(*smState)
	if !st.SelectOK {
		return nil
	}
	var primaries int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM salary_source WHERE household_id=$1 AND active AND is_primary`, a.household).Scan(&primaries)
	if primaries != 1 {
		return tearhost.Assert("salary-one-primary", fmt.Sprintf("primaries=%d want 1", primaries))
	}
	return nil
}
