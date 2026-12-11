package telegram

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

func tg7AgeEvidence(t *testing.T, ctx context.Context, f agentIntegrationFixture, documentID string, minutes int) {
	t.Helper()
	_, err := f.pool.Exec(ctx, `UPDATE document SET created_at=now()-make_interval(mins => $2) WHERE id=$1`, documentID, minutes)
	mustAgentTest(t, err)
}

func tg7EvidenceReadCall(t *testing.T, ref string) (gateway.ToolCall, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"evidence_ref": ref})
	call := gateway.ToolCall{CallID: "read-evidence", Name: "get_evidence_context", Arguments: raw}
	args, err := ValidateNativeToolCall(call)
	mustAgentTest(t, err)
	return call, args
}

func (p *Processor) tg7BindRecentEvidence(ctx context.Context, householdID, sourceEventID string, update telegramUpdate) (*agentEvidenceBinding, []map[string]any, error) {
	candidates, err := p.recentEvidenceCandidates(ctx, householdID, update.Message.Chat.ID, update.Message.From.ID)
	if err != nil {
		return nil, nil, err
	}
	return p.bindRecentEvidenceFrom(ctx, householdID, sourceEventID, update, candidates)
}

func tg7CaseRecent(name string) error {
	return tg7Do(func(t *testing.T) {
		ctx := context.Background()
		switch name {
		case "single-fresh":
			f := tg7Agent(t, "recent-immediate")
			a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			p := NewProcessor(f.pool, nil)
			evidence, ambiguous, err := p.tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence != nil && ambiguous == nil && evidence.Document == canonicalDocumentID(a.documentID), "evidence=%+v ambiguous=%v, want the one fresh document", evidence, ambiguous)
			tg7Require(evidence.Context["binding"] == evidenceBindingImmediate, "binding = %v, want %s", evidence.Context["binding"], evidenceBindingImmediate)
			tg7Require(countRows(t, ctx, f, `SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND action='RECENT_CONTEXT_BINDING'`, f.householdID) == 1, "RECENT_CONTEXT_BINDING events must be 1")
		case "two-recent":
			f := tg7Agent(t, "recent-ambiguous")
			seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			seedEvidence(t, ctx, f, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
			p := NewProcessor(f.pool, nil)
			evidence, ambiguous, err := p.tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence == nil, "two candidates and no reply: the server chose %+v", evidence)
			tg7Require(len(ambiguous) == 2, "ambiguous set = %d, want both candidates", len(ambiguous))
			raw, _ := json.Marshal(ambiguous)
			for _, want := range []string{"Mirota", "Gacoan", "125000", "83000"} {
				tg7Require(strings.Contains(string(raw), want), "the clarification set hides %q: %s", want, raw)
			}
			tg7Require(countRows(t, ctx, f, `SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND action='AMBIGUOUS_CONTEXT'`, f.householdID) == 1, "AMBIGUOUS_CONTEXT events must be 1")
			tg7Require(countRows(t, ctx, f, `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1)+(SELECT count(*) FROM review_item WHERE household_id=$1)`, f.householdID) == 0, "ambiguity handling created rows")
		case "window/one-older":
			f := tg7Agent(t, "recent-hour")
			a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			tg7AgeEvidence(t, ctx, f, a.documentID, 30)
			evidence, ambiguous, err := NewProcessor(f.pool, nil).tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence != nil && ambiguous == nil && evidence.Context["binding"] == evidenceBindingRecent, "evidence=%+v ambiguous=%v, want RECENT binding", evidence, ambiguous)
		case "window/fresh-wins":
			f := tg7Agent(t, "recent-fresh-wins")
			old := seedEvidence(t, ctx, f, "old", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			fresh := seedEvidence(t, ctx, f, "fresh", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
			tg7AgeEvidence(t, ctx, f, old.documentID, 30)
			evidence, _, err := NewProcessor(f.pool, nil).tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence != nil && evidence.Document == canonicalDocumentID(fresh.documentID) && evidence.Context["binding"] == evidenceBindingImmediate, "evidence=%+v, want the fresh receipt bound IMMEDIATE", evidence)
		case "window/two-old":
			f := tg7Agent(t, "recent-two-old")
			a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			b := seedEvidence(t, ctx, f, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
			tg7AgeEvidence(t, ctx, f, a.documentID, 20)
			tg7AgeEvidence(t, ctx, f, b.documentID, 40)
			evidence, ambiguous, err := NewProcessor(f.pool, nil).tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence == nil && len(ambiguous) == 2, "evidence=%+v ambiguous=%d, want an ambiguous pair", evidence, len(ambiguous))
		case "window/expired":
			f := tg7Agent(t, "recent-expired")
			a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			tg7AgeEvidence(t, ctx, f, a.documentID, 61)
			evidence, ambiguous, err := NewProcessor(f.pool, nil).tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence == nil && ambiguous == nil, "stale evidence bound: %+v %v", evidence, ambiguous)
		case "window/bounded":
			f := tg7Agent(t, "recent-bounded")
			for i, label := range []string{"a", "b", "c", "d", "e"} {
				seedEvidence(t, ctx, f, label, evidenceSeedOptions{amount: "1000", merchant: "x", messageID: int64(101 + i)})
			}
			evidence, ambiguous, err := NewProcessor(f.pool, nil).tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence == nil && len(ambiguous) == maxRecentEvidence, "evidence=%+v ambiguous=%d, want %d", evidence, len(ambiguous), maxRecentEvidence)
		case "scoped":
			f := tg7Agent(t, "recent-scope")
			other := tg7Agent(t, "recent-scope-other")
			seedEvidence(t, ctx, other, "theirs", evidenceSeedOptions{amount: "999000", merchant: "Other", messageID: 101})
			failed := seedEvidence(t, ctx, f, "failed", evidenceSeedOptions{amount: "1000", merchant: "x", messageID: 102})
			_, err := f.pool.Exec(ctx, `UPDATE document SET status='FAILED' WHERE id=$1`, failed.documentID)
			tg7Chk(err)
			otherMember := seedEvidence(t, ctx, f, "member", evidenceSeedOptions{amount: "5000", merchant: "y", messageID: 103})
			_, err = f.pool.Exec(ctx, `UPDATE source_event SET telegram_chat_id=$2 WHERE id=$1`, otherMember.sourceID, f.chatID+5)
			tg7Chk(err)
			evidence, ambiguous, err := NewProcessor(f.pool, nil).tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence == nil && ambiguous == nil, "another household, a failed document, or another member's chat leaked in: %+v %v", evidence, ambiguous)
		case "tool-readonly":
			f := tg7Agent(t, "recent-tool")
			a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", linkTransaction: true})
			b := seedEvidence(t, ctx, f, "b", evidenceSeedOptions{amount: "83000", merchant: "Gacoan"})
			p := NewProcessor(f.pool, nil)
			if class, known := agentToolClassFor("get_evidence_context"); !known || class != agentToolRead {
				tg7Failf("class=%s known=%v, want READ", class, known)
			}
			found := false
			for _, tool := range readOnlyAgentTools(NativeFinanceTools(nil, false, false)) {
				found = found || tool.Name == "get_evidence_context"
			}
			tg7Require(found, "get_evidence_context is missing from the read-only catalog")
			for _, bad := range []string{a.documentID, a.sourceID, "ev_1", "", "tx_1", "'; DROP TABLE document;--"} {
				raw, _ := json.Marshal(map[string]any{"evidence_ref": bad})
				if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "get_evidence_context", Arguments: raw}); err == nil {
					tg7Failf("evidence_ref %q was accepted", bad)
				}
			}
			if _, err := ValidateNativeToolCall(gateway.ToolCall{Name: "get_evidence_context", Arguments: json.RawMessage(`{"evidence_ref":"a1b2c3d4_p0r0_ev1","document_id":"x"}`)}); err == nil {
				tg7Failf("an extra document_id argument was accepted")
			}
			contexts, err := p.loadEvidenceContexts(ctx, f.householdID, f.sourceID, f.update, []canonicalDocumentID{canonicalDocumentID(a.documentID), canonicalDocumentID(b.documentID)})
			tg7Chk(err)
			refA, refB := contexts[0]["evidence_ref"].(string), contexts[1]["evidence_ref"].(string)
			state := &agentState{SourceEventID: f.sourceID, HouseholdID: f.householdID, Update: f.update}
			call, args := tg7EvidenceReadCall(t, refB)
			result, err := p.executeAgentRead(ctx, state, call, args, "p1r1")
			tg7Chk(err)
			tg7Require(result.Class == agentToolRead && result.Status == "OK" && result.Facts["evidence"] != nil, "read result = %+v", result)
			if got, outcome, _ := p.resolveEvidenceRef(ctx, f.householdID, f.sourceID, f.update, evidenceRef(refA)); outcome != ceuResolved || string(got) != a.documentID {
				tg7Failf("a mid-turn re-read re-pointed A's ref: %q/%s", got, outcome)
			}
			rawResult, _ := json.Marshal(result)
			tg7Require(!strings.Contains(string(rawResult), a.documentID) && !strings.Contains(string(rawResult), b.documentID) && !strings.Contains(string(rawResult), a.transactionID), "tool result leaks a canonical id: %s", rawResult)
			_, err = f.pool.Exec(ctx, `UPDATE telegram_turn_reference SET expires_at=now()-interval '1 minute' WHERE household_id=$1 AND entity_type='EVIDENCE'`, f.householdID)
			tg7Chk(err)
			state2 := `SELECT (SELECT count(*) FROM transaction WHERE household_id=$1)+(SELECT count(*) FROM review_item WHERE household_id=$1)`
			before := countRows(t, ctx, f, state2, f.householdID)
			call, args = tg7EvidenceReadCall(t, refB)
			result, err = p.executeAgentRead(ctx, state, call, args, "p1r2")
			tg7Chk(err)
			tg7Require(result.Status == string(ceuReferenceExpired), "expired read status = %s, want REFERENCE_EXPIRED", result.Status)
			other := tg7Agent(t, "recent-tool-other")
			foreign := &agentState{SourceEventID: other.sourceID, HouseholdID: other.householdID, Update: other.update}
			call, args = tg7EvidenceReadCall(t, refA)
			result, err = p.executeAgentRead(ctx, foreign, call, args, "p1r3")
			tg7Chk(err)
			tg7Require(result.Status == string(ceuReferenceInvalid), "foreign read status = %s, want REFERENCE_INVALID", result.Status)
			tg7Require(countRows(t, ctx, f, state2, f.householdID) == before, "a read changed state")
		case "sending-user":
			f := tg7Agent(t, "recent-user")
			mine := seedEvidence(t, ctx, f, "mine", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			theirs := seedEvidence(t, ctx, f, "theirs", evidenceSeedOptions{amount: "83000", merchant: "Gacoan", messageID: 102})
			_, err := f.pool.Exec(ctx, `UPDATE source_event_payload SET payload_json=payload_json||jsonb_build_object('telegram_user_id',$2::bigint) WHERE source_event_id=$1`, theirs.sourceID, f.chatID+9)
			tg7Chk(err)
			p := NewProcessor(f.pool, nil)
			evidence, ambiguous, err := p.tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence != nil && ambiguous == nil && evidence.Document == canonicalDocumentID(mine.documentID), "evidence=%+v ambiguous=%v, want only this user's receipt", evidence, ambiguous)
			_, err = f.pool.Exec(ctx, `UPDATE source_event_payload SET payload_json=payload_json-'telegram_user_id' WHERE source_event_id=$1`, mine.sourceID)
			tg7Chk(err)
			evidence, _, err = p.tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update)
			tg7Chk(err)
			tg7Require(evidence != nil && evidence.Document == canonicalDocumentID(mine.documentID), "a row without a recorded sender was not matched through the chat id: %+v", evidence)
		case "broken":
			f := tg7Agent(t, "recent-broken")
			a := seedEvidence(t, ctx, f, "a", evidenceSeedOptions{amount: "125000", merchant: "Mirota", messageID: 101})
			_, err := f.pool.Exec(ctx, `UPDATE source_event_payload SET payload_json=payload_json||'{"telegram_user_id":"not-a-number"}'::jsonb WHERE source_event_id=$1`, a.sourceID)
			tg7Chk(err)
			p := NewProcessor(f.pool, nil)
			if _, _, err := p.tg7BindRecentEvidence(ctx, f.householdID, f.sourceID, f.update); err == nil {
				tg7Failf("the poisoned row did not break the lookup; the test would prove nothing")
			}
			loaded, loadErr := p.recentEvidenceCandidates(ctx, f.householdID, f.chatID, f.chatID)
			tg7Require(loadErr != nil, "the poisoned row did not break the candidates load")
			evidence, candidates := p.recentEvidenceContext(ctx, f.householdID, f.sourceID, f.update, loaded)
			tg7Require(evidence == nil && candidates == nil, "a failed lookup produced context: %+v %v", evidence, candidates)
		default:
			tg7Failf("unknown tg7 recent case %q", name)
		}
	})
}
