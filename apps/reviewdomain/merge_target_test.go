package reviewdomain

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMergeInsertErrorNamesEachDatabaseRefusal(t *testing.T) {
	other := errors.New("connection reset")
	for _, row := range []struct {
		name string
		err  error
		want error
	}{
		{"source with a salary event", &pgconn.PgError{Code: "23514", ConstraintName: "reconciliation_merge_source_without_salary"}, ErrMergeSourceHasSalary},
		{"voided target", &pgconn.PgError{Code: "23514", ConstraintName: "reconciliation_merge_target_not_voided"}, ErrMergeTargetVoided},
		{"merge cycle", &pgconn.PgError{Code: "23514", ConstraintName: "reconciliation_merge_acyclic"}, ErrMergeCycle},
		{"second active merge of the source", &pgconn.PgError{Code: "23505", ConstraintName: "reconciliation_merge_active_source_unique"}, ErrAlreadyMerged},
		{"unrelated failure", other, other},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := MergeInsertError(row.err); !errors.Is(got, row.want) {
				t.Fatalf("MergeInsertError = %v, want %v", got, row.want)
			}
		})
	}
}
