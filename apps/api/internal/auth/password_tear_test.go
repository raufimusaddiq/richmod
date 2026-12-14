package auth

import (
	"strings"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func init() {
	RegisterTear(purePasswordDef(), purePrincipalDef(), pureGoogleIdentityDef())
}

func purePasswordDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "auth-password-props",
			Description: "hash and verify any password string, reject malformed hashes",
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
				tearhost.Generated("password", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("password")},
					tearhost.GenField{Name: "pw", Gen: tearhost.GElement("short", "12345678901", "123456789012", "a-long-bootstrap-password", "another-password", "", "  spaced pass  ")},
					tearhost.GenField{Name: "guess", Gen: tearhost.GElement("a-long-bootstrap-password", "another-password", "short", "123456789012", "")},
				), 1),
				tearhost.Exact(map[string]any{"op": "hash-verify", "pw": "a-long-bootstrap-password", "guess": "a-long-bootstrap-password"}, 1),
				tearhost.Exact(map[string]any{"op": "hash-verify", "pw": "a-long-bootstrap-password", "guess": "another-password"}, 1),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op    string `json:"op"`
				Pw    string `json:"pw"`
				Guess string `json:"guess"`
			}
			if err := unmarshalJSON(raw, &in); err != nil {
				return nil, err
			}
			if in.Op != "password" && in.Op != "hash-verify" {
				return nil, tearhost.Assert("password-op-known", "unknown op "+in.Op)
			}
			hash, hashErr := HashPassword(in.Pw)
			if hashErr != nil {
				return marshalJSON(map[string]any{"op": in.Op, "pw": in.Pw, "guess": in.Guess, "hashErr": true})
			}
			valid, verifyErr := VerifyPassword(hash, in.Guess)
			dummy, dummyErr := VerifyPassword("$argon2id$v=19$m=65536,t=3,p=2$AAAA$BBBB", in.Guess)
			garbage, garbageErr := VerifyPassword("not-a-hash", in.Guess)
			empty, emptyErr := VerifyPassword("", in.Guess)
			return marshalJSON(map[string]any{
				"op": in.Op, "pw": in.Pw, "guess": in.Guess, "hashErr": false,
				"valid": valid, "verifyErr": verifyErr != nil,
				"dummyValid": dummy, "dummyErr": dummyErr != nil,
				"garbageValid": garbage, "garbageErr": garbageErr != nil,
				"emptyValid": empty, "emptyErr": emptyErr != nil,
			})
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r struct {
				Op        string `json:"op"`
				Pw        string `json:"pw"`
				Guess     string `json:"guess"`
				HashErr   bool   `json:"hashErr"`
				Valid     bool   `json:"valid"`
				VerifyErr bool   `json:"verifyErr"`
				DummyErr  bool   `json:"dummyErr"`
				Garbage   bool   `json:"garbageValid"`
				GarbageE  bool   `json:"garbageErr"`
				Empty     bool   `json:"emptyValid"`
				EmptyE    bool   `json:"emptyErr"`
			}
			if err := unmarshalJSON(reply, &r); err != nil {
				return err
			}
			if len(r.Pw) < 12 {
				if !r.HashErr {
					return tearhost.Assert("short-password-rejected", "HashPassword accepted a password under 12 chars")
				}
				return nil
			}
			if r.HashErr {
				return tearhost.Assert("long-password-hashes", "HashPassword refused a password of 12+ chars")
			}
			if r.VerifyErr {
				return tearhost.Assert("verify-clean-hash", "VerifyPassword errored on a fresh hash")
			}
			if r.Valid != (r.Pw == r.Guess) {
				return tearhost.Assert("hash-roundtrip", "VerifyPassword disagrees with exact password equality")
			}
			if r.DummyErr || r.GarbageE || r.EmptyE {
				if r.Garbage || r.Empty {
					return tearhost.Assert("malformed-hash-refused", "VerifyPassword accepted a malformed hash")
				}
			}
			if !r.DummyErr && !r.GarbageE && !r.EmptyE {
				return tearhost.Assert("malformed-hash-refused", "VerifyPassword silently accepted malformed hashes")
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func unmarshalJSON(raw tearhost.Raw, v any) error {
	return jsonUnmarshal(raw, v)
}

func marshalJSON(v any) (tearhost.Raw, error) {
	return jsonMarshal(v)
}

func purePrincipalDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "auth-principal-props",
			Description: "membership cardinality 0/1/2+ and context normalization",
			MaxSteps:    6,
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
				tearhost.Generated("cardinality", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("cardinality")},
					tearhost.GenField{Name: "n", Gen: tearhost.GInt(0, 3)},
					tearhost.GenField{Name: "role", Gen: tearhost.GElement("OWNER", "MEMBER")},
				), 1),
				tearhost.Generated("context", tearhost.GObject(
					tearhost.GenField{Name: "op", Gen: tearhost.GConst("context")},
					tearhost.GenField{Name: "mode", Gen: tearhost.GElement("bare", "pointer", "full")},
				), 1),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Op   string `json:"op"`
				N    int    `json:"n"`
				Role string `json:"role"`
				Mode string `json:"mode"`
			}
			if err := unmarshalJSON(raw, &in); err != nil {
				return nil, err
			}
			base := Principal{UserID: "user-1", Email: "user@example.test", DisplayName: "User"}
			switch in.Op {
			case "cardinality":
				var ms []Membership
				for i := 0; i < in.N; i++ {
					ms = append(ms, Membership{HouseholdID: "household-1", Role: in.Role})
				}
				p, err := principalWithMemberships(base, ms)
				return marshalJSON(map[string]any{"op": in.Op, "n": in.N, "role": in.Role, "err": err != nil, "has": p.HasHousehold, "hid": p.HouseholdID, "hrole": p.HouseholdRole, "memberlessUser": p.UserID})
			case "context":
				var p Principal
				switch in.Mode {
				case "bare":
					p = Principal{UserID: "user-1"}
				case "pointer":
					p = Principal{UserID: "user-1", Household: &Membership{HouseholdID: "household-1", Role: "OWNER"}}
				default:
					p = Principal{UserID: "user-1", HasHousehold: true, HouseholdID: "household-1", HouseholdRole: "OWNER"}
				}
				got, ok := PrincipalFromContext(ContextWithPrincipal(backgroundCtx(), p))
				return marshalJSON(map[string]any{"op": in.Op, "mode": in.Mode, "ok": ok, "has": got.HasHousehold, "hid": got.HouseholdID, "hrole": got.HouseholdRole, "hnil": got.Household == nil})
			}
			return nil, tearhost.Assert("principal-op-known", "unknown op")
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r struct {
				Op    string `json:"op"`
				N     int    `json:"n"`
				Role  string `json:"role"`
				Mode  string `json:"mode"`
				Err   bool   `json:"err"`
				Has   bool   `json:"has"`
				HID   string `json:"hid"`
				HRole string `json:"hrole"`
				OK    bool   `json:"ok"`
				HNil  bool   `json:"hnil"`
			}
			if err := unmarshalJSON(reply, &r); err != nil {
				return err
			}
			switch r.Op {
			case "cardinality":
				switch {
				case r.N == 0:
					if r.Err || r.Has {
						return tearhost.Assert("zero-memberships-householdless", "zero memberships must stay householdless without error")
					}
				case r.N == 1:
					if r.Err || !r.Has || r.HID != "household-1" || r.HRole != r.Role {
						return tearhost.Assert("one-membership-binds-household", "one membership must bind household and role")
					}
				default:
					if !r.Err || r.Has {
						return tearhost.Assert("many-memberships-invariant", "two-plus memberships must raise the tenant invariant")
					}
				}
			case "context":
				if !r.OK {
					return tearhost.Assert("context-roundtrip", "principal lost through context")
				}
				switch r.Mode {
				case "bare":
					if r.Has {
						return tearhost.Assert("context-bare-householdless", "bare principal gained a household")
					}
				default:
					if !r.Has || r.HID != "household-1" || r.HNil {
						return tearhost.Assert("context-normalizes-household", "household pointer/fields not normalized both ways")
					}
				}
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}

func pureGoogleIdentityDef() tearhost.TestDef {
	return tearhost.TestDef{
		Info: tearhost.TestInfo{
			ID:          "auth-google-identity-props",
			Description: "google claim normalization and display-name derivation",
			MaxSteps:    6,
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
				tearhost.Generated("identity", tearhost.GObject(
					tearhost.GenField{Name: "email", Gen: tearhost.GElement("Budi@Example.TEST", "  budi@example.test ", "long@example.test")},
					tearhost.GenField{Name: "sub", Gen: tearhost.GElement(" sub-1 ", "sub-2", "")},
					tearhost.GenField{Name: "name", Gen: tearhost.GElement(" Budi Santoso ", "", strings.Repeat("x", 130))},
				), 1),
			}, nil
		},
		Act: func(_ *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var in struct {
				Email string `json:"email"`
				Sub   string `json:"sub"`
				Name  string `json:"name"`
			}
			if err := unmarshalJSON(raw, &in); err != nil {
				return nil, err
			}
			email, sub := normalizeGoogleClaims(GoogleClaims{Email: in.Email, Subject: in.Sub})
			name := googleDisplayName(GoogleClaims{Name: in.Name}, email)
			return marshalJSON(map[string]any{"emailIn": in.Email, "subIn": in.Sub, "nameIn": in.Name, "email": email, "sub": sub, "name": name, "runes": len([]rune(name))})
		},
		Reply: func(_ *tearhost.World, _ tearhost.Sent, reply tearhost.Raw) error {
			var r struct {
				EmailIn string `json:"emailIn"`
				SubIn   string `json:"subIn"`
				NameIn  string `json:"nameIn"`
				Email   string `json:"email"`
				Sub     string `json:"sub"`
				Name    string `json:"name"`
				Runes   int    `json:"runes"`
			}
			if err := unmarshalJSON(reply, &r); err != nil {
				return err
			}
			if r.Email != strings.ToLower(strings.TrimSpace(r.EmailIn)) {
				return tearhost.Assert("google-email-normalized", "email not lowercased/trimmed")
			}
			if r.Sub != strings.TrimSpace(r.SubIn) {
				return tearhost.Assert("google-sub-trimmed", "sub not trimmed")
			}
			if r.Runes > 120 {
				return tearhost.Assert("google-name-capped", "display name exceeds 120 runes")
			}
			trimmed := strings.TrimSpace(r.NameIn)
			if trimmed == "" {
				local := r.Email
				if i := strings.Index(r.Email, "@"); i >= 0 {
					local = r.Email[:i]
				}
				if r.Name != local {
					return tearhost.Assert("google-name-from-email", "missing name must fall back to email local part")
				}
			}
			return nil
		},
		Check: func(*tearhost.World) error { return nil },
	}
}
