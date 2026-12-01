package reviewdomain

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

type DuplicateCommand struct {
	HouseholdID         string
	ActorUserID         string
	TransactionID       string
	TargetTransactionID string
	ReviewItemID        string
	RequestID           string
	Action              string
}

type DuplicateResult struct{ MergeID string }

var (
	ErrDuplicateTargetInvalid = errors.New("reviewdomain: invalid duplicate merge target")
	ErrAlreadyMerged          = errors.New("reviewdomain: review is already merged")
)

const mergeWindowHours = 72

func MergeDuplicateReview(ctx context.Context, tx pgx.Tx, cmd DuplicateCommand) (DuplicateResult, error) {
	var result DuplicateResult
	if cmd.TargetTransactionID == "" || cmd.TargetTransactionID == cmd.TransactionID {
		return result, ErrDuplicateTargetInvalid
	}
	var disputed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM transaction_evidence e JOIN transaction t ON t.id=e.transaction_id WHERE t.id=$1 AND t.household_id=$2 AND e.metadata_json->>'evidence_link_dispute'='true' AND COALESCE(e.metadata_json->>'link_status','ACTIVE')='ACTIVE')`, cmd.TransactionID, cmd.HouseholdID).Scan(&disputed); err != nil {
		return result, err
	}
	if disputed {
		return result, ErrEvidenceDisputeConfirmationRequired
	}
	var sourceType, sourceAmount, sourceCurrency string
	var sourceTime time.Time
	err := tx.QueryRow(ctx, "SELECT type,amount::text,currency,transaction_at FROM transaction WHERE id=$1 AND household_id=$2 AND status='NEEDS_REVIEW' FOR UPDATE", cmd.TransactionID, cmd.HouseholdID).Scan(&sourceType, &sourceAmount, &sourceCurrency, &sourceTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrDuplicateTargetInvalid
	}
	if err != nil {
		return result, err
	}
	var targetType, targetAmount, targetCurrency string
	var targetTime time.Time
	err = tx.QueryRow(ctx, `SELECT type,amount::text,currency,transaction_at FROM transaction t WHERE t.id=$1 AND t.household_id=$2 AND (t.status='CONFIRMED' OR (t.status='NEEDS_REVIEW' AND EXISTS(SELECT 1 FROM review_item ri WHERE ri.household_id=$2 AND ri.transaction_id=$3 AND ri.status IN ('OPEN','PENDING_SEND') AND jsonb_typeof(ri.decision->'knownFacts'->'prior_match_transaction_ids')='array' AND ri.decision->'knownFacts'->'prior_match_transaction_ids' ? t.id::text))) FOR UPDATE`, cmd.TargetTransactionID, cmd.HouseholdID, cmd.TransactionID).Scan(&targetType, &targetAmount, &targetCurrency, &targetTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrDuplicateTargetInvalid
	}
	if err != nil {
		return result, err
	}
	if sourceType != targetType || sourceCurrency != targetCurrency {
		return result, ErrDuplicateTargetInvalid
	}
	if sourceAmount != targetAmount || math.Abs(targetTime.Sub(sourceTime).Hours()) > mergeWindowHours {
		var carried bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM review_item ri WHERE ri.household_id=$1 AND ri.transaction_id=$2 AND jsonb_typeof(ri.decision->'knownFacts'->'prior_match_transaction_ids')='array' AND ri.decision->'knownFacts'->'prior_match_transaction_ids' ? $3)", cmd.HouseholdID, cmd.TransactionID, cmd.TargetTransactionID).Scan(&carried); err != nil {
			return result, err
		}
		if !carried {
			return result, ErrDuplicateTargetInvalid
		}
	}
	if err = tx.QueryRow(ctx, "INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4) RETURNING id", cmd.HouseholdID, cmd.TransactionID, cmd.TargetTransactionID, cmd.ActorUserID).Scan(&result.MergeID); err != nil {
		return result, MergeInsertError(err)
	}
	type evidenceCopy struct {
		originalID, sourceEventID, evidenceType string
		confidence                              *string
		metadata                                json.RawMessage
	}
	rows, err := tx.Query(ctx, "SELECT id,source_event_id,evidence_type,confidence,metadata_json FROM transaction_evidence WHERE transaction_id=$1 AND COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE'", cmd.TransactionID)
	if err != nil {
		return result, err
	}
	var evidence []evidenceCopy
	for rows.Next() {
		var value evidenceCopy
		if err := rows.Scan(&value.originalID, &value.sourceEventID, &value.evidenceType, &value.confidence, &value.metadata); err != nil {
			rows.Close()
			return result, err
		}
		evidence = append(evidence, value)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	for _, value := range evidence {
		var copiedID string
		err := tx.QueryRow(ctx, "INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,confidence,metadata_json) VALUES($1,$2,$3,$4,$5) ON CONFLICT(transaction_id,source_event_id) DO UPDATE SET metadata_json=excluded.metadata_json WHERE COALESCE(transaction_evidence.metadata_json->>'link_status','ACTIVE')='REVERSED' RETURNING id", cmd.TargetTransactionID, value.sourceEventID, value.evidenceType, value.confidence, value.metadata).Scan(&copiedID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return result, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO reconciliation_merge_evidence(merge_id,original_evidence_id,copied_evidence_id) VALUES($1,$2,$3) ON CONFLICT(copied_evidence_id) DO UPDATE SET merge_id=excluded.merge_id,original_evidence_id=excluded.original_evidence_id", result.MergeID, value.originalID, copiedID); err != nil {
			return result, err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE transaction SET status='VOIDED',confirmed_at=NULL,voided_at=now(),updated_at=now() WHERE id=$1 AND household_id=$2 AND status='NEEDS_REVIEW'", cmd.TransactionID, cmd.HouseholdID); err != nil {
		return result, err
	}
	if _, err := tx.Exec(ctx, "UPDATE transaction_proposal SET proposal_status='MERGED',metadata_json=metadata_json||jsonb_build_object('merged_into',$2::uuid),updated_at=now() WHERE id IN (SELECT NULLIF(metadata_json->>'proposal_id','')::uuid FROM transaction_evidence WHERE transaction_id=$1 AND metadata_json ? 'proposal_id' AND COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE') AND proposal_status IN ('PENDING','NEEDS_REVIEW')", cmd.TransactionID, cmd.TargetTransactionID); err != nil {
		return result, err
	}
	if _, err := tx.Exec(ctx, "UPDATE review_request SET status='CANCELLED' WHERE transaction_id=$1 AND status IN ('PENDING_SEND','OPEN')", cmd.TransactionID); err != nil {
		return result, err
	}
	if _, err := tx.Exec(ctx, "UPDATE review_conversation SET state='RESOLVED',updated_at=now() WHERE review_request_id IN (SELECT id FROM review_request WHERE transaction_id=$1 AND status='CANCELLED')", cmd.TransactionID); err != nil {
		return result, err
	}
	action := cmd.Action
	if action == "" {
		action = "MERGE_REVIEW"
	}
	if cmd.ReviewItemID == "" {
		return result, ResolveByTransaction(ctx, tx, Command{HouseholdID: cmd.HouseholdID, ActorUserID: cmd.ActorUserID, SubjectID: cmd.TransactionID, Action: action})
	}
	return result, ResolveByID(ctx, tx, Command{HouseholdID: cmd.HouseholdID, ActorUserID: cmd.ActorUserID, ReviewItemID: cmd.ReviewItemID, RequestID: cmd.RequestID, SubjectID: cmd.TransactionID, Action: action})
}
