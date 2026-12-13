package config

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(configDef())
}

type cfgAction struct {
	Op        string `json:"op"`
	DB        string `json:"db"`
	GoogleID  string `json:"googleId"`
	GoogleSec string `json:"googleSec"`
	Origin    string `json:"origin"`
	Addr      string `json:"addr"`
	Domain    string `json:"domain"`
	DocPath   string `json:"docPath"`
	Protocol  string `json:"protocol"`
}

type cfgReply struct {
	Op      string `json:"op"`
	Err     bool   `json:"err"`
	Address string `json:"address"`
	Origin  string `json:"origin"`
	Secure  bool   `json:"secure"`
	Domain  string `json:"domain"`
	DocPath string `json:"docPath"`
	Proto   string `json:"protocol"`
}

var cfgKeys = []string{
	"DATABASE_URL", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "WEB_ORIGIN", "API_ADDR",
	"EMAIL_INGRESS_DOMAIN", "DOCUMENT_STORAGE_PATH", "LLM_GATEWAY_PROTOCOL",
}

func configDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "config-rules", Description: "required DB, paired Google creds, origin default and secure-cookie scheme, defaults and overrides", MaxSteps: 6, Hosts: []string{"app"}},
		Open:    func(_ tearhost.Ctx) (any, error) { return &struct{}{}, nil },
		Close:   func(any) error { return nil },
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{
				tearhost.Generated("load", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("load")},
					tearhost.GenField{Name: "db", Gen: tearhost.GElement("", "postgres://example")},
					tearhost.GenField{Name: "googleId", Gen: tearhost.GElement("", "client-id")},
					tearhost.GenField{Name: "googleSec", Gen: tearhost.GElement("", "client-secret")},
					tearhost.GenField{Name: "origin", Gen: tearhost.GElement("", "http://localhost:8080", "https://finance.example", "localhost:8080", "https://", "/just/a/path")},
					tearhost.GenField{Name: "addr", Gen: tearhost.GElement("", ":9090")},
					tearhost.GenField{Name: "domain", Gen: tearhost.GElement("", "mail.example")},
					tearhost.GenField{Name: "docPath", Gen: tearhost.GElement("", "/tmp/docs")},
					tearhost.GenField{Name: "protocol", Gen: tearhost.GElement("", "chat")},
				), 3),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var act cfgAction
			if err := json.Unmarshal(raw, &act); err != nil {
				return nil, err
			}
			saved := map[string]string{}
			for _, k := range cfgKeys {
				saved[k] = os.Getenv(k)
			}
			defer func() {
				for k, v := range saved {
					_ = os.Setenv(k, v)
				}
			}()
			_ = os.Setenv("DATABASE_URL", act.DB)
			_ = os.Setenv("GOOGLE_CLIENT_ID", act.GoogleID)
			_ = os.Setenv("GOOGLE_CLIENT_SECRET", act.GoogleSec)
			_ = os.Setenv("WEB_ORIGIN", act.Origin)
			_ = os.Setenv("API_ADDR", act.Addr)
			_ = os.Setenv("EMAIL_INGRESS_DOMAIN", act.Domain)
			_ = os.Setenv("DOCUMENT_STORAGE_PATH", act.DocPath)
			_ = os.Setenv("LLM_GATEWAY_PROTOCOL", act.Protocol)
			cfg, err := LoadAPI()
			wantErr := act.DB == "" || (act.GoogleID == "") != (act.GoogleSec == "") || cfgOriginBad(act.Origin)
			if wantErr != (err != nil) {
				return nil, tearhost.Assert("config-required-and-paired", "db="+act.DB+" gid="+act.GoogleID+" gsec="+act.GoogleSec+" origin="+act.Origin+" err="+errStr(err))
			}
			if err != nil {
				return json.Marshal(cfgReply{Op: act.Op, Err: true})
			}
			if cfg.Address != orDef(act.Addr, ":8080") || cfg.EmailIngressDomain != orDef(act.Domain, "richmod.link") || cfg.DocumentStoragePath != orDef(act.DocPath, "/var/lib/finance/attachments") || cfg.LLMGatewayProtocol != orDef(act.Protocol, "responses") {
				return nil, tearhost.Assert("config-defaults-and-overrides", "defaults/overrides wrong")
			}
			wantOrigin := act.Origin
			if wantOrigin == "" {
				wantOrigin = "http://localhost:8080"
			}
			if cfg.WebOrigin != wantOrigin || cfg.SecureCookie != strings.HasPrefix(wantOrigin, "https://") {
				return nil, tearhost.Assert("config-secure-cookie-scheme", "origin/secure mismatch")
			}
			b, _ := json.Marshal(cfgReply{Op: act.Op, Address: cfg.Address, Origin: cfg.WebOrigin, Secure: cfg.SecureCookie, Domain: cfg.EmailIngressDomain, DocPath: cfg.DocumentStoragePath, Proto: cfg.LLMGatewayProtocol})
			return b, nil
		},
	}
}

func cfgOriginBad(o string) bool {
	if o == "" {
		return false
	}
	return !strings.Contains(o, "://") || strings.HasSuffix(o, "://") || strings.HasPrefix(o, "/")
}

func orDef(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func errStr(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
