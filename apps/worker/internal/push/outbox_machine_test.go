package push

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type outboxWorld struct {
	sender *Sender
	fake   *fakeTransport
	pool   *pgxpool.Pool
	ctx    context.Context
	outbox int64
	sub    string
}

func newOutboxWorld(t *testing.T, status int, age time.Duration) *outboxWorld {
	t.Helper()
	pool := testPool(t)
	cleanOutbox(t, pool)
	ctx := context.Background()
	household, user := seedMember(t, pool)
	w := &outboxWorld{
		sender: testSender(t, pool),
		fake:   &fakeTransport{status: func(string, int) int { return status }},
		pool:   pool,
		ctx:    ctx,
	}
	w.sender.client = &http.Client{Transport: w.fake}
	w.sender.batch = 1
	w.sub = seedSubscription(t, pool, household, user, "https://1.1.1.1/bend?"+user)
	if _, err := pool.Exec(ctx, `UPDATE push_subscriptions SET active_since=now()-($2*interval '1 second') WHERE id=$1`, w.sub, int(age.Seconds())+3600); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO push_outbox(household_id,user_id,kind,payload,created_at) VALUES($1,$2,'REVIEW','{}',now()-($3*interval '1 second')) RETURNING id`, household, user, int(age.Seconds())).Scan(&w.outbox); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM push_outbox_delivery WHERE outbox_id=$1`, w.outbox)
		_, _ = pool.Exec(ctx, `DELETE FROM push_outbox WHERE id=$1`, w.outbox)
	})
	return w
}

func (w *outboxWorld) claimAndDeliver(t *testing.T) {
	t.Helper()
	rows, err := w.sender.claim(w.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("claimed %d rows", len(rows))
	}
	row := rows[0]
	if err := w.sender.deliver(w.ctx, groupKey{householdID: row.householdID, userID: row.userID}, rows, rowIDs(rows)); err != nil {
		t.Fatal(err)
	}
}

func (w *outboxWorld) makeAvailable(t *testing.T) {
	t.Helper()
	if _, err := w.pool.Exec(w.ctx, `UPDATE push_outbox SET available_at=now() WHERE id=$1`, w.outbox); err != nil {
		t.Fatal(err)
	}
}

func (w *outboxWorld) unsubscribe(t *testing.T) {
	t.Helper()
	if _, err := w.pool.Exec(w.ctx, `UPDATE push_subscriptions SET disabled_at=now() WHERE id=$1`, w.sub); err != nil {
		t.Fatal(err)
	}
}

func (w *outboxWorld) expire(t *testing.T) {
	t.Helper()
	if _, err := Expire(w.ctx, w.pool, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Hour); err != nil {
		t.Fatal(err)
	}
}

func (w *outboxWorld) read(t *testing.T) string {
	t.Helper()
	var sent, abandoned, live bool
	var status *string
	if err := w.pool.QueryRow(w.ctx, `SELECT sent_at IS NOT NULL,abandoned_at IS NOT NULL FROM push_outbox WHERE id=$1`, w.outbox).Scan(&sent, &abandoned); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(w.ctx, `SELECT (SELECT status FROM push_outbox_delivery WHERE outbox_id=$1 LIMIT 1),disabled_at IS NULL FROM push_subscriptions WHERE id=$2`, w.outbox, w.sub).Scan(&status, &live); err != nil {
		t.Fatal(err)
	}
	outbox := "N"
	if abandoned {
		outbox = "A"
	}
	if sent {
		outbox = "S"
	}
	delivery := "-"
	if status != nil {
		delivery = map[string]string{"PENDING": "P", "SENT": "S", "DEAD": "D", "FAILED": "F"}[*status]
	}
	subscription := "O"
	if live {
		subscription = "L"
	}
	return outbox + delivery + subscription
}

func bendExpectedSequences(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "push_outbox", "sequences.txt"))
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

func TestPushOutboxBendSequencesMatchSQL(t *testing.T) {
	want := bendExpectedSequences(t)
	if len(want) == 0 {
		t.Fatal("no sequences")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	for name, expected := range want {
		t.Run(name, func(t *testing.T) {
			switch name {
			case "deliver":
				w := newOutboxWorld(t, http.StatusCreated, 0)
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			case "retry-succeeds":
				w := newOutboxWorld(t, http.StatusInternalServerError, 0)
				w.claimAndDeliver(t)
				w.makeAvailable(t)
				w.fake.status = func(string, int) int { return http.StatusCreated }
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			case "exhaust":
				w := newOutboxWorld(t, http.StatusBadGateway, 0)
				w.sender.maxAttempts = 1
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			case "gone":
				w := newOutboxWorld(t, http.StatusGone, 0)
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			case "crash-retry":
				w := newOutboxWorld(t, http.StatusCreated, 0)
				if _, err := w.sender.claim(w.ctx); err != nil {
					t.Fatal(err)
				}
				w.makeAvailable(t)
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			case "expire-before-insert":
				w := newOutboxWorld(t, http.StatusInternalServerError, 2*time.Hour)
				rows, err := w.sender.claim(w.ctx)
				if err != nil || len(rows) != 1 {
					t.Fatalf("claim rows=%d err=%v", len(rows), err)
				}
				w.expire(t)
				row := rows[0]
				if err := w.sender.deliver(w.ctx, groupKey{householdID: row.householdID, userID: row.userID}, rows, rowIDs(rows)); err != nil {
					t.Fatal(err)
				}
				checkWorld(t, w, expected)
			case "unsub-then-deliver":
				w := newOutboxWorld(t, http.StatusCreated, 0)
				w.unsubscribe(t)
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			case "unsub-drains-pending":
				w := newOutboxWorld(t, http.StatusInternalServerError, 0)
				w.claimAndDeliver(t)
				w.unsubscribe(t)
				w.makeAvailable(t)
				w.fake.status = func(string, int) int { return http.StatusCreated }
				w.claimAndDeliver(t)
				checkWorld(t, w, expected)
			default:
				t.Fatalf("no SQL replay for sequence %q", name)
			}
		})
	}
}

func checkWorld(t *testing.T, w *outboxWorld, expected string) {
	t.Helper()
	if got := w.read(t); got != expected {
		t.Fatalf("sql=%q bend=%q", got, expected)
	}
}

func TestPushExpireDuringDeliveryLeavesNoPendingDelivery(t *testing.T) {
	world := newOutboxWorld(t, http.StatusInternalServerError, 2*time.Hour)
	rows, err := world.sender.claim(world.ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("claim rows=%d err=%v", len(rows), err)
	}
	world.expire(t)
	row := rows[0]
	if err := world.sender.deliver(world.ctx, groupKey{householdID: row.householdID, userID: row.userID}, rows, rowIDs(rows)); err != nil {
		t.Fatal(err)
	}
	if got := world.read(t); got != "A-L" {
		t.Fatalf("delivery inserted on an abandoned outbox, got %q", got)
	}
	if got := countDeliveries(t, world, world.outbox); got != 0 {
		t.Fatalf("deliveries = %d", got)
	}
	world.makeAvailable(t)
	if _, err := world.sender.RunOnce(world.ctx); err != nil {
		t.Fatal(err)
	}
	if got := world.read(t); got != "A-L" {
		t.Fatalf("abandoned outbox changed on another pass, got %q", got)
	}
	if _, err := Purge(world.ctx, world.pool, slog.New(slog.NewTextHandler(io.Discard, nil)), 0); err != nil {
		t.Fatal(err)
	}
	var outbox int
	if err := world.pool.QueryRow(world.ctx, `SELECT count(*) FROM push_outbox WHERE id=$1`, world.outbox).Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	if outbox != 0 {
		t.Fatalf("abandoned outbox survived the purge")
	}
}

func TestPushExpireRetiresPendingDeliveryOnSettledOutbox(t *testing.T) {
	world := newOutboxWorld(t, http.StatusInternalServerError, 0)
	if _, err := world.pool.Exec(world.ctx, `UPDATE push_outbox SET abandoned_at=now() WHERE id=$1`, world.outbox); err != nil {
		t.Fatal(err)
	}
	if _, err := world.pool.Exec(world.ctx, `INSERT INTO push_outbox_delivery(outbox_id,subscription_id) VALUES($1,$2)`, world.outbox, world.sub); err != nil {
		t.Fatal(err)
	}
	world.expire(t)
	var status string
	if err := world.pool.QueryRow(world.ctx, `SELECT status FROM push_outbox_delivery WHERE outbox_id=$1`, world.outbox).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "DEAD" {
		t.Fatalf("pending delivery on an abandoned outbox has status %q", status)
	}
	if _, err := Purge(world.ctx, world.pool, slog.New(slog.NewTextHandler(io.Discard, nil)), 0); err != nil {
		t.Fatal(err)
	}
	var outbox int
	if err := world.pool.QueryRow(world.ctx, `SELECT count(*) FROM push_outbox WHERE id=$1`, world.outbox).Scan(&outbox); err != nil {
		t.Fatal(err)
	}
	if outbox != 0 || countDeliveries(t, world, world.outbox) != 0 {
		t.Fatalf("repaired outbox was not purged")
	}
}

func countDeliveries(t *testing.T, world *outboxWorld, outboxID int64) int {
	t.Helper()
	var count int
	if err := world.pool.QueryRow(world.ctx, `SELECT count(*) FROM push_outbox_delivery WHERE outbox_id=$1`, outboxID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
