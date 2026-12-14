package reviewdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdxAction struct {
	Op       string `json:"op"`
	Confirm  bool   `json:"confirm"`
	Category string `json:"category"`
	Foreign  bool   `json:"foreign"`
	Rows     int    `json:"rows"`
	Kind     string `json:"kind"`
	Conv     string `json:"conv"`
	Req      string `json:"req"`
	Card     string `json:"card"`
	Obs      string `json:"obs"`
	Wealth   string `json:"wealth"`
	Flow     string `json:"flow"`
}

type rdxReply struct {
	Op     string `json:"op"`
	Status string `json:"status,omitempty"`
	Err    string `json:"err,omitempty"`
}

func init() {
	RegisterTear(rdxDef())
}

func rdxDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-cross",
			Description: "dispute lifecycle, terminal guard, lane agreement, card pacing as generated sequences",
			MaxSteps:    14,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &rdxState{} },
		Open:     rdmOpen,
		Close:    rdmClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"tx": app.(*rdmApp).txCount()})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			st := w.State.(*rdxState)
			var out []tearhost.Choice
			if !st.Seeded {
				out = append(out, tearhost.Generated("seed-dispute", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("seed-dispute")},
					tearhost.GenField{Name: "rows", Gen: tearhost.GInt(1, 2)},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("EXPENSE", "INCOME")},
				), 3))
			} else {
				out = append(out,
					tearhost.Generated("stage", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("stage")},
						tearhost.GenField{Name: "category", Gen: tearhost.GElement("none", "household", "foreign")},
						tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
					), 2),
					tearhost.Generated("generic-confirm", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("generic-confirm")},
					), 1),
					tearhost.Generated("generic-merge", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("generic-merge")},
					), 1),
					tearhost.Generated("resolve-dispute", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("resolve-dispute")},
						tearhost.GenField{Name: "confirm", Gen: tearhost.GBool()},
						tearhost.GenField{Name: "category", Gen: tearhost.GElement("none", "household", "foreign")},
						tearhost.GenField{Name: "foreign", Gen: tearhost.GBool()},
					), 3),
					tearhost.Generated("lane-step", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("lane-step")},
						tearhost.GenField{Name: "req", Gen: tearhost.GElement("OPEN", "EXPIRED")},
						tearhost.GenField{Name: "conv", Gen: tearhost.GElement("AWAITING_DETAIL", "AWAITING_CATEGORY", "AWAITING_MERCHANT_DECISION")},
						tearhost.GenField{Name: "card", Gen: tearhost.GElement("resolve-item", "cancel-request", "expire-card", "revive-card", "release-cards")},
					), 2),
					tearhost.Generated("terminal-step", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("terminal-step")},
						tearhost.GenField{Name: "obs", Gen: tearhost.GElement("IGNORED", "APPLIED", "REVIEW")},
						tearhost.GenField{Name: "wealth", Gen: tearhost.GElement("resolve", "dismiss")},
						tearhost.GenField{Name: "flow", Gen: tearhost.GElement("wealth", "transfer", "resolve")},
					), 2),
					tearhost.Generated("reset-dispute", tearhost.GObject(
						tearhost.GenField{Name: "op", Gen: tearhost.GConst("reset-dispute")},
						tearhost.GenField{Name: "rows", Gen: tearhost.GInt(1, 2)},
						tearhost.GenField{Name: "kind", Gen: tearhost.GElement("EXPENSE", "INCOME")},
					), 1),
				)
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act rdxAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*rdmApp)
			st := w.State.(*rdxState)
			var err error
			switch act.Op {
			case "seed-dispute", "reset-dispute":
				st.Seed = rdxSeedDispute(a, act)
				st.Seeded = true
				st.Resolved = false
				st.StagedTx = ""
			case "stage":
				err = rdxStageStep(a, st, act)
			case "generic-confirm":
				err = rdxGenericConfirm(a, st)
			case "generic-merge":
				err = rdxGenericMerge(a, st)
			case "resolve-dispute":
				err = rdxResolveStep(a, st, act)
			case "lane-step":
				err = rdxLaneStep(a, act)
			case "terminal-step":
				err = rdxTerminalStep(a, act)
			}
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			out, _ := json.Marshal(rdxReply{Op: act.Op, Status: "ok"})
			return rdxWithStaged(out, st), nil
		},
		Check: func(w *tearhost.World) error {
			return rdxCheckWorld(w.App.(*rdmApp), w.State.(*rdxState))
		},
	}
}

type rdxState struct {
	Seed     *rdmDisputeSeed `json:"-"`
	Seeded   bool            `json:"seeded"`
	Resolved bool            `json:"resolved"`
	StagedTx string          `json:"stagedTx,omitempty"`
}

func rdxWithStaged(out []byte, st *rdxState) []byte {
	if st.StagedTx != "" && strings.HasSuffix(string(out), "}") {
		s := string(out)
		return []byte(s[:len(s)-1] + fmt.Sprintf(`,"stagedTx":%q,"resolved":%v}`, st.StagedTx, st.Resolved))
	}
	return out
}

func rdxSeedDispute(a *rdmApp, act rdxAction) *rdmDisputeSeed {
	f := &rdmDisputeSeed{}
	stamp := fmt.Sprintf("gen-%s", a.stamp())
	f.household = a.insertHousehold("Dispute " + stamp)
	f.user = a.insertUser(stamp + "-owner")
	a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.category = a.insertCategory(f.household, "Makanan", "food")
	attachment := a.insertAttachment(f.household)
	f.original = a.poolQueryID(`INSERT INTO transaction(household_id,type,purpose,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','GENERAL','CONFIRMED',7500,'IDR',now(),now()) RETURNING id`, f.household)
	f.source = a.insertSource(f.household, "PROCESSED")
	var doc string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'EWALLET_SCREENSHOT','EXTRACTED') RETURNING id`, f.household, f.source, attachment).Scan(&doc); err != nil {
		panic(err)
	}
	f.document = doc
	at := time.Date(2026, 10, 12, 2, 38, 0, 0, time.UTC)
	kind := act.Kind
	if kind == "" {
		kind = "EXPENSE"
	}
	f.proposal = a.poolQueryID(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json)
		VALUES($1,$2,'row-001',$5,7500,'IDR',$3,'Test Merchant',.99,'MERGED',jsonb_build_object('document_id',$4::uuid,'row_index',0,'date_known',true,'matched_transaction_id',$6::uuid,'match_score',.95)) RETURNING id`, f.household, f.source, at, f.document, kind, f.original)
	if act.Rows > 1 {
		a.exec(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-002','EXPENSE',9000,'IDR',now(),.9,'NEEDS_REVIEW',jsonb_build_object('document_id',$3::uuid,'row_index',1))`, f.household, f.source, f.document)
	}
	f.evidence = a.poolQueryID(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,'TRANSACTION_SCREENSHOT',.99,jsonb_build_object('proposal_id',$3::uuid,'document_id',$4::uuid,'row_index',0,'match_score',.95)) RETURNING id`, f.original, f.source, f.proposal, f.document)
	return f
}

func (a *rdmApp) poolQueryID(sql string, args ...any) string {
	var id string
	if err := a.pool.QueryRow(a.ctx, sql, args...).Scan(&id); err != nil {
		panic(err)
	}
	return id
}

func rdxCategoryFor(a *rdmApp, f *rdmDisputeSeed, choice string) string {
	switch choice {
	case "household":
		return f.category
	case "foreign":
		return a.foreignCt
	default:
		return ""
	}
}

func rdxStageStep(a *rdmApp, st *rdxState, act rdxAction) error {
	f := st.Seed
	hh, actor := f.household, f.user
	if act.Foreign {
		hh, actor = a.foreignHH, a.foreignUs
	}
	cat := rdxCategoryFor(a, f, act.Category)
	if act.Foreign {
		cat = a.foreignCt
	}
	var replySource string
	stamp := a.stamp()
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSING') RETURNING id`, f.household, "reply-"+stamp, []byte("reply-"+stamp)).Scan(&replySource); err != nil {
		return err
	}
	var staged EvidenceDisputeResult
	var item, req string
	err := a.inTx(func(tx pgx.Tx) error {
		var err error
		staged, err = StageEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: hh, ActorUserID: actor, DocumentID: f.document, SourceEventID: replySource, CategoryID: cat})
		if err != nil {
			return err
		}
		if !staged.Created {
			_ = tx.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, staged.TransactionID).Scan(&item)
			_ = tx.QueryRow(a.ctx, `SELECT id::text FROM review_request WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND') ORDER BY created_at DESC LIMIT 1`, staged.TransactionID).Scan(&req)
			return nil
		}
		decision := `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","decisionClass":"DUPLICATE_AMBIGUITY","missingFacts":["duplicate_relationship"],"allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"decisionProvenance":{"evidence_link_dispute":true}}`
		if err = tx.QueryRow(a.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.household, staged.TransactionID, decision).Scan(&item); err != nil {
			return err
		}
		if err = tx.QueryRow(a.ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE','OPEN') RETURNING id`, f.household, item, staged.TransactionID).Scan(&req); err != nil {
			return err
		}
		if _, err = tx.Exec(a.ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, req); err != nil {
			return err
		}
		return nil
	})
	if act.Foreign {
		if !errors.Is(err, ErrEvidenceDisputeInvalid) && !errors.Is(err, ErrInvalidCandidate) && err == nil {
			return tearhost.Assert("dispute-cross-household-refused", fmt.Sprintf("foreign stage err=%v", err))
		}
		if errors.Is(err, ErrEvidenceDisputeInvalid) || errors.Is(err, ErrInvalidCandidate) {
			return nil
		}
		if err != nil && !errors.Is(err, ErrEvidenceDisputeInvalid) {
			return tearhost.Assert("dispute-cross-household-refused", err.Error())
		}
		return nil
	}
	if err != nil {
		if a.countWhere(`SELECT count(*) FROM transaction_proposal WHERE source_event_id=$1`, f.source) != 1 {
			if !errors.Is(err, ErrEvidenceDisputeInvalid) {
				return tearhost.Assert("dispute-multi-row-refused", err.Error())
			}
			return nil
		}
		var ptype string
		_ = a.pool.QueryRow(a.ctx, `SELECT proposed_type FROM transaction_proposal WHERE id=$1`, f.proposal).Scan(&ptype)
		if ptype != "EXPENSE" {
			if !errors.Is(err, ErrEvidenceDisputeInvalid) {
				return tearhost.Assert("dispute-income-refused", err.Error())
			}
			return nil
		}
		if cat != "" && cat != f.category && errors.Is(err, ErrInvalidCandidate) {
			return nil
		}
		return tearhost.Assert("dispute-stage-step", err.Error())
	}
	if staged.Created {
		if st.StagedTx != "" && st.StagedTx != staged.TransactionID && !st.Resolved {
			return tearhost.Assert("dispute-stage-idempotent", "second stage created a new transaction")
		}
		st.StagedTx = staged.TransactionID
		f.stagedTx, f.stagedItem, f.stagedReq = staged.TransactionID, item, req
		st.Resolved = false
	} else if st.StagedTx != "" && staged.TransactionID != st.StagedTx {
		return tearhost.Assert("dispute-stage-idempotent", fmt.Sprintf("again=%s first=%s", staged.TransactionID, st.StagedTx))
	}
	return nil
}

func rdxGenericConfirm(a *rdmApp, st *rdxState) error {
	if st.StagedTx == "" {
		return nil
	}
	f := st.Seed
	err := a.inTx(func(tx pgx.Tx) error {
		_, e := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: st.StagedTx, Action: "CONFIRM_REVIEW"})
		return e
	})
	if err != nil && !errors.Is(err, ErrEvidenceDisputeConfirmationRequired) && !errors.Is(err, ErrAlreadyResolved) {
		return tearhost.Assert("dispute-generic-confirm-refused", fmt.Sprintf("err=%v status=%s", err, a.txStatus(st.StagedTx)))
	}
	if err == nil {
		return tearhost.Assert("dispute-generic-confirm-refused", "generic confirm succeeded on dispute row")
	}
	return nil
}

func rdxGenericMerge(a *rdmApp, st *rdxState) error {
	if st.StagedTx == "" {
		return nil
	}
	f := st.Seed
	err := a.inTx(func(tx pgx.Tx) error {
		_, e := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: st.StagedTx, TargetTransactionID: f.original})
		return e
	})
	if err == nil {
		return tearhost.Assert("dispute-generic-merge-refused", "generic merge succeeded on dispute row")
	}
	if !errors.Is(err, ErrEvidenceDisputeConfirmationRequired) && !errors.Is(err, ErrAlreadyResolved) && !errors.Is(err, ErrDuplicateTargetInvalid) {
		return tearhost.Assert("dispute-generic-merge-refused", fmt.Sprintf("err=%v", err))
	}
	return nil
}

func rdxResolveStep(a *rdmApp, st *rdxState, act rdxAction) error {
	if st.StagedTx == "" || st.Resolved {
		return nil
	}
	f := st.Seed
	hh, actor := f.household, f.user
	if act.Foreign {
		hh, actor = a.foreignHH, a.foreignUs
	}
	cat := rdxCategoryFor(a, f, act.Category)
	if act.Foreign {
		cat = a.foreignCt
	}
	err := a.inTx(func(tx pgx.Tx) error {
		return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: hh, ActorUserID: actor, TransactionID: st.StagedTx, ReviewItemID: f.stagedItem, RequestID: f.stagedReq, CategoryID: cat}, act.Confirm)
	})
	if act.Foreign {
		if err == nil {
			return tearhost.Assert("dispute-cross-household-refused", "foreign resolve succeeded")
		}
		if !errors.Is(err, ErrAlreadyResolved) && !errors.Is(err, ErrEvidenceDisputeInvalid) && !errors.Is(err, ErrInvalidCandidate) && !errors.Is(err, ErrMissingCategory) {
			return tearhost.Assert("dispute-cross-household-refused", err.Error())
		}
		return nil
	}
	if err != nil {
		if act.Confirm && cat == "" {
			var stagedCat string
			_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(category_id::text,'') FROM transaction WHERE id=$1`, st.StagedTx).Scan(&stagedCat)
			if stagedCat == "" && !errors.Is(err, ErrMissingCategory) {
				return tearhost.Assert("dispute-confirm-category", fmt.Sprintf("err=%v", err))
			}
			if stagedCat == "" {
				return nil
			}
		}
		if act.Confirm && cat == a.foreignCt {
			if !errors.Is(err, ErrInvalidCandidate) {
				return tearhost.Assert("dispute-confirm-category", fmt.Sprintf("err=%v", err))
			}
			return nil
		}
		return tearhost.Assert("dispute-resolve-step", err.Error())
	}
	st.Resolved = true
	if act.Confirm && cat == "" {
		var stagedCat string
		_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(category_id::text,'') FROM transaction WHERE id=$1`, st.StagedTx).Scan(&stagedCat)
		if stagedCat == "" {
			return tearhost.Assert("dispute-confirm-category", "confirm without category succeeded")
		}
	}
	return nil
}

func rdxCheckWorld(a *rdmApp, st *rdxState) error {
	snap := a.txSnapshot()
	for id, status := range snap {
		var sal string
		_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE((SELECT status FROM salary_event WHERE transaction_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1),'NONE')`, id).Scan(&sal)
		if sal == "CONFIRMED" && status != "CONFIRMED" {
			return tearhost.Assert("salary-follows-transaction", fmt.Sprintf("%s status=%s salary=%s", id, status, sal))
		}
		if sal == "VOIDED" && status == "CONFIRMED" {
			return tearhost.Assert("salary-follows-transaction", fmt.Sprintf("%s status=%s salary=%s", id, status, sal))
		}
	}
	if st.Seed != nil && st.StagedTx != "" {
		f := st.Seed
		var link string
		_ = a.pool.QueryRow(a.ctx, `SELECT COALESCE(metadata_json->>'link_status','ACTIVE') FROM transaction_evidence WHERE id=$1`, f.evidence).Scan(&link)
		staged := a.txStatus(st.StagedTx)
		confirmed := a.countWhere(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household)
		activeLinks := a.countWhere(`SELECT count(*) FILTER (WHERE COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE') FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TRANSACTION_SCREENSHOT'`, f.source)
		totalLinks := a.countWhere(`SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TRANSACTION_SCREENSHOT'`, f.source)
		if st.Resolved && staged == "CONFIRMED" {
			if link != "SUPERSEDED" {
				return tearhost.Assert("dispute-confirm-effects", fmt.Sprintf("staged CONFIRMED link=%s", link))
			}
			if confirmed != 2 || activeLinks != 1 || totalLinks != 2 {
				return tearhost.Assert("dispute-confirm-effects", fmt.Sprintf("confirmed=%d active=%d total=%d", confirmed, activeLinks, totalLinks))
			}
			var origProposal string
			_ = a.pool.QueryRow(a.ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, f.proposal).Scan(&origProposal)
			if origProposal != "MERGED" {
				return tearhost.Assert("dispute-confirm-effects", fmt.Sprintf("origProposal=%s", origProposal))
			}
		}
		if st.Resolved && staged == "VOIDED" {
			if link != "ACTIVE" {
				return tearhost.Assert("dispute-reject-keeps-original-link", fmt.Sprintf("link=%s", link))
			}
			if confirmed != 1 {
				return tearhost.Assert("dispute-reject-confirmed-count", fmt.Sprintf("confirmed=%d", confirmed))
			}
		}
		if !st.Resolved {
			if link != "ACTIVE" {
				return tearhost.Assert("dispute-link-preserved-until-resolve", fmt.Sprintf("link=%s staged=%s", link, staged))
			}
			var origStatus string
			_ = a.pool.QueryRow(a.ctx, `SELECT status FROM transaction WHERE id=$1`, f.original).Scan(&origStatus)
			if origStatus != "CONFIRMED" {
				return tearhost.Assert("dispute-stage-keeps-original", origStatus)
			}
		}
		if f.stagedItem != "" {
			var istatus string
			_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_item WHERE id=$1`, f.stagedItem).Scan(&istatus)
			if istatus == "RESOLVED" && f.stagedReq != "" {
				var rstatus string
				_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_request WHERE id=$1`, f.stagedReq).Scan(&rstatus)
				if rstatus != "RESOLVED" && rstatus != "CANCELLED" {
					return tearhost.Assert("lane-request-agrees", fmt.Sprintf("item RESOLVED request=%s", rstatus))
				}
			}
		}
	}
	return nil
}

func rdxTerminalStep(a *rdmApp, act rdxAction) error {
	obsStatus := act.Obs
	if obsStatus == "" {
		obsStatus = "APPLIED"
	}
	switch act.Flow {
	case "wealth":
		obsID, wealthID, _, _, _ := rdxBuildFE(a, obsStatus, "PENDING", "NONE")
		if act.Wealth == "dismiss" {
			_ = a.inTx(func(tx pgx.Tx) error {
				return DismissWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: wealthID, IgnoreFinancialEmail: true})
			})
		} else {
			_ = a.inTx(func(tx pgx.Tx) error {
				return ResolveWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: wealthID, WealthAccountID: a.wealthInv, ActorUserID: a.user})
			})
		}
		if obsStatus == "APPLIED" || obsStatus == "IGNORED" {
			if got := rdxObsStatus(a, obsID); got != obsStatus {
				return tearhost.Assert("terminal-observation-preserved", fmt.Sprintf("obs was %s now %s flow=%s wealth=%s", obsStatus, got, act.Flow, act.Wealth))
			}
		} else if act.Wealth == "resolve" {
			if got := rdxObsStatus(a, obsID); got != "APPLIED" {
				return tearhost.Assert("terminal-observation-preserved", fmt.Sprintf("non-terminal REVIEW resolve gave %s", got))
			}
		}
		return nil
	case "transfer":
		obsID, _, itemID, _, _ := rdxBuildFE(a, obsStatus, "NONE", "TRANSFER")
		action := "CONFIRM_NEW_TRANSFER"
		if act.Wealth == "dismiss" {
			action = "IGNORE"
		}
		_ = a.inTx(func(tx pgx.Tx) error {
			_, err := ReconcileTransfer(a.ctx, tx, TransferReconciliationCommand{HouseholdID: a.household, ActorUserID: a.user, ReviewItemID: itemID, Action: action, Purpose: "INTERNAL_TRANSFER"})
			return err
		})
		if obsStatus == "APPLIED" || obsStatus == "IGNORED" {
			if got := rdxObsStatus(a, obsID); got != obsStatus {
				return tearhost.Assert("terminal-observation-preserved", fmt.Sprintf("obs was %s now %s", obsStatus, got))
			}
		}
		return nil
	default:
		obsID, _, itemID, _, _ := rdxBuildFE(a, obsStatus, "NONE", "RESOLVE")
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: obsID, ReviewItemID: itemID, AccountID: a.account, WealthAccountID: a.wealthInv, ActorUserID: a.user})
			if obsStatus == "APPLIED" || obsStatus == "IGNORED" {
				if !errors.Is(err, ErrFinancialObservationUnavailable) {
					return fmt.Errorf("want unavailable got %v", err)
				}
				return nil
			}
			return err
		})
		if obsStatus == "APPLIED" || obsStatus == "IGNORED" {
			if err != nil {
				return tearhost.Assert("terminal-resolve-refused", err.Error())
			}
			if got := rdxObsStatus(a, obsID); got != obsStatus {
				return tearhost.Assert("terminal-resolve-refused", got)
			}
		}
		return nil
	}
}

func rdxBuildFE(a *rdmApp, obsStatus, wealthStatus, itemKind string) (obsID, wealthID, itemID, sourceID, caseID string) {
	hh := a.household
	kind := "WEALTH_VALUE"
	if itemKind == "TRANSFER" || itemKind == "RESOLVE" {
		kind = "CASH_MOVEMENT"
	}
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	sourceID = a.poolQueryID(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, hh, stamp)
	obsID = a.poolQueryID(`INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,$3,'{"funding_account_hint":"Bend bank","provider_account_hint":"Bend wealth","amount_idr":"1000","occurred_at":"2026-03-02T10:00:00+07:00","movement_type":"WITHDRAWAL"}',$4) RETURNING id`, hh, sourceID, kind, obsStatus)
	if wealthStatus != "NONE" {
		wealthID = a.poolQueryID(`INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'Bend','Bend wealth',1000,'2026-03-02',$3,$4) RETURNING id`, hh, a.wealthInv, obsID, wealthStatus)
	}
	if itemKind != "NONE" {
		rt := map[string]string{"RESOLVE": "FINANCIAL_EMAIL_RESOLUTION", "TRANSFER": "TRANSFER_CLASSIFICATION"}[itemKind]
		actions := []string{"SET_FINANCIAL_EMAIL_ENTITIES", "IGNORE"}
		if rt == "TRANSFER_CLASSIFICATION" {
			actions = []string{"CONFIRM_NEW_TRANSFER", "IGNORE"}
		}
		decision := fmt.Sprintf(`{"version":1,"reasonCode":%q,"allowedActions":[%q,%q]}`, rt, actions[0], actions[1])
		itemID = a.poolQueryID(`INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, hh, obsID, rt, decision)
	}
	if itemKind == "TRANSFER" {
		caseID = a.poolQueryID(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,financial_email_observation_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,$4,1000,'2026-03-02T10:00:00+07:00','Model transfer','INTERNAL_TRANSFER','{}') RETURNING id`, hh, sourceID, obsID, a.account)
	}
	return obsID, wealthID, itemID, sourceID, caseID
}

func rdxObsStatus(a *rdmApp, obsID string) string {
	return a.code(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
}

func rdxLaneStep(a *rdmApp, act rdxAction) error {
	f := rdxSeedDisputeLite(a)
	item := a.poolQueryID(`INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'DOCUMENT_CLASSIFICATION','OPEN',$3::jsonb) RETURNING id`, f.household, f.source, `{"version":1,"reasonCode":"LOW_CONFIDENCE_EXTRACTION","allowedActions":["IGNORE"]}`)
	reqStatus := act.Req
	if reqStatus == "" {
		reqStatus = "OPEN"
	}
	conv := act.Conv
	if conv == "" {
		conv = "AWAITING_CATEGORY"
	}
	req := a.poolQueryID(`INSERT INTO review_request(review_item_id,household_id,review_type,status) VALUES($1,$2,'DOCUMENT_CLASSIFICATION',$3) RETURNING id`, item, f.household, reqStatus)
	a.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, req, conv)
	state := func() (string, string) {
		var rs, cs string
		_ = a.pool.QueryRow(a.ctx, `SELECT r.status,c.state FROM review_request r JOIN review_conversation c ON c.review_request_id=r.id WHERE r.id=$1`, req).Scan(&rs, &cs)
		return rs, cs
	}
	switch act.Card {
	case "resolve-item":
		a.exec(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, item)
		rs, cs := state()
		if rs != "RESOLVED" {
			return tearhost.Assert("lane-request-agrees", fmt.Sprintf("req=%s conv=%s wantRequest=RESOLVED convIn=%s", rs, cs, conv))
		}
		if conv == "AWAITING_MERCHANT_DECISION" {
			if cs != "AWAITING_MERCHANT_DECISION" {
				return tearhost.Assert("lane-merchant-question-survives", cs)
			}
		} else if cs != "RESOLVED" {
			return tearhost.Assert("lane-conversation-agrees", fmt.Sprintf("req=%s conv=%s wantConv=RESOLVED convIn=%s", rs, cs, conv))
		}
	case "cancel-request":
		a.exec(`UPDATE review_request SET status='CANCELLED' WHERE id=$1`, req)
		rs, cs := state()
		if rs != "CANCELLED" {
			return tearhost.Assert("lane-cancel-agrees", fmt.Sprintf("req=%s conv=%s", rs, cs))
		}
		if conv == "AWAITING_MERCHANT_DECISION" {
			if cs != "AWAITING_MERCHANT_DECISION" {
				return tearhost.Assert("lane-cancel-agrees", fmt.Sprintf("merchant conv=%s", cs))
			}
		} else if cs != "RESOLVED" {
			return tearhost.Assert("lane-cancel-agrees", fmt.Sprintf("req=%s conv=%s", rs, cs))
		}
	case "expire-card", "revive-card", "release-cards":
		return rdxCardStep(a, act, item, req)
	}
	return nil
}

func rdxSeedDisputeLite(a *rdmApp) *rdmDisputeSeed {
	f := &rdmDisputeSeed{}
	stamp := fmt.Sprintf("lane-%s", a.stamp())
	f.household = a.insertHousehold("Lane " + stamp)
	f.user = a.insertUser(stamp + "-owner")
	a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.source = a.insertSource(f.household, "PROCESSED")
	return f
}

func rdxCardStep(a *rdmApp, act rdxAction, _item, reqID string) error {
	chat := int64(9000000000 + time.Now().UnixNano()%1000000)
	addCard := func(req string, delivery string, payload bool, chatID int64) string {
		p := "NULL"
		if payload {
			p = fmt.Sprintf(`'{"review_request_id":"%s"}'::jsonb`, req)
		}
		return a.poolQueryID(`INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,queued_payload,card_expires_at) VALUES($1,$2,$3,`+p+`,now()-interval '1 hour') RETURNING id`, req, chatID, delivery)
	}
	var curChat int64
	if err := a.pool.QueryRow(a.ctx, `SELECT COALESCE(telegram_chat_id,0) FROM review_request WHERE id=$1`, reqID).Scan(&curChat); err != nil {
		return err
	}
	if curChat == 0 {
		curChat = chat
		a.exec(`UPDATE review_request SET telegram_chat_id=$2 WHERE id=$1`, reqID, curChat)
	}
	switch act.Card {
	case "expire-card":
		rec := addCard(reqID, "SENT", false, curChat)
		a.exec(`UPDATE review_request SET status='OPEN',expires_at=now()-interval '1 hour' WHERE id=$1`, reqID)
		a.exec(`UPDATE review_request_recipient SET card_expires_at=now()-interval '1 hour' WHERE id=$1`, rec)
		var done bool
		if err := a.pool.QueryRow(a.ctx, `SELECT expire_review_card_recipient($1::uuid)`, rec).Scan(&done); err != nil {
			return err
		}
		if !done {
			return tearhost.Assert("card-expire-due", "expire returned false for due SENT card")
		}
		var rstatus, dstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_request WHERE id=$1`, reqID).Scan(&rstatus)
		_ = a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, rec).Scan(&dstatus)
		if rstatus != "EXPIRED" || dstatus != "EXPIRED" {
			return tearhost.Assert("card-expire-exact", fmt.Sprintf("request=%s delivery=%s want EXPIRED/EXPIRED", rstatus, dstatus))
		}
		return nil
	case "revive-card":
		rec := addCard(reqID, "EXPIRED", false, curChat)
		a.exec(`UPDATE review_request SET status='EXPIRED',expires_at=now()-interval '1 hour' WHERE id=$1`, reqID)
		var done bool
		if err := a.pool.QueryRow(a.ctx, `SELECT revive_review_card($1::uuid)`, rec).Scan(&done); err != nil {
			return err
		}
		if !done {
			return tearhost.Assert("card-revive", "revive returned false")
		}
		var dstatus, rstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, rec).Scan(&dstatus)
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_request WHERE id=$1`, reqID).Scan(&rstatus)
		if dstatus != "SENT" || rstatus != "OPEN" {
			return tearhost.Assert("card-revive", fmt.Sprintf("delivery=%s request=%s", dstatus, rstatus))
		}
		return nil
	default:
		txID := a.insertTx(a.household, "INCOME", "NEEDS_REVIEW", 10000, time.Now().UTC(), "", "")
		item2 := a.poolQueryID(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, txID)
		req2 := a.poolQueryID(`INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status,telegram_chat_id,expires_at) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4,now()+interval '7 days') RETURNING id`, item2, a.household, txID, curChat)
		a.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, req2)
		addCard(req2, "QUEUED", true, curChat)
		var n int
		if err := a.pool.QueryRow(a.ctx, `SELECT release_review_cards($1)`, curChat).Scan(&n); err != nil {
			return err
		}
		live := a.countWhere(`SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status IN ('PENDING','SENT') AND r.status IN ('PENDING_SEND','OPEN')`, curChat)
		if live > 3 {
			return tearhost.Assert("card-live-cap", fmt.Sprintf("live=%d released=%d", live, n))
		}
		if n > 0 {
			pending := a.countWhere(`SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='PENDING'`, curChat)
			if pending == 0 {
				return tearhost.Assert("card-release-pends", "released card not pending")
			}
		}
		return nil
	}
}

func rdxStageForRace(a *rdmApp, f *rdmDisputeSeed) (EvidenceDisputeResult, string, string, error) {
	var replySource string
	stamp := a.stamp()
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSING') RETURNING id`, f.household, "reply-"+stamp, []byte("reply-"+stamp)).Scan(&replySource); err != nil {
		return EvidenceDisputeResult{}, "", "", err
	}
	f.chatSource = replySource
	var staged EvidenceDisputeResult
	var item, req string
	err := a.inTx(func(tx pgx.Tx) error {
		var err error
		staged, err = StageEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.document, SourceEventID: replySource, CategoryID: f.category})
		if err != nil {
			return err
		}
		decision := `{"version":1,"reasonCode":"POSSIBLE_DUPLICATE","decisionClass":"DUPLICATE_AMBIGUITY","missingFacts":["duplicate_relationship"],"allowedActions":["MERGE_EXISTING","CONFIRM_REVIEW","IGNORE"],"decisionProvenance":{"evidence_link_dispute":true}}`
		if err = tx.QueryRow(a.ctx, `INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'POSSIBLE_DUPLICATE','OPEN',$3::jsonb) RETURNING id`, f.household, staged.TransactionID, decision).Scan(&item); err != nil {
			return err
		}
		if err = tx.QueryRow(a.ctx, `INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status) VALUES($1,$2,$3,'POSSIBLE_DUPLICATE','OPEN') RETURNING id`, f.household, item, staged.TransactionID).Scan(&req); err != nil {
			return err
		}
		if _, err = tx.Exec(a.ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_DETAIL')`, req); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return staged, "", "", err
	}
	f.stagedTx, f.stagedItem, f.stagedReq = staged.TransactionID, item, req
	return staged, item, req, nil
}
