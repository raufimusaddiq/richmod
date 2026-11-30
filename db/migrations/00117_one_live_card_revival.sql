-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION demote_review_card(p_recipient_id UUID, p_markup JSONB DEFAULT NULL) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
DECLARE
    other RECORD;
    job_row RECORD;
    stored_markup JSONB;
    stored_text TEXT;
    v_status TEXT;
    v_message BIGINT;
    v_text TEXT;
    resend JSONB;
BEGIN
    SELECT rr.id, rr.telegram_chat_id AS chat, rr.review_request_id, r.status AS request_status
    INTO other
    FROM review_request_recipient rr
    JOIN review_request r ON r.id = rr.review_request_id
    WHERE rr.id = p_recipient_id;
    IF NOT FOUND THEN
        RETURN FALSE;
    END IF;
    PERFORM lock_review_card_chat(other.chat);
    SELECT rr.delivery_status, rr.telegram_message_id, rr.delivered_text INTO v_status, v_message, v_text
    FROM review_request_recipient rr WHERE rr.id = p_recipient_id FOR UPDATE;
    IF v_status = 'PENDING' THEN
        SELECT j.id, j.payload_json INTO job_row
        FROM job j
        WHERE j.type = 'SEND_TELEGRAM_MESSAGE' AND j.status = 'PENDING'
          AND j.payload_json->>'review_request_id' = other.review_request_id::text
          AND j.payload_json->>'chat_id' = other.chat::text
        ORDER BY j.created_at DESC, j.id
        LIMIT 1
        FOR UPDATE SKIP LOCKED;
        IF NOT FOUND THEN
            RETURN FALSE;
        END IF;
        UPDATE job SET status='SUCCEEDED', finished_at=now(), updated_at=now(),
                       payload_json = payload_json || '{"superseded_by":"card_takeover"}'::jsonb
        WHERE id = job_row.id;
        UPDATE review_request_recipient SET delivery_status='QUEUED', queued_payload=job_row.payload_json
        WHERE id = other.id;
        RETURN TRUE;
    END IF;
    IF v_status <> 'SENT' THEN
        RETURN FALSE;
    END IF;
    SELECT m.delivered_markup, m.delivered_text INTO stored_markup, stored_text
    FROM review_request_message m
    WHERE m.recipient_id = other.id AND m.telegram_message_id = v_message;
    stored_markup := COALESCE(p_markup, stored_markup);
    resend := jsonb_build_object('chat_id', other.chat, 'reply_to_message_id', 0,
        'text', COALESCE(NULLIF(v_text, ''), NULLIF(stored_text, ''), 'Ada transaksi yang perlu ditinjau.'),
        'review_request_id', other.review_request_id::text);
    IF stored_markup IS NOT NULL AND jsonb_array_length(COALESCE(stored_markup->'inline_keyboard', '[]'::jsonb)) > 0 THEN
        resend := resend || jsonb_build_object('reply_markup', stored_markup);
    END IF;
    UPDATE review_request_recipient SET delivery_status='QUEUED', queued_payload=resend, telegram_message_id=NULL
    WHERE id = other.id;
    UPDATE review_request_message SET superseded_at=now()
    WHERE recipient_id = other.id AND telegram_message_id = v_message AND superseded_at IS NULL;
    IF v_message IS NOT NULL THEN
        INSERT INTO job(type, payload_json)
        VALUES ('RETIRE_TELEGRAM_REVIEW_CARD',
                jsonb_build_object('review_request_id', other.review_request_id::text, 'recipient_id', other.id::text,
                                   'chat_id', other.chat, 'message_id', v_message,
                                   'status', other.request_status, 'superseded', true))
        ON CONFLICT DO NOTHING;
    END IF;
    RETURN TRUE;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION demote_other_live_review_cards(p_chat BIGINT, p_keep UUID) RETURNS INTEGER LANGUAGE plpgsql AS $$
DECLARE
    other_id UUID;
    demoted INTEGER := 0;
BEGIN
    PERFORM lock_review_card_chat(p_chat);
    FOR other_id IN
        SELECT rr.id
        FROM review_request_recipient rr
        JOIN review_request r ON r.id = rr.review_request_id
        WHERE rr.telegram_chat_id = p_chat AND rr.delivery_status IN ('PENDING','SENT')
          AND r.status IN ('PENDING_SEND','OPEN') AND rr.id <> p_keep
        ORDER BY rr.created_at, rr.id
    LOOP
        IF demote_review_card(other_id) THEN
            demoted := demoted + 1;
        END IF;
    END LOOP;
    IF demoted > 0 THEN
        PERFORM enqueue_review_position_refresh(p_chat);
    END IF;
    RETURN demoted;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION revive_review_card(p_recipient_id UUID) RETURNS BOOLEAN LANGUAGE plpgsql AS $$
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

-- +goose Down
DROP FUNCTION IF EXISTS revive_review_card(UUID);
DROP FUNCTION IF EXISTS demote_other_live_review_cards(BIGINT, UUID);
DROP FUNCTION IF EXISTS demote_review_card(UUID, JSONB);
