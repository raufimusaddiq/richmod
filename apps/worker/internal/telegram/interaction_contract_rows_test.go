package telegram

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type tg1Row struct {
	name    string
	kind    string
	options []tg1Option
	run     func(*tg1Harness)
}

func tg1EngineRows() []tg1Row {
	const held, first = "PAYSLIP_CONFIRMATION", "MISSING_PAY_DATE"
	return []tg1Row{
		{"merchant typed as a reply, category tap, remember once", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			h.wantCard("Ini bayar ke mana?")
			h.wantButtons("Beli aset", "Abaikan")
			h.reply("  Warung   Contoh ")
			h.wantCard("✅ Warung Contoh disimpan. Masuk kategori apa?", "Nominal: Rp25.000")
			h.wantButtons("Makan", "Transportasi", "Abaikan")
			h.tapLabel("Makan")
			h.wantCard("✅ Tersimpan: Makan.", "Pakai Makan juga untuk transaksi berikutnya dari Warung Contoh?")
			h.wantButtons("Ya, ingat", "Sekali ini")
			h.tapLabel("Sekali ini")
			h.wantCard(tg1ContractDone, "hanya dipakai untuk transaksi ini")
			h.wantNoButtons()
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantAlias(false)
			h.wantModelCalls(0)
			h.wantAnswered("REPLY", "TAP", "TAP")
		}},
		{"a typed answer and its card text are kept in the conversation memory", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			h.reply("Warung Contoh")
			h.wantTurns("Warung Contoh", "Masuk kategori apa?")
		}},
		{"a plain question while a merchant card waits goes to the assistant", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantTransaction("NEEDS_REVIEW", "", "")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1`, 1, h.reviewID)
		}},
		{"a question thread-replied to a merchant card reaches the assistant", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			messageID, text, _ := h.current()
			followUp := tg1NextMessageID()
			h.absorb()
			tg1SeedBotMessageE(h.ctx, h.f, "Catatan tambahan.", messageID, followUp)
			h.absorb()
			_, err := tg1SendTextE(h.ctx, h.f, h.p, "ini merchant apa maksudnya?", followUp)
			tg1Must(err)
			h.absorb()
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantTransaction("NEEDS_REVIEW", "", "")
		}},
		{"a plain question while a category card waits goes to the assistant even if the check says NONE", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.picker.script = []string{"NONE"}
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantTransaction("NEEDS_REVIEW", "Toko Contoh", "")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'review_request_id'=$1`, 1, h.reviewID)
		}},
		{"a tap from an old detail menu shows the current step again", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tap("review:edit")
			h.wantCard("Pilihan itu tidak berlaku untuk kartu ini.", "Masuk kategori apa?")
			h.wantButtons("Makan", "Abaikan")
		}},
		{"the Ubah window closing keeps the remembered note the user saw", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tapLabel("Makan")
			h.tapLabel("Ya, ingat")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp25.000", "Diingat untuk Toko Contoh")
			var raw string
			tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT payload_json::text FROM job WHERE type='EXPIRE_UBAH_BUTTON' AND payload_json->>'review_request_id'=$1`, h.reviewID).Scan(&raw))
			payload, err := DecodeUbahExpirePayload(json.RawMessage(raw))
			tg1Must(err)
			tg1Must(h.p.ExpireUbahButton(h.ctx, payload))
			h.deliver()
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp25.000", "Diingat untuk Toko Contoh")
			h.wantNoButtons()
		}},
		{"a plain yes on the remember step answers the card", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tapLabel("Makan")
			h.plain("ya")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp25.000", "Diingat untuk Toko Contoh")
			h.wantAlias(true)
			h.wantAssistantCalls(0)
			h.wantAnswered("TAP", "PLAIN")
		}},
		{"a plain yes meant for a pending confirmation is not taken as the remember answer", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tapLabel("Makan")
			var pendingTx string
			tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,transaction_at) VALUES($1,'EXPENSE','NEEDS_REVIEW',9000,now()) RETURNING id`, h.f.householdID).Scan(&pendingTx))
			h.exec(`INSERT INTO telegram_pending_action(household_id,telegram_user_id,telegram_chat_id,transaction_id,proposed_transaction_at,status) VALUES($1,$2,$2,$3,now(),'PENDING')`, h.f.householdID, h.f.chatID, pendingTx)
			h.chat("ya")
			h.wantAlias(false)
			h.wantAnswered("TAP")
		}},
		{"a thread reply to the remember step answers the card", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tapLabel("Makan")
			h.threadReply("tidak")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp25.000", "hanya dipakai untuk transaksi ini")
			h.wantAlias(false)
			h.wantAssistantCalls(0)
			h.wantAnswered("TAP", "THREAD_REPLY")
		}},
		{"merchant typed as a plain message to the single waiting card", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			h.plain("Warung Contoh")
			h.wantCard("✅ Warung Contoh disimpan. Masuk kategori apa?")
			h.wantButtons("Makan")
			h.wantModelCalls(0)
			h.wantAnswered("PLAIN")
		}},
		{"merchant typed as a thread reply", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			h.threadReply("Warung Contoh")
			h.wantCard("✅ Warung Contoh disimpan. Masuk kategori apa?")
			h.wantModelCalls(0)
			h.wantAnswered("THREAD_REPLY")
		}},
		{"unusable merchant text is asked again with the same buttons", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			h.reply("!!!")
			h.wantCard("Maaf, aku belum menangkap itu. Ini bayar ke mana?")
			h.wantButtons("Beli aset", "Abaikan")
			h.wantTransaction("NEEDS_REVIEW", "", "")
		}},
		{"digits-only merchant answer gets the unusable merchant reply", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			h.reply("1128 5635 31")
			h.wantCard(unusableMerchantReply + " Ini bayar ke mana?")
			h.wantButtons("Beli aset", "Abaikan")
			h.wantTransaction("NEEDS_REVIEW", "", "")
		}},
		{"remembered merchant typed finishes with the saved category", "UNKNOWN_MERCHANT", []tg1Option{tg1WithRememberedMerchant()}, func(h *tg1Harness) {
			h.reply("warung contoh")
			h.wantCard(tg1ContractDone)
			h.wantNoButtons()
			h.wantTransaction("CONFIRMED", "Warung Contoh", "Makan")
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
		}},
		{"category tap straight on an ambiguous category card, remember yes", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.wantCard("Masuk kategori apa?", "Merchant: Toko Contoh")
			h.tapLabel("Makan")
			h.wantCard("Pakai Makan juga untuk transaksi berikutnya dari Toko Contoh?")
			h.tapLabel("Ya, ingat")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp25.000", "Diingat untuk Toko Contoh")
			h.wantNoButtons()
			h.wantAlias(true)
			h.wantTransaction("CONFIRMED", "Toko Contoh", "Makan")
		}},
		{"category typed with its exact name", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.reply("  MAKAN ")
			h.wantCard("Pakai Makan juga untuk transaksi berikutnya dari Toko Contoh?")
			h.wantButtons("Ya, ingat", "Sekali ini")
			h.reply("ya")
			h.wantCard("✅ Tersimpan: Toko Contoh · Makan · Rp25.000", "Diingat untuk Toko Contoh")
			h.wantAlias(true)
			h.wantModelCalls(0)
		}},
		{"unclear category text is resolved by the narrow check", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.picker.script = []string{"transportasi"}
			h.reply("buat ongkos pulang")
			h.wantCard("✅ Tersimpan: Transportasi.")
			h.wantTransaction("CONFIRMED", "Toko Contoh", "Transportasi")
			h.wantModelCalls(1)
			schema, _ := json.Marshal(h.picker.tools[0][0].Parameters)
			input, _ := json.Marshal(h.picker.inputs[0])
			if !strings.Contains(string(schema), `"NONE"`) || !strings.Contains(string(schema), `"transportasi"`) || len(h.picker.tools[0]) != 1 {
				tg1ContractFail("the check offers more than the step's options: %s", schema)
			}
			if regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-`).Match(input) {
				tg1ContractFail("a canonical id reached the model: %s", input)
			}
		}},
		{"unclear category text answered NONE asks the same step again", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.picker.script = []string{"NONE"}
			h.reply("entahlah")
			h.wantCard("Maaf, aku belum menangkap itu. Masuk kategori apa?")
			h.wantButtons("Makan", "Abaikan")
			h.wantTransaction("NEEDS_REVIEW", "Toko Contoh", "")
			h.wantModelCalls(1)
		}},
		{"unavailable model asks the same step again", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.picker.err = fmt.Errorf("gateway unavailable")
			h.reply("entahlah")
			h.wantCard("Maaf, aku belum menangkap itu. Masuk kategori apa?")
			h.wantButtons("Makan", "Abaikan")
			h.wantTransaction("NEEDS_REVIEW", "Toko Contoh", "")
		}},
		{"paging edits the card in place and a page two pick lands", "AMBIGUOUS_CATEGORY", []tg1Option{tg1WithExtraCategories(12)}, func(h *tg1Harness) {
			before, _, _ := h.current()
			h.tapLabel("Berikutnya")
			after, _, _ := h.current()
			if before != after {
				tg1ContractFail("paging moved the card from message %d to %d", before, after)
			}
			h.wantCard("(halaman 2)")
			h.tap("review:catpage:9")
			if _, text, _ := h.current(); strings.Contains(text, "(halaman") {
				tg1ContractFail("a page that fell back to the first page kept its page number:\n%s", text)
			}
			h.tapLabel("Berikutnya")
			h.tapLabel("Kategori 12")
			h.wantCard("✅ Tersimpan: Kategori 12.")
			h.wantTransaction("CONFIRMED", "Toko Contoh", "Kategori 12")
		}},
		{"abaikan finishes the card without recording", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: Toko Contoh · Rp25.000. Tidak dicatat.")
			h.wantNoButtons()
			h.wantTransaction("VOIDED", "Toko Contoh", "")
			h.wantItem("RESOLVED")
		}},
		{"a button label typed as text is the tap", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.reply("Abaikan")
			h.wantCard("🗑️ Diabaikan")
			h.wantTransaction("VOIDED", "Toko Contoh", "")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"answering on one phone closes the other member's copy", "AMBIGUOUS_CATEGORY", []tg1Option{tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, _, _ := h.card(h.chatB)
			if messageB == 0 {
				tg1ContractFail("the second member never received the card")
			}
			h.tapLabel("Makan")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
		{"a typed merchant moves the other member's copy to the category step", "UNKNOWN_MERCHANT", []tg1Option{tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, _, _ := h.card(h.chatB)
			h.reply("Warung Contoh")
			if text := h.texts[messageB]; !strings.Contains(text, "Masuk kategori apa?") {
				tg1ContractFail("the other member's copy still shows the old step: %q", text)
			}
		}},
		{"a card answer through the fast lane lands on the engine", "UNKNOWN_MERCHANT", nil, func(h *tg1Harness) {
			if h.fastLane("Warung Contoh") {
				tg1ContractFail("the fast lane handed an engine answer to the assistant")
			}
			h.wantCard("✅ Warung Contoh disimpan. Masuk kategori apa?")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='PROCESS_TELEGRAM_TEXT' AND household_id=$1`, 0, h.f.householdID)
			h.wantModelCalls(0)
			h.wantAnswered("REPLY")
		}},
		{"a fast lane answer that does not land is handed to the assistant once", "AMBIGUOUS_CATEGORY", nil, func(h *tg1Harness) {
			h.tapLabel("Makan")
			h.tapLabel("Sekali ini")
			if !h.fastLane("terima kasih") || !h.fastLane("terima kasih") {
				tg1ContractFail("a reply to a finished card stayed in the fast lane")
			}
			h.wantJobs(`SELECT count(*) FROM job WHERE type='PROCESS_TELEGRAM_TEXT' AND household_id=$1`, 2, h.f.householdID)
		}},
	}
}

func tg1TransferRows() []tg1Row {
	const transfer = "TRANSFER_CLASSIFICATION"
	unclassified := tg1WithTransactionType("UNCLASSIFIED")
	const held, first = "PAYSLIP_CONFIRMATION", "MISSING_PAY_DATE"
	return []tg1Row{
		{"outgoing: Pengeluaran then a category finishes the card", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.wantCard("Ini untuk apa?", "Nominal: Rp25.000")
			h.wantButtons("Pengeluaran", "Beli aset", "Ke rekening sendiri", "Rumah tangga", "Investasi", "Abaikan")
			h.tapLabel("Pengeluaran")
			h.wantCard("Masuk kategori apa?")
			h.wantButtons("Makan", "Kembali", "Abaikan")
			h.tapLabel("Makan")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000")
			h.wantNoButtons()
			h.wantType("EXPENSE", "CONFIRMED")
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
		}},
		{"outgoing: a category typed as a reply finishes the card", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.tapLabel("Pengeluaran")
			h.reply("makan")
			h.wantCard("✅ Tersimpan: Makan · Rp25.000")
			h.wantType("EXPENSE", "CONFIRMED")
		}},
		{"outgoing: Ke rekening sendiri", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.tapLabel("Ke rekening sendiri")
			h.wantCard("✅ Tersimpan: Antar rekening sendiri · Rp25.000")
			h.wantNoButtons()
			h.wantTransfer("TRANSFER", "CONFIRMED", "INTERNAL_TRANSFER", "")
			h.wantItem("RESOLVED")
		}},
		{"outgoing: Rumah tangga", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.tapLabel("Rumah tangga")
			h.wantCard("✅ Tersimpan: Antar anggota keluarga · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "INTERNAL_TRANSFER", "")
		}},
		{"outgoing: Beli aset then a tapped account", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas", "Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.wantCard("Beli aset ke akun mana?", "Nominal: Rp25.000")
			h.wantButtons("Emas", "Reksa Contoh", "Kembali", "Abaikan")
			h.tapLabel("Emas")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantNoButtons()
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
		}},
		{"outgoing: Beli aset then the account's institution as a reply", transfer, []tg1Option{unclassified, tg1WithAssetAccountAt("Emas", "Antam"), tg1WithAssetAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.reply("  ANTAM ")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
			h.wantModelCalls(0)
			h.wantAnswered("TAP", "REPLY")
		}},
		{"outgoing: Beli aset then the account name typed as a thread reply", transfer, []tg1Option{unclassified, tg1WithAssetAccountAt("Emas", "Antam")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.threadReply("Antam")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
			h.wantAnswered("TAP", "THREAD_REPLY")
		}},
		{"outgoing: a reply to an older copy of the asset card still answers it", transfer, []tg1Option{unclassified, tg1WithAssetAccountAt("Emas", "Antam"), tg1WithAssetAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			older, _, _ := h.current()
			h.reply("akun yang mana ya")
			if newer, _, _ := h.current(); newer == older {
				tg1ContractFail("the re-asked card was not sent as a fresh message")
			}
			h.wantCard("Beli aset ke akun mana?")
			h.replyTo(older, "Antam")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
			h.wantAssistantCalls(0)
		}},
		{"outgoing: an unknown account name typed as a reply shows the buttons again", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas", "Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.reply("Rekening Tidak Ada")
			h.wantCard("Aku belum menemukan satu akun yang cocok dengan “Rekening Tidak Ada”.", "Beli aset ke akun mana?")
			h.wantButtons("Emas", "Reksa Contoh", "Kembali")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
			h.wantItemActive()
			h.wantAssistantCalls(0)
		}},
		{"outgoing: an unknown account name typed plainly goes to the assistant", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"outgoing: a stale Beli aset tap the first step does not offer shows the step again", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.exec(`UPDATE review_item SET decision=jsonb_set(decision,'{allowedActions}','["CLASSIFY_TRANSFER","EXPENSE","IGNORE"]'::jsonb) WHERE id=(SELECT review_item_id FROM review_request WHERE id=$1)`, h.reviewID)
			h.tap("review:asset")
			h.wantCard("Pilihan itu tidak berlaku untuk transaksi ini.", "Ini untuk apa?")
			h.wantNoButton("Kembali")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
			h.wantItemActive()
		}},
		{"outgoing: Kembali returns to the first step", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			before, _, _ := h.current()
			h.tapLabel("Beli aset")
			h.tapLabel("Kembali")
			after, _, _ := h.current()
			if before != after {
				tg1ContractFail("Kembali moved the card from message %d to %d", before, after)
			}
			h.wantCard("Ini untuk apa?")
			h.wantButtons("Pengeluaran", "Beli aset", "Investasi")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"outgoing: Investasi then a tapped investment account", transfer, []tg1Option{unclassified, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Investasi")
			h.wantCard("Investasi ke akun mana?")
			h.wantButtons("Reksa Contoh", "Kembali", "Abaikan")
			h.tapLabel("Reksa Contoh")
			h.wantCard("✅ Tersimpan: Investasi · Reksa Contoh · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "INVESTMENT_CONTRIBUTION", "Reksa Contoh")
			h.wantItem("RESOLVED")
		}},
		{"outgoing: Investasi with no active investment account says so and can go back", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.tapLabel("Investasi")
			h.wantCard("Belum ada akun investasi yang aktif")
			h.tapLabel("Kembali")
			h.wantCard("Ini untuk apa?")
		}},
		{"outgoing: Abaikan finishes without recording", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: Rp25.000. Tidak dicatat.")
			h.wantNoButtons()
			h.wantType("UNCLASSIFIED", "VOIDED")
			h.wantItem("RESOLVED")
		}},
		{"outgoing: Abaikan is refused while the row is a merge target", transfer, []tg1Option{unclassified, tg1WithActiveMergeTarget()}, func(h *tg1Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("Transaksi ini masih jadi tujuan penggabungan")
			h.wantButtons("Pengeluaran", "Abaikan")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
			h.wantItemActive()
		}},
		{"outgoing: typed text that is not an answer asks the same step again", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.reply("entahlah")
			h.wantCard("Maaf, aku belum menangkap itu. Ini untuk apa?")
			h.wantButtons("Pengeluaran", "Beli aset")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"outgoing: a button label typed as text is the tap", transfer, []tg1Option{unclassified}, func(h *tg1Harness) {
			h.reply("Rumah tangga")
			h.wantCard("✅ Tersimpan: Antar anggota keluarga · Rp25.000")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"expense row: Beli aset is offered and Pengeluaran asks for a category", transfer, nil, func(h *tg1Harness) {
			h.wantButtons("Pengeluaran", "Beli aset", "Abaikan")
			h.wantNoButton("Ke rekening sendiri")
			h.tapLabel("Pengeluaran")
			h.tapLabel("Transportasi")
			h.wantCard("✅ Tersimpan: Transportasi · Rp25.000")
			h.wantTransaction("CONFIRMED", "", "Transportasi")
		}},
		{"merge: an existing transfer candidate is merged from the first step", transfer, []tg1Option{tg1WithMergeCandidate()}, func(h *tg1Harness) {
			h.wantCard("Ini untuk apa?", "Nominal: Rp500.000")
			h.wantButtons("Catat transfer baru", "Abaikan")
			h.tap("review:xfer:merge:0")
			h.wantCard("✅ Tersimpan: Digabung dengan transaksi yang sudah ada · Rp500.000")
			h.wantNoButtons()
			h.wantType("TRANSFER", "CONFIRMED")
			h.wantItem("RESOLVED")
		}},
		{"merge: Catat transfer baru records the transfer", transfer, []tg1Option{tg1WithMergeCandidate()}, func(h *tg1Harness) {
			h.tapLabel("Catat transfer baru")
			h.wantCard("✅ Tersimpan: Transfer baru · Rp500.000")
			h.wantItem("RESOLVED")
		}},
		{"merge: Abaikan dismisses the case", transfer, []tg1Option{tg1WithMergeCandidate()}, func(h *tg1Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: Rp500.000. Tidak dicatat.")
			h.wantItem("RESOLVED")
		}},
		{"incoming: Pemasukan", transfer, []tg1Option{tg1WithTransactionType("INCOME")}, func(h *tg1Harness) {
			h.wantButtons("Pemasukan", "Ke rekening sendiri", "Rumah tangga", "Abaikan")
			h.wantNoButton("Pengeluaran")
			h.wantNoButton("Beli aset")
			h.tapLabel("Pemasukan")
			h.wantCard("✅ Tersimpan: Pemasukan · Rp25.000")
			h.wantNoButtons()
			h.wantType("INCOME", "CONFIRMED")
			h.wantItem("RESOLVED")
		}},
		{"incoming: Ke rekening sendiri", transfer, []tg1Option{tg1WithTransactionType("INCOME")}, func(h *tg1Harness) {
			h.tapLabel("Ke rekening sendiri")
			h.wantCard("✅ Tersimpan: Antar rekening sendiri · Rp25.000")
			h.wantType("TRANSFER", "CONFIRMED")
		}},
		{"incoming: Rumah tangga typed as a reply", transfer, []tg1Option{tg1WithTransactionType("INCOME")}, func(h *tg1Harness) {
			h.reply("rumah tangga")
			h.wantCard("✅ Tersimpan: Antar anggota keluarga · Rp25.000")
			h.wantType("TRANSFER", "CONFIRMED")
		}},
		{"income check: Benar confirms the income", "AMBIGUOUS_CATEGORY", []tg1Option{tg1WithTransactionType("INCOME")}, func(h *tg1Harness) {
			h.wantCard("Pemasukan ini perlu dicek.")
			h.wantButtons("Benar", "Ubah", "Abaikan")
			h.tapLabel("Benar")
			h.wantCard("✅ Tersimpan: Pemasukan · Rp25.000")
			h.wantType("INCOME", "CONFIRMED")
		}},
		{"income check: Ubah then Rumah tangga", "AMBIGUOUS_CATEGORY", []tg1Option{tg1WithTransactionType("INCOME")}, func(h *tg1Harness) {
			h.tapLabel("Ubah")
			h.wantCard("Ini untuk apa?")
			h.wantButtons("Pemasukan", "Ke rekening sendiri", "Rumah tangga")
			h.tapLabel("Rumah tangga")
			h.wantCard("✅ Tersimpan: Antar anggota keluarga · Rp25.000")
			h.wantType("TRANSFER", "CONFIRMED")
		}},
		{"a merchant card: Beli aset goes through the engine to an account", "UNKNOWN_MERCHANT", []tg1Option{tg1WithAssetAccounts("Emas", "Reksa Contoh")}, func(h *tg1Harness) {
			h.wantButtons("Beli aset", "Abaikan")
			h.tapLabel("Beli aset")
			h.wantCard("Beli aset ke akun mana?", "Nominal: Rp25.000")
			h.wantButtons("Emas", "Reksa Contoh", "Kembali")
			h.tapLabel("Emas")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
			h.wantItem("RESOLVED")
			h.wantModelCalls(0)
		}},
		{"a merchant card: Kembali from the account step returns to the merchant question", "UNKNOWN_MERCHANT", []tg1Option{tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.tapLabel("Kembali")
			h.wantCard("Ini bayar ke mana?")
			h.reply("Warung Contoh")
			h.wantCard("✅ Warung Contoh disimpan. Masuk kategori apa?")
		}},
		{"a category card: Beli aset typed as the exact account name", "AMBIGUOUS_CATEGORY", []tg1Option{tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.reply("Emas")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantType("TRANSFER", "CONFIRMED")
		}},
		{"asset accounts are paged in place and a page two pick lands", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Akun 01", "Akun 02", "Akun 03", "Akun 04", "Akun 05", "Akun 06", "Akun 07", "Akun 08", "Akun 09", "Akun 10")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			before, _, _ := h.current()
			h.wantButtons("Akun 08", "Berikutnya")
			h.wantNoButton("Akun 09")
			h.tapLabel("Berikutnya")
			after, _, _ := h.current()
			if before != after {
				tg1ContractFail("paging moved the card from message %d to %d", before, after)
			}
			h.wantCard("(halaman 2)")
			h.wantButtons("Akun 09", "Akun 10", "Sebelumnya", "Kembali")
			h.tapLabel("Akun 10")
			h.wantCard("✅ Tersimpan: Beli aset · Akun 10 · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Akun 10")
		}},
		{"an account on page two typed by name lands", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Akun 01", "Akun 02", "Akun 03", "Akun 04", "Akun 05", "Akun 06", "Akun 07", "Akun 08", "Akun 09", "Akun 10")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.reply("akun 10")
			h.wantCard("✅ Tersimpan: Beli aset · Akun 10 · Rp25.000")
		}},
		{"an account on page two typed plainly finishes the card", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Akun 01", "Akun 02", "Akun 03", "Akun 04", "Akun 05", "Akun 06", "Akun 07", "Akun 08", "Akun 09", "Akun 10 dengan nama yang sangat panjang sekali")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.wantNoButton("Akun 10 dengan nama yang sangat panjang sekali")
			h.plain("akun 10 dengan nama yang sangat panjang sekali")
			h.wantCard("✅ Tersimpan: Beli aset · Akun 10 dengan nama yang sangat panjang sekali · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Akun 10 dengan nama yang sangat panjang sekali")
			h.wantAssistantCalls(0)
		}},
		{"an institution typed plainly is not an exact name and goes to the assistant", transfer, []tg1Option{unclassified, tg1WithAssetAccountAt("Emas", "Antam")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.chat("antam")
			h.wantAssistantCalls(1)
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"an account name typed plainly while two account steps wait asks which card and saves nothing", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			var second string
			tg1Must(h.f.pool.QueryRow(h.ctx, `INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,created_by_user_id) VALUES($1,'UNCLASSIFIED','NEEDS_REVIEW',40000,'IDR',now(),$2) RETURNING id`, h.f.householdID, h.f.userID).Scan(&second))
			tx, err := h.f.pool.Begin(h.ctx)
			tg1Must(err)
			tg1Must(EnqueueReviewRequest(h.ctx, tx, second, transfer, h.f.chatID, 0, "Nominal: Rp40.000"))
			tg1Must(tx.Commit(h.ctx))
			h.deliver()
			var secondReview string
			var secondMessage int64
			tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT r.id::text,rr.telegram_message_id FROM review_request r JOIN review_request_recipient rr ON rr.review_request_id=r.id WHERE r.transaction_id=$1 AND rr.telegram_chat_id=$2`, second, h.f.chatID).Scan(&secondReview, &secondMessage))
			h.tapOn(h.f.chatID, secondMessage, h.texts[secondMessage], "review:asset")
			h.chat("Emas")
			h.wantAssistantCalls(0)
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
			var status string
			tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT status FROM transaction WHERE id=$1`, second).Scan(&status))
			if status != "NEEDS_REVIEW" {
				tg1ContractFail("the second card was answered: %s", status)
			}
			h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text' LIKE 'Ada beberapa kartu%' AND (payload_json->>'chat_id')::bigint=$1`, 1, h.f.chatID)
		}},
		{"investment accounts are paged by position", transfer, []tg1Option{unclassified, tg1WithInvestmentAccounts("Dana 01", "Dana 02", "Dana 03", "Dana 04", "Dana 05", "Dana 06", "Dana 07", "Dana 08", "Dana 09")}, func(h *tg1Harness) {
			h.tapLabel("Investasi")
			h.tapLabel("Berikutnya")
			h.wantCard("(halaman 2)")
			h.tapLabel("Dana 09")
			h.wantCard("✅ Tersimpan: Investasi · Dana 09 · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "INVESTMENT_CONTRIBUTION", "Dana 09")
		}},
		{"a savings transfer with a stale account points to the app instead of a dead end", transfer, []tg1Option{tg1WithTransactionType("TRANSFER")}, func(h *tg1Harness) {
			h.wantCard("Ini untuk apa?", "Kotak Tinjauan")
			h.wantButtons("Abaikan")
			h.wantNoButton("Beli aset")
		}},
		{"Investasi with one linked account finishes without a question", transfer, []tg1Option{unclassified, tg1WithInvestmentAccounts("Reksa Contoh", "Dana Contoh")}, func(h *tg1Harness) {
			var account string
			tg1Must(h.f.pool.QueryRow(h.ctx, `SELECT id FROM wealth_account WHERE household_id=$1 AND name='Dana Contoh'`, h.f.householdID).Scan(&account))
			h.exec(`UPDATE transaction SET counterparty_name='RDN contoh' WHERE id=$1`, h.txID)
			h.exec(`INSERT INTO known_account(household_id,user_id,institution,display_name,match_hint,relationship,wealth_account_id) VALUES($1,$2,'Contoh','Rekening investasi','rdn contoh','INVESTMENT_ACCOUNT',$3)`, h.f.householdID, h.f.userID, account)
			h.tapLabel("Investasi")
			h.wantCard("✅ Tersimpan: Investasi · Dana Contoh · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "INVESTMENT_CONTRIBUTION", "Dana Contoh")
		}},
		{"an account deactivated after the buttons were shown is refused", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.exec(`UPDATE wealth_account SET active=false WHERE household_id=$1`, h.f.householdID)
			h.tapLabel("Emas")
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Belum ada akun aset yang aktif")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"a typed name that fits two accounts asks again instead of guessing", transfer, []tg1Option{unclassified, tg1WithAssetAccountAt("Emas A", "Antam"), tg1WithAssetAccountAt("Emas B", "Antam")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.reply("antam")
			h.wantCard("Aku belum menemukan satu akun yang cocok", "Beli aset ke akun mana?")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"answering on one phone updates then closes the other member's copy", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas"), tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, _, _ := h.card(h.chatB)
			if messageB == 0 {
				tg1ContractFail("the second member never received the card")
			}
			h.tapLabel("Beli aset")
			if text := h.texts[messageB]; !strings.Contains(text, "Beli aset ke akun mana?") {
				tg1ContractFail("the other member's copy still shows the old step: %q", text)
			}
			h.tapLabel("Emas")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
		{"a button from an older copy never records a different account", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			_, _, buttons := h.current()
			var old string
			for _, button := range buttons {
				if strings.HasPrefix(button, "Emas|") {
					old = strings.TrimPrefix(button, "Emas|")
				}
			}
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Aaa Lain','ASSET','GOLD','OTHER')`, h.f.householdID)
			h.tap("review:acctpage:0")
			h.wantButtons("Aaa Lain", "Emas")
			h.tap(old)
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Beli aset ke akun mana?")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
		{"an account typed by name after the list changed still lands", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Aaa Lain','ASSET','GOLD','OTHER')`, h.f.householdID)
			h.reply("Emas")
			h.wantCard("✅ Tersimpan: Beli aset · Emas · Rp25.000")
			h.wantTransfer("TRANSFER", "CONFIRMED", "ASSET_PURCHASE", "Emas")
		}},
		{"a stale account tap is answered with the step, not guessed", transfer, []tg1Option{unclassified, tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.tapLabel("Beli aset")
			h.tap("review:acct:7")
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Beli aset ke akun mana?")
			h.wantType("UNCLASSIFIED", "NEEDS_REVIEW")
		}},
	}
}

func tg1SalaryRows() []tg1Row {
	const held, first = "PAYSLIP_CONFIRMATION", "MISSING_PAY_DATE"
	return []tg1Row{
		{"held payslip: facts, the held reason and the buttons in contract order", held, nil, func(h *tg1Harness) {
			h.wantCard("Slip gaji ini dicatat sebagai apa?", "Pemberi kerja: PT Contoh", "Gaji bersih: Rp8.500.000", "Periode: Sep 2026",
				"Alasan: Gaji kotor, tunjangan, dan potongan di slip tidak cocok dengan gaji bersih.")
			h.wantButtonLabels("Catat sebagai gaji", "Pemasukan biasa", "Abaikan")
			h.tapLabel("Catat sebagai gaji")
			h.wantCard(tg1PayslipDonePrefix)
			h.wantNoButtons()
			h.wantSalary("CONFIRMED", "8500000", "", 1)
			h.wantResolution("HOUSEHOLD_POLICY")
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"held payslip: a slip from an employer that is not the primary source records salary without claiming a cycle", held, []tg1Option{tg1WithOtherPrimaryEmployer()}, func(h *tg1Harness) {
			h.tapLabel("Catat sebagai gaji")
			h.wantCard("✅ Tersimpan: Gaji · Rp8.500.000")
			if _, text, _ := h.current(); strings.Contains(text, "Siklus baru") {
				tg1ContractFail("a cycle was claimed for a non-primary source: %q", text)
			}
			h.wantSalary("CONFIRMED", "8500000", "", 1)
			h.wantJobs(`SELECT count(*) FROM job WHERE type='GENERATE_CYCLE_RESIDUAL_REVIEW' AND payload_json->>'household_id'=$1`, 0, h.f.householdID)
		}},
		{"held payslip: Pemasukan biasa records plain income", held, nil, func(h *tg1Harness) {
			h.tapLabel("Pemasukan biasa")
			h.wantCard("✅ Tersimpan: Pemasukan biasa · Rp8.500.000")
			h.wantNoButtons()
			h.wantSalary("CONFIRMED", "8500000", "", 1)
			h.wantResolution("ORDINARY_INCOME")
		}},
		{"held payslip: Abaikan records nothing", held, nil, func(h *tg1Harness) {
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: PT Contoh · Rp8.500.000. Tidak dicatat.")
			h.wantNoButtons()
			h.wantSalary("", "", "", 0)
			h.wantResolution("IGNORE")
		}},
		{"held payslip: an exact label typed as a reply is the tap", held, nil, func(h *tg1Harness) {
			h.reply("  PEMASUKAN biasa ")
			h.wantCard("✅ Tersimpan: Pemasukan biasa · Rp8.500.000")
			h.wantSalary("CONFIRMED", "8500000", "", 1)
			h.wantAnswered("LABEL_TEXT")
			h.wantModelCalls(0)
		}},
		{"held payslip: an exact label typed plainly is the tap", held, nil, func(h *tg1Harness) {
			h.plain("catat sebagai gaji")
			h.wantCard(tg1PayslipDonePrefix)
			h.wantAnswered("LABEL_TEXT")
		}},
		{"held payslip: an exact label thread-replied is the tap", held, nil, func(h *tg1Harness) {
			h.threadReply("Pemasukan biasa")
			h.wantCard("✅ Tersimpan: Pemasukan biasa · Rp8.500.000")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"held payslip: ya and oke re-show the card and record nothing", held, nil, func(h *tg1Harness) {
			h.reply("ya")
			h.wantCard("Maaf, aku belum menangkap itu.", "Slip gaji ini dicatat sebagai apa?")
			h.wantButtons("Catat sebagai gaji", "Pemasukan biasa", "Abaikan")
			h.plain("oke")
			h.wantCard("Maaf, aku belum menangkap itu.", "Slip gaji ini dicatat sebagai apa?")
			h.threadReply("ya")
			h.wantCard("Maaf, aku belum menangkap itu.", "Slip gaji ini dicatat sebagai apa?")
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
			h.wantAssistantCalls(0)
			h.wantModelCalls(0)
		}},
		{"held payslip: a question with a question mark goes to the assistant", held, nil, func(h *tg1Harness) {
			messageID, text, _ := h.current()
			h.question(messageID, "kenapa slip ini ditahan?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
		}},
		{"held payslip: untargeted chat is not swallowed", held, nil, func(h *tg1Harness) {
			messageID, text, _ := h.current()
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantItemActive()
		}},
		{"held payslip: a tap from a finished card's older copy records nothing twice", held, []tg1Option{tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Pemasukan biasa")
			h.tapLabel("Pemasukan biasa")
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantSalary("CONFIRMED", "8500000", "", 1)
			h.wantResolution("ORDINARY_INCOME")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
		{"first payslip without a date: choice, then the date step on the same card, Kemarin finishes", first, nil, func(h *tg1Harness) {
			h.wantCard("Slip gaji ini dicatat sebagai apa?", "Alasan: Tanggal pembayaran tidak ada dan jenis gaji pertama perlu dipilih.")
			h.wantNoButton("Catat sebagai gaji")
			before, _, _ := h.current()
			h.tapLabel("Gaji utama")
			after, _, _ := h.current()
			if before != after {
				tg1ContractFail("the date step moved the card from message %d to %d", before, after)
			}
			h.wantCard("✅ Jenis gaji disimpan.", "Tanggal pembayarannya kapan?")
			h.wantButtons("Hari ini", "Kemarin", "Tanggal lain", "Abaikan")
			h.wantSalary("", "", "", 0)
			h.tapLabel("Kemarin")
			label, monthDay := tg1YesterdayLabel()
			h.wantCard(tg1PayslipDonePrefix + label + ".")
			h.wantNoButtons()
			h.wantSalary("CONFIRMED", "8500000", monthDay, 1)
			h.wantResolution("SET_PAY_DATE")
			h.wantModelCalls(0)
		}},
		{"first payslip without a date: a typed 1/1 is the pay date", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			h.reply("1/1")
			h.wantCard(tg1PayslipDonePrefix + "1 Jan.")
			h.wantSalary("CONFIRMED", "8500000", "01-01", 1)
			h.wantAnswered("TAP", "REPLY")
			h.wantModelCalls(0)
		}},
		{"first payslip without a date: the date as a thread reply", first, nil, func(h *tg1Harness) {
			h.tapLabel("Pemasukan biasa")
			h.threadReply("1/1")
			h.wantCard("✅ Tersimpan: Pemasukan biasa · Rp8.500.000")
			h.wantSalary("CONFIRMED", "8500000", "01-01", 1)
			h.wantAnswered("TAP", "THREAD_REPLY")
		}},
		{"first payslip without a date: a future date is refused and the step is shown again", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			h.reply("25/12/2099")
			h.wantCard("Tanggal itu belum terjadi.", "Tanggal pembayarannya kapan?")
			h.wantButtons("Hari ini", "Kemarin", "Tanggal lain")
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
			h.plain("25/12/2099")
			h.wantCard("Tanggal itu belum terjadi.", "Tanggal pembayarannya kapan?")
			h.wantSalary("", "", "", 0)
		}},
		{"first payslip without a date: a year-less date in the next days is refused, never moved to last year", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			tomorrow := time.Now().In(jakartaLocation()).AddDate(0, 0, 1)
			h.reply(tomorrow.Format("2") + " " + strings.ToLower(tg1Months[tomorrow.Month()-1]))
			h.wantCard("Tanggal itu belum terjadi.", "Tanggal pembayarannya kapan?")
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
		}},
		{"first payslip without a date: a pay date older than the window is refused", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			h.reply("1/1/2020")
			h.wantCard("Tanggal itu terlalu lama untuk slip ini.", "Tanggal pembayarannya kapan?")
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
		}},
		{"first payslip without a date: Tanggal lain keeps the card and asks for the date", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			before, _, _ := h.current()
			h.tapLabel("Tanggal lain")
			after, _, _ := h.current()
			if before != after {
				tg1ContractFail("Tanggal lain moved the card from message %d to %d", before, after)
			}
			h.wantCard("Ketik tanggalnya, misalnya 3 Okt atau 25/9.")
			h.wantButtons("Hari ini", "Kemarin")
			h.wantSalary("", "", "", 0)
		}},
		{"first payslip without a date: ya on the date step shows it again", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			h.reply("ya")
			h.wantCard("Maaf, aku belum menangkap itu.", "Tanggal pembayarannya kapan?")
			h.plain("oke")
			h.wantCard("Maaf, aku belum menangkap itu.", "Tanggal pembayarannya kapan?")
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
		}},
		{"first payslip without a date: an older choice button never records a second choice", first, nil, func(h *tg1Harness) {
			data := h.buttonData("Gaji utama")
			h.tapLabel("Gaji utama")
			h.tap(data)
			h.wantCard("Pilihan itu tidak berlaku untuk slip ini.", "Tanggal pembayarannya kapan?")
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
		}},
		{"first payslip without a date: Abaikan on the date step records nothing", first, nil, func(h *tg1Harness) {
			h.tapLabel("Gaji utama")
			h.tapLabel("Abaikan")
			h.wantCard("🗑️ Diabaikan: PT Contoh · Rp8.500.000. Tidak dicatat.")
			h.wantSalary("", "", "", 0)
			h.wantResolution("IGNORE")
		}},
		{"first payslip without a date: the other member's copy follows the card and closes", first, []tg1Option{tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, _, _ := h.card(h.chatB)
			h.tapLabel("Gaji utama")
			if text := h.texts[messageB]; !strings.Contains(text, "Tanggal pembayarannya kapan?") {
				tg1ContractFail("the other member's copy still shows the old step: %q", text)
			}
			h.tapLabel("Hari ini")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
		}},
		{"pay date only: the date step is first and Hari ini finishes it", first, []tg1Option{tg1WithPrimarySalary()}, func(h *tg1Harness) {
			h.wantCard("Tanggal pembayarannya kapan?", "Alasan: Tanggal pembayaran tidak tertulis di bukti.", "Gaji bersih: Rp8.500.000")
			h.wantButtons("Hari ini", "Kemarin", "Tanggal lain", "Abaikan")
			h.tapLabel("Hari ini")
			h.wantCard(tg1PayslipDonePrefix)
			h.wantSalary("CONFIRMED", "8500000", time.Now().In(jakartaLocation()).Format("01-02"), 1)
			h.wantResolution("SET_PAY_DATE")
		}},
		{"pay date only: a plain date binds to the single waiting date card", first, []tg1Option{tg1WithPrimarySalary()}, func(h *tg1Harness) {
			h.plain("1/1")
			h.wantCard(tg1PayslipDonePrefix + "1 Jan.")
			h.wantSalary("CONFIRMED", "8500000", "01-01", 1)
			h.wantAnswered("PLAIN")
			h.wantAssistantCalls(0)
		}},
		{"pay date only: a plain date with two date cards waiting asks which and records nothing", first, []tg1Option{tg1WithPrimarySalary()}, func(h *tg1Harness) {
			secondItem, _ := h.seedPayslip("second")
			first := h.reviewID
			h.project(secondItem)
			h.reviewID = first
			h.chat("1/1")
			h.wantAssistantCalls(0)
			h.wantSalary("", "", "", 0)
			h.wantJobs(`SELECT count(*) FROM job WHERE type='SEND_TELEGRAM_MESSAGE' AND payload_json->>'text' LIKE 'Ada beberapa kartu%' AND (payload_json->>'chat_id')::bigint=$1`, 1, h.f.chatID)
		}},
		{"pay date only: a question goes to the assistant", first, []tg1Option{tg1WithPrimarySalary()}, func(h *tg1Harness) {
			h.chat("tanggal gajian itu kapan ya?")
			h.wantAssistantCalls(1)
			h.wantSalary("", "", "", 0)
			h.wantItemActive()
		}},
	}
}

func tg1CycleRows() []tg1Row {
	const held, first = "PAYSLIP_CONFIRMATION", "MISSING_PAY_DATE"
	const cycle = "CYCLE_RESIDUAL_ALLOCATION"
	both := tg1WithSavingsAccounts("Tabungan Contoh")
	return []tg1Row{
		{"the leftover card asks where to put it and offers only savings and investment accounts", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh"), tg1WithAssetAccounts("Emas")}, func(h *tg1Harness) {
			h.wantCard("Sisa siklus 25 Agu–24 Sep: Rp1.200.000. Mau dialokasikan ke mana?", "Alasan: Alokasi sisa saldo adalah keputusan keluarga, jadi tidak ditebak.")
			h.wantButtonLabels("Reksa Contoh", "Tabungan Contoh", "Bagi ke beberapa akun", "Biarkan saja", "Ada transaksi belum tercatat")
			h.wantModelCalls(0)
		}},
		{"a tapped account takes the whole leftover", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Tabungan Contoh")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke Tabungan Contoh.")
			h.wantNoButtons()
			h.wantAllocations("Tabungan Contoh 1200000")
			h.wantResolution("ALLOCATE_RETAINED_BALANCE")
			h.wantModelCalls(0)
			h.wantAnswered("TAP")
		}},
		{"an account name typed as a reply takes the whole leftover", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.reply("  TABUNGAN contoh ")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke Tabungan Contoh.")
			h.wantAllocations("Tabungan Contoh 1200000")
			h.wantAnswered("LABEL_TEXT")
			h.wantModelCalls(0)
		}},
		{"an account name typed plainly takes the whole leftover", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.plain("reksa contoh")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke Reksa Contoh.")
			h.wantAllocations("Reksa Contoh 1200000")
			h.wantAssistantCalls(0)
		}},
		{"an account name thread-replied takes the whole leftover", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.threadReply("Reksa Contoh")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke Reksa Contoh.")
			h.wantAllocations("Reksa Contoh 1200000")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"ya typed or replied to the leftover card shows it again and records nothing", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.reply("ya")
			h.wantCard("Maaf, aku belum menangkap itu.", "Mau dialokasikan ke mana?")
			h.wantButtons("Tabungan Contoh", "Bagi ke beberapa akun", "Biarkan saja", "Ada transaksi belum tercatat")
			h.plain("ya")
			h.wantCard("Maaf, aku belum menangkap itu.", "Mau dialokasikan ke mana?")
			h.wantButtons("Tabungan Contoh", "Biarkan saja")
			h.plain("oke")
			h.wantCard("Mau dialokasikan ke mana?")
			h.threadReply("alokasikan ke tabungan contoh ya")
			h.wantCard("Mau dialokasikan ke mana?")
			h.wantAllocations()
			h.wantItemActive()
			h.wantAssistantCalls(0)
			h.wantModelCalls(0)
		}},
		{"Biarkan saja typed as text leaves the leftover unallocated", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.reply("biarkan saja")
			h.wantCard("✅ Sisa Rp1.200.000 dibiarkan tidak dialokasikan.")
			h.wantNoButtons()
			h.wantAllocations()
			h.wantResolution("LEAVE_UNALLOCATED")
			h.wantAnswered("LABEL_TEXT")
		}},
		{"a split across two accounts with Semua sisa applies both allocations at once", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			before, _, _ := h.current()
			h.tapLabel("Bagi ke beberapa akun")
			h.wantCard("Bagi sisa Rp1.200.000. Pilih akun pertama.")
			h.wantButtonLabels("Reksa Contoh", "Tabungan Contoh", "Kembali", "Batal")
			h.tapLabel("Tabungan Contoh")
			h.wantCard("Berapa ke Tabungan Contoh? Sisa Rp1.200.000", "500rb")
			h.wantButtonLabels("Semua sisa", "Kembali", "Batal")
			h.reply("500rb")
			h.wantCard("✅ Rp500.000 dialokasikan.", "Tabungan Contoh: Rp500.000", "Sisa Rp700.000 belum dibagi. Pilih akun berikutnya.")
			h.wantButtonLabels("Reksa Contoh", "Kembali", "Batal")
			h.wantAllocations()
			h.tapLabel("Reksa Contoh")
			h.wantCard("Berapa ke Reksa Contoh? Sisa Rp700.000")
			h.tapLabel("Semua sisa")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke 2 akun: Tabungan Contoh Rp500.000, Reksa Contoh Rp700.000.")
			h.wantNoButtons()
			h.wantAllocations("Reksa Contoh 700000", "Tabungan Contoh 500000")
			h.wantResolution("ALLOCATE_RETAINED_BALANCE")
			if after, _, _ := h.current(); after == before {
				tg1ContractFail("a typed amount edited the card instead of sending a fresh one")
			}
			h.wantModelCalls(0)
		}},
		{"a split amount above the remainder or unreadable is refused and the step shown again", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.reply("2jt")
			h.wantCard("Jumlahnya harus lebih dari nol dan tidak lebih dari sisa Rp1.200.000.", "Berapa ke Tabungan Contoh?")
			h.reply("500rb")
			h.tapLabel("Reksa Contoh")
			h.reply("1,5jt")
			h.wantCard("tidak lebih dari sisa Rp700.000.", "Berapa ke Reksa Contoh?")
			h.reply("750000")
			h.wantCard("tidak lebih dari sisa Rp700.000.")
			h.reply("0")
			h.wantCard("Jumlahnya belum terbaca.", "Berapa ke Reksa Contoh?")
			h.reply("ya")
			h.wantCard("Maaf, aku belum menangkap itu.", "Berapa ke Reksa Contoh?")
			h.wantAllocations()
			h.wantItemActive()
			h.reply("700000")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke 2 akun")
			h.wantAllocations("Reksa Contoh 700000", "Tabungan Contoh 500000")
		}},
		{"the last unused account must take the whole remainder", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.reply("500rb")
			h.tapLabel("Reksa Contoh")
			h.reply("100rb")
			h.wantCard("Ini akun terakhir, jadi harus menampung seluruh sisa Rp700.000.", "Berapa ke Reksa Contoh?")
			h.wantAllocations()
			h.tapLabel("Semua sisa")
			h.wantAllocations("Reksa Contoh 700000", "Tabungan Contoh 500000")
		}},
		{"a leftover lowered mid-split restarts the card instead of showing a negative remainder", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.reply("500rb")
			h.exec(`UPDATE cycle_residual_case SET basis_residual_idr=400000 WHERE id=$1`, h.caseID)
			h.tapLabel("Reksa Contoh")
			h.wantCard("Sisa siklus 25 Agu–24 Sep: Rp400.000. Mau dialokasikan ke mana?")
			if _, text, _ := h.current(); strings.Contains(text, "-Rp") {
				tg1ContractFail("a negative remainder was shown: %q", text)
			}
			h.wantButtons("Tabungan Contoh", "Bagi ke beberapa akun", "Biarkan saja")
			h.wantAllocations()
			h.wantItemActive()
		}},
		{"a split can take more than a hundred million from a large leftover", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh"), tg1WithLargeLeftover()}, func(h *tg1Harness) {
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.reply("120jt")
			h.wantCard("✅ Rp120.000.000 dialokasikan.", "Sisa Rp30.000.000 belum dibagi.")
			h.tapLabel("Reksa Contoh")
			h.reply("30.000.000")
			h.wantCard("✅ Sisa Rp150.000.000 dialokasikan ke 2 akun")
			h.wantAllocations("Reksa Contoh 30000000", "Tabungan Contoh 120000000")
		}},
		{"Batal mid-split clears it and returns to the first step", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			before, _, _ := h.current()
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.reply("500rb")
			h.tapLabel("Batal")
			h.wantCard("Mau dialokasikan ke mana?")
			h.wantButtons("Tabungan Contoh", "Reksa Contoh", "Bagi ke beberapa akun")
			h.wantAllocations()
			h.wantItemActive()
			if after, _, _ := h.current(); after == before {
				tg1ContractFail("the reply did not produce a fresh card")
			}
			h.tapLabel("Reksa Contoh")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke Reksa Contoh.")
			h.wantAllocations("Reksa Contoh 1200000")
		}},
		{"Kembali goes back one step at a time", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.tapLabel("Kembali")
			h.wantCard("Bagi sisa Rp1.200.000. Pilih akun pertama.")
			h.wantButtons("Tabungan Contoh", "Reksa Contoh")
			h.tapLabel("Tabungan Contoh")
			h.reply("500rb")
			h.tapLabel("Kembali")
			h.wantCard("Berapa ke Tabungan Contoh? Sisa Rp1.200.000")
			h.tapLabel("Kembali")
			h.tapLabel("Kembali")
			h.wantCard("Mau dialokasikan ke mana?")
			h.wantButtons("Bagi ke beberapa akun", "Biarkan saja")
			h.wantAllocations()
		}},
		{"Ada transaksi belum tercatat resolves the card and the next plain message is ordinary chat", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Ada transaksi belum tercatat")
			h.wantCard("Ketik transaksi yang belum tercatat, misalnya “makan 25rb kemarin”. Sisa siklus akan dihitung ulang.")
			h.wantNoButtons()
			h.wantAllocations()
			h.wantResolution("TRANSACTION_MISSING")
			h.chat("makan 25rb kemarin")
			h.wantAssistantCalls(1)
		}},
		{"a question about the leftover goes to the assistant", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			messageID, text, _ := h.current()
			h.question(messageID, "sisa ini maksudnya apa?")
			h.wantAssistantCalls(1)
			if after, afterText, _ := h.current(); after != messageID || afterText != text {
				tg1ContractFail("the card changed: %d %q", after, afterText)
			}
			h.wantAllocations()
			h.wantItemActive()
		}},
		{"untargeted chat is not swallowed by the leftover card", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.chat("berapa pengeluaranku minggu ini?")
			h.wantAssistantCalls(1)
			h.wantAllocations()
			h.wantItemActive()
		}},
		{"a button from an older copy of the account list is refused", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			old := h.buttonData("Tabungan Contoh")
			h.exec(`INSERT INTO wealth_account(household_id,name,side,wealth_type,usage_role) VALUES($1,'Aaa Lain','ASSET','DEPOSIT','SAVINGS')`, h.f.householdID)
			h.tap("review:cycpage:0")
			h.wantButtons("Aaa Lain", "Tabungan Contoh")
			h.tap(old)
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Mau dialokasikan ke mana?")
			h.wantAllocations()
			h.wantItemActive()
		}},
		{"an account deactivated after the buttons were shown is refused", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			data := h.buttonData("Tabungan Contoh")
			h.exec(`UPDATE wealth_account SET active=false WHERE household_id=$1 AND name='Tabungan Contoh'`, h.f.householdID)
			h.tap(data)
			h.wantCard("Pilihan itu sudah tidak berlaku.", "Mau dialokasikan ke mana?")
			h.wantNoButton("Tabungan Contoh")
			h.wantAllocations()
		}},
		{"a recomputed leftover shows the new amount and never applies the stale one", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',200000,'2026-09-02T12:00:00+07:00',now())`, h.f.householdID)
			h.tapLabel("Tabungan Contoh")
			h.wantCard("Sisa siklusnya berubah.", "Sisa siklus 25 Agu–24 Sep: Rp1.000.000.")
			h.wantButtons("Tabungan Contoh", "Reksa Contoh", "Biarkan saja")
			h.wantAllocations()
			h.wantItemActive()
			h.tapLabel("Tabungan Contoh")
			h.wantCard("✅ Sisa Rp1.000.000 dialokasikan ke Tabungan Contoh.")
			h.wantAllocations("Tabungan Contoh 1000000")
		}},
		{"a leftover that vanished closes the card without allocating", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',1200000,'2026-09-02T12:00:00+07:00',now())`, h.f.householdID)
			h.tapLabel("Biarkan saja")
			h.wantCard("Sisa siklus ini sudah tidak perlu dialokasikan, jadi kartunya ditutup.")
			h.wantNoButtons()
			h.wantAllocations()
			h.wantItem("RESOLVED")
		}},
		{"a split that went stale restarts instead of applying a mismatched total", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh")}, func(h *tg1Harness) {
			h.tapLabel("Bagi ke beberapa akun")
			h.tapLabel("Tabungan Contoh")
			h.reply("500rb")
			h.tapLabel("Reksa Contoh")
			h.exec(`INSERT INTO transaction(household_id,type,status,amount,transaction_at,confirmed_at) VALUES($1,'EXPENSE','CONFIRMED',200000,'2026-09-02T12:00:00+07:00',now())`, h.f.householdID)
			h.tapLabel("Semua sisa")
			h.wantCard("Sisa siklusnya berubah.", "Rp1.000.000.")
			h.wantAllocations()
			h.wantItemActive()
		}},
		{"with no savings account only the closing choices remain", cycle, nil, func(h *tg1Harness) {
			h.wantCard("Belum ada akun tabungan atau investasi yang aktif")
			h.wantButtonLabels("Biarkan saja", "Ada transaksi belum tercatat")
		}},
		{"accounts are paged in place and a page two pick lands", cycle, []tg1Option{tg1WithSavingsAccounts("Akun 01", "Akun 02", "Akun 03", "Akun 04", "Akun 05", "Akun 06", "Akun 07", "Akun 08", "Akun 09", "Akun 10")}, func(h *tg1Harness) {
			before, _, _ := h.current()
			h.wantNoButton("Akun 09")
			h.tapLabel("Berikutnya")
			after, _, _ := h.current()
			if before != after {
				tg1ContractFail("paging moved the card from message %d to %d", before, after)
			}
			h.wantCard("(halaman 2)")
			h.wantButtons("Akun 09", "Akun 10", "Sebelumnya")
			h.tapLabel("Akun 10")
			h.wantCard("✅ Sisa Rp1.200.000 dialokasikan ke Akun 10.")
			h.wantAllocations("Akun 10 1200000")
		}},
		{"answering on one phone updates then closes the other member's copy", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh"), tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, _, _ := h.card(h.chatB)
			if messageB == 0 {
				tg1ContractFail("the second member never received the card")
			}
			h.tapLabel("Bagi ke beberapa akun")
			if text := h.texts[messageB]; !strings.Contains(text, "Pilih akun pertama.") {
				tg1ContractFail("the other member's copy still shows the old step: %q", text)
			}
			h.tapLabel("Batal")
			h.tapLabel("Tabungan Contoh")
			h.wantJobs(`SELECT count(*) FROM job WHERE type='RETIRE_TELEGRAM_REVIEW_CARD' AND (payload_json->>'chat_id')::bigint=$1 AND (payload_json->>'message_id')::bigint=$2 AND payload_json->>'status'='RESOLVED'`, 1, h.chatB, messageB)
			h.wantAllocations("Tabungan Contoh 1200000")
		}},
		{"a tap from a finished card's older copy allocates nothing twice", cycle, []tg1Option{both, tg1WithInvestmentAccounts("Reksa Contoh"), tg1WithSecondMember()}, func(h *tg1Harness) {
			messageB, textB, _ := h.card(h.chatB)
			data := h.buttonData("Tabungan Contoh")
			h.tapLabel("Tabungan Contoh")
			h.staleTapOn(h.chatB, messageB, textB, data)
			h.wantAllocations("Tabungan Contoh 1200000")
			h.wantResolution("ALLOCATE_RETAINED_BALANCE")
		}},
	}
}
