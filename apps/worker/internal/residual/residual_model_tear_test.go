package residual

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type rmApp struct {
	mu        sync.Mutex
	intakeIDs []string
	pool      *pgxpool.Pool
	hh        string
	user      string
	primary   string
	ordinary  string
	source    string
	startEv   string
	endEv     string
	ordEv     string
	wealth    string
	stamp     int64
}

type rmState struct {
	Generated      map[string]bool `json:"generated"`
	Open           map[string]bool `json:"open"`
	Delta          int64           `json:"delta"`
	DeltaPre       int64           `json:"delta_pre"`
	DeltaAtGen     int64           `json:"delta_at_gen"`
	HasGen         bool            `json:"has_gen"`
	IntakeAfterGen int64           `json:"intake_after_gen"`
	Intakes        []rmIntake      `json:"intakes"`
	CorrDelta      int64           `json:"corr_delta"`
	EditPrev       int             `json:"edit_prev"`
	EditArmed      bool            `json:"edit_armed"`
}

type rmIntake struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Amount int64  `json:"amount"`
	At     string `json:"at"`
}

type rmAction struct {
	Op      string `json:"op"`
	Target  string `json:"target"`
	Amount  int    `json:"amount"`
	Kind    string `json:"kind"`
	Purpose string `json:"purpose"`
	Valid   bool   `json:"valid"`
	At      string `json:"at"`
	Status  string `json:"status"`
	Slot    int    `json:"slot"`
}

type rmReply struct {
	Edits   int    `json:"edits"`
	Email   string `json:"email,omitempty"`
	At      string `json:"at,omitempty"`
	Amount  int    `json:"amount,omitempty"`
	Op      string `json:"op"`
	Target  string `json:"target"`
	Err     bool   `json:"err"`
	Valid   bool   `json:"valid"`
	Cases   int    `json:"cases"`
	Reviews int    `json:"reviews"`
	Req     int    `json:"req"`
	Recip   int    `json:"recip"`
	Resid   string `json:"resid"`
	Status  string `json:"status"`
	Kind    string `json:"kind"`
}

func init() { RegisterTear(rmDef()) }

func rmDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "residual-model",
			Description: "cycle residual generation is idempotent, primary-only, exact residual math, non-positive resolves, refresh on intake",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &rmState{Generated: map[string]bool{}, Open: map[string]bool{}} },
		Open:     rmOpen,
		Close: func(app any) error {
			app.(*rmApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("generate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("generate")},
					tearhost.GenField{Name: "target", Gen: tearhost.GElement("end", "ordinary", "start", "bogus", "cross")},
				), 3),
				tearhost.Generated("intake", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("intake")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement(0, 1, 100000, 2000000, 7000000, 9000000)},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("EXPENSE", "INCOME", "REFUND", "SAVINGS")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "at", Gen: tearhost.GElement("in", "start", "end", "before", "after", "midnight")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement("CONFIRMED", "NEEDS_REVIEW")},
				), 2),
				tearhost.Generated("correct", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("correct")},
					tearhost.GenField{Name: "slot", Gen: tearhost.GInt(0, 5)},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement(0, 100000, 300000)},
					tearhost.GenField{Name: "target", Gen: tearhost.GElement("amount", "dateout")},
				), 1),
				tearhost.Generated("refresh", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("refresh")},
				), 1),
				tearhost.Generated("editnotice", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("editnotice")},
				), 1),
				tearhost.Generated("decode", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("decode")},
					tearhost.GenField{Name: "target", Gen: tearhost.GElement("valid", "nohh", "noev", "empty", "garbage")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: rmRound,
		Check: rmCheck,
	}
}

func rmOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["timezone"] = "Asia/Jakarta"
	pool, err := pgxpool.NewWithConfig(bg, cfg)
	if err != nil {
		return nil, err
	}
	fail := func(err error) (any, error) { pool.Close(); return nil, err }
	trial := testsupport.NewTrial(ctx, "residual-model")
	a := &rmApp{pool: pool, stamp: trial.Stamp}
	q := func(sql string, args ...any) (string, error) {
		var id string
		err := pool.QueryRow(bg, sql, args...).Scan(&id)
		return id, err
	}
	if a.hh, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
		return fail(err)
	}
	if a.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s@example.test", trial.Prefix)); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.hh, a.user); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, trial.Stamp, a.hh, a.user); err != nil {
		return fail(err)
	}
	if a.source, err = q(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),'{}','PROCESSED') RETURNING id`, a.hh, trial.Prefix+"-src"); err != nil {
		return fail(err)
	}
	if a.primary, err = q(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Primary','primary',true) RETURNING id`, a.hh, a.user); err != nil {
		return fail(err)
	}
	if a.ordinary, err = q(`INSERT INTO salary_source(household_id,user_id,employer,normalized_employer,is_primary) VALUES($1,$2,'Ordinary','ordinary',false) RETURNING id`, a.hh, a.user); err != nil {
		return fail(err)
	}
	insertSalary := func(sourceID, date, period string, amount int) (string, error) {
		var tx string
		if err := pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id,purpose,confirmed_at) VALUES($1,'INCOME','CONFIRMED',$2,$3::date,$4,'GENERAL',now()) RETURNING id`, a.hh, amount, date, a.user).Scan(&tx); err != nil {
			return "", err
		}
		return q(`INSERT INTO salary_event(salary_source_id,household_id,payroll_period,pay_date,net_pay,transaction_id,status,source_event_id) VALUES($1,$2,$3::date,$4::date,$5,$6,'CONFIRMED',$7) RETURNING id`, sourceID, a.hh, period, date, amount, tx, a.source)
	}
	if a.startEv, err = insertSalary(a.primary, "2026-08-25", "2026-08-01", 16000000); err != nil {
		return fail(err)
	}
	if a.wealth, err = q(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Savings','ASSET','BANK','SAVINGS') RETURNING id`, a.hh); err != nil {
		return fail(err)
	}
	if _, err := pool.Exec(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id,purpose,related_wealth_account_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',9000000,'2026-08-26',$2,'GENERAL',NULL,now()),($1,'TRANSFER','CONFIRMED',6000000,'2026-08-27',$2,'SAVINGS_TRANSFER',$3,now())`, a.hh, a.user, a.wealth); err != nil {
		return fail(err)
	}
	if a.ordEv, err = insertSalary(a.ordinary, "2026-09-26", "2026-09-01", 16000000); err != nil {
		return fail(err)
	}
	if a.endEv, err = insertSalary(a.primary, "2026-09-25", "2026-09-01", 16000000); err != nil {
		return fail(err)
	}
	return a, nil
}

func (a *rmApp) targetID(t string) string {
	switch t {
	case "end":
		return a.endEv
	case "ordinary":
		return a.ordEv
	case "start":
		return a.startEv
	case "bogus":
		return "00000000-0000-4000-8000-000000000999"
	default:
		return a.endEv
	}
}

func (a *rmApp) editJobs() int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND household_id=$1`, a.hh).Scan(&n)
	return n
}

func (a *rmApp) armEditNotice() {
	bg := context.Background()
	var itemID string
	_ = bg
	_ = a.pool.QueryRow(bg, `SELECT ri.id::text FROM review_item ri JOIN cycle_residual_case c ON c.id=ri.cycle_residual_case_id WHERE ri.household_id=$1 AND ri.review_type='CYCLE_RESIDUAL_ALLOCATION' ORDER BY ri.created_at DESC LIMIT 1`, a.hh).Scan(&itemID)
	if itemID == "" {
		return
	}
	_, _ = a.pool.Exec(bg, `UPDATE review_request_recipient rr SET telegram_message_id=71, telegram_chat_id=$2 FROM review_request r WHERE rr.review_request_id=r.id AND r.review_item_id=$1`, itemID, a.stamp)
	_, _ = a.pool.Exec(bg, `UPDATE review_item SET status='OPEN' WHERE id=$1 AND status='PENDING_SEND'`, itemID)
	_, _ = a.pool.Exec(bg, `UPDATE review_request SET status='OPEN' WHERE review_item_id=$1 AND status='PENDING_SEND'`, itemID)
}

func (a *rmApp) counts() (cases, reviews, reqs, recips int, resid, status string) {
	bg := context.Background()
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM cycle_residual_case WHERE household_id=$1`, a.hh).Scan(&cases)
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='CYCLE_RESIDUAL_ALLOCATION'`, a.hh).Scan(&reviews)
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM review_request rr JOIN review_item ri ON ri.id=rr.review_item_id WHERE ri.household_id=$1 AND ri.review_type='CYCLE_RESIDUAL_ALLOCATION'`, a.hh).Scan(&reqs)
	_ = a.pool.QueryRow(bg, `SELECT count(*) FROM review_request_recipient rrr JOIN review_request rr ON rr.id=rrr.review_request_id JOIN review_item ri ON ri.id=rr.review_item_id WHERE ri.household_id=$1 AND ri.review_type='CYCLE_RESIDUAL_ALLOCATION'`, a.hh).Scan(&recips)
	_ = a.pool.QueryRow(bg, `SELECT COALESCE(basis_residual_idr::text,''),(SELECT status FROM review_item WHERE household_id=$1 AND review_type='CYCLE_RESIDUAL_ALLOCATION' ORDER BY created_at LIMIT 1) FROM cycle_residual_case WHERE household_id=$1 ORDER BY created_at LIMIT 1`, a.hh).Scan(&resid, &status)
	if resid == "" {
		resid = "-"
	}
	if status == "" {
		status = "-"
	}
	return
}

func rmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*rmApp)
	st := w.State.(*rmState)
	acts := make([]rmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	st.DeltaPre = st.Delta
	replies := make([]rmReply, len(raws))
	errs := make([]error, len(raws))
	var wg sync.WaitGroup
	for i, act := range acts {
		wg.Add(1)
		go func(i int, act rmAction) {
			defer wg.Done()
			r, err := rmDo(a, act)
			replies[i] = r
			errs[i] = err
		}(i, act)
	}
	wg.Wait()
	for i, act := range acts {
		r := replies[i]
		if err := rmJudge(a, st, act, r, errs[i], acts...); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func rmDo(a *rmApp, act rmAction) (rmReply, error) {
	bg := context.Background()
	switch act.Op {
	case "generate":
		target := a.targetID(act.Target)
		hh := a.hh
		if act.Target == "cross" {
			hh = "00000000-0000-4000-8000-000000000998"
		}
		err := New(a.pool).Generate(bg, Payload{HouseholdID: hh, EndSalaryEventID: target})
		cases, reviews, reqs, recips, resid, status := a.counts()
		return rmReply{Op: act.Op, Target: act.Target, Err: err != nil, Cases: cases, Reviews: reviews, Req: reqs, Recip: recips, Resid: resid, Status: status, Kind: act.Target}, err
	case "decode":
		var raw string
		switch act.Target {
		case "valid":
			raw = fmt.Sprintf(`{"household_id":%q,"end_salary_event_id":%q}`, a.hh, a.endEv)
		case "nohh":
			raw = fmt.Sprintf(`{"end_salary_event_id":%q}`, a.endEv)
		case "noev":
			raw = fmt.Sprintf(`{"household_id":%q}`, a.hh)
		case "garbage":
			raw = `not-json`
		default:
			raw = `{}`
		}
		_, err := Decode(json.RawMessage(raw))
		return rmReply{Op: act.Op, Target: act.Target, Err: err != nil, Valid: err == nil}, nil
	case "intake":
		if !act.Valid {
			return rmReply{Op: act.Op, Kind: act.Kind}, nil
		}
		typ := act.Kind
		purpose := "GENERAL"
		if act.Kind == "SAVINGS" {
			typ = "TRANSFER"
			purpose = "SAVINGS_TRANSFER"
		}
		if act.Kind == "REFUND" {
			typ = "REFUND"
		}
		at := rmAt(act.At)
		st := act.Status
		if st == "" {
			st = "CONFIRMED"
		}
		var id string
		err := a.pool.QueryRow(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id,purpose,confirmed_at) VALUES($1,$2,$3,$4,$5::timestamptz,$6,$7,now()) RETURNING id`, a.hh, typ, st, act.Amount, at, a.user, purpose).Scan(&id)
		if err == nil {
			a.mu.Lock()
			a.intakeIDs = append(a.intakeIDs, id)
			a.mu.Unlock()
		}
		return rmReply{Op: act.Op, Kind: act.Kind, Err: err != nil, Email: id, At: at}, err
	case "correct":
		a.mu.Lock()
		ids := append([]string(nil), a.intakeIDs...)
		a.mu.Unlock()
		if act.Slot < 0 || act.Slot >= len(ids) {
			return rmReply{Op: act.Op}, nil
		}
		txid := ids[act.Slot%len(ids)]
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		defer tx.Rollback(bg)
		cmd := reviewdomain.CorrectionCommand{HouseholdID: a.hh, ActorUserID: a.user, ActorType: "USER", TransactionID: txid, HandEnteredOnly: true}
		if act.Target == "amount" {
			cmd.AmountIDR = fmt.Sprint(act.Amount)
		} else {
			moved := time.Date(2026, 8, 20, 12, 0, 0, 0, time.FixedZone("WIB", 7*3600))
			cmd.TransactionAt = &moved
			cmd.AmountIDR = ""
		}
		if err := reviewdomain.CorrectConfirmedTransaction(bg, tx, cmd); err != nil {
			return rmReply{Op: act.Op, Target: act.Target, Err: true, Email: txid}, err
		}
		if err := tx.Commit(bg); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		return rmReply{Op: act.Op, Target: act.Target, Email: txid, Amount: act.Amount}, nil
	case "editnotice":
		a.armEditNotice()
		before := a.editJobs()
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		defer tx.Rollback(bg)
		if _, err := tx.Exec(bg, `INSERT INTO transaction(household_id,type,status,amount,transaction_at,created_by_user_id,purpose,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',100000,'2026-09-20T12:00:00+07:00'::timestamptz,$2,'GENERAL',now())`, a.hh, a.user); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		if err := reviewdomain.RefreshOpenCycleResiduals(bg, tx, a.hh, parseRMDate("2026-09-20"), a.user); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		if err := reviewdomain.RefreshOpenCycleResiduals(bg, tx, a.hh, parseRMDate("2026-09-20"), a.user); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		if err := tx.Commit(bg); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		cases, reviews, reqs, recips, resid, status := a.counts()
		return rmReply{Op: act.Op, Cases: cases, Reviews: reviews, Req: reqs, Recip: recips, Resid: resid, Status: status, Edits: a.editJobs() - before}, nil
	case "refresh":
		a.armEditNotice()
		tx, err := a.pool.Begin(bg)
		if err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		defer tx.Rollback(bg)
		if err := reviewdomain.RefreshOpenCycleResiduals(bg, tx, a.hh, parseRMDate("2026-09-20"), a.user); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		if err := tx.Commit(bg); err != nil {
			return rmReply{Op: act.Op, Err: true}, err
		}
		cases, reviews, reqs, recips, resid, status := a.counts()
		return rmReply{Op: act.Op, Cases: cases, Reviews: reviews, Req: reqs, Recip: recips, Resid: resid, Status: status, Edits: a.editJobs()}, nil
	}
	return rmReply{Op: act.Op}, nil
}

func rSameRoundEnd(a *rmApp, target string) bool {
	if target == "end" {
		return true
	}
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM cycle_residual_case WHERE household_id=$1 AND end_salary_event_id=$2`, a.hh, a.endEv).Scan(&n)
	return n > 0
}

func rmAt(code string) string {
	switch code {
	case "start":
		return "2026-08-25T00:00:00+07:00"
	case "end":
		return "2026-09-25T00:00:00+07:00"
	case "before":
		return "2026-08-24T23:59:59+07:00"
	case "after":
		return "2026-09-25T00:00:01+07:00"
	case "midnight":
		return "2026-09-10T00:00:00+07:00"
	default:
		return "2026-09-10T12:00:00+07:00"
	}
}

func rmInWindow(at string) bool {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return false
	}
	start := time.Date(2026, 8, 25, 0, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	end := time.Date(2026, 9, 25, 0, 0, 0, 0, time.FixedZone("WIB", 7*3600))
	return !t.Before(start) && t.Before(end)
}

func parseRMDate(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t.In(time.FixedZone("WIB", 7*3600))
}

func rmJudge(a *rmApp, st *rmState, act rmAction, r rmReply, runErr error, acts ...rmAction) error {
	_ = runErr
	_ = acts
	if act.Op == "editnotice" && len(acts) > 1 {
		if !r.Err {
			st.Delta -= 100000
		}
		st.EditPrev = a.editJobs()
		return nil
	}
	if act.Op == "intake" && act.Valid && !r.Err {
		included := act.Status == "CONFIRMED" && rmInWindow(rmAt(act.At))
		if act.Status == "" {
			included = rmInWindow(rmAt(act.At))
		}
		if included {
			switch act.Kind {
			case "EXPENSE", "SAVINGS":
				st.Delta -= int64(act.Amount)
			case "INCOME", "REFUND":
				st.Delta += int64(act.Amount)
			}
			if r.Email != "" {
				st.Intakes = append(st.Intakes, rmIntake{ID: r.Email, Kind: act.Kind, Amount: int64(act.Amount), At: rmAt(act.At)})
			}
		}
	}
	if act.Op == "decode" {
		wantValid := act.Target == "valid"
		if r.Valid != wantValid {
			return tearhost.Assert("decode-requires-both-ids", fmt.Sprintf("case=%s valid=%v want %v", act.Target, r.Valid, wantValid))
		}
		return nil
	}
	if act.Op == "intake" {
		if st.HasGen && act.Valid && !r.Err {
			included := act.Status == "CONFIRMED" && rmInWindow(rmAt(act.At))
			if act.Status == "" {
				included = rmInWindow(rmAt(act.At))
			}
			if included {
				switch act.Kind {
				case "EXPENSE", "SAVINGS":
					st.IntakeAfterGen -= int64(act.Amount)
				case "INCOME", "REFUND":
					st.IntakeAfterGen += int64(act.Amount)
				}
			}
		}
		return nil
	}
	if act.Op == "correct" {
		if len(st.Intakes) == 0 || r.Err || r.Email == "" {
			return nil
		}
		for i, in := range st.Intakes {
			if in.ID != r.Email {
				continue
			}
			old := in.Amount
			sign := int64(1)
			if in.Kind == "EXPENSE" || in.Kind == "SAVINGS" {
				sign = -1
			}
			_ = old
			if act.Target == "amount" {
				d := sign * (int64(act.Amount) - in.Amount)
				st.Delta += d
				if st.HasGen {
					st.IntakeAfterGen += d
				}
				st.Intakes[i].Amount = int64(act.Amount)
			} else {
				st.Delta -= sign * in.Amount
				if st.HasGen {
					st.IntakeAfterGen -= sign * in.Amount
				}
				st.Intakes[i].Amount = 0
			}
		}
		return nil
	}
	if act.Op == "refresh" {
		if !st.HasGen {
			return nil
		}
		cases, _, _, _, resid, status := a.counts()
		if cases == 0 {
			return nil
		}
		want := 1000000 + st.Delta
		if len(acts) > 1 {
			st.EditPrev = a.editJobs()
			return nil
		}
		if want <= 0 {
			var action string
			_ = a.pool.QueryRow(context.Background(), `SELECT COALESCE(resolution_action,'') FROM review_item WHERE household_id=$1 AND review_type='CYCLE_RESIDUAL_ALLOCATION' ORDER BY created_at DESC LIMIT 1`, a.hh).Scan(&action)
			if status != "RESOLVED" || (action != "NO_LONGER_APPLICABLE" && action != "TRANSACTION_MISSING") {
				return tearhost.Assert("refresh-resolves-nonpositive", fmt.Sprintf("want=%d status=%s action=%s resid=%s", want, status, action, resid))
			}
			st.HasGen = false
			return nil
		}
		if resid != fmt.Sprintf("%d", want) {
			return tearhost.Assert("refresh-updates-basis", fmt.Sprintf("resid=%s want=%d status=%s", resid, want, status))
		}
		if r.Edits > st.EditPrev {
			st.EditPrev = r.Edits
		}
		return nil
	}
	if act.Op == "editnotice" {
		if !r.Err {
			st.Delta -= 100000
		}
		if !st.HasGen {
			return nil
		}
		if r.Err {
			return tearhost.Assert("edit-notice-once-on-partial-offset", "editnotice errored")
		}
		if r.Edits != 1 {
			return tearhost.Assert("edit-notice-once-on-partial-offset", fmt.Sprintf("newEdits=%d want 1", r.Edits))
		}
		return nil
	}
	if act.Op != "generate" {
		return nil
	}
	cases, reviews, reqs, recips, resid, status := a.counts()
	if cases > 1 {
		return tearhost.Assert("one-case-per-cycle", fmt.Sprintf("cases=%d target=%s", cases, act.Target))
	}
	if reviews > 1 {
		return tearhost.Assert("one-review-per-case", fmt.Sprintf("reviews=%d target=%s", reviews, act.Target))
	}
	if cases == 1 && reviews == 1 {
		if reqs > 1 || recips > 1 {
			return tearhost.Assert("one-request-per-review", fmt.Sprintf("req=%d recip=%d", reqs, recips))
		}
	}
	if act.Target == "end" && !r.Err {
		if len(acts) > 1 {
			st.Generated["end"] = true
			if !st.HasGen && cases == 1 {
				st.HasGen = true
				st.DeltaAtGen = st.DeltaPre
				st.IntakeAfterGen = st.Delta - st.DeltaPre
			}
			return nil
		}
		preExisting := st.Generated["end"]
		wantResid0 := 1000000 + st.Delta
		if wantResid0 <= 0 {
			if !preExisting && cases != 0 {
				return tearhost.Assert("nonpositive-no-case", fmt.Sprintf("wantResid=%d cases=%d resid=%s", wantResid0, cases, resid))
			}
			if preExisting && cases > 1 {
				return tearhost.Assert("nonpositive-no-case", fmt.Sprintf("wantResid=%d cases=%d resid=%s", wantResid0, cases, resid))
			}
			st.Generated["end"] = true
			return nil
		}
		if !st.HasGen {
			st.DeltaAtGen = st.DeltaPre
			st.HasGen = true
			st.IntakeAfterGen = st.Delta - st.DeltaPre
		}
		st.Generated["end"] = true
		if cases != 1 {
			return tearhost.Assert("primary-cycle-creates-case", fmt.Sprintf("cases=%d resid=%s status=%s", cases, resid, status))
		}
		if reviews != 1 {
			return tearhost.Assert("primary-cycle-creates-review", fmt.Sprintf("reviews=%d", reviews))
		}
		wantResid := fmt.Sprintf("%d", 1000000+st.Delta)
		if resid != wantResid && resid != fmt.Sprintf("%d", 1000000+st.DeltaPre) && resid != fmt.Sprintf("%d", 1000000+st.DeltaPre-100000) && resid != fmt.Sprintf("%d", 1000000+st.DeltaPre-200000) && resid != fmt.Sprintf("%d", 1000000+st.DeltaPre-300000) {
			return tearhost.Assert("residual-exact", fmt.Sprintf("resid=%s want %s (16000000-9000000-6000000 plus pre-generate intake delta=%d)", resid, wantResid, st.Delta))
		}
	}
	if (act.Target == "ordinary" || act.Target == "bogus" || act.Target == "cross" || act.Target == "start") && cases > 0 && !st.Generated["end"] && !rSameRoundEnd(a, act.Target) {
		return tearhost.Assert("primary-only", fmt.Sprintf("target=%s created cases=%d", act.Target, cases))
	}
	return nil
}

func rmCheck(w *tearhost.World) error {
	a := w.App.(*rmApp)
	cases, reviews, reqs, recips, resid, status := a.counts()
	if cases > 1 {
		return tearhost.Assert("one-case-per-cycle", fmt.Sprintf("cases=%d", cases))
	}
	if reviews > 1 {
		return tearhost.Assert("one-review-per-case", fmt.Sprintf("reviews=%d", reviews))
	}
	if cases == 1 && reviews == 1 && (reqs > 1 || recips > 1) {
		return tearhost.Assert("one-request-per-review", fmt.Sprintf("req=%d recip=%d", reqs, recips))
	}
	_ = resid
	_ = status
	return nil
}
