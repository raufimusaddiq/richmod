-- +goose Up

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enforce_transaction_status_transition() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = OLD.status THEN
        RETURN NEW;
    END IF;
    IF (OLD.status, NEW.status) NOT IN (
        ('NEEDS_REVIEW','CONFIRMED'), ('NEEDS_REVIEW','VOIDED'),
        ('CONFIRMED','VOIDED'), ('CONFIRMED','NEEDS_REVIEW'),
        ('VOIDED','NEEDS_REVIEW')
    ) THEN
        RAISE EXCEPTION 'illegal transaction status transition % -> %', OLD.status, NEW.status
            USING ERRCODE = 'check_violation', TABLE = 'transaction', COLUMN = 'status';
    END IF;
    IF NEW.status = 'VOIDED'
       AND EXISTS (SELECT 1 FROM reconciliation_merge m
                   WHERE m.target_transaction_id = NEW.id AND m.status = 'ACTIVE')
       AND NOT EXISTS (SELECT 1 FROM reconciliation_merge s
                       WHERE s.source_transaction_id = NEW.id AND s.status = 'ACTIVE') THEN
        RAISE EXCEPTION 'transaction is the target of an active reconciliation merge'
            USING ERRCODE = 'check_violation', TABLE = 'transaction', CONSTRAINT = 'transaction_active_merge_target';
    END IF;
    IF OLD.status = 'VOIDED'
       AND (NOT EXISTS (SELECT 1 FROM reconciliation_merge r
                        WHERE r.source_transaction_id = NEW.id AND r.status = 'REVERSED' AND r.reversed_at = now())
            OR EXISTS (SELECT 1 FROM reconciliation_merge a
                       WHERE a.source_transaction_id = NEW.id AND a.status = 'ACTIVE')) THEN
        RAISE EXCEPTION 'a voided transaction returns to review only when, in this same database transaction, a reconciliation merge with it as source was set REVERSED with reversed_at = now() and no ACTIVE merge from it remains'
            USING ERRCODE = 'check_violation', TABLE = 'transaction', CONSTRAINT = 'transaction_revive_requires_merge_reversal';
    END IF;
    IF OLD.status = 'CONFIRMED' AND NEW.status = 'NEEDS_REVIEW'
       AND EXISTS (SELECT 1 FROM salary_event se WHERE se.transaction_id = NEW.id AND se.status = 'CONFIRMED') THEN
        RAISE EXCEPTION 'a transaction with a confirmed salary event cannot return to review'
            USING ERRCODE = 'check_violation', TABLE = 'transaction', CONSTRAINT = 'transaction_confirmed_salary_event';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION enforce_reconciliation_merge_target() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status <> 'ACTIVE' THEN
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.status = 'ACTIVE'
       AND OLD.source_transaction_id = NEW.source_transaction_id
       AND OLD.target_transaction_id = NEW.target_transaction_id THEN
        RETURN NEW;
    END IF;
    IF EXISTS (SELECT 1 FROM salary_event se WHERE se.transaction_id = NEW.source_transaction_id) THEN
        RAISE EXCEPTION 'a transaction with a salary event of any status cannot be a reconciliation merge source'
            USING ERRCODE = 'check_violation', TABLE = 'reconciliation_merge', CONSTRAINT = 'reconciliation_merge_source_without_salary';
    END IF;
    IF EXISTS (SELECT 1 FROM transaction t WHERE t.id = NEW.target_transaction_id AND t.status = 'VOIDED') THEN
        RAISE EXCEPTION 'a reconciliation merge cannot target a voided transaction'
            USING ERRCODE = 'check_violation', TABLE = 'reconciliation_merge', CONSTRAINT = 'reconciliation_merge_target_not_voided';
    END IF;
    IF EXISTS (
        WITH RECURSIVE downstream(transaction_id) AS (
            SELECT NEW.target_transaction_id
            UNION
            SELECT m.target_transaction_id
            FROM reconciliation_merge m JOIN downstream d ON m.source_transaction_id = d.transaction_id
            WHERE m.status = 'ACTIVE' AND m.id <> NEW.id
        )
        SELECT 1 FROM downstream WHERE transaction_id = NEW.source_transaction_id
    ) THEN
        RAISE EXCEPTION 'a reconciliation merge cannot close a merge cycle'
            USING ERRCODE = 'check_violation', TABLE = 'reconciliation_merge', CONSTRAINT = 'reconciliation_merge_acyclic';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER reconciliation_merge_target
    BEFORE INSERT OR UPDATE ON reconciliation_merge
    FOR EACH ROW EXECUTE FUNCTION enforce_reconciliation_merge_target();

-- +goose StatementBegin
CREATE FUNCTION enforce_reconciliation_merge_source_voided() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM reconciliation_merge m JOIN transaction t ON t.id = m.source_transaction_id
               WHERE m.id = NEW.id AND m.status = 'ACTIVE' AND t.status <> 'VOIDED') THEN
        RAISE EXCEPTION 'the source of an active reconciliation merge must be voided'
            USING ERRCODE = 'check_violation', TABLE = 'reconciliation_merge', CONSTRAINT = 'reconciliation_merge_source_voided';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER reconciliation_merge_source_voided
    AFTER INSERT OR UPDATE ON reconciliation_merge
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION enforce_reconciliation_merge_source_voided();

-- +goose StatementBegin
CREATE FUNCTION enforce_reconciliation_merge_reversal_revives() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM reconciliation_merge m JOIN transaction t ON t.id = m.source_transaction_id
               WHERE m.id = NEW.id AND m.status = 'REVERSED' AND t.status = 'VOIDED'
                 AND NOT EXISTS (SELECT 1 FROM reconciliation_merge a
                                 WHERE a.source_transaction_id = m.source_transaction_id AND a.status = 'ACTIVE')) THEN
        RAISE EXCEPTION 'reversing a reconciliation merge must return its source to review'
            USING ERRCODE = 'check_violation', TABLE = 'reconciliation_merge', CONSTRAINT = 'reconciliation_merge_reversal_revives_source';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER reconciliation_merge_reversal_revives_source
    AFTER UPDATE OF status ON reconciliation_merge
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (OLD.status = 'ACTIVE' AND NEW.status = 'REVERSED')
    EXECUTE FUNCTION enforce_reconciliation_merge_reversal_revives();

-- +goose StatementBegin
CREATE FUNCTION enforce_salary_event_confirmed_transaction() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'CONFIRMED'
       AND NOT EXISTS (SELECT 1 FROM transaction t WHERE t.id = NEW.transaction_id AND t.status = 'CONFIRMED') THEN
        RAISE EXCEPTION 'a confirmed salary event needs a confirmed transaction'
            USING ERRCODE = 'check_violation', TABLE = 'salary_event', CONSTRAINT = 'salary_event_confirmed_transaction';
    END IF;
    IF EXISTS (SELECT 1 FROM reconciliation_merge m WHERE m.source_transaction_id = NEW.transaction_id AND m.status = 'ACTIVE') THEN
        RAISE EXCEPTION 'a salary event cannot point at the source of an active reconciliation merge'
            USING ERRCODE = 'check_violation', TABLE = 'salary_event', CONSTRAINT = 'salary_event_not_on_merge_source';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER salary_event_confirmed_transaction
    BEFORE INSERT OR UPDATE OF status, transaction_id ON salary_event
    FOR EACH ROW EXECUTE FUNCTION enforce_salary_event_confirmed_transaction();

-- +goose Down
DROP TRIGGER salary_event_confirmed_transaction ON salary_event;
DROP FUNCTION enforce_salary_event_confirmed_transaction();
DROP TRIGGER reconciliation_merge_reversal_revives_source ON reconciliation_merge;
DROP FUNCTION enforce_reconciliation_merge_reversal_revives();
DROP TRIGGER reconciliation_merge_source_voided ON reconciliation_merge;
DROP FUNCTION enforce_reconciliation_merge_source_voided();
DROP TRIGGER reconciliation_merge_target ON reconciliation_merge;
DROP FUNCTION enforce_reconciliation_merge_target();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION enforce_transaction_status_transition() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = OLD.status THEN
        RETURN NEW;
    END IF;
    IF (OLD.status, NEW.status) IN (
        ('NEEDS_REVIEW','CONFIRMED'), ('NEEDS_REVIEW','VOIDED'),
        ('CONFIRMED','VOIDED'), ('CONFIRMED','NEEDS_REVIEW'),
        ('VOIDED','NEEDS_REVIEW')
    ) THEN
        IF NEW.status = 'VOIDED'
           AND EXISTS (SELECT 1 FROM reconciliation_merge m
                       WHERE m.target_transaction_id = NEW.id AND m.status = 'ACTIVE')
           AND NOT EXISTS (SELECT 1 FROM reconciliation_merge s
                           WHERE s.source_transaction_id = NEW.id AND s.status = 'ACTIVE') THEN
            RAISE EXCEPTION 'transaction is the target of an active reconciliation merge'
                USING ERRCODE = 'check_violation', TABLE = 'transaction', CONSTRAINT = 'transaction_active_merge_target';
        END IF;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'illegal transaction status transition % -> %', OLD.status, NEW.status
        USING ERRCODE = 'check_violation', TABLE = 'transaction', COLUMN = 'status';
END;
$$;
-- +goose StatementEnd
