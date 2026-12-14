package document

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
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
	ctx         context.Context
	pool        *pgxpool.Pool
	trial       testsupport.Trial
	household   string
	foreignHH   string
	user        string
	catID       string
	cat2ID      string
	catSlug     string
	cat2Slug    string
	stamp       int64
	seq         int64
	mu          sync.Mutex
	repairCount int
}

type daShotState struct {
	Seeded    bool              `json:"seeded"`
	Docs      map[string]string `json:"docs"`
	DocsSrc   map[string]string `json:"docsSrc"`
	Reviewed  map[string]bool   `json:"reviewed"`
	Resolved  map[string]bool   `json:"resolved"`
	ReprocSrc map[string]bool   `json:"reprocSrc"`
	Outcome   map[string]string `json:"outcome"`
	Amount    map[string]string `json:"amount"`
	RowCount  map[string]int    `json:"rowCount"`
	DocCount  map[string]int    `json:"docCount"`
}

type daShotAction struct {
	Op            string `json:"op"`
	Batch         string `json:"batch"`
	Kill          bool   `json:"kill"`
	Recipient     string `json:"recipient"`
	ResolveAmt    string `json:"resolveAmt"`
	ResolveZero   bool   `json:"resolveZero"`
	ResolveSecond bool   `json:"resolveSecond"`
	Spot          string `json:"spot"`
	DayOff        int    `json:"dayOff"`
	PriorKind     string `json:"priorKind"`
	IdentMode     string `json:"identMode"`
	PriorMeta     string `json:"priorMeta"`
	PairKind      string `json:"pairKind"`
	Precision     string `json:"precision"`
	OutcomeCase   string `json:"outcomeCase"`
	Scenario      string `json:"scenario"`
	PriorType     string `json:"priorType"`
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
	Op                string       `json:"op"`
	Batch             string       `json:"batch"`
	DocID             string       `json:"docId,omitempty"`
	SrcID             string       `json:"srcId,omitempty"`
	Before            daShotCounts `json:"before"`
	After             daShotCounts `json:"after"`
	Err               string       `json:"err,omitempty"`
	Raced             bool         `json:"raced,omitempty"`
	ResolveErr        string       `json:"resolveErr,omitempty"`
	TxID              string       `json:"txId,omitempty"`
	TxStatus          string       `json:"txStatus,omitempty"`
	ReviewType        string       `json:"reviewType,omitempty"`
	Missing           []string     `json:"missing,omitempty"`
	ProposalAmtNil    bool         `json:"proposalAmtNil,omitempty"`
	DocStatus         string       `json:"docStatus,omitempty"`
	SrcStatus         string       `json:"srcStatus,omitempty"`
	Summary           string       `json:"summary,omitempty"`
	RepairCount       int          `json:"repairCount,omitempty"`
	GwCalls           int          `json:"gwCalls,omitempty"`
	Recipient         string       `json:"recipient,omitempty"`
	CardChats         []int64      `json:"cardChats,omitempty"`
	SummaryChats      []int64      `json:"summaryChats,omitempty"`
	PriorTx           string       `json:"priorTx,omitempty"`
	LinkEvidence      int          `json:"linkEvidence,omitempty"`
	OpenDupReviews    int          `json:"openDupReviews,omitempty"`
	CandidateCount    int          `json:"candidateCount,omitempty"`
	TopScore          float64      `json:"topScore,omitempty"`
	PriorScore        float64      `json:"priorScore,omitempty"`
	PriorFound        bool         `json:"priorFound,omitempty"`
	Reason            string       `json:"reason,omitempty"`
	DocConf           int          `json:"docConf,omitempty"`
	DocRevTx          int          `json:"docRevTx,omitempty"`
	DocRevOpen        int          `json:"docRevOpen,omitempty"`
	DocProp           int          `json:"docProp,omitempty"`
	DocAccepted       int          `json:"docAccepted,omitempty"`
	DocMerged         int          `json:"docMerged,omitempty"`
	DocNeedsRevProp   int          `json:"docNeedsRevProp,omitempty"`
	SummaryText       string       `json:"summaryText,omitempty"`
	ConfCat           string       `json:"confCat,omitempty"`
	ConfAmt           string       `json:"confAmt,omitempty"`
	ReviewTypes       string       `json:"reviewTypes,omitempty"`
	ResolveSecondErr  string       `json:"resolveSecondErr,omitempty"`
	ResolveTxAmt      string       `json:"resolveTxAmt,omitempty"`
	ResolveTxType     string       `json:"resolveTxType,omitempty"`
	ResolveTxCat      string       `json:"resolveTxCat,omitempty"`
	ResolveTxAt       string       `json:"resolveTxAt,omitempty"`
	ResolveHasMerchID bool         `json:"resolveHasMerchID,omitempty"`
	AfterDupReviews   int          `json:"afterDupReviews,omitempty"`
	AfterMerchReviews int          `json:"afterMerchReviews,omitempty"`
	AfterKnownCat     bool         `json:"afterKnownCat,omitempty"`
	AfterMerchGap     bool         `json:"afterMerchGap,omitempty"`
	AfterKnownMerch   bool         `json:"afterKnownMerch,omitempty"`
	AfterCatGap       bool         `json:"afterCatGap,omitempty"`
	CardChatsDoc      []int64      `json:"cardChatsDoc,omitempty"`
	SummaryChatsDoc   []int64      `json:"summaryChatsDoc,omitempty"`
	WantCardChats     []int64      `json:"wantCardChats,omitempty"`
	WantSummaryChats  []int64      `json:"wantSummaryChats,omitempty"`
	PriorCarried      bool         `json:"priorCarried,omitempty"`
	LinkedPrior       bool         `json:"linkedPrior,omitempty"`
	ForeignChat       int64        `json:"foreignChat,omitempty"`
	Reviews           int          `json:"reviewsDoc,omitempty"`
	Requests          int          `json:"requestsDoc,omitempty"`
	PrimaryChat       int64        `json:"primaryChat,omitempty"`
	FallbackChat      int64        `json:"fallbackChat,omitempty"`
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
					tearhost.GenField{Name: "scenario", Gen: tearhost.GElement("plain", "plain", "dup-merchant", "income-dup", "ignore")},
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
				tearhost.Generated("reprocess-missing", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reprocess-missing")},
					tearhost.GenField{Name: "priorType", Gen: tearhost.GElement("EXPENSE", "INCOME")},
				), 2),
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

func (a *daShotAppT) nextSeq() int64 {
	a.mu.Lock()
	a.seq++
	n := a.seq
	a.mu.Unlock()
	return n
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
	chatID                      int64
	fallbackChat                int64
	srcChat                     int64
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

func (a *daShotAppT) seedDocWithHH(mode string) (*daShotDoc, error) {
	ctx := a.ctx
	d := &daShotDoc{}
	q := func(sql string, args ...any) (string, error) {
		var id string
		e := a.pool.QueryRow(ctx, sql, args...).Scan(&id)
		return id, e
	}
	var err error
	if d.household, err = q(`INSERT INTO household(name) VALUES($1) RETURNING id`, a.uniq("hh-"+mode)); err != nil {
		return nil, err
	}
	var catID string
	if catID, err = q(`INSERT INTO category(household_id,name,slug) VALUES($1,'Makanan & Minuman','food-and-drink') RETURNING id`, d.household); err != nil {
		return nil, err
	}
	_ = catID
	var userID string
	if userID, err = q(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Owner','x') RETURNING id`, a.uniq("rcpt")+"@example.test"); err != nil {
		return nil, err
	}
	if _, err = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, d.household, userID); err != nil {
		return nil, err
	}
	chat := a.trial.Stamp%900000000 + 500000 + a.nextSeq()*7919
	d.chatID = chat
	if mode == "source-foreign" {
		var fchat int64
		_ = a.pool.QueryRow(ctx, `SELECT telegram_user_id FROM telegram_identity WHERE household_id=$1 LIMIT 1`, a.foreignHH).Scan(&fchat)
		if fchat == 0 {
			var fu string
			_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Foreign','x') RETURNING id`, a.uniq("foreign")+"@example.test").Scan(&fu)
			_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, a.foreignHH, fu)
			fchat = chat + 555555
			_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id,created_at) VALUES($1,$2,$3,now()-interval '1 day')`, fchat, a.foreignHH, fu)
		}
		d.srcChat = fchat
	}
	if _, err = a.pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, d.household, userID); err != nil {
		return nil, err
	}
	if mode == "inactive-identity" || mode == "source-inactive" {
		_, _ = a.pool.Exec(ctx, `UPDATE telegram_identity SET active=false WHERE household_id=$1`, d.household)
	}
	if mode == "inactive-member" {
		_, _ = a.pool.Exec(ctx, `UPDATE household_member SET active=false WHERE household_id=$1 AND user_id=$2`, d.household, userID)
	}
	if mode == "no-identity" || mode == "source-missing" {
		_, _ = a.pool.Exec(ctx, `DELETE FROM telegram_identity WHERE household_id=$1`, d.household)
	}
	ext := a.uniq("shotrcpt")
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
	if strings.HasPrefix(mode, "source-") {
		schat := chat
		if mode == "source-foreign" {
			schat = d.srcChat
		}
		if mode == "source-inactive" {
			schat = chat
		}
		_, _ = a.pool.Exec(ctx, `UPDATE source_event SET telegram_chat_id=$2 WHERE id=$1`, d.source, schat)
	}
	if strings.HasPrefix(mode, "source-") && mode != "source-foreign" {
		var fbUser string
		_ = a.pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Fallback','x') RETURNING id`, a.uniq("fb")+"@example.test").Scan(&fbUser)
		_, _ = a.pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, d.household, fbUser)
		fbChat := chat + 777000
		_, _ = a.pool.Exec(ctx, `INSERT INTO telegram_identity(household_id,user_id,telegram_user_id,created_at) VALUES($1,$2,$3,now()-interval '1 day')`, d.household, fbUser, fbChat)
		d.fallbackChat = fbChat
	}
	_ = userID
	return d, nil
}

func daShotTime(t time.Time) string { return t.Format(time.RFC3339) }

func daShotRowTime() time.Time {
	return time.Date(2026, 9, 23, 15, 30, 0, 0, time.FixedZone("WIB", 7*3600))
}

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

func (a *daShotAppT) docScope(r *daShotReply, d *daShotDoc) {
	var rts string
	if qerr := a.pool.QueryRow(a.ctx, `SELECT
		(SELECT count(*) FROM transaction t WHERE t.household_id=$2 AND t.status='CONFIRMED' AND EXISTS(SELECT 1 FROM transaction_evidence e WHERE e.transaction_id=t.id AND e.source_event_id=$1)),
		(SELECT count(*) FROM transaction t WHERE t.household_id=$2 AND t.status='NEEDS_REVIEW' AND EXISTS(SELECT 1 FROM transaction_evidence e WHERE e.transaction_id=t.id AND e.source_event_id=$1)),
		(SELECT count(*) FROM review_item WHERE household_id=$2 AND status IN ('OPEN','PENDING_SEND') AND (proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$1) OR transaction_id IN (SELECT id FROM transaction WHERE household_id=$2 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$1)) OR document_id::text=$3)),
		(SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1),
		(SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1 AND proposal_status='ACCEPTED'),
		(SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1 AND proposal_status='MERGED'),
		(SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1 AND proposal_status='NEEDS_REVIEW'),
		COALESCE(max(payload_json->>'text'),'') FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'bind_document_id'=$3`, d.source, d.household, d.document).Scan(&r.DocConf, &r.DocRevTx, &r.DocRevOpen, &r.DocProp, &r.DocAccepted, &r.DocMerged, &r.DocNeedsRevProp, &r.SummaryText); qerr != nil {
		r.Err = "docscope: " + qerr.Error()
	}
	_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(category_id::text,''),amount::text FROM transaction WHERE household_id=$1 AND status='CONFIRMED' AND EXISTS(SELECT 1 FROM transaction_evidence e WHERE e.transaction_id=transaction.id AND e.source_event_id=$2) ORDER BY created_at DESC LIMIT 1`, d.household, d.source).Scan(&r.ConfCat, &r.ConfAmt)
	_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(string_agg(DISTINCT review_type,',' ORDER BY review_type),'') FROM review_item WHERE household_id=$1 AND status IN ('OPEN','PENDING_SEND') AND (proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$2) OR transaction_id IN (SELECT id FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)))`, d.household, d.source).Scan(&rts)
	r.ReviewTypes = rts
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
			for i := range rows {
				if rows[i].Value.Amount != nil {
					n := 700000 + a.nextSeq()*1000 + int64(i*13)
					amt := fmt.Sprintf("%d", n)
					rows[i].Value.Amount = &amt
				}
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
		a.docScope(&r, d)
		return r
	case "resolve-missing":
		dupAmt := fmt.Sprintf("%d", 910000+a.nextSeq()*1000)
		d, err := a.seedDoc("resolve " + act.Scenario)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		row := a.dataRow("EXPENSE", "54000", "Warung")
		row.Value.Amount = nil
		row.Value.Direction = "OUT"
		if act.Scenario == "plain" && act.DayOff == 2 {
			row.DateKnown = false
		}
		if act.Scenario == "income-dup" {
			row.Type = "INCOME"
			row.Value.Direction = "IN"
			row.CategoryID = nil
		} else if act.Scenario != "dup-merchant" {
			catCopy := a.catID
			row.CategoryID, row.CategoryDecided = &catCopy, true
			row.Value.CategorySlug = &a.catSlug
		}
		if act.Scenario == "dup-merchant" {
			seqN := a.nextSeq()
			long := fmt.Sprintf("1128 %d 31", 5635000+seqN*10)
			aliasRaw := "JOHN DOE BANK MANDIRI " + long
			row.Value.Merchant = long
			catCopy := a.catID
			row.CategoryID, row.CategoryDecided = &catCopy, true
			row.Value.CategorySlug = &a.catSlug
			var shortM, longM string
			_ = a.pool.QueryRow(a.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE SHORT') RETURNING id`, a.household).Scan(&shortM)
			_ = a.pool.QueryRow(a.ctx, `INSERT INTO merchant(household_id,normalized_name) VALUES($1,'PAYEE LONG') RETURNING id`, a.household).Scan(&longM)
			_, _ = a.pool.Exec(a.ctx, `INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id) VALUES($1,'JOHN DOE',$2),($1,$3,$4)`, a.household, shortM, aliasRaw, longM)
		}
		if err := a.persist(d, []validatedScreenshotRow{row}); err != nil {
			r.Err = err.Error()
			return r
		}
		var proposalID, reviewID, userID string
		err = a.pool.QueryRow(a.ctx, `SELECT p.id::text,ri.id::text,(SELECT user_id::text FROM telegram_identity WHERE household_id=$1 LIMIT 1) FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE p.source_event_id=$2 AND ri.review_type='MISSING_AMOUNT' AND ri.status IN ('OPEN','PENDING_SEND')`, a.household, d.source).Scan(&proposalID, &reviewID, &userID)
		if err != nil {
			r.ResolveErr = "no-open-missing-amount"
			a.docScope(&r, d)
			return r
		}
		if act.Scenario == "dup-merchant" {
			var prior string
			_ = a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2,'IDR',now(),now()) RETURNING id`, a.household, dupAmt).Scan(&prior)
			_, _ = a.pool.Exec(a.ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{knownFacts,prior_match_transaction_ids}',jsonb_build_array($2::text)) WHERE id=$1`, reviewID, prior)
			r.PriorTx = prior
		}
		if act.Scenario == "income-dup" {
			amt0 := act.ResolveAmt
			_ = amt0
			_, _ = a.pool.Exec(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,source_confidence,classification_confidence,confirmed_at) VALUES($1,'INCOME','CONFIRMED',5000000,'IDR',$2,'Honor',.95,.95,now())`, a.household, daShotRowTime())
		}
		if act.Scenario == "ignore" {
			tx, terr := a.pool.Begin(a.ctx)
			if terr != nil {
				r.Err = terr.Error()
				return r
			}
			cerr := reviewdomain.IgnoreMissingAmountProposal(a.ctx, tx, reviewdomain.MissingAmountCommand{HouseholdID: a.household, UserID: userID, ReviewItemID: reviewID, ProposalID: proposalID, SourceEventID: d.source, ActorType: "USER"})
			if cerr != nil {
				_ = tx.Rollback(a.ctx)
				r.ResolveErr = cerr.Error()
				a.docScope(&r, d)
				return r
			}
			if cerr := tx.Commit(a.ctx); cerr != nil {
				r.Err = cerr.Error()
				return r
			}
			r.ResolveErr = "ignored-ok"
			var n int
			_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND EXISTS(SELECT 1 FROM transaction_evidence e WHERE e.transaction_id=transaction.id AND e.source_event_id=$2)`, a.household, d.source).Scan(&n)
			r.TxStatus = fmt.Sprintf("txs=%d", n)
			a.docScope(&r, d)
			return r
		}
		day := ""
		if act.DayOff == 2 {
			day = daShotRowTime().AddDate(0, 0, 2).Format("2006-01-02")
		}
		amt := act.ResolveAmt
		if act.Scenario == "income-dup" {
			amt = "5000000"
		}
		if act.Scenario == "dup-merchant" {
			amt = dupAmt
		}
		if act.Scenario == "plain" {
			amt = fmt.Sprintf("%d", 810000+a.nextSeq()*1000)
		}
		resolve := func(amount string) (string, string, error) {
			tx, terr := a.pool.Begin(a.ctx)
			if terr != nil {
				return "", "", terr
			}
			defer tx.Rollback(a.ctx)
			cmd := reviewdomain.MissingAmountCommand{HouseholdID: a.household, UserID: userID, ReviewItemID: reviewID, ProposalID: proposalID, SourceEventID: d.source, ActorType: "USER", AmountIDR: &amount, TransactionDate: day, IncomeConfirmed: act.Scenario == "income-dup" || strings.Contains(amount, "5000000")}
			res, rerr := reviewdomain.ResolveMissingAmountProposal(a.ctx, tx, cmd)
			if rerr != nil {
				return "", "", rerr
			}
			if cerr := tx.Commit(a.ctx); cerr != nil {
				return "", "", cerr
			}
			return res.TransactionID, "", nil
		}
		if act.ResolveZero {
			amt = "0"
		}
		txID, _, rerr := resolve(amt)
		if act.ResolveZero {
			if rerr == nil {
				r.ResolveErr = "zero-accepted"
			} else {
				r.ResolveErr = "zero-rejected"
			}
			a.docScope(&r, d)
			return r
		}
		if rerr != nil {
			r.ResolveErr = rerr.Error()
			a.docScope(&r, d)
			return r
		}
		r.TxID = txID
		var status, amtS, typ, catS string
		var merchID *string
		var atS string
		_ = a.pool.QueryRow(a.ctx, `SELECT status,amount::text,type,COALESCE(category_id::text,''),merchant_id::text,transaction_at::text FROM transaction WHERE id=$1`, txID).Scan(&status, &amtS, &typ, &catS, &merchID, &atS)
		r.ResolveTxAt = atS
		r.TxStatus = status
		r.ResolveTxAmt = amtS
		r.ResolveTxType = typ
		r.ResolveTxCat = catS
		r.ResolveHasMerchID = merchID != nil
		if act.ResolveSecond {
			_, _, err2 := resolve(amt)
			if err2 != nil {
				r.ResolveSecondErr = err2.Error()
			} else {
				r.ResolveSecondErr = "second-accepted"
			}
		}
		var missTxt, knownTxt string
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1::uuid AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND')`, txID).Scan(&r.AfterDupReviews)
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1::uuid AND review_type='UNKNOWN_MERCHANT' AND status IN ('OPEN','PENDING_SEND')`, txID).Scan(&r.AfterMerchReviews)
		_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(decision::jsonb->>'missingFacts',''),COALESCE(decision::jsonb->>'knownFacts','') FROM review_item WHERE transaction_id=$1::uuid AND review_type IN ('POSSIBLE_DUPLICATE','UNKNOWN_MERCHANT') AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, txID).Scan(&missTxt, &knownTxt)
		r.AfterMerchGap = strings.Contains(missTxt, "\"merchant\"")
		r.AfterKnownMerch = strings.Contains(knownTxt, "\"merchant\"")
		r.AfterKnownCat = strings.Contains(knownTxt, "\"category_id\"")
		r.AfterCatGap = strings.Contains(missTxt, "\"category\"")
		a.docScope(&r, d)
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
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND') AND (proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$2) OR transaction_id IN (SELECT id FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$2)))`, a.household, d.source).Scan(&openDup)
		var carried bool
		_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(bool_or(decision->'knownFacts'->'prior_match_transaction_ids' ? $2),false) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND (proposal_id IN (SELECT id FROM transaction_proposal WHERE source_event_id=$3) OR transaction_id IN (SELECT id FROM transaction WHERE household_id=$1 AND id IN (SELECT transaction_id FROM transaction_evidence WHERE source_event_id=$3)))`, a.household, originalID, d.source).Scan(&carried)
		r.PriorCarried = carried
		r.LinkedPrior = linkEv > 0
		r.LinkEvidence = linkEv
		r.OpenDupReviews = openDup
		r.After = a.countsFor(a.household)
		a.docScope(&r, d)
		st.Docs["reprocess"] = d.document
		return r
	case "reprocess-missing":
		d, err := a.seedDoc("reprocess missing " + act.PriorType)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		var originalID string
		_ = a.pool.QueryRow(a.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,source_confidence,classification_confidence,confirmed_at) VALUES($1,$4,'CONFIRMED',54000,'IDR',$2,$3,.9,.9,now()) RETURNING id`, a.household, daShotRowTime().Add(-100*time.Hour), a.catID, act.PriorType).Scan(&originalID)
		r.PriorTx = originalID
		_, _ = a.pool.Exec(a.ctx, `INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'primary','EXPENSE',54000,'IDR',$3,.9,'MERGED',jsonb_build_object('document_id',$4::uuid,'row_index',0,'matched_transaction_id',$5::uuid))`, a.household, d.source, daShotRowTime(), d.document, originalID)
		row := a.dataRow("EXPENSE", "54000", "Indomaret")
		row.Value.Amount = nil
		row.Value.Direction = "OUT"
		row.Value.CategorySlug = &a.catSlug
		catCopy := a.catID
		row.CategoryID, row.CategoryDecided = &catCopy, true
		if err := a.persist(d, []validatedScreenshotRow{row}); err != nil {
			r.Err = err.Error()
			return r
		}
		var proposalID, reviewID, userID string
		err = a.pool.QueryRow(a.ctx, `SELECT p.id::text,ri.id::text,(SELECT user_id::text FROM telegram_identity WHERE household_id=p.household_id LIMIT 1) FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE p.source_event_id=$1 AND ri.review_type='MISSING_AMOUNT'`, d.source).Scan(&proposalID, &reviewID, &userID)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		amtIDR := "58000"
		tx, terr := a.pool.Begin(a.ctx)
		if terr != nil {
			r.Err = terr.Error()
			return r
		}
		res, rerr := reviewdomain.ResolveMissingAmountProposal(a.ctx, tx, reviewdomain.MissingAmountCommand{HouseholdID: a.household, UserID: userID, ReviewItemID: reviewID, ProposalID: proposalID, SourceEventID: d.source, ActorType: "USER", AmountIDR: &amtIDR})
		if rerr != nil {
			_ = tx.Rollback(a.ctx)
			r.Err = rerr.Error()
			return r
		}
		if cerr := tx.Commit(a.ctx); cerr != nil {
			r.Err = cerr.Error()
			return r
		}
		r.TxID = res.TransactionID
		var status string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM transaction WHERE id=$1`, res.TransactionID).Scan(&status)
		r.TxStatus = status
		var carried bool
		_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $2,false) FROM review_item ri WHERE ri.transaction_id=$1 AND ri.review_type='POSSIBLE_DUPLICATE' AND ri.status IN ('OPEN','PENDING_SEND') LIMIT 1`, res.TransactionID, originalID).Scan(&carried)
		r.PriorCarried = carried
		var nConf int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED' AND type='EXPENSE' AND amount=58000 AND EXISTS(SELECT 1 FROM transaction_evidence e WHERE e.transaction_id=transaction.id AND e.source_event_id=$2)`, a.household, d.source).Scan(&nConf)
		r.DocConf = 0
		_ = nConf
		a.docScope(&r, d)
		return r
	case "recipient":
		d, err := a.seedDocWithHH(act.Recipient)
		if err != nil {
			r.Err = err.Error()
			return r
		}
		r.DocID, r.SrcID = d.document, d.source
		r.PrimaryChat = d.chatID
		r.ForeignChat = d.srcChat
		r.FallbackChat = d.fallbackChat
		row := a.dataRow("EXPENSE", "54000", "Warung")
		if err := a.persist(d, []validatedScreenshotRow{row}); err != nil {
			r.Err = err.Error()
			return r
		}
		var reviews, requests int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE document_id::text=$1 AND status IN ('OPEN','PENDING_SEND')`, d.document).Scan(&reviews)
		rows, _ := a.pool.Query(a.ctx, `SELECT (payload_json->>'chat_id')::bigint,payload_json ? 'bind_document_id' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'bind_document_id'=$1 OR payload_json->>'review_request_id' IN (SELECT id::text FROM review_request WHERE household_id=$2))`, d.document, d.household)
		if rows != nil {
			defer rows.Close()
			for rows.Next() {
				var chat int64
				var summary bool
				_ = rows.Scan(&chat, &summary)
				if summary {
					r.SummaryChatsDoc = append(r.SummaryChatsDoc, chat)
				} else {
					r.CardChatsDoc = append(r.CardChatsDoc, chat)
				}
			}
		}
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_request WHERE household_id=$1`, d.household).Scan(&requests)
		r.Requests = requests
		r.Reviews = reviews
		r.DocStatus, r.SrcStatus = a.docStatus(d.document)
		a.docScope(&r, d)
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
		r.DocStatus, r.SrcStatus = a.docStatus(d.document)
		a.docScope(&r, d)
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
		if r.Raced {
			return nil
		}
		switch act.Batch {
		case "clear1":
			if act.Kill {
				if r.DocConf != 0 || r.DocStatus != "NEEDS_REVIEW" || r.DocRevTx != 1 {
					return tearhost.Assert("kill-switch-parks-clear-row", fmt.Sprintf("docConf=%d doc=%s revTx=%d", r.DocConf, r.DocStatus, r.DocRevTx))
				}
			} else {
				if r.DocConf != 1 || r.DocStatus != "EXTRACTED" || r.SrcStatus != "PROCESSED" || r.DocRevOpen != 0 || r.ConfCat == "" {
					return tearhost.Assert("clear-row-auto-confirms", fmt.Sprintf("docConf=%d doc=%s/%s revOpen=%d cat=%s", r.DocConf, r.DocStatus, r.SrcStatus, r.DocRevOpen, r.ConfCat))
				}
			}
		case "clear2":
			if act.Kill {
				if r.DocConf != 0 || r.DocStatus != "NEEDS_REVIEW" || r.DocRevTx != 2 {
					return tearhost.Assert("kill-switch-parks-clear-batch", fmt.Sprintf("docConf=%d doc=%s revTx=%d", r.DocConf, r.DocStatus, r.DocRevTx))
				}
			} else {
				if r.DocConf != 2 || r.DocStatus != "EXTRACTED" || r.DocRevOpen != 0 {
					return tearhost.Assert("clear-batch-auto-confirms", fmt.Sprintf("docConf=%d doc=%s revOpen=%d", r.DocConf, r.DocStatus, r.DocRevOpen))
				}
				if strings.Contains(r.SummaryText, "butuh keputusan") || !strings.Contains(r.SummaryText, "2 transaksi ditemukan.") {
					return tearhost.Assert("clear-batch-summary", r.SummaryText)
				}
			}
		case "mixed":
			if act.Kill {
				if r.DocConf != 0 || r.DocRevTx != 3 || r.DocStatus != "NEEDS_REVIEW" {
					return tearhost.Assert("mixed-killswitch", fmt.Sprintf("docConf=%d revTx=%d doc=%s", r.DocConf, r.DocRevTx, r.DocStatus))
				}
			} else if r.DocConf != 1 || r.DocRevTx != 2 || r.DocStatus != "NEEDS_REVIEW" || r.SrcStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("mixed-batch-clear-only", fmt.Sprintf("docConf=%d revTx=%d doc=%s/%s types=%s", r.DocConf, r.DocRevTx, r.DocStatus, r.SrcStatus, r.ReviewTypes))
			}
			if !strings.Contains(r.SummaryText, "3 transaksi ditemukan.") {
				return tearhost.Assert("mixed-summary", r.SummaryText)
			}
			if !act.Kill && !strings.Contains(r.SummaryText, "1 tersimpan") {
				return tearhost.Assert("mixed-summary-saved", r.SummaryText)
			}
		case "income":
			if r.DocConf != 0 || r.DocRevTx != 1 || r.DocStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("income-row-review", fmt.Sprintf("docConf=%d revTx=%d doc=%s types=%s", r.DocConf, r.DocRevTx, r.DocStatus, r.ReviewTypes))
			}
		case "undecided", "nodate", "lowconf":
			if r.DocConf != 0 || r.DocRevTx != 1 || r.DocStatus != "NEEDS_REVIEW" {
				return tearhost.Assert("unclear-row-review", fmt.Sprintf("batch=%s docConf=%d revTx=%d doc=%s", act.Batch, r.DocConf, r.DocRevTx, r.DocStatus))
			}
		}
	case "persist-missing-amount":
		if !r.ProposalAmtNil {
			return tearhost.Assert("missing-amount-null-proposal", "amount invented")
		}
		if r.DocStatus != "NEEDS_REVIEW" || r.DocConf != 0 || r.DocRevTx != 0 || r.DocNeedsRevProp != 1 {
			return tearhost.Assert("missing-amount-no-canonical", fmt.Sprintf("doc=%s docConf=%d revTx=%d propsNR=%d", r.DocStatus, r.DocConf, r.DocRevTx, r.DocNeedsRevProp))
		}
		if r.ReviewType != "MISSING_AMOUNT" {
			return tearhost.Assert("missing-amount-review", fmt.Sprintf("got=%s want=MISSING_AMOUNT types=%s", r.ReviewType, r.ReviewTypes))
		}
	case "resolve-missing":
		if act.Scenario == "ignore" {
			if r.ResolveErr != "ignored-ok" || r.TxStatus != "txs=0" {
				return tearhost.Assert("missing-amount-ignore", fmt.Sprintf("err=%q status=%q", r.ResolveErr, r.TxStatus))
			}
			return nil
		}
		if act.ResolveZero {
			if r.ResolveErr != "zero-rejected" {
				return tearhost.Assert("missing-amount-zero-rejected", fmt.Sprintf("err=%q txStatus=%q", r.ResolveErr, r.TxStatus))
			}
			if r.DocConf != 0 || r.DocRevTx != 0 {
				return tearhost.Assert("missing-amount-zero-no-tx", fmt.Sprintf("docConf=%d revTx=%d", r.DocConf, r.DocRevTx))
			}
			return nil
		}
		if r.ResolveErr == "no-open-missing-amount" || strings.Contains(r.ResolveErr, "missing-amount review invalid") {
			return tearhost.Assert("missing-resolve-ok", fmt.Sprintf("scenario=%s err=%q", act.Scenario, r.ResolveErr))
		}
		if r.ResolveErr != "" {
			return tearhost.Assert("missing-resolve-ok", r.ResolveErr)
		}
		if act.ResolveSecond && r.ResolveSecondErr != "reviewdomain: missing-amount review invalid" {
			return tearhost.Assert("missing-amount-second-invalid", fmt.Sprintf("second=%q", r.ResolveSecondErr))
		}
		switch act.Scenario {
		case "dup-merchant":
			if r.TxStatus != "NEEDS_REVIEW" || r.AfterDupReviews != 1 || !r.AfterMerchGap || r.AfterKnownMerch || r.ResolveHasMerchID || r.ResolveTxCat == "" {
				return tearhost.Assert("missing-dup-merchant-gaps", fmt.Sprintf("status=%s dupRevs=%d merchGap=%v knownMerch=%v hasMerchID=%v cat=%s", r.TxStatus, r.AfterDupReviews, r.AfterMerchGap, r.AfterKnownMerch, r.ResolveHasMerchID, r.ResolveTxCat))
			}
		case "income-dup":
			if r.TxStatus != "NEEDS_REVIEW" || r.AfterDupReviews != 1 {
				return tearhost.Assert("missing-income-dup-kept", fmt.Sprintf("status=%s dupRevs=%d type=%s amt=%s", r.TxStatus, r.AfterDupReviews, r.ResolveTxType, r.ResolveTxAmt))
			}
		case "plain":
			if r.TxStatus != "CONFIRMED" {
				return tearhost.Assert("missing-amount-resolve-confirmed", fmt.Sprintf("status=%s amt=%s", r.TxStatus, r.ResolveTxAmt))
			}
			wantDate := daShotRowTime().AddDate(0, 0, 2).Format("2006-01-02")
			if act.DayOff == 2 && !strings.Contains(r.ResolveTxAt, wantDate) {
				utcWant := daShotRowTime().AddDate(0, 0, 1).Format("2006-01-02") + " 17:00:00"
				if !strings.Contains(r.ResolveTxAt, utcWant) {
					return tearhost.Assert("missing-amount-resolve-date", fmt.Sprintf("at=%s wantDay=%s", r.ResolveTxAt, wantDate))
				}
			}
		}
	case "persist-candidates":
		if act.Spot == "vanished" {
			if !r.Raced {
				return tearhost.Assert("race-writes-nothing", fmt.Sprintf("raced=%v err=%s docConf=%d prop=%d", r.Raced, r.Err, r.DocConf, r.DocProp))
			}
			if r.DocProp != 0 {
				return tearhost.Assert("race-no-proposal", fmt.Sprintf("props=%d doc=%s", r.DocProp, r.DocStatus))
			}
		} else {
			if r.DocStatus != "NEEDS_REVIEW" || r.DocConf != 0 || r.DocRevTx != 1 {
				return tearhost.Assert("unresolved-candidates-review", fmt.Sprintf("doc=%s docConf=%d revTx=%d cands=%d", r.DocStatus, r.DocConf, r.DocRevTx, r.CandidateCount))
			}
		}
	case "reprocess-prior":
		if r.Raced {
			return nil
		}
		if r.DocAccepted != 0 {
			return tearhost.Assert("reprocess-prior-no-second-confirmed", fmt.Sprintf("accepted=%d docConf=%d merged=%d", r.DocAccepted, r.DocConf, r.DocMerged))
		}
		if r.LinkEvidence == 0 && !(r.OpenDupReviews > 0 && r.PriorCarried) && r.DocMerged == 0 {
			return tearhost.Assert("reprocess-prior-linked-or-reviewed", fmt.Sprintf("linkEv=%d dupRevs=%d carried=%v merged=%d", r.LinkEvidence, r.OpenDupReviews, r.PriorCarried, r.DocMerged))
		}
	case "reprocess-missing":
		wantCarried := act.PriorType == "EXPENSE"
		if r.DocAccepted != 0 || r.TxStatus != "NEEDS_REVIEW" || r.PriorCarried != wantCarried {
			return tearhost.Assert("reprocess-missing-prior-match", fmt.Sprintf("prior=%s status=%s carried=%v wantCarried=%v accepted=%d", act.PriorType, r.TxStatus, r.PriorCarried, wantCarried, r.DocAccepted))
		}
	case "recipient":
		primary := r.PrimaryChat
		fallback := r.FallbackChat
		foreign := r.ForeignChat
		var wantCards, wantSummary []int64
		sorted := func(v []int64) []int64 {
			out := append([]int64(nil), v...)
			sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
			return out
		}
		eq := func(a, b []int64) bool {
			if len(a) != len(b) {
				return false
			}
			for i := range a {
				if a[i] != b[i] {
					return false
				}
			}
			return true
		}
		switch act.Recipient {
		case "active":
			wantCards, wantSummary = []int64{primary}, []int64{primary}
		case "source-active":
			wantCards, wantSummary = []int64{primary, fallback}, []int64{primary}
		case "source-foreign":
			wantCards, wantSummary = []int64{primary}, []int64{primary}
		case "source-inactive", "source-missing":
			wantCards, wantSummary = []int64{fallback}, []int64{fallback}
		case "inactive-identity", "inactive-member", "no-identity":
			wantCards, wantSummary = nil, nil
		}
		if foreign != 0 && foreign != primary {
			for _, c := range append(append([]int64(nil), r.CardChatsDoc...), r.SummaryChatsDoc...) {
				if c == foreign {
					return tearhost.Assert("recipient-foreign-never-preferred", fmt.Sprintf("mode=%s foreign=%d cards=%v summary=%v", act.Recipient, foreign, r.CardChatsDoc, r.SummaryChatsDoc))
				}
			}
		}
		if !eq(sorted(r.CardChatsDoc), sorted(wantCards)) || !eq(sorted(r.SummaryChatsDoc), sorted(wantSummary)) {
			return tearhost.Assert("recipient-cards-summary", fmt.Sprintf("mode=%s cards=%v want=%v summary=%v wantS=%v primary=%d fallback=%d", act.Recipient, sorted(r.CardChatsDoc), sorted(wantCards), sorted(r.SummaryChatsDoc), sorted(wantSummary), primary, fallback))
		}
		wantReq := 0
		if len(wantCards) > 0 {
			wantReq = 1
		}
		if r.DocRevOpen != 1 || r.Requests != wantReq || r.DocStatus != "NEEDS_REVIEW" {
			return tearhost.Assert("recipient-review-request", fmt.Sprintf("mode=%s revOpen=%d requests=%d wantReq=%d doc=%s", act.Recipient, r.DocRevOpen, r.Requests, wantReq, r.DocStatus))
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
		case "legacy-close", "disjoint":
			if r.PriorFound && r.PriorScore > 0.80 {
				return tearhost.Assert("identity-legacy-capped", fmt.Sprintf("mode=%s priorScore=%v cands=%d", act.IdentMode, r.PriorScore, r.CandidateCount))
			}
		case "identityless":
			if r.PriorFound && r.PriorScore > 0.80 {
				return tearhost.Assert("identity-legacy-capped", fmt.Sprintf("priorScore=%v", r.PriorScore))
			}
			if r.DocStatus != "NEEDS_REVIEW" || r.DocMerged != 0 || r.DocRevOpen == 0 || !strings.Contains(r.ReviewTypes, "POSSIBLE_DUPLICATE") {
				return tearhost.Assert("identityless-review", fmt.Sprintf("doc=%s merged=%d revOpen=%d types=%s", r.DocStatus, r.DocMerged, r.DocRevOpen, r.ReviewTypes))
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
	var orphans int
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction t WHERE t.household_id=$1 AND t.status='NEEDS_REVIEW' AND NOT EXISTS(SELECT 1 FROM review_item r WHERE r.transaction_id=t.id AND r.status IN ('OPEN','PENDING_SEND')) AND EXISTS(SELECT 1 FROM transaction_evidence e WHERE e.transaction_id=t.id)`, a.household).Scan(&orphans)
	if orphans > 0 {
		return tearhost.Assert("needs-review-has-open-item", fmt.Sprintf("%d NEEDS_REVIEW tx without open review", orphans))
	}
	return nil
}
