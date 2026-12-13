package document

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(dbPayslipDef())
}

var dbReceived = time.Date(2026, 9, 28, 3, 0, 0, 0, time.UTC)

var dbPayslipCanon = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

func dbBump(s string, delta int64) string {
	n, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return s
	}
	n.Add(n, big.NewInt(delta))
	if n.Sign() < 0 {
		return "0"
	}
	return n.String()
}

type dbPSState struct {
	N int `json:"n"`
}

type dbPSAction struct {
	Op         string  `json:"op"`
	Period     string  `json:"period"`
	Employer   string  `json:"employer"`
	EmpLen     int     `json:"empLen"`
	NetMode    int     `json:"netMode"`
	GrossMode  int     `json:"grossMode"`
	Currency   string  `json:"currency"`
	PayKind    int     `json:"payKind"`
	Conf       float64 `json:"conf"`
	AllowKind  int     `json:"allowKind"`
	DedKind    int     `json:"dedKind"`
	OtherKind  int     `json:"otherKind"`
	RawMode    int     `json:"rawMode"`
	ArithOK    bool    `json:"arithOK"`
	DescLen    int     `json:"descLen"`
	WholeMode  int     `json:"wholeMode"`
	WholePos   bool    `json:"wholePos"`
}

type dbPSReply struct {
	Op            string `json:"op"`
	Err           bool   `json:"err"`
	Period        string `json:"period,omitempty"`
	ArithOK       bool   `json:"arithOK"`
	TxDay         int    `json:"txDay,omitempty"`
	TxMonth       int    `json:"txMonth,omitempty"`
	Loc           string `json:"loc,omitempty"`
	Issues        int    `json:"issues"`
	HasPayDate    bool   `json:"hasPayDate"`
	Auto          bool   `json:"auto"`
	NeedsMatch    bool   `json:"needsMatch"`
	SanitizedLen  int    `json:"sanitizedLen"`
	SanitizedBad  bool   `json:"sanitizedBad"`
	WholeOK       bool   `json:"wholeOK"`
	SchemaHasDed  bool   `json:"schemaHasDed"`
	SchemaLeaksID bool   `json:"schemaLeaksID"`
}

func dbMoney(mode, base int64) string {
	switch mode {
	case 0:
		return dbBump("16000000", 0)
	case 1:
		return dbBump("16000000", base)
	case 2:
		return "0"
	case 3:
		return "16000000.50"
	case 4:
		return "01"
	case 5:
		return " 7"
	case 6:
		return "-5"
	case 7:
		return "99999999999999999999"
	case 8:
		return "100000000000000000000"
	case 9:
		return "17500000"
	default:
		return "9000000"
	}
}

func dbBuildPayslip(a dbPSAction) payslipExtraction {
	employer := a.Employer
	if a.EmpLen > 0 {
		employer = strings.Repeat("x", a.EmpLen)
	}
	v := payslipExtraction{
		Period:   a.Period,
		Employer: employer,
		NetPay:   "16000000",
		Currency: a.Currency,
		Confidence: a.Conf,
	}
	gross := dbMoney(int64(a.GrossMode), 0)
	if a.GrossMode >= 0 {
		v.GrossPay = &gross
	}
	switch a.NetMode {
	case 0:
		switch a.GrossMode {
		case 9:
			v.NetPay = "16000000"
		case 10:
			v.NetPay = "9000000"
		default:
			v.NetPay = gross
		}
	default:
		v.NetPay = dbMoney(int64(a.NetMode), 0)
		if a.NetMode == 9 {
			v.NetPay = "17500000"
		}
	}
	switch a.PayKind {
	case 0:
		d := "2026-08-25"
		v.PayDate = &d
	case 1:
		d := "2026-09-25"
		v.PayDate = &d
	case 2:
		d := "last Friday"
		v.PayDate = &d
	case 3:
		d := "gajian tanggal dua puluh lima september"
		v.PayDate = &d
	case 4:
		d := "2026-07-01"
		v.PayDate = &d
	default:
		v.PayDate = nil
	}
	switch a.AllowKind {
	case 1:
		v.Allowances = []moneyLine{{Name: "Tunjangan", Amount: "1000000"}}
	case 2:
		v.Allowances = []moneyLine{{Name: "Tunjangan", Amount: "1.5"}}
	}
	switch a.DedKind {
	case 1:
		v.Deductions = []moneyLine{{Name: "Tax", Amount: "1500000"}}
	case 2:
		v.Deductions = []moneyLine{{Name: "Pajak", Amount: "250.000"}}
	case 3:
		v.Deductions = []moneyLine{{Name: "Tax", Amount: "0"}}
	}
	switch a.OtherKind {
	case 1:
		v.OtherComponents = []moneyLine{{Name: "Saldo dompet", Amount: "400000"}}
	case 2:
		v.OtherComponents = []moneyLine{{Name: "Potongan lain", Amount: "-250000"}}
	case 3:
		v.OtherComponents = []moneyLine{{Name: "Lain", Amount: "abc"}}
	case 4:
		v.OtherComponents = []moneyLine{{Name: "Lain", Amount: "1.5"}}
	}
	return v
}

func dbOracleArithGross(v payslipExtraction) bool {
	if v.GrossPay == nil || len(v.OtherComponents) != 0 {
		return false
	}
	g, ok1 := new(big.Int).SetString(*v.GrossPay, 10)
	n, ok2 := new(big.Int).SetString(v.NetPay, 10)
	if !ok1 || !ok2 {
		return false
	}
	allow, ded := big.NewInt(0), big.NewInt(0)
	for _, l := range v.Allowances {
		x, ok := new(big.Int).SetString(l.Amount, 10)
		if !ok {
			return false
		}
		allow.Add(allow, x)
	}
	for _, l := range v.Deductions {
		x, ok := new(big.Int).SetString(l.Amount, 10)
		if !ok {
			return false
		}
		ded.Add(ded, x)
	}
	if ded.Sign() == 0 && allow.Sign() == 0 && g.Cmp(n) == 0 {
		return true
	}
	if new(big.Int).Sub(new(big.Int).Set(g), ded).Cmp(n) == 0 {
		return true
	}
	return new(big.Int).Sub(new(big.Int).Add(new(big.Int).Set(g), allow), ded).Cmp(n) == 0
}

func dbPayslipDef() tearhost.TestDef {
	mk := func(op string, weight int, extra ...tearhost.GenField) tearhost.Choice {
		fs := []tearhost.GenField{{Name: "op", Gen: tearhost.GConst(op)}}
		fs = append(fs, extra...)
		return tearhost.Generated(op, tearhost.GObject(fs...), weight)
	}
	f := func(name string, g tearhost.Raw) tearhost.GenField { return tearhost.GenField{Name: name, Gen: g} }
	confG := tearhost.GElement(0.99, 0.97, 0.9, 0.85, 0.84, 0.5, 0.2, 1.0, 1.2, -0.1)
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "documentb-payslip",
			Description: "payslip validation, arithmetic, period/pay-date bounds, whole money, schema metadata and evidence sanitising",
			MaxSteps:    10,
			Hosts:       []string{"app"},
		},
		NewState: func() any { return &dbPSState{} },
		Open:     func(tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:    func(any) error { return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			b, _ := json.Marshal(map[string]any{"ok": true})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				mk("validate", 6,
					f("period", tearhost.GElement("2026-08", "2026-08", "2026-09", "2026-09", "2026-13", "September 2026 (01/09/26 - 30/09/26)", "2099-08", "2019-01", "2026-12", "2026-9", "2026/09")),
					f("employer", tearhost.GFrequency(tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst("Example")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("   ")}, tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst("")})),
					f("empLen", tearhost.GElement(0, 160, 161, 161, 200)),
					f("netMode", tearhost.GInt(0, 10)),
					f("grossMode", tearhost.GInt(-1, 10)),
					f("currency", tearhost.GElement("IDR", "IDR", "IDR", "USD", "idr", "")),
					f("payKind", tearhost.GInt(0, 5)),
					f("conf", confG),
					f("allowKind", tearhost.GInt(0, 2)),
					f("dedKind", tearhost.GInt(0, 3)),
					f("otherKind", tearhost.GInt(0, 4)),
				),
				mk("employer", 4,
					f("empLen", tearhost.GElement(160, 161, 161, 200, 1)),
					f("employer", tearhost.GElement("Example", "Example", "   ", ""))),
				mk("autoparts", 3,
					f("payKind", tearhost.GElement(0, 1, 5, 5)),
					f("conf", tearhost.GElement(0.99, 0.9, 0.85, 0.84, 0.5)),
					f("grossMode", tearhost.GElement(-1, 0, 10)),
					f("otherKind", tearhost.GInt(0, 2)),
					f("arithOK", tearhost.GBool()),
								),
				mk("wholeschema", 2,
					f("wholeMode", tearhost.GInt(0, 8)),
					f("wholePos", tearhost.GBool()),
				),
				mk("sanitize", 2,
					f("descLen", tearhost.GElement(0, 10, 100, 900)),
					f("rawMode", tearhost.GInt(0, 2)),
				),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var a dbPSAction
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, err
			}
			r := dbPSDo(a)
			w.Send("app", raw)
			b, _ := json.Marshal(r)
			return b, nil
		},
		Reply: dbPSReplyFn,
		Check: func(*tearhost.World) error { return nil },
	}
}

func dbPSDo(a dbPSAction) dbPSReply {
	r := dbPSReply{Op: a.Op}
	switch a.Op {
	case "validate":
		v := dbBuildPayslip(a)
		tx, period, arith, err := validatePayslip(v, dbReceived)
		r.Err = err != nil
		r.ArithOK = arith
		if err == nil {
			r.Period = period.Format("2006-01")
			r.TxDay = tx.Day()
			r.TxMonth = int(tx.Month())
			r.Loc = tx.Location().String()
		}
		r.Issues = len(payslipValidationIssues(v, dbReceived))
		return r
	case "employer":
		v := payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "16000000", Currency: "IDR", Confidence: 0.9}
		if a.EmpLen > 0 {
			v.Employer = strings.Repeat("x", a.EmpLen)
		}
		if a.Employer != "" && a.EmpLen == 0 {
			v.Employer = a.Employer
		}
		if a.Employer == "   " {
			v.Employer = a.Employer
		}
		_, _, _, err := validatePayslip(v, dbReceived)
		r.Err = err != nil
		r.Issues = len(payslipValidationIssues(v, dbReceived))
		return r
	case "autoparts":
		v := payslipExtraction{Period: "2026-09", Employer: "Example", NetPay: "16000000", Currency: "IDR", Confidence: a.Conf}
		if a.GrossMode >= 0 {
			g := "9000000"
			if a.GrossMode == 0 {
				g = "16000000"
			}
			v.GrossPay = &g
		}
		switch a.PayKind {
		case 0:
			d := "2026-08-25"
			v.PayDate = &d
		case 1:
			d := "2026-09-25"
			v.PayDate = &d
		}
		if a.OtherKind >= 1 {
			v.OtherComponents = []moneyLine{{Name: "Saldo dompet", Amount: "400000"}}
		}
		r.HasPayDate = v.PayDate != nil
		r.Auto = payslipAutoConfirmable(v, a.ArithOK)
		r.NeedsMatch = payslipNeedsSalaryMatch(v)
		return r
	case "wholeschema":
		s := dbMoney(int64(a.WholeMode), 0)
		switch a.WholeMode {
		case 5:
			s = strings.Repeat("9", 20)
		case 6:
			s = strings.Repeat("9", 21)
		case 7:
			s = "1" + strings.Repeat("0", 19)
		case 8:
			s = "9223372036854775807"
		}
		_, ok := wholeMoney(s, a.WholePos)
		r.WholeOK = ok
		props, _ := payslipSchema()["properties"].(map[string]any)
		_, r.SchemaHasDed = props["deductions"]
		enc, _ := json.Marshal(payslipSchema())
		r.SchemaLeaksID = strings.Contains(string(enc), "household_id") || strings.Contains(string(enc), "transaction_id")
		return r
	case "sanitize":
		raw := ""
		switch a.RawMode {
		case 0:
			raw = "\x07  a\n\tb  " + strings.Repeat("a", a.DescLen)
		case 1:
			raw = strings.Repeat("x", a.DescLen)
		default:
			raw = "  gaji   september \x00 ok "
		}
		got := sanitizeEvidenceText(raw)
		r.SanitizedLen = utf8.RuneCountInString(got)
		r.SanitizedBad = strings.ContainsAny(got, "\x07\n\t\x00")
		return r
	}
	return r
}

func dbPSReplyFn(w *tearhost.World, sent tearhost.Sent, raw tearhost.Raw) error {
	var a dbPSAction
	if err := json.Unmarshal(sent.Action, &a); err != nil {
		return err
	}
	var r dbPSReply
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	switch a.Op {
	case "validate":
		v := dbBuildPayslip(a)
		period, perErr := time.ParseInLocation("2006-01", v.Period, time.FixedZone("WIB", 7*3600))
		periodOK := perErr == nil && period.Format("2006-01") == v.Period && !period.AddDate(0, 1, 0).Before(dbReceived.AddDate(-2, 0, 0)) && !period.After(dbReceived.Add(60*24*time.Hour))
		payOK := true
		if v.PayDate != nil {
			pd, pdErr := time.ParseInLocation("2006-01-02", *v.PayDate, time.FixedZone("WIB", 7*3600))
			payOK = pdErr == nil && pd.Format("2006-01-02") == *v.PayDate && periodOK && !pd.Before(period.AddDate(0, 0, -7)) && !pd.After(period.AddDate(0, 2, 7))
		}
		linesOK := a.AllowKind != 2 && a.DedKind != 2 && a.OtherKind != 3 && a.OtherKind != 4
		wantValid := periodOK && payOK && linesOK && dbPayslipCanon.MatchString(v.NetPay) &&
			(v.GrossPay == nil || dbPayslipCanon.MatchString(*v.GrossPay)) &&
			v.Currency == "IDR" && v.Confidence >= 0 && v.Confidence <= 1 &&
			strings.TrimSpace(v.Employer) != "" && utf8.RuneCountInString(strings.TrimSpace(v.Employer)) <= 160
		if err := tearhost.ExpectEqual("payslip-validity-oracle", r.Err, !wantValid); err != nil {
			return err
		}
		if !wantValid {
			if err := tearhost.ExpectEqual("payslip-issues-mapped", r.Issues > 0, true); err != nil {
				return err
			}
			return nil
		}
		if err := tearhost.ExpectEqual("payslip-period-roundtrip", r.Period, v.Period); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("payslip-loc-jakarta", r.Loc, "Asia/Jakarta"); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("payslip-arith-oracle", r.ArithOK, dbOracleArithGross(v)); err != nil {
			return err
		}
		if v.PayDate != nil {
			if err := tearhost.ExpectEqual("payslip-payday-kept", r.TxDay, 25); err != nil {
				return err
			}
		} else {
			last := time.Date(period.Year(), period.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
			if err := tearhost.ExpectEqual("payslip-monthend-default", r.TxDay, last); err != nil {
				return err
			}
		}
		return nil
	case "employer":
		employer := "Example"
		if a.EmpLen > 0 {
			employer = strings.Repeat("x", a.EmpLen)
		}
		if a.Employer != "" && a.EmpLen == 0 {
			employer = a.Employer
		}
		if a.Employer == "   " {
			employer = a.Employer
		}
		wantValid := strings.TrimSpace(employer) != "" && utf8.RuneCountInString(strings.TrimSpace(employer)) <= 160
		if err := tearhost.ExpectEqual("payslip-employer-bound", r.Err, !wantValid); err != nil {
			return err
		}
		if !wantValid {
			return tearhost.ExpectEqual("payslip-employer-issues-mapped", r.Issues > 0, true)
		}
		return nil
	case "autoparts":
		wantAuto := a.PayKind <= 1 && a.Conf >= 0.85 && (a.GrossMode == -1 || a.ArithOK)
		if err := tearhost.ExpectEqual("payslip-autoconfirm-floor", r.Auto, wantAuto); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("payslip-autoparts-has-paydate", r.HasPayDate, a.PayKind <= 1); err != nil {
			return err
		}
		checkable := a.GrossMode >= 0 && a.OtherKind == 0
		wantMatch := a.PayKind <= 1 && a.Conf >= 0.85 && a.GrossMode >= 0 && !checkable
		if err := tearhost.ExpectEqual("payslip-salary-match-gate", r.NeedsMatch, wantMatch); err != nil {
			return err
		}
		return nil
	case "wholeschema":
		s := dbMoney(int64(a.WholeMode), 0)
		switch a.WholeMode {
		case 5:
			s = strings.Repeat("9", 20)
		case 6:
			s = strings.Repeat("9", 21)
		case 7:
			s = "1" + strings.Repeat("0", 19)
		case 8:
			s = "9223372036854775807"
		}
		digits := len(s)
		allDigits := digits > 0
		for _, c := range s {
			if c < '0' || c > '9' {
				allDigits = false
			}
		}
		leadOK := true
		if allDigits && digits > 1 && s[0] == '0' {
			leadOK = false
		}
		zero := allDigits && s == "0"
		want := allDigits && leadOK && digits <= 20 && (!a.WholePos || !zero)
		if a.WholeMode == 2 && a.WholePos {
			want = false
		}
		if strings.ContainsAny(s, ". ") || s == "-5" {
			want = false
		}
		if err := tearhost.ExpectEqual("payslip-whole-money-bounds", r.WholeOK, want); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("payslip-deductions-metadata", r.SchemaHasDed, true); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("payslip-schema-no-ids", r.SchemaLeaksID, false); err != nil {
			return err
		}
		return nil
	case "sanitize":
		if err := tearhost.ExpectEqual("payslip-sanitize-capped", r.SanitizedLen <= 500, true); err != nil {
			return err
		}
		if err := tearhost.ExpectEqual("payslip-sanitize-no-control", r.SanitizedBad, false); err != nil {
			return err
		}
		return nil
	}
	return nil
}
