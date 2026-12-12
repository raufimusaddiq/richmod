package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type lmApp struct {
	pool      *pgxpool.Pool
	h         *Handler
	principal auth.Principal
	household string
	mu        sync.Mutex
	ids       []string
}

type lmState struct {
	Amount map[string]string `json:"amount"`
	Voided map[string]bool   `json:"voided"`
}

type lmAction struct {
	Op     string `json:"op"`
	Tx     int    `json:"tx"`
	Amount string `json:"amount"`
	Token  string `json:"token"`
	Text   string `json:"text"`
}

type lmReply struct {
	Op     string `json:"op"`
	ID     string `json:"id,omitempty"`
	Status int    `json:"status"`
	Code   string `json:"code,omitempty"`
	Amount string `json:"amount,omitempty"`
	Token  string `json:"token,omitempty"`
}

var lmCanonicalAmount = regexp.MustCompile(`^[1-9][0-9]*$`)

var lmAmounts = []any{"1", "25000", "9223372036854775807", "9223372036854775808", "99999999999999999999", "0", "-5", "1.5", "01", " 7"}

func init() {
	RegisterTear(ledgerModelDef())
}

func ledgerModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "ledger-model",
			Description: "create, edit and void hand-entered transactions, two calls at a time",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &lmState{Amount: map[string]string{}, Voided: map[string]bool{}} },
		Open:     lmOpen,
		Close: func(app any) error {
			app.(*lmApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*lmApp)
			a.mu.Lock()
			defer a.mu.Unlock()
			b, _ := json.Marshal(map[string]any{"transactions": len(a.ids)})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			a := w.App.(*lmApp)
			a.mu.Lock()
			n := len(a.ids)
			a.mu.Unlock()
			choices := []tearhost.Choice{
				tearhost.Generated("create", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("create")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement(lmAmounts...)},
				), 3),
			}
			if n == 0 {
				return choices, nil
			}
			tx := tearhost.GInt(0, int64(n-1))
			choices = append(choices,
				tearhost.Generated("edit-amount", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("edit-amount")},
					tearhost.GenField{Name: "tx", Gen: tx},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement(lmAmounts...)},
					tearhost.GenField{Name: "token", Gen: tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst("fresh")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("stale")})},
				), 4),
				tearhost.Generated("edit-desc", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("edit-desc")},
					tearhost.GenField{Name: "tx", Gen: tx},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Makan", "Bensin", "  Kopi  ")},
				), 2),
				tearhost.Generated("void", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("void")},
					tearhost.GenField{Name: "tx", Gen: tx},
				), 2),
			)
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := lmRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: lmRound,
		Check: lmCheck,
	}
}

func lmOpen(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "ledger-model")
	var household, user string
	if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household).Scan(&household); err != nil {
		pool.Close()
		return nil, err
	}
	if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Model','unused') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, time.Now().UnixNano())).Scan(&user); err != nil {
		pool.Close()
		return nil, err
	}
	return &lmApp{
		pool:      pool,
		h:         NewHandler(pool),
		principal: auth.Principal{UserID: user, HouseholdID: household, HasHousehold: true},
		household: household,
	}, nil
}

func (a *lmApp) id(i int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i >= len(a.ids) {
		return ""
	}
	return a.ids[i]
}

func (a *lmApp) token(id string) string {
	var updated time.Time
	if err := a.pool.QueryRow(context.Background(), `SELECT updated_at FROM transaction WHERE id=$1`, id).Scan(&updated); err != nil {
		return ""
	}
	return updated.Format(time.RFC3339Nano)
}

func (a *lmApp) serve(method, path, id, body, ifMatch string, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != "" {
		r.SetPathValue("id", id)
	}
	if ifMatch != "" {
		r.Header.Set("If-Match", ifMatch)
	}
	r = r.WithContext(auth.ContextWithPrincipal(r.Context(), a.principal))
	rec := httptest.NewRecorder()
	handle(rec, r)
	return rec
}

func lmRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*lmApp)
	acts := make([]lmAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
		if acts[i].Op == "edit-amount" || acts[i].Op == "edit-desc" {
			if acts[i].Token == "stale" {
				acts[i].Token = "2001-01-01T00:00:00Z"
			} else {
				acts[i].Token = a.token(a.id(acts[i].Tx))
			}
		}
	}
	replies := make([]lmReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = lmDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	if err := lmJudge(w.State.(*lmState), acts, replies); err != nil {
		return nil, err
	}
	if err := lmNoLostUpdate(a, acts, replies); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func lmDo(a *lmApp, act lmAction) lmReply {
	code := func(rec *httptest.ResponseRecorder) string {
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		s, _ := body["code"].(string)
		return s
	}
	switch act.Op {
	case "create":
		body, _ := json.Marshal(map[string]any{"type": "EXPENSE", "amount": act.Amount, "description": "Model"})
		rec := a.serve(http.MethodPost, "/api/v1/transactions", "", string(body), "", a.h.CreateManualTransaction)
		reply := lmReply{Op: act.Op, Status: rec.Code, Amount: act.Amount}
		if rec.Code == http.StatusCreated {
			var created struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &created)
			reply.ID = created.ID
			a.mu.Lock()
			a.ids = append(a.ids, created.ID)
			a.mu.Unlock()
		}
		return reply
	case "edit-amount", "edit-desc":
		id := a.id(act.Tx)
		fields := map[string]any{"amount": act.Amount}
		if act.Op == "edit-desc" {
			fields = map[string]any{"description": act.Text}
		}
		body, _ := json.Marshal(fields)
		rec := a.serve(http.MethodPatch, "/api/v1/transactions/"+id, id, string(body), act.Token, a.h.EditTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec), Amount: act.Amount, Token: act.Token}
	case "void":
		id := a.id(act.Tx)
		rec := a.serve(http.MethodPost, "/api/v1/transactions/"+id+"/void", id, "", "", a.h.VoidTransaction)
		return lmReply{Op: act.Op, ID: id, Status: rec.Code, Code: code(rec)}
	}
	return lmReply{Op: act.Op, Status: -1}
}

func lmJudge(st *lmState, acts []lmAction, replies []lmReply) error {
	for i, r := range replies {
		act := acts[i]
		switch r.Op {
		case "create":
			valid := lmCanonicalAmount.MatchString(act.Amount)
			if valid && len(act.Amount) > 20 && r.Status == http.StatusInternalServerError {
				return tearhost.KnownBug("amount-over-numeric-20-is-500")
			}
			if valid && r.Status != http.StatusCreated {
				return tearhost.Assert("create-accepts-valid-amount", fmt.Sprintf("amount %q got %d", act.Amount, r.Status))
			}
			if !valid && r.Status != http.StatusBadRequest {
				return tearhost.Assert("create-rejects-invalid-amount", fmt.Sprintf("amount %q got %d", act.Amount, r.Status))
			}
			if r.Status == http.StatusCreated {
				st.Amount[r.ID] = act.Amount
			}
		case "edit-amount", "edit-desc":
			if r.Op == "edit-amount" && len(strings.TrimSpace(act.Amount)) > 20 && r.Status == http.StatusInternalServerError {
				return tearhost.KnownBug("amount-over-numeric-20-is-500")
			}
			if r.Status >= 500 {
				return tearhost.Assert("edit-no-5xx", fmt.Sprintf("%s got %d code=%s", r.Op, r.Status, r.Code))
			}
			if act.Token == "2001-01-01T00:00:00Z" && r.Status == http.StatusOK {
				return tearhost.Assert("stale-edit-refused", "an edit with a stale If-Match succeeded")
			}
			if r.Op == "edit-amount" && r.Status == http.StatusOK && !lmCanonicalAmount.MatchString(strings.TrimSpace(act.Amount)) {
				return tearhost.Assert("edit-rejects-invalid-amount", fmt.Sprintf("amount %q accepted", act.Amount))
			}
			if r.Status == http.StatusOK {
				if r.Op == "edit-amount" {
					st.Amount[r.ID] = strings.TrimSpace(act.Amount)
				}
			}
		case "void":
			if r.Status >= 500 {
				return tearhost.Assert("void-no-5xx", fmt.Sprintf("void got %d", r.Status))
			}
			if r.Status == http.StatusNoContent {
				if st.Voided[r.ID] {
					return tearhost.Assert("void-once", "a voided transaction was voided again: "+r.ID)
				}
				st.Voided[r.ID] = true
			}
		}
	}
	return nil
}

func lmNoLostUpdate(a *lmApp, acts []lmAction, replies []lmReply) error {
	byKey := map[string][]int{}
	for i, r := range replies {
		if (r.Op == "edit-amount" || r.Op == "edit-desc") && r.Status == http.StatusOK {
			byKey[r.ID+"|"+acts[i].Token] = append(byKey[r.ID+"|"+acts[i].Token], i)
		}
	}
	for _, idx := range byKey {
		if len(idx) < 2 {
			continue
		}
		id := replies[idx[0]].ID
		var amount, description string
		if err := a.pool.QueryRow(context.Background(), `SELECT amount::text,COALESCE(description,'') FROM transaction WHERE id=$1`, id).Scan(&amount, &description); err != nil {
			return err
		}
		amountWriters, descWriters := 0, 0
		for _, i := range idx {
			if acts[i].Op == "edit-amount" {
				amountWriters++
			} else {
				descWriters++
			}
		}
		for _, i := range idx {
			act := acts[i]
			if act.Op == "edit-amount" && amountWriters == 1 && amount != strings.TrimSpace(act.Amount) {
				return tearhost.Assert("no-lost-update", fmt.Sprintf("both edits with one If-Match returned 200 but amount %s is lost (row has %s) on %s", strings.TrimSpace(act.Amount), amount, id))
			}
			if act.Op == "edit-desc" && descWriters == 1 && description != strings.TrimSpace(act.Text) {
				return tearhost.Assert("no-lost-update", fmt.Sprintf("both edits with one If-Match returned 200 but description %q is lost (row has %q) on %s", strings.TrimSpace(act.Text), description, id))
			}
		}
	}
	return nil
}

func lmCheck(w *tearhost.World) error {
	a := w.App.(*lmApp)
	st := w.State.(*lmState)
	ctx := context.Background()
	rows, err := a.pool.Query(ctx, `SELECT t.id,t.amount::text,t.status,t.voided_at IS NOT NULL,t.confirmed_at IS NOT NULL,
		(SELECT count(*) FROM transaction_evidence e WHERE e.transaction_id=t.id),
		(SELECT count(*) FROM audit_log l WHERE l.entity_type='transaction' AND l.entity_id=t.id AND l.action='VOIDED')
		FROM transaction t WHERE t.household_id=$1`, a.household)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var id, amount, status string
		var voidedAt, confirmedAt bool
		var evidence, voidAudits int
		if err := rows.Scan(&id, &amount, &status, &voidedAt, &confirmedAt, &evidence, &voidAudits); err != nil {
			return err
		}
		seen++
		want, known := st.Amount[id]
		if !known {
			return tearhost.Assert("no-phantom-transaction", "a transaction exists that no create accepted: "+id)
		}
		if amount != want {
			return tearhost.Mismatch("amount-exact", want, amount)
		}
		if st.Voided[id] != (status == "VOIDED") {
			return tearhost.Assert("status-follows-void", fmt.Sprintf("%s status=%s voided-reply=%v", id, status, st.Voided[id]))
		}
		if status == "VOIDED" && (!voidedAt || confirmedAt) {
			return tearhost.Assert("voided-timestamps", fmt.Sprintf("%s voided_at=%v confirmed_at=%v", id, voidedAt, confirmedAt))
		}
		if status == "CONFIRMED" && (voidedAt || !confirmedAt) {
			return tearhost.Assert("confirmed-timestamps", fmt.Sprintf("%s voided_at=%v confirmed_at=%v", id, voidedAt, confirmedAt))
		}
		if evidence < 1 {
			return tearhost.Assert("evidence-kept", id+" has no evidence")
		}
		wantAudits := 0
		if status == "VOIDED" {
			wantAudits = 1
		}
		if voidAudits != wantAudits {
			return tearhost.Mismatch("void-audited-once", wantAudits, voidAudits)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if seen != len(st.Amount) {
		return tearhost.Mismatch("transaction-count", len(st.Amount), seen)
	}
	return nil
}
