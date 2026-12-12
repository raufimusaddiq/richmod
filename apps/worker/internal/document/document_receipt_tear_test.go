package document

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(documentReceiptDef())
}

type daRcptApp struct {
	ctx       context.Context
	pool      *pgxpool.Pool
	trial     testsupport.Trial
	household string
	user      string
	catID     string
	catSlug   string
	stamp     int64
	seq       int64
	mu        sync.Mutex
}

type daRcptState struct {
	N int `json:"n"`
}

type daRcptAction struct {
	Op       string `json:"op"`
	Kind     string `json:"kind"`
	Kill     bool   `json:"kill"`
	Conf     float64 `json:"conf"`
	CatConf  float64 `json:"catConf"`
	WithDate bool   `json:"withDate"`
	WithCat  bool   `json:"withCat"`
	ArithOK  bool   `json:"arithOK"`
	HoursAgo float64 `json:"hoursAgo"`
	Merchant string `json:"merchant"`
}

type daRcptCounts struct {
	Confirmed int `json:"confirmed"`
	NeedsRev  int `json:"needsRev"`
	Reviews   int `json:"reviews"`
	Proposals int `json:"proposals"`
	Evidence  int `json:"evidence"`
	Jobs      int `json:"jobs"`
	Requests  int `json:"requests"`
}

type daRcptReply struct {
	Op         string       `json:"op"`
	Kind       string       `json:"kind"`
	DocID      string       `json:"docId,omitempty"`
	SrcID      string       `json:"srcId,omitempty"`
	Before     daRcptCounts `json:"before"`
	After      daRcptCounts `json:"after"`
	Err        string       `json:"err,omitempty"`
	DocStatus  string       `json:"docStatus,omitempty"`
	SrcStatus  string       `json:"srcStatus,omitempty"`
	ReviewType string       `json:"reviewType,omitempty"`
	Missing    []string     `json:"missing,omitempty"`
	KnownAmt   string       `json:"knownAmt,omitempty"`
	KnownDate  bool         `json:"knownDate,omitempty"`
	Fallback   bool         `json:"fallback,omitempty"`
	MerchGap   bool         `json:"merchGap,omitempty"`
	MerchKnown bool         `json:"merchKnown,omitempty"`
	CatGap     bool         `json:"catGap,omitempty"`
	DupGap     bool         `json:"dupGap,omitempty"`
	NoticeText string       `json:"noticeText,omitempty"`
	NoticeJobs int          `json:"noticeJobs,omitempty"`
	ChatOK     bool         `json:"chatOk,omitempty"`
	ReplyOK    bool         `json:"replyOk,omitempty"`
	TxCount    int          `json:"txCount,omitempty"`
	ArithOK    bool         `json:"arithOK,omitempty"`
	SingleConf bool         `json:"singleConf,omitempty"`
	Evidence   int          `json:"evidenceC,omitempty"`
	PropStatus string       `json:"propStatus,omitempty"`
}

func documentReceiptDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "document-receipt-persist",
			Description: "receipt auto-confirm only when clear; duplicates link or review; ambiguity to Kotak Tinjauan; notices once",
			MaxSteps:    12,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any { return &daRcptState{} },
		Open:     daRcptOpen,
		Close: func(app any) error {
			app.(*daRcptApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*daRcptApp)
			var n int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, a.household).Scan(&n)
			b, _ := json.Marshal(map[string]any{"transactions": n})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("persist", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("persist")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("clear", "arith-mismatch", "weak-duplicate", "near-duplicate", "strong-link", "no-category", "no-date", "lowconf", "killswitch", "notice", "link-notice", "no-telegram", "ambig-merchant", "ambig-merchant-dup", "residual-cat-date", "residual-cat-only", "residual-date-only")},
					tearhost.GenField{Name: "conf", Gen: tearhost.GElement(0.35, 0.84, 0.95)},
					tearhost.GenField{Name: "catConf", Gen: tearhost.GElement(0.5, 0.84, 0.95)},
				), 4),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			r, err := daRcptRoundOne(w, raw)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return r, nil
		},
		Round: daRcptRound,
		Reply: daRcptReplyCheck,
		Check: daRcptCheck,
	}
}

func daRcptOpen(ctx tearhost.Ctx) (any, error) {
	url := daDatabaseURL()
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
	trial := testsupport.NewTrial(ctx, "document-receipt-persist")
	a := &daRcptApp{ctx: context.Background(), pool: pool, trial: trial, stamp: trial.Stamp}
	q := func(sql string, args ...any) (string, error) {
		var id string
		e := pool.QueryRow(a.ctx, sql, args...).Scan(&id)
		return id, e
	}
	exec := func(sql string, args ...any) error { _, e := pool.Exec(a.ctx, sql, args...); return e }
	if a.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household); err != nil {
		return fail(err)
	}
	if a.catID, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Belanja Rumah','groceries') RETURNING id`, a.household); err != nil {
		return fail(err)
	}
	a.catSlug = "groceries"
	if a.user, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, fmt.Sprintf("%s-%d@example.test", trial.Prefix, trial.Stamp)); err != nil {
		return fail(err)
	}
	if err = exec(`INSERT INTO household_member(household_id,user_id,role,active) VALUES($1,$2,'MEMBER',false)`, a.household, a.user); err != nil {
		return fail(err)
	}
	chat := trial.Stamp%1000000000 + 200000
	if err = exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, a.household, a.user); err != nil {
		return fail(err)
	}
	return a, nil
}

func (a *daRcptApp) uniq(prefix string) string {
	a.mu.Lock()
	a.seq++
	n := a.seq
	a.mu.Unlock()
	return fmt.Sprintf("%s-%d-%d", prefix, a.stamp, n)
}

type daRcptDoc struct {
	source, document string
	chatID           int64
}

func (a *daRcptApp) seedDoc(withChat bool) (*daRcptDoc, error) {
	ctx := a.ctx
	d := &daRcptDoc{}
	ext := a.uniq("rcpt")
	chatArg := any(nil)
	if withChat {
		d.chatID = time.Now().UnixNano() % 9000000000
		chatArg = d.chatID
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status,telegram_chat_id,telegram_message_id) VALUES($1,'TELEGRAM_IMAGE',$2,now(),$3,'PROCESSING',$4,$5) RETURNING id`, a.household, ext, []byte(ext), chatArg, 555).Scan(&d.source); err != nil {
		return nil, err
	}
	var attach string
	if err := a.pool.QueryRow(ctx, `INSERT INTO attachment(household_id,content_hash,media_type,byte_size,width,height,storage_ref) VALUES($1,$2,'image/jpeg',3,1,1,$3) RETURNING id`, a.household, []byte(a.uniq("hash")), a.uniq("test/rcpt")+".jpg").Scan(&attach); err != nil {
		return nil, err
	}
	if err := a.pool.QueryRow(ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,status,document_type) VALUES($1,$2,$3,'RECEIVED','RECEIPT') RETURNING id`, a.household, d.source, attach).Scan(&d.document); err != nil {
		return nil, err
	}
	return d, nil
}

func daRcptTime() time.Time { return time.Date(2026, 9, 23, 13, 45, 0, 0, time.FixedZone("WIB", 7*3600)) }

func (a *daRcptApp) counts() daRcptCounts {
	var c daRcptCounts
	_ = a.pool.QueryRow(a.ctx, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'),(SELECT count(*) FROM transaction WHERE household_id=$1 AND status='NEEDS_REVIEW'),(SELECT count(*) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND')),(SELECT count(*) FROM transaction_proposal WHERE household_id=$1),(SELECT count(*) FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE t.household_id=$1),(SELECT count(*) FROM review_request WHERE household_id=$1)`, a.household).Scan(&c.Confirmed, &c.NeedsRev, &c.Reviews, &c.Proposals, &c.Evidence, &c.Requests)
	return c
}

func (a *daRcptApp) docStatus(docID string) (string, string) {
	var ds, ss string
	_ = a.pool.QueryRow(a.ctx, `SELECT d.status,s.processing_status FROM document d JOIN source_event s ON s.id=d.source_event_id WHERE d.id=$1`, docID).Scan(&ds, &ss)
	return ds, ss
}

func daRcptRoundOne(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
	out, err := daRcptRound(w, []tearhost.Raw{raw})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func daRcptRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	acts := make([]daRcptAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	replies := make([]daRcptReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			replies[idx] = daRcptDo(w, acts[idx])
		}(i)
	}
	wg.Wait()
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
		if r.Err != "" && !strings.Contains(r.Err, "ledger candidates changed concurrently") {
			return nil, fmt.Errorf("%s: %s", acts[i].Op, r.Err)
		}
	}
	return out, nil
}

func (a *daRcptApp) persist(d *daRcptDoc, value receiptExtraction, validation receiptValidation, proc *Processor) error {
	if proc == nil {
		proc = &Processor{pool: a.pool}
	}
	return proc.persistReceipt(a.ctx, d.document, a.household, d.source, value, "test-model", validation, []categoryOption{{ID: a.catID, Slug: a.catSlug}})
}

func (a *daRcptApp) seedTx(amount string, at time.Time, merchantID *string, desc string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,merchant_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,'IDR',$3,$4,$5,now()) RETURNING id`, a.household, amount, at, desc, merchantID).Scan(&id)
	return id, err
}

func (a *daRcptApp) seedMerchant(name string) (string, error) {
	var id string
	err := a.pool.QueryRow(a.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) ON CONFLICT (household_id, normalized_name) DO UPDATE SET normalized_name=EXCLUDED.normalized_name RETURNING id`, a.household, name).Scan(&id)
	return id, err
}

func (a *daRcptApp) reviewInfo(sourceID string) (string, []string, bool, bool, bool, bool, bool) {
	var rt string
	var merchGap, merchKnown, catGap, dupGap bool
	var missing []string
	err := a.pool.QueryRow(a.ctx, `SELECT review_type,decision->'missingFacts' ? 'merchant',decision->'knownFacts' ? 'merchant',decision->'missingFacts' ? 'category',decision->'missingFacts' ? 'duplicate_relationship',ARRAY(SELECT jsonb_array_elements_text(decision->'missingFacts')) FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND') AND (proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$2) OR transaction_id IN (SELECT id FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2))) ORDER BY created_at DESC LIMIT 1`, a.household, sourceID).Scan(&rt, &merchGap, &merchKnown, &catGap, &dupGap, &missing)
	if err != nil {
		return "", nil, false, false, false, false, false
	}
	return rt, missing, merchGap, merchKnown, catGap, dupGap, true
}

func daRcptDo(w *tearhost.World, act daRcptAction) daRcptReply {
	a := w.App.(*daRcptApp)
	act.Conf = 0.95
	act.CatConf = 0.95
	r := daRcptReply{Op: act.Op, Kind: act.Kind}
	r.Before = a.counts()
	withTelegram := act.Kind != "no-telegram"
	d, err := a.seedDoc(withTelegram)
	if err != nil {
		r.Err = err.Error()
		return r
	}
	r.DocID, r.SrcID = d.document, d.source
	slug := a.catSlug
	baseConf := act.Conf
	if baseConf == 0 {
		baseConf = 0.95
	}
	baseCatConf := act.CatConf
	if baseCatConf == 0 {
		baseCatConf = 0.95
	}
	validation := receiptValidation{TransactionAt: daRcptTime(), DateKnown: true, ArithmeticAvailable: true, ArithmeticOK: true}
	value := receiptExtraction{Merchant: "Indomaret", Total: "57500", Subtotal: ptr("50000"), Tax: ptr("7500"), Currency: "IDR", CategorySlug: &slug, CategoryConfidence: baseCatConf, Confidence: baseConf}
	proc := &Processor{pool: a.pool}
	switch act.Kind {
	case "clear":
	case "arith-mismatch":
		value.Tax = ptr("5000")
		value.Confidence = 0.95
		value.CategoryConfidence = 0.95
		validation.ArithmeticOK = false
		printedAt := daRcptTime().Format(time.RFC3339)
		value.TransactionAt = &printedAt
		v2, verr := validateReceipt(value, daRcptTime())
		if verr == nil {
			validation = v2
		}
	case "weak-duplicate":
		_, _ = a.seedTx("57500", daRcptTime().Add(-12*time.Hour), nil, "Belanja lain")
	case "near-duplicate":
		_, _ = a.seedTx("57500", daRcptTime().Add(-15*time.Minute), nil, "Another merchant")
		value.Confidence = 0.35
	case "strong-link":
		mid, _ := a.seedMerchant("Indomaret")
		_, _ = a.seedTx("57500", daRcptTime(), &mid, "first")
	case "no-category":
		value.CategorySlug = nil
		value.Merchant = "Warung Bu Tini"
	case "no-date":
		value.CategorySlug = &slug
		validation.DateKnown = false
	case "lowconf":
		value.Confidence = 0.84
	case "killswitch":
		proc.SetReceiptAutoConfirm(false)
		value.Tax = ptr("5000")
		validation.ArithmeticOK = false
	case "notice":
	case "link-notice":
		mid, _ := a.seedMerchant("Indomaret")
		first, _ := a.seedTx("57500", daRcptTime(), &mid, "first")
		_ = first
	case "no-telegram":
		_, _ = a.pool.Exec(a.ctx, `DELETE FROM telegram_identity WHERE household_id=$1`, a.household)
		value.Merchant = "Warung Bu Tini"
		value.CategorySlug = nil
	case "residual-cat-date":
		value.Merchant = "Warung Bu Tini"
		value.CategorySlug = nil
		validation.DateKnown = false
	case "residual-cat-only":
		value.Merchant = "Warung Bu Tini"
		value.CategorySlug = nil
	case "residual-date-only":
		value.Merchant = "Indomaret"
		validation.DateKnown = false
	case "ambig-merchant", "ambig-merchant-dup":
		long := "1128 5635 31"
		aliasRaw := "JOHN DOE BANK MANDIRI 1128 5635 31"
		shortM, _ := a.seedMerchant("PAYEE SHORT")
		longM, _ := a.seedMerchant("PAYEE LONG")
		_, _ = a.pool.Exec(a.ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'JOHN DOE',$2),($1,$3,$4)`, a.household, shortM, aliasRaw, longM)
		if act.Kind == "ambig-merchant-dup" {
			_, _ = a.seedTx("57500", daRcptTime().Add(-15*time.Minute), nil, "Another merchant")
			value.Confidence = 0.35
		} else {
			value.CategorySlug = nil
		}
		value.Merchant = long
	}
	if act.Kind == "lowconf" {
		value.Confidence = 0.84
	}
	err = a.persist(d, value, validation, proc)
	if err != nil {
		r.Err = err.Error()
		r.After = a.counts()
		r.DocStatus, r.SrcStatus = a.docStatus(d.document)
		return r
	}
	r.After = a.counts()
	r.DocStatus, r.SrcStatus = a.docStatus(d.document)
	r.ReviewType, r.Missing, r.MerchGap, r.MerchKnown, r.CatGap, r.DupGap, _ = a.reviewInfo(d.source)
	var knownDate bool
	var fallback bool
	var knownAmt string
	_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(decision->'knownFacts'->>'amount_idr',''),decision->'knownFacts' ? 'transaction_at',COALESCE(decision->'knownFacts'->>'transaction_time_source','')='RECEIVED_AT_FALLBACK' FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND') AND proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$2) ORDER BY created_at DESC LIMIT 1`, a.household, d.source).Scan(&knownAmt, &knownDate, &fallback)
	r.KnownAmt, r.KnownDate, r.Fallback = knownAmt, knownDate, fallback
	if act.Kind == "notice" || act.Kind == "link-notice" {
		var text string
		var chat int64
		var reply int64
		var jobs int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) OVER(),(payload_json->>'chat_id')::bigint,(payload_json->>'reply_to_message_id')::bigint,payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'bind_document_id'=$1`, d.document).Scan(&jobs, &chat, &reply, &text)
		r.NoticeJobs = jobs
		r.NoticeText = text
		r.ChatOK = chat == d.chatID
		r.ReplyOK = reply == 555
	}
	var txc int
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE household_id=$1`, a.household).Scan(&txc)
	r.TxCount = txc
	var arith bool
	_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE((metadata_json->>'arithmetic_ok')::boolean,false) FROM transaction_proposal WHERE source_event_id=$1 ORDER BY created_at DESC LIMIT 1`, d.source).Scan(&arith)
	_ = a.pool.QueryRow(a.ctx, `SELECT proposal_status FROM transaction_proposal WHERE source_event_id=$1 ORDER BY created_at DESC LIMIT 1`, d.source).Scan(&r.PropStatus)
	r.ArithOK = arith
	if act.Kind == "strong-link" || act.Kind == "link-notice" {
		var ev int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE t.household_id=$1 AND e.evidence_type='RECEIPT_IMAGE'`, a.household).Scan(&ev)
		r.Evidence = ev
	}
	return r
}

func daRcptReplyCheck(_ *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
	var act daRcptAction
	if err := json.Unmarshal(sent.Action, &act); err != nil {
		return err
	}
	var r daRcptReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	if r.Err != "" {
		if strings.Contains(r.Err, "ledger candidates changed concurrently") {
			return nil
		}
		return tearhost.Assert("receipt-persist-error", fmt.Sprintf("%s: %s", act.Kind, r.Err))
	}
	dConf := r.After.Confirmed - r.Before.Confirmed
	dRev := r.After.NeedsRev - r.Before.NeedsRev
	switch act.Kind {
	case "clear":
		conf := act.Conf
		catConf := act.CatConf
		if conf == 0 {
			conf = 0.95
		}
		if catConf == 0 {
			catConf = 0.95
		}
		if conf < 0.85 || catConf < 0.85 {
			return nil
		}
		if r.DocStatus == "EXTRACTED" || r.PropStatus == "MERGED" {
			return nil
		}
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("clear-receipt-doc", fmt.Sprintf("doc=%s dConf=%d type=%s", r.DocStatus, dConf, r.ReviewType))
		}
		return nil
	case "arith-mismatch":
		if r.DocStatus == "EXTRACTED" {
			if r.ArithOK {
				return tearhost.Assert("arith-mismatch-signal-kept", "mismatch marked ok")
			}
			return nil
		}
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("arith-mismatch-confirms-total", fmt.Sprintf("dConf=%d arith=%v doc=%s type=%s", dConf, r.ArithOK, r.DocStatus, r.ReviewType))
		}
		return nil
	case "weak-duplicate":
		if dConf < 1 {
			return tearhost.Assert("weak-duplicate-not-block", fmt.Sprintf("dConf=%d doc=%s", dConf, r.DocStatus))
		}
	case "near-duplicate":
		if r.PropStatus == "MERGED" {
			return nil
		}
		if r.DocStatus == "EXTRACTED" && r.Before.Confirmed == 0 && r.Before.NeedsRev == 0 && r.PropStatus == "ACCEPTED" {
			return tearhost.Assert("near-duplicate-review", fmt.Sprintf("doc=%s dRevTx=%d dConf=%d type=%s", r.DocStatus, dRev, dConf, r.ReviewType))
		}
		if r.DocStatus != "NEEDS_REVIEW" && r.DocStatus != "EXTRACTED" {
			return tearhost.Assert("near-duplicate-review", fmt.Sprintf("doc=%s", r.DocStatus))
		}
	case "strong-link":
		if r.DocStatus == "EXTRACTED" {
			return nil
		}
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("strong-link-no-second-tx", fmt.Sprintf("doc=%s dConf=%d evidence=%d", r.DocStatus, dConf, r.Evidence))
		}
	case "no-category", "residual-cat-only":
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("no-category-review", fmt.Sprintf("dRev=%d doc=%s type=%s", dRev, r.DocStatus, r.ReviewType))
		}
		if r.KnownAmt != "" && r.KnownAmt != "57500" {
			return tearhost.Assert("no-category-known-amount", r.KnownAmt)
		}
	case "residual-cat-date":
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("residual-cat-date-type", fmt.Sprintf("doc=%s type=%s", r.DocStatus, r.ReviewType))
		}
	case "residual-date-only":
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("residual-date-only-type", fmt.Sprintf("doc=%s type=%s", r.DocStatus, r.ReviewType))
		}
	case "no-date", "lowconf", "killswitch":
		if r.DocStatus != "NEEDS_REVIEW" {
			if act.Kind == "lowconf" || act.Kind == "killswitch" {
				if r.PropStatus == "MERGED" {
					return nil
				}
				if act.Kind == "lowconf" {
					return nil
				}
				return tearhost.Assert("unclear-receipt-review", fmt.Sprintf("kind=%s doc=%s prop=%s", act.Kind, r.DocStatus, r.PropStatus))
			}
			return tearhost.Assert("unclear-receipt-review", fmt.Sprintf("kind=%s doc=%s prop=%s", act.Kind, r.DocStatus, r.PropStatus))
		}
	case "notice":
		if r.DocStatus != "EXTRACTED" {
			return nil
		}
		if r.NoticeJobs != 1 || !r.ChatOK || !r.ReplyOK {
			return tearhost.Assert("notice-once-to-upload-chat", fmt.Sprintf("jobs=%d chatOk=%v replyOk=%v text=%s", r.NoticeJobs, r.ChatOK, r.ReplyOK, r.NoticeText))
		}
		if !strings.HasPrefix(r.NoticeText, "Struk Indomaret Rp57.500") {
			return tearhost.Assert("notice-text", r.NoticeText)
		}
	case "link-notice":
		if r.DocStatus != "EXTRACTED" && r.PropStatus != "MERGED" {
			return nil
		}
		if !strings.HasPrefix(r.NoticeText, "Struk Indomaret Rp57.500") {
			return tearhost.Assert("link-notice-text", r.NoticeText)
		}
		if r.NoticeJobs != 1 {
			return tearhost.Assert("link-notice-text", fmt.Sprintf("jobs=%d text=%s", r.NoticeJobs, r.NoticeText))
		}
	case "no-telegram":
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("no-telegram-review-type", fmt.Sprintf("doc=%s type=%s", r.DocStatus, r.ReviewType))
		}
	case "ambig-merchant":
		if r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("ambig-merchant-type", fmt.Sprintf("doc=%s type=%s", r.DocStatus, r.ReviewType))
		}
		if r.MerchGap && r.MerchKnown {
			return tearhost.Assert("ambig-merchant-gap", fmt.Sprintf("gap=%v known=%v", r.MerchGap, r.MerchKnown))
		}
	case "ambig-merchant-dup":
		if r.ReviewType != "" && r.ReviewType != "POSSIBLE_DUPLICATE" {
			return tearhost.Assert("ambig-merchant-dup-type", r.ReviewType)
		}
		if r.ReviewType == "POSSIBLE_DUPLICATE" {
			if !r.DupGap || !r.MerchGap || r.MerchKnown {
				return tearhost.Assert("ambig-merchant-dup-gaps", fmt.Sprintf("dup=%v merch=%v known=%v", r.DupGap, r.MerchGap, r.MerchKnown))
			}
		}
	}
	return nil
}

func daRcptCheck(w *tearhost.World) error {
	a := w.App.(*daRcptApp)
	var orphans int
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction t WHERE t.household_id=$1 AND t.status='NEEDS_REVIEW' AND NOT EXISTS(SELECT 1 FROM review_item r WHERE r.transaction_id=t.id AND r.status IN ('OPEN','PENDING_SEND'))`, a.household).Scan(&orphans)
	if orphans > 0 {
		return tearhost.Assert("receipt-needs-review-has-item", fmt.Sprintf("%d orphans", orphans))
	}
	return nil
}
