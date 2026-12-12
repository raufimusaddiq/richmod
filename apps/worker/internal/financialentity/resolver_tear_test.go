package financialentity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(resolverDef())
}

type resApp struct {
	pool    *pgxpool.Pool
	household string
	foreign string
	stamp   string
	accounts []resAcct
	wealths  []resAcct
}

type resAcct struct {
	ID        string
	Kind      string
	Name      string
	Inst      string
	Alias     string
	Foreign   bool
	Inactive  bool
}

type resState struct {
	Seeded bool `json:"seeded"`
}

type resAction struct {
	Op    string `json:"op"`
	Idx   int    `json:"idx"`
	Extra string `json:"extra"`
}

type resReply struct {
	Op     string `json:"op"`
	Status string `json:"status"`
	ID     string `json:"id"`
	Exact  bool   `json:"exact"`
	Norm   string `json:"norm,omitempty"`
	Leak   bool   `json:"leak,omitempty"`
}

func resolverDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "financialentity-resolver",
			Description: "hint resolves only within household; exact one, plausible one; ambiguity never guesses",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &resState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			url := os.Getenv("TEST_DATABASE_URL")
			if url == "" {
				return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
			}
			bg := context.Background()
			pool, err := pgxpool.New(bg, url)
			if err != nil {
				return nil, err
			}
			a := &resApp{pool: pool}
			a.stamp = fmt.Sprintf("%d", testsupport.NewTrial(ctx, "resolver").Stamp)
			trial := testsupport.NewTrial(ctx, "resolver")
			a.stamp = fmt.Sprintf("%d-%d", ctx.Seed, trial.Stamp)
			q := func(sql string, args ...any) (string, error) {
				var id string
				e := pool.QueryRow(bg, sql, args...).Scan(&id)
				return id, e
			}
			exec := func(sql string, args ...any) error {
				_, e := pool.Exec(bg, sql, args...)
				return e
			}
			fail := func(e error) (any, error) {
				pool.Close()
				return nil, e
			}
			if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
				return fail(err)
			}
			if a.foreign, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-f"); err != nil {
				return fail(err)
			}
			mkAcct := func(hh, name, inst, alias, extra string, inactive bool) (resAcct, error) {
				var id string
				act := "true"
				if inactive {
					act = "false"
				}
				id, err = q(`INSERT INTO account(household_id,name,account_type,tracking_policy,active) VALUES($1,$2,'BANK','FULL_LEDGER',`+act+`) RETURNING id`, hh, name)
				if err != nil {
					return resAcct{}, err
				}
				if alias != "" {
					if e := exec(`INSERT INTO financial_entity_alias(household_id,entity_type,account_id,alias,normalized_alias,source) VALUES($1,'ACCOUNT',$2,$3,$4,'SYSTEM')`, hh, id, alias, Normalize(alias)); e != nil {
						return resAcct{}, e
					}
				}
				_ = inst
				return resAcct{ID: id, Kind: "acct", Name: name, Alias: alias, Foreign: hh != a.household, Inactive: inactive}, nil
			}
			mkWealth := func(hh, name, inst, alias string, inactive bool) (resAcct, error) {
				var id string
				act := "true"
				if inactive {
					act = "false"
				}
				id, err = q(`INSERT INTO wealth_account(household_id,name,institution,side,wealth_type,usage_role,active) VALUES($1,$2,$3,'ASSET','BROKERAGE','INVESTMENT',`+act+`) RETURNING id`, hh, name, inst)
				if err != nil {
					return resAcct{}, err
				}
				if alias != "" {
					if e := exec(`INSERT INTO financial_entity_alias(household_id,entity_type,wealth_account_id,alias,normalized_alias,source) VALUES($1,'WEALTH_ACCOUNT',$2,$3,$4,'SYSTEM')`, hh, id, alias, Normalize(alias)); e != nil {
						return resAcct{}, e
					}
				}
				return resAcct{ID: id, Kind: "wealth", Name: name, Inst: inst, Alias: alias, Foreign: hh != a.household, Inactive: inactive}, nil
			}
			for _, spec := range []struct {
				kind string
				name, inst, alias string
				foreign, inactive bool
			}{
				{"acct", "Bank Jago", "", "Jago Autodebit", false, false},
				{"acct", "Bank BCA", "", "BCA Utama", false, false},
				{"acct", "Tabungan Mandiri", "", "", false, false},
				{"acct", "Tabungan BCA", "", "", false, false},
				{"acct", "Bank Jago Asing", "", "", true, false},
				{"acct", "Lama Jago", "", "", false, true},
				{"wealth", "Investasi Alpha", "AlphaInst", "", false, false},
				{"wealth", "Investasi Beta", "BetaInst", "", false, false},
				{"wealth", "Investasi Alpha Kembar", "AlphaInst", "", false, false},
				{"wealth", "Sama Satu", "InstA", "AliasSatu", false, false},
				{"wealth", "Sama Dua", "InstB", "AliasDua", false, false},
			} {
				var ent resAcct
				if spec.kind == "acct" {
					hh := a.household
					if spec.foreign {
						hh = a.foreign
					}
					ent, err = mkAcct(hh, spec.name, spec.inst, spec.alias, "", spec.inactive)
				} else {
					ent, err = mkWealth(a.household, spec.name, spec.inst, spec.alias, spec.inactive)
				}
				if err != nil {
					return fail(err)
				}
				if spec.kind == "acct" {
					a.accounts = append(a.accounts, ent)
				} else {
					a.wealths = append(a.wealths, ent)
				}
			}
			return a, nil
		},
		Close: func(app any) error {
			app.(*resApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*resApp)
			b, _ := json.Marshal(map[string]any{"accounts": len(a.accounts), "wealths": len(a.wealths)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*resApp)
			n := len(a.accounts) + len(a.wealths)
			return []tearhost.Choice{
				tearhost.Generated("resolve", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolve")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(max(0, n-1)))},
					tearhost.GenField{Name: "extra", Gen: tearhost.GElement("", "--pub--", " xyz ", "Mandiri", "AlphaInst")},
				), 4),
				tearhost.Generated("normalize", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("normalize")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, int64(max(0, n-1)))},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act resAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*resApp)
			all := append(append([]resAcct{}, a.accounts...), a.wealths...)
			if act.Idx < 0 || act.Idx >= len(all) {
				b, _ := json.Marshal(resReply{Op: act.Op, Status: "NO_MATCH"})
				return b, nil
			}
			ent := all[act.Idx]
			if act.Op == "normalize" {
				b, _ := json.Marshal(resReply{Op: act.Op, Norm: Normalize("  JÁGO—Autodebit  "+ent.Name)})
				return b, nil
			}
			hint := ent.Name
			if act.Extra != "" {
				hint = strings.TrimSpace(strings.ReplaceAll(act.Extra, "--pub--", ent.Name))
			}
			hh := a.household
			var res Resolution
			var err error
			bg := context.Background()
			tx, e := a.pool.Begin(bg)
			if e != nil {
				return nil, e
			}
			defer tx.Rollback(bg)
			if ent.Kind == "wealth" {
				res, err = ResolveWealthAccount(bg, tx, hh, hint)
			} else {
				res, err = ResolveAccount(bg, tx, hh, hint)
			}
			if err != nil {
				return nil, err
			}
			reply := resReply{Op: act.Op, Status: string(res.Status), ID: res.ID, Exact: res.Exact}
			if res.ID != "" {
				for _, other := range all {
					if other.ID == res.ID && (other.Foreign || other.Inactive) {
						reply.Leak = true
					}
				}
			}
			b, _ := json.Marshal(reply)
			return b, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			out := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				r, err := resolverActOne(w, raw)
				if err != nil {
					return nil, err
				}
				out[i] = r
			}
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
			var act resAction
			if err := json.Unmarshal(sent.Action, &act); err != nil {
				return err
			}
			var r resReply
			if err := json.Unmarshal(raw, &r); err != nil {
				return err
			}
			a := w.App.(*resApp)
			all := append(append([]resAcct{}, a.accounts...), a.wealths...)
			if act.Idx < 0 || act.Idx >= len(all) {
				return nil
			}
			ent := all[act.Idx]
			if act.Op == "normalize" {
				want := Normalize("JÁGO—Autodebit " + ent.Name)
				if r.Norm != want {
					return tearhost.Mismatch("normalize-shape", want, r.Norm)
				}
				if !strings.HasPrefix(r.Norm, "jágo autodebit ") {
					return tearhost.Assert("normalize-shape", "NFKC prefix lost: "+r.Norm)
				}
				if Normalize(r.Norm) != r.Norm {
					return tearhost.Assert("normalize-idempotent", "Normalize not idempotent: "+r.Norm)
				}
				return nil
			}
			if r.Leak {
				return tearhost.Assert("household-isolation", "resolved foreign/inactive entity "+r.ID)
			}
			hint := ent.Name
			if act.Extra != "" {
				hint = strings.TrimSpace(strings.ReplaceAll(act.Extra, "--pub--", ent.Name))
			}
			if r.Status == string(Resolved) {
				if r.ID == "" {
					return tearhost.Assert("resolved-has-id", "RESOLVED without id")
				}
				if hint == ent.Name && !ent.Foreign && !ent.Inactive {
					dup := false
					for _, o := range all {
						if o.ID != ent.ID && o.Kind == ent.Kind && !o.Foreign && !o.Inactive && Normalize(hint) == Normalize(o.Name) {
							dup = true
						}
					}
					if !dup && r.ID != ent.ID {
						return tearhost.Assert("exact-name-resolves-own", "hint "+hint+" resolved to wrong "+r.ID+" want "+ent.ID)
					}
				}
			}
			if ent.Kind == "wealth" && Normalize(hint) == "alphainst" && r.Status != string(Ambiguous) {
				return tearhost.Assert("shared-institution-ambiguous", "shared institution hint resolved to "+r.ID+" status="+r.Status)
			}
			if r.Status == string(Ambiguous) && r.ID != "" {
				return tearhost.Assert("ambiguous-no-guess", "AMBIGUOUS returned id "+r.ID)
			}
			if r.Status == string(NoMatch) && r.ID != "" {
				return tearhost.Assert("nomatch-no-id", "NO_MATCH returned id "+r.ID)
			}
			return nil
		},
		Check: func(w *tearhost.World) error {
			a := w.App.(*resApp)
			if len(a.accounts) == 0 {
				return nil
			}
			return tearhost.ExpectEqual("seeded-accounts", len(a.accounts) > 0, true)
		},
	}
}

func resolverActOne(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	def := resolverDef()
	return def.Act(w, raw)
}
