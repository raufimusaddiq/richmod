package document

import (
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

var doc1NoticeCases = []string{
	"TestNoticeAmountGroupsWholeRupiahAndDropsAnythingElse",
	"TestNoticeSubjectIsOneBoundedLineOfPlainText",
	"TestNoticeCopyAsksForCorrectionsByReply",
	"TestNoticeAmountGroupingIsPositionalForPlainDigits",
}

func doc1RunNoticeCase(e *doc1App, c string) error {
	switch c {
	case "TestNoticeAmountGroupsWholeRupiahAndDropsAnythingElse":
		for in, want := range map[string]string{
			"125000": " Rp125.000", "999": " Rp999", "1000": " Rp1.000", "1234567": " Rp1.234.567", "0": " Rp0",
			"": "", "12.5": "", "-5": "", "Rp125000": "", "125000 <b>": "", "１２３": "",
		} {
			if err := doc1Fail("amount/"+in, noticeAmount(in), want); err != nil {
				return err
			}
		}
		return nil
	case "TestNoticeSubjectIsOneBoundedLineOfPlainText":
		if err := doc1Fail("subject_collapsed", noticeSubject("  Mirota\n\nSwalayan\t Yogya "), " Mirota Swalayan Yogya"); err != nil {
			return err
		}
		if err := doc1Fail("subject_blank", noticeSubject("   "), ""); err != nil {
			return err
		}
		long := noticeSubject(strings.Repeat("x", 200))
		if err := doc1Fail("subject_len", len([]rune(long)), 41); err != nil {
			return err
		}
		return doc1True("subject_ellipsis", strings.HasSuffix(long, "…"))
	case "TestNoticeCopyAsksForCorrectionsByReply":
		for _, text := range []string{receiptRecordedNotice("Mirota", "125000"), receiptLinkedNotice("Mirota", "125000"), payslipRecordedNotice("PT Maju", "9500000"), receiptRecordedNotice("", "")} {
			if err := doc1True("notice_invites_reply/"+text, strings.HasSuffix(text, "Kalau ada yang keliru, tulis koreksinya.")); err != nil {
				return err
			}
			if err := doc1True("notice_whitespace/"+text, !strings.Contains(text, "  ") && !strings.Contains(text, "\n")); err != nil {
				return err
			}
		}
		if err := doc1True("recorded_prefix", strings.HasPrefix(receiptRecordedNotice("Mirota", "125000"), "Struk Mirota Rp125.000 sudah tersimpan.")); err != nil {
			return err
		}
		return doc1True("payslip_prefix", strings.HasPrefix(payslipRecordedNotice("PT Maju", "9500000"), "Slip gaji PT Maju sudah tersimpan, gaji bersih Rp9.500.000."))
	case "TestNoticeAmountGroupingIsPositionalForPlainDigits":
		for in, want := range map[string]string{"1": " Rp1", "12": " Rp12", "123": " Rp123", "1234": " Rp1.234", "123456": " Rp123.456", "1234567890": " Rp1.234.567.890"} {
			if err := doc1Fail("positional/"+in, noticeAmount(in), want); err != nil {
				return err
			}
		}
		return nil
	}
	return tearhost.Assert("unknown_notice_case", c)
}

func init() {
	RegisterTear(doc1CaseDef("doc1-notice", doc1NoticeCases, 1, doc1RunNoticeCase))
}
