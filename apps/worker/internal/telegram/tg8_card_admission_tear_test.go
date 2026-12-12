package telegram

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

var tg8SweepSeq atomic.Int64

func tg8WithBot(fn func(*Bot)) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"result":{"message_id":%d}}`, 70000+liveCardMessageSeq.Add(1))))
	}))
	defer server.Close()
	bot := NewBot("token")
	bot.base = server.URL
	fn(bot)
}

func tg8WithLiveCard(t *testing.T, fn func(c *liveCardChat)) {
	c := newLiveCardChat(t)
	defer c.pool.Close()
	fn(c)
}

func tg8CardAdmissionSequence(t *testing.T, idx int) {
	lines, err := tg8Golden("card_admission")
	if err != nil {
		t.Fatal(err)
	}
	if idx < 0 || idx >= len(lines) {
		t.Fatalf("bad admission row %d", idx)
	}
	events, want, ok := strings.Cut(lines[idx], "|")
	if !ok {
		t.Fatalf("malformed fixture line %q", lines[idx])
	}
	tg8WithLiveCard(t, func(c *liveCardChat) {
		for _, event := range strings.Split(events, ",") {
			c.apply(event)
		}
		if got := c.observed(); got != want {
			t.Fatalf("model and SQL disagree after %s\nmodel: %s\nreal:  %s", events, want, got)
		}
	})
}

func tg8CardRevivedKeepsOne(t *testing.T) {
	for _, events := range []string{
		"A,D0,Y0,A,D1,R0",
		"A,D0,X0,A,R0",
		"A,D0,A,B0",
	} {
		events := events
		tg8WithLiveCard(t, func(c *liveCardChat) {
			for _, event := range strings.Split(events, ",") {
				c.apply(event)
			}
			c.wantOrderlyChat(events)
		})
	}
}

func tg8CardRenewalKeepsOne(t *testing.T) {
	tg8WithLiveCard(t, func(c *liveCardChat) {
		for _, event := range []string{"A", "D0", "X0", "A"} {
			c.apply(event)
		}
		tx, err := c.pool.Begin(c.ctx)
		c.must(err)
		defer tx.Rollback(c.ctx)
		c.must(renewShownProjection(c.ctx, tx, c.requests[0], c.recipients[0], c.chat))
		c.must(tx.Commit(c.ctx))
		c.wantOrderlyChat("the assistant re-showed an expired card")
		if got := c.row(0).delivery; got != "SENT" {
			t.Fatalf("the re-shown card is %s, want SENT", got)
		}
	})
}

func tg8CardDemotedReleased(t *testing.T) {
	tg8WithLiveCard(t, func(c *liveCardChat) {
		for _, event := range []string{"A", "D0", "Y0", "A", "D1", "R0"} {
			c.apply(event)
		}
		if got := c.row(0).delivery; got != "SENT" {
			t.Fatalf("the replied-to card is %s, want SENT", got)
		}
		demoted := c.row(1)
		if demoted.delivery != "QUEUED" || demoted.message {
			t.Fatalf("the displaced card is %+v, want QUEUED without a message", demoted)
		}
		var retired int
		c.must(c.pool.QueryRow(c.ctx, `SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND status='PENDING' AND payload_json->>'review_request_id'=$1 AND (payload_json->>'superseded')::boolean`, c.requests[1]).Scan(&retired))
		if retired != 1 {
			t.Fatalf("the displaced message has %d retirement jobs, want 1", retired)
		}
		c.apply("C0")
		if got := c.row(1).delivery; got != "PENDING" {
			t.Fatalf("the displaced card is %s after the revived card settled, want PENDING", got)
		}
		c.apply("D1")
		after := c.row(1)
		if after.delivery != "SENT" || !after.message {
			t.Fatalf("the displaced card is %+v after delivery, want SENT with a message", after)
		}
		c.wantOrderlyChat("the displaced card was delivered again")
	})
}

func tg8CardRunningSendYields(t *testing.T) {
	tg8WithLiveCard(t, func(c *liveCardChat) {
		for _, event := range []string{"A", "D0", "Y0", "A"} {
			c.apply(event)
		}
		send := c.claimSend(1)
		c.apply("R0")
		if got := c.row(1).delivery; got != "PENDING" {
			t.Fatalf("the card with a running send is %s, want PENDING until its send finishes", got)
		}
		c.completeSend(send)
		c.wantOrderlyChat("the running send finished")
		if live := c.liveCards(); live != 1 {
			t.Fatalf("%d live cards, want the revived card only", live)
		}
		if got := c.row(0).delivery; got != "SENT" {
			t.Fatalf("the revived card is %s, want SENT", got)
		}
		yielded := c.row(1)
		if yielded.delivery != "QUEUED" || yielded.message {
			t.Fatalf("the card that finished sending late is %+v, want QUEUED without a message", yielded)
		}
		if c.retirementJobs(1) != 1 {
			t.Fatal("the message sent late was not retired")
		}
		c.apply("C0")
		c.apply("D1")
		if after := c.row(1); after.delivery != "SENT" || !after.message {
			t.Fatalf("the yielded card is %+v after the revived card settled, want SENT with a message", after)
		}
		c.wantOrderlyChat("the yielded card was delivered again")
	})
}

func tg8CardDemotedMidStep(t *testing.T) {
	tg8WithLiveCard(t, func(c *liveCardChat) {
		for _, event := range []string{"A", "D0", "Y0", "A", "D1"} {
			c.apply(event)
		}
		_, err := c.pool.Exec(c.ctx, `UPDATE review_conversation SET state='AWAITING_DATE' WHERE review_request_id=$1`, c.requests[1])
		c.must(err)
		oldMessage := c.messageOf(1)
		var oldMarkup string
		c.must(c.pool.QueryRow(c.ctx, `SELECT COALESCE(delivered_markup::text,'') FROM review_request_message WHERE telegram_chat_id=$1 AND telegram_message_id=$2`, c.chat, oldMessage).Scan(&oldMarkup))

		c.apply("R0")
		waiting, err := c.processor.resolveReply(c.ctx, c.household, c.replyTo(oldMessage))
		c.must(err)
		if waiting.Kind != interactionWaitingCard {
			t.Fatalf("a reply to the retired message resolved to %s, want %s", waiting.Kind, interactionWaitingCard)
		}
		var state string
		c.must(c.pool.QueryRow(c.ctx, `SELECT state FROM review_conversation WHERE review_request_id=$1`, c.requests[1]).Scan(&state))
		if state != "AWAITING_DATE" {
			t.Fatalf("the reply to the retired message moved the step to %s", state)
		}

		c.apply("C0")
		c.apply("D1")
		newMessage := c.messageOf(1)
		if newMessage == 0 || newMessage == oldMessage {
			t.Fatalf("the demoted card is bound to message %d (old %d), want a new message", newMessage, oldMessage)
		}
		var newMarkup string
		c.must(c.pool.QueryRow(c.ctx, `SELECT COALESCE(delivered_markup::text,'') FROM review_request_message WHERE telegram_chat_id=$1 AND telegram_message_id=$2`, c.chat, newMessage).Scan(&newMarkup))
		if newMarkup != oldMarkup || newMarkup == "" || newMarkup == `{"inline_keyboard": []}` {
			t.Fatalf("the resent card carries markup %q, want the original %q", newMarkup, oldMarkup)
		}
		resumed, err := c.processor.resolveReply(c.ctx, c.household, c.replyTo(newMessage))
		c.must(err)
		if resumed.Kind != interactionCardStep || resumed.Card.ReviewRequestID != c.requests[1] || resumed.Card.State != "AWAITING_DATE" || resumed.Card.MessageID != newMessage {
			t.Fatalf("a reply to the resent card resolved to %+v", resumed)
		}
		viaOld, err := c.processor.resolveReply(c.ctx, c.household, c.replyTo(oldMessage))
		c.must(err)
		if viaOld.Kind != interactionCardStep || viaOld.Card.MessageID != newMessage {
			t.Fatalf("a reply to the retired message resolved to %+v, want the resent card", viaOld)
		}
		tap := telegramUpdate{CallbackQuery: &telegramCallbackQuery{}}
		tap.CallbackQuery.Message.Chat.ID, tap.CallbackQuery.Message.MessageID = c.chat, newMessage
		tapped, err := c.processor.resolveTap(c.ctx, c.household, tap)
		c.must(err)
		if tapped.Kind != interactionCardStep || tapped.Card.ReviewRequestID != c.requests[1] {
			t.Fatalf("a tap on the resent card resolved to %+v", tapped)
		}
	})
}

func tg8SweepPool(c *liveCardChat) (*pgxpool.Pool, func(), error) {
	schema := fmt.Sprintf("tg8_sweep_%d_%d", c.stamp, tg8SweepSeq.Add(1))
	stmts := []string{
		"CREATE SCHEMA " + schema,
		fmt.Sprintf(`CREATE VIEW %s.review_request AS SELECT * FROM public.review_request WHERE household_id='%s'`, schema, c.household),
		fmt.Sprintf(`CREATE VIEW %s.review_item AS SELECT * FROM public.review_item WHERE household_id='%s'`, schema, c.household),
		fmt.Sprintf(`CREATE VIEW %s.review_request_recipient AS SELECT * FROM public.review_request_recipient WHERE review_request_id IN (SELECT id FROM public.review_request WHERE household_id='%s')`, schema, c.household),
		fmt.Sprintf(`CREATE VIEW %s.job AS SELECT * FROM public.job WHERE payload_json->>'review_request_id' IN (SELECT id::text FROM public.review_request WHERE household_id='%s')`, schema, c.household),
	}
	for _, stmt := range stmts {
		if _, err := c.pool.Exec(c.ctx, stmt); err != nil {
			return nil, nil, err
		}
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		return nil, nil, err
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	sp, err := pgxpool.NewWithConfig(c.ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() {
		sp.Close()
		_, _ = c.pool.Exec(c.ctx, "DROP SCHEMA "+schema+" CASCADE")
	}
	return sp, cleanup, nil
}

func tg8SweepChat(c *liveCardChat) {
	sp, cleanup, err := tg8SweepPool(c)
	c.must(err)
	defer cleanup()
	_, _, err = (&Processor{pool: sp}).SweepReviewProjections(c.ctx, 1000)
	c.must(err)
}

func tg8CardDeliverClosed(t *testing.T) {
	tg8WithLiveCard(t, func(c *liveCardChat) {
		c.apply("A")
		c.apply("C0")
		c.apply("D0")
		if got := c.row(0).delivery; got != "SKIPPED" {
			t.Fatalf("a send for a closed request left the card %s, want SKIPPED", got)
		}
		c.wantOrderlyChat("a card was sent for a closed request")
	})
}

var tg8CardCases = []struct {
	name string
	fn   func(*testing.T)
}{
	{"revived-keeps-one", tg8CardRevivedKeepsOne},
	{"renewal-keeps-one", tg8CardRenewalKeepsOne},
	{"demoted-released", tg8CardDemotedReleased},
	{"running-send-yields", tg8CardRunningSendYields},
	{"demoted-mid-step", tg8CardDemotedMidStep},
	{"deliver-closed", tg8CardDeliverClosed},
}

func tg8CardCase(t *testing.T, name string) {
	for _, tc := range tg8CardCases {
		if tc.name == name {
			tc.fn(t)
			return
		}
	}
	t.Fatalf("unknown card case %q", name)
}

func tg8CardChoices(total, chunks int) func(*tearhost.World) ([]tearhost.Choice, error) {
	return func(*tearhost.World) ([]tearhost.Choice, error) {
		out := make([]tearhost.Choice, 0, total+chunks)
		for i := 0; i < total; i++ {
			out = append(out, tearhost.Exact(map[string]any{"op": "row", "i": i}, 1))
		}
		for c := 0; c < chunks; c++ {
			out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "i": c}, 8))
		}
		return out, nil
	}
}

func tg8CardAct(total, chunks int, one func(int) error) func(*tearhost.World, tearhost.Raw) (tearhost.Raw, error) {
	return func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
		var in struct {
			Op string `json:"op"`
			I  int    `json:"i"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		if in.Op == "chunk" {
			size := (total + chunks - 1) / chunks
			lo := in.I * size
			hi := lo + size
			if lo > total {
				lo = total
			}
			if hi > total {
				hi = total
			}
			for i := lo; i < hi; i++ {
				if err := one(i); err != nil {
					return nil, err
				}
			}
		} else if err := one(in.I); err != nil {
			return nil, err
		}
		w.Send("app", raw)
		return raw, nil
	}
}

func tg8CardAdmissionDef() tearhost.TestDef {
	sequences, err := tg8Golden("card_admission")
	if err != nil {
		panic(err)
	}
	total := len(sequences)
	chunks := (total + 1) / 2
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "tg8-card-admission", MaxSteps: 1, Hosts: []string{"app"}},
		Reply:   func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: tg8CardChoices(total, chunks),
		Act: tg8CardAct(total, chunks, func(i int) error {
			return tg8Run(func(t *testing.T) { tg8CardAdmissionSequence(t, i) })
		}),
	}
}

func tg8CardOneLiveDef() tearhost.TestDef {
	total := len(tg8CardCases)
	chunks := 3
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "tg8-card-one-live", MaxSteps: 1, Hosts: []string{"app"}},
		Reply:   func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
		Choices: tg8CardChoices(total, chunks),
		Act: tg8CardAct(total, chunks, func(i int) error {
			return tg8Run(func(t *testing.T) { tg8CardCase(t, tg8CardCases[i].name) })
		}),
	}
}

func init() {
	RegisterTear(tg8CardAdmissionDef(), tg8CardOneLiveDef())
}
