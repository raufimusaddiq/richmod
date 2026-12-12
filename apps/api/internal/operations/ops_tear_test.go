package operations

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
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(opsDef())
}

type opApp struct {
	pool    *pgxpool.Pool
	h       *Handler
	hh      string
	fhh     string
	stamp   string
	owner   auth.Principal
	member  auth.Principal
	noHH    auth.Principal
}

type opAction struct {
	Op      string `json:"op"`
	Kind    string `json:"kind"`
	Who     string `json:"who"`
	Slow    bool   `json:"slow"`
}

type opReply struct {
	Op     string `json:"op"`
	Status int    `json:"status"`
	Kind   string `json:"kind,omitempty"`
}

func opsDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:      tearhost.TestInfo{ID: "operations-model", Description: "owner gate, degraded sections, household-scoped counts, product aggregate rates, interaction weekly windows, stuck source events", MaxSteps: 12, Hosts: []string{"app"}},
		NewState:  func() any { return &struct{}{} },
		Open:      opOpen,
		Close:     func(app any) error { app.(*opApp).pool.Close(); return nil },
		Observe:   func(app any, _ tearhost.Ctx) tearhost.Raw { b, _ := json.Marshal(map[string]any{"hh": app.(*opApp).hh}); return b },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("status", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("status")},
					tearhost.GenField{Name: "who", Gen: tearhost.GElement("owner", "member", "nohh", "none")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("own-jobs", "slow")},
				), 2),
				tearhost.Generated("product", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("product")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("empty", "counts", "knownfact", "validator", "residual", "rhice", "autoconfirm", "ceu", "history-flag")},
				), 3),
				tearhost.Generated("interaction", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("interaction")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("cards", "events", "empty", "owner-only")},
				), 2),
				tearhost.Generated("stuck", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("stuck")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("bare", "with-review", "processed", "foreign-scope")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := opRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: opRound,
	}
}

func opOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "operations-model")
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	bg := context.Background()
	a := &opApp{pool: pool, stamp: stamp}
	a.h = NewHandler(pool)
	a.h.probeTimeout, a.h.statusTimeout = time.Minute, time.Minute
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&a.hh); err != nil {
		return fail(err)
	}
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign").Scan(&a.fhh); err != nil {
		return fail(err)
	}
	a.owner = auth.Principal{UserID: "00000000-0000-4000-8000-000000000001", HasHousehold: true, HouseholdID: a.hh, HouseholdRole: "OWNER"}
	a.member = auth.Principal{UserID: "00000000-0000-4000-8000-000000000002", HasHousehold: true, HouseholdID: a.hh, HouseholdRole: "MEMBER"}
	a.noHH = auth.Principal{UserID: "00000000-0000-4000-8000-000000000003"}
	return a, nil
}

func opRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*opApp)
	acts := make([]opAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]opReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = opDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	for i := range replies {
		if err := opJudge(a, acts[i], replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func opPrin(a *opApp, who string) *auth.Principal {
	switch who {
	case "owner":
		return &a.owner
	case "member":
		return &a.member
	case "nohh":
		return &a.noHH
	}
	return nil
}

func opDo(a *opApp, act opAction) opReply {
	switch act.Op {
	case "status":
		return opStatus(a, act)
	case "product":
		return opProduct(a, act)
	case "interaction":
		return opInteraction(a, act)
	case "stuck":
		return opStuck(a, act)
	}
	return opReply{Op: act.Op, Status: -1}
}

func opStatus(a *opApp, act opAction) opReply {
	ctx := context.Background()
	if act.Kind == "slow" && act.Who == "owner" {
		h := &Handler{pool: slowQueryer{delay: time.Second}, probeSlots: make(chan struct{}, 32)}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/operations/status", nil)
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.owner))
		rec := httptest.NewRecorder()
		start := time.Now()
		h.Status(rec, req)
		elapsed := time.Since(start)
		var body struct {
			Status           string   `json:"status"`
			DegradedSections []string `json:"degradedSections"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		secs := strings.Join(body.DegradedSections, ",")
		kind := fmt.Sprintf("%s|%s|%v", body.Status, secs, elapsed > statusBudget+50*time.Millisecond)
		return opReply{Op: act.Op, Status: rec.Code, Kind: kind}
	}
	if act.Kind == "own-jobs" {
		var preOwn int
		_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE household_id=$1 AND status='PENDING'`, a.hh).Scan(&preOwn)
		_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,household_id,status,payload_json,run_after,updated_at) VALUES ('GENERATE_INSIGHT',$1,'PENDING','{}',now()+interval '1 day',now())`, a.hh)
		_, _ = a.pool.Exec(ctx, `INSERT INTO job(type,household_id,status,payload_json,run_after,updated_at) VALUES ('GENERATE_INSIGHT',$1,'PENDING','{}',now()+interval '1 day',now())`, a.fhh)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/operations/status", nil)
		if p := opPrin(a, act.Who); p != nil {
			req = req.WithContext(auth.ContextWithPrincipal(req.Context(), *p))
		}
		rec := httptest.NewRecorder()
		a.h.Status(rec, req)
		if rec.Code != 200 {
			return opReply{Op: act.Op, Status: rec.Code}
		}
		var body struct {
			Jobs struct {
				Pending int `json:"pending"`
			} `json:"jobs"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return opReply{Op: act.Op, Status: rec.Code, Kind: fmt.Sprintf("delta=%d", body.Jobs.Pending-preOwn)}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/operations/status", nil)
	if p := opPrin(a, act.Who); p != nil {
		req = req.WithContext(auth.ContextWithPrincipal(req.Context(), *p))
	}
	rec := httptest.NewRecorder()
	a.h.Status(rec, req)
	return opReply{Op: act.Op, Status: rec.Code}
}

func opProduct(a *opApp, act opAction) opReply {
	ctx := context.Background()
	agg, err := a.h.loadProductAggregate(ctx, a.hh)
	if err != nil {
		return opReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	delta := func(post productAggregate, f func(productAggregate) int) int { return f(post) - f(agg) }
	switch act.Kind {
	case "empty":
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("src=%d canon=%d rhice=%f", agg.SourceEvents, agg.CanonicalEvents, agg.RHICE)}
	case "counts":
		var srcID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("pc-%s-%d", a.stamp, time.Now().UnixNano())).Scan(&srcID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, a.hh, srcID)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dSrc=%d dRev=%d", delta(agg2, func(x productAggregate) int { return x.SourceEvents }), delta(agg2, func(x productAggregate) int { return x.ReviewedEvents }))}
	case "knownfact":
		var srcID string
		n := time.Now().UnixNano()
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("kf-%d", n)).Scan(&srcID)
		for _, dec := range []string{
			`{"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"],"knownFacts":{"category":"food"},"missingFacts":["category"]}`,
			`{"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"],"knownFacts":{"amount":"100"},"missingFacts":["category"]}`,
		} {
			_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now(),$3::jsonb)`, a.hh, srcID, dec)
		}
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dWith=%d dReask=%d", delta(agg2, func(x productAggregate) int { return x.ReviewsWithDecision }), delta(agg2, func(x productAggregate) int { return x.KnownFactReasks }))}
	case "validator":
		var srcID string
		n := time.Now().UnixNano()
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("val-%d", n)).Scan(&srcID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN',$3::jsonb)`, a.hh, srcID, `{"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"],"decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"affectedFacts":["category"],"validationConsequence":"BOUNDED_RESIDUAL","decisionProvenance":{"accepted_dimensions_at_validation":["category"]}}`)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dElig=%d dInduced=%d dUnknown=%d", delta(agg2, func(x productAggregate) int { return x.ValidatorEligibleReviews }), delta(agg2, func(x productAggregate) int { return x.ValidatorInducedReviews }), delta(agg2, func(x productAggregate) int { return x.ValidatorUnknownReviews }))}
	case "residual":
		var srcID string
		n := time.Now().UnixNano()
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("res-%d", n)).Scan(&srcID)
		var itemID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN',$3::jsonb) RETURNING id`, a.hh, srcID, `{"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"],"decisionClass":"EVIDENCE_GAP","whyNotAutoConfirm":"x","knownFacts":{"category":"food"},"missingFacts":["category"]}`).Scan(&itemID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,review_item_id,changed_fields) VALUES($1,'REVIEW_TURN','CONFIRM_REVIEW',$2,ARRAY['amount'])`, a.hh, itemID)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dElig=%d dViol=%d dUnknown=%d", delta(agg2, func(x productAggregate) int { return x.ResidualEligibleReviews }), delta(agg2, func(x productAggregate) int { return x.ResidualViolations }), delta(agg2, func(x productAggregate) int { return x.ResidualUnknownReviews }))}
	case "rhice":
		var txID, srcID string
		n := time.Now().UnixNano()
		_ = a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',54000,'IDR',now(),'rhice',now()) RETURNING id`, a.hh).Scan(&txID)
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("rh-%d", n)).Scan(&srcID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TEST')`, txID, srcID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolution_action,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED','COMPLETE_BANK_FACTS',now(),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, a.hh, srcID)
		var itemID string
		_ = a.pool.QueryRow(ctx, `SELECT id FROM review_item WHERE household_id=$1 AND source_event_id=$2 ORDER BY created_at DESC LIMIT 1`, a.hh, srcID).Scan(&itemID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,review_item_id,changed_fields,bounded_choices,transaction_id) VALUES($1,'REVIEW_TURN','COMPLETE_BANK_FACTS',$2,ARRAY['amount','category'],0,$3)`, a.hh, itemID, txID)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dCanon=%d dInputs=%d dTyped=%d", delta(agg2, func(x productAggregate) int { return x.CanonicalEvents }), delta(agg2, func(x productAggregate) int { return x.ExplicitInputs }), delta(agg2, func(x productAggregate) int { return x.TypedFields }))}
	case "autoconfirm":
		var txID string
		_ = a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,confirmed_at,auto_confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',1000,'IDR',now(),'ac',now(),now()) RETURNING id`, a.hh).Scan(&txID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,transaction_id,changed_fields,source_type) VALUES($1,'AUTO_CONFIRM_CORRECTION','CORRECT',$2,ARRAY['amount'],'BANK_EMAIL')`, a.hh, txID)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dEvents=%d dCorr=%d dAmt=%d", delta(agg2, func(x productAggregate) int { return x.AutoConfirmEvents }), delta(agg2, func(x productAggregate) int { return x.AutoConfirmCorrections }), agg2.AutoConfirmCorrectionFields["amount"]-agg.AutoConfirmCorrectionFields["amount"])}
	case "ceu":
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action) VALUES($1,'CEU_BINDING','EXPENSE'),($1,'CEU_BINDING','EXPENSE'),($2,'CEU_BINDING','EXPENSE')`, a.hh, a.fhh)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("dCEU=%d nil=%v", agg2.CEUBinding["EXPENSE"]-agg.CEUBinding["EXPENSE"], agg2.CEUBinding == nil)}
	case "history-flag":
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,screen) VALUES($1,'UI_EVENT','SCREEN_VIEW','home')`, a.hh)
		agg2, _ := a.h.loadProductAggregate(ctx, a.hh)
		has := false
		for _, c := range agg2.Coverage {
			if c == "pre_migration_telemetry_history" {
				has = true
			}
		}
		return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("flag=%v", has)}
	}
	return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("src=%d", agg.SourceEvents)}
}

func opInteraction(a *opApp, act opAction) opReply {
	ctx := context.Background()
	if act.Kind == "owner-only" {
		for _, who := range []string{"member", "nohh", "none"} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/operations/interaction-weekly", nil)
			if p := opPrin(a, who); p != nil {
				req = req.WithContext(auth.ContextWithPrincipal(req.Context(), *p))
			}
			rec := httptest.NewRecorder()
			a.h.InteractionWeekly(rec, req)
			if rec.Code != 401 && rec.Code != 403 {
				return opReply{Op: act.Op, Status: rec.Code, Kind: who}
			}
		}
		return opReply{Op: act.Op, Status: 403, Kind: "owner-only"}
	}
	preW, _ := a.h.loadInteractionWeekly(ctx, a.hh, time.Now())
	if act.Kind == "cards" {
		var srcID, itemID, reqID string
		n := time.Now().UnixNano()
		_ = a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),decode(md5($2),'hex'),'NEEDS_REVIEW') RETURNING id`, a.hh, fmt.Sprintf("iw-%d", n)).Scan(&srcID)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now(),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.hh, srcID).Scan(&itemID)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_request(review_item_id,household_id,review_type,status,resolved_at) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now()) RETURNING id`, itemID, a.hh).Scan(&reqID)
		now := time.Now()
		var recipID string
		chat := int64(700000000 + now.UnixNano()%90000000)
		_ = a.pool.QueryRow(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id) VALUES($1,$2) RETURNING id`, reqID, chat).Scan(&recipID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id,created_at) VALUES($1,$2,$3,$4,$5,$6)`, a.hh, reqID, recipID, chat, chat+1, now)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,review_item_id) VALUES($1,'INTERACTION','ANSWERED',$2)`, a.hh, itemID)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,source_type) VALUES($1,'INTERACTION','ANSWERED','REPLY')`, a.hh)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action) VALUES($1,'INTERACTION','UNMATCHED')`, a.hh)
		_, _ = a.pool.Exec(ctx, `INSERT INTO product_telemetry_event(household_id,event_type,action,decision_source) VALUES($1,'INTERACTION','REPLY_REPAIRED','BROKEN_TEXT')`, a.hh)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/operations/interaction-weekly", nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), a.owner))
	rec := httptest.NewRecorder()
	a.h.InteractionWeekly(rec, req)
	if rec.Code != 200 {
		return opReply{Op: act.Op, Status: rec.Code, Kind: rec.Body.String()}
	}
	var body struct {
		Current struct {
			CardsSent      int            `json:"cardsSent"`
			FinishedTelegram int          `json:"finishedTelegram"`
			Answers        int            `json:"answers"`
			UnusableAnswers int           `json:"unusableAnswers"`
			AnswerSources  map[string]int `json:"answerSources"`
		} `json:"current"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	kind := fmt.Sprintf("dSent=%d dFin=%d dAns=%d dUnusable=%d keys=%d cur=%d", body.Current.CardsSent-preW.Current.CardsSent, body.Current.FinishedTelegram-preW.Current.FinishedTelegram, body.Current.Answers-preW.Current.Answers, body.Current.UnusableAnswers-preW.Current.UnusableAnswers, len(body.Current.AnswerSources), body.Current.CardsSent)
	return opReply{Op: act.Op, Status: 200, Kind: kind}
}

func opStuck(a *opApp, act opAction) opReply {
	ctx := context.Background()
	var srcID string
	n := time.Now().UnixNano()
	status := "NEEDS_REVIEW"
	if act.Kind == "processed" {
		status = "PROCESSED"
	}
	hh := a.hh
	if act.Kind == "foreign-scope" {
		hh = a.fhh
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'BANK_EMAIL',$2,now(),decode(md5($2),'hex'),$3) RETURNING id`, hh, fmt.Sprintf("stuck-%d", n), status).Scan(&srcID); err != nil {
		return opReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	if act.Kind == "with-review" {
		_, _ = a.pool.Exec(ctx, `INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb)`, hh, srcID)
	}
	scope := a.hh
	if act.Kind == "foreign-scope" {
		scope = a.hh
	}
	events, err := StuckSourceEvents(ctx, a.pool, scope)
	if err != nil {
		return opReply{Op: act.Op, Status: 500, Kind: err.Error()}
	}
	found := false
	for _, e := range events {
		if e.SourceEventID == srcID {
			found = true
		}
	}
	return opReply{Op: act.Op, Status: 200, Kind: fmt.Sprintf("found=%v", found)}
}

func opJudge(a *opApp, act opAction, r opReply) error {
	switch act.Op {
	case "status":
		switch act.Who {
		case "nohh", "none":
			if r.Status != 401 {
				return tearhost.Assert("ops-status-auth", fmt.Sprintf("who=%s status=%d", act.Who, r.Status))
			}
		case "member":
			if r.Status != 403 {
				return tearhost.Assert("ops-status-owner", fmt.Sprintf("status=%d", r.Status))
			}
		case "owner":
			if act.Kind == "slow" {
				if r.Status != 200 || !strings.HasPrefix(r.Kind, "degraded|jobs,lanes,product|false") {
					return tearhost.Assert("ops-status-degraded-budget", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
				}
				return nil
			}
			if act.Kind == "own-jobs" {
				if r.Status != 200 || r.Kind != "delta=1" {
					return tearhost.Assert("ops-status-household-scope", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
				}
				return nil
			}
			if r.Status != 200 {
				return tearhost.Assert("ops-status-owner-200", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
			}
		}
	case "product":
		if r.Status != 200 {
			return tearhost.Assert("ops-product-aggregate", fmt.Sprintf("kind=%s status=%d %s", act.Kind, r.Status, r.Kind))
		}
		switch act.Kind {
		case "counts":
			if r.Kind != "dSrc=1 dRev=1" {
				return tearhost.Assert("ops-product-counts-delta", r.Kind)
			}
		case "knownfact":
			if r.Kind != "dWith=2 dReask=1" {
				return tearhost.Assert("ops-knownfact-reask", r.Kind)
			}
		case "validator":
			if r.Kind != "dElig=1 dInduced=1 dUnknown=0" {
				return tearhost.Assert("ops-validator-delta", r.Kind)
			}
		case "residual":
			if r.Kind != "dElig=1 dViol=1 dUnknown=0" {
				return tearhost.Assert("ops-residual-delta", r.Kind)
			}
		case "rhice":
			if r.Kind != "dCanon=1 dInputs=2 dTyped=2" {
				return tearhost.Assert("ops-rhice-delta", r.Kind)
			}
		case "autoconfirm":
			if r.Kind != "dEvents=1 dCorr=1 dAmt=1" {
				return tearhost.Assert("ops-autoconfirm-delta", r.Kind)
			}
		case "ceu":
			if r.Kind != "dCEU=2 nil=false" {
				return tearhost.Assert("ops-ceu-delta", r.Kind)
			}
		case "history-flag":
			if !strings.Contains(r.Kind, "flag=true") {
				return tearhost.Assert("ops-history-flag", r.Kind)
			}
		}
	case "interaction":
		if act.Kind == "owner-only" {
			if r.Status != 403 {
				return tearhost.Assert("ops-interaction-owner", fmt.Sprintf("status=%d", r.Status))
			}
			return nil
		}
		if r.Status != 200 {
			return tearhost.Assert("ops-interaction", fmt.Sprintf("status=%d %s", r.Status, r.Kind))
		}
		if act.Kind == "cards" && !strings.HasPrefix(r.Kind, "dSent=1 dFin=1 dAns=2 dUnusable=1 keys=7") {
			return tearhost.Assert("ops-interaction-delta", r.Kind)
		}
	case "stuck":
		if r.Status != 200 {
			return tearhost.Assert("ops-stuck", r.Kind)
		}
		if act.Kind == "bare" && !strings.Contains(r.Kind, "found=true") {
			return tearhost.Assert("ops-stuck-bare", r.Kind)
		}
		if act.Kind == "with-review" && strings.Contains(r.Kind, "found=true") {
			return tearhost.Assert("ops-stuck-with-review", r.Kind)
		}
		if act.Kind == "processed" && strings.Contains(r.Kind, "found=true") {
			return tearhost.Assert("ops-stuck-processed", r.Kind)
		}
		if act.Kind == "foreign-scope" && strings.Contains(r.Kind, "found=true") {
			return tearhost.Assert("ops-stuck-scope", r.Kind)
		}
	}
	return nil
}


type slowQueryer struct{ delay time.Duration }

func (s slowQueryer) QueryRow(ctx context.Context, sql string, args ...any) rowScanner {
	return slowRow{ctx: ctx, delay: s.delay}
}
func (s slowQueryer) Query(ctx context.Context, sql string, args ...any) (rowsScanner, error) {
	return &slowRows{ctx: ctx, delay: s.delay}, nil
}

type slowRow struct {
	ctx   context.Context
	delay time.Duration
}

func (r slowRow) Scan(dest ...any) error {
	select {
	case <-r.ctx.Done():
		return r.ctx.Err()
	case <-time.After(r.delay):
		return nil
	}
}

type slowRows struct {
	ctx   context.Context
	delay time.Duration
	done  bool
}

func (r *slowRows) Next() bool {
	if r.done {
		return false
	}
	select {
	case <-r.ctx.Done():
		r.done = true
		return false
	case <-time.After(r.delay):
		r.done = true
		return false
	}
}
func (r *slowRows) Scan(dest ...any) error { return nil }
func (r *slowRows) Err() error             { return r.ctx.Err() }
func (r *slowRows) Close()                 {}
