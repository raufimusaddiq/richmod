package telegram

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (c *liveCardChat) failSend(i int) {
	c.t.Helper()
	if c.row(i).delivery != "PENDING" {
		return
	}
	send, ok := c.pendingSend(i)
	if !ok {
		return
	}
	tx, err := c.pool.Begin(c.ctx)
	c.must(err)
	defer tx.Rollback(c.ctx)
	c.must(ReviewDeliveryFailedTx(c.ctx, tx, send.JobID, send.Payload, errors.New("send failed")))
	c.must(tx.Commit(c.ctx))
	c.finishJob(send.JobID, "FAILED")
}

func (c *liveCardChat) claim(i int) {
	c.t.Helper()
	if c.row(i).delivery != "PENDING" {
		return
	}
	if send, ok := c.pendingSend(i); ok {
		_, err := c.pool.Exec(c.ctx, `UPDATE job SET status='RUNNING' WHERE id=$1 AND status='PENDING'`, send.JobID)
		c.must(err)
	}
}

func (c *liveCardChat) sweep() {
	c.t.Helper()
	_, _, err := c.processor.SweepReviewProjections(c.ctx, 1000)
	c.must(err)
}

func requestClass(status string) string {
	switch status {
	case "PENDING_SEND", "OPEN":
		return "ACTIVE"
	case "RESOLVED", "CANCELLED":
		return "CLOSED"
	}
	return status
}

func (c *liveCardChat) observed() string {
	c.t.Helper()
	out := make([]string, len(c.recipients))
	for i := range c.recipients {
		r := c.row(i)
		if r.delivery == "FAILED" || r.delivery == "SKIPPED" {
			out[i] = "GONE:ANY"
			continue
		}
		out[i] = r.delivery + ":" + requestClass(r.request)
	}
	return strings.Join(out, ",")
}

func TestCardAdmissionMatchesTheBendModel(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "verify", "bend", "card_admission", "fixture.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) < 60 {
		t.Fatalf("only %d fixture sequences", len(lines))
	}
	for _, line := range lines {
		events, want, ok := strings.Cut(line, "|")
		if !ok {
			t.Fatalf("malformed fixture line %q", line)
		}
		t.Run(events, func(t *testing.T) {
			c := newLiveCardChat(t)
			for _, event := range strings.Split(events, ",") {
				c.apply(event)
			}
			if got := c.observed(); got != want {
				t.Fatalf("model and SQL disagree after %s\nmodel: %s\nreal:  %s", events, want, got)
			}
		})
	}
}
