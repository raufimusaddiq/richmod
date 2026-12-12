package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(psDef())
}

type psState struct {
	Rounds int `json:"rounds"`
}

type psAction struct {
	Op      string `json:"op"`
	Status  int64  `json:"status"`
	Ep      int64  `json:"ep"`
	Key     int64  `json:"key"`
	Mut     int64  `json:"mut"`
	Payload string `json:"payload"`
}

type psReply struct {
	Op        string   `json:"op"`
	Status    int      `json:"status"`
	Dead      bool     `json:"dead"`
	HasErr    bool     `json:"hasErr"`
	Msg       string   `json:"msg,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	AuthOK    bool     `json:"authOk"`
	EncOK     bool     `json:"encOk"`
	TTL       string   `json:"ttl"`
	CT        string   `json:"ct"`
	Aud       string   `json:"aud"`
	K         string   `json:"k"`
	SendDecOk bool     `json:"sendDecOk"`
	Roundtrip bool     `json:"roundtrip"`
	Pub       string   `json:"pub,omitempty"`
	PlainLen  int      `json:"plainLen"`
	IVecOK    bool     `json:"iVecOk"`
}

type psTap struct {
	mu     sync.Mutex
	paths  []string
	auths  []string
	encs   []string
	ctls   []string
	ttls   []string
	status atomic.Int64
	bodies [][]byte
}

func (t *psTap) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	t.mu.Lock()
	t.paths = append(t.paths, r.URL.Path)
	t.auths = append(t.auths, r.Header.Get("Authorization"))
	t.encs = append(t.encs, r.Header.Get("Content-Encoding"))
	t.ctls = append(t.ctls, r.Header.Get("Content-Type"))
	t.ttls = append(t.ttls, r.Header.Get("TTL"))
	t.bodies = append(t.bodies, body)
	t.mu.Unlock()
	st := int(t.status.Load())
	if st == 0 {
		st = http.StatusCreated
	}
	return &http.Response{StatusCode: st, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header), Request: r}, nil
}

func psDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:     tearhost.TestInfo{ID: "push-send", Description: "VAPID send guards, status mapping, aes128gcm crypto round-trip, public-key derivation", MaxSteps: 10, Hosts: []string{"app"}, Concurrency: 2},
		NewState: func() any { return &psState{} },
		Open: func(ctx tearhost.Ctx) (any, error) {
			return &psTap{}, nil
		},
		Close: func(app any) error { return nil },
		Choices: func(w *tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("send", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("send")},
					tearhost.GenField{Name: "status", Gen: tearhost.GElement(int64(201), int64(201), int64(404), int64(410), int64(500), int64(502))},
					tearhost.GenField{Name: "ep", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst(int64(0))},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement(int64(1), int64(2), int64(3), int64(4), int64(5), int64(6))},
					)},
					tearhost.GenField{Name: "key", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 3, Gen: tearhost.GConst(int64(0))},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GElement(int64(1), int64(2), int64(3))},
					)},
					tearhost.GenField{Name: "payload", Gen: tearhost.GElement("hello", `{"title":"x"}`, "x")},
				), 5),
				tearhost.Generated("crypto", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("crypto")},
					tearhost.GenField{Name: "mut", Gen: tearhost.GFrequency(
						tearhost.GenWeighted{Weight: 2, Gen: tearhost.GConst(int64(0))},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(int64(1))},
						tearhost.GenWeighted{Weight: 1, Gen: tearhost.GConst(int64(2))},
					)},
					tearhost.GenField{Name: "payload", Gen: tearhost.GElement("hello richmod", `{"title":"Tinju","count":3}`, "")},
				), 3),
				tearhost.Generated("pubkey", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("pubkey")},
					tearhost.GenField{Name: "key", Gen: tearhost.GElement(int64(0), int64(1), int64(2))},
				), 1),
			}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			out, err := psRound(w, []tearhost.Raw{raw})
			if err != nil {
				return nil, err
			}
			return out[0], nil
		},
		Round: psRound,
	}
}

func psVapidKey() string {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func psEndpoint(kind int64) string {
	switch kind {
	case 0:
		return "https://1.1.1.1/device"
	case 1:
		return "http://1.1.1.1/device"
	case 2:
		return "https://127.0.0.1/device"
	case 3:
		return "https://10.0.0.1/device"
	case 4:
		return "https://169.254.169.254/latest/meta-data"
	case 5:
		return "not-a-url"
	default:
		return "https://user@1.1.1.1/device"
	}
}

func psSub(ep, p256dh, auth string) Subscription {
	return Subscription{Endpoint: ep, P256DH: p256dh, Auth: auth}
}

func psKeys(key int64) (string, string, *ecdh.PrivateKey, []byte) {
	priv, err := ecdh.P256().NewPrivateKey(must32())
	if err != nil {
		panic(err)
	}
	auth := make([]byte, 16)
	for i := range auth {
		auth[i] = byte(i)
	}
	p256dh := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	authB64 := base64.RawURLEncoding.EncodeToString(auth)
	switch key {
	case 0:
		return p256dh, authB64, priv, auth
	case 1:
		return "bad", authB64, priv, auth
	case 2:
		short := base64.RawURLEncoding.EncodeToString(make([]byte, 16))
		return short, authB64, priv, auth
	default:
		return p256dh, base64.RawURLEncoding.EncodeToString(make([]byte, 8)), priv, auth
	}
}

func must32() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(i + 1)
	}
	return b
}

func psRound(w *tearhost.World, raws []tearhost.Raw) ([]tearhost.Raw, error) {
	acts := make([]psAction, len(raws))
	for i, raw := range raws {
		if err := json.Unmarshal(raw, &acts[i]); err != nil {
			return nil, err
		}
	}
	w.State.(*psState).Rounds++
	vapid, err := NewVAPID(psVapidKey(), "mailto:test@example.invalid")
	if err != nil {
		return nil, err
	}
	replies := make([]psReply, len(acts))
	var wg sync.WaitGroup
	for i := range acts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			replies[i] = psDo(vapid, acts[i])
		}(i)
	}
	wg.Wait()
	for i, act := range acts {
		if err := psJudge(act, replies[i]); err != nil {
			return nil, err
		}
	}
	out := make([]tearhost.Raw, len(replies))
	for i, r := range replies {
		out[i], _ = json.Marshal(r)
	}
	return out, nil
}

func psDo(vapid *VAPID, act psAction) psReply {
	switch act.Op {
	case "pubkey":
		var priv string
		switch act.Key {
		case 0:
			priv = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
		case 1:
			priv = ""
		default:
			priv = "bad"
		}
		return psReply{Op: act.Op, Status: 200, Pub: PublicKey(priv)}
	case "crypto":
		if act.Mut == 2 {
			return psRFCVector()
		}
		p256dh, authB64, priv, authRaw := psKeys(0)
		_ = p256dh
		_ = authB64
		uaPublicB := priv.PublicKey().Bytes()
		authSecret := authRaw
		if act.Mut == 1 {
			authSecret = make([]byte, 16)
			for i := range authSecret {
				authSecret[i] = byte(20 + i)
			}
			uaPublicB = append([]byte(nil), uaPublicB...)
			uaPublicB[10] ^= 0xff
		}
		eph, err := ecdh.P256().GenerateKey(rand.Reader)
		if err != nil {
			return psReply{Op: act.Op, Status: 500}
		}
		salt := make([]byte, 16)
		_, _ = rand.Read(salt)
		body, err := encryptRecord([]byte(act.Payload), uaPublicB, authSecret, eph, salt)
		if err != nil {
			return psReply{Op: act.Op, Status: 500, HasErr: true}
		}
		decrypted, derr := psDecrypt(body, priv, authRaw)
		ok := derr == nil && string(decrypted) == act.Payload
		if act.Mut == 1 {
			ok = derr != nil || string(decrypted) != act.Payload
		}
		return psReply{Op: act.Op, Status: 200, Roundtrip: ok, PlainLen: len(body), IVecOK: true}
	case "send":
		tap := &psTap{}
		tap.status.Store(act.Status)
		client := &http.Client{Transport: tap}
		p256dh, authB64, uaPriv, uaAuth := psKeys(act.Key)
		sub := psSub(psEndpoint(act.Ep), p256dh, authB64)
		sendErr := vapid.Send(context.Background(), client, sub, []byte(act.Payload))
		reply := psReply{Op: "send"}
		tap.mu.Lock()
		reply.Paths = append([]string(nil), tap.paths...)
		if len(tap.auths) > 0 {
			reply.AuthOK = strings.HasPrefix(tap.auths[0], "vapid t=") && strings.Contains(tap.auths[0], ", k=")
			reply.EncOK = tap.encs[0] == "aes128gcm"
			reply.TTL = tap.ttls[0]
			reply.CT = tap.ctls[0]
			parts := strings.SplitN(strings.TrimPrefix(tap.auths[0], "vapid t="), ", k=", 2)
			if len(parts) == 2 {
				reply.K = parts[1]
				segs := strings.Split(parts[0], ".")
				if len(segs) == 3 {
					if raw, err := base64.RawURLEncoding.DecodeString(segs[1]); err == nil {
						var claims struct {
							Aud string `json:"aud"`
						}
						_ = json.Unmarshal(raw, &claims)
						reply.Aud = claims.Aud
					}
				}
			}
			if len(tap.bodies) > 0 && act.Ep == 0 && act.Key == 0 {
				if dec, err := psDecrypt(tap.bodies[0], uaPriv, uaAuth); err == nil && string(dec) == act.Payload {
					reply.SendDecOk = true
				}
			}
		}
		tap.mu.Unlock()
		if sendErr == nil {
			reply.Status = 200
		} else {
			reply.HasErr = true
			var de *DeliveryError
			if ok := asDE(sendErr, &de); ok {
				reply.Status = de.Status
				reply.Dead = de.Dead
				reply.Msg = de.Message
			} else {
				reply.Msg = sendErr.Error()
			}
		}
		return reply
	}
	return psReply{Op: act.Op, Status: -1}
}

func asDE(err error, target **DeliveryError) bool {
	de, ok := err.(*DeliveryError)
	if ok {
		*target = de
	}
	return ok
}

func psDecrypt(body []byte, uaPriv *ecdh.PrivateKey, authSecret []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, fmt.Errorf("short")
	}
	salt := body[:16]
	rs := binary.BigEndian.Uint32(body[16:20])
	if rs != 4096 {
		return nil, fmt.Errorf("record size %d", rs)
	}
	klen := int(body[20])
	if len(body) < 21+klen {
		return nil, fmt.Errorf("short key")
	}
	asPublic := body[21 : 21+klen]
	ct := body[21+klen:]
	asKey, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		return nil, err
	}
	shared, err := uaPriv.ECDH(asKey)
	if err != nil {
		return nil, err
	}
	uaPublic := uaPriv.PublicKey().Bytes()
	prkKey := psHMAC(authSecret, shared)
	keyInfo := append([]byte("WebPush: info\x00"), uaPublic...)
	keyInfo = append(keyInfo, asPublic...)
	ikm := psHMAC(prkKey, append(keyInfo, 1))
	prk := psHMAC(salt, ikm)
	cek := psHMAC(prk, append([]byte("Content-Encoding: aes128gcm\x00"), 1))[:16]
	nonce := psHMAC(prk, append([]byte("Content-Encoding: nonce\x00"), 1))[:12]
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	pt, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, err
	}
	if len(pt) == 0 || pt[len(pt)-1] != 0x02 {
		return nil, fmt.Errorf("delimiter")
	}
	return pt[:len(pt)-1], nil
}

func psHMAC(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func psRFCVector() psReply {
	uaPublic, err1 := base64.RawURLEncoding.DecodeString("BFFcPW6545a5BNP-yn9U_c0MwemXvzddylFa0KbDtANfRTa-OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q")
	auth, err2 := base64.RawURLEncoding.DecodeString("AAECAwQFBgcICQoLDA0ODw")
	ephRaw, err3 := base64.RawURLEncoding.DecodeString("ISIjJCUmJygpKissLS4vMDEyMzQ1Njc4OTo7PD0-P0A")
	salt, err4 := base64.RawURLEncoding.DecodeString("ZGVmZ2hpamtsbW5vcHFycw")
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return psReply{Op: "crypto", Status: 500, IVecOK: false}
	}
	eph, err := ecdh.P256().NewPrivateKey(ephRaw)
	if err != nil {
		return psReply{Op: "crypto", Status: 500, IVecOK: false}
	}
	body, err := encryptRecord([]byte("hello richmod"), uaPublic, auth, eph, salt)
	if err != nil {
		return psReply{Op: "crypto", Status: 500, IVecOK: false}
	}
	want := "6465666768696a6b6c6d6e6f707172730000100041041f140146bfb1b251f84f4ddbe0d4cdcfd77afd984a9520e35794021f8312bb9eec995a08b1fa7704df3dcc0b50a9665263fb7711f95f9f8a449c5096e47c892b08c7c0aa4af0d883e17f192b0124c8a4d6d4f0154a7cc2d8a6c71720a87e"
	got := fmt.Sprintf("%x", body)
	return psReply{Op: "crypto", Status: 200, IVecOK: got == want, PlainLen: len(body)}
}

func psJudge(act psAction, r psReply) error {
	switch act.Op {
	case "pubkey":
		want := ""
		if act.Key == 0 {
			want = "BFFcPW6545a5BNP-yn9U_c0MwemXvzddylFa0KbDtANfRTa-OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q"
		}
		if r.Pub != want {
			return tearhost.Assert("pubkey-derivation", fmt.Sprintf("key=%d got=%q want=%q", act.Key, r.Pub, want))
		}
	case "crypto":
		if act.Mut == 2 {
			if !r.IVecOK {
				return tearhost.Assert("rfc8291-vector", "exact bytes mismatch")
			}
			return nil
		}
		if act.Mut == 0 && !r.Roundtrip {
			return tearhost.Assert("crypto-roundtrip", act.Payload)
		}
		if act.Mut == 1 && r.Roundtrip {
			return tearhost.Assert("crypto-tamper-fails", act.Payload)
		}
		if act.Mut == 0 && r.PlainLen <= 0 {
			return tearhost.Assert("crypto-produces-body", act.Payload)
		}
	case "send":
		blockedEp := act.Ep != 0
		badKey := act.Key != 0
		if blockedEp || badKey {
			if len(r.Paths) != 0 {
				return tearhost.Assert("send-refuses-before-request", fmt.Sprintf("ep=%d key=%d paths=%v", act.Ep, act.Key, r.Paths))
			}
			if !r.HasErr {
				return tearhost.Assert("send-refuses-before-request", "no error on refused send")
			}
			return nil
		}
		if len(r.Paths) != 1 {
			return tearhost.Assert("send-one-request", fmt.Sprintf("paths=%v", r.Paths))
		}
		if !r.AuthOK {
			return tearhost.Assert("send-vapid-authorization", "missing vapid auth")
		}
		if r.TTL != "86400" {
			return tearhost.Assert("send-ttl-header", r.TTL)
		}
		if r.CT != "application/octet-stream" {
			return tearhost.Assert("send-content-type", r.CT)
		}
		if r.Aud != "https://1.1.1.1" {
			return tearhost.Assert("send-jwt-aud", r.Aud)
		}
		wantPub := ""
		if cfg, err := NewVAPID(psVapidKey(), "mailto:test@example.invalid"); err == nil {
			wantPub = cfg.PublicKey()
		}
		if wantPub != "" && r.K != wantPub {
			return tearhost.Assert("send-jwt-k", r.K)
		}
		if !r.SendDecOk {
			return tearhost.Assert("send-body-decrypts", act.Payload)
		}
		if !r.EncOK {
			return tearhost.Assert("send-aes128gcm-header", "content-encoding")
		}
		if act.Status >= 200 && act.Status < 300 {
			if r.HasErr {
				return tearhost.Assert("send-2xx-succeeds", fmt.Sprintf("status=%d msg=%s", r.Status, r.Msg))
			}
			return nil
		}
		if !r.HasErr {
			return tearhost.Assert("send-non2xx-errors", fmt.Sprintf("want error for %d", act.Status))
		}
		if r.Status != int(act.Status) {
			return tearhost.Assert("send-status-echo", fmt.Sprintf("got=%d want=%d", r.Status, act.Status))
		}
		wantDead := act.Status == 404 || act.Status == 410
		if r.Dead != wantDead {
			return tearhost.Assert("send-dead-mapping", fmt.Sprintf("status=%d dead=%v want=%v", act.Status, r.Dead, wantDead))
		}
	}
	return nil
}
