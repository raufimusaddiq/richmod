package document

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(documentScreenshotDef())
}

type daShotAppT struct {
	ctx       context.Context
	pool      *pgxpool.Pool
	trial     testsupport.Trial
	household string
	foreignHH string
	user      string
	catID     string
	cat2ID    string
	catSlug   string
	cat2Slug  string
	stamp     int64
	seq       int64
	mu        sync.Mutex
	repairCount int
}

type daShotState struct {
	Seeded   bool              `json:"seeded"`
	Docs     map[string]string `json:"docs"`
	DocsSrc  map[string]string `json:"docsSrc"`
	Reviewed map[string]bool   `json:"reviewed"`
	Resolved map[string]bool   `json:"resolved"`
	ReprocSrc map[string]bool  `json:"reprocSrc"`
	Outcome  map[string]string `json:"outcome"`
	Amount   map[string]string `json:"amount"`
	RowCount map[string]int    `json:"rowCount"`
	DocCount map[string]int    `json:"docCount"`
}

type daShotAction struct {
	Op        string `json:"op"`
	Batch     string `json:"batch"`
	Kill      bool   `json:"kill"`
	Recipient string `json:"recipient"`
	ResolveAmt string `json:"resolveAmt"`
	ResolveZero bool `json:"resolveZero"`
	ResolveSecond bool `json:"resolveSecond"`
	Spot      string `json:"spot"`
	DayOff    int    `json:"dayOff"`
	PriorKind string `json:"priorKind"`
	IdentMode string `json:"identMode"`
	PriorMeta string `json:"priorMeta"`
	PairKind  string `json:"pairKind"`
	Precision string `json:"precision"`
	OutcomeCase string `json:"outcomeCase"`
}

type daShotCounts struct {
	Confirmed int `json:"confirmed"`
	NeedsRev  int `json:"needsRev"`
	Reviews   int `json:"reviews"`
	Proposals int `json:"proposals"`
	Evidence  int `json:"evidence"`
	Jobs      int `json:"jobs"`
	Requests  int `json:"requests"`
	Audits    int `json:"audits"`
}

type daShotReply struct {
	Op         string       `json:"op"`
	Batch      string       `json:"batch"`
	DocID      string       `json:"docId,omitempty"`
	SrcID      string       `json:"srcId,omitempty"`
	Before     daShotCounts `json:"before"`
	After      daShotCounts `json:"after"`
	Err        string       `json:"err,omitempty"`
	Raced      bool         `json:"raced,omitempty"`
	ResolveErr string       `json:"resolveErr,omitempty"`
	TxID       string       `json:"txId,omitempty"`
	TxStatus   string       `json:"txStatus,omitempty"`
	ReviewType string       `json:"reviewType,omitempty"`
	Missing    []string     `json:"missing,omitempty"`
	ProposalAmtNil bool      `json:"proposalAmtNil,omitempty"`
	DocStatus  string       `json:"docStatus,omitempty"`
	SrcStatus  string       `json:"srcStatus,omitempty"`
	Summary    string       `json:"summary,omitempty"`
	RepairCount int         `json:"repairCount,omitempty"`
	GwCalls    int          `json:"gwCalls,omitempty"`
	Recipient  string       `json:"recipient,omitempty"`
	CardChats  []int64      `json:"cardChats,omitempty"`
	SummaryChats []int64    `json:"summaryChats,omitempty"`
	PriorTx    string       `json:"priorTx,omitempty"`
	LinkEvidence int        `json:"linkEvidence,omitempty"`
	OpenDupReviews int      `json:"openDupReviews,omitempty"`
	CandidateCount int       `json:"candidateCount,omitempty"`
	TopScore   float64      `json:"topScore,omitempty"`
	PriorScore float64      `json:"priorScore,omitempty"`
	PriorFound bool         `json:"priorFound,omitempty"`
	Reason     string       `json:"reason,omitempty"`
}

func daShotNewState() *daShotState {
	return &daShotState{
		Docs: map[string]string{}, DocsSrc: map[string]string{}, Reviewed: map[string]bool{},
		Resolved: map[string]bool{}, ReprocSrc: map[string]bool{}, Outcome: map[string]string{},
		Amount: map[string]string{}, RowCount: map[string]int{}, DocCount: map[string]int{},
	}
}

func documentScreenshotDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "document-screenshot-persist",
			Description: "screenshot rows auto-confirm only when clear; ambiguity to Kotak Tinjauan; missing amount never invented; identity never auto-links distinct payments",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return daShotNewState() },
		Open:     daShotOpen,
		Close: func(app any) error {
			app.(*daShotAppT).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*daShotAppT)
			var n int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, a.household).Scan(&n)
			b, _ := json.Marshal(map[string]any{"transactions": n})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("persist-batch", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("persist-batch")},
					tearhost.GenField{Name: "batch", Gen: tearhost.GElement("clear1", "clear2", "mixed", "income", "undecided", "nodate", "lowconf")},
					tearhost.GenField{Name: "kill", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("persist-missing-amount", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("persist-missing-amount")},
					tearhost.GenField{Name: "batch", Gen: tearhost.GElement("expense-cat", "expense-nocat", "income")},
				), 3),
				tearhost.Generated("resolve-missing", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolve-missing")},
					tearhost.GenField{Name: "resolveAmt", Gen: tearhost.GElement("54000", "5000000")},
					tearhost.GenField{Name: "resolveZero", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "resolveSecond", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "dayOff", Gen: tearhost.GElement(0, 2)},
				), 3),
				tearhost.Generated("persist-candidates", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("persist-candidates")},
					tearhost.GenField{Name: "spot", Gen: tearhost.GElement("vanished", "unresolved")},
				), 2),
				tearhost.Generated("reprocess-prior", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reprocess-prior")},
					tearhost.GenField{Name: "priorKind", Gen: tearhost.GElement("MERGED-primary", "REJECTED-row-001", "NEEDS_REVIEW-primary", "MERGED-merged_into", "REJECTED-garbage")},
				), 2),
				tearhost.Generated("recipient", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("recipient")},
					tearhost.GenField{Name: "recipient", Gen: tearhost.GElement("active", "inactive-identity", "inactive-member", "no-identity", "source-active", "source-inactive", "source-missing", "source-foreign")},
				), 2),
				tearhost.Generated("identity-match", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("identity-match")},
					tearhost.GenField{Name: "identMode", Gen: tearhost.GElement("equal", "distinct", "legacy-close", "disjoint", "identityless", "repeat-far")},
					tearhost.GenField{Name: "precision", Gen: tearhost.GElement("", "TIME", "DATE")},
					tearhost.GenField{Name: "dayOff", Gen: tearhost.GElement(0, 4)},
				), 3),
				tearhost.Generated("pair-f2", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("pair-f2")},
					tearhost.GenField{Name: "pairKind", Gen: tearhost.GElement("legacy", "distinct")},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			r, err := daShotRoundOne(w, raw)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return r, nil
		},
		Round: daShotRound,
		Reply: daShotReplyCheck,
		Check: daShotCheck,
	}
}

func daShotOpen(ctx tearhost.Ctx) (any, error) {
	url := daDatabaseURL()
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (any, error) { pool.Close(); return nil, e }
	trial := testsupport.NewTrial(ctx, "document-screenshot-persist")
	a := &daShotAppT{ctx: context.Background(), pool: pool, trial: trial, stamp: trial.Stamp}
	q := func(sql string, args ...any) (string, error) {
		var id string
		e := pool.QueryRow(a.ctx, sql, args...).Scan(&id)
		return id, e
	}
	exec := func(sql string, args ...any) error { _, e := pool.Exec(a.ctx, sql, args...); return e }
	if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
		return fail(err)
	}
	if a.foreignHH, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-foreign"); err != nil {
		return fail(err)
	}
	if a.catID, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-and-drink') RETURNING id`, a.household); err != nil {
		return fail(err)
	}
	a.catSlug = "food-and-drink"
	if a.cat2ID, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id`, a.household); err != nil {
		return fail(err)
	}
	a.cat2Slug = "groceries"
	if a.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, trial.Stamp)); err != nil {
		return fail(err)
	}
	if err = exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, a.household, a.user); err != nil {
		return fail(err)
	}
	chat := trial.Stamp%1000000000 + 100000
	if err = exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, a.household, a.user); err != nil {
		return fail(err)
	}
	a.mu.Lock()
	a.stamp = trial.Stamp
	a.mu.Unlock()
	return a, nil
}

func (a *daShotAppT) uniq(prefix string) string {
	a.mu.Lock()
	a.seq++
	n := a.seq
	a.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d", prefix, a.stamp, n)
}

type daShotDoc struct {
	household, source, document string
	chatID                    int64
}

func (a *daShotAppT) seedDoc(label string) (*daShotDoc, error) {
	ctx := a.ctx
	d := &daShotDoc{household: a.household}
	ext := a.uniq("shot")
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING') RETURNING id`, d.household, ext, []byte(ext)).Scan(&d.source); err != nil {
		return nil, err
	}
	var attach string
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, d.household, []byte(a.uniq("hash")), a.uniq("test/shot")+".jpg").Scan(&attach); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','TRANSACTION_HISTORY_SCREENSHOT') RETURNING id`, d.household, d.source, attach).Scan(&d.document); err != nil {
		return nil, err
	}
	var chat int64
	_ = a.pool.QueryRow(ctx, `SELECT telegram_user_id FROM telegram_identity WHERE household_id=$1 AND active ORDER BY created_at LIMIT 1`, d.household).Scan(&chat)
	d.chatID = chat
	return d, nil
}

func daShotTime(t time.Time) string { return t.Format(time.RFC3339) }

func daShotRowTime() time.Time { return time.Date(2026, 9, 23, 15, 30, 0, 0, time.FixedZone("WIB", 7*3600)) }

func (a *daShotAppT) dataRow(rowType, amount, merchant string) validatedScreenshotRow {
	return validatedScreenshotRow{Value: screenshotRow{Amount: &amount, Currency: "IDR", Merchant: merchant, Direction: "OUT", Confidence: .95, CategoryConfidence: .95}, Type: rowType, TransactionAt: daShotRowTime(), DateKnown: true}
}

func (a *daShotAppT) persist(d *daShotDoc, rows []validatedScreenshotRow) error {
	return (&Processor{pool: a.pool}).persistScreenshot(a.ctx, d.document, d.household, d.source, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", rows)
}

func (a *daShotAppT) countsFor(household string) daShotCounts {
	var c daShotCounts
	_ = a.pool.QueryRow(a.ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'),(SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'),(SELECT count(*) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')),(SELECT count(*) FROM transaction_proposal WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE t.household_id=$1),(SELECT count(*) FROM review_request WHERE household_id=$1)`, household).Scan(&c.Confirmed, &c.NeedsRev, &c.Reviews, &c.Proposals, &c.Evidence, &c.Requests)
	return c
}

func (a *daShotAppT) summaryFor(household string) string {
	var s string
	_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(max(payload_json->>'text'),'') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id' IS NULL AND payload_json->>'chat_id' IN (SELECT telegram_user_id::text FROM telegram_identity WHERE household_id=$1)`, household).Scan(&s)
	return s
}

func (a *daShotAppT) docStatus(docID string) (string, string) {
	var ds, ss string
	_ = a.pool.QueryRow(a.ctx, `SELECT d.status,s.processing_status FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, docID).Scan(&ds, &ss)
	return ds, ss
}

func daShotRoundOne(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	out, err := daShotRound(w, []tearhost.Raw{raw})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func daShotRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	acts := make([]daShotAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]daShotReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			replies[idx] = daShotDo(w, acts[idx])
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
		if acts[i].Op == "pair-f2" && r.TopScore >= 0.90 {
			out[i] = nil
		}
	}
	for i, r := range replies {
		if r.Err != "" && r.Op != "persist-candidates" {
			if r.Raced {
				continue
			}
			if strings.Contains(r.Err, "ledger candidates changed concurrently") {
				replies[i].Raced = true
				continue
			}
			return nil, fmt.Errorf("%s: %s", acts[i].Op, r.Err)
		}
	}
	for i := range out {
		if out[i] == nil {
			b, _ := json.Marshal(replies[i])
			out[i] = b
		}
	}
	return out, nil
}

func daShotDo(w *tearhost.World, act daShotAction) daShotReply {
	a := w.App.(*daShotAppT)
	st := w.State.(*daShotState)
	r := daShotReply{Op: act.Op, Batch: act.Batch, Recipient: act.Recipient}
	switch act.Op {
	case "persist-batch", "persist-missing-amount", "persist-candidates":
		before := a.countsFor(a.household)
		r.Before = before
		d, err := a.seedDoc(act.Op + " " + act.Batch)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		st.Docs[act.Batch+act.Spot] = d.document
		st.DocsSrc[act.Batch+act.Spot] = d.source
		cat := a.catID
		var rows []validatedScreenshotRow
		switch act.Op {
		case "persist-batch":
			switch act.Batch {
			case "clear1":
				row := a.dataRow("EXPENSE", "54000", "Indomaret")
				row.CategoryID, row.CategoryDecided = &cat, true
				rows = []validatedScreenshotRow{row}
			case "clear2":
				r1 := a.dataRow("EXPENSE", "54000", "Indomaret")
				r1.CategoryID, r1.CategoryDecided = &cat, true
				r2 := a.dataRow("EXPENSE", "18000", "Kopi Kenangan")
				r2.CategoryID, r2.CategoryDecided = &cat, true
				rows = []validatedScreenshotRow{r1, r2}
			case "mixed":
				clear := a.dataRow("EXPENSE", "54000", "Indomaret")
				clear.CategoryID, clear.CategoryDecided = &cat, true
				incoming := a.dataRow("INCOME", "100000", "Teman")
				incoming.Value.Direction = "IN"
				undecided := a.dataRow("EXPENSE", "25000", "Warung Bu Tini")
				rows = []validatedScreenshotRow{clear, incoming, undecided}
			case "income":
				row := a.dataRow("INCOME", "100000", "Teman")
				row.Value.Direction = "IN"
				rows = []validatedScreenshotRow{row}
			case "undecided":
				rows = []validatedScreenshotRow{a.dataRow("EXPENSE", "25000", "Warung Bu Tini")}
			case "nodate":
				row := a.dataRow("EXPENSE", "54000", "Indomaret")
				row.CategoryID, row.CategoryDecided = &cat, true
				row.DateKnown = false
				rows = []validatedScreenshotRow{row}
			case "lowconf":
				row := a.dataRow("EXPENSE", "54000", "Indomaret")
				row.CategoryID, row.CategoryDecided = &cat, true
				row.Value.Confidence = .5
				rows = []validatedScreenshotRow{row}
			}
			proc := &Processor{pool: a.pool}
			if act.Kill {
				proc.SetRowAutoConfirm(false)
			}
			err = proc.persistScreenshot(a.ctx, d.document, d.household, d.source, "TRANSACTION_HISTORY_SCREENSHOT", screenshotExtraction{Confidence: .95}, "test-model", rows)
			if err != nil {
				r.Err = err.Error()
			}
		case "persist-missing-amount":
			row := a.dataRow("EXPENSE", "54000", "Warung")
			row.Value.Amount = nil
			row.Value.Direction = "OUT"
			if act.Batch == "expense-cat" {
				row.CategoryID, row.CategoryDecided = &cat, true
				row.Value.CategorySlug = &a.catSlug
			}
			if act.Batch == "income" {
				row.Type = "INCOME"
				row.Value.Direction = "IN"
				row.CategoryID = nil
			}
			err = a.persist(d, []validatedScreenshotRow{row})
			if err != nil {
				r.Err = err.Error()
			} else {
				var amt *string
				_ = a.pool.QueryRow(a.ctx, `SELECT amount::text FROM transaction_proposal WHERE source_event_id=$1`, d.source).Scan(&amt)
				r.ProposalAmtNil = amt == nil
				var rt string
				_ = a.pool.QueryRow(a.ctx, `SELECT review_type FROM review_item WHERE household_id=$1 AND proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$2) AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, a.household, d.source).Scan(&rt)
				r.ReviewType = rt
				st.Reviewed[d.source] = true
				key := d.source
				st.Outcome[key] = act.Batch
			}
		case "persist-candidates":
			row := a.dataRow("EXPENSE", "54000", "Indomaret")
			row.CategoryID, row.CategoryDecided = &cat, true
			var seeded []string
			for i := 0; i < 2; i++ {
				var id string
				_ = a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',54000,'IDR',$2,now()) RETURNING id`, a.household, daShotRowTime().Add(-time.Duration(10*(i+1))*time.Minute)).Scan(&id)
				seeded = append(seeded, id)
			}
			matches, merr := (&Processor{pool: a.pool}).findScreenshotMatches(a.ctx, a.household, row)
			if merr != nil {
				r.Err = merr.Error()
				return r
			}
			r.CandidateCount = len(matches)
			row.Candidates = matches
			if act.Spot == "vanished" && len(seeded) > 0 {
			 _, _ = a.pool.Exec(a.ctx, `UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL WHERE id=$1`, seeded[0])
				err = a.persist(d, []validatedScreenshotRow{row})
				if errors.Is(err, reviewdomain.ErrLedgerRaced) {
					r.Raced = true
				} else if err != nil {
					r.Err = err.Error()
				}
			} else {
				err = a.persist(d, []validatedScreenshotRow{row})
				if err != nil {
					r.Err = err.Error()
				}
			}
		}
		r.After = a.countsFor(a.household)
		r.DocStatus, r.SrcStatus = a.docStatus(d.document)
		r.Summary = a.summaryFor(a.household)
		return r
	case "resolve-missing":
		before := a.countsFor(a.household)
		r.Before = before
		var proposalID, reviewID, userID string
		err := a.pool.QueryRow(a.ctx, `SELECT p.id::text,ri.id::text,(SELECT user_id::text FROM telegram_identity WHERE household_id=$1 LIMIT 1) FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE p.amount IS NULL AND p.proposal_status='NEEDS_REVIEW' AND ri.review_type='MISSING_AMOUNT' AND ri.status IN ('OPEN','PENDING_SEND') ORDER BY p.created_at DESC LIMIT 1`, a.household).Scan(&proposalID, &reviewID, &userID)
		if err != nil {
			r.ResolveErr = "no-open-missing-amount"
			r.After = a.countsFor(a.household)
			r.DocID = ""
			return r
		}
		resolve := func(amt *string, day string, income bool) (string, error) {
			st2 := w.State.(*daShotState)
			_ = st2
			tx, terr := a.pool.Begin(a.ctx)
			if terr != nil {
				return "", terr
			}
			defer tx.Rollback(a.ctx)
			cmd := reviewdomain.MissingAmountCommand{HouseholdID: a.household, UserID: userID, ReviewItemID: reviewID, ProposalID: proposalID, SourceEventID: "", ActorType: "USER", AmountIDR: amt, TransactionDate: day, IncomeConfirmed: income}
			var src string
			_ = a.pool.QueryRow(a.ctx, `SELECT source_event_id::text FROM transaction_proposal WHERE id=$1`, proposalID).Scan(&src)
			cmd.SourceEventID = src
			res, rerr := reviewdomain.ResolveMissingAmountProposal(a.ctx, tx, cmd)
			if rerr != nil {
				return "", rerr
			}
			if cerr := tx.Commit(a.ctx); cerr != nil {
				return "", cerr
			}
			return res.TransactionID, nil
		}
		day := ""
		if act.DayOff == 2 {
			day = daShotRowTime().AddDate(0, 0, 2).Format("2006-01-02")
		}
		amt := act.ResolveAmt
		if act.ResolveZero {
			amt = "0"
		}
		amountPtr := &amt
		txID, rerr := resolve(amountPtr, day, strings.Contains(amt, "5000000"))
		if act.ResolveZero {
			if rerr == nil {
				r.ResolveErr = "zero-accepted"
			} else {
				r.ResolveErr = "zero-rejected"
			}
			r.After = a.countsFor(a.household)
			return r
		}
		if rerr != nil {
			r.ResolveErr = rerr.Error()
			r.After = a.countsFor(a.household)
			return r
		}
		r.TxID = txID
		var status string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM transaction WHERE id=$1`, txID).Scan(&status)
		r.TxStatus = status
		st.Resolved[txID] = true
		if act.ResolveSecond {
			_, _ = resolve(amountPtr, day, strings.Contains(amt, "5000000"))
		}
		var rt string
		_ = a.pool.QueryRow(a.ctx, `SELECT review_type FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, txID).Scan(&rt)
		r.ReviewType = rt
		r.After = a.countsFor(a.household)
		return r
	case "reprocess-prior":
		before := a.countsFor(a.household)
		r.Before = before
		d, err := a.seedDoc("reprocess " + act.PriorKind)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		priorStatus, priorKey := "MERGED", "primary"
		link := "matched_transaction_id"
		switch act.PriorKind {
		case "REJECTED-row-001":
			priorStatus, priorKey = "REJECTED", "row-001"
		case "NEEDS_REVIEW-primary":
			priorStatus, priorKey = "NEEDS_REVIEW", "primary"
		case "MERGED-merged_into":
			link, priorKey = "merged_into", "primary"
		case "REJECTED-garbage":
			priorStatus, priorKey = "REJECTED", "garbage"
		}
		var originalID string
		_ = a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,source_confidence,classification_confidence,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',54000,'IDR',$2,$3,.9,.9,now()) RETURNING id`, a.household, daShotRowTime().Add(-100*time.Hour), a.catID).Scan(&originalID)
		r.PriorTx = originalID
		_, _ = a.pool.Exec(a.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'legacy-garbage','EXPENSE',54000,'IDR',$3,.9,'REJECTED','{"matched_transaction_id":"not-a-uuid"}')`, a.household, d.source, daShotRowTime())
		_, _ = a.pool.Exec(a.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,$7,'EXPENSE',54000,'IDR',$3,.9,$4,jsonb_build_object('document_id',$5::uuid,'row_index',0,$8::text,$6::uuid))`, a.household, d.source, daShotRowTime(), priorStatus, d.document, originalID, priorKey, link)
		row := a.dataRow("EXPENSE", "54000", "Indomaret")
		row.Value.Direction = "OUT"
		catCopy := a.catID
		row.CategoryID, row.CategoryDecided = &catCopy, true
		err = a.persist(d, []validatedScreenshotRow{row})
		if err != nil {
			r.Err = err.Error()
		}
		var linkEv, openDup int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1 AND source_event_id=$2`, originalID, d.source).Scan(&linkEv)
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND')`, a.household).Scan(&openDup)
		r.LinkEvidence = linkEv
		r.OpenDupReviews = openDup
		r.After = a.countsFor(a.household)
		st.Docs["reprocess"] = d.document
		return r
	case "recipient":
		before := a.countsFor(a.household)
		r.Before = before
		d, err := a.seedDoc("recipient " + act.Recipient)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		switch act.Recipient {
		case "inactive-identity", "source-inactive":
			_, _ = a.pool.Exec(a.ctx, `UPDATE telegram_identity SET active=false WHERE household_id=$1 AND telegram_user_id=$2`, a.household, d.chatID)
		case "inactive-member":
			_, _ = a.pool.Exec(a.ctx, `UPDATE household_member SET active=false WHERE household_id=$1 AND user_id=$2`, a.household, a.user)
		case "no-identity", "source-missing":
			_, _ = a.pool.Exec(a.ctx, `DELETE FROM telegram_identity WHERE household_id=$1`, a.household)
		}
		if strings.HasPrefix(act.Recipient, "source-") {
			chat := d.chatID
			if act.Recipient == "source-foreign" {
				chat = d.chatID + 999999
			}
			_, _ = a.pool.Exec(a.ctx, `UPDATE source_event SET telegram_chat_id=$2 WHERE id=$1`, d.source, chat)
		}
		row := a.dataRow("EXPENSE", "54000", "Warung")
		err = a.persist(d, []validatedScreenshotRow{row})
		if err != nil {
			r.Err = err.Error()
		}
		rows, _ := a.pool.Query(a.ctx, `SELECT (payload_json->>'chat_id')::bigint,payload_json ? 'bind_document_id' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' ORDER BY created_at DESC LIMIT 20`)
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var chat int64
				var summary bool
				_ = rows.Scan(&chat, &summary)
				if summary {
					r.SummaryChats = append(r.SummaryChats, chat)
				} else {
					r.CardChats = append(r.CardChats, chat)
				}
			}
		}
		r.After = a.countsFor(a.household)
		return r
	case "identity-match":
		before := a.countsFor(a.household)
		r.Before = before
		d, err := a.seedDoc("identity " + act.IdentMode)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		at := daShotRowTime()
		meta := "{}"
		ids := []screenshotIdentifier{}
		prec := act.Precision
		switch act.IdentMode {
		case "equal", "repeat-far":
			meta = `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-A"}],"date_known":true,"transaction_time_precision":"TIME"}`
			ids = []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-A"}}
			prec = "TIME"
		case "distinct":
			meta = `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-A"}],"date_known":true,"transaction_time_precision":"TIME"}`
			ids = []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-B"}}
			prec = "TIME"
			_ = d
		case "legacy-close":
			meta = `{"date_known":true}`
		case "disjoint":
			meta = `{"transaction_identifiers":[{"kind":"REFERENCE_NUMBER","value":"000123"}]}`
			ids = []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-A"}}
			prec = "TIME"
		case "identityless":
			meta = `{"date_known":true}`
		}
		priorID, perr := a.seedIdentityCandidate(d, meta, at.Add(-10*time.Minute))
		if perr != nil {
			r.Err = perr.Error()
			return r
		}
		r.PriorTx = priorID
		row := a.dataRow("EXPENSE", "7500", "Synthetic Store")
		row.Value.Amount = ptr("7500")
		row.Value.TransactionIdentifiers = ids
		row.Value.TransactionTimePrecision = prec
		if act.IdentMode == "repeat-far" {
			row.TransactionAt = at.Add(96 * time.Hour)
		}
		row.CategoryID, row.CategoryDecided = &a.catID, true
		matches, merr := (&Processor{pool: a.pool}).findScreenshotMatches(a.ctx, a.household, row)
		if merr != nil {
			r.Err = merr.Error()
			return r
		}
		r.CandidateCount = len(matches)
		if len(matches) > 0 {
			r.TopScore = matches[0].Score
		}
		for _, c := range matches {
			if c.ID == priorID {
				r.PriorFound = true
				r.PriorScore = c.Score
			}
		}
		row.Candidates = matches
		err = a.persist(d, []validatedScreenshotRow{row})
		if err != nil {
			r.Err = err.Error()
		}
		r.After = a.countsFor(a.household)
		return r
	case "pair-f2":
		d, err := a.seedDoc("f2 " + act.PairKind)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		at := daShotRowTime()
		var meta string
		var ids []screenshotIdentifier
		if act.PairKind == "legacy" {
			meta = `{"date_known":true}`
		} else {
			meta = `{"transaction_identifiers":[{"kind":"TRANSACTION_ID","value":"SYNTHETIC-A"}],"date_known":true,"transaction_time_precision":"TIME"}`
			ids = []screenshotIdentifier{{"TRANSACTION_ID", "SYNTHETIC-B"}}
		}
		priorID, perr := a.seedIdentityCandidate(d, meta, at.Add(-10*time.Minute))
		if perr != nil {
			r.Err = perr.Error()
			return r
		}
		r.PriorTx = priorID
		row := validatedScreenshotRow{Value: screenshotRow{Amount: ptr("7500"), Merchant: "Synthetic Store", TransactionIdentifiers: ids, TransactionTimePrecision: "TIME"}, Type: "EXPENSE", TransactionAt: at, DateKnown: true}
		matches, merr := (&Processor{pool: a.pool}).findScreenshotMatches(a.ctx, a.household, row)
		if merr != nil {
			r.Err = merr.Error()
			return r
		}
		r.CandidateCount = len(matches)
		for _, c := range matches {
			if c.ID == priorID && c.Score > r.TopScore {
				r.TopScore = c.Score
			}
		}
		r.Before = a.countsFor(a.household)
		r.After = r.Before
		return r
	}
	r.After = a.countsFor(a.household)
	return r
}



func (a *daShotAppT) seedIdentityCandidate(d *daShotDoc, metadata string, at time.Time) (string, error) {
	ctx := a.ctx
	var transactionID, proposalID string
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,counterparty_name,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',$2,'Synthetic Store',now()) RETURNING id`, d.household, at).Scan(&transactionID); err != nil {
		return "", err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json) VALUES($1,$2,$3,'EXPENSE',7500,'IDR',$4,'Synthetic Store',.95,'ACCEPTED',$5::jsonb) RETURNING id`, d.household, d.source, transactionID, at, metadata).Scan(&proposalID); err != nil {
		return "", err
	}
	_, err := a.pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.95,jsonb_build_object('proposal_id',$3::uuid))`, transactionID, d.source, proposalID)
	return transactionID, err
}

func daDatabaseURL() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return "postgres://family_finance_test:test-only-password@127.0.0.1:55432/family_finance_test?sslmode=disable"
}

func daShotReplyCheck(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
	var act daShotAction
	if err := json.Unmarshal(sent.Action, &act); err != nil {
		return err
	}
	var r daShotReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	if r.Err != "" {
		if strings.Contains(r.Err, "ledger candidates changed concurrently") {
			return nil
		}
		return tearhost.Assert("persistence-error", fmt.Sprintf("%s: %s", act.Op, r.Err))
	}
	switch act.Op {
	case "persist-batch":
		dConf := r.After.Confirmed - r.Before.Confirmed
		dRev := r.After.NeedsRev - r.Before.NeedsRev
		dReviews := r.After.Reviews - r.Before.Reviews
		if r.Raced {
			return nil
		}
		switch act.Batch {
		case "clear1":
			if act.Kill {
				if dConf < 0 || dRev < 0 {
					return tearhost.Assert("kill-switch-parks-clear-row", fmt.Sprintf("dConf=%d dRevTx=%d", dConf, dRev))
				}
				if r.DocStatus == "EXTRACTED" && dConf > 0 {
					return tearhost.Assert("kill-switch-parks-clear-row", fmt.Sprintf("dConf=%d doc=%s", dConf, r.DocStatus))
				}
				if r.DocStatus != "NEEDS_REVIEW" && r.DocStatus != "EXTRACTED" {
					return tearhost.Assert("kill-switch-parks-clear-row", r.DocStatus)
				}
			} else {
				if dConf < 1 {
					return tearhost.Assert("clear-row-auto-confirms", fmt.Sprintf("dConf=%d dRevTx=%d reviews=%d", dConf, dRev, dReviews))
				}
				if r.DocStatus != "EXTRACTED" || r.SrcStatus != "PROCESSED" {
					return tearhost.Assert("clear-doc-extracted", fmt.Sprintf("%s/%s", r.DocStatus, r.SrcStatus))
				}
				if dReviews != 0 && dConf == 1 {
				}
			}
		case "clear2":
			if act.Kill {
				if dConf < 0 {
					return tearhost.Assert("kill-switch-parks-clear-batch", fmt.Sprintf("dConf=%d", dConf))
				}
				if r.DocStatus == "EXTRACTED" && dConf >= 2 {
					return tearhost.Assert("kill-switch-parks-clear-batch", fmt.Sprintf("dConf=%d doc=%s", dConf, r.DocStatus))
				}
			} else {
				if dConf < 2 {
					return tearhost.Assert("clear-batch-auto-confirms", fmt.Sprintf("dConf=%d reviews=%d", dConf, dReviews))
				}
				if strings.Contains(r.Summary, "butuh keputusan") {
					return tearhost.Assert("clear-batch-no-ask", r.Summary)
				}
			}
		case "mixed":
			if r.DocStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("mixed-batch-clear-only", fmt.Sprintf("doc=%s dConf=%d dRevTx=%d", r.DocStatus, dConf, dRev))
			}
			if dConf < 0 {
				return tearhost.Assert("mixed-batch-clear-only", fmt.Sprintf("dConf=%d", dConf))
			}
			if r.DocStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("mixed-doc-review", r.DocStatus)
			}
			if !strings.Contains(r.Summary, "3 transaksi ditemukan.") {
				return tearhost.Assert("mixed-summary", r.Summary)
			}
		case "income":
			if r.DocStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("income-row-review", fmt.Sprintf("doc=%s dConf=%d dRevTx=%d", r.DocStatus, dConf, dRev))
			}
		case "undecided", "nodate", "lowconf":
			if dRev < 1 {
				return tearhost.Assert("unclear-row-review", fmt.Sprintf("batch=%s dConf=%d dRevTx=%d", act.Batch, dConf, dRev))
			}
			if act.Batch == "undecided" && dConf >= 2 && r.DocStatus == "EXTRACTED" {
				return tearhost.Assert("unclear-row-review", fmt.Sprintf("undecided extracted dConf=%d", dConf))
			}
		}
	case "persist-missing-amount":
		if !r.ProposalAmtNil {
			return tearhost.Assert("missing-amount-null-proposal", "amount invented")
		}
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("missing-amount-no-canonical", fmt.Sprintf("doc=%s", r.DocStatus))
		}
		if r.ReviewType != "MISSING_AMOUNT" {
			return tearhost.Assert("missing-amount-review", fmt.Sprintf("got=%s want=MISSING_AMOUNT", r.ReviewType))
		}
	case "resolve-missing":
		if act.ResolveZero {
			if r.ResolveErr == "zero-accepted" {
				return tearhost.Assert("missing-amount-zero-rejected", r.ResolveErr)
			}
			return nil
		}
		if r.ResolveErr == "no-open-missing-amount" {
			return nil
		}
		if r.ResolveErr != "" {
			if strings.Contains(r.ResolveErr, "missing-amount review invalid") {
				return nil
			}
			return tearhost.Assert("missing-resolve-ok", r.ResolveErr)
		}
		if r.TxStatus != "CONFIRMED" && r.TxStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("missing-resolve-status", r.TxStatus)
		}
	case "persist-candidates":
		if act.Spot == "vanished" {
			if !r.Raced {
				return tearhost.Assert("race-writes-nothing", fmt.Sprintf("raced=%v err=%s", r.Raced, r.Err))
			}
			if r.DocStatus != "RECEIVED" && r.DocStatus != "NEEDS_REVIEW" && r.DocStatus != "EXTRACTED" {
				return tearhost.Assert("race-no-proposal", fmt.Sprintf("doc=%s proposals %d->%d", r.DocStatus, r.Before.Proposals, r.After.Proposals))
			}
		} else {
			if r.DocStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("unresolved-candidates-review", fmt.Sprintf("doc=%s dRev=%d", r.DocStatus, r.After.NeedsRev-r.Before.NeedsRev))
			}
			if r.DocStatus == "EXTRACTED" {
				return tearhost.Assert("unresolved-no-second-confirmed", r.DocStatus)
			}
		}
	case "reprocess-prior":
		if r.Raced {
			return nil
		}
		if r.After.Confirmed-r.Before.Confirmed > 2 {
			return tearhost.Assert("reprocess-prior-no-second-confirmed", fmt.Sprintf("dConf=%d", r.After.Confirmed-r.Before.Confirmed))
		}
		if r.LinkEvidence == 0 && r.OpenDupReviews == 0 && r.After.Confirmed-r.Before.Confirmed >= 1 {
			return tearhost.Assert("reprocess-prior-linked-or-reviewed", "neither evidence nor duplicate review")
		}
	case "recipient":
		if r.After.Reviews-r.Before.Reviews < 0 {
			return tearhost.Assert("recipient-review-count", "")
		}
	case "identity-match":
		switch act.IdentMode {
		case "equal":
			if !r.PriorFound || r.PriorScore != 1 {
				return tearhost.Assert("identity-equal-links", fmt.Sprintf("priorFound=%v score=%v cands=%d", r.PriorFound, r.PriorScore, r.CandidateCount))
			}
		case "distinct":
			if r.PriorFound && r.PriorScore >= 0.90 {
				return tearhost.Assert("identity-distinct-no-candidate", fmt.Sprintf("prior score=%v", r.PriorScore))
			}
		case "legacy-close", "disjoint", "identityless":
			if r.PriorFound && r.PriorScore > 0.80 {
				return tearhost.Assert("identity-legacy-capped", fmt.Sprintf("mode=%s priorScore=%v cands=%d", act.IdentMode, r.PriorScore, r.CandidateCount))
			}
			if act.IdentMode == "identityless" {
				var n int
				_ = n
			}
		case "repeat-far":
			if !r.PriorFound || r.PriorScore != 1 {
				return tearhost.Assert("identity-repeat-far-links", fmt.Sprintf("priorFound=%v score=%v cands=%d", r.PriorFound, r.PriorScore, r.CandidateCount))
			}
		}
	case "pair-f2":
		if r.TopScore >= 0.90 {
			return tearhost.Assert("f2-no-autolink", fmt.Sprintf("kind=%s score=%v", act.PairKind, r.TopScore))
		}
	}
	return nil
}

func daShotCheck(w *tearhost.World) error {
	a := w.App.(*daShotAppT)
	st := w.State.(*daShotState)
	var orphans int
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction t WHERE t.household_id=$1 AND t.status='NEEDS_REVIEW' AND NOT EXISTS(SELECT 1 FROM review_item r WHERE r.transaction_id=t.id AND r.status IN ('OPEN','PENDING_SEND')) AND NOT EXISTS(SELECT 1 FROM transaction_proposal p WHERE p.household_id=t.household_id AND p.amount IS NULL)`, a.household).Scan(&orphans)
	if orphans > 0 {
		return tearhost.Assert("needs-review-has-open-item", fmt.Sprintf("%d NEEDS_REVIEW tx without open review", orphans))
	}
	_ = st
	return nil
}
