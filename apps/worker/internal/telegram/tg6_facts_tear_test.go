package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func tg6NewHarness(kind string, options ...contractOption) *contractHarness {
	var out *contractHarness
	tg6Shim(func(t *testing.T) {
		ctx := context.Background()
		f := tg6MakeAgent("contract")
		picker := &scriptedPicker{}
		h := &contractHarness{t: t, ctx: ctx, f: f, p: NewProcessor(f.pool, picker), picker: picker, kind: kind, txType: "EXPENSE",
			chatB: tg6Stamp() + contractStampOffset.Add(1), checked: map[string]bool{}, markups: map[int64][]string{}, texts: map[int64]string{}}
		for index, row := range [][3]string{{"Makan", "makan"}, {"Transportasi", "transportasi"}, {"Belanja", "belanja"}} {
			h.exec(`INSERT INTO category(household_id,name,slug,sort_order) VALUES($1,$2,$3,$4)`, f.householdID, row[0], row[1], index+1)
		}
		for _, option := range options {
			option(h)
		}
		h.openReview()
		out = h
	})
	return out
}

func tg6ContractRow(row contractRow) {
	h := tg6NewHarness(row.kind, row.options...)
	tg6Shim(func(t *testing.T) {
		h.t = t
		row.run(h)
		h.deliver()
		h.wantNoBoundPrompt()
	})
}

func tg6FactsRowsGroup(group string) []contractRow {
	switch group {
	case "bank":
		return tg6BankRows()
	case "amount":
		return tg6AmountRows()
	case "facts":
		yesterday, _ := yesterdayLabel()
		return tg6FactsRows(yesterday)
	}
	return nil
}

func tg6BankRows() []contractRow {
	unlinked := withUnlinkedBank()
	return []contractRow{
		{"an unreadable email is asked for its amount, then its time, and queued once", bankKind, nil, func(h *contractHarness) {
			h.wantCard("Info rekening baru", "notifikasi@bank.example.test", "Berapa nominalnya?")
			h.wantButtons("Abaikan")
			h.reply("54rb")
			h.wantCard(bankAmountOK, "Transaksinya terjadi kapan?")
			h.tapLabel("Waktu email")
			h.wantCard("✅ Diterima: Rp54.000 ·", "Transaksinya sedang dicatat.")
			h.wantNoButtons()
			h.wantBankQueued(1, "54000")
			h.wantItemActive()
			h.wantModelCalls(0)
			h.wantAnswered("REPLY", "TAP")
		}},
		bankAmountRow("54rb", "54rb"),
		bankAmountRow("54.000", "54.000"),
		bankAmountRow("Rp54.000", "Rp54.000"),
		bankAmountRow("0,054jt", "0,054jt"),
		{"a decimal million amount is exact", bankKind, nil, func(h *contractHarness) {
			h.reply("1,5jt")
			h.wantCard("✅ Nominal Rp1.500.000 diterima.")
		}},
		{"the amount typed as a plain message to the single waiting card", bankKind, nil, func(h *contractHarness) {
			h.plain("54rb")
			h.wantCard(bankAmountOK, "Transaksinya terjadi kapan?")
			h.wantAnswered("PLAIN")
			h.wantModelCalls(0)
		}},
		{"the amount typed as a thread reply", bankKind, nil, func(h *contractHarness) {
			h.threadReply("54rb")
			h.wantCard(bankAmountOK)
			h.wantAnswered("THREAD_REPLY")
		}},
		{"an amount that cannot be read is asked again on the same step", bankKind, nil, func(h *contractHarness) {
			h.reply("lumayan banyak")
			h.wantCard("Nominalnya belum terbaca. Berapa nominalnya?")
			h.reply("54")
			h.wantCard("Nominalnya belum terbaca. Berapa nominalnya?")
			h.reply("99999999999999")
			h.wantCard("Nominalnya belum terbaca. Berapa nominalnya?")
			h.reply("1,234,5rb")
			h.wantCard("Nominalnya belum terbaca. Berapa nominalnya?")
			h.wantButtons("Abaikan")
			h.wantBankQueued(0, "")
		}},
		{"a plain yes re-shows the amount step and records nothing", bankKind, nil, func(h *contractHarness) {
			h.plain("ya")
			h.wantCard("Berapa nominalnya?")
			h.wantButtons("Abaikan")
			h.wantBankQueued(0, "")
		}},
		{"a question while the amount card waits goes to the assistant", bankKind, nil, func(h *contractHarness) {
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg6Dief("the card changed: %d %q", after, afterText)
			}
		}},
		{"a stale tap from another step is refused with the current step shown", bankKind, nil, func(h *contractHarness) {
			h.tap("review:date:today")
			h.wantCard("Pilihan itu tidak berlaku untuk kartu ini. Berapa nominalnya?")
			h.wantBankQueued(0, "")
		}},
		{"the time can be a button: today", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Hari ini")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantBankQueued(1, "54000")
		}},
		{"the time can be a button: yesterday", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Kemarin")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantBankQueued(1, "54000")
		}},
		{"the email time can be typed as its label", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.reply("Waktu email")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantAnswered("REPLY", "LABEL_TEXT")
			h.wantBankQueued(1, "54000")
		}},
		{"a typed date with a clock time is queued with that time", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Tanggal lain")
			h.wantCard("Ketik tanggalnya, misalnya 3 Okt atau 25/9.")
			h.reply("kemarin 15.07")
			h.wantCard("✅ Diterima: Rp54.000 ·", "15:07")
		}},
		{"a future time is refused and the step is shown again", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.reply("25/12/2099")
			h.wantCard("Tanggal itu belum terjadi.", "Transaksinya terjadi kapan?")
			h.wantButtons("Hari ini")
			h.wantBankQueued(0, "")
		}},
		{"a date that is too old is refused", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.reply("1/1/2020")
			h.wantCard("Tanggal itu terlalu lama.", "Transaksinya terjadi kapan?")
			h.wantBankQueued(0, "")
		}},
		{"a plain yes on the time step re-shows it", bankKind, nil, func(h *contractHarness) {
			h.reply("54rb")
			h.plain("oke")
			h.wantCard("Transaksinya terjadi kapan?")
			h.wantBankQueued(0, "")
		}},
		{"an email whose amount is already known starts at the time", bankKind, []contractOption{withKnownBankAmount()}, func(h *contractHarness) {
			h.wantCard("Nominal: Rp54.000", "Transaksinya terjadi kapan?")
			h.tapLabel("Hari ini")
			h.wantBankQueued(1, "54000")
		}},
		{"an email whose amount and time are both read only asks to record it", bankKind, []contractOption{withKnownBankFacts()}, func(h *contractHarness) {
			h.wantCard("Nominal: Rp54.000", "Waktu: 25 Nov 15:07", "Catat transaksi ini?")
			h.wantButtons("Catat", "Abaikan")
			h.plain("ya")
			h.wantBankQueued(1, "54000")
			h.wantCard("✅ Diterima: Rp54.000 · 25 Nov 15:07.")
		}},
		{"an email not linked to an account asks for the account before it queues", bankKind, []contractOption{unlinked}, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Waktu email")
			h.wantCard("Email ini untuk rekening yang mana?")
			h.wantButtons("Rekening A", "Rekening B", "Abaikan")
			h.wantBankQueued(0, "")
			h.tapLabel("Rekening B")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantBankQueued(1, "54000")
			h.wantJobs(`SELECT count(*) FROM bank_email_listener WHERE household_id=$1 AND account_id IS NOT NULL`, 1, h.f.householdID)
		}},
		{"the account can be typed", bankKind, []contractOption{unlinked}, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Hari ini")
			h.reply("rekening a")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantBankQueued(1, "54000")
		}},
		{"a reply may name the account by a unique part of its name", bankKind, []contractOption{unlinked}, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Hari ini")
			h.reply("b")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantBankQueued(1, "54000")
		}},
		{"an untargeted plain part of an account name binds nothing, an exact name does", bankKind, []contractOption{unlinked}, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Hari ini")
			h.chat("b")
			h.wantAssistantCalls(1)
			h.wantCard("Email ini untuk rekening yang mana?")
			h.wantBankQueued(0, "")
			h.plain("rekening b")
			h.wantCard("✅ Diterima: Rp54.000 ·")
			h.wantBankQueued(1, "54000")
		}},
		{"an account that is not offered cannot be chosen", bankKind, []contractOption{unlinked}, func(h *contractHarness) {
			h.reply("54rb")
			h.tapLabel("Hari ini")
			h.reply("rekening c")
			h.wantCard("Aku belum menemukan satu rekening yang cocok.", "Email ini untuk rekening yang mana?")
			h.wantBankQueued(0, "")
		}},
		{"ignoring the email closes it and queues nothing", bankKind, nil, func(h *contractHarness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: email bank. Tidak dicatat.")
			h.wantNoButtons()
			h.wantItem("RESOLVED")
			h.wantBankQueued(0, "")
		}},
		{"answering on one phone closes the other member's copy and a later tap on it queues nothing twice", bankKind, []contractOption{withSecondMember()}, func(h *contractHarness) {
			messageB, textB, _ := h.card(h.chatB)
			if messageB == 0 {
				tg6Dief("the second member never received the card")
			}
			h.reply("54rb")
			if text := h.texts[messageB]; !strings.Contains(text, "Transaksinya terjadi kapan?") {
				tg6Dief("the other member's copy did not follow the step: %q", text)
			}
			h.tapLabel("Waktu email")
			if text := h.texts[messageB]; !strings.Contains(text, "✅ Diterima: Rp54.000 ·") || len(h.markups[messageB]) != 0 {
				tg6Dief("the other member's copy was not closed: %q %v", text, h.markups[messageB])
			}
			h.staleTapOn(h.chatB, messageB, textB, "review:date:today")
			h.wantBankQueued(1, "54000")
		}},
		{"a plain amount while two bank cards wait asks which card and saves nothing", bankKind, nil, func(h *contractHarness) {
			first := h.itemID
			h.openBank()
			h.itemID = first
			h.chat("54rb")
			h.wantAssistantCalls(0)
			h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text' LIKE 'Ada beberapa kartu%'`, 1, h.f.chatID)
			h.wantBankQueued(0, "")
		}},
	}
}

func tg6AmountRows() []contractRow {
	income := withTransactionType("INCOME")
	return []contractRow{
		{"an expense screenshot row without an amount is completed by typing it", amountKind, nil, func(h *contractHarness) {
			h.wantCard("Berapa nominalnya?", "Merchant: Toko Contoh")
			h.wantButtons("Abaikan")
			h.reply("75rb")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp75.000")
			h.wantNoButtons()
			h.wantItem("RESOLVED")
			h.wantProposalTransactions(1)
			h.wantModelCalls(0)
		}},
		{"the amount typed as a plain message to the single waiting card", amountKind, nil, func(h *contractHarness) {
			h.plain("75.000")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp75.000")
			h.wantAnswered("PLAIN")
		}},
		{"the amount typed as a thread reply", amountKind, nil, func(h *contractHarness) {
			h.threadReply("Rp75.000")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp75.000")
			h.wantAnswered("THREAD_REPLY")
		}},
		{"an unreadable amount is asked again", amountKind, nil, func(h *contractHarness) {
			h.reply("sekitar segitu")
			h.wantCard("Nominalnya belum terbaca. Berapa nominalnya?")
			h.wantProposalTransactions(0)
		}},
		{"a plain yes re-shows the amount step", amountKind, nil, func(h *contractHarness) {
			h.plain("ya")
			h.wantCard("Berapa nominalnya?")
			h.wantProposalTransactions(0)
		}},
		{"an income row asks penghasilan or transfer sendiri after the amount", amountKind, []contractOption{income}, func(h *contractHarness) {
			h.reply("1,5jt")
			h.wantCard("✅ Nominal Rp1.500.000 diterima.", "Rp1.500.000 ini dicatat sebagai apa?")
			h.wantButtons("Penghasilan", "Transfer sendiri", "Abaikan")
			h.wantProposalTransactions(0)
			h.tapLabel("Penghasilan")
			h.wantCard("✅ Tersimpan: Penghasilan · Rp1.500.000")
			h.wantNoButtons()
			h.wantProposalTransactions(1)
		}},
		{"transfer sendiri records nothing", amountKind, []contractOption{income}, func(h *contractHarness) {
			h.reply("1,5jt")
			h.tapLabel("Transfer sendiri")
			h.wantCard("🗑️ Diabaikan. Tidak dicatat.")
			h.wantProposalTransactions(0)
			h.wantItem("RESOLVED")
		}},
		{"the income choice can be typed", amountKind, []contractOption{income}, func(h *contractHarness) {
			h.reply("1,5jt")
			h.reply("penghasilan")
			h.wantCard("✅ Tersimpan: Penghasilan · Rp1.500.000")
			h.wantProposalTransactions(1)
		}},
		{"a plain yes on the income choice re-shows it and records nothing", amountKind, []contractOption{income}, func(h *contractHarness) {
			h.reply("1,5jt")
			h.plain("ya")
			h.wantCard("Rp1.500.000 ini dicatat sebagai apa?")
			h.wantProposalTransactions(0)
		}},
		{"a stale amount-step tap on the income step is refused", amountKind, []contractOption{income}, func(h *contractHarness) {
			h.reply("1,5jt")
			h.tap("review:date:today")
			h.wantCard("Pilihan itu tidak berlaku untuk kartu ini.", "ini dicatat sebagai apa?")
			h.wantProposalTransactions(0)
		}},
		{"ignoring an amount card records nothing", amountKind, nil, func(h *contractHarness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan. Tidak dicatat.")
			h.wantProposalTransactions(0)
			h.wantItem("RESOLVED")
		}},
		{"answering on one phone closes the other member's copy", amountKind, []contractOption{withSecondMember()}, func(h *contractHarness) {
			messageB, _, _ := h.card(h.chatB)
			if messageB == 0 {
				tg6Dief("the second member never received the card")
			}
			h.reply("75rb")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
	}
}

func tg6FactsRows(yesterday string) []contractRow {
	return []contractRow{
		{"a missing transaction date is a one-tap step that finishes the card", dateKind, nil, func(h *contractHarness) {
			h.wantCard("Transaksi ini terjadi tanggal berapa?", "Nominal: Rp25.000")
			h.wantButtons("Hari ini", "Kemarin", "Tanggal lain", "Abaikan")
			h.tapLabel("Kemarin")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000", "Tanggal: "+yesterday)
			h.wantNoButtons()
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
		}},
		{"the date typed as a reply", dateKind, nil, func(h *contractHarness) {
			h.reply("3 Nov")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000")
			h.wantAnswered("REPLY")
		}},
		{"the date typed as a plain message to the single waiting card", dateKind, nil, func(h *contractHarness) {
			h.plain("3 Nov")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000")
			h.wantAnswered("PLAIN")
		}},
		{"the date typed as a thread reply", dateKind, nil, func(h *contractHarness) {
			h.threadReply("3 Nov")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000")
			h.wantAnswered("THREAD_REPLY")
		}},
		{"a future date is refused and the step is shown again", dateKind, nil, func(h *contractHarness) {
			h.reply("25/12/2099")
			h.wantCard("Tanggal itu belum terjadi.", "Transaksi ini terjadi tanggal berapa?")
			h.wantTransaction("NEEDS_REVIEW", "", "Makan")
		}},
		{"Ubah date step takes a date typed as a reply and corrects the saved transaction", dateKind, nil, func(h *contractHarness) {
			h.tapLabel("Kemarin")
			h.openUbahDate()
			h.wantCard("Transaksi ini terjadi tanggal berapa?", "ketik tanggalnya")
			h.reply("3 Nov")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000", "Tanggal diubah ke")
			h.wantButtons("Ubah")
			h.wantJobs(`SELECT count(*) FROM transaction WHERE id=$1 AND to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','MM-DD')='11-03'`, 1, h.txID)
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, 1, h.txID)
			h.wantAssistantCalls(0)
		}},
		{"Ubah date step takes a date typed as a plain message", dateKind, nil, func(h *contractHarness) {
			h.tapLabel("Kemarin")
			h.openUbahDate()
			h.plain("3 Nov")
			h.wantCard("Tanggal diubah ke")
			h.wantJobs(`SELECT count(*) FROM transaction WHERE id=$1 AND to_char(transaction_at AT TIME ZONE 'Asia/Jakarta','MM-DD')='11-03'`, 1, h.txID)
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, 1, h.txID)
			h.wantAssistantCalls(0)
		}},
		{"Ubah date step refuses a future date and changes nothing", dateKind, nil, func(h *contractHarness) {
			h.tapLabel("Kemarin")
			h.openUbahDate()
			h.plain("25/12/2099")
			h.wantCard("Tanggal itu belum terjadi.", "Transaksi ini terjadi tanggal berapa?")
			h.wantJobs(`SELECT count(*) FROM transaction WHERE id=$1 AND (transaction_at AT TIME ZONE 'Asia/Jakarta')::date=(now() AT TIME ZONE 'Asia/Jakarta')::date-1`, 1, h.txID)
			h.wantJobs(`SELECT count(*) FROM audit_log WHERE entity_id=$1 AND action='EDIT_TRANSACTION'`, 0, h.txID)
			h.wantAssistantCalls(0)
		}},
		{"a date that is too old is refused", dateKind, nil, func(h *contractHarness) {
			h.reply("1/1/2020")
			h.wantCard("Tanggal itu terlalu lama.", "Transaksi ini terjadi tanggal berapa?")
			h.wantTransaction("NEEDS_REVIEW", "", "Makan")
		}},
		{"a plain yes re-shows the date step", dateKind, nil, func(h *contractHarness) {
			h.plain("ya")
			h.wantCard("Transaksi ini terjadi tanggal berapa?")
			h.wantTransaction("NEEDS_REVIEW", "", "Makan")
		}},
		{"a stale tap is refused with the step shown again", dateKind, nil, func(h *contractHarness) {
			h.tap("review:cat:00000000-0000-0000-0000-000000000000")
			h.wantCard("Transaksi ini terjadi tanggal berapa?")
			h.wantTransaction("NEEDS_REVIEW", "", "Makan")
		}},
		{"a question goes to the assistant and the card stays", dateKind, nil, func(h *contractHarness) {
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg6Dief("the card changed: %d %q", after, afterText)
			}
		}},
		{"answering on one phone closes the other member's copy", dateKind, []contractOption{withSecondMember()}, func(h *contractHarness) {
			messageB, _, _ := h.card(h.chatB)
			h.tapLabel("Hari ini")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
		{"a compound card asks the date, then the category, on the same card", factsKind, nil, func(h *contractHarness) {
			h.wantCard("Transaksi ini terjadi tanggal berapa?")
			h.tapLabel("Hari ini")
			h.wantCard("✅ Tanggal", "Masuk kategori apa?")
			h.wantButtons("Makan", "Transportasi", "Abaikan")
			h.tapLabel("Makan")
			h.wantCard("Rp25.000")
			h.wantTransaction("CONFIRMED", "", "Makan")
			h.wantItem("RESOLVED")
		}},
		{"a compound card asks the date, then the merchant, then the category, one at a time", factsKind, []contractOption{withMissingFacts("category", "merchant", "transaction_at")}, func(h *contractHarness) {
			h.wantCard("Transaksi ini terjadi tanggal berapa?")
			h.tapLabel("Hari ini")
			h.wantCard("✅ Tanggal", "Ini bayar ke mana?")
			h.reply("Warung Contoh")
			h.wantCard("✅ Warung Contoh disimpan. Masuk kategori apa?")
			h.tapLabel("Makan")
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
		}},
		{"an unknown purpose is asked plainly and then the category", purposeKind, nil, func(h *contractHarness) {
			h.wantCard("Ini untuk apa?")
			h.wantButtons("Abaikan")
			h.reply("bayar listrik")
			h.wantCard("✅ Tujuannya disimpan.", "Masuk kategori apa?")
			h.tapLabel("Belanja")
			h.wantCard("Rp25.000")
			h.wantTransaction("CONFIRMED", "", "Belanja")
		}},
		{"a purpose on a transaction that already has a category finishes the card", purposeKind, []contractOption{withCategory()}, func(h *contractHarness) {
			h.reply("bayar listrik")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000")
			h.wantNoButtons()
			h.wantTransaction("CONFIRMED", "", "Makan")
			h.wantItem("RESOLVED")
		}},
		{"the purpose typed as a plain message to the single waiting card", purposeKind, nil, func(h *contractHarness) {
			h.plain("bayar listrik")
			h.wantCard("Masuk kategori apa?")
			h.wantAnswered("PLAIN")
		}},
		{"the purpose typed as a thread reply", purposeKind, nil, func(h *contractHarness) {
			h.threadReply("bayar listrik")
			h.wantCard("Masuk kategori apa?")
			h.wantAnswered("THREAD_REPLY")
		}},
		{"unusable purpose text is asked again", purposeKind, nil, func(h *contractHarness) {
			h.reply("!!!")
			h.wantCard("Maaf, aku belum menangkap itu. Ini untuk apa?")
		}},
		{"a plain yes re-shows the purpose step", purposeKind, nil, func(h *contractHarness) {
			h.plain("ya")
			h.wantCard("Ini untuk apa?")
			h.wantTransaction("NEEDS_REVIEW", "", "")
		}},
		{"a message that looks like a new expense asks answer or new", purposeKind, nil, func(h *contractHarness) {
			h.chat("makan siang 25rb")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND (payload_json->>'chat_id')::bigint=$1 AND payload_json->>'text'=$2`, 1, h.f.chatID, answerOrNewQuestion)
			h.wantAssistantCalls(0)
		}},
		{"a purpose card ignored settles without a record", purposeKind, nil, func(h *contractHarness) {
			h.tapLabel("Abaikan")
			h.wantNoButtons()
			h.wantItem("RESOLVED")
		}},
	}
}

type tg6DefState struct {
	Done   []string `json:"done"`
	Next   int      `json:"next"`
	Seen   []bool   `json:"seen"`
	HasSaw bool     `json:"has_saw"`
}

func tg6FactsDef(id, group string) tearhost.TestDef {
	n := len(tg6FactsRowsGroup(group))
	maxSteps := n + 1
	if maxSteps < 2 {
		maxSteps = 2
	}
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: id, MaxSteps: maxSteps, Hosts: []string{"app"}},
		NewState: func() any { return &tg6DefState{} },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			rs := tg6FactsRowsGroup(group)
			ch := make([]tearhost.Choice, 0, len(rs)+1)
			for i, r := range rs {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "case", "case": fmt.Sprintf("%s/%d", group, i), "name": r.name}, 1))
			}
			st, _ := w.State.(*tg6DefState)
			unseen := 0
			if st != nil && st.HasSaw {
				for _, s := range st.Seen {
					if !s {
						unseen++
					}
				}
			} else {
				unseen = len(rs)
			}
			if unseen > 0 {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "next"}, 8))
			}
			return ch, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op struct {
				Op   string `json:"op"`
				Case string `json:"case"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			st := w.State.(*tg6DefState)
			rs := tg6FactsRowsGroup(group)
			if !st.HasSaw {
				st.Seen = make([]bool, len(rs))
				st.HasSaw = true
			}
			runIdx := func(idx int) error {
				if idx < 0 || idx >= len(rs) {
					return fmt.Errorf("bad row index %d", idx)
				}
				if err := tg6Recover(func() error {
					tg6ContractRow(rs[idx])
					return nil
				}); err != nil {
					return err
				}
				st.Done = append(st.Done, rs[idx].name)
				st.Seen[idx] = true
				if idx+1 > st.Next {
					st.Next = idx + 1
				}
				return nil
			}
			if op.Op == "next" {
				idx := -1
				for i := st.Next; i < len(rs); i++ {
					if !st.Seen[i] {
						idx = i
						break
					}
				}
				if idx < 0 {
					for i := 0; i < len(rs); i++ {
						if !st.Seen[i] {
							idx = i
							break
						}
					}
				}
				if idx < 0 {
					return nil, fmt.Errorf("next: all rows already seen")
				}
				if err := runIdx(idx); err != nil {
					return nil, err
				}
				b, _ := json.Marshal(map[string]any{"op": "next", "case": fmt.Sprintf("%s/%d", group, idx)})
				return b, nil
			}
			var idx int
			if _, err := fmt.Sscanf(op.Case, group+"/%d", &idx); err != nil {
				return nil, fmt.Errorf("bad case %q", op.Case)
			}
			if err := runIdx(idx); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": "case", "case": op.Case})
			return b, nil
		},
	}
}

var tg6EvidenceCases = []string{"reply-upload", "recent-unique", "two-recent", "bare-amount", "natural-reply-101", "natural-reply-0", "model-failure", "dup-same-merchant", "dup-variant-merchant", "dup-no-merchant", "dup-other-merchant", "dup-old-receipt", "fresh-guard", "standalone-untouched", "guard-telemetry"}

var tg6AssetCases = []string{"confirm", "cancel", "rollback", "two-similar", "reuse", "stage-transfer"}

func tg6CaseBatches() [][][2]string {
	var all [][2]string
	for _, n := range tg6EvidenceCases {
		all = append(all, [2]string{"evidence", n})
	}
	for _, n := range tg6AssetCases {
		all = append(all, [2]string{"asset", n})
	}
	var groups [][][2]string
	for len(all) > 0 {
		n := 4
		if len(all) < n {
			n = len(all)
		}
		groups = append(groups, all[:n])
		all = all[n:]
	}
	return groups
}

func tg6CasesDef() tearhost.TestDef {
	runOne := func(op string, name string) error {
		switch op {
		case "evidence":
			return tg6EvidenceCase(name)
		case "asset":
			return tg6AssetCase(name)
		}
		return fmt.Errorf("unknown op %q", op)
	}
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "tg6-db-cases", MaxSteps: 6, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			var ch []tearhost.Choice
			for _, n := range tg6EvidenceCases {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "evidence", "case": n}, 1))
			}
			for _, n := range tg6AssetCases {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "asset", "case": n}, 1))
			}
			for i := range tg6CaseBatches() {
				ch = append(ch, tearhost.Exact(map[string]any{"op": "chunk", "case": fmt.Sprint(i)}, 8))
			}
			return ch, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op struct {
				Op   string `json:"op"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			if op.Op == "chunk" {
				var idx int
				if _, err := fmt.Sscanf(op.Case, "%d", &idx); err != nil {
					return nil, fmt.Errorf("bad chunk %q", op.Case)
				}
				groups := tg6CaseBatches()
				if idx < 0 || idx >= len(groups) {
					return nil, fmt.Errorf("bad chunk %d", idx)
				}
				for _, b := range groups[idx] {
					if err := runOne(b[0], b[1]); err != nil {
						return nil, fmt.Errorf("%s/%s: %w", b[0], b[1], err)
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "chunk", "case": op.Case})
				return b, nil
			}
			if err := runOne(op.Op, op.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": op.Op, "case": op.Case})
			return b, nil
		},
	}
}

func tg6ImageTypingDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{ID: "tg6-image-typing", MaxSteps: 4, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Exact(map[string]any{"op": "image", "case": "generic-doc-idempotent"}, 1),
				tearhost.Exact(map[string]any{"op": "image", "case": "album-sequence-cap"}, 1),
				tearhost.Exact(map[string]any{"op": "typing", "case": "types-in-source-chat"}, 1),
				tearhost.Exact(map[string]any{"op": "typing", "case": "no-typing-non-telegram"}, 1),
				tearhost.Exact(map[string]any{"op": "all"}, 8),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var op struct {
				Op   string `json:"op"`
				Case string `json:"case"`
			}
			if err := json.Unmarshal(raw, &op); err != nil {
				return nil, err
			}
			runOne := func(o string, n string) error {
				if o == "image" {
					return tg6ImageCase(n)
				}
				return tg6TypingCase(n)
			}
			if op.Op == "all" {
				for _, pair := range [][2]string{{"image", "generic-doc-idempotent"}, {"image", "album-sequence-cap"}, {"typing", "types-in-source-chat"}, {"typing", "no-typing-non-telegram"}} {
					if err := runOne(pair[0], pair[1]); err != nil {
						return nil, fmt.Errorf("%s/%s: %w", pair[0], pair[1], err)
					}
				}
				b, _ := json.Marshal(map[string]any{"op": "all"})
				return b, nil
			}
			if err := runOne(op.Op, op.Case); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"op": op.Op, "case": op.Case})
			return b, nil
		},
	}
}

func init() {
	RegisterTear(
		tg6FactsDef("tg6-bank-contract", "bank"),
		tg6FactsDef("tg6-amount-contract", "amount"),
		tg6FactsDef("tg6-facts-contract", "facts"),
		tg6CasesDef(),
		tg6ImageTypingDef(),
	)
}
