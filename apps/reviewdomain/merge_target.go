package reviewdomain

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrMergeTargetActive = errors.New("reviewdomain: transaction is the target of an active merge")

const mergeTargetConstraint = "transaction_active_merge_target"

func MergeTargetError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" && pgErr.ConstraintName == mergeTargetConstraint {
		return ErrMergeTargetActive
	}
	return err
}

var (
	ErrMergeSourceHasSalary = errors.New("reviewdomain: a transaction with a salary event cannot be merged")
	ErrMergeTargetVoided    = errors.New("reviewdomain: a voided transaction cannot be a merge target")
	ErrMergeCycle           = errors.New("reviewdomain: the merge would close a merge cycle")
)

var mergeInsertRefusals = map[string]error{
	"reconciliation_merge_source_without_salary": ErrMergeSourceHasSalary,
	"reconciliation_merge_target_not_voided":     ErrMergeTargetVoided,
	"reconciliation_merge_acyclic":               ErrMergeCycle,
}

func MergeInsertError(err error) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return err
	}
	if pgErr.Code == "23505" {
		return ErrAlreadyMerged
	}
	if refusal, ok := mergeInsertRefusals[pgErr.ConstraintName]; ok && pgErr.Code == "23514" {
		return refusal
	}
	return err
}

func ActiveMergeTarget(ctx context.Context, tx pgx.Tx, householdID, transactionID string) (bool, error) {
	var protected bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reconciliation_merge m WHERE m.household_id=$1 AND m.target_transaction_id=$2 AND m.status='ACTIVE')
		AND NOT EXISTS(SELECT 1 FROM reconciliation_merge s WHERE s.household_id=$1 AND s.source_transaction_id=$2 AND s.status='ACTIVE')`, householdID, transactionID).Scan(&protected)
	return protected, err
}
