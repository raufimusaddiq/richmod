-- +goose Up
ALTER TABLE salary_event ADD COLUMN revision INTEGER NOT NULL DEFAULT 0;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION sync_salary_event_status() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'VOIDED' THEN
        UPDATE salary_event SET status = 'VOIDED' WHERE transaction_id = NEW.id AND status <> 'VOIDED';
    ELSIF NEW.status = 'CONFIRMED' THEN
        UPDATE salary_event SET status = 'CONFIRMED', revision = revision + 1 WHERE transaction_id = NEW.id AND status <> 'CONFIRMED';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

DROP INDEX job_cycle_residual_event_unique;
CREATE UNIQUE INDEX job_cycle_residual_event_unique ON job ((payload_json->>'end_salary_event_id'), ((COALESCE((payload_json->>'end_salary_event_revision')::int,0)))) WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status IN ('PENDING','RUNNING','SUCCEEDED');

-- +goose Down
DROP INDEX job_cycle_residual_event_unique;
CREATE UNIQUE INDEX job_cycle_residual_event_unique ON job ((payload_json->>'end_salary_event_id')) WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND status IN ('PENDING','RUNNING','SUCCEEDED');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION sync_salary_event_status() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'VOIDED' THEN
        UPDATE salary_event SET status = 'VOIDED' WHERE transaction_id = NEW.id AND status <> 'VOIDED';
    ELSIF NEW.status = 'CONFIRMED' THEN
        UPDATE salary_event SET status = 'CONFIRMED' WHERE transaction_id = NEW.id AND status <> 'CONFIRMED';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

ALTER TABLE salary_event DROP COLUMN revision;
