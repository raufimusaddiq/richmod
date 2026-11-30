-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION resolve_merchant_conversation_on_transaction_void() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    UPDATE review_conversation c
       SET state = 'RESOLVED', last_message_at = now(), updated_at = now()
     FROM review_request r
     WHERE r.id = c.review_request_id
       AND r.transaction_id = NEW.id
       AND c.state = 'AWAITING_MERCHANT_DECISION';
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER transaction_void_resolve_merchant_conversation
    AFTER UPDATE OF status ON transaction
    FOR EACH ROW WHEN (OLD.status = 'CONFIRMED' AND NEW.status <> 'CONFIRMED')
    EXECUTE FUNCTION resolve_merchant_conversation_on_transaction_void();

UPDATE review_conversation c
   SET state = 'RESOLVED', last_message_at = now(), updated_at = now()
  FROM review_request r
  LEFT JOIN transaction t ON t.id = r.transaction_id
 WHERE c.review_request_id = r.id
   AND c.state = 'AWAITING_MERCHANT_DECISION'
   AND (t.id IS NULL OR t.status <> 'CONFIRMED');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION revive_review_card(p_recipient_id UUID) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
DECLARE
    chat BIGINT;
    request_id UUID;
    changed INTEGER;
    reopened INTEGER;
BEGIN
    SELECT telegram_chat_id, review_request_id INTO chat, request_id FROM review_request_recipient WHERE id = p_recipient_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'review card recipient % not found', p_recipient_id;
    END IF;
    PERFORM lock_review_card_chat(chat);
    UPDATE review_request_recipient rr SET delivery_status='SENT', card_expires_at=now()+interval '7 days'
    FROM review_request r
    WHERE rr.id = p_recipient_id AND r.id = rr.review_request_id
      AND r.status IN ('PENDING_SEND','OPEN','EXPIRED')
      AND rr.delivery_status IN ('EXPIRED','SENT')
      AND (rr.delivery_status = 'EXPIRED' OR r.status = 'EXPIRED' OR COALESCE(rr.card_expires_at, r.expires_at) <= now());
    GET DIAGNOSTICS changed = ROW_COUNT;
    UPDATE review_request SET status='OPEN', expires_at=GREATEST(expires_at, now()+interval '7 days')
    WHERE id = request_id
      AND (status = 'EXPIRED' OR (status IN ('PENDING_SEND','OPEN') AND expires_at <= now()));
    GET DIAGNOSTICS reopened = ROW_COUNT;
    IF changed + reopened = 0 THEN
        RETURN FALSE;
    END IF;
    IF demote_other_live_review_cards(chat, p_recipient_id) = 0 THEN
        PERFORM enqueue_review_position_refresh(chat);
    END IF;
    RETURN TRUE;
END;
$$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION revive_review_card(p_recipient_id UUID) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
DECLARE
    chat BIGINT;
    request_id UUID;
    changed INTEGER;
    reopened INTEGER;
BEGIN
    SELECT telegram_chat_id, review_request_id INTO chat, request_id FROM review_request_recipient WHERE id = p_recipient_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'review card recipient % not found', p_recipient_id;
    END IF;
    PERFORM lock_review_card_chat(chat);
    UPDATE review_request_recipient rr SET delivery_status='SENT', card_expires_at=now()+interval '7 days'
    FROM review_request r
    WHERE rr.id = p_recipient_id AND r.id = rr.review_request_id AND rr.delivery_status IN ('EXPIRED','SENT')
      AND (rr.delivery_status = 'EXPIRED' OR r.status = 'EXPIRED' OR COALESCE(rr.card_expires_at, r.expires_at) <= now());
    GET DIAGNOSTICS changed = ROW_COUNT;
    UPDATE review_request SET status='OPEN', expires_at=GREATEST(expires_at, now()+interval '7 days')
    WHERE id = request_id AND (status = 'EXPIRED' OR expires_at <= now());
    GET DIAGNOSTICS reopened = ROW_COUNT;
    IF changed + reopened = 0 THEN
        RETURN FALSE;
    END IF;
    IF demote_other_live_review_cards(chat, p_recipient_id) = 0 THEN
        PERFORM enqueue_review_position_refresh(chat);
    END IF;
    RETURN TRUE;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER transaction_void_resolve_merchant_conversation ON transaction;
DROP FUNCTION resolve_merchant_conversation_on_transaction_void();
