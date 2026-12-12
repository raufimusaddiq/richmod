package document

import (
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func doc1RunPayslipCase(_ *doc1App, c string) error {
	switch c {
	case "TestValidatePayslipIDRArithmetic":
		date, gross := "2026-08-25", "17500000"
		value := payslipExtraction{Period: "2026-08", Employer: "Example", GrossPay: &gross, Deductions: []moneyLine{{Name: "Tax", Amount: "1500000"}}, NetPay: "16000000", Currency: "IDR", PayDate: &date, Confidence: .97}
		transactionAt, period, arithmeticOK, err := validatePayslip(value, payslipTestReceived)
		if err != nil {
			return err
		}
		if err := doc1True("arithmetic_ok", arithmeticOK); err != nil {
			return err
		}
		if err := doc1Fail("location", transactionAt.Location().String(), "Asia/Jakarta"); err != nil {
			return err
		}
		if err := doc1Fail("pay_day", transactionAt.Day(), 25); err != nil {
			return err
		}
		return doc1Fail("period", period.Format("2006-01"), "2026-08")
	case "TestValidatePayslipRejectsFractionalOrNonIDR":
		gross := "18500000"
		value := payslipExtraction{Period: "2026-08", GrossPay: &gross, NetPay: "16000000.50", Currency: "IDR", Confidence: .9}
		if _, _, _, err := validatePayslip(value, payslipTestReceived); err == nil {
			return tearhost.Assert("fractional_rejected", "expected fractional rupiah rejection")
		}
		value.NetPay, value.Currency = "16000000", "USD"
		return doc1True("non_idr_rejected", func() bool { _, _, _, err := validatePayslip(value, payslipTestReceived); return err != nil }())
	case "TestPayrollDeductionsDoNotBecomeTransactions":
		properties := payslipSchema()["properties"].(map[string]any)
		_, ok := properties["deductions"]
		return doc1True("deductions_metadata", ok)
	case "TestPayslipPeriodRequiresCanonicalMonth":
		period, err := parsePayslipPeriod("2026-09", payslipTestReceived)
		if err != nil {
			return err
		}
		if err := doc1Fail("canonical_month", period.Format("2006-01"), "2026-09"); err != nil {
			return err
		}
		if _, err := parsePayslipPeriod("September 2026 (01/09/26 - 30/09/26)", payslipTestReceived); err == nil {
			return tearhost.Assert("localized_rejected", "Go must not parse localized payroll periods")
		}
		if _, err := parsePayslipPeriod("2026-13", payslipTestReceived); err == nil {
			return tearhost.Assert("impossible_month_rejected", "an impossible month must be rejected")
		}
		date := "2026-09-25"
		missingGross := payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "16000000", OtherComponents: []moneyLine{{Name: "Potongan lain", Amount: "-250000"}}, Currency: "IDR", PayDate: &date, Confidence: .96}
		transactionAt, validatedPeriod, arithmeticOK, err := validatePayslip(missingGross, payslipTestReceived)
		if err != nil {
			return err
		}
		if err := doc1True("range_survives", !transactionAt.IsZero() && transactionAt.Month() == 9 && validatedPeriod.Format("2006-01") == "2026-09"); err != nil {
			return err
		}
		if err := doc1True("unproven_breakdown_not_ok", !arithmeticOK); err != nil {
			return err
		}
		gross := "15500000"
		missingGross.GrossPay, missingGross.OtherComponents = &gross, nil
		if _, _, arithmeticOK, err := validatePayslip(missingGross, payslipTestReceived); err != nil || arithmeticOK {
			return tearhost.Assert("net_exceeds_gross_signal", "a printed net exceeding a labeled gross is a quality signal, not an invalid net")
		}
		if _, _, _, err := validatePayslip(payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "16000000", OtherComponents: []moneyLine{{Name: "Potongan lain", Amount: "250.000"}}, Currency: "IDR", Confidence: .96}, payslipTestReceived); err == nil {
			return tearhost.Assert("fractional_component_rejected", "a component amount that is not whole rupiah must be rejected")
		}
		return nil
	case "TestPayslipPayDateRequiresCanonicalISO":
		for _, date := range []string{"2026-09-28", "gajian tanggal dua puluh delapan september", "salary was paid last Friday"} {
			value := payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "1", Currency: "IDR", Confidence: .2, PayDate: &date}
			_, _, _, err := validatePayslip(value, payslipTestReceived)
			if date == "2026-09-28" && err != nil {
				return err
			}
			if date != "2026-09-28" && err == nil {
				return tearhost.Assert("raw_language_rejected", date)
			}
		}
		return nil
	case "TestSanitizeEvidenceTextCapsAndStripsControl":
		long := strings.Repeat("a", 900)
		got := sanitizeEvidenceText("\x07  a\n\tb  " + long)
		if err := doc1Fail("sanitize_len", len([]rune(got)), 500); err != nil {
			return err
		}
		return doc1True("sanitize_stripped", !strings.ContainsAny(got, "\x07\n\t"))
	case "TestPayslipValidationBoundsEmployerPeriodAndMoney":
		base := payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "16000000", Currency: "IDR", Confidence: .9}
		if _, _, _, err := validatePayslip(base, payslipTestReceived); err != nil {
			return err
		}
		blank, long, future, ancient, huge, ahead := base, base, base, base, base, base
		blank.Employer = "   "
		long.Employer = strings.Repeat("x", 161)
		future.Period = "2099-08"
		ancient.Period = "2019-01"
		huge.NetPay = "1" + strings.Repeat("0", 20)
		ahead.Period = "2026-12"
		for name, value := range map[string]payslipExtraction{"blank employer": blank, "long employer": long, "future period": future, "ancient period": ancient, "oversized net pay": huge, "period beyond window": ahead} {
			if _, _, _, err := validatePayslip(value, payslipTestReceived); err == nil {
				return tearhost.Assert("rejected/"+name, name+" was accepted")
			}
			issues := payslipValidationIssues(value, payslipTestReceived)
			if err := doc1True("mapped/"+name, len(issues) > 0 && !issues.has("payslip", "UNMAPPED_VALIDATION_FAILURE")); err != nil {
				return err
			}
		}
		if _, ok := wholeMoney(strings.Repeat("9", 20), true); !ok {
			return tearhost.Assert("numeric_20_fits", "a 20-digit amount fits NUMERIC(20,0)")
		}
		if _, ok := wholeMoney(strings.Repeat("9", 21), true); ok {
			return tearhost.Assert("numeric_21_overflows", "a 21-digit amount overflows NUMERIC(20,0)")
		}
		return nil
	case "TestPayslipMalformedPayDateIsRepairable":
		bad := "last Friday"
		value := payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "16000000", Currency: "IDR", Confidence: .9, PayDate: &bad}
		issues := payslipValidationIssues(value, payslipTestReceived)
		if err := doc1True("pay_date_issue", issues.has("pay_date", "INVALID_PAY_DATE")); err != nil {
			return err
		}
		return doc1Fail("pay_date_repairable", repairableTopLevelField("PAYSLIP", "pay_date"), "pay_date")
	case "TestPayslipAutoConfirmNeedsDateAndConfidenceFloor":
		date, gross := "2026-08-25", "9000000"
		for _, test := range []struct {
			name         string
			payDate      *string
			grossPay     *string
			confidence   float64
			arithmeticOK bool
			want         bool
		}{
			{"dated and confident", &date, nil, .85, false, true},
			{"low confidence parks in review", &date, nil, .84, false, false},
			{"missing pay date", nil, nil, .99, false, false},
			{"known gross with unproved arithmetic parks in review", &date, &gross, .99, false, false},
			{"known gross with proved arithmetic", &date, &gross, .99, true, true},
			{"absent gross cannot be checked", &date, nil, .99, false, true},
		} {
			value := payslipExtraction{PayDate: test.payDate, GrossPay: test.grossPay, Confidence: test.confidence}
			if err := doc1Fail("autoconfirm/"+test.name, payslipAutoConfirmable(value, test.arithmeticOK), test.want); err != nil {
				return err
			}
		}
		return nil
	case "TestPayslipArithmeticMismatchIsNotAutoConfirmed":
		date := "2026-09-25"
		value := payslipExtraction{Period: "2026-09", Employer: "Example", GrossPay: ptr("9000000"), Deductions: []moneyLine{{Name: "Potongan", Amount: "500000"}}, NetPay: "9500000", Currency: "IDR", PayDate: &date, Confidence: .96}
		_, _, arithmeticOK, err := validatePayslip(value, payslipTestReceived)
		if err != nil {
			return err
		}
		if err := doc1True("mismatch_not_ok", !arithmeticOK); err != nil {
			return err
		}
		if err := doc1True("mismatch_no_autoconfirm", !payslipAutoConfirmable(value, arithmeticOK)); err != nil {
			return err
		}
		return doc1True("no_salary_match_rescue", !payslipNeedsSalaryMatch(value))
	case "TestPayslipSalaryMatchOnlyForUncheckableLayouts":
		date, gross := "2026-09-25", "9000000"
		other := []moneyLine{{Name: "Saldo dompet", Amount: "400000"}}
		for _, test := range []struct {
			name  string
			value payslipExtraction
			want  bool
		}{
			{"other components make arithmetic uncheckable", payslipExtraction{GrossPay: &gross, OtherComponents: other, PayDate: &date, Confidence: .97}, true},
			{"checkable layout keeps the arithmetic gate", payslipExtraction{GrossPay: &gross, PayDate: &date, Confidence: .97}, false},
			{"absent gross already auto-confirms", payslipExtraction{OtherComponents: other, PayDate: &date, Confidence: .97}, false},
			{"below the confidence floor", payslipExtraction{GrossPay: &gross, OtherComponents: other, PayDate: &date, Confidence: .84}, false},
			{"missing pay date", payslipExtraction{GrossPay: &gross, OtherComponents: other, Confidence: .97}, false},
		} {
			if err := doc1Fail("salary_match/"+test.name, payslipNeedsSalaryMatch(test.value), test.want); err != nil {
				return err
			}
		}
		return nil
	}
	return tearhost.Assert("unknown_payslip_case", c)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-payslip", []string{
		"TestValidatePayslipIDRArithmetic",
		"TestValidatePayslipRejectsFractionalOrNonIDR",
		"TestPayrollDeductionsDoNotBecomeTransactions",
		"TestPayslipPeriodRequiresCanonicalMonth",
		"TestPayslipPayDateRequiresCanonicalISO",
		"TestSanitizeEvidenceTextCapsAndStripsControl",
		"TestPayslipValidationBoundsEmployerPeriodAndMoney",
		"TestPayslipMalformedPayDateIsRepairable",
		"TestPayslipAutoConfirmNeedsDateAndConfidenceFloor",
		"TestPayslipArithmeticMismatchIsNotAutoConfirmed",
		"TestPayslipSalaryMatchOnlyForUncheckableLayouts",
	}, 1, doc1RunPayslipCase))
}
