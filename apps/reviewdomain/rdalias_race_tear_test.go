package reviewdomain

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

var almCounter atomic.Int64

type almApp struct {
	*rdmApp
	tag string
}

type almAction struct {
	Kind string `json:"kind"`
}

type almReply struct {
	Kind string `json:"kind"`
	Err  string `json:"err,omitempty"`
}

func init() {
	RegisterTear(almDef())
}

func almOpen(ctx tearhost.Ctx) (any, error) {
	base, err := rdmOpen(ctx)
	if err != nil {
		return nil, err
	}
	a := base.(*rdmApp)
	trial := testsupport.NewTrial(ctx, "rd-alias-race")
	app := &almApp{rdmApp: a, tag: trial.Prefix + " " + fmt.Sprint(almCounter.Add(1))}
	conns := make([]interface{ Release() }, 0, 4)
	for range 4 {
		c, err := a.pool.Acquire(a.ctx)
		if err != nil {
			return nil, err
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Release()
	}
	return app, nil
}

func almCanonical(a *almApp, step int) string {
	return fmt.Sprintf("Warung %s %s Pagi", a.tag, rmrWord(step))
}

func almAutoCanonical(a *almApp, step int) string {
	return fmt.Sprintf("Toko %s %s Auto", a.tag, rmrWord(step))
}

func almRaw(kind, canonical string) string {
	switch kind {
	case "upper":
		return strings.ToUpper(canonical)
	case "lower":
		return strings.ToLower(canonical)
	case "spaced":
		return "   " + strings.Replace(canonical, " ", "    ", 1) + "  "
	}
	return canonical
}

func almNormalizedKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func (a *almApp) seedRememberTx(canonical, raw string) string {
	id := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, time.Now().UTC(), "", "", `{"date_known":true}`, "", true)
	a.exec(`UPDATE transaction_proposal SET merchant_raw=$2 WHERE id=(SELECT NULLIF(metadata_json->>'proposal_id','')::uuid FROM transaction_evidence WHERE transaction_id=$1)`, id, raw)
	return id
}

func (a *almApp) precreateMerchant(name string) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, a.household, name).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func almDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-alias-race",
			Description: "concurrent merchant remember keeps one confirmed alias per normalized raw name; no remember, no alias",
			MaxSteps:    8,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &struct{}{} },
		Open:     almOpen,
		Close: func(app any) error {
			app.(*almApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*almApp)
			b, _ := json.Marshal(map[string]any{
				"aliases":   a.countWhere(`SELECT count(*) FROM merchant_alias WHERE household_id=$1`, a.household),
				"merchants": a.countWhere(`SELECT count(*) FROM merchant WHERE household_id=$1`, a.household),
			})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("remember", tearhost.GObject(
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("same", "same", "same", "upper", "lower", "spaced")},
				), 3),
				tearhost.Generated("auto", tearhost.GObject(
					tearhost.GenField{Name: "kind", Gen: tearhost.GConst("auto")},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := almRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: almRound,
		Check: almCheck,
	}
}

func almRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*almApp)
	step := w.Step
	acts := make([]almAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	canonical := almCanonical(a, step)
	autoCanonical := almAutoCanonical(a, step)
	merchantID := a.precreateMerchant(canonical)
	autoMerchantID := a.precreateMerchant(autoCanonical)
	txIDs := make([]string, len(acts))
	for i, act := range acts {
		if act.Kind == "auto" {
			txIDs[i] = a.seedRememberTx(autoCanonical, autoCanonical)
		} else {
			txIDs[i] = a.seedRememberTx(canonical, almRaw(act.Kind, canonical))
		}
	}
	replies := make([]almReply, len(acts))
	gate := make(chan struct{})
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	ready.Add(len(acts))
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rep := almReply{Kind: acts[i].Kind}
			name := canonical
			remember := true
			if acts[i].Kind == "auto" {
				name = autoCanonical
				remember = false
			}
			tx, err := a.pool.Begin(a.ctx)
			if err != nil {
				rep.Err = "begin: " + err.Error()
				replies[i] = rep
				ready.Done()
				<-gate
				return
			}
			ready.Done()
			<-gate
			_, confirmErr := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{
				HouseholdID: a.household, ActorUserID: a.user, TransactionID: txIDs[i],
				Action: "CONFIRM_REVIEW", CategorySupplied: true, CategoryID: a.category,
				MerchantName: name, RememberMerchant: remember, ResolveReview: true,
			})
			if confirmErr != nil {
				_ = tx.Rollback(a.ctx)
				rep.Err = confirmErr.Error()
			} else if commitErr := tx.Commit(a.ctx); commitErr != nil {
				rep.Err = "commit: " + commitErr.Error()
			}
			replies[i] = rep
		}(i)
	}
	ready.Wait()
	close(gate)
	wg.Wait()
	hasRemember, hasAuto := false, false
	for _, act := range acts {
		if act.Kind == "auto" {
			hasAuto = true
		} else {
			hasRemember = true
		}
	}
	for _, rep := range replies {
		if rep.Err != "" {
			return nil, tearhost.Assert("alias-no-23505-escapes", fmt.Sprintf("step %d kind=%s err=%q", step, rep.Kind, rep.Err))
		}
	}
	if hasRemember {
		var rows, good int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*),count(*) FILTER (WHERE normalized_merchant_id=$2 AND created_from_user_confirmation AND auto_apply) FROM merchant_alias WHERE household_id=$1 AND lower(regexp_replace(btrim(raw_name),'[[:space:]]+',' ','g'))=$3`, a.household, merchantID, almNormalizedKey(canonical)).Scan(&rows, &good); err != nil {
			return nil, err
		}
		if rows != 1 {
			return nil, tearhost.Assert("alias-one-row-per-normalized-name", fmt.Sprintf("step %d rows=%d", step, rows))
		}
		if good != 1 {
			return nil, tearhost.Assert("alias-points-to-household-merchant-confirmed", fmt.Sprintf("step %d good=%d merchant=%s", step, good, merchantID))
		}
	}
	if hasAuto {
		var rows int
		if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND lower(regexp_replace(btrim(raw_name),'[[:space:]]+',' ','g'))=$2`, a.household, almNormalizedKey(autoCanonical)).Scan(&rows); err != nil {
			return nil, err
		}
		if rows != 0 {
			return nil, tearhost.Assert("alias-not-learned-without-confirmation", fmt.Sprintf("step %d rows=%d", step, rows))
		}
		_ = autoMerchantID
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func almCheck(w *tearhost.World) error {
	a := w.App.(*almApp)
	dup := a.countWhere(`SELECT count(*) FROM (SELECT lower(regexp_replace(btrim(raw_name), '[[:space:]]+', ' ', 'g')) AS k FROM merchant_alias WHERE household_id=$1 GROUP BY 1 HAVING count(*) > 1) d`, a.household)
	if dup != 0 {
		return tearhost.Assert("alias-no-duplicate-identity", fmt.Sprintf("duplicates=%d", dup))
	}
	orphan := a.countWhere(`SELECT count(*) FROM merchant_alias ma WHERE ma.household_id=$1 AND NOT EXISTS(SELECT 1 FROM merchant m WHERE m.id=ma.normalized_merchant_id AND m.household_id=ma.household_id)`, a.household)
	if orphan != 0 {
		return tearhost.Assert("alias-merchant-same-household", fmt.Sprintf("orphans=%d", orphan))
	}
	blank := a.countWhere(`SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND btrim(raw_name)=''`, a.household)
	if blank != 0 {
		return tearhost.Assert("alias-never-blank", fmt.Sprintf("blank=%d", blank))
	}
	return nil
}
