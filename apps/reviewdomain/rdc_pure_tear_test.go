package reviewdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
)

func rdcInboxCases() []rdcCase {
	var cases []rdcCase
	for _, tt := range []struct {
		name, kind   string
		stored, want []string
		binding      Binding
		notice       bool
	}{
		{"bank email low confidence offers bank facts, never reprocess", "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", []string{"COMPLETE_BANK_FACTS", "IGNORE"}, []string{"COMPLETE_BANK_FACTS", "IGNORE"}, Binding{Subject: SubjectSourceEvent, SourceType: "BANK_EMAIL"}, false},
		{"bank email low confidence legacy row drops reprocess", "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", nil, []string{"IGNORE"}, Binding{Subject: SubjectSourceEvent, SourceType: "BANK_EMAIL"}, true},
		{"document low confidence reprocesses", "DOCUMENT_EXTRACTION_LOW_CONFIDENCE", []string{"REPROCESS_DOCUMENT", "IGNORE"}, []string{"REPROCESS_DOCUMENT", "IGNORE"}, Binding{Subject: SubjectDocument, HasDocument: true}, false},
		{"provider facts are a notice", "FINANCIAL_EMAIL_FACTS", []string{"IGNORE"}, []string{"IGNORE"}, Binding{Subject: SubjectFinancialEmail}, true},
		{"orphaned duplicate is a notice", "POSSIBLE_DUPLICATE", []string{"MERGE_EXISTING", "CONFIRM_REVIEW", "IGNORE"}, []string{"IGNORE"}, Binding{Subject: SubjectTransaction, TransactionStatus: "CONFIRMED"}, true},
		{"open duplicate keeps its stored answers", "POSSIBLE_DUPLICATE", []string{"MERGE_EXISTING", "CONFIRM_REVIEW", "IGNORE"}, []string{"MERGE_EXISTING", "CONFIRM_REVIEW", "IGNORE"}, Binding{Subject: SubjectTransaction, TransactionStatus: "NEEDS_REVIEW"}, false},
		{"unknown merchant open uses stored decision", "UNKNOWN_MERCHANT", []string{"CONFIRM_REVIEW", "IGNORE"}, []string{"CONFIRM_REVIEW", "IGNORE"}, Binding{Subject: SubjectTransaction, TransactionStatus: "NEEDS_REVIEW"}, false},
		{"transfer case without candidates offers a new transfer", "TRANSFER_CLASSIFICATION", []string{"CLASSIFY_TRANSFER", "IGNORE"}, []string{"CONFIRM_NEW_TRANSFER", "IGNORE"}, Binding{Subject: SubjectSourceEvent, HasTransferCase: true}, false},
		{"overflowing financial transfer merges among the ranked set only", "TRANSFER_CLASSIFICATION", []string{"IGNORE"}, []string{"MERGE_EXISTING", "IGNORE"}, Binding{Subject: SubjectFinancialEmail, HasTransferCase: true, TransferCandidates: 14, MergeableTransferCandidates: 10, FinancialTransferCase: true}, false},
		{"source-bound review over an overflowing provider case cannot create new", "TRANSFER_CLASSIFICATION", []string{"IGNORE"}, []string{"MERGE_EXISTING", "IGNORE"}, Binding{Subject: SubjectSourceEvent, HasTransferCase: true, TransferCandidates: 14, MergeableTransferCandidates: 10, FinancialTransferCase: true}, false},
		{"candidates that no merge accepts offer no merge button", "TRANSFER_CLASSIFICATION", []string{"CLASSIFY_TRANSFER", "IGNORE"}, []string{"CONFIRM_NEW_TRANSFER", "IGNORE"}, Binding{Subject: SubjectSourceEvent, HasTransferCase: true, TransferCandidates: 2}, false},
		{"transfer without a case can only be dismissed", "TRANSFER_CLASSIFICATION", []string{"CLASSIFY_TRANSFER", "IGNORE"}, []string{"IGNORE"}, Binding{Subject: SubjectSourceEvent}, true},
		{"legacy transaction date action still answers", "MISSING_TRANSACTION_DATE", []string{"SET_PAY_DATE", "IGNORE"}, []string{"SET_PAY_DATE", "IGNORE"}, Binding{Subject: SubjectTransaction, TransactionStatus: "NEEDS_REVIEW"}, false},
		{"provider-email wealth review keeps its account choice", "WEALTH_OBSERVATION_CONFIRMATION", []string{"SET_WEALTH_ACCOUNT", "IGNORE"}, []string{"SET_WEALTH_ACCOUNT", "IGNORE"}, Binding{Subject: SubjectFinancialEmail, HasWealthObservation: true}, false},
		{"residual is never silently ignored", "CYCLE_RESIDUAL_ALLOCATION", nil, []string{"ALLOCATE_RETAINED_BALANCE", "TRANSACTION_MISSING", "LEAVE_UNALLOCATED"}, Binding{Subject: SubjectCycleResidual}, false},
	} {
		tt := tt
		cases = append(cases, rdcCase{"executable/" + tt.name, func(t *rdcT, _ *rdaApp) {
			got := ExecutableActions(tt.kind, tt.stored, tt.binding)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("actions=%v want %v", got, tt.want)
			}
			if (PresentationFor(got) == PresentationNotice) != tt.notice {
				t.Fatalf("presentation=%s notice=%v", PresentationFor(got), tt.notice)
			}
		}})
	}
	cases = append(cases,
		rdcCase{"no-unexecutable", rdcNoOfferedActionUnexecutable},
		rdcCase{"date-choices", rdcTransactionDateChoices},
		rdcCase{"ledger-matching", rdcLedgerMatching},
		rdcCase{"ledger-race-guard", rdcLedgerRaceGuard},
		rdcCase{"transfer-mergeable", rdcTransferMergeable},
		rdcCase{"telegram-capability", rdcTelegramCapability},
	)
	return cases
}

func rdcNoOfferedActionUnexecutable(t *rdcT, _ *rdaApp) {
	bindings := []Binding{
		{Subject: SubjectTransaction, TransactionStatus: "NEEDS_REVIEW"},
		{Subject: SubjectTransaction, TransactionStatus: "CONFIRMED"},
		{Subject: SubjectFinancialEmail, HasTransferCase: true, TransferCandidates: 3},
		{Subject: SubjectFinancialEmail, HasTransferCase: true, TransferCandidates: 3, MergeableTransferCandidates: 1},
		{Subject: SubjectFinancialEmail},
		{Subject: SubjectProposal},
		{Subject: SubjectSourceEvent, SourceType: "BANK_EMAIL"},
		{Subject: SubjectSourceEvent, SourceType: "TELEGRAM_TEXT", HasTransferCase: true},
		{Subject: SubjectDocument, HasDocument: true},
		{Subject: SubjectWealthObservation},
		{Subject: SubjectCycleResidual},
	}
	for _, kind := range reviewdec.ActiveReasons() {
		preset, _ := reviewdec.Preset(kind, "test", "test")
		for _, b := range bindings {
			for _, stored := range [][]string{nil, preset.AllowedActions} {
				for _, action := range ExecutableActions(kind, stored, b) {
					if !Executable(kind, action, b) {
						t.Fatalf("%s on %+v offers unexecutable %s", kind, b, action)
					}
				}
			}
		}
	}
}

func rdcTransactionDateChoices(t *rdcT, _ *rdaApp) {
	now := time.Date(2026, 11, 5, 18, 0, 0, 0, time.UTC)
	message := time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)
	got := TransactionDateChoices(message, true, now)
	want := []DateChoice{{DateChoiceToday, "Hari ini", "2026-11-06"}, {DateChoiceYesterday, "Kemarin", "2026-11-05"}, {DateChoiceMessageDate, "Tanggal pesan", "2026-11-02"}}
	if !slices.Equal(got, want) {
		t.Fatalf("choices=%v", got)
	}
	if got := TransactionDateChoices(now, true, now); len(got) != 2 {
		t.Fatalf("a message date equal to today is not repeated: %v", got)
	}
	if got := TransactionDateChoices(message, false, now); len(got) != 2 {
		t.Fatalf("a printed (non-fallback) time offers no message date: %v", got)
	}
}

func rdcLedgerMatching(t *rdcT, _ *rdaApp) {
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"Alfamart", "QRIS ALFAMART SUDIRMAN", true},
		{"Indomaret", "indomaret", true},
		{"Kopi", "Kopi Kenangan", false},
		{"Alfamart", "Indomaret", false},
		{"", "Alfamart", false},
	} {
		if got := CompatibleMerchant(tt.a, tt.b); got != tt.want {
			t.Fatalf("CompatibleMerchant(%q,%q)=%v", tt.a, tt.b, got)
		}
	}
	strong := LedgerMatch{ID: "a", Score: LedgerMatchScore(0.5, true)}
	weak := LedgerMatch{ID: "b", Score: LedgerMatchScore(0.5, false)}
	twin := LedgerMatch{ID: "d", Score: LedgerMatchScore(3, true)}
	if got := StrongLedgerMatch([]LedgerMatch{strong, twin}); got != nil {
		t.Fatalf("two compatible same-day matches (%.2f) are ambiguous", twin.Score)
	}
	if got := StrongLedgerMatch([]LedgerMatch{strong, weak}); got == nil {
		t.Fatalf("a merchant-less runner-up (%.2f) does not block a unique strong match", weak.Score)
	}
	far := LedgerMatch{ID: "c", Score: LedgerMatchScore(30, true)}
	if got := StrongLedgerMatch([]LedgerMatch{strong, far}); got == nil || got.ID != "a" {
		t.Fatalf("unique strong match must link: %v", got)
	}
	crowd := []LedgerMatch{strong}
	for i := 0; i < ledgerMatchLimit; i++ {
		crowd = append(crowd, LedgerMatch{ID: fmt.Sprint("w", i), Score: LedgerMatchScore(0.5, false)})
	}
	if got := StrongLedgerMatch(crowd); got != nil {
		t.Fatal("more plausible events than the bound fails closed")
	}
	if got := StrongLedgerMatch([]LedgerMatch{weak}); got != nil {
		t.Fatal("a merchant-less match never links")
	}
}

func rdcLedgerRaceGuard(t *rdcT, _ *rdaApp) {
	decided := map[string]float64{"a": 0.95}
	if !SameLedgerCandidates(decided, []LedgerMatch{{ID: "a", Score: 0.95}}) {
		t.Fatal("an unchanged candidate set is the same decision")
	}
	for name, now := range map[string][]LedgerMatch{
		"new":      {{ID: "a", Score: 0.95}, {ID: "b", Score: 0.7}},
		"changed":  {{ID: "a", Score: 0.7}},
		"vanished": {},
	} {
		if SameLedgerCandidates(decided, now) {
			t.Fatalf("%s candidate set must force a re-decision", name)
		}
	}
}

func rdcTransferMergeable(t *rdcT, _ *rdaApp) {
	ok := TransferMergeCandidate{Type: "TRANSFER", Status: "CONFIRMED", Purpose: "INTERNAL_TRANSFER", SameAccount: true, SameAmount: true, Compatible: true}
	for _, tt := range []struct {
		name, casePurpose string
		edit              func(*TransferMergeCandidate)
		want              bool
	}{
		{"classified transfer, case without purpose", "", func(*TransferMergeCandidate) {}, true},
		{"unclassified row, case without purpose", "", func(c *TransferMergeCandidate) { c.Type, c.Purpose = "UNCLASSIFIED", "GENERAL" }, false},
		{"transfer whose purpose is not a transfer purpose", "", func(c *TransferMergeCandidate) { c.Purpose = "GENERAL" }, false},
		{"unclassified row takes the case purpose", "SAVINGS_TRANSFER", func(c *TransferMergeCandidate) { c.Type, c.Purpose = "UNCLASSIFIED", "GENERAL" }, true},
		{"expense is never merged", "INTERNAL_TRANSFER", func(c *TransferMergeCandidate) { c.Type = "EXPENSE" }, false},
		{"other account", "INTERNAL_TRANSFER", func(c *TransferMergeCandidate) { c.SameAccount = false }, false},
		{"other amount", "INTERNAL_TRANSFER", func(c *TransferMergeCandidate) { c.SameAmount = false }, false},
		{"incompatible Wealth target", "", func(c *TransferMergeCandidate) { c.Compatible = false }, false},
		{"voided", "INTERNAL_TRANSFER", func(c *TransferMergeCandidate) { c.Status = "VOIDED" }, false},
	} {
		candidate := ok
		tt.edit(&candidate)
		if got := TransferMergeable(tt.casePurpose, candidate); got != tt.want {
			t.Errorf("%s: mergeable=%v want %v", tt.name, got, tt.want)
		}
	}
}

func rdcTelegramCapability(t *rdcT, _ *rdaApp) {
	got := TelegramCompleteActions()
	for _, action := range []string{
		"CONFIRM_REVIEW", "CLASSIFY_TRANSFER", "ALLOCATE_RETAINED_BALANCE", "LEAVE_UNALLOCATED",
		"TRANSACTION_MISSING", "PRIMARY_SALARY", "ORDINARY_INCOME", "SET_PAY_DATE",
		"COMPLETE_BANK_FACTS", "REPROCESS_DOCUMENT", "SET_FINANCIAL_EMAIL_ENTITIES",
		"MERGE_EXISTING", "CONFIRM_NEW_TRANSFER", "SET_WEALTH_ACCOUNT", "RECORD_ASSET_PURCHASE",
		"OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "INVESTMENT_ACCOUNT", "EXPENSE", "ASSET_PURCHASE",
		"SET_AMOUNT",
	} {
		if !slices.Contains(got, action) {
			t.Fatalf("Telegram capability lost %s: %v", action, got)
		}
	}
	if slices.Contains(got, "IGNORE") {
		t.Fatal("IGNORE is universal and must not be listed as a Telegram-only capability")
	}
}

func rdcPureTextCases() []rdcCase {
	var cases []rdcCase
	cases = append(cases,
		rdcCase{"bank-fact-values", func(t *rdcT, _ *rdaApp) {
			for _, amount := range []string{"-54000", "+54000", "0", "000", "54,000", "999999999999999999999"} {
				if ValidateBankFactValues(amount, "2026-09-23T13:45:00+07:00") == nil {
					t.Fatalf("invalid amount %q accepted", amount)
				}
			}
			if err := ValidateBankFactValues("54000", "2026-09-23T13:45:00+07:00"); err != nil {
				t.Fatal(err)
			}
		}},
		rdcCase{"normalize-alias", func(t *rdcT, _ *rdaApp) {
			ascii := normalizeAlias("Bank BCA")
			if got := normalizeAlias("Ｂａｎｋ　ＢＣＡ"); got != ascii {
				t.Fatalf("full-width alias folded to %q, want %q", got, ascii)
			}
			if got := normalizeAlias("  Bank	BCA  "); got != ascii {
				t.Fatalf("whitespace alias folded to %q, want %q", got, ascii)
			}
			if normalizeAlias("") != "" {
				t.Fatal("empty alias must stay empty")
			}
		}},
		rdcCase{"email-amount", func(t *rdcT, _ *rdaApp) {
			if !EmailAmountSupports("1250000", "Pembayaran Rp1.250.000,00 berhasil", "") {
				t.Fatal("an amount written with thousands separators and decimals must support the extracted amount")
			}
			if EmailAmountSupports("125000000", "Pembayaran Rp1.250.000,00 berhasil") {
				t.Fatal("a 100x model amount must not be supported by the email")
			}
			if !EmailAmountSupports("54000", "Transaksi IDR 54.000") {
				t.Fatal("a currency prefix must not hide the amount")
			}
			if EmailAmountSupports("125000050", "Pembayaran Rp1.250.000,50 berhasil") {
				t.Fatal("a non-zero decimal part must not support a whole IDR amount")
			}
			if EmailAmountSupports("1250000", "Pembayaran Rp1.250.000,50 berhasil") {
				t.Fatal("a non-zero decimal part must not support the integer part")
			}
			if !EmailAmountSupports("1250000", "Pembayaran Rp1.250.000,00 berhasil") {
				t.Fatal("a zero decimal part with an Indonesian separator must support the amount")
			}
			if !EmailAmountSupports("1250000", "Transaksi IDR 1,250,000.00") {
				t.Fatal("an English formatted amount must support the amount")
			}
			if !EmailAmountSupports("50000", "Transaksi Rp50.000") {
				t.Fatal("a three-digit thousand group must not be read as a decimal part")
			}
			if EmailAmountSupports("15", "Transaksi Rp 1.5") {
				t.Fatal("a short non-zero decimal part must not support a whole IDR amount")
			}
		}},
		rdcCase{"email-time", func(t *rdcT, _ *rdaApp) {
			received := time.Date(2026, 9, 7, 23, 35, 0, 0, time.FixedZone("WIB", 7*60*60))
			shifted := time.Date(2026, 9, 7, 23, 30, 0, 0, time.UTC)
			if EmailTimePlausible(shifted, received) {
				t.Fatal("a UTC timestamp from a WIB email must not be plausible")
			}
			if !EmailTimePlausible(received.Add(10*time.Minute), received) {
				t.Fatal("a transaction time within ten minutes of receipt must be plausible")
			}
			if EmailTimePlausible(received.Add(11*time.Minute), received) {
				t.Fatal("a transaction time beyond ten minutes of receipt must not be plausible")
			}
		}},
		rdcCase{"failed-source-copy", func(t *rdcT, _ *rdaApp) {
			for _, sourceType := range []string{"TELEGRAM_TEXT", "TELEGRAM_CALLBACK", "BANK_EMAIL", "SOMETHING_ELSE"} {
				for _, reason := range []string{"INVALID", "TRANSPORT_FAILED", "TIMEOUT", "ERROR", ""} {
					title, description := FailedSourceCopy(sourceType, reason)
					if strings.TrimSpace(title) == "" || strings.TrimSpace(description) == "" {
						t.Fatalf("%s/%s needs a title and description", sourceType, reason)
					}
					if !strings.Contains(description, "tutup tindakan ini") {
						t.Errorf("%s/%s must tell the household to close the action: %q", sourceType, reason, description)
					}
					for _, jargon := range []string{"source_event", "SOURCE_", "FAILED", "payload", "job", "LLM", "household"} {
						if strings.Contains(title+description, jargon) {
							t.Errorf("%s/%s leaks %q into user-facing copy: %q", sourceType, reason, jargon, title+" "+description)
						}
					}
				}
			}
			_, unreadable := FailedSourceCopy("BANK_EMAIL", "INVALID")
			_, provider := FailedSourceCopy("BANK_EMAIL", "TRANSPORT_FAILED")
			if unreadable == provider {
				t.Fatal("an unreadable email and a provider outage need different guidance")
			}
			if !strings.Contains(unreadable, "belum ada transaksi yang dicatat") || !strings.Contains(provider, "belum ada transaksi yang dicatat") {
				t.Fatal("both must say plainly that no transaction was recorded")
			}
		}},
		rdcCase{"source-event-id", func(t *rdcT, _ *rdaApp) {
			for _, id := range []string{"3e647399-1c2d-4a5b-8c9d-0e1f2a3b4c5d", "3E647399-1C2D-4A5B-8C9D-0E1F2A3B4C5D"} {
				if !IsSourceEventID(id) {
					t.Errorf("%q must be accepted", id)
				}
			}
			for _, id := range []string{"", "not-a-uuid", "3e647399", "3e647399-1c2d-4a5b-8c9d-0e1f2a3b4c5d; DROP TABLE job", " 3e647399-1c2d-4a5b-8c9d-0e1f2a3b4c5d"} {
				if IsSourceEventID(id) {
					t.Errorf("%q must be rejected", id)
				}
			}
		}},
		rdcCase{"normalize-payee", func(t *rdcT, _ *rdaApp) {
			cases := []struct {
				name string
				raw  string
				want string
			}{
				{"bank and account tail", "JOHN DOE BANK SYARIAH INDONESIA 1128 5635 31", "JOHN DOE"},
				{"account tail only", "JOHN DOE 1128 5635 31", "JOHN DOE"},
				{"long single account group", "JOHN DOE 1128563531", "JOHN DOE"},
				{"ewallet suffix", "JOHN DOE GOPAY 0812 3456 78", "JOHN DOE"},
				{"plain name", "JOHN DOE", "JOHN DOE"},
				{"institution word without account tail", "SARI PERMATA", "SARI PERMATA"},
				{"institution strip leaves one token", "SARI PERMATA 1234567890", "SARI PERMATA"},
				{"institution strip falls back to account-tail form", "BUDI BCA 1234567890", "BUDI BCA"},
				{"account tail only leaves one token", "SARI 1234567890", "SARI"},
				{"ewallet word without account tail", "TOKO DANA", "TOKO DANA"},
				{"short store number is not an account", "KOPI KENANGAN 7", "KOPI KENANGAN 7"},
				{"digits only", "1128 5635 31", ""},
				{"institution only", "BANK SYARIAH INDONESIA", "BANK SYARIAH INDONESIA"},
				{"case mapping before suffix", "İSTANBUL ŞİRKET BANK MANDIRI 1234567890", "İSTANBUL ŞİRKET"},
				{"sharp s before suffix", "STRAẞE HAUS BANK BCA 1234567890", "STRAẞE HAUS"},
				{"collapses whitespace", "  JOHN   DOE  ", "JOHN DOE"},
			}
			for _, tc := range cases {
				got := NormalizePayeeName(tc.raw)
				if got != tc.want {
					t.Fatalf("%s: NormalizePayeeName(%q)=%q want %q", tc.name, tc.raw, got, tc.want)
				}
				if !utf8.ValidString(got) {
					t.Fatalf("NormalizePayeeName(%q) produced invalid UTF-8: %q", tc.raw, got)
				}
			}
		}},
		rdcCase{"merge-insert-error", func(t *rdcT, _ *rdaApp) {
			other := errors.New("connection reset")
			for _, row := range []struct {
				name string
				err  error
				want error
			}{
				{"source with a salary event", &pgconn.PgError{Code: "23514", ConstraintName: "reconciliation_merge_source_without_salary"}, ErrMergeSourceHasSalary},
				{"voided target", &pgconn.PgError{Code: "23514", ConstraintName: "reconciliation_merge_target_not_voided"}, ErrMergeTargetVoided},
				{"merge cycle", &pgconn.PgError{Code: "23514", ConstraintName: "reconciliation_merge_acyclic"}, ErrMergeCycle},
				{"second active merge of the source", &pgconn.PgError{Code: "23505", ConstraintName: "reconciliation_merge_active_source_unique"}, ErrAlreadyMerged},
				{"unrelated failure", other, other},
			} {
				if got := MergeInsertError(row.err); !errors.Is(got, row.want) {
					t.Fatalf("%s: MergeInsertError = %v, want %v", row.name, got, row.want)
				}
			}
		}},
		rdcCase{"reopened-residuals", func(t *rdcT, _ *rdaApp) {
			for _, tt := range []struct {
				kind               string
				category, fallback bool
				want               []string
			}{
				{"EXPENSE", true, false, nil},
				{"EXPENSE", false, false, []string{"category"}},
				{"EXPENSE", true, true, []string{"transaction_at"}},
				{"INCOME", false, false, nil},
				{"UNCLASSIFIED", false, false, []string{"transfer_relationship"}},
			} {
				if got := reopenedResiduals(tt.kind, tt.category, tt.fallback); !slices.Equal(got, tt.want) {
					t.Errorf("%s category=%v fallback=%v: got %v want %v", tt.kind, tt.category, tt.fallback, got, tt.want)
				}
			}
		}},
		rdcCase{"not-found", func(t *rdcT, _ *rdaApp) {
			if !errors.Is(notFoundAsResolved(pgx.ErrNoRows), ErrAlreadyResolved) {
				t.Fatal("no rows must read as already resolved")
			}
			transient := errors.New("connection reset")
			if got := notFoundAsResolved(transient); !errors.Is(got, transient) || errors.Is(got, ErrAlreadyResolved) {
				t.Fatalf("transient error mapped to %v", got)
			}
		}},
		rdcCase{"format-rupiah", func(t *rdcT, _ *rdaApp) {
			for in, want := range map[string]string{"5000000.90": "5.000.001", "999.5": "1.000", "1250000.49": "1.250.000", "42000": "42.000"} {
				if got := FormatRupiah(in); got != want {
					t.Errorf("FormatRupiah(%s)=%s want %s", in, got, want)
				}
			}
		}},
		rdcCase{"reason-catalog", func(t *rdcT, _ *rdaApp) {
			for _, reason := range reviewdec.ActiveReasons() {
				if got := reviewdec.InboxActions(reason); len(got) == 0 {
					t.Fatalf("%s has no inbox actions", reason)
				}
				projectable := reviewdec.TelegramProjectable(reason)
				actions := reviewdec.TelegramActions(reason)
				if projectable != (actions != nil) {
					t.Fatalf("%s projectable=%v actions=%v", reason, projectable, actions)
				}
				for _, action := range actions {
					if action != "IGNORE" && !slices.Contains(reviewdec.TelegramCompleteActions(), action) {
						t.Fatalf("%s telegram action %s missing from the complete set", reason, action)
					}
				}
			}
			for _, reason := range reviewdec.TelegramReasons() {
				if !reviewdec.TelegramProjectable(reason) {
					t.Fatalf("%s is listed as telegram but not projectable", reason)
				}
			}
			if reviewdec.TelegramActions("NOT_A_REASON") != nil || reviewdec.TelegramProjectable("NOT_A_REASON") {
				t.Fatal("an unknown reason must not be projectable")
			}
			if got := reviewdec.InboxActions("NOT_A_REASON"); !slices.Equal(got, []string{"IGNORE"}) {
				t.Fatalf("unknown reason inbox actions = %v", got)
			}
			if line := reviewdec.WhyLine(reviewdec.Decision{WhyNotAuto: "the screenshot does not show an amount"}); line != "Nominal tidak terlihat di screenshot." {
				t.Fatalf("translated why line = %q", line)
			}
			if line := reviewdec.WhyLine(reviewdec.Decision{WhyNotAuto: "untranslated", ReasonCode: "NOT_A_REASON"}); line != "" {
				t.Fatalf("unknown why line = %q", line)
			}
		}},
		rdcCase{"shared-resolver", func(t *rdcT, _ *rdaApp) {
			for _, required := range []string{
				"status='RESOLVED'",
				"resolved_by_user_id=",
				"resolution_action=",
				"resolution_values=",
				"status IN ('PENDING_SEND','OPEN')",
			} {
				if !strings.Contains(resolveTransactionSQL, required) || !strings.Contains(resolveByIDSQL, required) {
					t.Fatalf("shared resolver completion is missing %q", required)
				}
			}
			if !strings.Contains(resolveTransactionSQL, "RETURNING id") || strings.Contains(resolveTransactionSQL, "LIMIT 1") {
				t.Fatal("transaction completion must resolve every open canonical item")
			}
			if !strings.Contains(resolveRequestSQL, "UPDATE review_request SET status='RESOLVED'") || !strings.Contains(resolveRequestSQL, "transaction_id=$2") {
				t.Fatal("shared resolver must resolve canonical and legacy transaction-linked projections")
			}
			if !strings.Contains(resolveRequestByItemSQL, "review_item_id=ANY($1::uuid[])") || strings.Contains(resolveRequestByItemSQL, "transaction_id") {
				t.Fatal("exact-item resolution must not close sibling transaction projections")
			}
		}},
	)
	return cases
}

func rdcTelegramCallbackCases() []rdcCase {
	return []rdcCase{
		{"pending-revision-grammar", func(t *rdcT, _ *rdaApp) {
			for _, prefix := range []string{"pending:action:yes", "pending:action:no", "pending:batch:yes", "pending:batch:no"} {
				if !ValidTelegramCallback(prefix) {
					t.Errorf("legacy callback must reach the worker's stale-action response: %s", prefix)
				}
				for _, test := range []struct {
					token string
					valid bool
				}{
					{"8a97e069-0278-4f49-9195-fbbfe81fdfd5", true},
					{"", false}, {"1", false}, {"../../admin", false},
					{"8a97e069-0278-4f49-9195-fbbfe81fdfdg", false},
				} {
					data := prefix + ":" + test.token
					if got := ValidTelegramCallback(data); got != test.valid {
						t.Errorf("callback %q accepted=%v, want %v", data, got, test.valid)
					}
				}
			}
		}},
		{"samples-valid-unsafe-rejected", func(t *rdcT, _ *rdaApp) {
			for _, sample := range TelegramCallbackSamples() {
				if !ValidTelegramCallback(sample) {
					t.Errorf("sample %q was rejected", sample)
				}
			}
			for _, data := range []string{
				"", "review:", "pending:", "review:cat:", "review:cat:../../admin", "review:catpage:-1", "review:catpage:99999",
				"review:fepage:", "review:fepage:1x", "review:bankpage:", "review:bankpage:-1", "review:duppage:", "review:duppage:x", "review:investpage:", "review:investpage:99999", "review:dup:merge:", "review:dup:merge:-1", "review:dup:merge:one",
				"review:fe:account:", "review:fe:wealth:a/b", "review:invest:", "review:bank:id with space",
				"review:salary:", "review:salary:other", "review:quality:", "review:dup:", "review:dup:other",
				"pending:action", "pending:action:maybe", "pending:batch:yes:1", "admin:delete", "REVIEW:IGNORE",
			} {
				if ValidTelegramCallback(data) {
					t.Errorf("unsafe callback %q was accepted", data)
				}
			}
			long := "review:cat:" + string(make([]byte, 0))
			for len(long) <= 64 {
				long += "a"
			}
			if ValidTelegramCallback(long) {
				t.Errorf("callback over Telegram's 64-byte limit was accepted: %d bytes", len(long))
			}
		}},
		{"stamped-account-callbacks", func(t *rdcT, _ *rdaApp) {
			for _, data := range []string{"review:acct:10003", "review:invest:10003", "review:cyc:10003", "review:cyc:123456003"} {
				if !ValidTelegramCallback(data) {
					t.Errorf("stamped account callback %q was rejected", data)
				}
			}
			if ValidTelegramCallback("review:cyc:") || ValidTelegramCallback("review:cyc:../x") {
				t.Error("malformed account callback was accepted")
			}
		}},
	}
}

func init() {
	RegisterTear(rdcCaseDef("rdc-inbox", rdcInboxCases(), 20, 12))
	RegisterTear(rdcCaseDef("rdc-pure-text", rdcPureTextCases(), 20, 12))
	RegisterTear(rdcCaseDef("rdc-telegram-callback", rdcTelegramCallbackCases(), 4, 10))
}
