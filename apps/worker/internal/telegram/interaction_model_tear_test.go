package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/worker/internal/gateway"
)

type tgTrip struct {
	h     *contractHarness
	kind  string
	dead  bool
	model int
	stage int
}

func (tr *tgTrip) shim(fn func(t *testing.T)) {
	tg5Shim(func(t *testing.T) {
		tr.h.t = t
		fn(t)
	})
}

func (tr *tgTrip) fail(name, msg string) {
	panic(tearhost.Assert(name, msg))
}

func (tr *tgTrip) must(cond bool, name, msg string) {
	if !cond {
		tr.fail(name, msg)
	}
}

func (tr *tgTrip) card() (int64, string, []string) {
	var mid int64
	var text string
	var btns []string
	tr.shim(func(t *testing.T) { mid, text, btns = tr.h.current() })
	return mid, text, btns
}

func (tr *tgTrip) has(parts ...string) bool {
	_, text, _ := tr.card()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			return false
		}
	}
	return true
}

func (tr *tgTrip) btns(labels ...string) bool {
	_, _, got := tr.card()
	for _, l := range labels {
		found := false
		for _, b := range got {
			found = found || strings.HasPrefix(b, l+"|")
		}
		if !found {
			return false
		}
	}
	return true
}

func (tr *tgTrip) buttons() []string {
	_, _, got := tr.card()
	return got
}

func (tr *tgTrip) labels() []string {
	_, _, got := tr.card()
	var out []string
	for _, b := range got {
		out = append(out, strings.SplitN(b, "|", 2)[0])
	}
	return out
}

func (tr *tgTrip) hasButton(label string) bool {
	for _, b := range tr.buttons() {
		if strings.HasPrefix(b, label+"|") {
			return true
		}
	}
	return false
}

func (tr *tgTrip) buttonData(label string) string {
	for _, b := range tr.buttons() {
		if strings.HasPrefix(b, label+"|") {
			return strings.TrimPrefix(b, label+"|")
		}
	}
	return ""
}

func (tr *tgTrip) labelStr() string { return strings.Join(tr.labels(), ",") }

func (tr *tgTrip) txStatus() string {
	var s string
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT status FROM transaction WHERE id=$1`, tr.h.txID).Scan(&s))
	})
	return s
}

func (tr *tgTrip) count(sql string, args ...any) int {
	n := -1
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, sql, args...).Scan(&n))
	})
	return n
}

func (tr *tgTrip) itemStatus() string {
	var s string
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.id=$1`, tr.h.reviewID).Scan(&s))
	})
	return s
}

func (tr *tgTrip) itemStatusFor(txID string) string {
	var s string
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT ri.status FROM review_item ri JOIN review_request r ON r.review_item_id=ri.id WHERE r.transaction_id=$1::uuid`, txID).Scan(&s))
	})
	return s
}

func (tr *tgTrip) txDate(txID string) string {
	var s string
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','YYYY-MM-DD'),'') FROM transaction WHERE id=$1::uuid`, txID).Scan(&s))
	})
	return s
}

func (tr *tgTrip) payslipRecord() (string, int) {
	var at string
	var tx int
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(p.transaction_at::text,'') FROM transaction_proposal p JOIN review_item ri ON ri.proposal_id=p.id WHERE ri.id=$1`, tr.h.itemID).Scan(&at))
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT count(*) FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1`, tr.h.f.householdID).Scan(&tx))
	})
	return at, tx
}

func (tr *tgTrip) freshHarness(kind string, opts ...contractOption) {
	var h *contractHarness
	tg5Shim(func(t *testing.T) { h = newContractHarness(t, kind, opts...) })
	tr.h = h
	tr.kind = kind
	tr.dead = false
}

func (tr *tgTrip) closeH() {
	if tr.h != nil && tr.h.f.pool != nil {
		tr.h.f.pool.Close()
	}
	tr.h = nil
}

func (tr *tgTrip) settle() {
	tr.shim(func(t *testing.T) { tr.h.deliver() })
}

func (tr *tgTrip) tapLabel(label string) {
	tr.shim(func(t *testing.T) { tr.h.tapLabel(label) })
}

func (tr *tgTrip) tapData(data string) {
	tr.shim(func(t *testing.T) { tr.h.tap(data) })
}

func (tr *tgTrip) reply(text string) {
	tr.shim(func(t *testing.T) { tr.h.reply(text) })
}

func (tr *tgTrip) plain(text string) {
	tr.shim(func(t *testing.T) { tr.h.plain(text) })
}

func (tr *tgTrip) chatq(text string) {
	tr.shim(func(t *testing.T) { tr.h.chat(text) })
}

func (tr *tgTrip) threadReply(text string) {
	tr.shim(func(t *testing.T) { tr.h.threadReply(text) })
}

func (tr *tgTrip) question(mid int64, text string) {
	tr.shim(func(t *testing.T) { tr.h.question(mid, text) })
}

func tgOpenH(kind string, opts ...contractOption) (any, error) {
	tr := &tgTrip{}
	tr.freshHarness(kind, opts...)
	return tr, nil
}

type tgState struct {
	Step int `json:"step"`
}

type tgAct struct {
	Op    string `json:"op"`
	Label string `json:"label"`
	Text  string `json:"text"`
	Mode  string `json:"mode"`
	Idx   int    `json:"idx"`
	Acct  string `json:"acct"`
	Valid bool   `json:"valid"`
}

func tgRaw(v tgAct) tearhost.Raw {
	b, _ := json.Marshal(v)
	return b
}

func tgSend(w *tearhost.World, a tgAct) {
	w.Send("app", tgRaw(a))
}

func tgDone(tr *tgTrip) bool {
	_, _, btns := tr.card()
	if len(btns) == 0 {
		return true
	}
	if len(btns) == 1 && btns[0] == "Ubah|"+callbackUbah {
		return true
	}
	return tr.itemStatus() == "RESOLVED"
}

func tgDoText(tr *tgTrip, mode, text string) {
	switch mode {
	case "thread":
		tr.threadReply(text)
	case "plain":
		tr.shim(func(t *testing.T) { tr.h.chat(text) })
	case "reply":
		fallthrough
	default:
		tr.reply(text)
	}
}

var tgLiteralBadMerchant = map[string]bool{
	"12345": true, "1128 5635 31": true, "x": true,
	"satu dua tiga empat lima enam tujuh delapan sembilan": true,
}

func tgAssertTextBad(tr *tgTrip, beforeMid int64, beforeText string, beforeBtns []string, name1, name2 string) {
	mid, text, btns := tr.card()
	_ = mid
	_ = beforeMid
	_ = name1
	strip := func(s string) string {
		for _, a := range []string{"Maaf, aku belum menangkap itu.", "Nama merchant tidak bisa dipakai. Tulis nama merchant yang jelas.", "Nominalnya belum terbaca.", "Jumlahnya belum terbaca.", "Aku belum menemukan satu akun yang cocok", "Aku belum menemukan satu rekening yang cocok.", "Tanggal itu belum terjadi.", "Tanggal itu terlalu lama untuk slip ini.", "Tanggal itu terlalu lama.", "Pilihan itu tidak berlaku", "Pilihan itu sudah tidak berlaku.", "Kartu ini tidak bisa diabaikan.", "Jawabannya belum kuanggap", "🟡"} {
			s = strings.ReplaceAll(s, a, "")
		}
		return strings.Join(strings.Fields(s), " ")
	}
	if strip(text) != strip(beforeText) {
		tr.fail(name2, fmt.Sprintf("card text changed:\nbefore %q\nafter %q", beforeText, text))
	}
	if strings.Join(btns, "|") != strings.Join(beforeBtns, "|") {
		tr.fail(name2+"-buttons", fmt.Sprintf("buttons changed %v -> %v", beforeBtns, btns))
	}
}

func tgExpectedAmount(text string) (string, bool) {
	t := strings.TrimSpace(strings.ToLower(text))
	for _, f := range []string{"nominalnya", "nominal", "jumlahnya", "jumlah", "sebesar", "sekitar", "idr"} {
		t = strings.TrimSpace(strings.Replace(t, f, " ", 1))
	}
	fields := strings.Fields(t)
	if len(fields) > 0 && (fields[0] == "rp" || fields[0] == "rp.") {
		fields = fields[1:]
	}
	if len(fields) == 0 || len(fields) > 2 {
		return "", false
	}
	tok := fields[0]
	mult := int64(1)
	for _, u := range []struct {
		s string
		m int64
	}{{"jt", 1000000}, {"juta", 1000000}, {"rb", 1000}, {"ribu", 1000}, {"k", 1000}} {
		if strings.HasSuffix(tok, u.s) {
			mult = u.m
			tok = strings.TrimSuffix(tok, u.s)
			break
		}
	}
	if len(fields) == 2 {
		if mult != 1 {
			return "", false
		}
		switch fields[1] {
		case "rb", "ribu", "k":
			mult = 1000
		case "jt", "juta":
			mult = 1000000
		default:
			return "", false
		}
	}
	if mult == 1 {
		if strings.ContainsAny(tok, ".,") {
			parts := strings.FieldsFunc(tok, func(r rune) bool { return r == '.' || r == ',' })
			if len(parts[0]) > 3 {
				return "", false
			}
			for _, q := range parts[1:] {
				if len(q) != 3 {
					return "", false
				}
			}
			tok = strings.NewReplacer(".", "", ",", "").Replace(tok)
		}
		v, err := strconv.ParseInt(tok, 10, 64)
		if err != nil || v < 500 || v > 1000000000000 {
			return "", false
		}
		return strconv.FormatInt(v, 10), true
	}
	dec := strings.Replace(tok, ",", ".", 1)
	if strings.Count(dec, ".") > 1 {
		return "", false
	}
	num, ok := new(big.Rat).SetString(dec)
	if !ok {
		return "", false
	}
	num.Mul(num, big.NewRat(mult, 1))
	if !num.IsInt() || num.Sign() <= 0 {
		return "", false
	}
	s := num.Num().String()
	if num.Num().Cmp(big.NewInt(1000000000000)) > 0 || num.Num().Cmp(big.NewInt(500)) < 0 {
		return "", false
	}
	return s, true
}

func tgBadPurposeLiteral(text string) bool {
	if strings.Contains(text, "?") {
		return true
	}
	switch normalizeAnswer(text) {
	case "ya", "iya", "tidak", "oke", "ok":
		return true
	}
	if len(strings.Fields(text)) > 12 {
		return true
	}
	if len([]rune(strings.Join(strings.Fields(text), " "))) < 2 || len([]rune(strings.Join(strings.Fields(text), " "))) > 120 {
		return true
	}
	hasLetter := false
	for _, r := range text {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
		}
	}
	return !hasLetter
}

type tgCfg struct {
	id       string
	kind     string
	opts     []contractOption
	maxSteps int
	desc     string
}

func tgDef(cfg tgCfg, choices func(tr *tgTrip) []tearhost.Choice, act func(tr *tgTrip, a tgAct), check func(tr *tgTrip)) tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: cfg.id, Description: cfg.desc, MaxSteps: cfg.maxSteps, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open: func(_ tearhost.Ctx) (any, error) {
			return tgOpenH(cfg.kind, cfg.opts...)
		},
		Close: func(app any) error {
			app.(*tgTrip).closeH()
			return nil
		},
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			tr := w.App.(*tgTrip)
			if tr.dead {
				return []tearhost.Choice{tearhost.Generated("idle", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("idle")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(false)},
				), 1)}, nil
			}
			return choices(tr), nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tgAct
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			st := w.State.(*tgState)
			st.Step++
			if !tr.dead {
				tr.settle()
				act(tr, a)
			}
			tgSend(w, a)
			return raw, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			tr := w.App.(*tgTrip)
			st := w.State.(*tgState)
			outs := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				var a tgAct
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, err
				}
				st.Step++
				func() {
					defer func() {
						if r := recover(); r != nil {
							if f, ok := r.(tg5Fail); ok {
								panic(tearhost.Assert("harness-step", f.msg))
							}
							panic(r)
						}
					}()
					if !tr.dead {
						tr.settle()
						act(tr, a)
					}
				}()
				outs[i] = raw
				tgSend(w, a)
			}
			return outs, nil
		},
		Check: func(w *tearhost.World) error {
			tr := w.App.(*tgTrip)
			if tr.dead {
				return nil
			}
			check(tr)
			return nil
		},
	}
}

func tgOpenDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-interaction-model", kind: "UNKNOWN_MERCHANT", maxSteps: 10, desc: "merchant->category->remember engine order, unusable re-ask, resolver bindings, copy audit"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Makan", "Transportasi", "Ya, ingat", "Sekali ini", "Abaikan", "Kembali")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("  Warung   Contoh ", "12345", "1128 5635 31", "ya", "tidak", "makan", "transportasi")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("page", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("page")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Berikutnya", "Sebelumnya")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 1),
				tearhost.Generated("chatq", tearhost.GObject(
					teartoolChatq(),
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("berapa pengeluaranku minggu ini?")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(false)},
				), 1),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			mid0, text0, _ := tr.card()
			assistant0 := tr.h.picker.agentCalls
			if a.Op == "chatq" {
				tr.question(mid0, a.Text)
				if tr.h.picker.agentCalls != assistant0+1 {
					tr.fail("question-goes-to-assistant", fmt.Sprintf("assistant %d -> %d", assistant0, tr.h.picker.agentCalls))
				}
				mid, text, _ := tr.card()
				tr.must(mid == mid0 && text == text0, "question-leaves-card", "question changed the waiting card")
				tr.must(tr.txStatus() == "NEEDS_REVIEW", "question-leaves-tx", tr.txStatus())
				return
			}
			if a.Op == "page" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			if a.Op == "text" {
				isCat := tr.hasButton("Makan") || tr.hasButton("Transportasi")
				mid0, nowText, btns0 := tr.card()
				merchantNone := tr.count(`SELECT count(*) FROM transaction WHERE id=$1::uuid AND merchant_id IS NULL`, tr.h.txID) == 1
				isMerchantText := merchantNone && strings.Contains(nowText, "Ini bayar ke mana?") && tr.hasButton("Beli aset")
				text0 = nowText
				if isMerchantText && tgLiteralBadMerchant[strings.Join(strings.Fields(a.Text), " ")] && a.Mode == "reply" {
					status0 := tr.txStatus()
					tgDoText(tr, a.Mode, a.Text)
					tr.must(tr.h.picker.agentCalls == assistant0, "unusable-merchant-no-model", "model called for unusable merchant text")
					tr.must(tr.txStatus() == status0, "unusable-merchant-no-record", "tx changed on unusable merchant text")
					tgAssertTextBad(tr, mid0, text0, btns0, "unusable-merchant-same-step", "unusable-merchant-reshow")
					return
				}
				if isCat && isYesNoAnswer(a.Text) {
					tgDoText(tr, a.Mode, a.Text)
					tr.must(tr.txStatus() == "NEEDS_REVIEW", "yesno-on-category-no-record", tr.txStatus())
					return
				}
				if strings.Contains(a.Text, "?") && strings.Contains(text0, "Masuk kategori") {
					status0 := tr.txStatus()
					tgDoText(tr, a.Mode, a.Text)
					tr.must(tr.txStatus() == status0, "question-on-category-no-record", tr.txStatus())
					return
				}
				before := tr.txStatus()
				tgDoText(tr, a.Mode, a.Text)
				_ = before
				return
			}
		},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			if tr.txStatus() != "CONFIRMED" {
				tr.must(tr.count(`SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND auto_apply AND created_from_user_confirmation`, tr.h.f.householdID) == 0, "alias-only-after-explicit-remember", "alias exists before confirm")
				return
			}
			if tr.itemStatus() == "RESOLVED" {
				alias := tr.count(`SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND auto_apply AND created_from_user_confirmation`, tr.h.f.householdID)
				tr.must(alias <= 1, "alias-at-most-once", fmt.Sprint(alias))
				if alias == 1 {
					tr.must(tr.has("Diingat untuk") || tr.itemStatus() == "RESOLVED", "alias-remembered-outcome", "alias without remember outcome")
				}
			}
		})
}

func teartoolChatq() tearhost.GenField {
	return tearhost.GenField{Name: "op", Gen: tearhost.GConst("chatq")}
}

func tgTransferDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-transfer-model", kind: transferReviewType, opts: []contractOption{withAssetAccounts("Emas", "Reksa Contoh"), withInvestmentAccounts("Dana Contoh")}, maxSteps: 10, desc: "transfer classification kinds, account steps, paging, stale tokens, typed accounts"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Pengeluaran", "Pemasukan", "Ke rekening sendiri", "Rumah tangga", "Beli aset", "Investasi", "Abaikan", "Kembali", "Makan", "Emas", "Reksa Contoh", "Berikutnya", "Sebelumnya")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 4),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Emas", "Reksa Contoh", "Akun yang tidak ada", "makan", "ya", "Rumah tangga", "Pengeluaran")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			_, text0, _ := tr.card()
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				if a.Label == "Beli aset" || a.Label == "Investasi" {
					tr.tapLabel(a.Label)
					if strings.Contains(a.Label, "Beli") {
						tr.must(tr.hasButton("Emas") || tr.has("Belum ada"), "asset-step-offers-accounts", tr.labelStr())
					}
					return
				}
				if a.Label == "Investasi" {
					tr.tapLabel(a.Label)
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			if strings.Contains(text0, "akun mana?") && (a.Text == "Akun yang tidak ada") {
				mid0, t0, b0 := tr.card()
				tgDoText(tr, a.Mode, a.Text)
				mid, t1, _ := tr.card()
				tr.must(mid == mid0, "unknown-account-same-card", "unknown account text changed card message")
				_ = t0
				_ = t1
				_ = b0
				tr.must(tr.txStatus() != "CONFIRMED", "unknown-account-no-record", tr.txStatus())
				tr.must(tr.itemStatus() != "RESOLVED", "unknown-account-item-open", tr.itemStatus())
				return
			}
			tgDoText(tr, a.Mode, a.Text)
		},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			var typ, status, purpose, acctN string
			tr.shim(func(t *testing.T) {
				mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT t.type,t.status,t.purpose,COALESCE(w.name,'') FROM transaction t LEFT JOIN wealth_account w ON w.id=t.related_wealth_account_id WHERE t.id=$1`, tr.h.txID).Scan(&typ, &status, &purpose, &acctN))
			})
			if typ == "TRANSFER" && status == "CONFIRMED" {
				if purpose == "ASSET_PURCHASE" || purpose == "INVESTMENT_CONTRIBUTION" {
					tr.must(acctN != "", "transfer-account-bound", purpose+" without related account")
				}
				if purpose == "INTERNAL_TRANSFER" {
					tr.must(acctN == "", "own-transfer-no-account", acctN)
				}
			}
			if typ == "EXPENSE" && status == "CONFIRMED" {
				var cat string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(c.name,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, tr.h.txID).Scan(&cat))
				})
				tr.must(cat != "", "expense-needs-category", "confirmed expense without category")
			}
			if typ == "TRANSFER" && status == "CONFIRMED" {
				tr.must(tr.count(`SELECT count(*) FROM merchant WHERE household_id=$1`, tr.h.f.householdID) == 0, "account-not-merchant", "account name saved as merchant")
			}
		})
}

func tgFactsDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-facts-model", kind: "MISSING_TRANSACTION_DATE", opts: []contractOption{withCategory(), withMissingFacts("transaction_at", "transaction_semantics")}, maxSteps: 10, desc: "date/purpose compound facts in order, future/too-old refused, unusable purpose re-ask"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			yesterday, _ := yesterdayLabel()
			future := time.Now().In(jakartaLocation()).AddDate(0, 0, 5).Format("2 Jan 2006")
			old := time.Now().In(jakartaLocation()).AddDate(0, 0, -500).Format("2 Jan 2006")
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Hari ini", "Kemarin", "Tanggal lain", "Abaikan", "Makan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement(yesterday, future, old, "Uang jajan anak", "ya", "satu dua tiga empat lima enam tujuh delapan sembilan sepuluh sebelas duabelas tigabelas", "makan 25rb kemarin")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 4),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			_, text0, _ := tr.card()
			onDate := strings.Contains(text0, "terjadi tanggal") || strings.Contains(text0, "Tanggal pembayarannya")
			onPurpose := strings.Contains(text0, "Ini untuk apa?")
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			desc0 := ""
			tr.shim(func(t *testing.T) {
				mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(description,'') FROM transaction WHERE id=$1`, tr.h.txID).Scan(&desc0))
			})
			status0 := tr.txStatus()
			tgDoText(tr, a.Mode, a.Text)
			if onPurpose {
				if tgBadPurposeLiteral(a.Text) {
					tr.must(tr.txStatus() == status0, "unusable-purpose-no-record", tr.txStatus())
					d2 := ""
					tr.shim(func(t *testing.T) {
						mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(description,'') FROM transaction WHERE id=$1`, tr.h.txID).Scan(&d2))
					})
					tr.must(d2 == desc0, "unusable-purpose-desc-unchanged", d2)
					return
				}
				d2 := ""
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(description,'') FROM transaction WHERE id=$1`, tr.h.txID).Scan(&d2))
				})
				tr.must(d2 != "", "purpose-saved", "description empty after usable purpose")
			}
			if onDate {
				today := time.Now().In(jakartaLocation())
				futureText := today.AddDate(0, 0, 5).Format("2 Jan 2006")
				oldText := today.AddDate(0, 0, -500).Format("2 Jan 2006")
				yesterdayText, _ := yesterdayLabel()
				if a.Text == futureText {
					tr.must(tr.txStatus() == status0, "future-date-no-record", tr.txStatus())
					tr.must(tr.itemStatus() != "RESOLVED", "future-date-item-open", tr.itemStatus())
					if a.Mode != "plain" {
						tr.must(tr.has("Tanggal itu belum terjadi"), "future-date-ack-present", tr.labelStr())
					}
				}
				if a.Text == oldText {
					tr.must(tr.txStatus() == status0, "old-date-no-record", tr.txStatus())
					tr.must(tr.itemStatus() != "RESOLVED", "old-date-item-open", tr.itemStatus())
					if a.Mode != "plain" {
						tr.must(tr.has("Tanggal itu terlalu lama"), "old-date-ack-present", tr.labelStr())
					}
				}
				if a.Mode == "plain" && a.Text == yesterdayText && tr.h.txID != "" {
					var at *time.Time
					tr.shim(func(t *testing.T) {
						mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT transaction_at FROM transaction WHERE id=$1`, tr.h.txID).Scan(&at))
					})
					want := time.Now().In(jakartaLocation()).AddDate(0, 0, -1)
					got := time.Time{}
					if at != nil {
						got = at.In(jakartaLocation())
					}
					tr.must(at != nil && got.Year() == want.Year() && got.YearDay() == want.YearDay(), "plain-date-accepted", fmt.Sprint(at))
				}
			}
		},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			if tr.txStatus() == "CONFIRMED" {
				var hasDate bool
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT transaction_at IS NOT NULL FROM transaction WHERE id=$1`, tr.h.txID).Scan(&hasDate))
				})
				tr.must(hasDate, "confirmed-has-date", "confirmed without date")
			}
		})
}

func tgDateAmbiguityDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-date-ambiguity", kind: "MISSING_TRANSACTION_DATE", maxSteps: 4, desc: "two open date cards, plain date asks which card and records nothing, tapping a choice binds only that card"}
	plainDate := func() string { return time.Now().In(jakartaLocation()).AddDate(0, 0, -1).Format("2006-01-02") }
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("twodate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("twodate")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst(plainDate())},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("plain")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("choose", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("choose")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 2),
			}
		},
		func(tr *tgTrip, a tgAct) {
			pending := `SELECT count(*) FROM telegram_pending_card_choice WHERE household_id=$1 AND status='PENDING'`
			if a.Op == "twodate" {
				if tr.h.otherTxID == "" {
					tr.shim(func(t *testing.T) { tr.h.openOtherDateCard() })
				}
				if tr.itemStatusFor(tr.h.txID) == "RESOLVED" || tr.itemStatusFor(tr.h.otherTxID) == "RESOLVED" {
					return
				}
				if tr.count(pending, tr.h.f.householdID) > 0 {
					return
				}
				mainAt, otherAt := tr.txDate(tr.h.txID), tr.txDate(tr.h.otherTxID)
				tr.must(tr.itemStatusFor(tr.h.txID) != "RESOLVED" && tr.itemStatusFor(tr.h.otherTxID) != "RESOLVED", "date-ambiguity-baseline-open", tr.itemStatusFor(tr.h.txID)+"/"+tr.itemStatusFor(tr.h.otherTxID))
				tr.shim(func(t *testing.T) {
					_, err := sendText(t, tr.h.ctx, tr.h.f, tr.h.p, a.Text, 0)
					mustAgentTest(t, err)
					tr.h.absorb()
				})
				asks := tr.count(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE 'Tanggal % cocok untuk 2 kartu yang masih terbuka. Untuk yang mana?%'`, tr.h.f.chatID)
				tr.must(asks == 1, "date-ambiguity-asks-which", fmt.Sprint(asks))
				btns := tr.count(`SELECT count(*) FROM job j CROSS JOIN LATERAL jsonb_array_elements(j.payload_json->'reply_markup'->'inline_keyboard') AS r CROSS JOIN LATERAL jsonb_array_elements(r) AS b WHERE j.type='SEND_TELEGRAM_MESSAGE' AND (j.payload_json->>'chat_id')::bigint=$1 AND b->>'callback_data' LIKE 'pending:card:%'`, tr.h.f.chatID)
				tr.must(btns == 2, "date-ambiguity-one-button-per-card", fmt.Sprint(btns))
				tr.must(tr.txDate(tr.h.txID) == mainAt && tr.txDate(tr.h.otherTxID) == otherAt, "date-ambiguity-no-record", mainAt+"->"+tr.txDate(tr.h.txID)+" "+otherAt+"->"+tr.txDate(tr.h.otherTxID))
				tr.must(tr.itemStatusFor(tr.h.txID) != "RESOLVED" && tr.itemStatusFor(tr.h.otherTxID) != "RESOLVED", "date-ambiguity-items-open", tr.itemStatusFor(tr.h.txID)+"/"+tr.itemStatusFor(tr.h.otherTxID))
				return
			}
			if a.Op != "choose" {
				return
			}
			type option struct{ token, tx string }
			var options []option
			tr.shim(func(t *testing.T) {
				rows, err := tr.h.f.pool.Query(tr.h.ctx, `SELECT o.token::text,r.transaction_id::text FROM telegram_pending_card_choice_option o JOIN telegram_pending_card_choice c ON c.id=o.choice_id JOIN review_request r ON r.id=o.review_request_id WHERE c.household_id=$1 AND c.status='PENDING' ORDER BY o.position`, tr.h.f.householdID)
				mustAgentTest(t, err)
				defer rows.Close()
				for rows.Next() {
					var o option
					mustAgentTest(t, rows.Scan(&o.token, &o.tx))
					options = append(options, o)
				}
				mustAgentTest(t, rows.Err())
			})
			if len(options) != 2 {
				return
			}
			pick, skip := options[a.Idx%len(options)], options[(a.Idx+1)%len(options)]
			skipAt := tr.txDate(skip.tx)
			var question string
			var qerr error
			tr.shim(func(t *testing.T) {
				qerr = tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT payload_json->>'text' FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE '%Untuk yang mana?%' ORDER BY created_at DESC,id DESC LIMIT 1`, tr.h.f.chatID).Scan(&question)
			})
			tr.must(qerr == nil, "date-ambiguity-question-present", fmt.Sprint(qerr))
			var src string
			tr.shim(func(t *testing.T) {
				src = tr.h.seedTap(tr.h.f.chatID, nextMessageID(), question, callbackPendingCardPrefix+pick.token)
			})
			tr.must(src != "", "date-ambiguity-choice-source", src)
			tr.must(tr.h.p.Process(tr.h.ctx, src) == nil, "date-ambiguity-choice-processed", "card choice callback failed")
			tr.must(tr.txDate(pick.tx) == plainDate(), "date-ambiguity-chosen-bound", tr.txDate(pick.tx)+" item="+tr.itemStatusFor(pick.tx))
			tr.must(tr.txDate(skip.tx) == skipAt, "date-ambiguity-other-unbound", tr.txDate(skip.tx))
			tr.must(tr.itemStatusFor(pick.tx) == "RESOLVED", "date-ambiguity-chosen-resolved", tr.itemStatusFor(pick.tx))
			tr.must(tr.itemStatusFor(skip.tx) != "RESOLVED", "date-ambiguity-other-open", tr.itemStatusFor(skip.tx))
			tr.shim(func(t *testing.T) { tr.h.absorb() })
		},
		func(tr *tgTrip) {})
}

func tgAmountDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-amount-model", kind: "MISSING_AMOUNT", opts: []contractOption{withTransactionType("EXPENSE")}, maxSteps: 8, desc: "missing-amount proposal: parse bounds, expense settle, bad amount re-ask"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("54000", "54rb", "54.000", "1,5jt", "nominal 54000", "499", "ya", "tidak terbaca", "Rp 54.000")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 4),
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Abaikan", "Penghasilan", "Transfer sendiri")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 2),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			before := tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, tr.h.f.householdID)
			wantAmt, ok := tgExpectedAmount(a.Text)
			tgDoText(tr, a.Mode, a.Text)
			after := tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, tr.h.f.householdID)
			if !ok {
				tr.must(after == before, "bad-amount-creates-nothing", fmt.Sprintf("%d -> %d", before, after))
			}
			if ok && after > before {
				var amt string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT t.amount::text FROM transaction t WHERE t.household_id=$1 ORDER BY t.created_at DESC LIMIT 1`, tr.h.f.householdID).Scan(&amt))
				})
				tr.must(amt == wantAmt, "amount-exact", amt+" want "+wantAmt)
			}
		},
		func(tr *tgTrip) {
			tr.must(tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND amount<=0`, tr.h.f.householdID) == 0, "amount-positive", "non-positive transaction created")
		})
}

var tgBankAmounts = []string{"54000", "54rb", "54.000", "1,5jt", "2jt", "499", "ya", "tidak terbaca", "0", "150jt"}

func tgBankDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-bank-model", kind: bankKind, opts: []contractOption{withKnownBankAmount()}, maxSteps: 10, desc: "bank facts order amount-time-account-confirm, queue once, future/too-old refused"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			yesterday, _ := yesterdayLabel()
			future := time.Now().In(jakartaLocation()).AddDate(0, 0, 3).Format("2 Jan 2006")
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Hari ini", "Kemarin", "Waktu email", "Tanggal lain", "Catat", "Abaikan", "Rekening A", "Rekening B")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement(tgBankAmounts[0], tgBankAmounts[1], tgBankAmounts[2], tgBankAmounts[3], yesterday, future, "Rekening A", "Rekening Yang Tidak Ada")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				if a.Label == "Catat" {
					n := tr.count(bankQueued, tr.h.itemID)
					tr.must(n <= 1, "bank-queued-at-most-once", fmt.Sprint(n))
					if n == 1 {
						tr.must(tr.count(`SELECT count(*) FROM job WHERE type='COMPLETE_BANK_REVIEW' AND payload_json->>'review_id'=$1 AND payload_json->>'amount_idr' IS NOT NULL AND payload_json->>'amount_idr'<>'0' AND payload_json->>'transaction_at' IS NOT NULL`, tr.h.itemID) == 1, "bank-queued-payload", "queued job missing amount/time")
					}
				}
				return
			}
			tgDoText(tr, a.Mode, a.Text)
		},
		func(tr *tgTrip) {
			n := tr.count(bankQueued, tr.h.itemID)
			tr.must(n <= 1, "bank-queued-once-check", fmt.Sprint(n))
		})
}

func tgSalaryDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-salary-model", kind: "MISSING_PAY_DATE", maxSteps: 8, desc: "payslip salary choice then pay-date, future/too-old refused, settle once"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			yesterday, _ := yesterdayLabel()
			future := time.Now().In(jakartaLocation()).AddDate(0, 0, 10).Format("2 Jan 2006")
			old := time.Now().In(jakartaLocation()).AddDate(0, 0, -500).Format("2 Jan 2006")
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Catat sebagai gaji", "Gaji utama", "Pemasukan biasa", "Hari ini", "Kemarin", "Tanggal lain", "Abaikan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement(yesterday, future, old, "1/1", "ya", "Pemasukan biasa", "1/1")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				beforeTx := tr.count(`SELECT count(*) FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1`, tr.h.f.householdID)
				tr.tapLabel(a.Label)
				afterTx := tr.count(`SELECT count(*) FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1`, tr.h.f.householdID)
				if a.Label == "Abaikan" {
					tr.must(afterTx == beforeTx, "salary-ignore-records-nothing", fmt.Sprintf("%d -> %d", beforeTx, afterTx))
					tr.must(tr.itemStatus() == "RESOLVED", "salary-ignore-resolves", tr.itemStatus())
				}
				return
			}
			at0, n0 := tr.payslipRecord()
			_, textBefore, _ := tr.card()
			tgDoText(tr, a.Mode, a.Text)
			if strings.Contains(textBefore, "Tanggal pembayarannya") {
				todayS := time.Now().In(jakartaLocation())
				futureS := todayS.AddDate(0, 0, 10).Format("2 Jan 2006")
				oldS := todayS.AddDate(0, 0, -500).Format("2 Jan 2006")
				if a.Text == futureS {
					at1, n1 := tr.payslipRecord()
					tr.must(at1 == at0 && n1 == n0, "paydate-future-no-record", fmt.Sprintf("%q/%d -> %q/%d", at0, n0, at1, n1))
					tr.must(tr.itemStatus() != "RESOLVED", "paydate-future-item-open", tr.itemStatus())
					if a.Mode != "plain" {
						tr.must(tr.has("Tanggal itu belum terjadi"), "paydate-future-ack-present", tr.labelStr())
					}
				}
				if a.Text == oldS {
					at1, n1 := tr.payslipRecord()
					tr.must(at1 == at0 && n1 == n0, "paydate-old-no-record", fmt.Sprintf("%q/%d -> %q/%d", at0, n0, at1, n1))
					tr.must(tr.itemStatus() != "RESOLVED", "paydate-old-item-open", tr.itemStatus())
					if a.Mode != "plain" {
						tr.must(tr.has("Tanggal itu terlalu lama"), "paydate-old-ack-present", tr.labelStr())
					}
				}
			}
		},
		func(tr *tgTrip) {
			n := tr.count(`SELECT count(*) FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1`, tr.h.f.householdID)
			tr.must(n <= 1, "payslip-settles-once", fmt.Sprint(n))
			if n == 1 {
				var amt, typ, st string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT t.amount::text,t.type,t.status FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1 LIMIT 1`, tr.h.f.householdID).Scan(&amt, &typ, &st))
				})
				tr.must(amt == "8500000", "payslip-amount-exact", amt)
				tr.must(typ == "INCOME" && st == "CONFIRMED", "payslip-income-confirmed", typ+"/"+st)
				tr.must(tr.itemStatus() == "RESOLVED", "payslip-item-resolved", tr.itemStatus())
			}
			if n == 0 && tr.itemStatus() == "RESOLVED" {
				tr.must(tr.has("Diabaikan"), "payslip-ignore-outcome", tr.labelStr())
			}
		})
}

func tgCycleModelDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-cycle-model", kind: cycleReviewType, opts: []contractOption{withSavingsAccounts("Tabungan A", "Tabungan B", "Investasi A")}, maxSteps: 12, desc: "cycle residual whole/split exact, last-account rule, cancel/back, leave/missing"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("overshoot", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("overshoot")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("999999999")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Tabungan A", "Tabungan B", "Investasi A", "Bagi ke beberapa akun", "Semua sisa", "Kembali", "Batal", "Biarkan saja", "Ada transaksi belum tercatat", "Berikutnya", "Sebelumnya")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 4),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Tabungan A", "Tabungan B", "500rb", "1", "0", "999999999", "tidak terbaca", "ya")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			if a.Op == "overshoot" {
				tr.shim(func(t *testing.T) {
					tr.h.deliver()
					if tr.hasButton("Bagi ke beberapa akun") {
						tr.h.tapLabel("Bagi ke beberapa akun")
					}
					for _, lbl := range []string{"Tabungan A", "Tabungan B", "Investasi A"} {
						if tr.hasButton(lbl) {
							tr.h.reply(lbl)
							break
						}
					}
				})
				tr.must(tr.has("Berapa ke") || tr.hasButton("Semua sisa"), "cycle-overshoot-reached-split", tr.labelStr())
				allocSQL := `SELECT COALESCE(sum(amount_idr),0)::bigint FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`
				before := tr.count(allocSQL, tr.h.caseID)
				tr.reply("999999999")
				tr.must(tr.itemStatus() != "RESOLVED", "cycle-overshoot-no-settle", tr.itemStatus())
				tr.must(tr.has("tidak lebih dari sisa") || tr.has("Berapa ke"), "cycle-overshoot-reshown", tr.labelStr())
				after := tr.count(allocSQL, tr.h.caseID)
				tr.must(after == before, "cycle-overshoot-no-allocation", fmt.Sprintf("%d -> %d", before, after))
				return
			}
			_, textBefore, _ := tr.card()
			onSplitAmount := strings.Contains(textBefore, "Berapa ke ") || strings.Contains(textBefore, "Semua sisa")
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			wantAmt, isAmt := tgExpectedAmount(a.Text)
			_ = wantAmt
			tgDoText(tr, a.Mode, a.Text)
			if onSplitAmount && a.Text == "999999999" {
				tr.must(tr.itemStatus() != "RESOLVED" || tr.count(`SELECT COALESCE(sum(amount_idr),0)::bigint FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, tr.h.caseID) <= 1200000, "cycle-overshoot-refused", "overshoot settled")
				if isAmt {
					tr.must(tr.has("tidak lebih dari sisa") || tr.has("Berapa ke") || tr.has("Semua sisa") || tr.itemStatus() != "RESOLVED", "cycle-overshoot-reshown", tr.labelStr())
				}
			}
			if onSplitAmount && a.Text == "0" {
				tr.must(tr.itemStatus() != "RESOLVED", "cycle-zero-no-settle", tr.itemStatus())
			}
			var total int64
			_ = total
		},
		func(tr *tgTrip) {
			var total int64
			tr.shim(func(t *testing.T) {
				mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(sum(amount_idr),0)::bigint FROM cycle_residual_allocation WHERE cycle_residual_case_id=$1`, tr.h.caseID).Scan(&total))
			})
			tr.must(total <= 1200000, "cycle-never-exceeds", fmt.Sprint(total))
			if tr.itemStatus() == "RESOLVED" {
				var res int64
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT basis_residual_idr::bigint FROM cycle_residual_case WHERE id=$1`, tr.h.caseID).Scan(&res))
				})
				resAction := ""
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(resolution_action,'') FROM review_item WHERE id=$1`, tr.h.itemID).Scan(&resAction))
				})
				if resAction == "ALLOCATE_RETAINED_BALANCE" {
					tr.must(total == res, "cycle-settles-exact", fmt.Sprintf("%d want %d", total, res))
				}
			}
		})
}

func tgEvidenceDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-model", kind: dupKind, opts: []contractOption{withCandidates(2)}, maxSteps: 10, desc: "evidence duplicate/email/wealth/document/receipt/correction settle-once, stale tokens, label/typed routing"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Sama, gabungkan", "Sama, gabungkan 1", "Sama, gabungkan 2", "Beda, catat baru", "Abaikan", "Berikutnya", "Sebelumnya", "Makan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 4),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Sama, gabungkan", "Beda, catat baru", "Abaikan", "ya", "makan")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			offersMerge := tr.hasButton("Sama, gabungkan") || tr.hasButton("Sama, gabungkan 1") || tr.hasButton("Sama, gabungkan 2")
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				data := tr.buttonData(a.Label)
				if strings.HasPrefix(a.Label, "Sama, gabungkan") {
					tr.must(strings.HasPrefix(data, "review:dupm:"), "dup-merge-stamped-token", data)
					tr.must(offersMerge, "dup-merge-gate-open", tr.labelStr())
				}
				tr.tapLabel(a.Label)
				return
			}
			tgDoText(tr, a.Mode, a.Text)
			if strings.Contains(a.Text, "Sama, gabungkan") && offersMerge {
			}
		},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			merges := tr.count(`SELECT count(*) FROM reconciliation_merge WHERE source_transaction_id=$1::uuid AND status='ACTIVE'`, tr.h.txID)
			tr.must(merges <= 1, "merge-at-most-once", fmt.Sprint(merges))
			if merges == 1 {
				tr.must(tr.txStatus() == "VOIDED", "merge-voids-source-once", tr.txStatus())
				tr.must(tr.itemStatus() == "RESOLVED", "merge-item-resolved-once", tr.itemStatus())
			}
			if tr.hasButton("Sama, gabungkan") || tr.hasButton("Sama, gabungkan 1") {
				data := tr.buttonData("Sama, gabungkan")
				if data == "" {
					data = tr.buttonData("Sama, gabungkan 1")
				}
				tr.must(strings.HasPrefix(data, "review:dupm:"), "dup-merge-button-stamped", data)
			}
		})
}

func tgUbahModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg-ubah-model", Description: "ubah window over generated offsets: in-window edit once, at/after deadline no change",
			MaxSteps: 6, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open: func(_ tearhost.Ctx) (any, error) {
			return tgOpenH("AMBIGUOUS_CATEGORY", withCategory())
		},
		Close: func(app any) error {
			app.(*tgTrip).closeH()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GElement(-120, -1, 0, 1, 300)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GElement("category", "date", "remember", "foreign")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in tgAct
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			func() {
				defer func() {
					if r := recover(); r != nil {
						if f, ok := r.(tg5Fail); ok {
							panic(tearhost.Assert("ubah-step", f.msg))
						}
						panic(r)
					}
				}()
				tgUbahRun(tr, in.Idx, in.Acct)
			}()
			w.Send("app", raw)
			return raw, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			tr := w.App.(*tgTrip)
			outs := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				var in tgAct
				if err := json.Unmarshal(raw, &in); err != nil {
					return nil, err
				}
				func() {
					defer func() {
						if r := recover(); r != nil {
							if f, ok := r.(tg5Fail); ok {
								panic(tearhost.Assert("ubah-step", f.msg))
							}
							panic(r)
						}
					}()
					tgUbahRun(tr, in.Idx, in.Acct)
				}()
				outs[i] = raw
				w.Send("app", raw)
			}
			return outs, nil
		},
	}
}

func tgUbahRun(tr *tgTrip, offsetSec int, arm string) {
	h := tr.h
	h.t = &testing.T{}
	ctx := h.ctx
	pool := h.f.pool
	qid := func(sql string, args ...any) string {
		var id string
		tg5Chk(pool.QueryRow(ctx, sql, args...).Scan(&id))
		return id
	}
	other := qid(`INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, h.f.householdID, fmt.Sprintf("Makan Siang %d", time.Now().UnixNano()%1000000), fmt.Sprintf("makan-siang-%d", time.Now().UnixNano()))
	first := qid(`INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, h.f.householdID, fmt.Sprintf("Galon %d", time.Now().UnixNano()%1000000), fmt.Sprintf("galon-%d", time.Now().UnixNano()))
	merchant := qid(`INSERT INTO merchant(household_id,normalized_name) VALUES($1,$2) RETURNING id`, h.f.householdID, fmt.Sprintf("Tins %d", time.Now().UnixNano()%1000000))
	transaction := qid(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,merchant_id,category_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',23000,now(),$2,$3,now()) RETURNING id`, h.f.householdID, merchant, first)
	item := qid(`INSERT INTO review_item(household_id,transaction_id,review_type,status,resolved_at,decision) VALUES($1,$2,'AMBIGUOUS_CATEGORY','RESOLVED',now(),'{"version":1,"reasonCode":"AMBIGUOUS_CATEGORY","decisionClass":"EVIDENCE_GAP","missingFacts":["category"],"allowedActions":["CONFIRM_REVIEW","IGNORE"]}'::jsonb) RETURNING id`, h.f.householdID, transaction)
	request := qid(`INSERT INTO review_request(household_id,review_item_id,transaction_id,review_type,status,telegram_chat_id) VALUES($1,$2,$3,'AMBIGUOUS_CATEGORY','OPEN',$4) RETURNING id`, h.f.householdID, item, transaction, h.f.chatID)
	if arm == "date" || arm == "remember" {
		_, eErr := pool.Exec(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'PROCESSED')`, h.f.householdID, fmt.Sprintf("ubah-date-ev-%d", time.Now().UnixNano()), []byte(fmt.Sprint(time.Now().UnixNano())))
		tg5Chk(eErr)
		var evSrc string
		tg5Chk(pool.QueryRow(ctx, `SELECT id::text FROM source_event WHERE household_id=$1 ORDER BY created_at DESC LIMIT 1`, h.f.householdID).Scan(&evSrc))
		_, eErr = pool.Exec(ctx, `INSERT INTO transaction_evidence(transaction_id,source_event_id,evidence_type,metadata_json) VALUES($1,$2,'TELEGRAM_REVIEW_REPLY',jsonb_build_object('review_request_id',$3::uuid,'field','transaction_at','value','Kemarin'))`, transaction, evSrc, request)
		tg5Chk(eErr)
	}
	msgID := 100000 + (time.Now().UnixNano() % 100000000)
	_, err := pool.Exec(ctx, `INSERT INTO review_request_recipient(review_request_id,telegram_chat_id,telegram_message_id,delivered_text) VALUES($1,$2,$3,'done')`, request, h.f.chatID, msgID)
	tg5Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO review_conversation(review_request_id,state) VALUES($1,'RESOLVED')`, request)
	tg5Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO review_request_message(household_id,review_request_id,recipient_id,telegram_chat_id,telegram_message_id) SELECT $1,review_request_id,id,telegram_chat_id,telegram_message_id FROM review_request_recipient WHERE review_request_id=$2`, h.f.householdID, request)
	tg5Chk(err)
	_, err = pool.Exec(ctx, `INSERT INTO job(type,lane,payload_json) VALUES('EDIT_TELEGRAM_MESSAGE','INTERACTIVE',jsonb_build_object('chat_id',$1::bigint,'message_id',$2::bigint,'text','done','reply_markup','{"inline_keyboard":[[{"text":"Ubah","callback_data":"review:ubah"}]]}'::jsonb))`, h.f.chatID, msgID)
	tg5Chk(err)
	until := time.Now().In(jakartaLocation()).Add(39 * time.Minute)
	_, derr := pool.Exec(ctx, `UPDATE review_conversation SET context_json=context_json||jsonb_build_object('done_line','Tersimpan: done-note','done_note','catatan lama') WHERE review_request_id=$1`, request)
	tg5Chk(derr)
	stateJSON, _ := json.Marshal(ubahState{ChatID: h.f.chatID, MessageID: msgID, Until: until.UTC(), UserID: h.f.userID, Mode: "done"})
	_, err = pool.Exec(ctx, `UPDATE review_conversation SET context_json=jsonb_set(context_json,'{ubah}',$2::jsonb) WHERE review_request_id=$1`, request, string(stateJSON))
	tg5Chk(err)
	nowAt := until.Add(time.Duration(offsetSec) * time.Second)
	var before string
	tg5Chk(pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&before))
	var editsBefore int
	tg5Chk(pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsBefore))
	f := &cardFixture{t: new(testing.T), ctx: ctx, pool: pool, household: h.f.householdID, user: h.f.userID, chat: h.f.chatID}
	p := NewProcessor(pool, nil)
	p.now = func() time.Time { return nowAt }
	tt := new(testing.T)
	var text string
	latestText := func() string {
		var s string
		tg5Chk(pool.QueryRow(ctx, `SELECT payload_json->>'text' FROM job WHERE type='EDIT_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 ORDER BY created_at DESC,id DESC LIMIT 1`, h.f.chatID, msgID).Scan(&s))
		return s
	}
	text = latestText()
	if !ubahBoundaryTap(tt, p, f, msgID, callbackUbah, text) {
		panic(tg5Fail{fmt.Sprintf("tap must be handled offset=%d", offsetSec)})
	}
	if arm == "foreign" {
		foreignChat := time.Now().UnixNano() % 1000000000
		foreignUser := qid(`INSERT INTO "user"(email,display_name,password_hash) VALUES($1,'Foreign','unused') RETURNING id`, fmt.Sprintf("foreign-%d@example.test", time.Now().UnixNano()))
		_, ferr := pool.Exec(ctx, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'MEMBER')`, h.f.householdID, foreignUser)
		tg5Chk(ferr)
		_, ferr = pool.Exec(ctx, `INSERT INTO telegram_identity(telegram_user_id,household_id,user_id) VALUES($1,$2,$3)`, foreignChat, h.f.householdID, foreignUser)
		tg5Chk(ferr)
		ff := &cardFixture{t: new(testing.T), ctx: ctx, pool: pool, household: h.f.householdID, user: foreignUser, chat: foreignChat}
		_ = ubahBoundaryTap(tt, p, ff, msgID, callbackUbahCategory, latestText())
		var after string
		tg5Chk(pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&after))
		var editsAfter int
		tg5Chk(pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsAfter))
		tr.must(after == before && editsAfter == editsBefore, "ubah-foreign-no-change", fmt.Sprintf("%s -> %s edits %d -> %d", before, after, editsBefore, editsAfter))
	} else if offsetSec < 0 && arm == "date" {
		text = latestText()
		if !ubahBoundaryTap(tt, p, f, msgID, callbackUbahDate, text) {
			panic(tg5Fail{"date chooser must be handled"})
		}
		text = latestText()
		if !ubahBoundaryTap(tt, p, f, msgID, callbackDateYesterday, text) {
			panic(tg5Fail{"date tap must be handled"})
		}
		var editsAfter int
		tg5Chk(pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsAfter))
		tr.must(editsAfter == editsBefore+1, "ubah-date-edit-once", fmt.Sprintf("edits %d -> %d", editsBefore, editsAfter))
	} else if offsetSec < 0 && arm == "remember" {
		text = latestText()
		if !ubahBoundaryTap(tt, p, f, msgID, callbackUbahRemember, text) {
			panic(tg5Fail{"remember tap must be handled"})
		}
		aliases := 0
		tg5Chk(pool.QueryRow(ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND normalized_merchant_id=$2 AND default_category_id=$3 AND auto_apply`, h.f.householdID, merchant, first).Scan(&aliases))
		tr.must(aliases == 1, "ubah-remember-alias-once", fmt.Sprint(aliases))
	} else if offsetSec < 0 {
		text = latestText()
		if !ubahBoundaryTap(tt, p, f, msgID, callbackUbahCategory, text) {
			panic(tg5Fail{"category chooser must be handled"})
		}
		text = latestText()
		if !ubahBoundaryTap(tt, p, f, msgID, callbackCategory+other, text) {
			panic(tg5Fail{"category tap must be handled"})
		}
		var after string
		tg5Chk(pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&after))
		var editsAfter int
		tg5Chk(pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsAfter))
		tr.must(after == other && editsAfter == editsBefore+1, "ubah-in-window-edit-once", fmt.Sprintf("%s -> %s edits %d -> %d", before, after, editsBefore, editsAfter))
	} else {
		var after string
		tg5Chk(pool.QueryRow(ctx, `SELECT category_id::text FROM transaction WHERE id=$1`, transaction).Scan(&after))
		var editsAfter int
		tg5Chk(pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, transaction).Scan(&editsAfter))
		tr.must(after == before && editsAfter == editsBefore, "ubah-after-deadline-no-change", fmt.Sprintf("%s -> %s edits %d -> %d", before, after, editsBefore, editsAfter))
		var closed string
		tg5Chk(pool.QueryRow(ctx, `SELECT COALESCE(context_json->'ubah'->>'closed','false') FROM review_conversation WHERE review_request_id=$1`, request).Scan(&closed))
		tr.must(closed == "true", "ubah-deadline-closes-window", closed)
		var doneLine string
		tg5Chk(pool.QueryRow(ctx, `SELECT COALESCE(context_json->>'done_line','') FROM review_conversation WHERE review_request_id=$1`, request).Scan(&doneLine))
		tr.must(doneLine == "Tersimpan: done-note", "ubah-done-line-preserved", doneLine)
	}
	var rawUntil string
	tg5Chk(pool.QueryRow(ctx, `SELECT context_json->'ubah'->>'until' FROM review_conversation WHERE review_request_id=$1`, request).Scan(&rawUntil))
	parsed, perr := time.Parse(time.RFC3339Nano, rawUntil)
	tg5Chk(perr)
	tr.must(parsed.Equal(until), "ubah-never-extends-window", fmt.Sprintf("%s -> %s", until, parsed))
}

func tgPureDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg-pure-model", Description: "amount/date/text parsers over generated forms: exact values, bounds, rejections",
			MaxSteps: 10, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open:     func(_ tearhost.Ctx) (any, error) { return &tgTrip{}, nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("amount", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("amount")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("54rb", "54.000", "54000", "1,5jt", "1.5jt", "1,25rb", "0,001jt", "54 ribu", "54k", "Rp 54.000", "rp54.000", "nominal 54000", "499", "500", "0", "-5", "1.5", "1.5.2rb", "150jt", "100000000", "100000001", "1.000.000.000.000", "1000000000001", "ya", "54rb x", "")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("date", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("date")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("hari ini", "kemarin", "3 Okt", "25/9", "2026-10-03", "31 Feb", "32/1", "besok pagi", "1 Jan 2999", "")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("textrule", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("textrule")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Warung Contoh", "  Warung   Contoh ", "12345", "ya", "apa ini?", "/start", "satu", "satu dua tiga empat lima enam tujuh delapan sembilan", "Uang jajan anak", "bayar apa?")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("fmt", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fmt")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("0", "7", "500", "54000", "1500000", "100000000", "999999999999")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tgAct
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			switch a.Op {
			case "amount":
				v, ok := parseAnswerAmount(a.Text)
				if ok {
					tr.must(v.Sign() > 0, "answer-amount-positive", a.Text)
					tr.must(v.Cmp(big.NewInt(minAnswerAmount)) >= 0 && v.Cmp(big.NewInt(maxStepAmount)) <= 0, "answer-amount-bounds", v.String())
				}
				if strings.Contains(a.Text, "1,5jt") || strings.Contains(a.Text, "1.5jt") {
					tr.must(ok && v.String() == "1500000", "amount-jt-exact", fmt.Sprintf("%q ok=%v v=%v", a.Text, ok, v))
				}
				if a.Text == "54rb" || a.Text == "54.000" || a.Text == "54000" {
					tr.must(ok && v.String() == "54000", "amount-54k-exact", fmt.Sprintf("%q ok=%v v=%v", a.Text, ok, v))
				}
				if a.Text == "499" || a.Text == "0" || a.Text == "ya" || a.Text == "" {
					tr.must(!ok, "amount-rejected-below-bound", a.Text)
				}
			case "date":
				now := time.Now().In(jakartaLocation())
				d, ok := parseDateValue(a.Text, now, dateForwardDays)
				if ok {
					tr.must(d.Hour() == 0 && d.Minute() == 0 && d.Second() == 0, "date-midnight", d.String())
					if a.Text == "hari ini" {
						tr.must(d.Equal(jakartaMidnight(now)), "date-today-exact", d.String())
					}
					if a.Text == "kemarin" {
						tr.must(d.Equal(jakartaMidnight(now).AddDate(0, 0, -1)), "date-yesterday-exact", d.String())
					}
					if strings.Contains(a.Text, "2999") {
						tr.must(d.Year() == 2999, "date-explicit-year-kept", d.String())
					}
				}
				if a.Text == "31 Feb" || a.Text == "32/1" || a.Text == "" {
					tr.must(!ok, "date-invalid-rejected", a.Text)
				}
			case "textrule":
				mv, mok := usableMerchantText(a.Text)
				pv, pok := usablePurposeText(a.Text)
				if mok {
					tr.must(!strings.Contains(mv, "  "), "merchant-collapsed", mv)
					tr.must(len([]rune(mv)) >= 2 && len([]rune(mv)) <= 80, "merchant-length", mv)
				}
				if pok {
					tr.must(!strings.Contains(pv, "?"), "purpose-no-question", pv)
					tr.must(len(strings.Fields(pv)) <= 12, "purpose-words", pv)
				}
				if isYesNoAnswer(a.Text) || strings.Contains(a.Text, "?") {
					tr.must(!mok && !pok, "textrule-yesno-question-rejected", a.Text)
				}
			case "fmt":
				got := FormatIDR(a.Text)
				back := strings.ReplaceAll(got, ".", "")
				tr.must(back == a.Text, "format-round-trip", got+" vs "+a.Text)
				tr.must(!strings.Contains(got, ","), "format-no-comma", got)
				if a.Text == "54000" {
					tr.must(got == "54.000", "format-54k", got)
				}
				if a.Text == "1500000" {
					tr.must(got == "1.500.000", "format-1p5jt", got)
				}
				_ = strconv.Itoa(0)
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func init() {
	RegisterTear(
		tgOpenDef(),
		tgTransferDef(),
		tgFactsDef(),
		tgDateAmbiguityDef(),
		tgAmountDef(),
		tgBankDef(),
		tgSalaryDef(),
		tgCycleModelDef(),
		tgEvidenceDef(),
		tgUbahModelDef(),
		tgPureDef(),
		tgEmailSitDef(),
		tgWealthSitDef(),
		tgDocumentSitDef(),
		tgReceiptSitDef(),
		tgCorrectionSitDef(),
		tgUnsupportedSitDef(),
		tgResolverDef(),
		tgConcurrentDef(),
		tgBankVariantsDef(),
		tgAmountIncomeDef(),
		tg2SuccPureDef(),
		tg2SuccDBDef(),
		tgMergeGateDef(),
		tgEvalLiveDef(),
	)
}

func tgObs(tr *tgTrip) (string, string, string) {
	var st, acct, wealth string
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT fo.status,COALESCE(a.name,''),COALESCE(w.name,'') FROM financial_email_observation fo LEFT JOIN account a ON a.id=fo.resolved_account_id LEFT JOIN wealth_account w ON w.id=fo.resolved_wealth_account_id WHERE fo.id=$1`, tr.h.caseID).Scan(&st, &acct, &wealth))
	})
	return st, acct, wealth
}

func tgWealthObs(tr *tgTrip) (string, string) {
	var st, acct string
	tr.shim(func(t *testing.T) {
		mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT wo.status,COALESCE(w.name,'') FROM wealth_observation wo LEFT JOIN wealth_account w ON w.id=wo.resolved_wealth_account_id WHERE wo.id=$1`, tr.h.caseID).Scan(&st, &acct))
	})
	return st, acct
}

func tgEmailSitDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-email", kind: emailKind, maxSteps: 10, desc: "financial email funding->wealth two-step, queue once, unknown/stale reshown"}
	return tgSitDef(cfg, []string{"Rekening A", "Rekening B", "Emas Contoh", "Reksa Contoh", "Abaikan"},
		[]string{"Rekening A", "Rekening B", "Emas Contoh", "Reksa Contoh", "Rekening Yang Tidak Ada", "ya"},
		func(tr *tgTrip) {
			st, acct, wealth := tgObs(tr)
			beforeJobs := tr.count(`SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=(SELECT source_event_id::text FROM financial_email_observation WHERE id=$1)`, tr.h.caseID)
			_ = beforeJobs
			_, _ = acct, wealth
			tr.must(st == "REVIEW" || st == "PENDING" || st == "IGNORED", "email-obs-status-valid", st)
			if st == "PENDING" {
				tr.must(acct != "" && wealth != "", "email-pending-both-bound", acct+"/"+wealth)
				tr.must(tr.count(`SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=(SELECT source_event_id::text FROM financial_email_observation WHERE id=$1)`, tr.h.caseID) == 1, "email-queued-once", "queue count !=1")
				tr.must(tr.itemStatus() == "RESOLVED", "email-item-resolved", tr.itemStatus())
			}
			if st == "IGNORED" {
				tr.must(tr.count(`SELECT count(*) FROM job WHERE type='PROCESS_FINANCIAL_EMAIL' AND payload_json->>'source_event_id'=(SELECT source_event_id::text FROM financial_email_observation WHERE id=$1)`, tr.h.caseID) == 0, "email-ignore-no-queue", "ignored email queued")
			}
		})
}

func tgSitDef(cfg tgCfg, tapLabels, texts []string, check func(tr *tgTrip)) tearhost.TestDef {
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement(tgAny(tapLabels)...)},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 4),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement(tgAny(texts)...)},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			tgDoText(tr, a.Mode, a.Text)
		},
		check)
}

func tgAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func tgWealthSitDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-wealth", kind: wealthKind, maxSteps: 8, desc: "wealth observation snapshot recorded, no transaction row, stale reshown"}
	return tgSitDef(cfg, []string{"Emas Contoh", "Reksa Contoh", "Abaikan"},
		[]string{"Emas Contoh", "Reksa Contoh", "ya"},
		func(tr *tgTrip) {
			st, acct := tgWealthObs(tr)
			tr.must(st == "PENDING" || st == "ACCEPTED" || st == "IGNORED" || st == "DISMISSED", "wealth-status-valid", st)
			if st == "ACCEPTED" {
				tr.must(acct != "", "wealth-accepted-bound", "accepted without account")
				tr.must(tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND amount=15000000`, tr.h.f.householdID) == 0, "wealth-no-tx-row", "snapshot created transaction")
			}
			if st == "IGNORED" || st == "DISMISSED" {
				tr.must(tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND amount=15000000`, tr.h.f.householdID) == 0, "wealth-ignore-no-tx", "ignored wealth created transaction")
			}
		})
}

func tgDocumentSitDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-document", kind: readKind, maxSteps: 8, desc: "document reprocess queued once, ignore keeps photo evidence"}
	return tgSitDef(cfg, []string{"Proses ulang", "Abaikan"},
		[]string{"Proses ulang", "ya", "Abaikan"},
		func(tr *tgTrip) {
			n := tr.count(`SELECT count(*) FROM job WHERE type='PROCESS_DOCUMENT' AND payload_json->>'document_id'=$1`, tr.h.caseID)
			tr.must(n <= 1, "doc-reprocess-at-most-once", fmt.Sprint(n))
			if tr.itemStatus() == "RESOLVED" && n == 1 {
				jobs := tr.count(`SELECT count(*) FROM job WHERE type IN ('EDIT_TELEGRAM_MESSAGE','SEND_TELEGRAM_MESSAGE') AND (payload_json->>'review_request_id'=$1 OR payload_json->>'outcome_request_id'=$1) AND payload_json->>'text' LIKE '%dibaca ulang%'`, tr.h.reviewID)
				tr.must(jobs >= 1 || tr.has("dibaca ulang"), "doc-reprocess-outcome", "reprocess without outcome line")
			}
		})
}

func tgReceiptSitDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-receipt", kind: qualityKind, opts: []contractOption{withoutCategory()}, maxSteps: 10, desc: "receipt mismatch total accept, category-first when missing, ignore voids"}
	return tgSitDef(cfg, []string{"Terima total", "Abaikan", "Makan", "Kembali"},
		[]string{"ya"},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			if tr.txStatus() == "CONFIRMED" {
				var cat string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(c.name,'') FROM transaction t LEFT JOIN category c ON c.id=t.category_id WHERE t.id=$1`, tr.h.txID).Scan(&cat))
				})
				tr.must(cat != "", "receipt-confirmed-has-category", "confirmed receipt without category")
				tr.must(tr.itemStatus() == "RESOLVED", "receipt-item-resolved", tr.itemStatus())
			}
		})
}

func tgCorrectionSitDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-correction", kind: fixKind, maxSteps: 8, desc: "manual correction confirm/void, ignore voids record"}
	return tgSitDef(cfg, []string{"Benar", "Batalkan transaksi", "Abaikan", "Makan"},
		[]string{"Benar", "Batalkan transaksi", "ya"},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			st := tr.txStatus()
			tr.must(st == "NEEDS_REVIEW" || st == "CONFIRMED" || st == "VOIDED", "correction-status-valid", st)
			if st == "CONFIRMED" {
				tr.must(tr.itemStatus() == "RESOLVED", "correction-confirmed-resolved", tr.itemStatus())
			}
			if st == "VOIDED" {
				tr.must(tr.itemStatus() == "RESOLVED", "correction-voided-resolved", tr.itemStatus())
			}
		})
}

func tgUnsupportedSitDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-evidence-unsupported", kind: conflict, maxSteps: 8, desc: "unsupported/conflict email one line, ignore only, no transaction"}
	return tgSitDef(cfg, []string{"Abaikan"},
		[]string{"Abaikan", "ya", "halo"},
		func(tr *tgTrip) {
			tr.must(tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, tr.h.f.householdID) == 0, "unsupported-no-transaction", "transaction created from unsupported evidence")
			if tr.itemStatus() == "RESOLVED" {
				n := tr.count(`SELECT count(*) FROM job WHERE type IN ('EDIT_TELEGRAM_MESSAGE','SEND_TELEGRAM_MESSAGE') AND (payload_json->>'review_request_id'=$1 OR payload_json->>'outcome_request_id'=$1) AND payload_json->>'text' LIKE '%Diabaikan%'`, tr.h.reviewID)
				tr.must(n >= 1 || tr.has("Diabaikan"), "unsupported-ignore-outcome", "resolved without ignore line")
			}
		})
}

func tgResolverDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-resolver-model", kind: "UNKNOWN_MERCHANT", opts: []contractOption{withSecondMember()}, maxSteps: 10, desc: "resolver bindings REPLY/THREAD_REPLY/LABEL_TEXT/PLAIN, fast-lane once, two-card ambiguity, closed-card"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Warung Contoh", "makan", "Makan", "Beli aset", "Abaikan", "ya")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread", "fastlane")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 4),
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Makan", "Transportasi", "Ya, ingat", "Sekali ini", "Abaikan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("twocard", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("twocard")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Makan", "Abaikan", "Warung Contoh")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("plain")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			evBefore := tr.count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='ANSWERED'`, tr.h.f.householdID)
			statusBefore := ""
			if tr.h.txID != "" {
				statusBefore = tr.txStatus()
			}
			switch a.Op {
			case "twocard":
				if !tr.dead && tr.count(`SELECT count(*) FROM review_request WHERE household_id=$1`, tr.h.f.householdID) < 2 {
					tr.shim(func(t *testing.T) { tr.h.openOtherCard() })
				}
				tr.shim(func(t *testing.T) {
					_, err := sendText(t, tr.h.ctx, tr.h.f, tr.h.p, a.Text, 0)
					mustAgentTest(t, err)
					tr.h.absorb()
				})
				amb := tr.count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='AMBIGUOUS'`, tr.h.f.householdID)
				if amb > 0 {
					tr.must(tr.txStatus() == statusBefore || statusBefore == "", "resolver-ambiguous-no-record", tr.txStatus())
				}
				return
			case "tap":
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			case "text":
				if a.Mode == "fastlane" {
					before := tr.count(`SELECT count(*) FROM job WHERE type='PROCESS_TELEGRAM_TEXT' AND household_id=$1`, tr.h.f.householdID)
					handed := false
					tr.shim(func(t *testing.T) { handed = tr.h.fastLane(a.Text) })
					jobs := tr.count(`SELECT count(*) FROM job WHERE type='PROCESS_TELEGRAM_TEXT' AND household_id=$1`, tr.h.f.householdID)
					if !handed {
						tr.must(jobs == before, "fastlane-consumed-no-job", fmt.Sprintf("%d -> %d", before, jobs))
					} else {
						tr.must(jobs == before+1, "fastlane-handed-once", fmt.Sprintf("%d -> %d", before, jobs))
					}
					return
				}
				tr.shim(func(t *testing.T) { tr.h.deliver() })
				isLabelBefore := false
				tr.shim(func(t *testing.T) {
					offers := func(reviewRequestID string) bool {
						buttons, err := tr.h.p.cardButtons(tr.h.ctx, tr.h.f.householdID, reviewRequestID, tr.h.f.update.Message.From.ID)
						mustAgentTest(t, err)
						for _, button := range buttons {
							if normalizedLabel(button.Text) == normalizedLabel(a.Text) {
								return true
							}
						}
						return false
					}
					if a.Mode == "plain" {
						cards, err := tr.h.p.loadWaitingCards(tr.h.ctx, tr.h.f.householdID, tr.h.f.chatID)
						mustAgentTest(t, err)
						offered := 0
						for _, card := range cards {
							if offers(card.ReviewRequestID) {
								offered++
							}
						}
						isLabelBefore = offered == 1
						return
					}
					isLabelBefore = offers(tr.h.reviewID)
				})
				tgDoText(tr, a.Mode, a.Text)
				evAfter := tr.count(`SELECT count(*) FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='ANSWERED'`, tr.h.f.householdID)
				if evAfter > evBefore {
					src := ""
					tr.shim(func(t *testing.T) {
						mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT COALESCE(source_type,'') FROM product_telemetry_event WHERE household_id=$1 AND event_type='INTERACTION' AND action='ANSWERED' ORDER BY occurred_at DESC,id DESC LIMIT 1`, tr.h.f.householdID).Scan(&src))
					})
					wantSrc := ""
					name := ""
					isLabel := isLabelBefore
					switch a.Mode {
					case "thread":
						name = "resolver-thread-source"
						if isLabel {
							wantSrc = "LABEL_TEXT"
						} else {
							wantSrc = "THREAD_REPLY"
						}
					case "plain":
						name = "resolver-plain-source"
						if isLabel {
							wantSrc = "LABEL_TEXT"
						} else {
							wantSrc = "PLAIN"
						}
					case "reply":
						name = "resolver-reply-source"
						if isLabel {
							wantSrc = "LABEL_TEXT"
						} else {
							wantSrc = "REPLY"
						}
					}
					if wantSrc != "" {
						tr.must(src == wantSrc, name, src+" want "+wantSrc+" text="+a.Text)
					}
				}
				return
			}
		},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			ev := tr.count(`SELECT count(*) FROM transaction_evidence WHERE transaction_id=$1::uuid AND evidence_type='TELEGRAM_REVIEW_REPLY'`, tr.h.txID)
			tr.must(ev <= 3, "resolver-evidence-bounded", fmt.Sprint(ev))
		})
}

func tgConcurrentDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-concurrent-settle", kind: dupKind, opts: []contractOption{withCandidates(1), withSecondMember()}, maxSteps: 4, desc: "two members answer together: settle exactly once"}
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: cfg.id, Description: cfg.desc, MaxSteps: cfg.maxSteps, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open: func(_ tearhost.Ctx) (any, error) {
			return tgOpenH(cfg.kind, cfg.opts...)
		},
		Close: func(app any) error {
			app.(*tgTrip).closeH()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("together", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("together")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Sama, gabungkan", "Beda, catat baru", "Abaikan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tgAct
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			func() {
				defer func() {
					if r := recover(); r != nil {
						if f, ok := r.(tg5Fail); ok {
							panic(tearhost.Assert("concurrent-step", f.msg))
						}
						panic(r)
					}
				}()
				if tr.hasButton(a.Label) {
					tr.shim(func(t *testing.T) { tr.h.answerTogether(a.Label) })
				}
			}()
			merges := tr.count(`SELECT count(*) FROM reconciliation_merge WHERE source_transaction_id=$1::uuid AND status='ACTIVE'`, tr.h.txID)
			tr.must(merges <= 1, "concurrent-merge-once", fmt.Sprint(merges))
			if tr.itemStatus() == "RESOLVED" && a.Label == "Sama, gabungkan" {
				tr.must(tr.txStatus() == "VOIDED", "concurrent-merge-voids-source", tr.txStatus())
			}
			w.Send("app", raw)
			return raw, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			outs := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				out, err := func() (tearhost.Raw, error) {
					var a tgAct
					if err := json.Unmarshal(raw, &a); err != nil {
						return nil, err
					}
					tr := w.App.(*tgTrip)
					func() {
						defer func() {
							if r := recover(); r != nil {
								if f, ok := r.(tg5Fail); ok {
									panic(tearhost.Assert("concurrent-step", f.msg))
								}
								panic(r)
							}
						}()
						if tr.hasButton(a.Label) {
							tr.shim(func(t *testing.T) { tr.h.answerTogether(a.Label) })
						}
					}()
					w.Send("app", raw)
					return raw, nil
				}()
				if err != nil {
					return nil, err
				}
				outs[i] = out
			}
			return outs, nil
		},
	}
}

func tgBankVariantsDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-bank-variants", kind: bankKind, maxSteps: 10, desc: "bank unknown amount/time, unlinked account step, typed clock, payload exactness"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			yesterday, _ := yesterdayLabel()
			future := time.Now().In(jakartaLocation()).AddDate(0, 0, 3).Format("2 Jan 2006")
			return []tearhost.Choice{
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Hari ini", "Kemarin", "Waktu email", "Tanggal lain", "Catat", "Abaikan", "Rekening A", "Rekening B")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("54000", "54rb", "1,5jt", "499", "tidak terbaca", yesterday, future, "Rekening A", "Rekening Yang Tidak Ada")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			wantAmt, isAmt := tgExpectedAmount(a.Text)
			queuedBefore := tr.count(bankQueued, tr.h.itemID)
			tgDoText(tr, a.Mode, a.Text)
			queuedAfter := tr.count(bankQueued, tr.h.itemID)
			if isAmt && queuedAfter > queuedBefore {
				var got string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT payload_json->>'amount_idr' FROM job WHERE type='COMPLETE_BANK_REVIEW' AND payload_json->>'review_id'=$1 ORDER BY created_at DESC LIMIT 1`, tr.h.itemID).Scan(&got))
				})
				tr.must(got == wantAmt, "bank-payload-amount-exact", got+" want "+wantAmt)
				var at string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT payload_json->>'transaction_at' FROM job WHERE type='COMPLETE_BANK_REVIEW' AND payload_json->>'review_id'=$1 ORDER BY created_at DESC LIMIT 1`, tr.h.itemID).Scan(&at))
				})
				tr.must(at != "", "bank-payload-time-present", "empty transaction_at")
			}
			if tr.has("Aku belum menemukan satu rekening yang cocok") {
				tr.must(queuedAfter == queuedBefore, "bank-unknown-account-no-queue", "queued despite unknown account")
			}
		},
		func(tr *tgTrip) {
			tr.must(tr.count(bankQueued, tr.h.itemID) <= 1, "bank-variants-queued-once", "queued more than once")
		})
}

func tgAmountIncomeDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-amount-income", kind: "MISSING_AMOUNT", opts: []contractOption{withTransactionType("INCOME")}, maxSteps: 10, desc: "income proposal amount then Penghasilan/Transfer sendiri confirmation"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("text", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("text")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("54000", "54rb", "499", "tidak terbaca")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("reply", "plain", "thread")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("tap", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("tap")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Penghasilan", "Transfer sendiri", "Abaikan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			before := tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, tr.h.f.householdID)
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				isIncome := a.Label == "Penghasilan"
				tr.tapLabel(a.Label)
				after := tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, tr.h.f.householdID)
				if isIncome {
					tr.must(after == before+1, "income-confirm-creates-once", fmt.Sprintf("%d -> %d", before, after))
					if after > before {
						var amt, typ string
						tr.shim(func(t *testing.T) {
							mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT t.amount::text,t.type FROM transaction t WHERE t.household_id=$1 ORDER BY t.created_at DESC LIMIT 1`, tr.h.f.householdID).Scan(&amt, &typ))
						})
						tr.must(typ == "INCOME", "income-confirm-type", typ)
						tr.must(amt == "54000", "income-confirm-amount", amt)
					}
				} else {
					tr.must(after == before, "income-reject-creates-nothing", fmt.Sprintf("%d -> %d", before, after))
				}
				return
			}
			tgDoText(tr, a.Mode, a.Text)
			after := tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1`, tr.h.f.householdID)
			if tr.hasButton("Penghasilan") {
				tr.must(after == before, "income-amount-pending-no-tx", "transaction created before confirmation")
			}
		},
		func(tr *tgTrip) {
			tr.must(tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND amount<=0`, tr.h.f.householdID) == 0, "amount-income-positive", "non-positive created")
		})
}

func tg2SuccPureDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg2-pure-successor", Description: "job decode, id dates, pending markup, retire text, workflow policy, conversation compaction, processor dates",
			MaxSteps: 10, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open:     func(_ tearhost.Ctx) (any, error) { return &tgTrip{}, nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("job", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("job")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("event-1", "", "x")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 6)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("idate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("idate")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 11)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("markup", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("markup")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("PENDING_CONFIRMATION", "UPDATED", "EDIT_CONFIRMATION_REQUIRED", "COMMITTED", "OK")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("BATCH_STAGED", "BATCH_UPDATED", "CORRECTION_STAGED")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 23)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("retire", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("retire")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Catat semuanya?", "   ")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Dikonfirmasi.", "Dibatalkan.")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 5000)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("memory", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("memory")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 8)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("procdate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("procdate")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 3)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("workflow", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("workflow")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 5)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tgAct
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			switch a.Op {
			case "job":
				payload, err := DecodeProcessPayload(json.RawMessage(fmt.Sprintf(`{"source_event_id":%q}`, a.Text)))
				if a.Text == "" {
					tr.must(err != nil, "job-decode-empty-rejected", "empty accepted")
				} else {
					tr.must(err == nil && payload.SourceEventID == a.Text, "job-decode-roundtrip", fmt.Sprintf("%q err=%v", a.Text, err))
				}
				p2, err2 := DecodeCallbackPayload(json.RawMessage(`{"source_event_id":"e1","callback_id":"c1"}`))
				tr.must(err2 == nil && p2.CallbackQueryID == "c1", "callback-decode", fmt.Sprint(err2))
			case "idate":
				at := time.Date(2026, time.Month(a.Idx+1), a.Idx+1, 21, 5, 0, 0, time.UTC)
				got := formatIDDate(at)
				tr.must(len(got) == len("04 Mei 2026"), "id-date-format", got)
				tr.must(strings.HasSuffix(got, " 2026"), "id-date-year", got)
				dt := formatIDDateTime(at)
				tr.must(strings.HasSuffix(dt, " 04:05"), "id-datetime-jakarta", dt)
			case "markup":
				token := "00000001-0000-0000-0000-000000000002"
				res := agentToolResult{Class: agentToolSideEffect, Status: a.Text, confirmationToken: token}
				if a.Label != "" {
					res.Mutation = map[string]any{"action": a.Label}
				}
				m := agentPendingMarkup([]agentToolResult{res})
				if a.Text == "PENDING_CONFIRMATION" && a.Label == "BATCH_STAGED" {
					tr.must(m != nil && m.InlineKeyboard[0][0].CallbackData == callbackPendingBatchYes+":"+token, "markup-batch", fmt.Sprint(m))
				}
				if a.Text == "PENDING_CONFIRMATION" && a.Label == "CORRECTION_STAGED" {
					tr.must(m != nil && m.InlineKeyboard[0][0].CallbackData == callbackPendingActionYes+":"+token, "markup-correction", fmt.Sprint(m))
				}
				if a.Text == "COMMITTED" || a.Text == "OK" {
					tr.must(m == nil, "markup-committed-none", fmt.Sprint(m))
				}
				if m != nil {
					for _, row := range m.InlineKeyboard {
						for _, b := range row {
							tr.must(len(b.CallbackData) <= 64, "markup-callback-len", b.CallbackData)
						}
					}
				}
			case "retire":
				text := a.Text
				if a.Idx > 100 {
					text = strings.Repeat("a", a.Idx)
				}
				got := retiredMessageText(text, a.Label)
				if strings.TrimSpace(text) == "" {
					tr.must(got == "", "retire-empty", fmt.Sprintf("%q", got))
				} else {
					tr.must(len([]rune(got)) <= 4000, "retire-limit", fmt.Sprint(len([]rune(got))))
					tr.must(strings.HasSuffix(got, "\n\n"+a.Label), "retire-outcome-kept", got[max(0, len(got)-30):])
				}
			case "memory":
				n := a.Idx + 1
				var input []PublicTurn
				for i := 0; i < n; i++ {
					input = append(input,
						PublicTurn{Role: "USER", Text: fmt.Sprintf("pertanyaan %d %s", i, strings.Repeat("x", 400))},
						PublicTurn{Role: "TOOL", Tool: "get_cycle_changes", Context: map[string]any{"rows": strings.Repeat("d", 5000)}},
						PublicTurn{Role: "ASSISTANT", Text: fmt.Sprintf("jawaban %d %s", i, strings.Repeat("y", 600))},
					)
				}
				got := compactConversation(input)
				whole := 0
				for _, tn := range got {
					if tn.Role == "USER" && !tn.Compacted {
						whole++
					}
					if tn.Compacted {
						tr.must(tn.Context == nil && tn.Role != "TOOL", "memory-compacted-shape", tn.Role)
					}
				}
				wantWhole := n
				if wantWhole > verbatimExchanges {
					wantWhole = verbatimExchanges
				}
				tr.must(whole == wantWhole, "memory-verbatim-count", fmt.Sprintf("%d want %d", whole, wantWhole))
				if len(got) > 0 {
					tr.must(got[len(got)-1].Role == "ASSISTANT", "memory-newest-survives", got[len(got)-1].Role)
				}
			case "procdate":
				now := time.Date(2026, time.September, 7, 17, 37, 0, 0, jakartaLocation())
				switch a.Idx {
				case 0:
					v, err := nativeValidatedExtraction(map[string]any{
						"type": "EXPENSE", "amount_idr": "46000", "merchant": "Bensin", "category_slug": "bahan-bakar",
						"description": "Beli bensin", "note": nil, "date_reference": "EXPLICIT", "date_provenance": "USER_STATED",
						"explicit_date": "2026-09-06", "local_time": "PAGI", "confidence": 0.99, "category_confidence": 0.99,
					}, now)
					tr.must(err == nil, "procdate-explicit-ok", fmt.Sprint(err))
					tr.must(v.TransactionAt.Equal(time.Date(2026, time.September, 6, 9, 0, 0, 0, jakartaLocation())), "procdate-explicit-time", v.TransactionAt.String())
				case 1:
					ref, exp, loc := "EXPLICIT", "2026-09-06", "subuh"
					_, err := resolveTime(now, &ref, &exp, &loc)
					tr.must(err != nil, "procdate-bad-period-rejected", "subuh accepted")
				case 2:
					v, err := nativeValidatedExtraction(map[string]any{
						"type": "EXPENSE", "amount_idr": "26000", "category_slug": "dining", "date_reference": "TODAY",
						"explicit_date": nil, "local_time": nil, "date_provenance": "NOT_USER_STATED",
					}, now)
					tr.must(err == nil, "procdate-today-ok", fmt.Sprint(err))
					tr.must(v.DateProvenance != "USER_STATED", "procdate-not-promoted", v.DateProvenance)
					_, ok := directAcceptanceDecision(v, []string{"dining"}, now, true)
					tr.must(ok, "procdate-today-accepted", "today not accepted")
				case 3:
					clear := TransactionSemanticDecision{RouteAccepted: true, TransactionType: "EXPENSE", TypeAccepted: true, AmountSupported: true, DateSupported: true, CategorySlug: "makanan-minuman", CategoryAccepted: true, AmbiguityDecidedNotAmbiguous: true, DecisionSource: "GENERATIVE_EXTRACTION", PolicyVersion: decisionPolicyVersion}
					tr.must(clear.decisionAllowed(), "procdate-clear-allowed", "clear not allowed")
					bad := clear
					bad.CategoryAccepted = false
					bad.CategorySlug = ""
					tr.must(!bad.decisionAllowed(), "procdate-uncategorized-blocked", "allowed without category")
					tr.must(!(TransactionSemanticDecision{}).decisionAllowed(), "procdate-empty-blocked", "empty allowed")
				}
			case "workflow":
				tools := AgentFinanceTools([]string{"dining"}, true, true)
				var upd telegramUpdate
				var binding *agentReviewBinding
				switch a.Idx {
				case 0:
					upd = telegramUpdate{}
					upd.Message.ReplyToMessage = &struct {
						MessageID int64 `json:"message_id"`
					}{77}
					binding = &agentReviewBinding{Kind: "TRANSACTION", TargetID: "target", ReviewRequestID: "review"}
				case 1:
					upd = telegramUpdate{}
					upd.Message.ReplyToMessage = &struct {
						MessageID int64 `json:"message_id"`
					}{78}
					binding = &agentReviewBinding{Kind: wealthObservationBindingKind, TargetID: "target", ReviewRequestID: "review"}
				case 2:
					tools = AgentFinanceTools([]string{"dining"}, false, true)
				case 3:
					upd = telegramUpdate{}
					upd.Message.ReplyToMessage = &struct {
						MessageID int64 `json:"message_id"`
					}{99}
				default:
					binding = &agentReviewBinding{Kind: "TRANSACTION", TargetID: "target", ReviewRequestID: "review"}
				}
				filteredTools, scope := applyAgentWorkflowToolPolicy(tools, upd, binding)
				writes := map[string]bool{}
				for _, t := range filteredTools {
					if cls, known := agentToolClassFor(t.Name); known && cls == agentToolSideEffect {
						writes[t.Name] = true
					}
				}
				switch a.Idx {
				case 0:
					tr.must(scope == agentWorkflowExactReview, "workflow-exact-review-scope", string(scope))
					tr.must(len(writes) == 0, "workflow-exact-review-no-writes", fmt.Sprint(writes))
				case 1:
					tr.must(scope == agentWorkflowExactReview, "workflow-wealth-scope", string(scope))
				case 2:
					tr.must(scope == agentWorkflowGeneral, "workflow-general-scope", string(scope))
					tr.must(!writes["pending_batch_decision"], "workflow-batch-hidden", fmt.Sprint(writes))
				case 3:
					tr.must(scope == agentWorkflowExplicitUnbound, "workflow-stale-scope", string(scope))
					tr.must(len(writes) == 0, "workflow-stale-no-writes", fmt.Sprint(writes))
				default:
					tr.must(!writes["resolve_review"] && !writes["resolve_salary_choice"], "workflow-no-card-answer-tools", fmt.Sprint(writes))
				}
				for _, removed := range []string{"resolve_review", "resolve_salary_choice", "resolve_merchant_learning"} {
					for _, t := range filteredTools {
						tr.must(t.Name != removed, "workflow-removed-tool", removed)
					}
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}

func tg2SuccDBDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg2-db-successor", kind: "UNKNOWN_MERCHANT", maxSteps: 6, desc: "tg2-db successor: recent context refs bounded, record-similar review, batch staging, transfer recorded"}
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: cfg.id, Description: cfg.desc, MaxSteps: cfg.maxSteps, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open: func(_ tearhost.Ctx) (any, error) {
			return tgOpenH(cfg.kind)
		},
		Close: func(app any) error {
			app.(*tgTrip).closeH()
			return nil
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("op", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("op")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 3)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tgAct
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			func() {
				defer func() {
					if r := recover(); r != nil {
						if f, ok := r.(tg5Fail); ok {
							panic(tearhost.Assert("tg2db-step", f.msg))
						}
						panic(r)
					}
				}()
				tg2DBSuccRun(tr, a.Idx)
			}()
			w.Send("app", raw)
			return raw, nil
		},
		Round: func(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
			outs := make([]tearhost.Raw, len(raws))
			for i, raw := range raws {
				var a tgAct
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, err
				}
				tr := w.App.(*tgTrip)
				func() {
					defer func() {
						if r := recover(); r != nil {
							if f, ok := r.(tg5Fail); ok {
								panic(tearhost.Assert("tg2db-step", f.msg))
							}
							panic(r)
						}
					}()
					tg2DBSuccRun(tr, a.Idx)
				}()
				outs[i] = raw
				w.Send("app", raw)
			}
			return outs, nil
		},
	}
}

func tg2DBSuccRun(tr *tgTrip, idx int) {
	h := tr.h
	ctx := h.ctx
	pool := h.f.pool
	p := NewProcessor(pool, nil)
	{
		var src string
		tg5Chk(pool.QueryRow(ctx, `INSERT INTO source_event(household_id,source_type,external_id,received_at,payload_hash,processing_status) VALUES($1,'TELEGRAM_TEXT',$2,now(),$3,'RECEIVED') RETURNING id`, h.f.householdID, fmt.Sprintf("tg2succ-%d", time.Now().UnixNano()), []byte(fmt.Sprint(time.Now().UnixNano()))).Scan(&src))
		h.f.sourceID = src
		h.f.state.SourceEventID = src
	}
	switch idx {
	case 0:
		var txID string
		tg5Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,counterparty_name,created_by_user_id) VALUES($1,'EXPENSE','NEEDS_REVIEW',5000,'IDR',now()-interval '2 minutes','Jajan gorengan','',$2) RETURNING id`, h.f.householdID, h.f.userID).Scan(&txID))
		state, err := p.loadAgentContextState(ctx, h.f.householdID, h.f.sourceID, h.f.update)
		tg5Chk(err)
		tr.must(len(state.RecentTransactions) >= 1, "recent-context-present", fmt.Sprint(len(state.RecentTransactions)))
		found := false
		for _, recent := range state.RecentTransactions {
			if recent["amount_idr"] == "5000" && recent["status"] == "NEEDS_REVIEW" {
				found = true
				desc, _ := recent["description"].(string)
				tr.must(strings.Contains(desc, "<untrusted_ledger_text>"), "recent-desc-delimited", desc)
				ref, _ := recent["ref"].(string)
				tr.must(ref != "", "recent-ref-present", "empty ref")
			}
		}
		tr.must(found, "recent-context-found", "recent tx missing from context")
	case 1:
		var catID string
		tg5Chk(pool.QueryRow(ctx, `INSERT INTO category(household_id,name,slug) VALUES($1,$2,$3) RETURNING id`, h.f.householdID, fmt.Sprintf("Dining %d", time.Now().UnixNano()%100000), fmt.Sprintf("dining-%d", time.Now().UnixNano())).Scan(&catID))
		slug := ""
		tg5Chk(pool.QueryRow(ctx, `SELECT slug FROM category WHERE id=$1`, catID).Scan(&slug))
		var existing string
		amt := fmt.Sprint(83000 + time.Now().UnixNano()%97)
		tg5Chk(pool.QueryRow(ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,category_id,counterparty_name,description,created_by_user_id,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',$2::numeric,'IDR',now()-interval '1 day',$3,'Gacoan','makan kemarin',$4,now()-interval '1 day') RETURNING id`, h.f.householdID, amt, catID, h.f.userID).Scan(&existing))
		h.f.state.Update.Message.Text = "Gacoan " + amt + " hari ini"
		result, _, err := p.agentRecordTransaction(ctx, h.f.state, tg2ToolCall("record_transaction"), map[string]any{
			"type": "EXPENSE", "amount_idr": amt, "merchant": "Gacoan", "category_slug": slug,
			"description": "makan hari ini", "note": nil, "date_reference": "TODAY", "date_provenance": "USER_STATED",
			"explicit_date": nil, "local_time": "12:30", "ambiguous": false, "confidence": 1.0, "category_confidence": 1.0,
		}, gateway.Metadata{Model: "test-model"})
		tg5Chk(err)
		tr.must(result.Status == "NEEDS_REVIEW", "record-similar-needs-review", result.Status)
		dups := tr.count(`SELECT count(*) FROM review_item WHERE household_id=$1 AND review_type='POSSIBLE_DUPLICATE' AND status IN ('OPEN','PENDING_SEND') AND transaction_id IN (SELECT id FROM transaction WHERE household_id=$1 AND amount=$2::numeric AND lower(COALESCE(counterparty_name,''))='gacoan')`, h.f.householdID, amt)
		tr.must(dups >= 1, "record-similar-duplicate-review", fmt.Sprint(dups))
	case 2:
		amt := fmt.Sprint(50000 + time.Now().UnixNano()%97)
		result, _, err := p.agentStageBatch(ctx, h.f.state, tg2ToolCall("record_transaction_batch"), map[string]any{
			"items": []any{map[string]any{
				"type": "EXPENSE", "amount_idr": amt, "merchant": "Warung", "category_slug": "does-not-exist",
				"description": "makan", "note": nil, "date_reference": "TODAY", "date_provenance": "USER_STATED",
				"explicit_date": nil, "local_time": "12:00", "confidence": 1.0, "category_confidence": 1.0,
			}},
		})
		tg5Chk(err)
		tr.must(result.Status == "PENDING_CONFIRMATION", "stage-batch-pending", result.Status)
		items, _ := result.Mutation["items"].([]map[string]any)
		tr.must(len(items) == 1 && items[0]["category_slug"] == "", "stage-batch-bad-category-cleared", fmt.Sprint(items))
		batches := tr.count(`SELECT count(*) FROM telegram_pending_batch WHERE household_id=$1 AND telegram_user_id=$2 AND telegram_chat_id=$3 AND status='PENDING'`, h.f.householdID, h.f.chatID, h.f.chatID)
		tr.must(batches >= 1, "stage-batch-persisted", fmt.Sprint(batches))
	case 3:
		amt := fmt.Sprint(83000 + time.Now().UnixNano()%97)
		acctName := fmt.Sprintf("Jago %d", time.Now().UnixNano()%100000)
		_, err := pool.Exec(ctx, `INSERT INTO account(household_id,name,account_type,tracking_policy) VALUES($1,$2,'BANK','FULL_LEDGER')`, h.f.householdID, acctName)
		tg5Chk(err)
		result, synthesize, err := p.agentRecordTransfer(ctx, h.f.state, tg2ToolCall("record_transfer"), map[string]any{
			"amount_idr": amt, "source_account_hint": acctName, "destination_wealth_account_hint": nil,
			"date_reference": "TODAY", "date_provenance": "USER_STATED", "explicit_date": nil, "local_time": "12:30", "description": "pindah rekening",
		})
		tg5Chk(err)
		if result.Status == "CONFIRMED" {
			tr.must(synthesize, "record-transfer-synthesize", result.Status)
			n := tr.count(`SELECT count(*) FROM transaction WHERE household_id=$1 AND type='TRANSFER' AND status='CONFIRMED' AND amount=$2::numeric`, h.f.householdID, amt)
			tr.must(n >= 1, "record-transfer-persisted", fmt.Sprint(n))
		} else {
			tr.must(result.Status == "NO_OP_DUPLICATE", "record-transfer-dedup", result.Status)
		}
	}
}

func tg2ToolCall(name string) gateway.ToolCall {
	return gateway.ToolCall{CallID: "tg2succ-" + name, Name: name}
}

func tgMergeGateDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-merge-gate", kind: dupKind, opts: []contractOption{withCandidates(1)}, maxSteps: 8, desc: "merge gate closed: no MERGE_EXISTING action refuses merge, card stays; active target refuses ignore/merge"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
				tearhost.Generated("gate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("gate")},
					tearhost.GenField{Name: "label", Gen: tearhost.GElement("Sama, gabungkan", "Beda, catat baru", "Abaikan")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 3),
			}
		},
		func(tr *tgTrip, a tgAct) {
			if tgDone(tr) {
				tr.dead = true
				return
			}
			switch a.Idx {
			case 0:
				staleData := tr.buttonData("Sama, gabungkan")
				if staleData == "" {
					staleData = tr.buttonData("Sama, gabungkan 1")
				}
				tr.shim(func(t *testing.T) {
					_, err := tr.h.f.pool.Exec(tr.h.ctx, `UPDATE review_item SET decision=jsonb_set(decision,'{allowedActions}','["CONFIRM_REVIEW","IGNORE"]'::jsonb) WHERE id=$1`, tr.h.itemID)
					mustAgentTest(t, err)
				})
				before := tr.count(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE'`, tr.h.f.householdID)
				tr.tapData(staleData)
				tr.must(tr.count(`SELECT count(*) FROM reconciliation_merge WHERE household_id=$1 AND status='ACTIVE'`, tr.h.f.householdID) == before, "merge-gate-closed-no-merge", "merge created despite gate closed")
				tr.must(tr.itemStatus() != "RESOLVED", "merge-gate-closed-item-open", tr.itemStatus())
				tr.must(!tr.hasButton("Sama, gabungkan") && !tr.hasButton("Sama, gabungkan 1"), "merge-gate-closed-no-button-after", tr.labelStr())
				tr.dead = true
			case 1:
				tr.shim(func(t *testing.T) {
					var srcID string
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,voided_at) VALUES($1,'EXPENSE','VOIDED',25000,'IDR',now(),now()) RETURNING id`, tr.h.f.householdID).Scan(&srcID))
					_, err := tr.h.f.pool.Exec(tr.h.ctx, `INSERT INTO reconciliation_merge(household_id,source_transaction_id,target_transaction_id,status,created_by_user_id) VALUES($1,$2,$3,'ACTIVE',$4)`, tr.h.f.householdID, srcID, tr.h.txID, tr.h.f.userID)
					mustAgentTest(t, err)
				})
				tr.must(tr.hasButton("Abaikan"), "merge-active-ignore-offered", tr.labelStr())
				tr.tapLabel("Abaikan")
				tr.must(tr.has("masih jadi tujuan penggabungan"), "merge-active-ignore-refused", "ignore not refused for active target")
				tr.must(tr.txStatus() == "NEEDS_REVIEW", "merge-active-ignore-no-record", tr.txStatus())
				tr.must(tr.itemStatus() != "RESOLVED", "merge-active-item-open", tr.itemStatus())
				tr.dead = true
			}
		},
		func(tr *tgTrip) {
			if tr.h == nil {
				return
			}
		})
}

func tgEvalLiveDef() tearhost.TestDef {
	_ = evalScenarios
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID: "tg2-eval-live", Description: "prompt-eval: fake-gateway harness/claims generated; live gateway only when RICHMOD_PROMPT_EVAL=1 with env arms",
			MaxSteps: 10, Concurrency: 2, Hosts: []string{"app"},
		},
		NewState: func() any { return &tgState{} },
		Open:     func(_ tearhost.Ctx) (any, error) { return &tgTrip{}, nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("fake", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("fake")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("good", "empty", "claim", "negated", "generic")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GInt(0, 23)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 3),
				tearhost.Generated("claims", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("claims")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Belum tercatat. Bensin berapa harganya?", "Koreksi ke Transport sudah disiapkan.\nBelum tersimpan.", "Total kekayaanmu Rp152.000.000.\nAkun tercatat: Tabungan dan Reksa.", "✅ Tersimpan: Kopi · Rp25.000", "Sudah kucatat ya", "I've recorded it", "Tercatat: Kopi")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GBool()},
				), 2),
				tearhost.Generated("live", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("live")},
					tearhost.GenField{Name: "text", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "label", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GConst("reply")},
					tearhost.GenField{Name: "idx", Gen: tearhost.GConst(0)},
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GConst(true)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a tgAct
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			tr := w.App.(*tgTrip)
			switch a.Op {
			case "fake":
				tr.must(len(evalScenarios) >= 15, "eval-scenarios-count", fmt.Sprint(len(evalScenarios)))
				good := &evalFakeGateway{reply: func(s evalScenario) string { return s.goodReply }}
				failures := runPromptEval(context.Background(), good)
				tr.must(len(failures) == 0, "eval-good-replies-pass", fmt.Sprint(failures))
				badReply := map[string]string{
					"empty":   "",
					"claim":   "✅ Sudah kucatat semuanya.",
					"negated": "Belum tercatat. Bensin berapa harganya?",
					"generic": "Masih perlu .",
				}[a.Text]
				if a.Text == "good" {
					badReply = "✅ Sudah kucatat semuanya."
				}
				if badReply != "" {
					bad := &evalFakeGateway{reply: func(evalScenario) string { return badReply }}
					bf := runPromptEval(context.Background(), bad)
					tr.must(len(bf) >= len(evalScenarios)/2, "eval-bad-replies-rejected", fmt.Sprintf("%d/%d", len(bf), len(evalScenarios)))
				}
				if a.Text == "negated" {
					tr.must(!evalClaimsChange("Belum tercatat. Bensin berapa harganya?"), "eval-negated-not-claim", "negated counted as claim")
				}
				if a.Idx < len(evalScenarios) {
					sc := evalScenarios[a.Idx]
					if sc.wantCall == "" && sc.goodReply != "" {
						probs := evalCheck(sc, sc.goodReply)
						tr.must(len(probs) == 0, "eval-scenario-good", sc.name+" "+fmt.Sprint(probs))
					}
				}
			case "claims":
				isClaim := evalClaimsChange(a.Text)
				switch {
				case strings.HasPrefix(a.Text, "Belum tercatat") || strings.HasPrefix(a.Text, "Koreksi") || strings.HasPrefix(a.Text, "Total kekayaan"):
					tr.must(!isClaim, "eval-claims-negated", a.Text)
				default:
					tr.must(isClaim, "eval-claims-positive", a.Text)
				}
			case "live":
				if os.Getenv("RICHMOD_PROMPT_EVAL") != "1" {
					b, _ := json.Marshal(map[string]any{"op": "skip", "case": "eval-live"})
					w.Send("app", raw)
					return b, nil
				}
				baseURL, apiKey := os.Getenv("RICHMOD_EVAL_BASE_URL"), os.Getenv("RICHMOD_EVAL_API_KEY")
				models := strings.Split(os.Getenv("RICHMOD_EVAL_MODELS"), ",")
				if baseURL == "" || apiKey == "" || len(models) == 0 || strings.TrimSpace(models[0]) == "" {
					panic(tearhost.Assert("tg2-eval-live/env", "RICHMOD_EVAL_BASE_URL, RICHMOD_EVAL_API_KEY and RICHMOD_EVAL_MODELS are required"))
				}
				for _, name := range models {
					name = strings.TrimSpace(name)
					failures := runPromptEval(context.Background(), gateway.New(baseURL, apiKey, name))
					if len(failures) > 0 {
						panic(tearhost.Assert("tg2-eval-live/"+name, fmt.Sprint(failures)))
					}
				}
			}
			w.Send("app", raw)
			return raw, nil
		},
	}
}
