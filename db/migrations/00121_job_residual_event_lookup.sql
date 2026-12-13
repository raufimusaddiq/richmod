-- +goose NO TRANSACTION
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS job_residual_event_lookup_idx ON job ((payload_json->>'end_salary_event_id'), ((COALESCE((payload_json->>'end_salary_event_revision')::int,0)))) WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS job_residual_event_lookup_idx;