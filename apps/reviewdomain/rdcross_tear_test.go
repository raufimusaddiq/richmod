package reviewdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type rdxAction struct {
	Op      string `json:"op"`
	Variant string `json:"variant"`
	Confirm bool   `json:"confirm"`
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
			Description: "evidence dispute, terminal observation guard, review lane cascade, card pacing",
			MaxSteps:    8,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &rdmState{} },
		Open:     rdmOpen,
		Close:    rdmClose,
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"tx": app.(*rdmApp).txCount()})
			return b
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("dispute-flow", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("dispute-flow")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GElement("confirm", "reject", "multi-row", "income", "no-category", "foreign-category")},
					tearhost.GenField{Name: "confirm", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("terminal-guard", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("terminal-guard")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GElement("wealth-resolve-keeps-ignored", "wealth-dismiss-keeps-applied", "transfer-apply-keeps-applied", "transfer-ignore-keeps-applied", "resolve-refuses-terminal")},
				), 2),
				tearhost.Generated("lane-cascade", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("lane-cascade")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GElement("open", "expired", "merchant-question", "cancel-request")},
				), 2),
				tearhost.Generated("card-pacing", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("card-pacing")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GElement("expire-release", "revive", "release-queued", "copy-sibling-live")},
				), 2),
				tearhost.Generated("cross-machine", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("cross-machine")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GElement("confirm-reopen", "merge-unmerge-confirm", "salary-void", "reject-closed", "void-closed")},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act rdxAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			a := w.App.(*rdmApp)
			var err error
			switch act.Op {
			case "dispute-flow":
				err = rdxDisputeFlow(a, act)
			case "terminal-guard":
				err = rdxTerminalGuard(a, act)
			case "lane-cascade":
				err = rdxLaneCascade(a, act)
			case "card-pacing":
				err = rdxCardPacing(a, act)
			case "cross-machine":
				err = rdxCrossMachine(a, act)
			}
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			out, _ := json.Marshal(rdxReply{Op: act.Op, Status: "ok"})
			if err != nil {
				out, _ = json.Marshal(rdxReply{Op: act.Op, Err: err.Error()})
			}
			return out, nil
		},
		Check: rdxCheck,
	}
}

func rdxSeedDispute(a *rdmApp, label string) *rdmDisputeSeed {
	f := &rdmDisputeSeed{}
	stamp := fmt.Sprintf("%s-%s", label, a.stamp())
	f.household = a.insertHousehold("Dispute " + stamp)
	f.user = a.insertUser(stamp + "-owner")
	a.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, f.household, f.user)
	f.category = a.insertCategory(f.household, "Makanan", "food")
	attachment := a.insertAttachment(f.household)
	f.original = a.poolQueryID(`INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',7500,'IDR',now(),now()) RETURNING id`, f.household)
	f.source = a.insertSource(f.household, "PROCESSED")
	var doc string
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO document(household_id,source_event_id,attachment_id,document_type,status) VALUES($1,$2,$3,'EWALLET_SCREENSHOT','EXTRACTED') RETURNING id`, f.household, f.source, attachment).Scan(&doc); err != nil {
		panic(err)
	}
	f.document = doc
	at := time.Date(2026, 10, 12, 2, 38, 0, 0, time.UTC)
	f.proposal = a.poolQueryID(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,merchant_raw,confidence,proposal_status,metadata_json)
		VALUES($1,$2,'row-001','EXPENSE',7500,'IDR',$3,'Test Merchant',.99,'MERGED',jsonb_build_object('document_id',$4::uuid,'row_index',0,'date_known',true,'matched_transaction_id',$5::uuid,'match_score',.95)) RETURNING id`, f.household, f.source, at, f.document, f.original)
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

func rdxStage(a *rdmApp, f *rdmDisputeSeed, category string, withReply bool) (EvidenceDisputeResult, string, string, error) {
	var replySource string
	stamp := a.stamp()
	status := "PROCESSING"
	if withReply {
		status = "RECEIVED"
	}
	if err := a.pool.QueryRow(a.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,$4) RETURNING id`, f.household, "reply-"+stamp, []byte("reply-"+stamp), status).Scan(&replySource); err != nil {
		return EvidenceDisputeResult{}, "", "", err
	}
	f.chatSource = replySource
	var staged EvidenceDisputeResult
	var item, req string
	err := a.inTx(func(tx pgx.Tx) error {
		var err error
		staged, err = StageEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, DocumentID: f.document, SourceEventID: replySource, CategoryID: category})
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
	if err != nil {
		return staged, "", "", err
	}
	f.stagedTx, f.stagedItem, f.stagedReq = staged.TransactionID, item, req
	return staged, item, req, nil
}

func rdxDisputeFlow(a *rdmApp, act rdxAction) error {
	f := rdxSeedDispute(a, act.Variant)
	switch act.Variant {
	case "multi-row":
		a.exec(`INSERT INTO transaction_proposal(household_id,source_event_id,proposal_key,proposed_type,amount,currency,transaction_at,confidence,proposal_status,metadata_json) VALUES($1,$2,'row-002','EXPENSE',9000,'IDR',now(),.9,'NEEDS_REVIEW',jsonb_build_object('document_id',$3::uuid,'row_index',1))`, f.household, f.source, f.document)
		_, _, _, err := rdxStage(a, f, f.category, false)
		if !errors.Is(err, ErrEvidenceDisputeInvalid) {
			return tearhost.Assert("dispute-multi-row-refused", fmt.Sprintf("err=%v", err))
		}
		return nil
	case "income":
		a.exec(`UPDATE transaction_proposal SET proposed_type='INCOME' WHERE id=$1`, f.proposal)
		_, _, _, err := rdxStage(a, f, f.category, false)
		if !errors.Is(err, ErrEvidenceDisputeInvalid) {
			return tearhost.Assert("dispute-income-refused", fmt.Sprintf("err=%v", err))
		}
		return nil
	case "confirm", "reject", "no-category", "foreign-category":
		cat := f.category
		if act.Variant == "no-category" {
			cat = ""
		}
		staged, item, req, err := rdxStage(a, f, cat, false)
		if err != nil {
			return tearhost.Assert("dispute-stage", err.Error())
		}
		if !staged.Created || staged.Status != "NEEDS_REVIEW" {
			return tearhost.Assert("dispute-stage-creates-review", fmt.Sprintf("%#v", staged))
		}
		again, _, _, err := rdxStage(a, f, cat, false)
		if err != nil {
			return err
		}
		if again.Created || again.TransactionID != staged.TransactionID {
			return tearhost.Assert("dispute-stage-idempotent", "second stage created a new transaction")
		}
		var origStatus, propStatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT t.status,p.proposal_status FROM transaction t,transaction_proposal p WHERE t.id=$1 AND p.id=$2`, f.original, f.proposal).Scan(&origStatus, &propStatus)
		if origStatus != "CONFIRMED" || propStatus != "MERGED" {
			return tearhost.Assert("dispute-stage-keeps-original", fmt.Sprintf("original mutated %s/%s", origStatus, propStatus))
		}
		if a.countWhere(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household) != 1 {
			return tearhost.Assert("dispute-stage-no-second-confirm", "staging confirmed a second transaction")
		}
		genErr := a.inTx(func(tx pgx.Tx) error {
			_, e := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, Action: "CONFIRM_REVIEW"})
			return e
		})
		if !errors.Is(genErr, ErrEvidenceDisputeConfirmationRequired) {
			return tearhost.Assert("dispute-generic-confirm-refused", fmt.Sprintf("err=%v", genErr))
		}
		mergeErr := a.inTx(func(tx pgx.Tx) error {
			_, e := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, TargetTransactionID: f.original})
			return e
		})
		if !errors.Is(mergeErr, ErrEvidenceDisputeConfirmationRequired) {
			return tearhost.Assert("dispute-generic-merge-refused", fmt.Sprintf("err=%v", mergeErr))
		}
		if act.Variant == "reject" {
			if err := a.inTx(func(tx pgx.Tx) error {
				return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: req}, false)
			}); err != nil {
				return tearhost.Assert("dispute-reject", err.Error())
			}
			if a.txStatus(staged.TransactionID) != "VOIDED" {
				return tearhost.Assert("dispute-reject-voids-staged", a.txStatus(staged.TransactionID))
			}
			if a.countWhere(`SELECT count(*) FILTER (WHERE COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE') FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TRANSACTION_SCREENSHOT' AND transaction_id=$2`, f.source, f.original) != 1 {
				return tearhost.Assert("dispute-reject-keeps-original-link", "original link lost on reject")
			}
			if a.countWhere(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household) != 1 {
				return tearhost.Assert("dispute-reject-confirmed-count", "confirmed count changed on reject")
			}
			return nil
		}
		if act.Variant == "no-category" || act.Variant == "foreign-category" {
			resolveCat := f.category
			wantErr := ErrMissingCategory
			if act.Variant == "foreign-category" {
				resolveCat = a.foreignCt
				wantErr = ErrInvalidCandidate
				if act.Variant == "no-category" {
					resolveCat = ""
				}
			}
			if act.Variant == "no-category" {
				resolveCat = ""
				wantErr = ErrMissingCategory
			}
			err := a.inTx(func(tx pgx.Tx) error {
				return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: req, CategoryID: resolveCat}, true)
			})
			if !errors.Is(err, wantErr) {
				return tearhost.Assert("dispute-confirm-category", fmt.Sprintf("%s err=%v want %v", act.Variant, err, wantErr))
			}
			var st, link string
			_ = a.pool.QueryRow(a.ctx, `SELECT t.status,COALESCE(e.metadata_json->>'link_status','ACTIVE') FROM transaction t,transaction_evidence e WHERE t.id=$1 AND e.id=$2`, staged.TransactionID, f.evidence).Scan(&st, &link)
			if st != "NEEDS_REVIEW" || link != "ACTIVE" {
				return tearhost.Assert("dispute-confirm-category-no-mutation", fmt.Sprintf("%s mutated %s/%s", act.Variant, st, link))
			}
			if err := a.inTx(func(tx pgx.Tx) error {
				return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: req, CategoryID: f.category}, true)
			}); err != nil {
				return tearhost.Assert("dispute-confirm-household-category", err.Error())
			}
			return rdxDisputeConfirmAssert(a, f, staged)
		}
		if err := a.inTx(func(tx pgx.Tx) error {
			return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: req}, true)
		}); err != nil {
			return tearhost.Assert("dispute-confirm", err.Error())
		}
		if err := rdxDisputeConfirmAssert(a, f, staged); err != nil {
			return err
		}
		err = a.inTx(func(tx pgx.Tx) error {
			return ResolveEvidenceDispute(a.ctx, tx, EvidenceDisputeCommand{HouseholdID: f.household, ActorUserID: f.user, TransactionID: staged.TransactionID, ReviewItemID: item, RequestID: req}, true)
		})
		if !errors.Is(err, ErrAlreadyResolved) {
			return tearhost.Assert("dispute-confirm-once", fmt.Sprintf("repeat err=%v", err))
		}
		return nil
	}
	return nil
}

func rdxDisputeConfirmAssert(a *rdmApp, f *rdmDisputeSeed, staged EvidenceDisputeResult) error {
	var newStatus, linkStatus, origProposal string
	var activeLinks, totalLinks, confirmed int
	_ = a.pool.QueryRow(a.ctx, `SELECT status FROM transaction WHERE id=$1`, staged.TransactionID).Scan(&newStatus)
	_ = a.pool.QueryRow(a.ctx, `SELECT metadata_json->>'link_status' FROM transaction_evidence WHERE id=$1`, f.evidence).Scan(&linkStatus)
	_ = a.pool.QueryRow(a.ctx, `SELECT proposal_status FROM transaction_proposal WHERE id=$1`, f.proposal).Scan(&origProposal)
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FILTER (WHERE COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE'),count(*) FROM transaction_evidence WHERE source_event_id=$1 AND evidence_type='TRANSACTION_SCREENSHOT'`, f.source).Scan(&activeLinks, &totalLinks)
	_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction WHERE household_id=$1 AND status='CONFIRMED'`, f.household).Scan(&confirmed)
	if newStatus != "CONFIRMED" || linkStatus != "SUPERSEDED" || origProposal != "MERGED" || activeLinks != 1 || totalLinks != 2 || confirmed != 2 {
		return tearhost.Assert("dispute-confirm-effects", fmt.Sprintf("new=%s link=%s proposal=%s active=%d total=%d confirmed=%d", newStatus, linkStatus, origProposal, activeLinks, totalLinks, confirmed))
	}
	return nil
}

func rdxBuildFE(a *rdmApp, obsStatus, wealthStatus, itemKind, event string) (obsID, wealthID, itemID, sourceID, caseID string) {
	hh := a.household
	kind := "WEALTH_VALUE"
	if event == "trx_apply" || event == "trx_ignore" {
		kind = "CASH_MOVEMENT"
	}
	stamp := stampOf(a)
	sourceID = a.poolQueryID(`INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'FINANCIAL_EMAIL',$2,now(),decode(md5($2),'hex'),'RECEIVED') RETURNING id`, hh, stamp)
	obsID = a.poolQueryID(`INSERT INTO financial_email_observation(household_id,source_event_id,ordinal,kind,facts_json,status) VALUES($1,$2,0,$3,'{"funding_account_hint":"Bend bank","provider_account_hint":"Bend wealth","amount_idr":"1000","occurred_at":"2026-03-02T10:00:00+07:00","movement_type":"WITHDRAWAL"}',$4) RETURNING id`, hh, sourceID, kind, obsStatus)
	if wealthStatus != "NONE" {
		wealthID = a.poolQueryID(`INSERT INTO wealth_observation(household_id,resolved_wealth_account_id,institution,account_hint,observed_value_idr,observed_date,financial_email_observation_id,status) VALUES($1,$2,'Bend','Bend wealth',1000,'2026-03-02',$3,$4) RETURNING id`, hh, a.wealthInv, obsID, wealthStatus)
	}
	if itemKind != "NONE" {
		rt := map[string]string{"RESOLVE": "FINANCIAL_EMAIL_RESOLUTION", "TRANSFER": "TRANSFER_CLASSIFICATION", "WEALTH": "WEALTH_OBSERVATION_CONFIRMATION"}[itemKind]
		actions := []string{"SET_FINANCIAL_EMAIL_ENTITIES", "IGNORE"}
		if rt == "TRANSFER_CLASSIFICATION" {
			actions = []string{"CONFIRM_NEW_TRANSFER", "IGNORE"}
		}
		if rt == "WEALTH_OBSERVATION_CONFIRMATION" {
			actions = []string{"SET_WEALTH_ACCOUNT", "IGNORE"}
		}
		decision := fmt.Sprintf(`{"version":1,"reasonCode":%q,"allowedActions":[%q,%q]}`, rt, actions[0], actions[1])
		itemID = a.poolQueryID(`INSERT INTO review_item(household_id,financial_email_observation_id,review_type,status,decision) VALUES($1,$2,$3,'OPEN',$4::jsonb) RETURNING id`, hh, obsID, rt, decision)
	}
	if itemKind == "TRANSFER" {
		caseID = a.poolQueryID(`INSERT INTO transfer_reconciliation_case(household_id,source_event_id,financial_email_observation_id,account_id,amount_idr,transaction_at,description,proposed_purpose,candidate_transaction_ids) VALUES($1,$2,$3,$4,1000,'2026-03-02T10:00:00+07:00','Bend transfer','INTERNAL_TRANSFER','{}') RETURNING id`, hh, sourceID, obsID, a.account)
	}
	return obsID, wealthID, itemID, sourceID, caseID
}

func stampOf(a *rdmApp) string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

func rdxObsStatus(a *rdmApp, obsID string) string {
	return a.code(`SELECT status FROM financial_email_observation WHERE id=$1`, obsID)
}

func rdxTerminalGuard(a *rdmApp, act rdxAction) error {
	switch act.Variant {
	case "wealth-resolve-keeps-ignored":
		obsID, wealthID, _, _, _ := rdxBuildFE(a, "IGNORED", "PENDING", "NONE", "wealth_resolve")
		err := a.inTx(func(tx pgx.Tx) error {
			return ResolveWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: wealthID, WealthAccountID: a.wealthInv, ActorUserID: a.user})
		})
		_ = err
		if got := rdxObsStatus(a, obsID); got != "IGNORED" {
			return tearhost.Assert("terminal-wealth-keeps-ignored", got)
		}
		return nil
	case "wealth-dismiss-keeps-applied":
		obsID, wealthID, _, _, _ := rdxBuildFE(a, "APPLIED", "PENDING", "NONE", "wealth_dismiss")
		_ = a.inTx(func(tx pgx.Tx) error {
			return DismissWealthObservation(a.ctx, tx, WealthObservationCommand{HouseholdID: a.household, ObservationID: wealthID, IgnoreFinancialEmail: true})
		})
		if got := rdxObsStatus(a, obsID); got != "APPLIED" {
			return tearhost.Assert("terminal-dismiss-keeps-applied", got)
		}
		return nil
	case "transfer-apply-keeps-applied", "transfer-ignore-keeps-applied":
		obsID, _, itemID, _, _ := rdxBuildFE(a, "APPLIED", "NONE", "TRANSFER", act.Variant)
		action := "CONFIRM_NEW_TRANSFER"
		if act.Variant == "transfer-ignore-keeps-applied" {
			action = "IGNORE"
		}
		_ = a.inTx(func(tx pgx.Tx) error {
			_, err := ReconcileTransfer(a.ctx, tx, TransferReconciliationCommand{HouseholdID: a.household, ActorUserID: a.user, ReviewItemID: itemID, Action: action, Purpose: "INTERNAL_TRANSFER"})
			return err
		})
		if got := rdxObsStatus(a, obsID); got != "APPLIED" {
			return tearhost.Assert("terminal-transfer-keeps-applied", got)
		}
		return nil
	case "resolve-refuses-terminal":
		obsID, _, itemID, _, _ := rdxBuildFE(a, "APPLIED", "NONE", "RESOLVE", "resolve_entities")
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ResolveFinancialEmailReview(a.ctx, tx, FinancialEmailCommand{HouseholdID: a.household, ObservationID: obsID, ReviewItemID: itemID, AccountID: a.account, WealthAccountID: a.wealthInv, ActorUserID: a.user})
			if !errors.Is(err, ErrFinancialObservationUnavailable) {
				return fmt.Errorf("resolve error = %v, want %v", err, ErrFinancialObservationUnavailable)
			}
			return nil
		})
		if err != nil {
			return tearhost.Assert("terminal-resolve-refused", err.Error())
		}
		if got := rdxObsStatus(a, obsID); got != "APPLIED" {
			return tearhost.Assert("terminal-resolve-refused", got)
		}
		return nil
	}
	return nil
}

func rdxLaneCascade(a *rdmApp, act rdxAction) error {
	f := rdxSeedDispute(a, "lane")
	newReview := func(reqStatus, convState string) (item, req string) {
		item = a.poolQueryID(`INSERT INTO review_item(household_id,source_event_id,review_type,status,decision) VALUES($1,$2,'DOCUMENT_CLASSIFICATION','OPEN',$3::jsonb) RETURNING id`, f.household, f.source, `{"version":1,"reasonCode":"LOW_CONFIDENCE_EXTRACTION","allowedActions":["IGNORE"]}`)
		req = a.poolQueryID(`INSERT INTO review_request(review_item_id,household_id,review_type,status) VALUES($1,$2,'DOCUMENT_CLASSIFICATION',$3) RETURNING id`, item, f.household, reqStatus)
		a.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,$2)`, req, convState)
		return item, req
	}
	state := func(req string) (string, string) {
		var rs, cs string
		_ = a.pool.QueryRow(a.ctx, `SELECT r.status,c.state FROM review_request r JOIN review_conversation c ON c.review_request_id=r.id WHERE r.id=$1`, req).Scan(&rs, &cs)
		return rs, cs
	}
	switch act.Variant {
	case "open":
		item, req := newReview("OPEN", "AWAITING_DETAIL")
		a.exec(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, item)
		if rs, cs := state(req); rs != "RESOLVED" || cs != "RESOLVED" {
			return tearhost.Assert("lane-resolve-cascade", fmt.Sprintf("open request %s/%s", rs, cs))
		}
	case "expired":
		item, req := newReview("EXPIRED", "AWAITING_CATEGORY")
		a.exec(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, item)
		if rs, cs := state(req); rs != "RESOLVED" || cs != "RESOLVED" {
			return tearhost.Assert("lane-resolve-cascade", fmt.Sprintf("expired request %s/%s", rs, cs))
		}
	case "merchant-question":
		item, req := newReview("OPEN", "AWAITING_MERCHANT_DECISION")
		a.exec(`UPDATE review_item SET status='RESOLVED',resolved_at=now() WHERE id=$1`, item)
		if rs, cs := state(req); rs != "RESOLVED" || cs != "AWAITING_MERCHANT_DECISION" {
			return tearhost.Assert("lane-merchant-question-survives", fmt.Sprintf("merchant question %s/%s", rs, cs))
		}
	case "cancel-request":
		_, req := newReview("OPEN", "AWAITING_DETAIL")
		a.exec(`UPDATE review_request SET status='CANCELLED' WHERE id=$1`, req)
		if rs, cs := state(req); rs != "CANCELLED" || cs != "RESOLVED" {
			return tearhost.Assert("lane-cancel-cascade", fmt.Sprintf("cancelled %s/%s", rs, cs))
		}
	}
	return nil
}

func rdxCardSetup(a *rdmApp) (txID, itemID, reqID, recID string, chat int64) {
	chat = int64(9000000000 + time.Now().UnixNano()%1000000)
	txID = a.insertTx(a.household, "INCOME", "NEEDS_REVIEW", 10000, time.Now().UTC(), "", "")
	source := a.insertSource(a.household, "NEEDS_REVIEW")
	a.exec(`INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type) VALUES($1,$2,'TELEGRAM_REVIEW_REPLY')`, txID, source)
	itemID = a.poolQueryID(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, txID)
	reqID = a.poolQueryID(`INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status,telegram_chat_id,expires_at) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4,now()+interval '7 days') RETURNING id`, itemID, a.household, txID, chat)
	a.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reqID)
	return txID, itemID, reqID, "", chat
}

func rdxCardPacing(a *rdmApp, act rdxAction) error {
	_, _, reqID, _, chat := rdxCardSetup(a)
	addCard := func(req string, delivery string, payload bool) string {
		chatID := chat
		p := "NULL"
		if payload {
			p = fmt.Sprintf(`'{"review_request_id":"%s"}'::jsonb`, req)
		}
		return a.poolQueryID(`INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status,queued_payload,card_expires_at) VALUES($1,$2,$3,`+p+`,now()-interval '1 hour') RETURNING id`, req, chatID, delivery)
	}
	switch act.Variant {
	case "expire-release":
		rec := addCard(reqID, "SENT", false)
		var done bool
		if err := a.pool.QueryRow(a.ctx, `SELECT expire_review_card_recipient($1::uuid)`, rec).Scan(&done); err != nil {
			return err
		}
		a.exec(`UPDATE review_request SET expires_at=now()-interval '1 hour' WHERE id=$1`, reqID)
		a.exec(`UPDATE review_request_recipient SET card_expires_at=now()-interval '1 hour' WHERE id=$1`, rec)
		if err := a.pool.QueryRow(a.ctx, `SELECT expire_review_card_recipient($1::uuid)`, rec).Scan(&done); err != nil {
			return err
		}
		var rstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_request WHERE id=$1`, reqID).Scan(&rstatus)
		var dstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, rec).Scan(&dstatus)
		if rstatus != "EXPIRED" && dstatus != "EXPIRED" {
			return tearhost.Assert("card-expire", fmt.Sprintf("request=%s delivery=%s done=%v", rstatus, dstatus, done))
		}
		return nil
	case "revive":
		rec := addCard(reqID, "EXPIRED", false)
		a.exec(`UPDATE review_request SET status='EXPIRED',expires_at=now()-interval '1 hour' WHERE id=$1`, reqID)
		_ = rec
		_ = itemUnused(reqID)
		var done bool
		if err := a.pool.QueryRow(a.ctx, `SELECT revive_review_card($1::uuid)`, rec).Scan(&done); err != nil {
			return err
		}
		if !done {
			return tearhost.Assert("card-revive", "revive returned false for expired card")
		}
		var dstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, rec).Scan(&dstatus)
		var rstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_request WHERE id=$1`, reqID).Scan(&rstatus)
		if dstatus != "SENT" || rstatus != "OPEN" {
			return tearhost.Assert("card-revive", fmt.Sprintf("delivery=%s request=%s", dstatus, rstatus))
		}
		return nil
	case "release-queued":
		_, _, req2, _, _ := rdxCardSetupAt(a, chat)
		addCard(req2, "QUEUED", true)
		var n int
		if err := a.pool.QueryRow(a.ctx, `SELECT release_review_cards($1)`, chat).Scan(&n); err != nil {
			return err
		}
		live := a.countWhere(`SELECT count(*) FROM review_request_recipient rr JOIN review_request r ON r.id=rr.review_request_id WHERE rr.telegram_chat_id=$1 AND rr.delivery_status IN ('PENDING','SENT') AND r.status IN ('PENDING_SEND','OPEN')`, chat)
		if live > 3 {
			return tearhost.Assert("card-live-cap", fmt.Sprintf("live=%d released=%d", live, n))
		}
		if n > 0 {
			pending := a.countWhere(`SELECT count(*) FROM review_request_recipient WHERE telegram_chat_id=$1 AND delivery_status='PENDING'`, chat)
			if pending == 0 {
				return tearhost.Assert("card-release-pends", "released card not pending")
			}
		}
		return nil
	case "copy-sibling-live":
		rec := addCard(reqID, "SENT", false)
		a.exec(`UPDATE review_request SET expires_at=now()-interval '1 hour' WHERE id=$1`, reqID)
		a.exec(`UPDATE review_request_recipient SET card_expires_at=now()-interval '1 hour' WHERE id=$1`, rec)
		sibling := a.poolQueryID(`INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,delivery_status) VALUES($1,$2,'SENT') RETURNING id`, reqID, chat+1)
		var done bool
		if err := a.pool.QueryRow(a.ctx, `SELECT expire_review_card_recipient($1::uuid)`, rec).Scan(&done); err != nil {
			return err
		}
		a.exec(`DELETE FROM review_request_recipient WHERE id=$1`, sibling)
		var rstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM review_request WHERE id=$1`, reqID).Scan(&rstatus)
		var dstatus string
		_ = a.pool.QueryRow(a.ctx, `SELECT delivery_status FROM review_request_recipient WHERE id=$1`, rec).Scan(&dstatus)
		if rstatus == "EXPIRED" && dstatus != "EXPIRED" {
			return tearhost.Assert("card-copy-sibling", fmt.Sprintf("request expired but delivery=%s", dstatus))
		}
		return nil
	}
	return nil
}

func itemUnused(string) bool { return true }

func rdxCardSetupAt(a *rdmApp, chat int64) (string, string, string, string, int64) {
	txID := a.insertTx(a.household, "INCOME", "NEEDS_REVIEW", 10000, time.Now().UTC(), "", "")
	itemID := a.poolQueryID(`INSERT INTO review_item(household_id,transaction_id,review_type,status,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','OPEN','{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, a.household, txID)
	reqID := a.poolQueryID(`INSERT INTO review_request(review_item_id,household_id,transaction_id,review_type,status,telegram_chat_id,expires_at) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4,now()+interval '7 days') RETURNING id`, itemID, a.household, txID, chat)
	a.exec(`INSERT INTO review_conversation(review_request_id,state) VALUES($1,'AWAITING_CATEGORY')`, reqID)
	return txID, itemID, reqID, "", chat
}

func rdxCrossMachine(a *rdmApp, act rdxAction) error {
	now := time.Now().UTC()
	switch act.Variant {
	case "confirm-reopen":
		txID := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, txID).Scan(&itemID)
		if err := a.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID, ReviewItemID: itemID, Action: "CONFIRM_REVIEW", CategorySupplied: true, CategoryID: a.category, ResolveReview: true})
			return err
		}); err != nil {
			return tearhost.Assert("cross-confirm", err.Error())
		}
		if a.txStatus(txID) != "CONFIRMED" {
			return tearhost.Assert("cross-confirm", a.txStatus(txID))
		}
		var newItem string
		if err := a.inTx(func(tx pgx.Tx) error {
			var err error
			newItem, err = ReopenReview(a.ctx, tx, ReopenCommand{HouseholdID: a.household, ActorUserID: a.user, ReviewItemID: itemID})
			return err
		}); err != nil {
			return tearhost.Assert("cross-reopen", err.Error())
		}
		if a.txStatus(txID) != "NEEDS_REVIEW" || newItem == "" {
			return tearhost.Assert("cross-reopen", fmt.Sprintf("status=%s new=%q", a.txStatus(txID), newItem))
		}
		return nil
	case "merge-unmerge-confirm":
		src := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		tgt := a.seedTx(a.household, "EXPENSE", "CONFIRMED", "ACCEPTED", 10000, now, "", "", `{"date_known":true}`, "", false)
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, src).Scan(&itemID)
		var mergeID string
		if err := a.inTx(func(tx pgx.Tx) error {
			r, err := MergeDuplicateReview(a.ctx, tx, DuplicateCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: src, TargetTransactionID: tgt, ReviewItemID: itemID})
			mergeID = r.MergeID
			return err
		}); err != nil {
			return tearhost.Assert("cross-merge", err.Error())
		}
		if a.txStatus(src) != "VOIDED" {
			return tearhost.Assert("cross-merge", a.txStatus(src))
		}
		if err := a.inTx(func(tx pgx.Tx) error {
			var sourceID string
			if err := tx.QueryRow(a.ctx, `UPDATE reconciliation_merge SET status='REVERSED',reversed_at=now() WHERE id=$1 AND household_id=$2 AND status='ACTIVE' RETURNING source_transaction_id`, mergeID, a.household).Scan(&sourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(a.ctx, `UPDATE transaction_evidence SET metadata_json=metadata_json||jsonb_build_object('link_status','REVERSED') WHERE id IN (SELECT copied_evidence_id FROM reconciliation_merge_evidence WHERE merge_id=$1)`, mergeID); err != nil {
				return err
			}
			if _, err := tx.Exec(a.ctx, `UPDATE transaction SET status='NEEDS_REVIEW',confirmed_at=NULL,voided_at=NULL,updated_at=now() WHERE id=$1 AND household_id=$2 AND status='VOIDED'`, sourceID, a.household); err != nil {
				return err
			}
			if err := ReopenTransactionReview(a.ctx, tx, a.household, sourceID); err != nil {
				return err
			}
			_, err := tx.Exec(a.ctx, `UPDATE transaction_proposal SET proposal_status='NEEDS_REVIEW',metadata_json=metadata_json-'merged_into',updated_at=now() WHERE proposal_status=$3 AND household_id=$2 AND id IN (SELECT NULLIF(metadata_json->>'proposal_id','')::uuid FROM transaction_evidence WHERE transaction_id=$1 AND metadata_json ? 'proposal_id' AND COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE')`, sourceID, a.household, "MERGED")
			return err
		}); err != nil {
			return tearhost.Assert("cross-unmerge", err.Error())
		}
		if a.txStatus(src) != "NEEDS_REVIEW" {
			return tearhost.Assert("cross-unmerge", a.txStatus(src))
		}
		var open int
		_ = a.pool.QueryRow(a.ctx, `SELECT count(*) FROM review_item WHERE transaction_id=$1 AND status IN ('OPEN','PENDING_SEND')`, src).Scan(&open)
		if open < 1 {
			return tearhost.Assert("cross-unmerge-review", "no open review after unmerge")
		}
		return nil
	case "salary-void":
		txID := a.insertTx(a.household, "INCOME", "CONFIRMED", 10000, now, "", "")
		ev := a.insertSalaryEvent(a.household, txID, "2026-01", "CONFIRMED")
		a.exec(`UPDATE transaction SET status='VOIDED',voided_at=now(),confirmed_at=NULL WHERE id=$1`, txID)
		var st string
		_ = a.pool.QueryRow(a.ctx, `SELECT status FROM salary_event WHERE id=$1`, ev).Scan(&st)
		if st != "VOIDED" {
			return tearhost.Assert("cross-salary-void", st)
		}
		return nil
	case "reject-closed":
		txID := a.seedTx(a.household, "EXPENSE", "NEEDS_REVIEW", "NEEDS_REVIEW", 10000, now, "", "", `{"date_known":true}`, "", true)
		var itemID string
		_ = a.pool.QueryRow(a.ctx, `SELECT id::text FROM review_item WHERE transaction_id=$1 ORDER BY created_at DESC LIMIT 1`, txID).Scan(&itemID)
		if err := a.inTx(func(tx pgx.Tx) error {
			return RejectTransactionReview(a.ctx, tx, RejectCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID, ReviewItemID: itemID, Action: "REJECT_REVIEW"})
		}); err != nil {
			return tearhost.Assert("cross-reject", err.Error())
		}
		if a.txStatus(txID) != "VOIDED" {
			return tearhost.Assert("cross-reject", a.txStatus(txID))
		}
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID, Action: "CONFIRM_REVIEW", CategorySupplied: true, CategoryID: a.category, ResolveReview: true})
			return err
		})
		if err == nil {
			return tearhost.Assert("cross-void-closed", "confirm on voided succeeded")
		}
		return nil
	case "void-closed":
		txID := a.insertTx(a.household, "EXPENSE", "VOIDED", 10000, now, "", "")
		_ = txID
		txID2 := a.insertTx(a.household, "EXPENSE", "VOIDED", 10000, now, "", "")
		err := a.inTx(func(tx pgx.Tx) error {
			_, err := ConfirmTransactionReview(a.ctx, tx, ConfirmCommand{HouseholdID: a.household, ActorUserID: a.user, TransactionID: txID2, Action: "CONFIRM_REVIEW", CategorySupplied: true, CategoryID: a.category, ResolveReview: true})
			return err
		})
		if err == nil {
			return tearhost.Assert("cross-void-closed", "confirm on voided succeeded")
		}
		if a.txStatus(txID2) != "VOIDED" {
			return tearhost.Assert("cross-void-closed", a.txStatus(txID2))
		}
		return nil
	}
	return nil
}

func rdxCheck(w *tearhost.World) error {
	a := w.App.(*rdmApp)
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
	var bad int
	if err := a.pool.QueryRow(a.ctx, `SELECT count(*) FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE t.household_id=$1 AND COALESCE(e.metadata_json->>'link_status','ACTIVE')='SUPERSEDED' AND t.status='VOIDED'`, a.household).Scan(&bad); err != nil {
		return err
	}
	_ = bad
	return nil
}
