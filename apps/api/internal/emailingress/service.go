package emailingress

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/integrationaction"
)

const (
	StatusProvisioned = "PROVISIONED"
	StatusActive      = "ACTIVE"
	StatusDisabled    = "DISABLED"
)

var (
	ErrAddressRequired = errors.New("provisioned email ingress address required")
	ErrInvalidCursor   = errors.New("invalid delivery cursor")
	ErrSenderRequired  = errors.New("add an active bank sender or financial provider source before activating")
)

const (
	StepDone    = "done"
	StepCurrent = "current"
	StepBlocked = "blocked"
)

type Steps struct {
	Address    string `json:"address"`
	Sender     string `json:"sender"`
	Forwarding string `json:"forwarding"`
	Activated  string `json:"activated"`
}

type Service struct {
	pool             *pgxpool.Pool
	domain           string
	trustedAuthservs []string
	now              func() time.Time
}

type Address struct {
	ID               string            `json:"-"`
	HouseholdID      string            `json:"-"`
	LocalPart        string            `json:"-"`
	Address          string            `json:"address"`
	Status           string            `json:"status"`
	Provider         string            `json:"provider"`
	LastReceivedAt   *time.Time        `json:"lastReceivedAt"`
	ForwardingAction *ForwardingAction `json:"forwardingAction"`
	Steps            *Steps            `json:"steps,omitempty"`
}

type ForwardingAction struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	ActionURL  *string   `json:"actionUrl"`
	ActionCode *string   `json:"actionCode"`
	CreatedAt  time.Time `json:"createdAt"`
}

type Delivery struct {
	Status     string    `json:"status"`
	Reason     string    `json:"reason,omitempty"`
	Sender     string    `json:"sender,omitempty"`
	ReceivedAt time.Time `json:"receivedAt"`
	id         string
}

const recentDeliveryLimit = 20

func deliveryCursor(d Delivery) string {
	return base64.RawURLEncoding.EncodeToString([]byte(d.ReceivedAt.UTC().Format(time.RFC3339Nano) + "|" + d.id))
}

func parseDeliveryCursor(value string) (time.Time, string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return time.Time{}, "", false
	}
	at, id, found := strings.Cut(string(raw), "|")
	parsed, err := time.Parse(time.RFC3339Nano, at)
	if !found || err != nil {
		return time.Time{}, "", false
	}
	if _, err := uuid.Parse(id); err != nil {
		return time.Time{}, "", false
	}
	return parsed, id, true
}

type deliveryInput struct {
	Signed SignedRequest
	Email  ParsedEmail
	Raw    []byte
}

func NewService(pool *pgxpool.Pool, domain string, trustedAuthservs []string) *Service {
	return &Service{pool: pool, domain: strings.ToLower(strings.TrimSpace(domain)), trustedAuthservs: trustedAuthservs, now: time.Now}
}

func (s *Service) Current(ctx context.Context, householdID string) (Address, bool, error) {
	var out Address
	err := s.pool.QueryRow(ctx, `SELECT id,household_id,local_part,status,provider,last_received_at FROM email_ingress_address WHERE household_id=$1 AND purpose='BANK_EMAIL' AND status IN ('PROVISIONED','ACTIVE') ORDER BY created_at DESC LIMIT 1`, householdID).Scan(&out.ID, &out.HouseholdID, &out.LocalPart, &out.Status, &out.Provider, &out.LastReceivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Address{}, false, nil
	}
	if err != nil {
		return Address{}, false, err
	}
	out.Address = out.LocalPart + "@" + s.domain
	return out, true, nil
}

func buildSteps(hasAddress bool, addressStatus string, hasSender, forwardingVerified bool) Steps {
	steps := Steps{Address: StepCurrent, Sender: StepBlocked, Forwarding: StepBlocked, Activated: StepBlocked}
	if !hasAddress {
		return steps
	}
	steps.Address = StepDone
	steps.Sender = StepCurrent
	if hasSender {
		steps.Sender = StepDone
	}
	steps.Forwarding = StepCurrent
	if forwardingVerified {
		steps.Forwarding = StepDone
	}
	switch {
	case addressStatus == StatusActive:
		steps.Activated = StepDone
	case hasSender:
		steps.Activated = StepCurrent
	}
	return steps
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func hasActiveSender(ctx context.Context, q rowQuerier, householdID string) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bank_email_listener WHERE household_id=$1 AND active) OR EXISTS(SELECT 1 FROM financial_email_source WHERE household_id=$1 AND status='ACTIVE')`, householdID).Scan(&ok)
	return ok, err
}

func (s *Service) forwardingVerified(ctx context.Context, addressID string) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM email_ingress_delivery d WHERE d.address_id=$1 AND d.status IN ('PROVISIONED_RECEIVED','INGESTED','DUPLICATE') AND NOT EXISTS(SELECT 1 FROM integration_action ia WHERE ia.source_delivery_id=d.id))`, addressID).Scan(&ok)
	return ok, err
}

func (s *Service) Checklist(ctx context.Context, householdID string, address *Address) (Steps, error) {
	hasSender, err := hasActiveSender(ctx, s.pool, householdID)
	if err != nil {
		return Steps{}, err
	}
	if address == nil {
		return buildSteps(false, "", hasSender, false), nil
	}
	verified, err := s.forwardingVerified(ctx, address.ID)
	if err != nil {
		return Steps{}, err
	}
	return buildSteps(true, address.Status, hasSender, verified), nil
}

func (s *Service) OpenForwardingAction(ctx context.Context, householdID string) (*ForwardingAction, error) {
	var out ForwardingAction
	err := s.pool.QueryRow(ctx, `SELECT ia.id,ia.title,ia.action_url,ia.action_code,ia.created_at FROM integration_action ia WHERE ia.household_id=$1 AND ia.integration_type=$2 AND ia.action_type=$3 AND ia.status='OPEN' AND NOT EXISTS(SELECT 1 FROM email_ingress_delivery d JOIN email_ingress_address a ON a.id=d.address_id WHERE d.id=ia.source_delivery_id AND a.status='DISABLED') ORDER BY ia.created_at DESC, ia.id DESC LIMIT 1`, householdID, forwardingIntegrationType, forwardingActionType).Scan(&out.ID, &out.Title, &out.ActionURL, &out.ActionCode, &out.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *Service) RecentDeliveries(ctx context.Context, householdID, cursor string) (out []Delivery, next string, err error) {
	var cursorAt *time.Time
	cursorID := ""
	if cursor != "" {
		at, id, ok := parseDeliveryCursor(cursor)
		if !ok {
			return nil, "", ErrInvalidCursor
		}
		cursorAt, cursorID = &at, id
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text,status,COALESCE(reason_code,''),COALESCE(observed_sender,''),received_at FROM email_ingress_delivery WHERE household_id=$1 AND ($2::timestamptz IS NULL OR (received_at,id) < ($2,NULLIF($3,'')::uuid)) ORDER BY received_at DESC,id DESC LIMIT $4`, householdID, cursorAt, cursorID, recentDeliveryLimit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out = []Delivery{}
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.id, &d.Status, &d.Reason, &d.Sender, &d.ReceivedAt); err != nil {
			return nil, "", err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	if len(out) > recentDeliveryLimit {
		out = out[:recentDeliveryLimit]
		next = deliveryCursor(out[recentDeliveryLimit-1])
	}
	return out, next, nil
}

func (s *Service) Provision(ctx context.Context, householdID, userID string) (Address, error) {
	if address, found, err := s.Current(ctx, householdID); err != nil || found {
		return address, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Address{}, err
	}
	defer tx.Rollback(ctx)
	var existing Address
	err = tx.QueryRow(ctx, `SELECT id,household_id,local_part,status,provider,last_received_at FROM email_ingress_address WHERE household_id=$1 AND purpose='BANK_EMAIL' AND status IN ('PROVISIONED','ACTIVE') FOR UPDATE`, householdID).Scan(&existing.ID, &existing.HouseholdID, &existing.LocalPart, &existing.Status, &existing.Provider, &existing.LastReceivedAt)
	if err == nil {
		existing.Address = existing.LocalPart + "@" + s.domain
		return existing, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Address{}, err
	}
	local, err := randomLocalPart()
	if err != nil {
		return Address{}, err
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO email_ingress_address(household_id,local_part,purpose,provider,status,created_by_user_id) VALUES($1,$2,'BANK_EMAIL','CLOUDFLARE_EMAIL','PROVISIONED',$3) ON CONFLICT DO NOTHING RETURNING id`, householdID, local, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		if current, found, currentErr := s.Current(ctx, householdID); currentErr != nil || found {
			return current, currentErr
		}
		return Address{}, fmt.Errorf("provision email ingress address conflict")
	}
	if err != nil {
		return Address{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id,after_json) VALUES($1,'USER',$2,'PROVISION_EMAIL_INGRESS','email_ingress_address',$3,jsonb_build_object('local_part',$4::text,'provider','CLOUDFLARE_EMAIL','status','PROVISIONED'))`, householdID, userID, id, local); err != nil {
		return Address{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Address{}, err
	}
	return Address{ID: id, HouseholdID: householdID, LocalPart: local, Address: local + "@" + s.domain, Status: StatusProvisioned, Provider: "CLOUDFLARE_EMAIL"}, nil
}

func (s *Service) Rotate(ctx context.Context, householdID, userID string) (Address, error) {
	for attempt := 0; ; attempt++ {
		address, err := s.rotateOnce(ctx, householdID, userID)
		var pgErr *pgconn.PgError
		if !(attempt < 5 && errors.As(err, &pgErr) && pgErr.Code == "23505") {
			return address, err
		}
	}
}

func (s *Service) rotateOnce(ctx context.Context, householdID, userID string) (Address, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Address{}, err
	}
	defer tx.Rollback(ctx)
	var oldID string
	err = tx.QueryRow(ctx, `SELECT id FROM email_ingress_address WHERE household_id=$1 AND purpose='BANK_EMAIL' AND status IN ('PROVISIONED','ACTIVE') FOR UPDATE`, householdID).Scan(&oldID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Address{}, err
	}
	if oldID != "" {
		if _, err = tx.Exec(ctx, `UPDATE email_ingress_address SET status='DISABLED',disabled_at=now() WHERE id=$1`, oldID); err != nil {
			return Address{}, err
		}
		if _, err = integrationaction.AutoResolve(ctx, tx, householdID, forwardingIntegrationType, forwardingActionType, "ADDRESS_ROTATED"); err != nil {
			return Address{}, err
		}
	}
	local, err := randomLocalPart()
	if err != nil {
		return Address{}, err
	}
	var id string
	if err = tx.QueryRow(ctx, `INSERT INTO email_ingress_address(household_id,local_part,purpose,provider,status,created_by_user_id) VALUES($1,$2,'BANK_EMAIL','CLOUDFLARE_EMAIL','PROVISIONED',$3) RETURNING id`, householdID, local, userID).Scan(&id); err != nil {
		return Address{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id,after_json) VALUES($1,'USER',$2,'ROTATE_EMAIL_INGRESS','email_ingress_address',$3,jsonb_build_object('previous_id',$4::text,'local_part',$5::text))`, householdID, userID, id, oldID, local); err != nil {
		return Address{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Address{}, err
	}
	return Address{ID: id, HouseholdID: householdID, LocalPart: local, Address: local + "@" + s.domain, Status: StatusProvisioned, Provider: "CLOUDFLARE_EMAIL"}, nil
}

func (s *Service) Activate(ctx context.Context, householdID, userID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var addressID string
	if err = tx.QueryRow(ctx, `SELECT id FROM email_ingress_address WHERE household_id=$1 AND purpose='BANK_EMAIL' AND status='PROVISIONED' FOR UPDATE`, householdID).Scan(&addressID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAddressRequired
		}
		return err
	}
	hasSender, err := hasActiveSender(ctx, tx, householdID)
	if err != nil {
		return err
	}
	if !hasSender {
		return ErrSenderRequired
	}
	if _, err = tx.Exec(ctx, `UPDATE email_ingress_address SET status='ACTIVE',activated_at=now() WHERE id=$1`, addressID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(household_id,actor_type,actor_id,action,entity_type,entity_id,after_json) VALUES($1,'USER',$2,'ACTIVATE_EMAIL_INGRESS','email_ingress_address',$3,jsonb_build_object('provider','CLOUDFLARE_EMAIL'))`, householdID, userID, addressID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) Deliver(ctx context.Context, in deliveryInput) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	local := strings.Split(in.Signed.Recipient, "@")[0]
	var address Address
	err = tx.QueryRow(ctx, `SELECT id,household_id,local_part,status,provider,last_received_at FROM email_ingress_address WHERE local_part=$1 FOR UPDATE`, local).Scan(&address.ID, &address.HouseholdID, &address.LocalPart, &address.Status, &address.Provider, &address.LastReceivedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	address.Address = address.LocalPart + "@" + s.domain
	var recordedAddressID string
	if err = tx.QueryRow(ctx, `SELECT address_id FROM email_ingress_delivery WHERE object_key=$1`, in.Signed.ObjectKey).Scan(&recordedAddressID); err == nil {
		if recordedAddressID != address.ID {
			return tx.Commit(ctx)
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var existingDeliveryID, existingStatus string
	err = tx.QueryRow(ctx, `SELECT id,status FROM email_ingress_delivery WHERE address_id=$1 AND content_sha256=$2`, address.ID, in.Signed.ContentHash[:]).Scan(&existingDeliveryID, &existingStatus)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if existingDeliveryID != "" && !(existingStatus == "PROVISIONED_RECEIVED" && address.Status == StatusActive) {
		if address.Status == StatusProvisioned && authTrusted(in.Email, s.trustedAuthservs) {
			if action, recognized := detectControlAction(in.Email, in.Signed.ContentHash); recognized {
				if err := s.persistControlAction(ctx, tx, address.HouseholdID, existingDeliveryID, action); err != nil {
					return err
				}
			}
		}
		if acceptedDeliveryStatus(existingStatus) {
			if err := resolveForwardingProof(ctx, tx, address.HouseholdID, in); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE email_ingress_address SET last_received_at=now() WHERE id=$1`, address.ID)
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	status, reason := "", ""
	if address.Status == StatusProvisioned {
		status = "PROVISIONED_RECEIVED"
	}
	if address.Status == StatusDisabled {
		return tx.Commit(ctx)
	}
	if address.Status == StatusActive {
		if !trustedAuthConfigured(s.trustedAuthservs) {
			status, reason = "IGNORED_AUTH", "TRUSTED_AUTHSERV_UNCONFIGURED"
			slog.ErrorContext(ctx, "active email ingress rejected because trusted authserv configuration is unavailable", "household_id", address.HouseholdID, "address_id", address.ID)
		} else if !authTrusted(in.Email, s.trustedAuthservs) {
			status, reason = "IGNORED_AUTH", "UNTRUSTED_AUTHENTICATION"
		} else {
			var listenerID string
			err = tx.QueryRow(ctx, `SELECT id FROM bank_email_listener WHERE household_id=$1 AND sender_address=$2 AND active`, address.HouseholdID, in.Email.Sender).Scan(&listenerID)
			if errors.Is(err, pgx.ErrNoRows) {
				var financialID string
				financialErr := tx.QueryRow(ctx, `SELECT fs.id FROM financial_email_source fs JOIN email_sender_route r ON r.financial_source_id=fs.id AND r.household_id=fs.household_id AND r.active WHERE fs.household_id=$1 AND fs.sender_address=$2 AND fs.status='ACTIVE'`, address.HouseholdID, in.Email.Sender).Scan(&financialID)
				if financialErr == nil {
					if err := s.persistFinancialActive(ctx, tx, address, financialID, in, existingDeliveryID); err != nil {
						return err
					}
					if err := resolveForwardingProof(ctx, tx, address.HouseholdID, in); err != nil {
						return err
					}
					return tx.Commit(ctx)
				}
				if !errors.Is(financialErr, pgx.ErrNoRows) {
					return financialErr
				}
				status, reason = "IGNORED_UNMATCHED", "UNMATCHED_SENDER"
			} else if err != nil {
				return err
			} else {
				if err := s.persistActive(ctx, tx, address, listenerID, in, existingDeliveryID); err != nil {
					return err
				}
				if err := resolveForwardingProof(ctx, tx, address.HouseholdID, in); err != nil {
					return err
				}
				return tx.Commit(ctx)
			}
		}
	}
	if status == "" {
		return nil
	}
	deliveryID, err := s.persistDelivery(ctx, tx, address, "", in, status, reason, "")
	if err != nil {
		return err
	}
	if existingDeliveryID != "" {
		if _, err := tx.Exec(ctx, `UPDATE email_ingress_delivery SET status=$2,reason_code=NULLIF($3,''),received_at=now() WHERE id=$1`, deliveryID, status, reason); err != nil {
			return err
		}
	}
	if address.Status == StatusProvisioned && authTrusted(in.Email, s.trustedAuthservs) {
		if action, recognized := detectControlAction(in.Email, in.Signed.ContentHash); recognized {
			if err := s.persistControlAction(ctx, tx, address.HouseholdID, deliveryID, action); err != nil {
				return err
			}
		}
	}
	if acceptedDeliveryStatus(status) {
		if err := resolveForwardingProof(ctx, tx, address.HouseholdID, in); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE email_ingress_address SET last_received_at=now() WHERE id=$1`, address.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) persistFinancialActive(ctx context.Context, tx pgx.Tx, address Address, sourceID string, in deliveryInput, existingDeliveryID string) error {
	externalID := "rfc822:" + strings.TrimSpace(in.Email.MessageID)
	if strings.TrimSpace(in.Email.MessageID) == "" {
		externalID = "sha256:" + hex.EncodeToString(in.Signed.ContentHash[:])
	}
	var eventID string
	if err := tx.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,raw_payload_ref,payload_hash,processing_status,parser_name,parser_version) VALUES($1,'FINANCIAL_EMAIL',$2,now(),$3,$4,'RECEIVED','cloudflare-financial-email','1') ON CONFLICT DO NOTHING RETURNING id`, address.HouseholdID, externalID, "r2://richmod-email-raw/"+in.Signed.ObjectKey, in.Signed.ContentHash[:]).Scan(&eventID); errors.Is(err, pgx.ErrNoRows) {
		deliveryID, err := s.persistFinancialDelivery(ctx, tx, address, sourceID, in, "DUPLICATE", "DUPLICATE_PAYLOAD", "")
		if err != nil {
			return err
		}
		if existingDeliveryID != "" {
			if _, err := tx.Exec(ctx, `UPDATE email_ingress_delivery SET status='DUPLICATE',reason_code='DUPLICATE_PAYLOAD',financial_source_id=$2,received_at=now() WHERE id=$1`, deliveryID, sourceID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE email_ingress_address SET last_received_at=now() WHERE id=$1`, address.ID)
		return err
	} else if err != nil {
		return err
	}
	body := in.Email.HTMLBody
	if body == "" {
		body = in.Email.TextBody
	}
	metadata, _ := json.Marshal(map[string]any{"transport": "cloudflare_email", "objectKey": in.Signed.ObjectKey, "envelopeFrom": in.Signed.EnvelopeFrom, "internetMessageID": in.Email.MessageID, "contentSHA256": hex.EncodeToString(in.Signed.ContentHash[:])})
	if _, err := tx.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, eventID, string(metadata)); err != nil {
		return err
	}
	messageID := in.Email.MessageID
	if messageID == "" {
		messageID = "sha256:" + hex.EncodeToString(in.Signed.ContentHash[:])
	}
	if _, err := tx.Exec(ctx, `INSERT INTO financial_email_event(source_event_id,financial_source_id,observed_sender,message_id,subject,email_date,authentication_results,body) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, eventID, sourceID, in.Email.Sender, messageID, in.Email.Subject, in.Email.Date, in.Email.AuthenticationResults+"\n"+in.Email.ARCAuthenticationResults, visibleHTML(body)); err != nil {
		return err
	}
	if _, err := s.persistFinancialDelivery(ctx, tx, address, sourceID, in, "INGESTED", "", eventID); err != nil {
		return err
	}
	if existingDeliveryID != "" {
		if _, err := tx.Exec(ctx, `UPDATE email_ingress_delivery SET status='INGESTED',reason_code=NULL,financial_source_id=$2,source_event_id=$3,received_at=now() WHERE id=$1`, existingDeliveryID, sourceID, eventID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO job(type,payload_json) VALUES('PROCESS_FINANCIAL_EMAIL',jsonb_build_object('source_event_id',$1::uuid,'financial_source_id',$2::uuid))`, eventID, sourceID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE email_ingress_address SET last_received_at=now() WHERE id=$1`, address.ID)
	return err
}

func acceptedDeliveryStatus(status string) bool {
	switch status {
	case "PROVISIONED_RECEIVED", "INGESTED", "DUPLICATE":
		return true
	}
	return false
}

func resolveForwardingProof(ctx context.Context, tx pgx.Tx, householdID string, in deliveryInput) error {
	if _, isControl := detectControlAction(in.Email, in.Signed.ContentHash); isControl {
		return nil
	}
	_, err := integrationaction.AutoResolve(ctx, tx, householdID, forwardingIntegrationType, forwardingActionType, "FORWARDING_DELIVERY_RECEIVED")
	return err
}

func trustedAuthConfigured(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func (s *Service) persistActive(ctx context.Context, tx pgx.Tx, address Address, listenerID string, in deliveryInput, existingDeliveryID string) error {
	externalID := "rfc822:" + strings.TrimSpace(in.Email.MessageID)
	if strings.TrimSpace(in.Email.MessageID) == "" {
		externalID = "sha256:" + hex.EncodeToString(in.Signed.ContentHash[:])
	}
	var sourceID string
	err := tx.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,raw_payload_ref,payload_hash,processing_status,parser_name,parser_version) VALUES($1,'BANK_EMAIL',$2,now(),$3,$4,'RECEIVED','cloudflare-email-ingress','1') ON CONFLICT DO NOTHING RETURNING id`, address.HouseholdID, externalID, "r2://richmod-email-raw/"+in.Signed.ObjectKey, in.Signed.ContentHash[:]).Scan(&sourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		deliveryID, err := s.persistDelivery(ctx, tx, address, listenerID, in, "DUPLICATE", "DUPLICATE_PAYLOAD", "")
		if err != nil {
			return err
		}
		if existingDeliveryID != "" {
			if _, err := tx.Exec(ctx, `UPDATE email_ingress_delivery SET status='DUPLICATE',reason_code='DUPLICATE_PAYLOAD',listener_id=NULLIF($2,'')::uuid,received_at=now() WHERE id=$1`, deliveryID, listenerID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE email_ingress_address SET last_received_at=now() WHERE id=$1`, address.ID); err != nil {
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	body := in.Email.HTMLBody
	if body == "" {
		body = in.Email.TextBody
	}
	metadata, _ := json.Marshal(map[string]any{"transport": "cloudflare_email", "objectKey": in.Signed.ObjectKey, "envelopeFrom": in.Signed.EnvelopeFrom, "internetMessageID": in.Email.MessageID, "contentSHA256": hex.EncodeToString(in.Signed.ContentHash[:])})
	if _, err = tx.Exec(ctx, `INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, sourceID, string(metadata)); err != nil {
		return err
	}
	messageID := in.Email.MessageID
	if messageID == "" {
		messageID = "sha256:" + hex.EncodeToString(in.Signed.ContentHash[:])
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bank_email_event(source_event_id,listener_id,observed_sender,message_id,subject,email_date,authentication_results,body) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, sourceID, listenerID, in.Email.Sender, messageID, in.Email.Subject, in.Email.Date, in.Email.AuthenticationResults+"\n"+in.Email.ARCAuthenticationResults, visibleHTML(body)); err != nil {
		return err
	}
	deliveryID, err := s.persistDelivery(ctx, tx, address, listenerID, in, "INGESTED", "", sourceID)
	if err != nil {
		return err
	}
	if existingDeliveryID != "" {
		if _, err := tx.Exec(ctx, `UPDATE email_ingress_delivery SET status='INGESTED',reason_code=NULL,listener_id=$2,source_event_id=$3,received_at=now() WHERE id=$1`, deliveryID, listenerID, sourceID); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO job(type,payload_json) VALUES('PROCESS_BANK_EMAIL',jsonb_build_object('source_event_id',$1::uuid,'shadow',false))`, sourceID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE email_ingress_address SET last_received_at=now() WHERE id=$1`, address.ID); err != nil {
		return err
	}
	return nil
}

func (s *Service) persistDelivery(ctx context.Context, tx pgx.Tx, address Address, listenerID string, in deliveryInput, status, reason, sourceID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO email_ingress_delivery(address_id,household_id,listener_id,source_event_id,provider,object_key,content_sha256,raw_size,envelope_from,observed_sender,internet_message_id,subject,email_date,authentication_results,arc_authentication_results,status,reason_code,received_at) VALUES($1,$2,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,'CLOUDFLARE_EMAIL',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,NULLIF($16,''),now()) ON CONFLICT DO NOTHING RETURNING id`, address.ID, address.HouseholdID, listenerID, sourceID, in.Signed.ObjectKey, in.Signed.ContentHash[:], len(in.Raw), in.Signed.EnvelopeFrom, in.Email.Sender, in.Email.MessageID, in.Email.Subject, in.Email.Date, in.Email.AuthenticationResults, in.Email.ARCAuthenticationResults, status, reason).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM email_ingress_delivery WHERE address_id=$1 AND content_sha256=$2`, address.ID, in.Signed.ContentHash[:]).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM email_ingress_delivery WHERE object_key=$1 AND household_id=$2`, in.Signed.ObjectKey, address.HouseholdID).Scan(&id)
		}
	}
	return id, err
}

func (s *Service) persistFinancialDelivery(ctx context.Context, tx pgx.Tx, address Address, financialSourceID string, in deliveryInput, status, reason, sourceEventID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO email_ingress_delivery(address_id,household_id,financial_source_id,source_event_id,provider,object_key,content_sha256,raw_size,envelope_from,observed_sender,internet_message_id,subject,email_date,authentication_results,arc_authentication_results,status,reason_code,received_at) VALUES($1,$2,$3,NULLIF($4,'')::uuid,'CLOUDFLARE_EMAIL',$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,NULLIF($16,''),now()) ON CONFLICT DO NOTHING RETURNING id`, address.ID, address.HouseholdID, financialSourceID, sourceEventID, in.Signed.ObjectKey, in.Signed.ContentHash[:], len(in.Raw), in.Signed.EnvelopeFrom, in.Email.Sender, in.Email.MessageID, in.Email.Subject, in.Email.Date, in.Email.AuthenticationResults, in.Email.ARCAuthenticationResults, status, reason).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM email_ingress_delivery WHERE address_id=$1 AND content_sha256=$2`, address.ID, in.Signed.ContentHash[:]).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM email_ingress_delivery WHERE object_key=$1 AND household_id=$2`, in.Signed.ObjectKey, address.HouseholdID).Scan(&id)
		}
	}
	return id, err
}

func (s *Service) persistControlAction(ctx context.Context, tx pgx.Tx, householdID, deliveryID string, action controlAction) error {
	metadata, _ := json.Marshal(map[string]string{"sourceMailbox": action.SourceMailbox})
	_, err := tx.Exec(ctx, `INSERT INTO integration_action(household_id,integration_type,action_type,status,title,description,action_url,action_code,source_delivery_id,dedupe_key,metadata_json) VALUES($1,$2,$3,'OPEN',$4,$5,NULLIF($6,''),NULLIF($7,''),$8,$9,$10::jsonb) ON CONFLICT (household_id,integration_type,action_type,dedupe_key) DO UPDATE SET source_delivery_id=EXCLUDED.source_delivery_id,action_url=COALESCE(EXCLUDED.action_url,integration_action.action_url),action_code=COALESCE(EXCLUDED.action_code,integration_action.action_code),metadata_json=EXCLUDED.metadata_json,updated_at=now() WHERE integration_action.status='OPEN'`, householdID, action.IntegrationType, action.ActionType, action.Title, action.Description, action.ActionURL, action.ActionCode, deliveryID, action.DedupeKey, string(metadata))
	return err
}

func randomLocalPart() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return "h_" + hex.EncodeToString(value[:]), nil
}
