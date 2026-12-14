package emailingress

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raufimusaddiq/richmod/apps/api/internal/auth"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
	"github.com/raufimusaddiq/richmod/apps/reviewdomain/testsupport"
)

func init() {
	RegisterTear(eiPurePropsDef(), eiModelDef())
}

const (
	eiDomain       = "richmod.link"
	eiSecret       = "secret"
	eiTrustedID    = "mx.test"
	eiUnknownLocal = "h_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

var eiLocalPattern = regexp.MustCompile(`^h_[a-f0-9]{32}$`)

const (
	eiGoodRecipient = "h_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@richmod.link"
	eiOtherRecip    = "h_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb@richmod.link"
	eiGoodHash      = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	eiGoodSig       = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	eiSwapRecipient = "h_eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee@richmod.link"
	eiSwapHash      = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
)

type eiPureAction struct {
	Op         string `json:"op"`
	Variant    int    `json:"variant"`
	Recipient  string `json:"recipient"`
	Envelope   string `json:"envelope"`
	Domain     string `json:"domain"`
	HashStr    string `json:"hashStr"`
	SigStr     string `json:"sigStr"`
	ObjectKey  string `json:"objectKey"`
	Kind       int    `json:"kind"`
	Sender     string `json:"sender"`
	FromCount  int    `json:"fromCount"`
	Depth      int    `json:"depth"`
	SubjectLen int    `json:"subjectLen"`
	Authserv   string `json:"authserv"`
	Dkim       string `json:"dkim"`
	Dmarc      string `json:"dmarc"`
	Aligned    int    `json:"aligned"`
	Comment    int    `json:"comment"`
	Second     int    `json:"second"`
	SubjectTCP int    `json:"subjectKind"`
	URL        string `json:"url"`
	Code       string `json:"code"`
	HTMLLink   int    `json:"htmlLink"`
	Parts      int    `json:"parts"`
	AuthCount  int    `json:"authCount"`
	ArcOnly    int    `json:"arcOnly"`
	NoAuth     int    `json:"noAuth"`
	Future     int    `json:"future"`
	InbKind    int    `json:"inbKind"`
}

type eiPureReply struct {
	Op          string   `json:"op"`
	Variant     int      `json:"variant"`
	Recipient   string   `json:"recipient"`
	Envelope    string   `json:"envelope"`
	Domain      string   `json:"domain"`
	HashStr     string   `json:"hashStr"`
	SigStr      string   `json:"sigStr"`
	ObjectKey   string   `json:"objectKey"`
	Kind        int      `json:"kind"`
	FromCount   int      `json:"fromCount"`
	Depth       int      `json:"depth"`
	ParseOK     bool     `json:"parseOK"`
	SigOK       bool     `json:"sigOK"`
	SigStaleOK  bool     `json:"sigStaleOK"`
	SigFutureOK bool     `json:"sigFutureOK"`
	ContentOK   bool     `json:"contentOK"`
	Sender      string   `json:"sender"`
	SubjectLen  int      `json:"subjectLen"`
	TextBody    string   `json:"textBody"`
	HTMLVisible string   `json:"htmlVisible"`
	HasAttach   bool     `json:"hasAttach"`
	Trusted     bool     `json:"trusted"`
	Authserv    string   `json:"authserv"`
	Dkim        string   `json:"dkim"`
	Dmarc       string   `json:"dmarc"`
	Aligned     int      `json:"aligned"`
	Comment     int      `json:"comment"`
	ArcOnly     int      `json:"arcOnly"`
	NoAuth      int      `json:"noAuth"`
	Recognized  bool     `json:"recognized"`
	ActionURL   string   `json:"actionURL"`
	ActionCode  string   `json:"actionCode"`
	CodeEcho    string   `json:"codeEcho"`
	URL         string   `json:"url"`
	SubjectTCP  int      `json:"subjectTCP"`
	LocalOK     bool     `json:"localOK"`
	LocalUnique bool     `json:"localUnique"`
	Parts       int      `json:"parts"`
	AuthHdrs    []string `json:"authHdrs"`
	InbKind     int      `json:"inbKind"`
	InbStatus   int      `json:"inbStatus"`
	BodyRead    bool     `json:"bodyRead"`
}

func eiPurePropsDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "emailingress-pure-props",
			Description: "signed ingress headers, MIME parsing, authentication trust, Gmail confirmation detection",
			MaxSteps:    8,
		},
		NewState: func() any { return nil },
		Open: func(_ tearhost.Ctx) (any, error) {
			return &struct{}{}, nil
		},
		Close: func(any) error { return nil },
		Observe: func(any, tearhost.Ctx) tearhost.Raw {
			return tearhost.Raw(`{}`)
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("signed", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("signed")},
					tearhost.GenField{Name: "variant", Gen: tearhost.GInt(0, 5)},
					tearhost.GenField{Name: "future", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "recipient", Gen: tearhost.GElement(eiGoodRecipient, eiOtherRecip)},
					tearhost.GenField{Name: "envelope", Gen: tearhost.GElement("forwarder@test.invalid", "other@test.invalid")},
					tearhost.GenField{Name: "objectKey", Gen: tearhost.GElement("raw/key.eml", "raw/x.eml")},
				), 3),
				tearhost.Generated("headers", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("headers")},
					tearhost.GenField{Name: "recipient", Gen: tearhost.GElement(eiGoodRecipient, "h_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@evil.test", "short", eiSwapRecipient)},
					tearhost.GenField{Name: "envelope", Gen: tearhost.GElement("forwarder@test.invalid", "")},
					tearhost.GenField{Name: "domain", Gen: tearhost.GElement(eiDomain, "other.link")},
					tearhost.GenField{Name: "hashStr", Gen: tearhost.GElement(eiGoodHash, "not-hex", strings.ToUpper(eiGoodHash))},
					tearhost.GenField{Name: "sigStr", Gen: tearhost.GElement(eiGoodSig, "xyz", strings.ToUpper(eiGoodSig))},
					tearhost.GenField{Name: "objectKey", Gen: tearhost.GElement("raw/key.eml", "../escape.eml", "raw//x.eml", "/abs.eml")},
				), 3),
				tearhost.Generated("mime", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("mime")},
					tearhost.GenField{Name: "kind", Gen: tearhost.GInt(0, 5)},
					tearhost.GenField{Name: "sender", Gen: tearhost.GElement("Bank <alerts@example.test>", "alerts@example.test")},
					tearhost.GenField{Name: "fromCount", Gen: tearhost.GInt(1, 2)},
					tearhost.GenField{Name: "depth", Gen: tearhost.GInt(0, 12)},
					tearhost.GenField{Name: "subjectLen", Gen: tearhost.GElement(10, 1024, 5000)},
					tearhost.GenField{Name: "parts", Gen: tearhost.GElement(1, 64, 65, 69)},
					tearhost.GenField{Name: "authCount", Gen: tearhost.GElement(1, 2, 16, 17, 20)},
				), 3),
				tearhost.Generated("auth", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("auth")},
					tearhost.GenField{Name: "authserv", Gen: tearhost.GElement("mx.example", "attacker.test", "mx.example.attacker.test")},
					tearhost.GenField{Name: "dkim", Gen: tearhost.GElement("pass", "fail", "none")},
					tearhost.GenField{Name: "dmarc", Gen: tearhost.GElement("pass", "fail", "none")},
					tearhost.GenField{Name: "aligned", Gen: tearhost.GInt(0, 2)},
					tearhost.GenField{Name: "comment", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "second", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "arcOnly", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "noAuth", Gen: tearhost.GInt(0, 1)},
				), 3),
				tearhost.Generated("inbound", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("inbound")},
					tearhost.GenField{Name: "inbKind", Gen: tearhost.GInt(0, 5)},
				), 2),
				tearhost.Generated("control", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("control")},
					tearhost.GenField{Name: "sender", Gen: tearhost.GElement("forwarding-noreply@google.com", "alerts@google.com", "forwarding-noreply@google.com.evil.test")},
					tearhost.GenField{Name: "subjectKind", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "url", Gen: tearhost.GElement(
						"https://mail-settings.google.com/mail/vf-abc123",
						"https://mail.google.com/mail/vf-abc123",
						"http://mail-settings.google.com/mail/vf-abc123",
						"https://attacker.example/mail/vf-abc123",
						"https://mail-settings.google.com.evil/mail/vf-abc123",
						"https://mail-settings.google.com/other",
						"javascript:alert(1)",
					)},
					tearhost.GenField{Name: "code", Gen: tearhost.GElement("123456", "12345", "123456789", "12345678901234567890")},
					tearhost.GenField{Name: "htmlLink", Gen: tearhost.GInt(0, 1)},
				), 2),
				tearhost.Exact(map[string]any{"op": "auth", "authserv": "mx.example", "dkim": "pass", "dmarc": "fail", "aligned": 0, "comment": 0, "second": 0}, 1),
				tearhost.Exact(map[string]any{"op": "auth", "authserv": "mx.example", "dkim": "fail", "dmarc": "pass", "aligned": 0, "comment": 0, "second": 0}, 1),
				tearhost.Exact(map[string]any{"op": "signed", "variant": 1, "recipient": eiGoodRecipient, "envelope": "forwarder@test.invalid", "objectKey": "raw/key.eml"}, 1),
				tearhost.Exact(map[string]any{"op": "localpart"}, 1),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in eiPureAction
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			out := eiPureReply{Op: in.Op, Variant: in.Variant, Recipient: in.Recipient, Envelope: in.Envelope, Domain: in.Domain, HashStr: in.HashStr, SigStr: in.SigStr, ObjectKey: in.ObjectKey, Kind: in.Kind, FromCount: in.FromCount, Depth: in.Depth, Authserv: in.Authserv, Dkim: in.Dkim, Dmarc: in.Dmarc, Aligned: in.Aligned, Comment: in.Comment, ArcOnly: in.ArcOnly, NoAuth: in.NoAuth, CodeEcho: in.Code, Parts: in.Parts, InbKind: in.InbKind}
			switch in.Op {
			case "signed":
				body := []byte("From: Bank <alerts@example.test>\r\n\r\namount 100")
				digest := sha256.Sum256(body)
				ts := int64(1700000000)
				secret := eiSecret
				recipient := in.Recipient
				hashHex := hex.EncodeToString(digest[:])
				if in.Variant == 1 {
					secret = "wrong-secret"
				}
				if in.Variant == 2 {
					recipient = eiSwapRecipient
					if in.Recipient == eiSwapRecipient {
						recipient = eiGoodRecipient
					}
				}
				if in.Variant == 3 {
					hashHex = eiSwapHash
				}
				canonical := strconv.FormatInt(ts, 10) + "\n" + in.Recipient + "\n" + in.Envelope + "\n" + hex.EncodeToString(digest[:])
				mac := hmac.New(sha256.New, []byte(secret))
				_, _ = mac.Write([]byte(canonical))
				signed, err := parseSignedHeaders(recipient, in.Envelope, strconv.FormatInt(ts, 10), hashHex, hex.EncodeToString(mac.Sum(nil)), in.ObjectKey, eiDomain)
				if err != nil {
					break
				}
				out.ParseOK = true
				out.SigOK = signed.verifySignature(eiSecret, time.Unix(ts, 0)) == nil
				out.SigStaleOK = signed.verifySignature(eiSecret, time.Unix(ts+400, 0)) == nil
				out.SigFutureOK = signed.verifySignature(eiSecret, time.Unix(ts-400, 0)) == nil
				out.ContentOK = signed.verifyContent(body) == nil
			case "headers":
				_, err := parseSignedHeaders(in.Recipient, in.Envelope, "1700000000", in.HashStr, in.SigStr, in.ObjectKey, in.Domain)
				out.ParseOK = err == nil
			case "mime":
				if in.Kind == 5 {
					out.Parts = in.AuthCount
				}
				rawEmail := eiPureMIME(in)
				parsed, err := parseMIME(rawEmail)
				if err != nil {
					break
				}
				out.ParseOK = true
				out.Sender = parsed.Sender
				out.SubjectLen = len(parsed.Subject)
				out.TextBody = parsed.TextBody
				out.HTMLVisible = visibleHTML(parsed.HTMLBody)
				out.HasAttach = strings.Contains(parsed.TextBody+parsed.HTMLBody, "not parsed")
				out.AuthHdrs = parsed.AuthenticationResultsHeaders
			case "auth":
				header := in.Authserv + "; dkim=" + in.Dkim + " header.d=bank.test"
				none := ""
				if in.Aligned == 1 {
					none = " header.from=bank.test"
				} else if in.Aligned == 2 {
					none = " header.from=attacker.test"
				}
				header += "; dmarc=" + in.Dmarc + none
				if in.Comment == 1 {
					header = in.Authserv + "; dkim=none (dkim=pass); dmarc=none (dmarc=pass)"
				}
				headers := []string{header}
				if in.Second == 1 {
					headers = append(headers, "mx.example; dkim=pass; dmarc=pass")
				}
				email := ParsedEmail{Sender: "alerts@bank.test", AuthenticationResultsHeaders: headers}
				if in.ArcOnly == 1 {
					email.AuthenticationResultsHeaders = nil
					email.ARCAuthenticationResults = header
				}
				if in.NoAuth == 1 {
					email.AuthenticationResultsHeaders = nil
				}
				out.Trusted = authTrusted(email, []string{"mx.example"})
				out.ParseOK = true
			case "inbound":
				out.InbStatus, out.BodyRead = eiPureInbound(in.InbKind)
			case "control":
				subject := "Gmail Forwarding Confirmation - Receive Mail from owner@example.com"
				if in.SubjectTCP == 1 {
					subject = "A different Gmail message"
				}
				email := ParsedEmail{Sender: in.Sender, Subject: subject, TextBody: "Confirmation code: " + in.Code + "\n" + in.URL}
				if in.HTMLLink == 1 {
					email.HTMLBody = `<a href="` + in.URL + `">Confirm</a>`
					email.TextBody = "Confirmation code: " + in.Code
				}
				action, ok := detectControlAction(email, [32]byte{7})
				out.Recognized = ok
				if ok {
					out.ActionURL = action.ActionURL
					out.ActionCode = action.ActionCode
				}
				out.URL = in.URL
				out.Sender = in.Sender
				out.SubjectTCP = in.SubjectTCP
			case "localpart":
				first, err1 := randomLocalPart()
				second, err2 := randomLocalPart()
				out.LocalOK = err1 == nil && err2 == nil && eiLocalPattern.MatchString(first) && eiLocalPattern.MatchString(second)
				out.LocalUnique = first != second
			}
			b, err := json.Marshal(out)
			return b, err
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r eiPureReply
			if err := json.Unmarshal(reply, &r); err != nil {
				return err
			}
			switch r.Op {
			case "signed":
				if r.Variant == 0 {
					if !r.ParseOK || !r.SigOK || !r.ContentOK {
						return tearhost.Assert("valid-request-accepted", fmt.Sprintf("parse=%v sig=%v content=%v", r.ParseOK, r.SigOK, r.ContentOK))
					}
				} else if r.Variant == 1 || r.Variant == 2 || r.Variant == 3 {
					if !r.ParseOK || r.SigOK {
						return tearhost.Assert("signature-binds-fields", fmt.Sprintf("variant %d parse=%v sig=%v", r.Variant, r.ParseOK, r.SigOK))
					}
				}
				if r.Variant == 3 && r.ContentOK {
					return tearhost.Assert("content-hash-binds", "tampered content hash still verified content")
				}
				if r.Variant != 3 && r.ParseOK && !r.ContentOK {
					return tearhost.Assert("content-hash-binds", "untampered body failed content verification")
				}
				if r.SigStaleOK {
					return tearhost.Assert("freshness-window", "stale timestamp accepted")
				}
				if r.SigFutureOK {
					return tearhost.Assert("freshness-window", "future timestamp accepted")
				}
				if r.Variant == 4 && !r.SigOK {
					return tearhost.Assert("freshness-window", "fresh timestamp rejected")
				}
			case "headers":
				localPart := r.Recipient
				if at := strings.LastIndex(r.Recipient, "@"); at >= 0 {
					localPart = r.Recipient[:at]
				}
				want := eiLocalPattern.MatchString(localPart) && strings.HasSuffix(r.Recipient, "@"+r.Domain) && r.Envelope != "" && r.HashStr == eiGoodHash && r.SigStr == eiGoodSig && r.ObjectKey == "raw/key.eml"
				if r.ParseOK != want {
					return tearhost.Assert("signed-headers-validated", fmt.Sprintf("parseOK=%v want=%v recipient=%q domain=%q hash=%q sig=%q key=%q envelope=%q", r.ParseOK, want, r.Recipient, r.Domain, r.HashStr, r.SigStr, r.ObjectKey, r.Envelope))
				}
			case "mime":
				switch r.Kind {
				case 0:
					if !r.ParseOK {
						return tearhost.Assert("mime-alternative-parses", "multipart alternative rejected")
					}
					if r.Sender != "alerts@example.test" {
						return tearhost.Assert("mime-sender-parsed", "sender = "+r.Sender)
					}
					if !strings.Contains(r.TextBody, "Amount 100") {
						return tearhost.Assert("mime-alternative-parses", "text part missing: "+r.TextBody)
					}
					if r.HTMLVisible != "Amount 100" {
						return tearhost.Assert("mime-visible-text", "visible html = "+r.HTMLVisible)
					}
					if r.SubjectLen == 0 {
						return tearhost.Assert("mime-subject-decoded", "subject empty after decoding")
					}
				case 1:
					if !r.ParseOK {
						return tearhost.Assert("mime-transfers-decode", "mixed multipart rejected")
					}
					if r.TextBody != "Amount IDR 100" {
						return tearhost.Assert("mime-transfers-decode", "quoted-printable text = "+r.TextBody)
					}
					if r.HTMLVisible != "Amount IDR 100" {
						return tearhost.Assert("mime-transfers-decode", "base64 html visible = "+r.HTMLVisible)
					}
					if r.HasAttach {
						return tearhost.Assert("mime-attachment-excluded", "attachment entered extraction body")
					}
				case 2:
					if r.FromCount == 2 && r.ParseOK {
						return tearhost.Assert("mime-single-sender", "two From headers accepted")
					}
					if r.FromCount == 1 && r.Depth >= 10 && r.ParseOK {
						return tearhost.Assert("mime-depth-bounded", "deeply nested multipart accepted")
					}
					if r.FromCount == 1 && r.Depth <= 3 {
						if !r.ParseOK {
							return tearhost.Assert("mime-nesting-ok", "shallow nesting rejected")
						}
						if !strings.Contains(r.TextBody, "Amount 100") {
							return tearhost.Assert("mime-nesting-ok", "nested text missing: "+r.TextBody)
						}
					}
				case 3:
					if r.ParseOK && r.SubjectLen > 1024 {
						return tearhost.Assert("mime-subject-bounded", fmt.Sprintf("subject %d bytes kept", r.SubjectLen))
					}
				case 4:
					if r.Parts > 63 && r.ParseOK {
						return tearhost.Assert("mime-parts-bounded", fmt.Sprintf("%d extra parts accepted", r.Parts))
					}
					if r.Parts <= 63 && !r.ParseOK {
						return tearhost.Assert("mime-parts-bounded", fmt.Sprintf("%d extra parts rejected", r.Parts))
					}
				case 5:
					if r.HTMLVisible != "Amount 100" {
						return tearhost.Assert("html-hidden-content-dropped", "visible = "+r.HTMLVisible)
					}
					want := r.Parts
					if want < 1 {
						want = 1
					}
					if want > 16 {
						want = 16
					}
					if len(r.AuthHdrs) != want {
						return tearhost.Assert("auth-headers-bounded-ordered", fmt.Sprintf("kept %d headers want %d", len(r.AuthHdrs), want))
					}
					for i, h := range r.AuthHdrs {
						if !strings.Contains(h, fmt.Sprintf("hdr-%d", i)) {
							return tearhost.Assert("auth-headers-bounded-ordered", fmt.Sprintf("header %d = %q", i, h))
						}
					}
				}
			case "inbound":
				wants := []int{http.StatusUnauthorized, http.StatusBadRequest, http.StatusBadRequest, http.StatusBadRequest, http.StatusServiceUnavailable, http.StatusUnauthorized}
				if r.InbKind < 0 || r.InbKind >= len(wants) {
					return tearhost.Assert("inbound-status-class", "unknown kind")
				}
				if r.InbStatus != wants[r.InbKind] {
					return tearhost.Assert("inbound-status-class", fmt.Sprintf("kind %d got %d want %d", r.InbKind, r.InbStatus, wants[r.InbKind]))
				}
				if r.InbKind == 0 && r.BodyRead {
					return tearhost.Assert("inbound-bad-sig-before-body", "body read before signature rejection")
				}
			case "auth":
				want := r.Authserv == "mx.example" && r.Comment == 0 && r.Dkim == "pass" && r.Dmarc == "pass" && r.Aligned != 2 && r.ArcOnly == 0 && r.NoAuth == 0
				if r.Trusted != want {
					return tearhost.Assert("auth-trusted-first-header", fmt.Sprintf("trusted=%v want=%v authserv=%s dkim=%s dmarc=%s aligned=%d comment=%d", r.Trusted, want, r.Authserv, r.Dkim, r.Dmarc, r.Aligned, r.Comment))
				}
			case "control":
				wantRecognized := r.Sender == "forwarding-noreply@google.com" && r.SubjectTCP == 0
				if r.Recognized != wantRecognized {
					return tearhost.Assert("control-recognized-only-gmail", fmt.Sprintf("recognized=%v want=%v sender=%s", r.Recognized, wantRecognized, r.Sender))
				}
				if r.Recognized {
					good := r.URL == "https://mail-settings.google.com/mail/vf-abc123" || r.URL == "https://mail.google.com/mail/vf-abc123"
					wantURL := ""
					if good {
						wantURL = r.URL
					}
					if r.ActionURL != wantURL {
						return tearhost.Assert("control-url-allowlist", fmt.Sprintf("url=%q want=%q", r.ActionURL, wantURL))
					}
					wantCode := r.CodeEcho
					if len(r.CodeEcho) < 6 {
						wantCode = ""
					}
					if r.ActionCode != wantCode {
						return tearhost.Assert("control-code-extracted", fmt.Sprintf("code=%q want=%q", r.ActionCode, wantCode))
					}
				}
			case "localpart":
				if !r.LocalOK {
					return tearhost.Assert("localpart-shape", "generated local part does not match h_<32 hex>")
				}
				if !r.LocalUnique {
					return tearhost.Assert("localpart-unique", "two generated local parts collide")
				}
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func eiPureMIME(in eiPureAction) []byte {
	switch in.Kind {
	case 0:
		return []byte("From: " + in.Sender + "\r\nSubject: =?UTF-8?B?VHJhbnNha3Np?=\r\nMessage-ID: <abc@example.test>\r\nAuthentication-Results: mx.example; dkim=pass; dmarc=pass\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=xyz\r\n\r\n--xyz\r\nContent-Type: text/plain\r\n\r\nAmount 100\r\n--xyz\r\nContent-Type: text/html\r\n\r\n<html><body><b>Amount</b> 100</body></html>\r\n--xyz--\r\n")
	case 1:
		return []byte("From: Alerts <alerts@example.test>\r\nSubject: Mixed\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=mix\r\n\r\n--mix\r\nContent-Type: multipart/alternative; boundary=alt\r\n\r\n--alt\r\nContent-Type: text/plain\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nAmount=20IDR=20100\r\n--alt\r\nContent-Type: text/html\r\nContent-Transfer-Encoding: base64\r\n\r\nPGI+QW1vdW50IElEUiAxMDA8L2I+\r\n--alt--\r\n--mix\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=statement.pdf\r\n\r\nnot parsed\r\n--mix--\r\n")
	case 2:
		var sb strings.Builder
		sb.WriteString("From: Alerts <alerts@example.test>\r\n")
		if in.FromCount == 2 {
			sb.WriteString("From: Spoof <spoof@example.test>\r\n")
		}
		sb.WriteString("Content-Type: multipart/mixed; boundary=b0\r\n\r\n")
		for d := 0; d < in.Depth; d++ {
			sb.WriteString(fmt.Sprintf("--b%d\r\nContent-Type: multipart/mixed; boundary=b%d\r\n\r\n", d, d+1))
		}
		sb.WriteString(fmt.Sprintf("--b%d\r\nContent-Type: text/plain\r\n\r\nAmount 100\r\n", in.Depth))
		for d := in.Depth; d >= 0; d-- {
			sb.WriteString(fmt.Sprintf("--b%d--\r\n", d))
		}
		return []byte(sb.String())
	case 4:
		var sb strings.Builder
		sb.WriteString("From: Alerts <alerts@example.test>\r\nContent-Type: multipart/mixed; boundary=w\r\n\r\n--w\r\nContent-Type: text/plain\r\n\r\nAmount 100\r\n")
		for i := 0; i < in.Parts; i++ {
			sb.WriteString("--w\r\nContent-Type: application/octet-stream\r\n\r\nx\r\n")
		}
		sb.WriteString("--w--\r\n")
		return []byte(sb.String())
	case 5:
		var sb strings.Builder
		sb.WriteString("From: Alerts <alerts@example.test>\r\n")
		for i := 0; i < in.AuthCount; i++ {
			sb.WriteString(fmt.Sprintf("Authentication-Results: hdr-%d; dkim=fail\r\n", i))
		}
		sb.WriteString("Content-Type: text/html\r\n\r\n<html><head><style>.a{color:red}</style></head><body><script>alert(1)</script><template>hidden</template><noscript>no</noscript><p>Amount 100</p></body></html>")
		return []byte(sb.String())
	default:
		return []byte("From: Alerts <alerts@example.test>\r\nSubject: " + strings.Repeat("s", in.SubjectLen) + "\r\nContent-Type: text/plain\r\n\r\nAmount 100")
	}
}

type eiGuardBody struct{ read *bool }

func (g eiGuardBody) Read([]byte) (int, error) {
	*g.read = true
	return 0, io.EOF
}

func (eiGuardBody) Close() error { return nil }

func eiPureInbound(kind int) (int, bool) {
	body := []byte("From: Bank <alerts@example.test>\r\n\r\nAmount 100")
	svc := &Service{domain: eiDomain, trustedAuthservs: []string{eiTrustedID}, now: time.Now}
	secret := eiSecret
	if kind == 4 {
		secret = ""
	}
	h := NewHandler(svc, secret)
	read := false
	var reqBody io.Reader = eiGuardBody{&read}
	if kind != 0 && kind != 4 {
		reqBody = strings.NewReader(string(body))
	}
	req := httptest.NewRequest(http.MethodPost, "/finance/v1/email/inbond", reqBody)
	ct := "message/rfc822"
	if kind == 1 {
		ct = "text/plain"
	}
	req.Header.Set("Content-Type", ct)
	req.Header.Set("X-Richmod-Recipient", eiGoodRecipient)
	req.Header.Set("X-Richmod-Envelope-From", "forwarder@test.invalid")
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-Richmod-Timestamp", ts)
	digest := sha256.Sum256(body)
	hashHex := hex.EncodeToString(digest[:])
	if kind == 2 {
		hashHex = eiSwapHash
	}
	sigSecret := secret
	if kind == 0 || kind == 5 {
		sigSecret = "wrong-secret"
	}
	mac := hmac.New(sha256.New, []byte(sigSecret))
	canonical := ts + "\n" + eiGoodRecipient + "\nforwarder@test.invalid\n" + hashHex
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-Richmod-Content-SHA256", hashHex)
	req.Header.Set("X-Richmod-Signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Richmod-Object-Key", "raw/key.eml")
	if kind == 3 {
		req.Body = io.NopCloser(strings.NewReader("not a mime message at all"))
		bad := sha256.Sum256([]byte("not a mime message at all"))
		req.Header.Set("X-Richmod-Content-SHA256", hex.EncodeToString(bad[:]))
		m2 := hmac.New(sha256.New, []byte(secret))
		canon2 := req.Header.Get("X-Richmod-Timestamp") + "\n" + eiGoodRecipient + "\nforwarder@test.invalid\n" + hex.EncodeToString(bad[:])
		_, _ = m2.Write([]byte(canon2))
		req.Header.Set("X-Richmod-Signature", hex.EncodeToString(m2.Sum(nil)))
		req.ContentLength = int64(len("not a mime message at all"))
	}
	rec := httptest.NewRecorder()
	h.Inbound(rec, req)
	return rec.Code, read
}

type eiContentExpect struct {
	Allowed []string `json:"allowed"`
}

type eiState struct {
	MainStatus       string                     `json:"mainStatus"`
	SendersOn        bool                       `json:"sendersOn"`
	Contents         map[string]eiContentExpect `json:"contents"`
	IngestedMsgKeys  map[string]bool            `json:"ingestedMsgKeys"`
	ProvMsgKeys      map[string]bool            `json:"provMsgKeys"`
	DisabledLocals   []string                   `json:"disabledLocals"`
	UnknownKeys      []eiUnknownRec             `json:"unknownKeys"`
	ControlAttempts  map[string]int             `json:"controlAttempts"`
	ControlDedupe    map[string]bool            `json:"controlDedupe"`
	AcceptedCurrMain bool                       `json:"acceptedCurrMain"`
	AcceptedCurrOth  bool                       `json:"acceptedCurrOth"`
	NoTrustMain      bool                       `json:"noTrustMain"`
}

type eiUnknownRec struct {
	ObjectKey string `json:"objectKey"`
	MsgKey    string `json:"msgKey"`
}

type eiRec struct {
	SenderKind int    `json:"senderKind"`
	ContentIdx int    `json:"contentIdx"`
	AuthKind   int    `json:"authKind"`
	Variant    int    `json:"variant"`
	NoTrust    int    `json:"noTrust"`
	Local      string `json:"local"`
	ObjectKey  string `json:"objectKey"`
}

type eiRowSnap struct {
	ID       string
	Status   string
	Received string
	Address  string
	Count    int
	Found    bool
}

type eiApp struct {
	pool       *pgxpool.Pool
	svc        *Service
	svcNoTrust *Service
	h          *Handler
	hNoTrust   *Handler
	mu         sync.Mutex
	household  string
	user       string
	otherHH    string
	otherUser  string
	mainMarker string
	othMarker  string
	otherLocal string
	otherAddr  string
	lastCursor map[string]string
	lastRec    eiRec
	hasRec     bool
}

type eiAction struct {
	Op           string `json:"op"`
	Role         int    `json:"role"`
	HH           int    `json:"hh"`
	RecipientIdx int    `json:"recipientIdx"`
	SenderKind   int    `json:"senderKind"`
	ContentIdx   int    `json:"contentIdx"`
	AuthKind     int    `json:"authKind"`
	CursorKind   int    `json:"cursorKind"`
	Variant      int    `json:"variant"`
	NoTrust      int    `json:"noTrust"`
	Redeliver    int    `json:"redeliver"`
	ReplayKey    string `json:"replayKey,omitempty"`
	ReplayLocal  string `json:"replayLocal,omitempty"`
}

type eiReply struct {
	Op            string    `json:"op"`
	Status        int       `json:"status"`
	Code          string    `json:"code,omitempty"`
	Local         string    `json:"local,omitempty"`
	ResolvedLocal string    `json:"resolvedLocal,omitempty"`
	HashHex       string    `json:"hashHex,omitempty"`
	MsgKey        string    `json:"msgKey,omitempty"`
	ObjectKey     string    `json:"objectKey,omitempty"`
	RecipientIdx  int       `json:"recipientIdx"`
	SenderKind    int       `json:"senderKind"`
	ContentIdx    int       `json:"contentIdx"`
	AuthKind      int       `json:"authKind"`
	Role          int       `json:"role"`
	HH            int       `json:"hh"`
	CursorKind    int       `json:"cursorKind"`
	NextCursor    string    `json:"nextCursor,omitempty"`
	RowKeys       []string  `json:"rowKeys,omitempty"`
	HasAddress    bool      `json:"hasAddress"`
	AddrStatus    string    `json:"addrStatus,omitempty"`
	Steps         [4]string `json:"steps,omitempty"`
	FwdPresent    bool      `json:"fwdPresent"`
	FwdCode       string    `json:"fwdCode,omitempty"`
	FwdURL        string    `json:"fwdURL,omitempty"`
	Leak          bool      `json:"leak"`
	Variant       int       `json:"variant"`
	NoTrust       int       `json:"noTrust"`
	Redeliver     int       `json:"redeliver"`
	OrigLocal     string    `json:"origLocal,omitempty"`
}

type eiSnap struct {
	StatusByLocal map[string]string
	MainLocal     string
	MainStatus    string
	OldLocal      string
	OtherLocal    string
	SendersOn     bool
	Disabled      []string
	OpenMain      int
	OpenOth       int
}

func eiModelDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "emailingress-model",
			Description: "provision, activate, rotate and deliver mail to provisioned, active, disabled and foreign addresses, two calls at a time",
			MaxSteps:    14,
			Hosts:       []string{"app"},
			Concurrency: 2,
		},
		NewState: func() any {
			return &eiState{
				SendersOn:       true,
				Contents:        map[string]eiContentExpect{},
				IngestedMsgKeys: map[string]bool{},
				ProvMsgKeys:     map[string]bool{},
				ControlAttempts: map[string]int{},
				ControlDedupe:   map[string]bool{},
			}
		},
		Open: eiOpenModel,
		Close: func(app any) error {
			app.(*eiApp).pool.Close()
			return nil
		},
		Observe: func(app any, _ tearhost.Ctx) tearhost.Raw {
			a := app.(*eiApp)
			var deliveries, events int
			_ = a.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM email_ingress_delivery WHERE household_id IN ($1,$2)),(SELECT count(*) FROM source_event WHERE household_id IN ($1,$2))`, a.household, a.otherHH).Scan(&deliveries, &events)
			b, _ := json.Marshal(map[string]any{"deliveries": deliveries, "events": events})
			return b
		},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			role := tearhost.GFrequency(
				tearhost.GenWeighted{Weight: 5, Gen: tearhost.GConst(0)},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(1)},
				tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(2)},
			)
			rolePlain := tearhost.GInt(0, 2)
			return []tearhost.Choice{
				tearhost.Generated("deliver", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("deliver")},
					tearhost.GenField{Name: "recipientIdx", Gen: tearhost.GInt(0, 3)},
					tearhost.GenField{Name: "senderKind", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(0)},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(1)},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(2)},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(3)},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(4)},
						tearhost.GenWeighted{Weight: 4, Gen: tearhost.GConst(5)},
					)},
					tearhost.GenField{Name: "contentIdx", Gen: tearhost.GInt(0, 2)},
					tearhost.GenField{Name: "authKind", Gen: tearhost.GInt(0, 2)},
					tearhost.GenField{Name: "variant", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "noTrust", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "redeliver", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 6, Gen: tearhost.GConst(0)},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(1)},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(2)},
					)},
				), 5),
				tearhost.Generated("provision", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("provision")},
					tearhost.GenField{Name: "role", Gen: role},
				), 2),
				tearhost.Generated("activate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("activate")},
					tearhost.GenField{Name: "role", Gen: role},
				), 2),
				tearhost.Generated("rotate", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("rotate")},
					tearhost.GenField{Name: "role", Gen: role},
				), 3),
				tearhost.Generated("toggle-senders", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("toggle-senders")},
				), 1),
				tearhost.Generated("get-integration", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("get-integration")},
					tearhost.GenField{Name: "role", Gen: rolePlain},
					tearhost.GenField{Name: "hh", Gen: tearhost.GInt(0, 1)},
				), 2),
				tearhost.Generated("list-deliveries", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("list-deliveries")},
					tearhost.GenField{Name: "role", Gen: rolePlain},
					tearhost.GenField{Name: "hh", Gen: tearhost.GInt(0, 1)},
					tearhost.GenField{Name: "cursorKind", Gen: tearhost.GInt(0, 2)},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := eiRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: eiRound,
		Check: eiCheck,
	}
}

func eiOpenModel(ctx tearhost.Ctx) (any, error) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		return nil, fmt.Errorf("TEST_DATABASE_URL is not configured")
	}
	bg := context.Background()
	pool, err := pgxpool.New(bg, url)
	if err != nil {
		return nil, err
	}
	trial := testsupport.NewTrial(ctx, "emailingress-model")
	mkHousehold := func(label, display string) (string, string, error) {
		var hh, user string
		if err := pool.QueryRow(bg, `INSERT INTO household(name) VALUES($1) RETURNING id`, trial.Household+"-"+label).Scan(&hh); err != nil {
			return "", "", err
		}
		if err := pool.QueryRow(bg, `INSERT INTO "user"(email,display_name,password_hash,password_initialized_at) VALUES($1,$2,'unused',now()) RETURNING id`, fmt.Sprintf("%s-%s-%d@example.test", trial.Prefix, label, time.Now().UnixNano()), display).Scan(&user); err != nil {
			return "", "", err
		}
		if _, err := pool.Exec(bg, `INSERT INTO household_member(household_id,user_id,role) VALUES($1,$2,'OWNER')`, hh, user); err != nil {
			return "", "", err
		}
		return hh, user, nil
	}
	household, user, err := mkHousehold("main", "Model")
	if err != nil {
		pool.Close()
		return nil, err
	}
	otherHH, otherUser, err := mkHousehold("other", "Other")
	if err != nil {
		pool.Close()
		return nil, err
	}
	addListener := func(hh, user, sender string, active bool) error {
		_, err := pool.Exec(bg, `INSERT INTO bank_email_listener(household_id,bank_name,sender_address,active,created_by_user_id) VALUES($1,'Bank',$2,$3,$4)`, hh, sender, active, user)
		return err
	}
	if err := addListener(household, user, "alerts@test.invalid", true); err != nil {
		pool.Close()
		return nil, err
	}
	if err := addListener(household, user, "sleepy@test.invalid", false); err != nil {
		pool.Close()
		return nil, err
	}
	if err := addListener(otherHH, otherUser, "alerts@test.invalid", true); err != nil {
		pool.Close()
		return nil, err
	}
	if err := addListener(otherHH, otherUser, "other-alerts@test.invalid", true); err != nil {
		pool.Close()
		return nil, err
	}
	var sourceID string
	if err := pool.QueryRow(bg, `INSERT INTO financial_email_source(household_id,provider_name,sender_address,capabilities,status,created_by_user_id) VALUES($1,'Provider','provider@test.invalid',ARRAY['CASH_MOVEMENT'],'ACTIVE',$2) RETURNING id`, household, user).Scan(&sourceID); err != nil {
		pool.Close()
		return nil, err
	}
	if _, err := pool.Exec(bg, `INSERT INTO email_sender_route(household_id,sender_address,route_kind,financial_source_id,active) VALUES($1,'provider@test.invalid','FINANCIAL',$2,true)`, household, sourceID); err != nil {
		pool.Close()
		return nil, err
	}
	svc := NewService(pool, eiDomain, []string{eiTrustedID})
	svcNoTrust := NewService(pool, eiDomain, nil)
	otherAddr, err := svc.Provision(bg, otherHH, otherUser)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if err := svc.Activate(bg, otherHH, otherUser); err != nil {
		pool.Close()
		return nil, err
	}
	otherLocal := strings.Split(otherAddr.Address, "@")[0]
	return &eiApp{
		pool: pool, svc: svc, svcNoTrust: svcNoTrust, h: NewHandler(svc, eiSecret), hNoTrust: NewHandler(svcNoTrust, eiSecret),
		household: household, user: user, otherHH: otherHH, otherUser: otherUser,
		mainMarker: household[:8], othMarker: otherHH[:8],
		otherLocal: otherLocal, otherAddr: otherAddr.ID,
		lastCursor: map[string]string{},
	}, nil
}

func (a *eiApp) principal(role, hh int) auth.Principal {
	if hh == 1 {
		p := auth.Principal{UserID: a.otherUser, HouseholdID: a.otherHH, HasHousehold: true, HouseholdRole: "OWNER"}
		if role == 1 {
			p.HouseholdRole = "MEMBER"
		}
		if role == 2 {
			return auth.Principal{UserID: a.otherUser}
		}
		return p
	}
	p := auth.Principal{UserID: a.user, HouseholdID: a.household, HasHousehold: true, HouseholdRole: "OWNER"}
	if role == 1 {
		p.HouseholdRole = "MEMBER"
	}
	if role == 2 {
		return auth.Principal{UserID: a.user}
	}
	return p
}

func (a *eiApp) syncDB() eiSnap {
	ctx := context.Background()
	snap := eiSnap{StatusByLocal: map[string]string{eiUnknownLocal: ""}}
	rows2, err := a.pool.Query(ctx, `SELECT household_id::text,local_part,status FROM email_ingress_address WHERE household_id IN ($1,$2) ORDER BY created_at ASC,id ASC`, a.household, a.otherHH)
	if err != nil {
		return snap
	}
	defer rows2.Close()
	var lastDisabledMain string
	for rows2.Next() {
		var hh, local, status string
		if err := rows2.Scan(&hh, &local, &status); err != nil {
			return snap
		}
		snap.StatusByLocal[local] = status
		if hh == a.household {
			if status == "DISABLED" {
				snap.Disabled = append(snap.Disabled, local)
				lastDisabledMain = local
			} else {
				snap.MainLocal = local
				snap.MainStatus = status
			}
		} else {
			snap.OtherLocal = local
		}
	}
	snap.OldLocal = lastDisabledMain
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND status='OPEN'`, a.household).Scan(&snap.OpenMain)
	_ = a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1 AND status='OPEN'`, a.otherHH).Scan(&snap.OpenOth)
	var on bool
	_ = a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bank_email_listener WHERE household_id=$1 AND sender_address='alerts@test.invalid' AND active)`, a.household).Scan(&on)
	snap.SendersOn = on
	a.mu.Lock()
	if snap.OtherLocal == "" {
		snap.OtherLocal = a.otherLocal
	}
	a.mu.Unlock()
	return snap
}

func (a *eiApp) existedStatus(local, hashHex string) string {
	var status string
	_ = a.pool.QueryRow(context.Background(), `SELECT COALESCE((SELECT d.status FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE ad.local_part=$1 AND d.content_sha256=decode($2,'hex') LIMIT 1),'')`, local, hashHex).Scan(&status)
	return status
}

func eiSenderAddr(kind int) string {
	switch kind {
	case 0:
		return "alerts@test.invalid"
	case 1:
		return "other-alerts@test.invalid"
	case 2:
		return "stranger@test.invalid"
	case 3:
		return "provider@test.invalid"
	case 4:
		return "sleepy@test.invalid"
	default:
		return "forwarding-noreply@google.com"
	}
}

func eiRaw(senderKind, contentIdx, authKind, variant int, marker string) []byte {
	sender := eiSenderAddr(senderKind)
	domain := sender[strings.LastIndex(sender, "@")+1:]
	authLine := ""
	switch authKind {
	case 0:
		authLine = "Authentication-Results: mx.test; dkim=pass; dmarc=pass header.from=" + domain + "\r\n"
	case 1:
		authLine = "Authentication-Results: attacker.test; dkim=pass; dmarc=pass header.from=" + domain + "\r\n"
	}
	msgID := fmt.Sprintf("<ei-%s-s%dc%da%d@test.invalid>", marker, senderKind, contentIdx, authKind)
	body := "Amount IDR 100"
	if variant == 1 {
		body = "Amount IDR 200"
	}
	if senderKind == 5 {
		return []byte("From: Gmail Team <forwarding-noreply@google.com>\r\nSubject: (Gmail Forwarding Confirmation - Receive Mail from owner@example.com\r\nMessage-ID: " + msgID + "\r\n" + authLine + "Content-Type: text/html\r\n\r\n<a href=\"https://mail-settings.google.com/mail/vf-abc123\">Confirm</a> Confirmation code: 123456789")
	}
	return []byte("From: Bank <" + sender + ">\r\nSubject: Payment " + strconv.Itoa(contentIdx) + "\r\nMessage-ID: " + msgID + "\r\n" + authLine + "Content-Type: text/plain\r\n\r\n" + body)
}

func eiMsgKey(marker string, act eiAction) string {
	return fmt.Sprintf("%s-s%dc%da%d", marker, act.SenderKind, act.ContentIdx, act.AuthKind)
}

func eiRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	a := w.App.(*eiApp)
	st := w.State.(*eiState)
	acts := make([]eiAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	pre := a.syncDB()
	a.mu.Lock()
	rec, hasRec := a.lastRec, a.hasRec
	a.mu.Unlock()
	preKeys := map[string]eiRowSnap{}
	for i := range acts {
		if acts[i].Op != "deliver" || acts[i].Redeliver == 0 || !hasRec {
			continue
		}
		if rec.Local == eiUnknownLocal {
			continue
		}
		var snap eiRowSnap
		snap.Count = 1
		row := a.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_ingress_delivery WHERE object_key=$1`, rec.ObjectKey)
		_ = row.Scan(&snap.Count)
		if snap.Count != 1 {
			continue
		}
		acts[i].SenderKind = rec.SenderKind
		acts[i].ContentIdx = rec.ContentIdx
		acts[i].AuthKind = rec.AuthKind
		acts[i].Variant = rec.Variant
		acts[i].NoTrust = rec.NoTrust
		acts[i].RecipientIdx = 0
		acts[i].ReplayKey = rec.ObjectKey
		if acts[i].Redeliver == 2 {
			acts[i].ReplayLocal = rec.Local
		}
		if snap.Count == 1 {
			var id, status, received, address string
			if err := a.pool.QueryRow(context.Background(), `SELECT id::text,status,received_at::text,address_id::text FROM email_ingress_delivery WHERE object_key=$1`, rec.ObjectKey).Scan(&id, &status, &received, &address); err == nil {
				snap.ID, snap.Status, snap.Received, snap.Address, snap.Found = id, status, received, address, true
			}
		}
		preKeys[rec.ObjectKey] = snap
	}
	preExisted := map[string]string{}
	for _, act := range acts {
		if act.Op != "deliver" {
			continue
		}
		for _, other := range []bool{false, true} {
			marker := a.mainMarker
			if other {
				marker = a.othMarker
			}
			raw := eiRaw(act.SenderKind, act.ContentIdx, act.AuthKind, act.Variant, marker)
			digest := sha256.Sum256(raw)
			hashHex := hex.EncodeToString(digest[:])
			for _, local := range []string{pre.MainLocal, pre.OldLocal, pre.OtherLocal} {
				if local == "" {
					continue
				}
				key := local + "|" + hashHex
				if _, done := preExisted[key]; !done {
					preExisted[key] = a.existedStatus(local, hashHex)
				}
			}
		}
	}
	replies := make([]eiReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = eiDo(a, acts[i])
		}(i)
	}
	wg.Wait()
	post := a.syncDB()
	if err := eiJudge(a, st, pre, preExisted, post, acts, replies, preKeys); err != nil {
		return nil, err
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func eiDo(a *eiApp, act eiAction) eiReply {
	ctx := context.Background()
	reply := eiReply{Op: act.Op, Role: act.Role, HH: act.HH, RecipientIdx: act.RecipientIdx, SenderKind: act.SenderKind, ContentIdx: act.ContentIdx, AuthKind: act.AuthKind, CursorKind: act.CursorKind}
	serve := func(method string, path string, p auth.Principal, handle func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r = r.WithContext(auth.ContextWithPrincipal(ctx, p))
		rec := httptest.NewRecorder()
		handle(rec, r)
		return rec
	}
	codeOf := func(rec *httptest.ResponseRecorder) string {
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		s, _ := body["code"].(string)
		return s
	}
	switch act.Op {
	case "provision", "activate", "rotate":
		p := a.principal(act.Role, 0)
		var rec *httptest.ResponseRecorder
		switch act.Op {
		case "provision":
			rec = serve(http.MethodPost, "/api/v1/integrations/email-ingress", p, a.h.Integration)
		case "activate":
			rec = serve(http.MethodPost, "/api/v1/integrations/email-ingress/activate", p, a.h.Activate)
		default:
			rec = serve(http.MethodPost, "/api/v1/integrations/email-ingress/rotate", p, a.h.Rotate)
		}
		reply.Status = rec.Code
		reply.Code = codeOf(rec)
		if act.Op != "activate" && rec.Code == http.StatusCreated {
			var addr struct {
				Address string `json:"address"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &addr)
			reply.Local = strings.Split(addr.Address, "@")[0]
		}
	case "toggle-senders":
		var on bool
		_ = a.pool.QueryRow(ctx, `SELECT active FROM bank_email_listener WHERE household_id=$1 AND sender_address='alerts@test.invalid'`, a.household).Scan(&on)
		next := !on
		_, _ = a.pool.Exec(ctx, `UPDATE bank_email_listener SET active=$2 WHERE household_id=$1 AND sender_address='alerts@test.invalid'`, a.household, next)
		status := "DRAFT"
		if next {
			status = "ACTIVE"
		}
		_, _ = a.pool.Exec(ctx, `UPDATE financial_email_source SET status=$2 WHERE household_id=$1 AND sender_address='provider@test.invalid'`, a.household, status)
		_, _ = a.pool.Exec(ctx, `UPDATE email_sender_route SET active=$2 WHERE household_id=$1 AND sender_address='provider@test.invalid'`, a.household, next)
		reply.Status = http.StatusOK
	case "deliver":
		reply.Variant = act.Variant
		reply.NoTrust = act.NoTrust
		pre := a.syncDBLite()
		var local string
		marker := a.mainMarker
		switch act.RecipientIdx {
		case 0:
			local = pre.mainLocal
			if local == "" {
				local = eiUnknownLocal
			}
		case 1:
			local = pre.oldLocal
			if local == "" {
				local = pre.mainLocal
			}
			if local == "" {
				local = eiUnknownLocal
			}
		case 2:
			local = a.otherLocal
			marker = a.othMarker
		default:
			local = eiUnknownLocal
		}
		if act.Redeliver == 2 && act.ReplayLocal != "" {
			local = act.ReplayLocal
			reply.Redeliver = 2
			reply.OrigLocal = act.ReplayLocal
		} else if act.Redeliver == 1 && act.ReplayKey != "" {
			reply.Redeliver = 1
		}
		raw := eiRaw(act.SenderKind, act.ContentIdx, act.AuthKind, act.Variant, marker)
		digest := sha256.Sum256(raw)
		ts := time.Now().UTC().Unix()
		canonical := strconv.FormatInt(ts, 10) + "\n" + local + "@" + eiDomain + "\nforwarder@test.invalid\n" + hex.EncodeToString(digest[:])
		mac := hmac.New(sha256.New, []byte(eiSecret))
		_, _ = mac.Write([]byte(canonical))
		objectKey := fmt.Sprintf("ei/%s/%s-s%dc%da%dv%d.eml", marker, local, act.SenderKind, act.ContentIdx, act.AuthKind, act.Variant)
		if act.ReplayKey != "" {
			objectKey = act.ReplayKey
		}
		req := httptest.NewRequest(http.MethodPost, "/finance/v1/email/inbond", strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "message/rfc822")
		req.Header.Set("X-Richmod-Timestamp", strconv.FormatInt(ts, 10))
		req.Header.Set("X-Richmod-Recipient", local+"@"+eiDomain)
		req.Header.Set("X-Richmod-Envelope-From", "forwarder@test.invalid")
		req.Header.Set("X-Richmod-Content-SHA256", hex.EncodeToString(digest[:]))
		req.Header.Set("X-Richmod-Signature", hex.EncodeToString(mac.Sum(nil)))
		req.Header.Set("X-Richmod-Object-Key", objectKey)
		rec := httptest.NewRecorder()
		if act.NoTrust == 1 {
			a.hNoTrust.Inbound(rec, req)
		} else {
			a.h.Inbound(rec, req)
		}
		reply.Status = rec.Code
		if rec.Code >= 400 {
			reply.Code = rec.Body.String()
		}
		reply.ResolvedLocal = local
		reply.HashHex = hex.EncodeToString(digest[:])
		reply.MsgKey = eiMsgKey(marker, act)
		reply.ObjectKey = objectKey
		if reply.Redeliver == 1 && reply.OrigLocal == "" {
			a.mu.Lock()
			if a.hasRec {
				reply.OrigLocal = a.lastRec.Local
			}
			a.mu.Unlock()
		}
		if reply.Redeliver == 0 && rec.Code == http.StatusAccepted && act.RecipientIdx != 2 && local != eiUnknownLocal {
			var persisted bool
			_ = a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM email_ingress_delivery WHERE object_key=$1)`, objectKey).Scan(&persisted)
			if persisted {
				a.mu.Lock()
				a.lastRec = eiRec{SenderKind: act.SenderKind, ContentIdx: act.ContentIdx, AuthKind: act.AuthKind, Variant: act.Variant, NoTrust: act.NoTrust, Local: local, ObjectKey: objectKey}
				a.hasRec = true
				a.mu.Unlock()
			}
		}
	case "get-integration":
		p := a.principal(act.Role, act.HH)
		rec := serve(http.MethodGet, "/api/v1/integrations/email-ingress", p, a.h.Integration)
		reply.Status = rec.Code
		if rec.Code == http.StatusOK {
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if addrStr, ok := body["address"].(string); ok && addrStr != "" {
				reply.HasAddress = true
				reply.AddrStatus, _ = body["status"].(string)
				if steps, ok := body["steps"].(map[string]any); ok {
					for i, k := range []string{"address", "sender", "forwarding", "activated"} {
						reply.Steps[i], _ = steps[k].(string)
					}
				}
				if fa, ok := body["forwardingAction"].(map[string]any); ok && fa != nil {
					reply.FwdPresent = true
					reply.FwdCode, _ = fa["actionCode"].(string)
					if u, ok := fa["actionUrl"].(string); ok {
						reply.FwdURL = u
					}
				}
			} else if steps, ok := body["steps"].(map[string]any); ok {
				for i, k := range []string{"address", "sender", "forwarding", "activated"} {
					reply.Steps[i], _ = steps[k].(string)
				}
			}
			hhID := a.household
			addrID := ""
			if act.HH == 1 {
				hhID = a.otherHH
				addrID = a.otherAddr
			} else {
				var id string
				_ = a.pool.QueryRow(ctx, `SELECT id::text FROM email_ingress_address WHERE household_id=$1 AND status IN ('PROVISIONED','ACTIVE') LIMIT 1`, a.household).Scan(&id)
				addrID = id
			}
			if strings.Contains(rec.Body.String(), hhID) || (addrID != "" && strings.Contains(rec.Body.String(), addrID)) {
				reply.Leak = true
			}
		}
	case "list-deliveries":
		p := a.principal(act.Role, act.HH)
		cursor := ""
		if act.CursorKind == 1 {
			cursor = "garbage"
		} else if act.CursorKind == 2 {
			a.mu.Lock()
			cursor = a.lastCursor[fmt.Sprint(act.HH)]
			a.mu.Unlock()
		}
		path := "/api/v1/integrations/email-ingress/deliveries"
		if cursor != "" {
			path += "?cursor=" + cursor
		}
		rec := serve(http.MethodGet, path, p, a.h.Deliveries)
		reply.Status = rec.Code
		reply.NextCursor = rec.Header().Get("X-Next-Cursor")
		if rec.Code == http.StatusOK {
			var rows []map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &rows)
			for _, row := range rows {
				for k := range row {
					reply.RowKeys = append(reply.RowKeys, k)
				}
				break
			}
		}
		if act.HH == 0 || act.HH == 1 {
			a.mu.Lock()
			if reply.NextCursor != "" {
				a.lastCursor[fmt.Sprint(act.HH)] = reply.NextCursor
			}
			a.mu.Unlock()
		}
	}
	return reply
}

type eiLite struct {
	mainLocal string
	oldLocal  string
}

func (a *eiApp) syncDBLite() eiLite {
	snap := a.syncDB()
	return eiLite{mainLocal: snap.MainLocal, oldLocal: snap.OldLocal}
}

var eiAllAllowed = []string{"", "PROVISIONED_RECEIVED", "INGESTED", "IGNORED_UNMATCHED", "IGNORED_AUTH", "DUPLICATE"}

func eiJudge(a *eiApp, st *eiState, pre eiSnap, preExisted map[string]string, post eiSnap, acts []eiAction, replies []eiReply, preKeys map[string]eiRowSnap) error {
	mixed := false
	roundHasToggle := false
	roundHasDeliver := false
	roundActivates := 0
	for _, act := range acts {
		if act.Op == "provision" || act.Op == "activate" || act.Op == "rotate" || act.Op == "toggle-senders" {
			mixed = true
		}
		if act.Op == "deliver" {
			roundHasDeliver = true
		}
		if act.Op == "toggle-senders" {
			roundHasToggle = true
		}
		if act.Op == "activate" {
			roundActivates++
		}
	}
	msgGroups := map[string]map[string]bool{}
	for _, r := range replies {
		if r.Op != "deliver" {
			continue
		}
		if msgGroups[r.MsgKey] == nil {
			msgGroups[r.MsgKey] = map[string]bool{}
		}
		msgGroups[r.MsgKey][r.HashHex] = true
	}
	conflictMsg := map[string]bool{}
	for k, v := range msgGroups {
		if len(v) > 1 {
			conflictMsg[k] = true
		}
	}
	type pending struct {
		r       eiReply
		act     eiAction
		allowed []string
		key     string
	}
	var pend []pending
	for i, r := range replies {
		act := acts[i]
		switch r.Op {
		case "provision", "activate", "rotate":
			if r.Status >= 500 {
				return tearhost.Assert("lifecycle-no-5xx", fmt.Sprintf("%s got %d", r.Op, r.Status))
			}
			if r.Role != 0 {
				if r.Status != http.StatusForbidden {
					return tearhost.Assert("lifecycle-owner-required", fmt.Sprintf("%s role %d got %d", r.Op, r.Role, r.Status))
				}
				continue
			}
			if act.Op == "provision" || act.Op == "rotate" {
				if r.Status != http.StatusCreated {
					return tearhost.Assert("provision-accepted", fmt.Sprintf("%s got %d", r.Op, r.Status))
				}
				if !eiLocalPattern.MatchString(r.Local) {
					return tearhost.Assert("address-shape", "local part "+r.Local)
				}
				if !mixed {
					if act.Op == "provision" && pre.MainStatus != "" && r.Local != pre.MainLocal {
						return tearhost.Assert("provision-idempotent", fmt.Sprintf("existing %s replaced by %s", pre.MainLocal, r.Local))
					}
					if act.Op == "rotate" && pre.MainStatus != "" && r.Local == pre.MainLocal {
						return tearhost.Assert("rotate-fresh-address", "rotate returned the old address")
					}
				}
			}
			if act.Op == "activate" {
				if !mixed && !roundHasToggle && roundActivates == 1 && pre.MainStatus == "PROVISIONED" && !pre.SendersOn {
					if r.Status != http.StatusConflict || r.Code != "SENDER_REQUIRED" {
						return tearhost.Assert("activate-needs-sender", fmt.Sprintf("got %d code=%s", r.Status, r.Code))
					}
				} else if !mixed && !roundHasToggle && roundActivates == 1 && pre.MainStatus == "PROVISIONED" && pre.SendersOn {
					if r.Status != http.StatusNoContent {
						return tearhost.Assert("activate-succeeds", fmt.Sprintf("got %d code=%s", r.Status, r.Code))
					}
				} else if !mixed {
					if r.Status != http.StatusConflict || r.Code != "ADDRESS_REQUIRED" {
						return tearhost.Assert("activate-needs-provisioned", fmt.Sprintf("pre=%s got %d code=%s", pre.MainStatus, r.Status, r.Code))
					}
				} else if r.Status != http.StatusNoContent && r.Status != http.StatusConflict {
					return tearhost.Assert("activate-clean", fmt.Sprintf("got %d", r.Status))
				}
			}
		case "deliver":
			if r.Redeliver > 0 && r.ResolvedLocal != eiUnknownLocal {
				if r.Status != http.StatusAccepted {
					return tearhost.Assert("redelivered-object-key-noop", fmt.Sprintf("redeliver mode=%d got %d code=%q resolved=%s orig=%s key=%s", r.Redeliver, r.Status, r.Code, r.ResolvedLocal, r.OrigLocal, r.ObjectKey))
				}
				if snap, ok := preKeys[r.ObjectKey]; ok && snap.Found {
					var count int
					var id, status, received, address string
					_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM email_ingress_delivery WHERE object_key=$1`, r.ObjectKey).Scan(&count)
					if count == 1 {
						_ = a.pool.QueryRow(context.Background(), `SELECT id::text,status,received_at::text,address_id::text FROM email_ingress_delivery WHERE object_key=$1`, r.ObjectKey).Scan(&id, &status, &received, &address)
					}
					strict := r.ResolvedLocal != r.OrigLocal
					if count != 1 || id != snap.ID || (strict && (status != snap.Status || received != snap.Received)) {
						return tearhost.Assert("redelivered-object-key-noop", fmt.Sprintf("key=%s count=%d id=%s/%s status=%s/%s received=%s/%s", r.ObjectKey, count, id, snap.ID, status, snap.Status, received, snap.Received))
					}
					if address != snap.Address {
						return tearhost.Assert("object-key-noop-touches-only-its-row", fmt.Sprintf("key=%s row moved %s->%s", r.ObjectKey, snap.Address, address))
					}
				}
				if r.ResolvedLocal == r.OrigLocal {
					k := r.ResolvedLocal + "|" + r.HashHex
					if exp, ok := st.Contents[k]; ok {
						exp.Allowed = append(exp.Allowed, "PROVISIONED_RECEIVED", "INGESTED", "IGNORED_UNMATCHED", "IGNORED_AUTH", "DUPLICATE")
						st.Contents[k] = exp
					}
				}
				continue
			}
			if r.Status != http.StatusAccepted {
				return tearhost.Assert("inbound-accepted", fmt.Sprintf("deliver got %d code=%q resolved=%s", r.Status, r.Code, r.ResolvedLocal))
			}
			if r.ResolvedLocal == eiUnknownLocal {
				continue
			}
			key := r.ResolvedLocal + "|" + r.HashHex
			status := pre.StatusByLocal[r.ResolvedLocal]
			var allowed []string
			if mixed || conflictMsg[r.MsgKey] {
				allowed = append([]string{}, eiAllAllowed...)
			} else {
				allowed = eiExpectFor(a, st, pre, status, preExisted[key], act, r.MsgKey)
			}
			pend = append(pend, pending{r: r, act: act, allowed: allowed, key: key})
		case "get-integration":
			if r.Role == 2 {
				if r.Status != http.StatusForbidden {
					return tearhost.Assert("integration-household-required", fmt.Sprintf("got %d", r.Status))
				}
				continue
			}
			if r.Status != http.StatusOK {
				return tearhost.Assert("integration-readable", fmt.Sprintf("got %d", r.Status))
			}
			if r.Leak {
				return tearhost.Assert("payload-no-internal-ids", "integration payload exposes household or address id")
			}
			if r.Role == 1 && r.FwdPresent {
				return tearhost.Assert("forwarding-action-owner-only", "member saw the forwarding action")
			}
			if r.Role == 0 && !roundHasDeliver {
				hh := a.household
				if r.HH == 1 {
					hh = a.otherHH
				}
				var dbCode, dbURL string
				var dbHas bool
				_ = a.pool.QueryRow(context.Background(), `SELECT COALESCE(action_code,''),COALESCE(action_url,'') FROM integration_action ia WHERE ia.household_id=$1 AND ia.status='OPEN' AND EXISTS(SELECT 1 FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE d.id=ia.source_delivery_id AND ad.status IN ('PROVISIONED','ACTIVE')) ORDER BY ia.created_at DESC,ia.id DESC LIMIT 1`, hh).Scan(&dbCode, &dbURL)
				err := a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM integration_action ia WHERE ia.household_id=$1 AND ia.status='OPEN' AND EXISTS(SELECT 1 FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE d.id=ia.source_delivery_id AND ad.status IN ('PROVISIONED','ACTIVE')))`, hh).Scan(&dbHas)
				_ = err
				if dbHas != r.FwdPresent {
					return tearhost.Assert("forwarding-action-matches-open", fmt.Sprintf("payload present=%v db=%v", r.FwdPresent, dbHas))
				}
				if dbHas && (r.FwdCode != dbCode || r.FwdURL != dbURL) {
					return tearhost.Assert("forwarding-action-matches-open", fmt.Sprintf("payload code/url %q %q db %q %q", r.FwdCode, r.FwdURL, dbCode, dbURL))
				}
			}
			if !mixed && !roundHasDeliver && r.HH == 0 {
				if pre.MainStatus == "" {
					want := [4]string{StepCurrent, StepBlocked, StepBlocked, StepBlocked}
					if r.Steps != want {
						return tearhost.Assert("checklist-no-address", fmt.Sprintf("steps=%v", r.Steps))
					}
				} else {
					if r.Steps[0] != StepDone {
						return tearhost.Assert("checklist-address-done", fmt.Sprintf("steps=%v", r.Steps))
					}
					wantSender := StepCurrent
					if pre.SendersOn {
						wantSender = StepDone
					}
					if r.Steps[1] != wantSender {
						return tearhost.Assert("checklist-sender-step", fmt.Sprintf("steps=%v sendersOn=%v", r.Steps, pre.SendersOn))
					}
					wantAct := StepBlocked
					if pre.MainStatus == StatusActive {
						wantAct = StepDone
					} else if pre.SendersOn {
						wantAct = StepCurrent
					}
					if r.Steps[3] != wantAct {
						return tearhost.Assert("checklist-activated-step", fmt.Sprintf("steps=%v status=%s", r.Steps, pre.MainStatus))
					}
					if st.AcceptedCurrMain && r.Steps[2] != StepDone {
						return tearhost.Assert("checklist-forwarding-done", fmt.Sprintf("steps=%v", r.Steps))
					}
					if !st.AcceptedCurrMain && r.Steps[2] == StepDone {
						return tearhost.Assert("checklist-forwarding-done", fmt.Sprintf("steps=%v marked done without accepted delivery", r.Steps))
					}
				}
			}
			if !mixed && !roundHasDeliver && r.HH == 1 && r.HasAddress {
				if r.Steps[0] != StepDone || r.Steps[1] != StepDone || r.Steps[3] != StepDone {
					return tearhost.Assert("checklist-other-household", fmt.Sprintf("steps=%v", r.Steps))
				}
			}
		case "list-deliveries":
			if r.Role != 0 {
				if r.Status != http.StatusForbidden {
					return tearhost.Assert("deliveries-owner-required", fmt.Sprintf("role %d got %d", r.Role, r.Status))
				}
				continue
			}
			if r.CursorKind == 1 {
				if r.Status != http.StatusBadRequest {
					return tearhost.Assert("deliveries-invalid-cursor", fmt.Sprintf("got %d", r.Status))
				}
				continue
			}
			if r.Status != http.StatusOK {
				return tearhost.Assert("deliveries-readable", fmt.Sprintf("got %d", r.Status))
			}
			for _, k := range r.RowKeys {
				if k != "status" && k != "reason" && k != "sender" && k != "receivedAt" {
					return tearhost.Assert("deliveries-payload-minimal", "unexpected field "+k)
				}
			}
			hh := a.household
			if r.HH == 1 {
				hh = a.otherHH
			}
			if err := eiWalkDeliveries(a, hh); err != nil {
				return err
			}
		}
	}
	deliverCount, rotateCount := 0, 0
	for _, a2 := range acts {
		if a2.Op == "deliver" {
			deliverCount++
		}
		if a2.Op == "rotate" {
			rotateCount++
		}
	}
	lifecycleRound := (deliverCount == 1 && !mixed) || (rotateCount == 1 && deliverCount == 0 && !roundHasToggle)
	if lifecycleRound {
		idx := 0
		for i, a2 := range acts {
			if a2.Op == "deliver" || a2.Op == "rotate" {
				idx = i
			}
		}
		act := acts[idx]
		r := replies[idx]
		preOpen, postOpen := pre.OpenMain, post.OpenMain
		hh := a.household
		if act.Op == "deliver" && act.RecipientIdx == 2 {
			hh = a.otherHH
			preOpen, postOpen = pre.OpenOth, post.OpenOth
		}
		auditReason := func(reason string) bool {
			var ok bool
			_ = a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM audit_log WHERE household_id=$1 AND action='AUTO_RESOLVE_INTEGRATION_ACTION' AND after_json->>'reason'=$2)`, hh, reason).Scan(&ok)
			return ok
		}
		switch {
		case act.Op == "deliver" && r.Redeliver > 0 && r.ResolvedLocal != r.OrigLocal:
		case act.Op == "deliver" && r.ResolvedLocal != eiUnknownLocal && act.SenderKind == 5 && act.AuthKind == 0 && act.NoTrust == 0 && pre.StatusByLocal[r.ResolvedLocal] == "PROVISIONED":
			if postOpen != preOpen && postOpen != preOpen+1 {
				return tearhost.Assert("control-action-created", fmt.Sprintf("open %d->%d", preOpen, postOpen))
			}
			if postOpen == preOpen {
				marker := a.mainMarker
				if act.RecipientIdx == 2 {
					marker = a.othMarker
				}
				msgID := fmt.Sprintf("<ei-%s-s5c%da0@test.invalid>", marker, act.ContentIdx)
				sum := sha256.Sum256([]byte("gmail-forwarding-confirmation\n" + msgID))
				var exists bool
				_ = a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM integration_action WHERE household_id=$1 AND dedupe_key=$2)`, hh, hex.EncodeToString(sum[:])).Scan(&exists)
				if !exists {
					return tearhost.Assert("control-action-created", "no forwarding action for dedupe key")
				}
			}
		case act.Op == "deliver" && act.SenderKind == 5 && r.ResolvedLocal != eiUnknownLocal:
			if postOpen != preOpen {
				return tearhost.Assert("control-action-not-created", fmt.Sprintf("open %d->%d senderKind=%d auth=%d noTrust=%d preStatus=%s", preOpen, postOpen, act.SenderKind, act.AuthKind, act.NoTrust, pre.StatusByLocal[r.ResolvedLocal]))
			}
		case act.Op == "deliver" && act.SenderKind != 5 && r.ResolvedLocal != eiUnknownLocal && preOpen > 0:
			actual := a.existedStatus(r.ResolvedLocal, r.HashHex)
			if actual == "PROVISIONED_RECEIVED" || actual == "INGESTED" || actual == "DUPLICATE" {
				if postOpen != 0 {
					return tearhost.Assert("forwarding-auto-resolved", fmt.Sprintf("actual=%s open=%d", actual, postOpen))
				}
				if !auditReason("FORWARDING_DELIVERY_RECEIVED") {
					return tearhost.Assert("forwarding-auto-resolved", "missing FORWARDING_DELIVERY_RECEIVED audit")
				}
			} else if actual == "IGNORED_AUTH" || actual == "IGNORED_UNMATCHED" {
				if postOpen != preOpen {
					return tearhost.Assert("rejected-keeps-forwarding-action", fmt.Sprintf("actual=%s open %d->%d", actual, preOpen, postOpen))
				}
			}
		case act.Op == "rotate" && r.Role == 0 && preOpen > 0:
			if postOpen != 0 {
				return tearhost.Assert("rotate-resolves-forwarding-action", fmt.Sprintf("open=%d", postOpen))
			}
			if !auditReason("ADDRESS_ROTATED") {
				return tearhost.Assert("rotate-resolves-forwarding-action", "missing ADDRESS_ROTATED audit")
			}
		}
	}
	for _, p := range pend {
		st.Contents[p.key] = eiContentExpect{Allowed: p.allowed}
	}
	for _, r := range replies {
		if r.Op != "deliver" {
			continue
		}
		if r.ResolvedLocal == eiUnknownLocal {
			st.UnknownKeys = append(st.UnknownKeys, eiUnknownRec{ObjectKey: r.ObjectKey, MsgKey: r.MsgKey})
			continue
		}
		actual := a.existedStatus(r.ResolvedLocal, r.HashHex)
		if actual == "INGESTED" {
			st.IngestedMsgKeys[r.MsgKey] = true
		}
		if actual == "PROVISIONED_RECEIVED" {
			st.ProvMsgKeys[r.MsgKey] = true
		}
		if r.SenderKind == 5 && r.AuthKind == 0 && r.NoTrust == 0 {
			hhKey := a.household
			if r.RecipientIdx == 2 {
				hhKey = a.otherHH
			}
			st.ControlAttempts[hhKey]++
		}
		if r.SenderKind == 5 && r.AuthKind == 0 && r.NoTrust == 0 && actual == "PROVISIONED_RECEIVED" {
			hhKey := a.household
			marker := a.mainMarker
			if r.RecipientIdx == 2 {
				hhKey = a.otherHH
				marker = a.othMarker
			}
			msgID := fmt.Sprintf("<ei-%s-s5c%da0@test.invalid>", marker, r.ContentIdx)
			sum := sha256.Sum256([]byte("gmail-forwarding-confirmation\n" + msgID))
			st.ControlDedupe[hhKey+"|"+hex.EncodeToString(sum[:])] = true
		}
	}
	st.MainStatus = post.MainStatus
	st.SendersOn = post.SendersOn
	for _, local := range post.Disabled {
		found := false
		for _, existing := range st.DisabledLocals {
			if existing == local {
				found = true
				break
			}
		}
		if !found {
			st.DisabledLocals = append(st.DisabledLocals, local)
		}
	}
	st.AcceptedCurrMain = a.acceptedCurr(a.household, post.MainLocal)
	st.AcceptedCurrOth = a.acceptedCurr(a.otherHH, post.OtherLocal)
	return nil
}

func eiExpectFor(a *eiApp, st *eiState, snap eiSnap, status string, existed string, act eiAction, msgKey string) []string {
	if status == "DISABLED" {
		return []string{existed}
	}
	if existed != "" && !(existed == "PROVISIONED_RECEIVED" && status == "ACTIVE") {
		return []string{existed}
	}
	if status == "PROVISIONED" {
		return []string{"PROVISIONED_RECEIVED"}
	}
	if status == "ACTIVE" {
		if act.AuthKind != 0 || act.NoTrust == 1 {
			return []string{"IGNORED_AUTH"}
		}
		wouldIngest := false
		if act.RecipientIdx == 2 {
			wouldIngest = act.SenderKind == 0 || act.SenderKind == 1
		} else {
			wouldIngest = (act.SenderKind == 0 || act.SenderKind == 3) && snap.SendersOn
		}
		if !wouldIngest {
			return []string{"IGNORED_UNMATCHED"}
		}
		if existed == "" && (st.IngestedMsgKeys[msgKey] || st.ProvMsgKeys[msgKey]) {
			return []string{"DUPLICATE"}
		}
		return []string{"INGESTED"}
	}
	return append([]string{}, eiAllAllowed...)
}

func (a *eiApp) acceptedCurr(hh, local string) bool {
	if local == "" {
		return false
	}
	var ok bool
	_ = a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE ad.local_part=$1 AND d.status IN ('PROVISIONED_RECEIVED','INGESTED','DUPLICATE') AND NOT EXISTS(SELECT 1 FROM integration_action ia WHERE ia.source_delivery_id=d.id))`, local).Scan(&ok)
	return ok
}

func eiWalkDeliveries(a *eiApp, hh string) error {
	p := a.principal(0, 0)
	if hh == a.otherHH {
		p = a.principal(0, 1)
	}
	var got []string
	cursor := ""
	for page := 0; page < 20; page++ {
		path := "/api/v1/integrations/email-ingress/deliveries"
		if cursor != "" {
			path += "?cursor=" + cursor
		}
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r = r.WithContext(auth.ContextWithPrincipal(context.Background(), p))
		rec := httptest.NewRecorder()
		a.h.Deliveries(rec, r)
		if rec.Code != http.StatusOK {
			return tearhost.Assert("deliveries-walk", fmt.Sprintf("page got %d", rec.Code))
		}
		var rows []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
			return err
		}
		for _, row := range rows {
			s, _ := row["status"].(string)
			got = append(got, s)
		}
		cursor = rec.Header().Get("X-Next-Cursor")
		if cursor == "" {
			break
		}
		if len(rows) == 0 {
			return tearhost.Assert("deliveries-walk", "empty page with next cursor")
		}
	}
	var want []string
	rows, err := a.pool.Query(context.Background(), `SELECT status FROM email_ingress_delivery WHERE household_id=$1`, hh)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return err
		}
		want = append(want, s)
	}
	sort.Strings(got)
	sort.Strings(want)
	if len(got) != len(want) {
		return tearhost.Assert("deliveries-walk-complete", fmt.Sprintf("walked %d rows want %d", len(got), len(want)))
	}
	for i := range got {
		if got[i] != want[i] {
			return tearhost.Assert("deliveries-walk-complete", fmt.Sprintf("status multiset mismatch at %d", i))
		}
	}
	return nil
}

func (a *eiApp) fwdVisible(hh string) (string, string, bool) {
	var code, url string
	var has bool
	err := a.pool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM integration_action ia WHERE ia.household_id=$1 AND ia.status='OPEN' AND EXISTS(SELECT 1 FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE d.id=ia.source_delivery_id AND ad.status IN ('PROVISIONED','ACTIVE')))`, hh).Scan(&has)
	if err != nil || !has {
		return "", "", false
	}
	_ = a.pool.QueryRow(context.Background(), `SELECT COALESCE(action_code,''),COALESCE(action_url,'') FROM integration_action ia WHERE ia.household_id=$1 AND ia.status='OPEN' AND EXISTS(SELECT 1 FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE d.id=ia.source_delivery_id AND ad.status IN ('PROVISIONED','ACTIVE')) ORDER BY ia.created_at DESC,ia.id DESC LIMIT 1`, hh).Scan(&code, &url)
	return code, url, true
}

func (a *eiApp) integrationFwdPresent(pr auth.Principal) (bool, string, string) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/integrations/email-ingress", nil)
	r = r.WithContext(auth.ContextWithPrincipal(context.Background(), pr))
	rec := httptest.NewRecorder()
	a.h.Integration(rec, r)
	if rec.Code != http.StatusOK {
		return false, "", ""
	}
	var body map[string]any
	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		return false, "", ""
	}
	fa, ok := body["forwardingAction"].(map[string]any)
	if !ok || fa == nil {
		return false, "", ""
	}
	code, _ := fa["actionCode"].(string)
	url, _ := fa["actionUrl"].(string)
	return true, code, url
}

func eiCheck(w *tearhost.World) error {
	a := w.App.(*eiApp)
	st := w.State.(*eiState)
	ctx := context.Background()
	for i, hh := range []string{a.household, a.otherHH} {
		code, url, visible := a.fwdVisible(hh)
		if !visible {
			continue
		}
		if present, _, _ := a.integrationFwdPresent(a.principal(1, i)); present {
			return tearhost.Assert("forwarding-action-owner-only", "member saw the forwarding action")
		}
		present, oCode, oURL := a.integrationFwdPresent(a.principal(0, i))
		if !present || oCode != code || oURL != url {
			return tearhost.Assert("forwarding-action-owner-only", fmt.Sprintf("owner view present=%v code=%q/%q want %q/%q", present, oCode, oURL, code, url))
		}
	}
	for _, hh := range []string{a.household, a.otherHH} {
		var live int
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM email_ingress_address WHERE household_id=$1 AND status IN ('PROVISIONED','ACTIVE')`, hh).Scan(&live); err != nil {
			return err
		}
		if live > 1 {
			return tearhost.Assert("single-live-address", fmt.Sprintf("household has %d live addresses", live))
		}
	}
	for _, local := range st.DisabledLocals {
		var status string
		if err := a.pool.QueryRow(ctx, `SELECT status FROM email_ingress_address WHERE local_part=$1`, local).Scan(&status); err != nil {
			return err
		}
		if status != "DISABLED" {
			return tearhost.Assert("disabled-absorbing", fmt.Sprintf("%s is %s", local, status))
		}
	}
	for key, expect := range st.Contents {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		var status string
		var exists bool
		if err := a.pool.QueryRow(ctx, `SELECT d.status FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE ad.local_part=$1 AND d.content_sha256=decode($2,'hex')`, parts[0], parts[1]).Scan(&status); err == nil {
			exists = true
		}
		if len(expect.Allowed) == 1 && expect.Allowed[0] == "" {
			if exists {
				return tearhost.Assert("no-delivery-expected", fmt.Sprintf("%s has delivery %s", key, status))
			}
			continue
		}
		containsEmpty := false
		allowed := map[string]bool{}
		for _, s := range expect.Allowed {
			if s == "" {
				containsEmpty = true
			}
			allowed[s] = true
		}
		if !exists {
			if !containsEmpty {
				return tearhost.Assert("delivery-status-matches-intent", key+" missing delivery")
			}
			continue
		}
		if !allowed[status] {
			return tearhost.Assert("delivery-status-matches-intent", fmt.Sprintf("%s status=%s allowed=%v", key, status, expect.Allowed))
		}
	}
	rows, err := a.pool.Query(ctx, `SELECT ad.local_part,encode(d.content_sha256,'hex'),d.status FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE d.household_id IN ($1,$2)`, a.household, a.otherHH)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var local, hashHex, status string
		if err := rows.Scan(&local, &hashHex, &status); err != nil {
			return err
		}
		key := local + "|" + hashHex
		if _, ok := st.Contents[key]; !ok {
			return tearhost.Assert("no-phantom-delivery", key+" status="+status)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, hh := range []string{a.household, a.otherHH} {
		var events, ingested int
		if err := a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM source_event WHERE household_id=$1),(SELECT count(DISTINCT encode(content_sha256,'hex')) FROM email_ingress_delivery WHERE household_id=$1 AND status='INGESTED')`, hh).Scan(&events, &ingested); err != nil {
			return err
		}
		if events != ingested {
			return tearhost.Assert("events-match-ingested", fmt.Sprintf("events=%d ingested-distinct=%d", events, ingested))
		}
		var jobs int
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE payload_json->>'source_event_id' IN (SELECT id::text FROM source_event WHERE household_id=$1)`, hh).Scan(&jobs); err != nil {
			return err
		}
		if jobs != events {
			return tearhost.Assert("job-per-event", fmt.Sprintf("jobs=%d events=%d", jobs, events))
		}
		var actions int
		if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action WHERE household_id=$1`, hh).Scan(&actions); err != nil {
			return err
		}
		if actions > st.ControlAttempts[hh] {
			return tearhost.Assert("actions-bounded-by-control-mail", fmt.Sprintf("actions=%d control-attempts=%d", actions, st.ControlAttempts[hh]))
		}
	}
	for key := range st.ControlDedupe {
		parts := strings.SplitN(key, "|", 2)
		var exists bool
		if err := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM integration_action WHERE household_id=$1 AND dedupe_key=$2)`, parts[0], parts[1]).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return tearhost.Assert("control-action-created", key+" missing forwarding action")
		}
	}
	var openDisabled int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM integration_action ia JOIN email_ingress_delivery d ON d.id=ia.source_delivery_id JOIN email_ingress_address ad ON ad.id=d.address_id WHERE ia.status='OPEN' AND ad.status='DISABLED' AND d.household_id IN ($1,$2)`, a.household, a.otherHH).Scan(&openDisabled); err != nil {
		return err
	}
	if openDisabled != 0 {
		return tearhost.Assert("open-action-not-from-disabled", fmt.Sprintf("%d open actions from disabled addresses", openDisabled))
	}
	var noLastReceived int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM email_ingress_delivery d JOIN email_ingress_address ad ON ad.id=d.address_id WHERE d.household_id IN ($1,$2) AND ad.last_received_at IS NULL`, a.household, a.otherHH).Scan(&noLastReceived); err != nil {
		return err
	}
	if noLastReceived != 0 {
		return tearhost.Assert("last-received-tracked", fmt.Sprintf("%d delivered addresses without last_received_at", noLastReceived))
	}
	for _, unk := range st.UnknownKeys {
		var deliveries, events int
		if err := a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM email_ingress_delivery WHERE object_key=$1),(SELECT count(*) FROM source_event WHERE raw_payload_ref='r2://richmod-email-raw/'||$1)`, unk.ObjectKey).Scan(&deliveries, &events); err != nil {
			return err
		}
		if deliveries != 0 || events != 0 {
			return tearhost.Assert("unknown-recipient-no-mutation", fmt.Sprintf("%s deliveries=%d events=%d", unk.ObjectKey, deliveries, events))
		}
	}
	return nil
}
