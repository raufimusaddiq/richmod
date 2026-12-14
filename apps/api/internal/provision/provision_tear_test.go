package provision

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(provisionModelDef(), provisionNormalizeDef())
}

type provApp struct {
	pool    *pgxpool.Pool
	trial   testsupport.Trial
	mu      sync.Mutex
	created []string
	emails  []string
	seq     int
}

type provAction struct {
	Op       string `json:"op"`
	Kind     string `json:"kind"`
	Telegram int64  `json:"telegram"`
	PassSet  bool   `json:"passSet"`
	Reset    bool   `json:"reset"`
}

type provReply struct {
	Op       string `json:"op"`
	Error    string `json:"error,omitempty"`
	HHID     string `json:"hhid,omitempty"`
	OwnerID  string `json:"owner,omitempty"`
	Kind     string `json:"kind"`
	Telegram int64  `json:"telegram"`
	PassSet  bool   `json:"passSet"`
	Token    string `json:"token,omitempty"`
	Enrolled bool   `json:"enrolled,omitempty"`
	Reset    bool   `json:"reset,omitempty"`
	Email    string `json:"email,omitempty"`
}

func provisionModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "provision-households-model",
			Description: "create households for new, google-linked, enrolled, occupied, deactivated and telegram-bound owners",
			MaxSteps:    10,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return map[string]any{} },
		Open:     provOpen,
		Close:    func(app any) error { app.(*provApp).pool.Close(); return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			return tearhost.Raw(`{"ok":true}`)
		},
		Choices: provChoices,
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := provRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: provRound,
		Check: provCheck,
	}
}

func provOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "provision-model")
	a := &provApp{pool: pool, trial: trial}
	if err := a.seedOccupied(); err != nil {
		pool.Close()
		return nil, err
	}
	return a, nil
}

func (a *provApp) nextEmail(label string) string {
	a.mu.Lock()
	a.seq++
	n := a.seq
	a.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d@example.test", label, a.trial.Stamp, n)
}

func (a *provApp) seedOccupied() error {
	bg := context.Background()
	email := a.nextEmail("occupied")
	var id string
	if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Occupied','h',now()) RETURNING id`, email).Scan(&id); err != nil {
		return err
	}
	var hh string
	if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Occupied %d", a.trial.Stamp)).Scan(&hh); err != nil {
		return err
	}
	if _, err := a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, hh, id); err != nil {
		return err
	}
	a.mu.Lock()
	a.emails = append(a.emails, email)
	a.mu.Unlock()
	return nil
}

func provChoices(w *tearhost.World) ([]tearhost.Choice, error) {
	return []tearhost.Choice{
		tearhost.Generated("create", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("create")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GElement("fresh", "google", "unenrolled", "enrolled", "occupied", "deactivated", "telegram-taken")},
			tearhost.GenField{Name: "passSet", Gen: tearhost.GElement(true, false)},
		), 3),
		tearhost.Generated("create-telegram-axis", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("create")},
			tearhost.GenField{Name: "kind", Gen: tearhost.GConst("fresh")},
			tearhost.GenField{Name: "telegram", Gen: tearhost.GInt(1, 3)},
			tearhost.GenField{Name: "passSet", Gen: tearhost.GElement(true, false)},
		), 1),
		tearhost.Generated("invalid-input", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("invalid-input")},
		), 1),
		tearhost.Generated("issue-owner-invite", tearhost.GObject(
			tearhost.GenField{Name: "op", Gen: tearhost.GConst("issue-owner-invite")},
			tearhost.GenField{Name: "reset", Gen: tearhost.GElement(true, false)},
		), 1),
	}, nil
}

func provRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*provApp)
	acts := make([]provAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]provReply, len(acts))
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

func (a *provApp) createInTx(in HouseholdInput) (Household, error) {
	bg := context.Background()
	tx, err := a.pool.BeginTx(bg, pgx.TxOptions{})
	if err != nil {
		return Household{}, err
	}
	defer tx.Rollback(bg)
	created, err := CreateHousehold(bg, tx, in)
	if err != nil {
		return Household{}, err
	}
	if err := tx.Commit(bg); err != nil {
		return Household{}, err
	}
	return created, nil
}

func (a *provApp) do(act provAction) provReply {
	if act.Op == "issue-owner-invite" {
		return a.issueInvite(act.Reset)
	}
	if act.Op == "invalid-input" {
		before := a.householdCount()
		_, err := a.createInTx(HouseholdInput{
			HouseholdName: "Prov Invalid",
			OwnerName:     "Pemilik",
			OwnerEmail:    "not-an-email",
			PasswordHash:  "h",
			PasswordSet:   true,
			ActorType:     "USER",
			Action:        "CREATE_HOUSEHOLD",
		})
		after := a.householdCount()
		r := provReply{Op: act.Op, Kind: "invalid"}
		if err != nil {
			r.Error = errClass(err)
		}
		r.Telegram = int64(after - before)
		return r
	}
	r := provReply{Op: act.Op, Kind: act.Kind, Telegram: act.Telegram, PassSet: act.PassSet}
	email, telegramID, err := a.prepare(act.Kind, act.Telegram)
	if err != nil {
		r.Error = "prepare:" + err.Error()
		return r
	}
	hash := "placeholder-hash-x"
	if act.PassSet {
		hash = "chosen-hash-x"
	}
	created, err := a.createInTx(HouseholdInput{
		HouseholdName:  fmt.Sprintf("Prov %d %s", a.trial.Stamp, act.Kind),
		OwnerName:      "Pemilik",
		OwnerEmail:     email,
		TelegramUserID: telegramID,
		PasswordHash:   hash,
		PasswordSet:    act.PassSet,
		ActorType:      "USER",
		Action:         "CREATE_HOUSEHOLD",
	})
	if err != nil {
		r.Error = errClass(err)
		if strings.Contains(err.Error(), "already exists") || err.Error() == ErrUserExists.Error() {
			r.Error = "user-exists"
		}
		if err == ErrTelegramIDLinked {
			r.Error = "telegram-linked"
		}
		return r
	}
	r.HHID = created.ID
	r.OwnerID = created.OwnerUserID
	r.Email = email
	r.Telegram = telegramID
	a.mu.Lock()
	a.created = append(a.created, created.ID)
	a.mu.Unlock()
	return r
}

func (a *provApp) householdCount() int {
	var n int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM household WHERE name=$1`, "Prov Invalid").Scan(&n)
	return n
}

func errClass(err error) string {
	switch {
	case errors.Is(err, ErrUserExists):
		return "user-exists"
	case errors.Is(err, ErrTelegramIDLinked):
		return "telegram-linked"
	case errors.Is(err, ErrInvalidInput):
		return "invalid"
	case errors.Is(err, ErrOwnerAlreadyActive):
		return "owner-active"
	case errors.Is(err, ErrOwnerNotFound):
		return "owner-not-found"
	}
	return "other:" + err.Error()
}

func (a *provApp) prepare(kind string, telegramArg int64) (string, int64, error) {
	bg := context.Background()
	stamp := a.trial.Stamp
	switch kind {
	case "fresh":
		email := a.nextEmail("fresh")
		switch telegramArg {
		case 1:
			a.mu.Lock()
			a.seq++
			seq := a.seq
			a.mu.Unlock()
			return email, stamp%6_000_000_000 + int64(seq)*104729 + 555, nil
		case 2, 3:
			a.mu.Lock()
			a.seq++
			seq := a.seq
			a.mu.Unlock()
			takenID := stamp%6_000_000_000 + int64(seq)*7919 + 777
			var uid string
			if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Holder','h',now()) RETURNING id`, a.nextEmail("holder")).Scan(&uid); err != nil {
				return "", 0, err
			}
			var hh string
			if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("HolderHH %d %s", stamp, email)).Scan(&hh); err != nil {
				return "", 0, err
			}
			if _, err := a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, hh, uid); err != nil {
				return "", 0, err
			}
			if _, err := a.pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,true)`, takenID, hh, uid); err != nil {
				return "", 0, err
			}
			return email, takenID, nil
		}
		return email, 0, nil
	case "google":
		email := a.nextEmail("google")
		if _, err := a.pool.Exec(bg, `INSERT INTO "user"(email,display_name,password_hash,google_sub,google_linked_at) VALUES($1,'G','google-hash',$2,now())`, email, fmt.Sprintf("sub-%d-%s", stamp, email)); err != nil {
			return "", 0, err
		}
		return email, 0, nil
	case "unenrolled":
		email := a.nextEmail("unenrolled")
		if _, err := a.pool.Exec(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Bare','old-hash')`, email); err != nil {
			return "", 0, err
		}
		return email, 0, nil
	case "enrolled":
		email := a.nextEmail("enrolled")
		if _, err := a.pool.Exec(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Enrolled','kept-hash',now())`, email); err != nil {
			return "", 0, err
		}
		return email, 0, nil
	case "occupied":
		a.mu.Lock()
		mail := ""
		if len(a.emails) > 0 {
			mail = a.emails[0]
		}
		a.mu.Unlock()
		return mail, 0, nil
	case "deactivated":
		email := a.nextEmail("deact")
		var uid string
		if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Former','kept-hash',now()) RETURNING id`, email).Scan(&uid); err != nil {
			return "", 0, err
		}
		var oldHH string
		if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("Old %d %s", stamp, email)).Scan(&oldHH); err != nil {
			return "", 0, err
		}
		if _, err := a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role,active,deactivated_at) VALUES($1,$2,'MEMBER',false,now())`, oldHH, uid); err != nil {
			return "", 0, err
		}
		tid := telegramArg
		if tid == 0 {
			a.mu.Lock()
			a.seq++
			seq := a.seq
			a.mu.Unlock()
			tid = stamp%6_000_000_000 + int64(seq)*1000 + 101
			if _, err := a.pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,false)`, tid, oldHH, uid); err != nil {
				return "", 0, err
			}
		}
		return email, tid, nil
	case "telegram-taken":
		email := a.nextEmail("taken")
		a.mu.Lock()
		a.seq++
		seq := a.seq
		a.mu.Unlock()
		takenID := stamp%6_000_000_000 + int64(seq)*7919 + 777
		var uid string
		if err := a.pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,'Holder','h',now()) RETURNING id`, a.nextEmail("holder")).Scan(&uid); err != nil {
			return "", 0, err
		}
		var hh string
		if err := a.pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, fmt.Sprintf("HolderHH %d %s", stamp, email)).Scan(&hh); err != nil {
			return "", 0, err
		}
		if _, err := a.pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, hh, uid); err != nil {
			return "", 0, err
		}
		if _, err := a.pool.Exec(bg, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,active) VALUES($1,$2,$3,true)`, takenID, hh, uid); err != nil {
			return "", 0, err
		}
		return email, takenID, nil
	}
	return "", 0, fmt.Errorf("unknown kind")
}

func (a *provApp) issueInvite(reset bool) provReply {
	bg := context.Background()
	a.mu.Lock()
	if len(a.created) == 0 {
		a.mu.Unlock()
		return provReply{Op: "issue-owner-invite", Error: "no-household", Reset: reset}
	}
	hh := a.created[len(a.created)-1]
	a.mu.Unlock()
	tx, err := a.pool.BeginTx(bg, pgx.TxOptions{})
	if err != nil {
		return provReply{Op: "issue-owner-invite", Error: err.Error(), Reset: reset}
	}
	defer tx.Rollback(bg)
	var ownerID string
	var enrolled bool
	_ = tx.QueryRow(bg, `SELECT hm.user_id::text,u.password_initialized_at IS NOT NULL FROM household_member hm JOIN "user" u ON u.id=hm.user_id WHERE hm.household_id::text=$1 AND hm.role='OWNER' AND hm.active ORDER BY hm.created_at LIMIT 1`, hh).Scan(&ownerID, &enrolled)
	inv, err := IssueOwnerInvite(bg, tx, hh, ownerID, time.Now(), reset)
	if err != nil {
		return provReply{Op: "issue-owner-invite", Error: errClass(err), HHID: hh, OwnerID: ownerID, Enrolled: enrolled, Reset: reset}
	}
	if err := tx.Commit(bg); err != nil {
		return provReply{Op: "issue-owner-invite", Error: err.Error(), Reset: reset}
	}
	return provReply{Op: "issue-owner-invite", HHID: hh, OwnerID: inv.OwnerUserID, Token: inv.Token, Enrolled: enrolled, Reset: reset}
}

func (a *provApp) judge(acts []provAction, replies []provReply) error {
	bg := context.Background()
	for i, r := range replies {
		act := acts[i]
		if act.Op == "invalid-input" {
			if r.Error != "invalid" {
				return tearhost.Assert("invalid-input-refused", fmt.Sprintf("err=%q", r.Error))
			}
			if r.Telegram != 0 {
				return tearhost.Assert("invalid-input-writes-no-rows", fmt.Sprintf("households delta=%d", r.Telegram))
			}
			continue
		}
		if act.Op == "issue-owner-invite" {
			if r.Error == "no-household" {
				continue
			}
			if r.Enrolled && !r.Reset {
				if r.Error != "owner-active" {
					return tearhost.Assert("owner-invite-enrolled-refused", fmt.Sprintf("err=%q enrolled=%v reset=%v", r.Error, r.Enrolled, r.Reset))
				}
				continue
			}
			if r.Error != "" {
				return tearhost.Assert("owner-invite-issued", fmt.Sprintf("err=%q enrolled=%v reset=%v", r.Error, r.Enrolled, r.Reset))
			}
			var status string
			var expiresAt time.Time
			var storedHash []byte
			if err := a.pool.QueryRow(bg, `SELECT status,expires_at,token_hash FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 ORDER BY created_at DESC LIMIT 1`, r.HHID, r.OwnerID).Scan(&status, &expiresAt, &storedHash); err != nil {
				return tearhost.Assert("owner-invite-stored", "invite row missing: "+err.Error())
			}
			if status != "PENDING" {
				return tearhost.Assert("owner-invite-pending", "status="+status)
			}
			delta := time.Until(expiresAt)
			if delta < 23*time.Hour || delta > 25*time.Hour {
				return tearhost.Assert("owner-invite-ttl-24h", fmt.Sprintf("expires in %v", delta))
			}
			digest := sha256.Sum256([]byte(r.Token))
			if string(storedHash) != string(digest[:]) {
				return tearhost.Assert("owner-invite-stores-digest-only", "stored hash is not sha256(token)")
			}
			var pending int
			_ = a.pool.QueryRow(bg, `SELECT count(*) FROM dashboard_account_invite WHERE household_id=$1 AND user_id=$2 AND status='PENDING'`, r.HHID, r.OwnerID).Scan(&pending)
			if pending != 1 {
				return tearhost.Assert("owner-invite-revokes-prior", fmt.Sprintf("pending=%d", pending))
			}
			continue
		}
		if act.Op != "create" {
			continue
		}
		if act.Kind == "fresh" && act.Telegram >= 2 {
			if r.Error != "telegram-linked" {
				return tearhost.Assert("telegram-axis-taken-refused", fmt.Sprintf("telegram=%d err=%q", act.Telegram, r.Error))
			}
			continue
		}
		switch act.Kind {
		case "occupied":
			if r.Error != "user-exists" {
				return tearhost.Assert("occupied-owner-refused", fmt.Sprintf("occupied owner create err=%q hhid=%s", r.Error, r.HHID))
			}
		case "telegram-taken":
			if r.Error != "telegram-linked" {
				return tearhost.Assert("telegram-bound-refused", fmt.Sprintf("bound telegram id err=%q", r.Error))
			}
		default:
			if r.Error != "" {
				return tearhost.Assert("create-household-accepts-eligible", fmt.Sprintf("%s err=%s", act.Kind, r.Error))
			}
			if r.HHID == "" || r.OwnerID == "" {
				return tearhost.Assert("create-household-returns-owner", "missing ids")
			}
			var n int
			if err := a.pool.QueryRow(bg, `SELECT count(*) FROM household_member WHERE user_id=$1 AND active`, r.OwnerID).Scan(&n); err != nil {
				return err
			}
			if n != 1 {
				return tearhost.Assert("one-active-membership", fmt.Sprintf("owner active memberships=%d", n))
			}
			var cats int
			if err := a.pool.QueryRow(bg, `SELECT count(*) FROM category WHERE household_id=$1`, r.HHID).Scan(&cats); err != nil {
				return err
			}
			if cats == 0 {
				return tearhost.Assert("categories-seeded", "new household has no seeded categories")
			}
			var hash string
			var initialized, googleLinked bool
			if err := a.pool.QueryRow(bg, `SELECT password_hash,password_initialized_at IS NOT NULL,google_sub IS NOT NULL FROM "user" WHERE id=$1`, r.OwnerID).Scan(&hash, &initialized, &googleLinked); err != nil {
				return err
			}
			switch act.Kind {
			case "google":
				if act.PassSet {
					if hash != "chosen-hash-x" || !initialized || !googleLinked {
						return tearhost.Assert("adoption-passset-overwrites", fmt.Sprintf("hash=%q init=%v google=%v", hash, initialized, googleLinked))
					}
				} else if hash != "google-hash" || initialized || !googleLinked {
					return tearhost.Assert("adoption-google-keeps-hash-and-link", fmt.Sprintf("hash=%q init=%v google=%v", hash, initialized, googleLinked))
				}
			case "enrolled":
				if act.PassSet {
					if hash != "chosen-hash-x" || !initialized {
						return tearhost.Assert("adoption-enrolled-passset", fmt.Sprintf("hash=%q init=%v", hash, initialized))
					}
				} else if hash != "kept-hash" || !initialized {
					return tearhost.Assert("adoption-enrolled-keeps-hash", fmt.Sprintf("hash=%q init=%v", hash, initialized))
				}
			case "unenrolled":
				if act.PassSet {
					if hash != "chosen-hash-x" || !initialized {
						return tearhost.Assert("adoption-unenrolled-passset", fmt.Sprintf("hash=%q init=%v", hash, initialized))
					}
				} else if hash != "placeholder-hash-x" || initialized {
					return tearhost.Assert("adoption-unenrolled-placeholder", fmt.Sprintf("hash=%q init=%v", hash, initialized))
				}
			case "deactivated":
				if r.Telegram != 0 {
					var idHH string
					var idActive bool
					if err := a.pool.QueryRow(bg, `SELECT household_id::text,active FROM telegram_identity WHERE telegram_user_id=$1`, r.Telegram).Scan(&idHH, &idActive); err != nil {
						return tearhost.Assert("deactivated-telegram-rebound", "telegram identity missing: "+err.Error())
					}
					if idHH != r.HHID || !idActive {
						return tearhost.Assert("deactivated-telegram-rebound", fmt.Sprintf("household=%s active=%v want %s true", idHH, idActive, r.HHID))
					}
				}
			case "fresh":
				if act.Telegram == 1 && r.Telegram != 0 {
					var idHH string
					var idActive bool
					if err := a.pool.QueryRow(bg, `SELECT household_id::text,active FROM telegram_identity WHERE telegram_user_id=$1`, r.Telegram).Scan(&idHH, &idActive); err != nil {
						return tearhost.Assert("fresh-telegram-bound", "telegram identity missing: "+err.Error())
					}
					if idHH != r.HHID || !idActive {
						return tearhost.Assert("fresh-telegram-bound", fmt.Sprintf("household=%s active=%v", idHH, idActive))
					}
				}
				if act.PassSet {
					if hash != "chosen-hash-x" || !initialized {
						return tearhost.Assert("fresh-passset-initialized", fmt.Sprintf("hash=%q init=%v", hash, initialized))
					}
				} else if initialized {
					return tearhost.Assert("fresh-uninitialized", "fresh user without password set is initialized")
				}
			}
		}
	}
	return nil
}

func provCheck(w *tearhost.World) error {
	a := w.App.(*provApp)
	bg := context.Background()
	var bad int
	if err := a.pool.QueryRow(bg, `SELECT count(*) FROM (SELECT user_id FROM household_member WHERE active GROUP BY user_id HAVING count(*)>1) m JOIN "user" u ON u.id=m.user_id WHERE u.email LIKE $1`, fmt.Sprintf("%%-%d-%%@example.test", a.trial.Stamp)).Scan(&bad); err != nil {
		return err
	}
	if bad > 0 {
		return tearhost.Assert("no-double-active-membership", "a trial user gained two active memberships")
	}
	return nil
}

func provisionNormalizeDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "provision-normalize-props",
			Description: "input normalization boundaries: names 120 runes, plain email, telegram id, password pairing",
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
				tearhost.Generated("normalize", tearhost.GObject(
					tearhost.GenField{Name: "hhLen", Gen: tearhost.GInt(119, 122)},
					tearhost.GenField{Name: "ownLen", Gen: tearhost.GInt(119, 122)},
					tearhost.GenField{Name: "email", Gen: tearhost.GElement("owner@example.test", "a@b", "a@example.", "Owner <o@example.test>", "owner.example.test", " Owner@Example.TEST ")},
					tearhost.GenField{Name: "telegram", Gen: tearhost.GElement(int64(-1), int64(0), int64(42))},
					tearhost.GenField{Name: "passSet", Gen: tearhost.GElement(true, false)},
					tearhost.GenField{Name: "hash", Gen: tearhost.GElement("", "some-hash")},
				), 1),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				HHLen    int    `json:"hhLen"`
				OwnLen   int    `json:"ownLen"`
				Email    string `json:"email"`
				Telegram int64  `json:"telegram"`
				PassSet  bool   `json:"passSet"`
				Hash     string `json:"hash"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			h := HouseholdInput{
				HouseholdName:  strings.Repeat("é", in.HHLen),
				OwnerName:      strings.Repeat("é", in.OwnLen),
				OwnerEmail:     in.Email,
				TelegramUserID: in.Telegram,
				PasswordHash:   in.Hash,
				PasswordSet:    in.PassSet,
			}
			err := h.Normalize()
			b, _ := json.Marshal(map[string]any{
				"hhLen": in.HHLen, "ownLen": in.OwnLen, "email": in.Email, "telegram": in.Telegram,
				"passSet": in.PassSet, "hash": in.Hash, "invalid": err != nil,
				"nHH": h.HouseholdName, "nOwn": h.OwnerName, "nMail": h.OwnerEmail,
			})
			return tearhost.Raw(b), nil
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r struct {
				HHLen    int    `json:"hhLen"`
				OwnLen   int    `json:"ownLen"`
				Email    string `json:"email"`
				Telegram int64  `json:"telegram"`
				PassSet  bool   `json:"passSet"`
				Hash     string `json:"hash"`
				Invalid  bool   `json:"invalid"`
				NH       string `json:"nHH"`
				NOwn     string `json:"nOwn"`
				NMail    string `json:"nMail"`
			}
			if err := json.Unmarshal(reply, &r); err != nil {
				return err
			}
			wantInvalid := r.HHLen < 1 || r.HHLen > 120 || r.OwnLen < 1 || r.OwnLen > 120 || r.Telegram < 0 || (r.PassSet && r.Hash == "")
			mail := strings.ToLower(strings.TrimSpace(r.Email))
			plain := false
			if !strings.Contains(mail, "<") && !strings.Contains(mail, " ") {
				at := strings.LastIndex(mail, "@")
				if at > 0 && strings.Contains(mail[at+1:], ".") && !strings.HasSuffix(mail, ".") && len(mail) <= 254 {
					plain = true
				}
			}
			if !plain {
				wantInvalid = true
			}
			if r.Invalid != wantInvalid {
				return tearhost.Assert("normalize-boundaries", fmt.Sprintf("invalid=%v want %v (hh=%d own=%d mail=%q tg=%d ps=%v hash=%q)", r.Invalid, wantInvalid, r.HHLen, r.OwnLen, r.Email, r.Telegram, r.PassSet, r.Hash))
			}
			if !r.Invalid {
				if r.NMail != mail {
					return tearhost.Assert("normalize-email-lowercased", "email not normalized")
				}
				if len([]rune(r.NH)) != r.HHLen {
					return tearhost.Assert("normalize-names-trimmed", "household name changed")
				}
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}
