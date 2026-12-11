package telegram_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/telegram"
)

var tg7ExtPools []*pgxpool.Pool

func tg7ExtTrack(p *pipe) *pipe {
	tg7ExtPools = append(tg7ExtPools, p.pool)
	return p
}

func tg7ExtRun(fn func(t *testing.T)) {
	tt := &testing.T{}
	done := make(chan any, 1)
	go func() {
		defer func() { done <- recover() }()
		fn(tt)
	}()
	if r := <-done; r != nil {
		panic(r)
	}
	if tt.Failed() {
		panic(fmt.Errorf("subtest failed (see testing output)"))
	}
	if tt.Skipped() {
		panic(fmt.Errorf("subtest skipped"))
	}
}

func tg7ExtDo(fn func(t *testing.T)) (err error) {
	defer func() {
		for _, pool := range tg7ExtPools {
			pool.Close()
		}
		tg7ExtPools = nil
	}()
	defer func() {
		if r := recover(); r != nil {
			switch v := r.(type) {
			case error:
				err = v
			default:
				err = fmt.Errorf("%v", r)
			}
		}
	}()
	tg7ExtRun(fn)
	return nil
}

func tg7ExtRequire(ok bool, format string, args ...any) {
	if !ok {
		panic(fmt.Errorf(format, args...))
	}
}

func tg7ExtChk(err error) {
	if err != nil {
		panic(err)
	}
}

func tg7ExtDef(id string, cases []string, run func(string) error, chunks int) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: id, MaxSteps: 1, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			out := make([]tearhost.Choice, 0, len(cases)+chunks)
			for _, c := range cases {
				out = append(out, tearhost.Exact(map[string]any{"op": "case", "case": c}, 1))
			}
			for index := 0; index < chunks; index++ {
				out = append(out, tearhost.Exact(map[string]any{"op": "chunk", "idx": index}, 8))
			}
			return out, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				Case string `json:"case"`
				Idx  int    `json:"idx"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			if in.Op == "chunk" {
				size := (len(cases) + chunks - 1) / chunks
				lo := in.Idx * size
				if lo > len(cases) {
					lo = len(cases)
				}
				hi := lo + size
				if hi > len(cases) {
					hi = len(cases)
				}
				for _, c := range cases[lo:hi] {
					if err := run(c); err != nil {
						return nil, fmt.Errorf("case %s: %w", c, err)
					}
				}
				w.Send("app", raw)
				return json.Marshal(map[string]any{"op": "chunk", "idx": in.Idx})
			}
			if err := run(in.Case); err != nil {
				return nil, fmt.Errorf("case %s: %w", in.Case, err)
			}
			w.Send("app", raw)
			return json.Marshal(map[string]any{"op": "case", "case": in.Case})
		},
		Reply: func(*tearhost.World, tearhost.Sent, tearhost.Raw) error { return nil },
	}
}

func tg7CaseMergedProposal() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, _ := p.mergedPair()
		got := p.str(`SELECT category_candidate_id::text FROM transaction_proposal WHERE source_event_id=$1::uuid`, second.source)
		tg7ExtRequire(got == p.catFood, "MERGED proposal category candidate = %q, want the validated extraction category %q", got, p.catFood)
	})
}

func tg7CaseDisputeConfirm() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, original := p.mergedPair()
		before := p.snapshot(original)
		source, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.toolStatus(source) == "EVIDENCE_DISPUTE_STAGED", "dispute tool status = %q", p.toolStatus(source))
		staged := p.stagedID()
		tg7ExtRequire(p.staged() == 1 && p.confirmed() == 1, "staging confirmed something: staged=%d confirmed=%d", p.staged(), p.confirmed())
		tg7ExtRequire(p.str(`SELECT category_id::text FROM transaction WHERE id=$1::uuid`, staged) == p.catFood, "staged category = %q, want extraction category", p.str(`SELECT category_id::text FROM transaction WHERE id=$1::uuid`, staged))
		card := p.card()
		_, err = p.press("review:dispute:confirm", card, p.tgUser)
		tg7ExtRequire(err == nil, "confirm callback: %v", err)
		tg7ExtRequire(p.confirmed() == 2 && p.staged() == 0, "after confirm confirmed=%d staged=%d", p.confirmed(), p.staged())
		tg7ExtRequire(p.snapshot(original) == before, "original transaction changed: %+v -> %+v", before, p.snapshot(original))
		for _, column := range []string{"category_id", "source_confidence", "classification_confidence"} {
			a := p.str(fmt.Sprintf(`SELECT %s::text FROM transaction WHERE id=$1::uuid`, column), original)
			b := p.str(fmt.Sprintf(`SELECT %s::text FROM transaction WHERE id=$1::uuid`, column), staged)
			tg7ExtRequire(a != "" && a == b, "%s: original=%q repaired=%q, want equal and set", column, a, b)
		}
		tg7ExtRequire(p.str(`SELECT merchant_id::text FROM transaction WHERE id=$1::uuid`, staged) != "", "repaired transaction has no merchant_id")
		tg7ExtRequire(p.str(`SELECT metadata_json->>'link_status' FROM transaction_evidence WHERE source_event_id=$1::uuid AND transaction_id=$2::uuid`, second.source, original) == "SUPERSEDED", "old link was not superseded")
		tg7ExtRequire(p.n(`SELECT count(*) FROM transaction_evidence WHERE source_event_id=$1::uuid AND evidence_type='TRANSACTION_SCREENSHOT' AND COALESCE(metadata_json->>'link_status','ACTIVE')='ACTIVE'`, second.source) == 1, "want exactly one active link for the second screenshot")
		p.gw.agent = func(call int, request gateway.AgentRequest) gateway.AgentResponse {
			if call%2 != 0 {
				return gateway.AgentResponse{Text: "Menunggu konfirmasi."}
			}
			content, _ := request.Content.(map[string]any)
			turn, _ := content["turn_context"].(map[string]any)
			bound, _ := turn["bound_evidence"].(map[string]any)
			canonical, _ := bound["canonical"].(map[string]any)
			ref, _ := canonical["transaction_ref"].(string)
			args, _ := json.Marshal(map[string]any{"target_ref": ref, "category_slug": "groceries", "period": "THIS_MONTH"})
			return gateway.AgentResponse{ToolCalls: []gateway.ToolCall{{CallID: "correct", Name: "propose_transaction_correction", Arguments: args}}}
		}
		p.gw.calls = 0
		_, err = p.text("kategorinya belanja rumah", second.message, p.tgUser)
		tg7ExtChk(err)
		got := p.str(`SELECT transaction_id::text FROM telegram_pending_action WHERE household_id=$1 ORDER BY created_at DESC LIMIT 1`, p.household)
		tg7ExtRequire(got == staged, "correction targets %q, want the new transaction %q (original %q)", got, staged, original)
		_, err = p.press("review:dispute:confirm", card, p.tgUser)
		tg7ExtRequire(err == nil, "repeat confirm: %v", err)
		tg7ExtRequire(p.confirmed() == 2, "repeat confirm created a transaction: %d", p.confirmed())
	})
}

func tg7CaseDisputeMemoryConflict() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, original := p.mergedPair()
		var merchantID string
		tg7ExtChk(p.pool.QueryRow(p.ctx, `SELECT merchant_id::text FROM transaction WHERE id=$1::uuid`, original).Scan(&merchantID))
		p.exec(`INSERT INTO merchant_alias(household_id,raw_name,normalized_merchant_id,default_category_id,auto_apply,created_from_user_confirmation) VALUES($1,'Synthetic Store',$2::uuid,$3::uuid,true,true)`, p.household, merchantID, p.catGroceries)
		_, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		staged := p.stagedID()
		tg7ExtRequire(p.str(`SELECT category_id::text FROM transaction WHERE id=$1::uuid`, staged) == "", "conflicting category sources must leave the category unresolved")
		card := p.card()
		_, err = p.press("review:dispute:confirm", card, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.confirmed() == 1 && p.staged() == 1, "confirm without category must not record: confirmed=%d staged=%d", p.confirmed(), p.staged())
		request := p.str(`SELECT r.id::text FROM review_request r JOIN review_item ri ON ri.id=r.review_item_id WHERE r.household_id=$1 AND r.status='OPEN' AND ri.decision->'decisionProvenance'->>'evidence_link_dispute'='true'`, p.household)
		tg7ExtRequire(strings.Contains(p.markupOf(request), "review:cat:"), "the existing category chooser was not offered: %s", p.markupOf(request))
		other := tg7ExtTrack(newPipe(t))
		_, err = p.press("review:cat:"+other.catFood, card, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.confirmed() == 1, "a category from another household was accepted")
		_, err = p.press("review:cat:"+p.catGroceries, card, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.confirmed() == 2 && p.str(`SELECT category_id::text FROM transaction WHERE id=$1::uuid`, staged) == p.catGroceries, "chosen category not applied: confirmed=%d", p.confirmed())
		tg7ExtRequire(p.str(`SELECT merchant_id::text FROM transaction WHERE id=$1::uuid`, staged) != "", "merchant not resolved on confirm")
	})
}

func tg7CaseDisputeRaisedAgain() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, original := p.mergedPair()
		before := p.snapshot(original)
		_, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		firstStaged := p.stagedID()
		source, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.toolStatus(source) == "EVIDENCE_DISPUTE_ALREADY_STAGED" && p.staged() == 1, "duplicate open staging: status=%q staged=%d", p.toolStatus(source), p.staged())
		card := p.card()
		_, err = p.press("review:dispute:reject", card, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.str(`SELECT status FROM transaction WHERE id=$1::uuid`, firstStaged) == "VOIDED" && p.staged() == 0 && p.confirmed() == 1, "reject must void the staged row and record nothing")
		tg7ExtRequire(p.snapshot(original) == before, "reject changed the original: %+v -> %+v", before, p.snapshot(original))
		source, err = p.text("sebenarnya ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.toolStatus(source) == "EVIDENCE_DISPUTE_STAGED" && p.staged() == 1 && p.stagedID() != firstStaged, "re-dispute after reject: status=%q staged=%d same=%v", p.toolStatus(source), p.staged(), p.stagedID() == firstStaged)
	})
}

func tg7CaseDisputeRace() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, original := p.mergedPair()
		before := p.snapshot(original)
		_, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		card := p.card()
		stranger := tg7ExtTrack(newPipe(t))
		for name, from := range map[string]int64{"unlinked user": p.tgUser + 424242, "other household user": stranger.tgUser} {
			_, err := p.press("review:dispute:confirm", card, from)
			tg7ExtRequire(err == nil, "%s: %v", name, err)
			tg7ExtRequire(p.confirmed() == 1 && p.staged() == 1, "%s resolved the dispute", name)
		}
		if _, err := p.press("review:dispute:confirm", card+1000, p.tgUser); err != nil || p.confirmed() != 1 {
			panic(fmt.Errorf("wrong message id: err=%v confirmed=%d", err, p.confirmed()))
		}
		var wg sync.WaitGroup
		for _, data := range []string{"review:dispute:confirm", "review:dispute:confirm", "review:dispute:reject"} {
			wg.Add(1)
			go func(data string) {
				defer wg.Done()
				_, _ = p.press(data, card, p.tgUser)
			}(data)
		}
		wg.Wait()
		confirmed, voided := p.confirmed(), p.n(`SELECT count(*) FROM transaction WHERE household_id=$1 AND status='VOIDED'`, p.household)
		switch {
		case confirmed == 2 && voided == 0 && p.str(`SELECT metadata_json->>'link_status' FROM transaction_evidence WHERE source_event_id=$1::uuid AND transaction_id=$2::uuid`, second.source, original) == "SUPERSEDED":
		case confirmed == 1 && voided == 1 && p.str(`SELECT COALESCE(metadata_json->>'link_status','ACTIVE') FROM transaction_evidence WHERE source_event_id=$1::uuid AND transaction_id=$2::uuid`, second.source, original) == "ACTIVE":
		default:
			panic(fmt.Errorf("inconsistent race outcome: confirmed=%d voided=%d", confirmed, voided))
		}
		got := p.snapshot(original)
		tg7ExtRequire(got.status == before.status && got.category == before.category && got.merchant == before.merchant && got.amount == before.amount, "original transaction changed by the race: %+v -> %+v", before, got)
	})
}

func tg7CaseDisputeForged() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, _ := p.mergedPair()
		_, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		card := p.card()
		for _, data := range []string{"review:dup:new", "review:dup:merge:0", "review:confirm"} {
			_, err := p.press(data, card, p.tgUser)
			tg7ExtRequire(err == nil, "%s: callback returned %v (would retry/fail the job)", data, err)
			tg7ExtRequire(p.confirmed() == 1 && p.staged() == 1, "%s resolved the staged dispute", data)
		}
		_, err = p.text("ya benar", card, p.tgUser)
		tg7ExtRequire(err == nil, "typed reply failed the job: %v", err)
		tg7ExtRequire(p.confirmed() == 1 && p.staged() == 1, "typed reply resolved the staged dispute: confirmed=%d staged=%d", p.confirmed(), p.staged())
	})
}

func tg7CaseDisputeRejectMergeTarget() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, _ := p.mergedPair()
		_, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		staged := p.stagedID()
		card := p.card()
		duplicate := p.str(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,voided_at) SELECT household_id,type,'VOIDED',amount,transaction_at,now() FROM transaction WHERE id=$1::uuid RETURNING id::text`, staged)
		p.exec(`INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2::uuid,$3::uuid,'ACTIVE',(SELECT user_id FROM telegram_identity WHERE household_id=$1 LIMIT 1))`, p.household, duplicate, staged)
		source, err := p.press("review:dispute:reject", card, p.tgUser)
		tg7ExtRequire(err == nil, "a refusal is a reply, not a failed job: %v", err)
		tg7ExtRequire(p.str(`SELECT status FROM transaction WHERE id=$1::uuid`, staged) == "NEEDS_REVIEW", "staged target status = %s", p.str(`SELECT status FROM transaction WHERE id=$1::uuid`, staged))
		tg7ExtRequire(p.n(`SELECT count(*) FROM review_item WHERE household_id=$1 AND transaction_id=$2::uuid AND status IN ('OPEN','PENDING_SEND')`, p.household, staged) == 1, "the dispute review must stay open")
		tg7ExtRequire(p.n(`SELECT count(*) FROM audit_log WHERE entity_id=$1::uuid AND action IN ('VOIDED','REJECT_REVIEW','TELEGRAM_REJECTED')`, staged) == 0, "a refusal must not audit a void")
		text := p.str(`SELECT COALESCE(string_agg(payload_json->>'text',' | '),'') FROM job WHERE type IN ('SEND_TELEGRAM_MESSAGE','EDIT_TELEGRAM_MESSAGE') AND (payload_json->>'chat_id')::bigint=$1`, p.chat)
		tg7ExtRequire(strings.Contains(text, "tujuan penggabungan yang masih aktif"), "reply = %q", text)
		tg7ExtRequire(p.str(`SELECT processing_status FROM source_event WHERE id=$1::uuid`, source) == "PROCESSED", "the callback's source event must settle, not fail")
	})
}

func tg7CaseDisputeKeepsSource() error {
	return tg7ExtDo(func(t *testing.T) {
		p := tg7ExtTrack(newPipe(t))
		_, second, _ := p.mergedPair()
		source, err := p.text("tapi ini transaksi baru", second.message, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.str(`SELECT processing_status FROM source_event WHERE id=$1::uuid`, source) == "NEEDS_REVIEW", "reply source committed with an open dispute review = %s", p.str(`SELECT processing_status FROM source_event WHERE id=$1::uuid`, source))
		tg7ExtRequire(p.staged() == 1 && p.n(`SELECT count(*) FROM review_item WHERE household_id=$1 AND transaction_id=$2::uuid AND status IN ('OPEN','PENDING_SEND')`, p.household, p.stagedID()) == 1, "the dispute review must stay live while the source is in review")
		card := p.card()
		_, err = p.press("review:dispute:confirm", card, p.tgUser)
		tg7ExtChk(err)
		tg7ExtRequire(p.str(`SELECT processing_status FROM source_event WHERE id=$1::uuid`, source) == "PROCESSED", "reply source after the dispute resolves = %s", p.str(`SELECT processing_status FROM source_event WHERE id=$1::uuid`, source))
	})
}

func init() {
	cases := []string{"merged-proposal", "dispute-confirm", "dispute-memory-conflict", "dispute-raised-again", "dispute-race", "dispute-forged", "dispute-reject-merge-target", "dispute-keeps-source"}
	telegram.RegisterTear(tg7ExtDef("tg7-evidence-dispute", cases, func(name string) error {
		switch name {
		case "merged-proposal":
			return tg7CaseMergedProposal()
		case "dispute-confirm":
			return tg7CaseDisputeConfirm()
		case "dispute-memory-conflict":
			return tg7CaseDisputeMemoryConflict()
		case "dispute-raised-again":
			return tg7CaseDisputeRaisedAgain()
		case "dispute-race":
			return tg7CaseDisputeRace()
		case "dispute-forged":
			return tg7CaseDisputeForged()
		case "dispute-reject-merge-target":
			return tg7CaseDisputeRejectMergeTarget()
		case "dispute-keeps-source":
			return tg7CaseDisputeKeepsSource()
		}
		panic(fmt.Errorf("unknown tg7 dispute case %q", name))
	}, 4))
}
