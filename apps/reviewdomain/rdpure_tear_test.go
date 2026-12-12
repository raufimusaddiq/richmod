package reviewdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/reviewdec"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(rdpDef(), rdaDef())
}

func rdpDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-pure",
			Description: "pure helpers: ledger match, merchant, amounts, callbacks, inbox binding, copy",
			MaxSteps:    12,
			Hosts:       []string{"app"},
		},
		Open:  func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close: func(any) error { return nil },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("ledger-strong", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("ledger-strong")},
					tearhost.GenField{Name: "hours", Gen: tearhost.GInt(0, 48)},
					tearhost.GenField{Name: "merchant", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "runner", Gen: tearhost.GInt(0, 2)},
					tearhost.GenField{Name: "crowd", Gen: tearhost.GInt(0, 1)},
				), 1),
				tearhost.Generated("merchant-pair", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("merchant-pair")},
					tearhost.GenField{Name: "left", Gen: tearhost.GElement("Alfamart", "QRIS ALFAMART SUDIRMAN", "Indomaret", "Kopi", "Kopi Kenangan", "", "TOKO DANA", "SARI PERMATA")},
					tearhost.GenField{Name: "right", Gen: tearhost.GElement("Alfamart", "QRIS ALFAMART SUDIRMAN", "Indomaret", "Kopi", "Kopi Kenangan", "", "TOKO DANA", "SARI PERMATA")},
				), 1),
				tearhost.Generated("merchant-normalize", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("merchant-normalize")},
					tearhost.GenField{Name: "raw", Gen: tearhost.GElement("JOHN DOE BANK SYARIAH INDONESIA 1128 5635 31", "JOHN DOE 1128 5635 31", "JOHN DOE 1128563531", "JOHN DOE GOPAY 0812 3456 78", "JOHN DOE", "SARI PERMATA", "SARI PERMATA 1234567890", "BUDI BCA 1234567890", "SARI 1234567890", "TOKO DANA", "KOPI KENANGAN 7", "1128 5635 31", "BANK SYARIAH INDONESIA", "  JOHN   DOE  ")},
				), 1),
				tearhost.Generated("amount-support", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("amount-support")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement("1250000", "125000000", "54000", "125000050", "50000", "15", "0", "1000")},
					tearhost.GenField{Name: "text", Gen: tearhost.GElement("Pembayaran Rp1.250.000,00 berhasil", "Pembayaran Rp1.250.000,50 berhasil", "Transaksi IDR 54.000", "Transaksi IDR 1,250,000.00", "Transaksi Rp50.000", "Transaksi Rp 1.5", "tidak ada nominal")},
				), 1),
				tearhost.Generated("bank-values", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("bank-values")},
					tearhost.GenField{Name: "amount", Gen: tearhost.GElement("-54000", "+54000", "0", "000", "54,000", "999999999999999999999", "54000", "1", " 54000", "54000 ")},
					tearhost.GenField{Name: "ts", Gen: tearhost.GElement("2026-09-23T13:45:00+07:00", "2026-09-23", "", "bukan-tanggal")},
				), 1),
				tearhost.Generated("callback", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("callback")},
					tearhost.GenField{Name: "data", Gen: tearhost.GElement("", "review:", "pending:", "review:cat:", "review:cat:../../admin", "review:catpage:-1", "review:catpage:99999", "review:fepage:", "review:fepage:1x", "review:dup:merge:-1", "review:fe:account:", "review:salary:", "review:salary:other", "pending:action", "pending:batch:yes:1", "admin:delete", "REVIEW:IGNORE", "review:acct:10003", "review:invest:10003", "review:cyc:10003", "review:cyc:", "review:cyc:../x")},
				), 1),
				tearhost.Generated("binding-actions", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("binding-actions")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("DOCUMENT_EXTRACTION_LOW_CONFIDENCE", "FINANCIAL_EMAIL_FACTS", "POSSIBLE_DUPLICATE", "UNKNOWN_MERCHANT", "TRANSFER_CLASSIFICATION", "MISSING_TRANSACTION_DATE", "WEALTH_OBSERVATION_CONFIRMATION", "CYCLE_RESIDUAL_ALLOCATION")},
					tearhost.GenField{Name: "subject", Gen: tearhost.GInt(0, 6)},
					tearhost.GenField{Name: "txStatus", Gen: tearhost.GElement("NEEDS_REVIEW", "CONFIRMED", "VOIDED", "")},
					tearhost.GenField{Name: "transfer", Gen: tearhost.GInt(0, 14)},
					tearhost.GenField{Name: "mergeable", Gen: tearhost.GInt(0, 10)},
				), 1),
				tearhost.Generated("failed-copy", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("failed-copy")},
					tearhost.GenField{Name: "sourceType", Gen: tearhost.GElement("TELEGRAM_TEXT", "TELEGRAM_CALLBACK", "BANK_EMAIL", "SOMETHING_ELSE")},
					tearhost.GenField{Name: "reason", Gen: tearhost.GElement("INVALID", "TRANSPORT_FAILED", "TIMEOUT", "ERROR", "", "UNAVAILABLE")},
				), 1),
				tearhost.Generated("source-id", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("source-id")},
					tearhost.GenField{Name: "id", Gen: tearhost.GElement("3e647399-1c2d-4a5b-8c9d-0e1f2a3b4c5d", "3E647399-1C2D-4A5B-8C9D-0E1F2A3B4C5D", "", "not-a-uuid", "3e647399", "3e647399-1c2d-4a5b-8c9d-0e1f2a3b4c5d; DROP TABLE job", " 3e647399-1c2d-4a5b-8c9d-0e1f2a3b4c5d")},
				), 1),
				tearhost.Generated("format-rupiah", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("format-rupiah")},
					tearhost.GenField{Name: "value", Gen: tearhost.GElement("5000000.90", "999.5", "1250000.49", "42000", "0", "-1500", "999.4", "1000000")},
				), 1),
				tearhost.Generated("merge-error", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("merge-error")},
					tearhost.GenField{Name: "code", Gen: tearhost.GElement("23514", "23505")},
					tearhost.GenField{Name: "constraint", Gen: tearhost.GElement("reconciliation_merge_source_without_salary", "reconciliation_merge_target_not_voided", "reconciliation_merge_acyclic", "reconciliation_merge_source_voided", "reconciliation_merge_active_source_unique", "other")},
				), 1),
				tearhost.Generated("reopened-residuals", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reopened-residuals")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("EXPENSE", "INCOME", "UNCLASSIFIED")},
					tearhost.GenField{Name: "hasCategory", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "fallback", Gen: tearhost.GBool()},
				), 1),
				tearhost.Generated("not-found", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("not-found")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GElement("norows", "transient")},
				), 1),
				tearhost.Generated("reason-catalog", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("reason-catalog")},
					tearhost.GenField{Name: "reason", Gen: tearhost.GElement("NOT_A_REASON")},
				), 1),
				tearhost.Generated("telegram-capability", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("telegram-capability")},
				), 1),
				tearhost.Generated("date-choices", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("date-choices")},
					tearhost.GenField{Name: "fallback", Gen: tearhost.GBool()},
					tearhost.GenField{Name: "sameDay", Gen: tearhost.GBool()},
				), 1),
				tearhost.Generated("email-time", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("email-time")},
					tearhost.GenField{Name: "deltaMin", Gen: tearhost.GInt(-20, 20)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := rdpDo(raw)
			if err != nil {
				return nil, err
			}
			w.Send("app", raw)
			return out, nil
		},
	}
}

type rdpAction struct {
	Op          string `json:"op"`
	Hours       int    `json:"hours"`
	Merchant    bool   `json:"merchant"`
	Runner      int    `json:"runner"`
	Crowd       int    `json:"crowd"`
	Left        string `json:"left"`
	Right       string `json:"right"`
	Raw         string `json:"raw"`
	Amount      string `json:"amount"`
	Text        string `json:"text"`
	Ts          string `json:"ts"`
	Data        string `json:"data"`
	Kind        string `json:"kind"`
	Subject     int    `json:"subject"`
	TxStatus    string `json:"txStatus"`
	Transfer    int    `json:"transfer"`
	Mergeable   int    `json:"mergeable"`
	SourceType  string `json:"sourceType"`
	Reason      string `json:"reason"`
	ID          string `json:"id"`
	Value       string `json:"value"`
	Code        string `json:"code"`
	Constraint  string `json:"constraint"`
	HasCategory bool   `json:"hasCategory"`
	Fallback    bool   `json:"fallback"`
	SameDay     bool   `json:"sameDay"`
	DeltaMin    int    `json:"deltaMin"`
}

func rdpDo(raw []byte) ([]byte, error) {
	var act rdpAction
	if err := json.Unmarshal(raw, &act); err != nil {
		return nil, err
	}
	switch act.Op {
	case "ledger-strong":
		score := LedgerMatchScore(float64(act.Hours), act.Merchant)
		m := LedgerMatch{ID: "a", Score: score}
		matches := []LedgerMatch{m}
		switch act.Runner {
		case 1:
			matches = append(matches, LedgerMatch{ID: "b", Score: LedgerMatchScore(0.5, true)})
		case 2:
			matches = append(matches, LedgerMatch{ID: "b", Score: LedgerMatchScore(30, false)})
		}
		if act.Crowd == 1 {
			for i := 0; i < 11; i++ {
				matches = append(matches, LedgerMatch{ID: fmt.Sprint("w", i), Score: LedgerMatchScore(0.5, false)})
			}
		}
		got := StrongLedgerMatch(matches)
		if act.Crowd == 1 && got != nil {
			return nil, tearhost.Assert("ledger-crowd-fails-closed", "crowd returned strong")
		}
		if got != nil && got.Score < 0.90 {
			return nil, tearhost.Assert("ledger-strong-threshold", fmt.Sprintf("score %v", got.Score))
		}
		if act.Runner == 1 && act.Merchant && act.Hours <= 1 && got != nil {
			return nil, tearhost.Assert("ledger-twin-ambiguous", "twin strong returned")
		}
		if !act.Merchant && got != nil && got.ID == "a" && score < 0.90 {
			return nil, tearhost.Assert("ledger-merchantless-never-links", fmt.Sprintf("score %v", score))
		}
		for _, mm := range matches {
			if mm.Score > 0.80 && mm.ID != "a" && got != nil && got.ID == "a" {
				return nil, tearhost.Assert("ledger-runner-up-blocks", fmt.Sprintf("runner %v", mm.Score))
			}
		}
	case "merchant-pair":
		got := CompatibleMerchant(act.Left, act.Right)
		rev := CompatibleMerchant(act.Right, act.Left)
		if got != rev {
			return nil, tearhost.Assert("merchant-symmetric", fmt.Sprintf("%q %q %v vs %v", act.Left, act.Right, got, rev))
		}
		if NormalizeMerchant(act.Left) == NormalizeMerchant(act.Right) && NormalizeMerchant(act.Left) != "" && !got {
			return nil, tearhost.Assert("merchant-equal-compatible", act.Left)
		}
		if (act.Left == "" || act.Right == "") && got {
			return nil, tearhost.Assert("merchant-empty-incompatible", fmt.Sprintf("%q %q", act.Left, act.Right))
		}
		if act.Left != "" && act.Right != "" && NormalizeMerchant(act.Left) != NormalizeMerchant(act.Right) {
			la, ra := strings.Fields(NormalizeMerchant(act.Left)), strings.Fields(NormalizeMerchant(act.Right))
			short, long := la, ra
			if len(short) > len(long) {
				short, long = long, short
			}
			if len(short) > 0 && len(strings.Join(short, "")) >= 5 {
				allIn := true
				for _, tk := range short {
					found := false
					for _, lt := range long {
						if lt == tk {
							found = true
							break
						}
					}
					if !found {
						allIn = false
						break
					}
				}
				if allIn && !got {
					return nil, tearhost.Assert("merchant-subset-compatible", fmt.Sprintf("%q %q", act.Left, act.Right))
				}
				if !allIn && got {
					return nil, tearhost.Assert("merchant-disjoint-incompatible", fmt.Sprintf("%q %q", act.Left, act.Right))
				}
			}
		}
	case "merchant-normalize":
		got := NormalizePayeeName(act.Raw)
		if !utf8.ValidString(got) {
			return nil, tearhost.Assert("payee-valid-utf8", got)
		}
		if again := NormalizePayeeName(got); again != got {
			return nil, tearhost.Assert("payee-idempotent", fmt.Sprintf("%q -> %q -> %q", act.Raw, got, again))
		}
		if strings.TrimSpace(act.Raw) != "" && got == "" && strings.Trim(act.Raw, "0123456789 ") != "" {
			return nil, tearhost.Assert("payee-never-empty-with-name", act.Raw)
		}
		if strings.Contains(got, "  ") {
			return nil, tearhost.Assert("payee-collapsed", got)
		}
	case "amount-support":
		got := EmailAmountSupports(act.Amount, act.Text)
		if got {
			normalized := strings.NewReplacer(".", "", ",", "").Replace(act.Text)
			_ = normalized
			if strings.Contains(act.Text, ",50") || strings.Contains(act.Text, ".50") {
				return nil, tearhost.Assert("email-nonzero-decimal", fmt.Sprintf("%s in %s supported", act.Amount, act.Text))
			}
		}
	case "bank-values":
		err := ValidateBankFactValues(act.Amount, act.Ts)
		validAmt := ValidBankAmountIDR(act.Amount)
		tsOK := false
		if _, e := time.Parse(time.RFC3339Nano, strings.TrimSpace(act.Ts)); e == nil {
			tsOK = true
		}
		wantErr := !(validAmt && tsOK && strings.TrimSpace(act.Amount) != "" && strings.TrimSpace(act.Ts) != "")
		if wantErr && err == nil {
			return nil, tearhost.Assert("bank-values-refused", fmt.Sprintf("amount=%q ts=%q accepted", act.Amount, act.Ts))
		}
		if !wantErr && err != nil {
			return nil, tearhost.Assert("bank-values-accepted", fmt.Sprintf("amount=%q ts=%q err=%v", act.Amount, act.Ts, err))
		}
	case "callback":
		got := ValidTelegramCallback(act.Data)
		if got && len(act.Data) > 64 {
			return nil, tearhost.Assert("callback-length", act.Data)
		}
		if strings.Contains(act.Data, "..") && got {
			return nil, tearhost.Assert("callback-traversal", act.Data)
		}
		for _, s := range TelegramCallbackSamples() {
			if !ValidTelegramCallback(s) {
				return nil, tearhost.Assert("callback-samples-valid", s)
			}
		}
	case "binding-actions":
		subjects := []string{SubjectTransaction, SubjectFinancialEmail, SubjectProposal, SubjectSourceEvent, SubjectDocument, SubjectWealthObservation, SubjectCycleResidual}
		subj := subjects[0]
		if act.Subject >= 0 && act.Subject < len(subjects) {
			subj = subjects[act.Subject]
		}
		b := Binding{Subject: subj, TransactionStatus: act.TxStatus, HasTransferCase: act.Transfer > 0, TransferCandidates: act.Transfer, MergeableTransferCandidates: act.Mergeable, FinancialTransferCase: subj == SubjectFinancialEmail, HasDocument: subj == SubjectDocument, HasWealthObservation: subj == SubjectWealthObservation, SourceType: "BANK_EMAIL"}
		if act.Kind == "TRANSFER_CLASSIFICATION" && subj == SubjectFinancialEmail {
			b.HasTransferCase = true
		}
		preset, _ := reviewdec.Preset(act.Kind, "test", "test")
		for _, stored := range [][]string{nil, preset.AllowedActions} {
			for _, action := range ExecutableActions(act.Kind, stored, b) {
				if !Executable(act.Kind, action, b) {
					return nil, tearhost.Assert("offered-action-executable", fmt.Sprintf("%s offers unexecutable %s on %+v", act.Kind, action, b))
				}
				if action == "REPROCESS_DOCUMENT" && act.Kind == "DOCUMENT_EXTRACTION_LOW_CONFIDENCE" && subj == SubjectSourceEvent {
					return nil, tearhost.Assert("bank-email-never-reprocess", "reprocess offered for bank email source")
				}
			}
		}
		if act.Kind == "CYCLE_RESIDUAL_ALLOCATION" && subj == SubjectCycleResidual {
			got := ExecutableActions(act.Kind, nil, b)
			if slices.Contains(got, "IGNORE") {
				return nil, tearhost.Assert("residual-never-ignored", fmt.Sprint(got))
			}
		}
		if act.Kind == "POSSIBLE_DUPLICATE" && subj == SubjectTransaction && act.TxStatus == "CONFIRMED" {
			if got := ExecutableActions(act.Kind, []string{"MERGE_EXISTING", "CONFIRM_REVIEW", "IGNORE"}, b); !slices.Equal(got, []string{"IGNORE"}) {
				return nil, tearhost.Assert("orphaned-duplicate-notice", fmt.Sprint(got))
			}
		}
	case "failed-copy":
		title, desc := FailedSourceCopy(act.SourceType, act.Reason)
		if strings.TrimSpace(title) == "" || strings.TrimSpace(desc) == "" {
			return nil, tearhost.Assert("failed-copy-present", fmt.Sprintf("%s/%s empty", act.SourceType, act.Reason))
		}
		if !strings.Contains(desc, "tutup tindakan ini") {
			return nil, tearhost.Assert("failed-copy-close-action", desc)
		}
		for _, jargon := range []string{"source_event", "SOURCE_", "FAILED", "payload", "job", "LLM", "household"} {
			if strings.Contains(title+desc, jargon) {
				return nil, tearhost.Assert("failed-copy-no-jargon", fmt.Sprintf("%s leaked %q", act.SourceType, jargon))
			}
		}
	case "source-id":
		got := IsSourceEventID(act.ID)
		pat := regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
		if got != pat.MatchString(act.ID) {
			return nil, tearhost.Assert("source-id-grammar", act.ID)
		}
	case "format-rupiah":
		got := FormatRupiah(act.Value)
		stripped := strings.NewReplacer(".", "", "-", "").Replace(got)
		wantWhole := act.Value
		if i := strings.Index(wantWhole, "."); i >= 0 {
			whole, frac := wantWhole[:i], wantWhole[i+1:]
			if frac != "" && frac[0] >= '5' {
				n := 0
				fmt.Sscan(whole, &n)
				whole = fmt.Sprint(n + 1)
			}
			wantWhole = whole
		}
		if act.Value == "0" || act.Value == "42000" || act.Value == "1000000" || act.Value == "5000000.90" || act.Value == "999.5" || act.Value == "1250000.49" || act.Value == "999.4" || act.Value == "-1500" {
			if stripped != strings.TrimPrefix(wantWhole, "-") && !strings.HasPrefix(act.Value, "-") {
				return nil, tearhost.Assert("rupiah-roundtrip", fmt.Sprintf("%s -> %s", act.Value, got))
			}
		}
		if strings.Contains(got, ",") {
			return nil, tearhost.Assert("rupiah-dot-only", got)
		}
	case "merge-error":
		pgErr := &pgconn.PgError{Code: act.Code, ConstraintName: act.Constraint}
		other := errors.New("connection reset")
		_ = other
		got := MergeInsertError(pgErr)
		want := map[string]error{
			"reconciliation_merge_source_without_salary": ErrMergeSourceHasSalary,
			"reconciliation_merge_target_not_voided":     ErrMergeTargetVoided,
			"reconciliation_merge_acyclic":               ErrMergeCycle,
			"reconciliation_merge_active_source_unique":  ErrAlreadyMerged,
		}
		if act.Code == "23505" {
			if !errors.Is(got, ErrAlreadyMerged) {
				return nil, tearhost.Assert("merge-error-23505", fmt.Sprintf("code=%s constraint=%s got=%v", act.Code, act.Constraint, got))
			}
		} else if w, ok := want[act.Constraint]; ok && act.Constraint != "reconciliation_merge_active_source_unique" {
			if !errors.Is(got, w) {
				return nil, tearhost.Assert("merge-error-constraint", fmt.Sprintf("%s got=%v want=%v", act.Constraint, got, w))
			}
		} else if act.Constraint == "other" && got != pgErr && !errors.Is(got, pgErr) {
		}
	case "reopened-residuals":
		got := reopenedResiduals(act.Kind, act.HasCategory, act.Fallback)
		if act.Kind == "EXPENSE" && !act.HasCategory && !slices.Contains(got, "category") {
			return nil, tearhost.Assert("residual-expense-category", fmt.Sprint(got))
		}
		if act.Fallback && !slices.Contains(got, "transaction_at") {
			return nil, tearhost.Assert("residual-fallback-date", fmt.Sprint(got))
		}
		if act.Kind == "UNCLASSIFIED" && !slices.Contains(got, "transfer_relationship") {
			return nil, tearhost.Assert("residual-unclassified", fmt.Sprint(got))
		}
		if act.Kind == "INCOME" && !act.Fallback && len(got) != 0 {
			return nil, tearhost.Assert("residual-income-clean", fmt.Sprint(got))
		}
	case "not-found":
		if act.Kind == "norows" {
			if !errors.Is(notFoundAsResolved(pgx.ErrNoRows), ErrAlreadyResolved) {
				return nil, tearhost.Assert("notfound-as-resolved", "norows not mapped")
			}
		} else {
			transient := errors.New("connection reset")
			got := notFoundAsResolved(transient)
			if !errors.Is(got, transient) || errors.Is(got, ErrAlreadyResolved) {
				return nil, tearhost.Assert("notfound-transient-passthrough", fmt.Sprint(got))
			}
		}
	case "reason-catalog":
		for _, reason := range reviewdec.ActiveReasons() {
			if len(reviewdec.InboxActions(reason)) == 0 {
				return nil, tearhost.Assert("reason-inbox-actions", reason)
			}
			if reviewdec.TelegramProjectable(reason) != (reviewdec.TelegramActions(reason) != nil) {
				return nil, tearhost.Assert("reason-projectable", reason)
			}
			for _, action := range reviewdec.TelegramActions(reason) {
				if action != "IGNORE" && !slices.Contains(reviewdec.TelegramCompleteActions(), action) {
					return nil, tearhost.Assert("reason-telegram-complete", fmt.Sprintf("%s action %s", reason, action))
				}
			}
		}
		if reviewdec.TelegramActions("NOT_A_REASON") != nil || reviewdec.TelegramProjectable("NOT_A_REASON") {
			return nil, tearhost.Assert("reason-unknown-not-projectable", "unknown projectable")
		}
		if got := reviewdec.InboxActions("NOT_A_REASON"); !slices.Equal(got, []string{"IGNORE"}) {
			return nil, tearhost.Assert("reason-unknown-ignore", fmt.Sprint(got))
		}
	case "telegram-capability":
		got := TelegramCompleteActions()
		for _, action := range []string{"CONFIRM_REVIEW", "CLASSIFY_TRANSFER", "ALLOCATE_RETAINED_BALANCE", "LEAVE_UNALLOCATED", "TRANSACTION_MISSING", "PRIMARY_SALARY", "ORDINARY_INCOME", "SET_PAY_DATE", "COMPLETE_BANK_FACTS", "REPROCESS_DOCUMENT", "SET_FINANCIAL_EMAIL_ENTITIES", "MERGE_EXISTING", "CONFIRM_NEW_TRANSFER", "SET_WEALTH_ACCOUNT", "RECORD_ASSET_PURCHASE", "OWN_ACCOUNT", "HOUSEHOLD_ACCOUNT", "INVESTMENT_ACCOUNT", "EXPENSE", "ASSET_PURCHASE", "SET_AMOUNT"} {
			if !slices.Contains(got, action) {
				return nil, tearhost.Assert("telegram-capability-complete", action)
			}
		}
		if slices.Contains(got, "IGNORE") {
			return nil, tearhost.Assert("telegram-ignore-universal", "IGNORE listed")
		}
	case "date-choices":
		now := time.Date(2026, 11, 5, 18, 0, 0, 0, time.UTC)
		msg := time.Date(2026, 11, 2, 3, 0, 0, 0, time.UTC)
		if act.SameDay {
			msg = now
		}
		got := TransactionDateChoices(msg, act.Fallback, now)
		if len(got) < 2 {
			return nil, tearhost.Assert("date-choices-min-two", fmt.Sprint(got))
		}
		seen := map[string]bool{}
		for _, c := range got {
			if seen[c.Date] {
				return nil, tearhost.Assert("date-choices-unique", fmt.Sprint(got))
			}
			seen[c.Date] = true
			if _, err := time.Parse("2006-01-02", c.Date); err != nil {
				return nil, tearhost.Assert("date-choices-format", c.Date)
			}
		}
		if act.SameDay && len(got) != 2 {
			return nil, tearhost.Assert("date-choices-same-day", fmt.Sprint(got))
		}
	case "email-time":
		received := time.Date(2026, 9, 7, 23, 35, 0, 0, time.FixedZone("WIB", 7*60*60))
		at := received.Add(time.Duration(act.DeltaMin) * time.Minute)
		got := EmailTimePlausible(at, received)
		want := act.DeltaMin <= 10
		if got != want {
			return nil, tearhost.Assert("email-time-plausible", fmt.Sprintf("delta=%d got=%v want=%v", act.DeltaMin, got, want))
		}
	}
	out, _ := json.Marshal(map[string]any{"op": act.Op, "ok": true})
	return out, nil
}

func rdaDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "rd-architecture",
			Description: "adapters delegate financial transitions to reviewdomain; lifecycle derived centrally",
			MaxSteps:    8,
			Hosts:       []string{"app"},
		},
		Open:  func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close: func(any) error { return nil },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			rules := rdaRules()
			choices := make([]tearhost.Choice, 0, len(rules)+1)
			for _, r := range rules {
				choices = append(choices, tearhost.Exact(map[string]any{"op": "delegate", "rule": r.name}, 1))
			}
			choices = append(choices, tearhost.Exact(map[string]any{"op": "lifecycle-derived"}, 2))
			return choices, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act struct {
				Op   string `json:"op"`
				Rule string `json:"rule"`
			}
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			if act.Op == "lifecycle-derived" {
				if err := rdaLifecycleDerived(); err != nil {
					return nil, err
				}
			} else {
				for _, r := range rdaRules() {
					if r.name == act.Rule {
						if err := rdaCheckRule(r); err != nil {
							return nil, err
						}
					}
				}
			}
			w.Send("app", raw)
			out, _ := json.Marshal(map[string]any{"op": act.Op, "ok": true})
			return out, nil
		},
	}
}

type rdaRule struct {
	name      string
	paths     []string
	section   [2]string
	callsAny  []string
	forbidden []string
}

func rdaRules() []rdaRule {
	return []rdaRule{
		{name: "confirm", paths: []string{"../api/internal/review/handler.go", "../worker/internal/telegram/review*.go"}, callsAny: []string{"reviewdomain.ConfirmTransactionReview"}, forbidden: []string{"UPDATE transaction SET status='CONFIRMED'"}},
		{name: "duplicate merge", paths: []string{"../api/internal/review/handler.go", "../worker/internal/telegram/review*.go"}, callsAny: []string{"reviewdomain.MergeDuplicateReview"}, forbidden: []string{"INSERT INTO reconciliation_merge (", "INSERT INTO reconciliation_merge(", "proposal_status='MERGED'"}},
		{name: "reject api", paths: []string{"../api/internal/review/handler.go"}, section: [2]string{"func (h *Handler) Reject(", "type mergeInput"}, callsAny: []string{"reviewdomain.RejectTransactionReview"}, forbidden: []string{"SET status='CANCELLED'", "proposal_status='REJECTED'"}},
		{name: "reject telegram", paths: []string{"../worker/internal/telegram/review*.go"}, section: [2]string{"func rejectReviewTx(", "\nfunc "}, callsAny: []string{"reviewdomain.RejectTransactionReview"}, forbidden: []string{"SET status='CANCELLED'", "proposal_status='REJECTED'"}},
		{name: "transfer classification api", paths: []string{"../api/internal/review/handler.go"}, section: [2]string{"func (h *Handler) ClassifyTransfer(", "\nfunc "}, callsAny: []string{"reviewdomain.ClassifyTransferReview"}, forbidden: []string{"UPDATE transaction SET type=", "proposal_status="}},
		{name: "transfer classification telegram", paths: []string{"../worker/internal/telegram/interaction_transfer.go"}, section: [2]string{"func (p *Processor) classifyTransfer(", "\nfunc "}, callsAny: []string{"reviewdomain.ClassifyTransferReview"}, forbidden: []string{"UPDATE transaction SET type=", "proposal_status="}},
		{name: "transfer reconciliation", paths: []string{"../api/internal/review/canonical.go", "../worker/internal/telegram/interaction_transfer.go"}, callsAny: []string{"reviewdomain.ReconcileTransfer"}, forbidden: []string{"UPDATE transfer_reconciliation_case"}},
		{name: "salary recording", paths: []string{"../worker/internal/telegram/review*.go", "../worker/internal/telegram/interaction_salary.go"}, callsAny: []string{"ResolvePayslipProposal("}, forbidden: []string{"INSERT INTO salary_event", "INSERT INTO salary_source"}},
		{name: "payslip finalizer", paths: []string{"../worker/internal/document/payslip.go"}, callsAny: []string{"reviewdomain.FinalizePayslip("}, forbidden: []string{"INSERT INTO salary_event", "INSERT INTO salary_source"}},
		{name: "payslip finalizer owner", paths: []string{"payslip.go"}, callsAny: []string{"RecordSalaryEvent("}, forbidden: []string{"INSERT INTO salary_event", "INSERT INTO salary_source"}},
		{name: "web payslip proposal", paths: []string{"../api/internal/review/canonical.go"}, callsAny: []string{"reviewdomain.ResolvePayslipProposal("}, forbidden: []string{"INSERT INTO transaction(household_id,type,status,amount,currency,transaction_at,description,counterparty_name"}},
		{name: "document promotion", paths: []string{"../worker/internal/telegram/review*.go", "../worker/internal/telegram/interaction_engine.go"}, callsAny: []string{"PromoteEvidenceDocuments"}, forbidden: []string{"UPDATE document d SET status='EXTRACTED'"}},
		{name: "financial email resolution", paths: []string{"../api/internal/review/canonical.go"}, callsAny: []string{"ResolveFinancialEmailReview"}, forbidden: []string{"UPDATE financial_email_observation SET resolved_account_id", "INSERT INTO financial_entity_alias"}},
		{name: "cycle residual", paths: []string{"../api/internal/review/canonical.go", "../worker/internal/telegram/interaction_cycle.go"}, callsAny: []string{"ApplyCycleResidual"}, forbidden: []string{"INSERT INTO cycle_residual_allocation", "UPDATE cycle_residual_case SET basis_income_idr"}},
		{name: "wealth observation", paths: []string{"../api/internal/review/canonical.go", "../worker/internal/telegram/agent_asset_purchase.go"}, callsAny: []string{"DismissWealthObservation", "ResolveWealthObservation"}, forbidden: []string{"UPDATE wealth_observation SET status='DISMISSED'", "UPDATE wealth_observation SET resolved_wealth_account_id"}},
		{name: "wealth reclassification", paths: []string{"../worker/internal/telegram/agent_asset_purchase.go"}, callsAny: []string{"ReclassifyWealthEvidence"}, forbidden: []string{"document_type='TRANSACTION_HISTORY_SCREENSHOT'"}},
		{name: "failed source api", paths: []string{"../api/internal/integrationaction/handler.go"}, callsAny: []string{"reviewdomain.IgnoreFailedSource"}, forbidden: []string{"UPDATE source_event"}},
		{name: "failed source telegram", paths: []string{"../worker/internal/telegram/agent_terminal.go"}, callsAny: []string{"reviewdomain.RecordFailedSourceAction"}, forbidden: []string{"INSERT INTO integration_action"}},
		{name: "failed source bank email", paths: []string{"../worker/internal/bankemail/processor.go"}, callsAny: []string{"reviewdomain.RecordFailedSourceAction"}, forbidden: []string{"INSERT INTO integration_action"}},
	}
}

func rdaReadSources(patterns ...string) (string, error) {
	root, err := testsupport.RepoRoot()
	if err != nil {
		return "", err
	}
	var body strings.Builder
	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(root, "apps", "reviewdomain", pattern))
		if err != nil || len(matches) == 0 {
			return "", fmt.Errorf("no sources match %q err=%v", pattern, err)
		}
		for _, path := range matches {
			raw, err := os.ReadFile(path)
			if err != nil {
				return "", err
			}
			body.Write(raw)
			body.WriteByte('\n')
		}
	}
	return body.String(), nil
}

func rdaCheckRule(rule rdaRule) error {
	text, err := rdaReadSources(rule.paths...)
	if err != nil {
		return err
	}
	if rule.section[0] != "" {
		from := strings.Index(text, rule.section[0])
		if from < 0 {
			return tearhost.Assert("adapter-section-"+rule.name, fmt.Sprintf("section %q not found", rule.section[0]))
		}
		to := strings.Index(text[from+len(rule.section[0]):], rule.section[1])
		if to < 0 {
			return tearhost.Assert("adapter-section-"+rule.name, fmt.Sprintf("section end %q not found", rule.section[1]))
		}
		text = text[from : from+len(rule.section[0])+to]
	}
	called := false
	for _, call := range rule.callsAny {
		called = called || strings.Contains(text, call)
	}
	if !called {
		return tearhost.Assert("adapter-delegates-"+rule.name, fmt.Sprintf("%v must call one of %v", rule.paths, rule.callsAny))
	}
	for _, fragment := range rule.forbidden {
		if strings.Contains(text, fragment) {
			return tearhost.Assert("adapter-no-mutation-sql-"+rule.name, fmt.Sprintf("%q present; reviewdomain owns it", fragment))
		}
	}
	return nil
}

func rdaLifecycleDerived() error {
	inline := regexp.MustCompile(`processing_status\s*=\s*CASE\b`)
	parkedSettle := regexp.MustCompile("(?s)SET\\s+processing_status\\s*=\\s*'PROCESSED'[^`]*processing_status\\s*=\\s*'NEEDS_REVIEW'")
	setStatus := regexp.MustCompile(`SET\s+processing_status`)
	parkedReply := regexp.MustCompile(`finishWithoutTransaction\([^)]*"NEEDS_REVIEW"|SET\s+processing_status\s*=\s*'NEEDS_REVIEW'`)
	documentParked := regexp.MustCompile(`UPDATE document SET status='NEEDS_REVIEW'`)
	root, err := testsupport.RepoRoot()
	if err != nil {
		return err
	}
	var files []string
	for _, pattern := range []string{"apps/reviewdomain/*.go", "apps/api/internal/*/*.go", "apps/worker/internal/*/*.go"} {
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return err
		}
		files = append(files, matches...)
	}
	scanned := 0
	for _, file := range files {
		base := filepath.Base(file)
		if base == "lifecycle.go" || strings.HasSuffix(file, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		scanned++
		switch {
		case inline.Match(raw):
			return tearhost.Assert("lifecycle-derived-inline", file)
		case parkedSettle.Match(raw):
			return tearhost.Assert("lifecycle-derived-parked-settle", file)
		case base == "reopen.go" && setStatus.Match(raw):
			return tearhost.Assert("lifecycle-derived-reopen", file)
		case !strings.Contains(file, "worker") && documentParked.Match(raw):
			return tearhost.Assert("lifecycle-derived-document", file)
		}
		if strings.Contains(filepath.ToSlash(file), "worker/internal/telegram/") && base != "agent_specialized_mutations.go" && parkedReply.Match(raw) {
			return tearhost.Assert("lifecycle-derived-telegram-park", file)
		}
	}
	if scanned < 100 {
		return tearhost.Assert("lifecycle-derived-coverage", fmt.Sprint(scanned))
	}
	return nil
}
