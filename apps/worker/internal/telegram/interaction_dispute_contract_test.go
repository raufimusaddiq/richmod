package telegram_test

import (
	"fmt"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

type disputeScene struct {
	p        *pipe
	original string
	request  string
	message  int64
	otherTG  int64
	other    int64
}

func (p *pipe) addMember() int64 {
	p.t.Helper()
	stamp := testsupport.UniqueStamp()
	var userID string
	p.must(p.pool.QueryRow(p.ctx, `INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Member','unused') RETURNING id::text`, fmt.Sprintf("dispute-member-%d@example.test", stamp)).Scan(&userID))
	p.exec(`INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, p.household, userID)
	chat := 2_000_000_000 + stamp%1_000_000_000
	p.exec(`INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, chat, p.household, userID)
	return chat
}

func newDisputeScene(t *testing.T, twoMembers bool) *disputeScene {
	t.Helper()
	p := newPipe(t)
	s := &disputeScene{p: p}
	if twoMembers {
		s.otherTG = p.addMember()
	}
	_, second, original := p.mergedPair()
	s.original = original
	if _, err := p.text("tapi ini transaksi baru", second.message, p.tgUser); err != nil {
		t.Fatal(err)
	}
	s.request = p.str(`SELECT r.id::text FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.household_id=$1 AND ri.decision->'decisionProvenance'->>'evidence_link_dispute'='true' ORDER BY r.created_at DESC LIMIT 1`, p.household)
	if s.request == "" {
		t.Fatal("the dispute produced no card")
	}
	p.seq += 2
	s.message = p.seq
	p.must(p.tg.BindReviewMessage(p.ctx, s.request, p.chat, s.message, s.cardText(p.chat)))
	if twoMembers {
		p.seq += 2
		s.other = p.seq
		p.must(p.tg.BindReviewMessage(p.ctx, s.request, s.otherTG, s.other, s.cardText(s.otherTG)))
	}
	return s
}

func (s *disputeScene) cardText(chat int64) string {
	return s.p.str(`SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at LIMIT 1`, s.request, chat)
}

func (s *disputeScene) cardMarkup() string {
	return s.p.str(`SELECT payload_json->>'reply_markup' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1 AND (payload_json->>'chat_id')::bigint=$2 ORDER BY created_at LIMIT 1`, s.request, s.p.chat)
}

func (s *disputeScene) edit(chat, message int64) string {
	return s.p.str(`SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, chat, message)
}

func (s *disputeScene) latest() string {
	return s.p.str(`SELECT payload_json->>'text' FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'review_request_id'=$1 OR payload_json->>'outcome_request_id'=$1) ORDER BY created_at DESC,id DESC LIMIT 1`, s.request)
}

func (s *disputeScene) pressIn(chat int64, data string, message int64) (string, error) {
	s.p.t.Helper()
	key := fmt.Sprintf("cb-%d-%d", testsupport.UniqueStamp(), pressSequence.Add(1))
	raw := fmt.Sprintf(`{"callback_query":{"id":%q,"data":%q,"from":{"id":%d},"message":{"message_id":%d,"chat":{"id":%d}}}}`, key, data, chat, message, chat)
	var source string
	s.p.must(s.p.pool.QueryRow(s.p.ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_CALLBACK',$2,now(),$3,'RECEIVED') RETURNING id::text`, s.p.household, key, []byte(key)).Scan(&source))
	s.p.exec(`INSERT INTO source_event_payload(source_event_id,payload_json) VALUES($1,$2::jsonb)`, source, raw)
	return source, s.p.tg.Process(s.p.ctx, source)
}

func (s *disputeScene) item() string {
	return s.p.str(`SELECT ri.status FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.id=$1::uuid`, s.request)
}
