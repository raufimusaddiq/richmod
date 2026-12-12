package pushsupport

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/netip"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(
		pushNetDef(),
		pushVapidDef(),
	)
}

func pushNetDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "push-netguard", Description: "SSRF guard blocks private/reserved addresses, allows public neighbours", MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated("addr", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("check")},
				tearhost.GenField{Name: "host", Gen: tearhost.GFrequency(
					tearhost.GenWeighted{Weight: 3, Gen: tearhost.GElement(
						"0.0.0.1", "0.255.255.255", "100.64.0.1", "100.127.255.254", "192.0.0.1", "192.0.0.255", "198.18.0.1", "198.19.255.254", "240.0.0.1", "255.255.255.255",
						"127.0.0.1", "10.0.0.1", "192.168.1.1", "172.16.0.1", "169.254.1.1", "::1", "fe80::1", "ff02::1", "2001:db8::1", "::", "::ffff:127.0.0.1", "::ffff:8.8.8.8",
					)},
					tearhost.GenWeighted{Weight: 2, Gen: tearhost.GElement("1.1.1.1", "8.8.8.8", "100.63.255.255", "100.128.0.1", "192.0.1.1", "198.17.255.255", "198.20.0.1", "223.255.255.254", "2606:4700:4700::1111")},
					tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement("", "not-an-ip.invalid")},
					tearhost.GenWeighted{Weight: 1, Gen: tearhost.GObject(
						tearhost.GenField{Name: "0", Gen: tearhost.GInt(0, 255)},
						tearhost.GenField{Name: "1", Gen: tearhost.GInt(0, 255)},
						tearhost.GenField{Name: "2", Gen: tearhost.GInt(0, 255)},
						tearhost.GenField{Name: "3", Gen: tearhost.GInt(0, 255)},
					)},
				)},
				tearhost.GenField{Name: "mapped", Gen: tearhost.GBool()},
			), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o struct {
				Op     string          `json:"op"`
				Host   json.RawMessage `json:"host"`
				Mapped bool            `json:"mapped"`
			}
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			host := addrString(o.Host, o.Mapped)
			blocked := false
			v4 := ""
			if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
				blocked = BlockedAddress(addr.Unmap())
				v4 = addr.Unmap().String()
			} else {
				_, rerr := ResolveAllowed(context.Background(), host)
				blocked = rerr != nil
				v4 = host
			}
			out, _ := json.Marshal(map[string]any{"blocked": blocked, "host": v4})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o struct {
				Host   json.RawMessage `json:"host"`
				Mapped bool            `json:"mapped"`
			}
			_ = json.Unmarshal(sent.Action, &o)
			host := addrString(o.Host, o.Mapped)
			var got struct {
				Blocked bool   `json:"blocked"`
				Host    string `json:"host"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
			if err != nil {
				if !got.Blocked {
					return tearhost.Assert("netguard-rejects-unresolvable", host)
				}
				return nil
			}
			addr = addr.Unmap()
			wantBlocked := wantBlockedAddr(addr)
			if got.Blocked != wantBlocked {
				return tearhost.Assert("netguard-verdict", host+" blocked="+boolStr(got.Blocked)+" want "+boolStr(wantBlocked))
			}
			return nil
		},
	}
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func addrString(raw json.RawMessage, mapped bool) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if mapped && strings.Contains(s, ".") && !strings.HasPrefix(s, "::ffff:") {
			return "::ffff:" + s
		}
		return s
	}
	var nums map[string]int64
	if json.Unmarshal(raw, &nums) == nil {
		return netip.AddrFrom4([4]byte{byte(nums["0"]), byte(nums["1"]), byte(nums["2"]), byte(nums["3"])}).String()
	}
	return ""
}

var pushBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
}

func wantBlockedAddr(a netip.Addr) bool {
	if !a.IsGlobalUnicast() || a.IsLoopback() || a.IsPrivate() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	if a.Is4() {
		for _, p := range pushBlockedPrefixes {
			if p.Contains(a) {
				return true
			}
		}
	}
	return false
}

type vapidOp struct {
	Op       string `json:"op"`
	Key      string `json:"key"`
	Subject  string `json:"subject"`
	Endpoint string `json:"endpoint"`
	Valid    bool   `json:"valid"`
}

func pushVapidDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "push-vapid", Description: "VAPID config validates subject/key; authorization JWT verifies ES256", MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("vapid", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("vapid")},
					tearhost.GenField{Name: "valid", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 4, Gen: tearhost.GConst(true)},
						tearhost.GenWeighted{Weight: 2, Gen: tearhost.GConst(false)},
					)},
					tearhost.GenField{Name: "subject", Gen: tearhost.GElement("https://example.com", "mailto:ops@example.com", "", "ftp://x", "https://", "mailto:")},
					tearhost.GenField{Name: "endpoint", Gen: tearhost.GElement("https://push.example.com/send/123", "https://fcm.googleapis.com/fcm/send/abc", "http://localhost:8080/push", "not a url", "")},
				), 5),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o vapidOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			key := vapidTestKey(o.Valid)
			cfg, err := Parse(key, o.Subject)
			out := map[string]any{"parsed": err == nil, "disabled": err == ErrDisabled, "err": errStrOr(err), "subject": o.Subject, "valid": o.Valid, "endpoint": o.Endpoint}
			if err == nil {
				auth, aerr := cfg.Authorization(o.Endpoint)
				out["auth"] = auth
				out["authErr"] = errStrOr(aerr)
				out["pub"] = cfg.PublicKey
				out["pubViaHelper"] = PublicKey(key)
				out["subject2"] = cfg.Subject
			}
			bb, _ := json.Marshal(out)
			w.Send("app", raw)
			return bb, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var o vapidOp
			_ = json.Unmarshal(sent.Action, &o)
			var got struct {
				Parsed       bool   `json:"parsed"`
				Disabled     bool   `json:"disabled"`
				Auth         string `json:"auth"`
				AuthErr      string `json:"authErr"`
				Pub          string `json:"pub"`
				PubViaHelper string `json:"pubViaHelper"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			subjectOK := vapidSubjectOK(o.Subject)
			wantParsed := o.Valid && subjectOK
			if got.Parsed != wantParsed {
				return tearhost.Assert("vapid-parse-verdict", o.Subject+" valid="+boolStr(o.Valid))
			}
			if !wantParsed {
				if !o.Valid || !subjectOK {
					return nil
				}
				return nil
			}
			if got.PubViaHelper != got.Pub || got.Pub == "" {
				return tearhost.Assert("vapid-public-key-roundtrip", "helper mismatch")
			}
			if got.AuthErr != "" || got.Auth == "" {
				epOK := strings.Contains(o.Endpoint, "://") && !strings.Contains(o.Endpoint, " ")
				if epOK {
					return tearhost.Assert("vapid-authorization", "authorization failed for valid endpoint")
				}
				return nil
			}
			return verifyVapidAuth(got.Auth, got.Pub, o.Endpoint, o.Subject)
		},
	}
}

func vapidSubjectOK(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "mailto:") {
		return strings.TrimSpace(strings.TrimPrefix(s, "mailto:")) != ""
	}
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return len(s) > len("https://") && !strings.Contains(s, "@")
	}
	return false
}

func errStrOr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

var vapidKeyOnce string

func vapidTestKey(valid bool) string {
	if vapidKeyOnce == "" {
		raw := make([]byte, 32)
		for i := range raw {
			raw[i] = byte(i + 1)
		}
		vapidKeyOnce = base64.RawURLEncoding.EncodeToString(raw)
	}
	if valid {
		return vapidKeyOnce
	}
	return "bad-key"
}

func verifyVapidAuth(auth, pub, endpoint, subject string) error {
	if !strings.HasPrefix(auth, "vapid t=") || !strings.Contains(auth, ", k=") {
		return tearhost.Assert("vapid-auth-format", auth)
	}
	parts := strings.SplitN(strings.TrimPrefix(auth, "vapid t="), ", k=", 2)
	if len(parts) != 2 || parts[1] != pub {
		return tearhost.Assert("vapid-auth-key-claim", "k mismatch")
	}
	segs := strings.Split(parts[0], ".")
	if len(segs) != 3 {
		return tearhost.Assert("vapid-jwt-segments", parts[0])
	}
	hdr, err := base64.RawURLEncoding.DecodeString(segs[0])
	if err != nil || !strings.Contains(string(hdr), `"alg":"ES256"`) {
		return tearhost.Assert("vapid-jwt-header", string(hdr))
	}
	claimsRaw, err := base64.RawURLEncoding.DecodeString(segs[1])
	if err != nil {
		return tearhost.Assert("vapid-jwt-claims-decode", err.Error())
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if json.Unmarshal(claimsRaw, &claims) != nil {
		return tearhost.Assert("vapid-jwt-claims", string(claimsRaw))
	}
	wantAud := ""
	if idx := strings.Index(endpoint, "://"); idx >= 0 {
		rest := endpoint[idx+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			wantAud = endpoint[:idx+3] + rest[:slash]
		} else {
			wantAud = endpoint
		}
	}
	if claims.Aud != wantAud {
		return tearhost.Assert("vapid-jwt-aud", claims.Aud+" want "+wantAud)
	}
	if claims.Sub != strings.TrimSpace(subject) {
		return tearhost.Assert("vapid-jwt-sub", claims.Sub)
	}
	if claims.Exp <= time.Now().Unix() || claims.Exp > time.Now().Unix()+13*3600 {
		return tearhost.Assert("vapid-jwt-exp-future", "exp out of window")
	}
	pubRaw, err := base64.RawURLEncoding.DecodeString(pub)
	if err != nil || len(pubRaw) != 65 {
		return tearhost.Assert("vapid-pub-len", "pub key wrong size")
	}
	sig, err := base64.RawURLEncoding.DecodeString(segs[2])
	if err != nil || len(sig) != 64 {
		return tearhost.Assert("vapid-sig-len", "sig wrong size")
	}
	x := new(big.Int).SetBytes(pubRaw[1:33])
	y := new(big.Int).SetBytes(pubRaw[33:65])
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	digest := sha256.Sum256([]byte(segs[0] + "." + segs[1]))
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:], r, s) {
		return tearhost.Assert("vapid-sig-verifies", "signature invalid")
	}
	return nil
}
