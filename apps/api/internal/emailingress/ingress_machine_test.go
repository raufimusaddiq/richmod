package emailingress

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

const ingressBendSecret = "secret"

type ingressWorld struct {
	pool      *pgxpool.Pool
	ctx       context.Context
	service   *Service
	household string
	user      string
	address   Address
	oldLocal  string
}

func newIngressWorld(t *testing.T) *ingressWorld {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	w := &ingressWorld{pool: pool, ctx: ctx, service: NewService(pool, "richmod.link", []string{"mx.test"})}
	if err := pool.QueryRow(ctx, `INSERT INTO household(name) VALUES('ingress-bend-'||substr(gen_random_uuid()::text,1,8)) RETURNING id`).Scan(&w.household); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES(('ingress-bend-'||substr(gen_random_uuid()::text,1,8)||'@test.invalid'),'Ingress Bend','x',now()) RETURNING id`).Scan(&w.user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, w.household, w.user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO bank_email_listener(household_id,bank_name,sender_address,created_by_user_id) VALUES($1,'Test Bank','alerts@test.invalid',$2)`, w.household, w.user); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *ingressWorld) provision(t *testing.T) {
	t.Helper()
	address, err := w.service.Provision(w.ctx, w.household, w.user)
	if err != nil {
		t.Fatal(err)
	}
	w.address = address
}

func (w *ingressWorld) rotate(t *testing.T) {
	t.Helper()
	w.oldLocal = strings.Split(w.address.Address, "@")[0]
	address, err := w.service.Rotate(w.ctx, w.household, w.user)
	if err != nil {
		t.Fatal(err)
	}
	w.address = address
}

func (w *ingressWorld) activate(t *testing.T) {
	t.Helper()
	if err := w.service.Activate(w.ctx, w.household, w.user); err != nil {
		t.Fatal(err)
	}
}

func (w *ingressWorld) deliver(t *testing.T, label, recipient string) {
	t.Helper()
	w.deliverFrom(t, label, recipient, "alerts@test.invalid")
}

func (w *ingressWorld) deliverFrom(t *testing.T, label, recipient, sender string) {
	t.Helper()
	raw := []byte("From: Test Bank <" + sender + ">\r\nSubject: " + label + "\r\nMessage-ID: <" + label + "-" + w.household + "@test.invalid>\r\nAuthentication-Results: mx.test; dkim=pass; dmarc=pass\r\nContent-Type: text/plain\r\n\r\nAmount IDR 100")
	if err := w.service.Deliver(w.ctx, signedInput(raw, recipient, "forwarder@gmail.test", "bend/"+label+"-"+w.household+".eml", ingressBendSecret)); err != nil {
		t.Fatal(err)
	}
}

func (w *ingressWorld) read(t *testing.T) string {
	t.Helper()
	current := "-"
	var live string
	err := w.pool.QueryRow(w.ctx, `SELECT status FROM email_ingress_address WHERE household_id=$1 AND status IN ('PROVISIONED','ACTIVE') ORDER BY created_at DESC, id DESC LIMIT 1`, w.household).Scan(&live)
	if err != nil {
		if err = w.pool.QueryRow(w.ctx, `SELECT status FROM email_ingress_address WHERE household_id=$1 ORDER BY created_at DESC, id DESC LIMIT 1`, w.household).Scan(&live); err != nil {
			t.Fatal(err)
		}
	}
	switch live {
	case StatusProvisioned:
		current = "P"
	case StatusActive:
		current = "A"
	case StatusDisabled:
		current = "D"
	}
	mail := "-"
	var delivery string
	switch w.pool.QueryRow(w.ctx, `SELECT status FROM email_ingress_delivery WHERE household_id=$1 ORDER BY received_at DESC, id DESC LIMIT 1`, w.household).Scan(&delivery) {
	case nil:
		switch delivery {
		case "PROVISIONED_RECEIVED":
			mail = "R"
		case "INGESTED", "DUPLICATE":
			mail = "I"
		default:
			mail = "G"
		}
	default:
		mail = "-"
	}
	var events int
	if err := w.pool.QueryRow(w.ctx, `SELECT LEAST(count(*),2) FROM source_event WHERE household_id=$1`, w.household).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events > 2 {
		events = 2
	}
	return current + mail + string(rune('0'+events))
}

func bendExpectedIngressSequences(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "email_ingress", "sequences.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			t.Fatalf("malformed sequence line %q", line)
		}
		want[fields[0]] = fields[1]
	}
	return want
}

func TestEmailIngressBendSequencesMatchSQL(t *testing.T) {
	want := bendExpectedIngressSequences(t)
	if len(want) == 0 {
		t.Fatal("no sequences")
	}
	for name, expected := range want {
		t.Run(name, func(t *testing.T) {
			w := newIngressWorld(t)
			switch name {
			case "provision-active-mail":
				w.provision(t)
				w.activate(t)
				w.deliver(t, name, w.address.Address)
			case "mail-before-activate":
				w.provision(t)
				w.deliver(t, name, w.address.Address)
			case "provisioned-mail-after-activate":
				w.provision(t)
				w.deliver(t, name, w.address.Address)
				w.activate(t)
				w.deliver(t, name, w.address.Address)
			case "duplicate-retry":
				w.provision(t)
				w.activate(t)
				w.deliver(t, name, w.address.Address)
				w.deliver(t, name, w.address.Address)
			case "rotate-then-mail-new":
				w.provision(t)
				w.activate(t)
				w.rotate(t)
				w.deliver(t, name, w.address.Address)
			case "mail-old-disabled":
				w.provision(t)
				w.activate(t)
				w.rotate(t)
				w.deliver(t, name, w.oldLocal+"@richmod.link")
			case "provision-race":
				w.provision(t)
				w.provision(t)
			default:
				t.Fatalf("no SQL replay for sequence %q", name)
			}
			if got := w.read(t); got != expected {
				t.Fatalf("sql=%q bend=%q", got, expected)
			}
		})
	}
}

func TestProvisionedMailIsIngestedAfterActivate(t *testing.T) {
	w := newIngressWorld(t)
	w.provision(t)
	w.deliver(t, "forwarding-proof", w.address.Address)
	w.activate(t)
	w.deliver(t, "forwarding-proof", w.address.Address)
	if got := w.read(t); got != "AI1" {
		t.Fatalf("provisioned mail was not ingested after activation, got %q", got)
	}
	var status string
	if err := w.pool.QueryRow(w.ctx, `SELECT status FROM email_ingress_delivery WHERE household_id=$1`, w.household).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "INGESTED" {
		t.Fatalf("delivery status = %q", status)
	}
	var deliveries, events int
	if err := w.pool.QueryRow(w.ctx, `SELECT count(*) FROM email_ingress_delivery WHERE household_id=$1`, w.household).Scan(&deliveries); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(w.ctx, `SELECT count(*) FROM source_event WHERE household_id=$1`, w.household).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if deliveries != 1 || events != 1 {
		t.Fatalf("deliveries=%d events=%d", deliveries, events)
	}
	w.deliver(t, "forwarding-proof", w.address.Address)
	if err := w.pool.QueryRow(w.ctx, `SELECT count(*) FROM source_event WHERE household_id=$1`, w.household).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("retry after ingestion added a source event, events=%d", events)
	}
}

func TestProvisionedUnmatchedMailIsIgnoredAfterActivate(t *testing.T) {
	w := newIngressWorld(t)
	w.provision(t)
	w.deliverFrom(t, "unknown-sender", w.address.Address, "unknown@other.invalid")
	w.activate(t)
	w.deliverFrom(t, "unknown-sender", w.address.Address, "unknown@other.invalid")
	var status string
	if err := w.pool.QueryRow(w.ctx, `SELECT status FROM email_ingress_delivery WHERE household_id=$1`, w.household).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "IGNORED_UNMATCHED" {
		t.Fatalf("delivery status = %q", status)
	}
	var events int
	if err := w.pool.QueryRow(w.ctx, `SELECT count(*) FROM source_event WHERE household_id=$1`, w.household).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("unmatched mail created %d source events", events)
	}
}

func TestProvisioningRaceKeepsOneLiveAddress(t *testing.T) {
	w := newIngressWorld(t)
	w.provision(t)
	again, err := w.service.Provision(w.ctx, w.household, w.user)
	if err != nil {
		t.Fatal(err)
	}
	if again.Address != w.address.Address {
		t.Fatalf("second provision returned %q want %q", again.Address, w.address.Address)
	}
	var live int
	if err := w.pool.QueryRow(w.ctx, `SELECT count(*) FROM email_ingress_address WHERE household_id=$1 AND status IN ('PROVISIONED','ACTIVE')`, w.household).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 1 {
		t.Fatalf("live addresses = %d", live)
	}
}
