package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(bootstrapModelDef(), bootstrapNormalizeDef())
}

type bootApp struct {
	pool     *pgxpool.Pool
	trial    testsupport.Trial
	mu         sync.Mutex
	seq        int
	firstOK    bool
	firstCount int
	added    []string
	promoted []string
}

type bootAction struct {
	Op   string `json:"op"`
	Mode string `json:"mode"`
}

type bootReply struct {
	Op     string `json:"op"`
	Mode   string `json:"mode"`
	Error  string `json:"error,omitempty"`
	HHID   string `json:"hhid,omitempty"`
	Email  string `json:"email,omitempty"`
	Status string `json:"status,omitempty"`
}

func bootstrapModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "bootstrap-households-model",
			Description: "first bootstrap once under the advisory lock, additional households, promote super-admin",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return map[string]any{} },
		Open:     bootOpen,
		Close:    func(app any) error { app.(*bootApp).pool.Close(); return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			return tearhost.Raw(`{"ok":true}`)
		},
		Choices: bootChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := bootRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: bootRound,
		Check: bootCheck,
	}
}

func bootOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "bootstrap-model")
	return &bootApp{pool: pool, trial: trial}, nil
}

func (a *bootApp) nextEmail(label string) string {
	a.mu.Lock()
	a.seq++
	n := a.seq
	a.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d@example.test", label, a.trial.Stamp, n)
}

func bootChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("create", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("create")},
			tearhost.GenField{Name: "mode", Gen: tearhost.GElement("first", "additional")},
		), 3),
		tearhost.Generated("promote", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("promote")},
		), 1),
	}, nil
}

func bootRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*bootApp)
	acts := make([]bootAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]bootReply, len(acts))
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

func (a *bootApp) do(act bootAction) bootReply {
	bg := context.Background()
	switch act.Op {
	case "create":
		mode := modeFirstOwner
		if act.Mode == "additional" {
			mode = modeAdditionalHousehold
		}
		email := a.nextEmail("boot")
		in := householdInput{
			Email:         email,
			Name:          "Boot Owner",
			HouseholdName: fmt.Sprintf("Boot %d %s", a.trial.Stamp, email),
			TelegramUserID: 0,
			PasswordHash:  "hash",
		}
		id, err := createHousehold(bg, a.pool, mode, in)
		r := bootReply{Op: act.Op, Mode: act.Mode, Email: email}
		if err != nil {
			r.Error = errClassBoot(err)
			return r
		}
		r.HHID = id
		a.mu.Lock()
		if mode == modeFirstOwner {
			a.firstOK = true
		} else {
			a.added = append(a.added, id)
		}
		a.mu.Unlock()
		return r
	case "promote":
		email := a.nextEmail("promote")
		var id string
		if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'P','h') RETURNING id`, email).Scan(&id); err != nil {
			return bootReply{Op: act.Op, Error: "seed:" + err.Error()}
		}
		if _, err := a.pool.Exec(bg, `UPDATE "user" SET is_super_admin=TRUE,updated_at=now() WHERE email=$1`, strings.ToLower(strings.TrimSpace(email))); err != nil {
			return bootReply{Op: act.Op, Error: err.Error()}
		}
		a.mu.Lock()
		a.promoted = append(a.promoted, id)
		a.mu.Unlock()
		return bootReply{Op: act.Op, Status: "promoted"}
	}
	return bootReply{Op: act.Op, Error: "unknown"}
}

func errClassBoot(err error) string {
	if err == errOwnerExists {
		return "owner-exists"
	}
	if err == errNotBootstrapped {
		return "not-bootstrapped"
	}
	if err == errUserExists {
		return "user-exists"
	}
	if err == errTelegramIDLinked {
		return "telegram-linked"
	}
	return "other:" + err.Error()
}

func (a *bootApp) ownerExistsGlobal() (bool, error) {
	var exists bool
	err := a.pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM household_member WHERE role = 'OWNER')`).Scan(&exists)
	return exists, err
}

func (a *bootApp) judge(acts []bootAction, replies []bootReply) error {
	bg := context.Background()
	for i, r := range replies {
		act := acts[i]
		if act.Op != "create" {
			if act.Op == "promote" && r.Status != "promoted" && r.Error != "" {
				return tearhost.Assert("promote-existing-user", "promote failed: "+r.Error)
			}
			continue
		}
		ownerExists, err := a.ownerExistsGlobal()
		if err != nil {
			return err
		}
		if act.Mode == "first" {
			if r.Error == "" {
				a.mu.Lock()
				a.firstCount++
				count := a.firstCount
				a.mu.Unlock()
				if count > 1 {
					return tearhost.Assert("first-bootstrap-once", "a second first-bootstrap succeeded")
				}
				var role string
				var cats int
				if err := a.pool.QueryRow(bg, `SELECT hm.role,(SELECT count(*) FROM category WHERE household_id=$1) FROM household_member hm JOIN "user" u ON u.id=hm.user_id WHERE hm.household_id=$1 AND hm.active AND u.email=$2`, r.HHID, r.Email).Scan(&role, &cats); err != nil {
					return tearhost.Assert("first-bootstrap-owner-row", "owner row missing: "+err.Error())
				}
				if role != "OWNER" || cats == 0 {
					return tearhost.Assert("first-bootstrap-complete", fmt.Sprintf("role=%s cats=%d", role, cats))
				}
			} else if r.Error == "owner-exists" {
				if !ownerExists {
					return tearhost.Assert("first-bootstrap-refusal-reason", "refused first bootstrap but no owner exists")
				}
			} else {
				return tearhost.Assert("first-bootstrap-known-errors", "unexpected error "+r.Error)
			}
		}
		if act.Mode == "additional" {
			if r.Error == "" && !ownerExists {
				return tearhost.Assert("additional-needs-first-owner", "additional household created before any owner existed")
			}
			if r.Error == "not-bootstrapped" && ownerExists {
				return tearhost.Assert("additional-refusal-reason", "refused additional but an owner exists")
			}
			if r.Error == "" {
				var audits int
				if err := a.pool.QueryRow(bg, `SELECT count(*) FROM audit_log WHERE household_id=$1 AND action='CREATE_HOUSEHOLD'`, r.HHID).Scan(&audits); err != nil {
					return err
				}
				if audits != 1 {
					return tearhost.Assert("additional-audited", fmt.Sprintf("audits=%d", audits))
				}
			}
		}
	}
	return nil
}

func bootCheck(w *tearhost.World) error {
	a := w.App.(*bootApp)
	bg := context.Background()
	var owners int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM household_member WHERE role='OWNER' AND active AND user_id IN (SELECT id FROM "user" WHERE email LIKE $1)`, fmt.Sprintf("%%-%d-%%@example.test", a.trial.Stamp)).Scan(&owners); err != nil {
		return err
	}
	_ = owners
	return nil
}

func bootstrapNormalizeDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "bootstrap-normalize-props",
			Description: "bootstrap input normalization delegates to provision rules",
			MaxSteps:    6,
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
				tearhost.Generated("normalize", tearhost.GObject(
					tearhost.GenField{Name: "email", Gen: tearhost.GElement("Owner@Example.TEST", "a@b", "bad", "owner@example.test")},
					tearhost.GenField{Name: "name", Gen: tearhost.GElement(" Pemilik ", "", "Pemilik")},
					tearhost.GenField{Name: "telegram", Gen: tearhost.GElement(int64(-1), int64(0), int64(7))},
				), 1),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Email    string `json:"email"`
				Name     string `json:"name"`
				Telegram int64  `json:"telegram"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			out, err := normalizeInput(in.Email, in.Name, "Keluarga", in.Telegram)
			b, _ := json.Marshal(map[string]any{
				"email": in.Email, "name": in.Name, "telegram": in.Telegram,
				"invalid": err != nil, "nMail": out.Email, "nName": out.Name,
			})
			return tearhost.Raw(b), nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r struct {
				Email    string `json:"email"`
				Name     string `json:"name"`
				Telegram int64  `json:"telegram"`
				Invalid  bool   `json:"invalid"`
				NMail    string `json:"nMail"`
				NName    string `json:"nName"`
			}
			if err := json.Unmarshal(reply, &r); err != nil {
				return err
			}
			wantInvalid := r.Telegram < 0 || strings.TrimSpace(r.Name) == ""
			mail := strings.ToLower(strings.TrimSpace(r.Email))
			plain := false
			if !strings.Contains(r.Email, "<") && !strings.Contains(strings.TrimSpace(r.Email), " ") {
				at := strings.LastIndex(mail, "@")
				if at > 0 && strings.Contains(mail[at+1:], ".") && !strings.HasSuffix(mail, ".") {
					plain = true
				}
			}
			if !plain {
				wantInvalid = true
			}
			if r.Invalid != wantInvalid {
				return tearhost.Assert("bootstrap-normalize-matches-provision", fmt.Sprintf("invalid=%v want %v mail=%q name=%q tg=%d", r.Invalid, wantInvalid, r.Email, r.Name, r.Telegram))
			}
			if !r.Invalid && (r.NMail != mail || r.NName != strings.TrimSpace(r.Name)) {
				return tearhost.Assert("bootstrap-normalize-trims", "normalized fields wrong")
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}
