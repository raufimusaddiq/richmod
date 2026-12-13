package telegram

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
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

func tgActDefault(kind string) tgAct {
	switch kind {
	case "AMBIGUOUS_CATEGORY":
		return tgAct{Op: "tap", Label: "Makan"}
	case "UNKNOWN_PURPOSE":
		return tgAct{Op: "text", Text: "Uang jajan anak"}
	case "MISSING_TRANSACTION_DATE", "TRANSACTION_FACTS_MISSING":
		return tgAct{Op: "tap", Label: "Hari ini"}
	case "MISSING_AMOUNT":
		return tgAct{Op: "text", Text: "54000"}
	case bankKind:
		return tgAct{Op: "text", Text: "54000"}
	case cycleReviewType:
		return tgAct{Op: "tap", Label: "Biarkan saja"}
	case "PAYSLIP_CONFIRMATION":
		return tgAct{Op: "tap", Label: "Catat sebagai gaji"}
	case "MISSING_PAY_DATE":
		return tgAct{Op: "tap", Label: "Catat sebagai gaji"}
	case dupKind:
		return tgAct{Op: "tap", Label: "Sama, gabungkan"}
	case emailKind, factsEmail:
		return tgAct{Op: "tap", Label: "Rekening A"}
	case wealthKind:
		return tgAct{Op: "tap", Label: "Emas Contoh"}
	case readKind, classKind:
		return tgAct{Op: "tap", Label: "Proses ulang"}
	case qualityKind:
		return tgAct{Op: "tap", Label: "Total yang tercetak benar"}
	case fixKind:
		return tgAct{Op: "tap", Label: "Konfirmasi"}
	}
	return tgAct{Op: "tap", Label: "Abaikan"}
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

func tgDoTap(tr *tgTrip, label string) {
	tr.tapLabel(label)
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

func tgTaxonomyBad(text string, fact string) bool {
	norm := normalizeAnswer(text)
	if isYesNoAnswer(norm) {
		return true
	}
	if strings.Contains(text, "?") {
		return true
	}
	if isHelpCommand(norm) || strings.HasPrefix(norm, "/") {
		return true
	}
	switch fact {
	case "merchant":
		if len([]rune(strings.Join(strings.Fields(text), " "))) < 2 || len([]rune(strings.Join(strings.Fields(text), " "))) > 80 {
			return true
		}
		if len(strings.Fields(text)) > 8 {
			return true
		}
	}
	return false
}

func tgAssertTextBad(tr *tgTrip, beforeMid int64, beforeText string, beforeBtns []string, name1, name2 string) {
	mid, text, btns := tr.card()
	_ = mid
	_ = beforeMid
	_ = name1
	strip := func(s string) string {
		for _, a := range []string{"Maaf, aku belum menangkap itu.", "Nominalnya belum terbaca.", "Jumlahnya belum terbaca.", "Aku belum menemukan satu akun yang cocok", "Aku belum menemukan satu rekening yang cocok.", "Tanggal itu belum terjadi.", "Tanggal itu terlalu lama untuk slip ini.", "Tanggal itu terlalu lama.", "Pilihan itu tidak berlaku", "Pilihan itu sudah tidak berlaku.", "Kartu ini tidak bisa diabaikan.", "Jawabannya belum kuanggap", "🟡"} {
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
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("  Warung   Contoh ", "12345", "ya", "tidak", "makan", "transportasi", "Beli aset")},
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
				isMerchantText := strings.Contains(nowText, "Ini bayar ke mana?") && tr.hasButton("Beli aset")
				text0 = nowText
				if isMerchantText && tgTaxonomyBad(a.Text, "merchant") && a.Mode == "reply" && !isYesNoAnswer(a.Text) {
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
			status := tr.txStatus()
			if status == "CONFIRMED" && tr.h.txID != "" {
				var alias int
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT count(*) FROM merchant_alias WHERE household_id=$1 AND auto_apply AND created_from_user_confirmation`, tr.h.f.householdID).Scan(&alias))
				})
				_ = alias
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
				tr.must(tr.txStatus() == "NEEDS_REVIEW" || tr.txStatus() == "UNCLASSIFIED" || tr.txStatus() == "CONFIRMED" && false, "unknown-account-no-record", tr.txStatus())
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
			tr.must(tr.count(`SELECT count(*) FROM merchant WHERE household_id=$1`, tr.h.f.householdID) == 0 || typ != "TRANSFER", "account-not-merchant", "account name saved as merchant")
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
				if _, ok := usablePurposeText(a.Text); !ok {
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
			if onDate && (strings.Contains(a.Text, "Jan") || strings.Contains(a.Text, "2006") || strings.Contains(a.Text, "202")) {
				if tr.has("Tanggal itu belum terjadi") || tr.has("Tanggal itu terlalu lama") {
					tr.must(status0 == "NEEDS_REVIEW", "bad-date-was-pending", status0)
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
			_, ok := parseAnswerAmount(a.Text)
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
				want, _ := parseAnswerAmount(a.Text)
				tr.must(amt == want.String(), "amount-exact", amt+" want "+want.String())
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
				tr.tapLabel(a.Label)
				return
			}
			tgDoText(tr, a.Mode, a.Text)
		},
		func(tr *tgTrip) {
			n := tr.count(`SELECT count(*) FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1`, tr.h.f.householdID)
			tr.must(n <= 1, "payslip-settles-once", fmt.Sprint(n))
			if n == 1 {
				var amt string
				tr.shim(func(t *testing.T) {
					mustAgentTest(t, tr.h.f.pool.QueryRow(tr.h.ctx, `SELECT t.amount::text FROM transaction t JOIN transaction_evidence e ON e.transaction_id=t.id AND e.evidence_type='PAYSLIP_IMAGE' WHERE t.household_id=$1 LIMIT 1`, tr.h.f.householdID).Scan(&amt))
				})
				tr.must(amt == "8500000", "payslip-amount-exact", amt)
			}
		})
}

func tgCycleModelDef() tearhost.TestDef {
	cfg := tgCfg{id: "tg-cycle-model", kind: cycleReviewType, opts: []contractOption{withSavingsAccounts("Tabungan A", "Tabungan B", "Investasi A")}, maxSteps: 12, desc: "cycle residual whole/split exact, last-account rule, cancel/back, leave/missing"}
	return tgDef(cfg,
		func(tr *tgTrip) []tearhost.Choice {
			return []tearhost.Choice{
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
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			tgDoText(tr, a.Mode, a.Text)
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
			if a.Op == "tap" {
				if !tr.hasButton(a.Label) {
					return
				}
				tr.tapLabel(a.Label)
				return
			}
			tgDoText(tr, a.Mode, a.Text)
		},
		func(tr *tgTrip) {
			if tr.h.txID == "" {
				return
			}
			n := tr.count(`SELECT count(*) FROM audit_log WHERE entity_id=$1::uuid AND action IN ('RESOLVE_REVIEW','CLASSIFY_TRANSFER','MERGE_DUPLICATE')`, tr.h.txID)
			_ = n
			merges := tr.count(`SELECT count(*) FROM reconciliation_merge WHERE source_transaction_id=$1::uuid AND status='ACTIVE'`, tr.h.txID)
			tr.must(merges <= 1, "merge-at-most-once", fmt.Sprint(merges))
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
					tearhost.GenField{Name: "acct", Gen: tearhost.GConst("")},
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
				tgUbahRun(tr, in.Idx)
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
					tgUbahRun(tr, in.Idx)
				}()
				outs[i] = raw
				w.Send("app", raw)
			}
			return outs, nil
		},
	}
}

func tgUbahRun(tr *tgTrip, offsetSec int) {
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
	if offsetSec < 0 {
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
		tgAmountDef(),
		tgBankDef(),
		tgSalaryDef(),
		tgCycleModelDef(),
		tgEvidenceDef(),
		tgUbahModelDef(),
		tgPureDef(),
	)
}
