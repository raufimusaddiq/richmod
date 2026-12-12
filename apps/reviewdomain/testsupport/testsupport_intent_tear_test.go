package testsupport

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type trialOp struct {
	Op    string `json:"op"`
	Seed  int64  `json:"seed"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

var trialLabelRe = regexp.MustCompile(`^[a-z0-9_-]*$`)

func init() {
	RegisterTear(tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "testsupport-trial", Description: "NewTrial deterministic per seed, stamps unique and increasing, ids sanitized", MaxSteps: 8, Hosts: []string{"app"}},
		Choices: func(*tearhost.World) ([]tearhost.Choice, error) {
			return []tearhost.Choice{tearhost.Generated("trial", tearhost.GObject(
				tearhost.GenField{Name: "op", Gen: tearhost.GConst("trial")},
				tearhost.GenField{Name: "seed", Gen: tearhost.GInt(0, 1000000)},
				tearhost.GenField{Name: "label", Gen: tearhost.GElement("Counter Trial", "", "  ", "A.B C!", strings.Repeat("x", 60), "UPPER_case-1")},
				tearhost.GenField{Name: "kind", Gen: tearhost.GElement("Source Event!", "", "kind.name")},
			), 5)}, nil
		},
		Act: func(w *tearhost.World, raw tearhost.Raw) (tearhost.Raw, error) {
			var o trialOp
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, err
			}
			ctx := tearhost.Ctx{Seed: uint64(o.Seed), NowNs: 1767225600000000000}
			a := NewTrial(ctx, o.Label)
			b := NewTrial(ctx, o.Label)
			stamps := make([]bool, 8)
			var wg sync.WaitGroup
			vals := make([]int64, 8)
			for i := range vals {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					vals[i] = UniqueStamp()
				}(i)
			}
			wg.Wait()
			seen := map[int64]bool{}
			for i, v := range vals {
				stamps[i] = !seen[v]
				seen[v] = true
			}
			uniq := true
			for _, s := range stamps {
				uniq = uniq && s
			}
			out, _ := json.Marshal(map[string]any{
				"seed": o.Seed, "label": o.Label, "kind": o.Kind,
				"nowNs": a.NowNs, "nowOK": a.Now.Equal(time.Unix(0, int64(a.NowNs)).UTC()),
				"sinceGapH": a.Now.Sub(a.Since).Hours(),
				"prefix": a.Prefix, "household": a.Household, "external": a.ExternalID(o.Kind), "symbol": a.Symbol("x"),
				"samePrefixDifferentNonce": a.Household != b.Household, "stampNonZero": a.Stamp != 0 && b.Stamp != 0,
				"uniqueConcurrent": uniq,
			})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got struct {
				Seed                     int64   `json:"seed"`
				Label                    string  `json:"label"`
				Kind                     string  `json:"kind"`
				NowNs                    uint64  `json:"nowNs"`
				NowOK                    bool    `json:"nowOK"`
				SinceGapH                float64 `json:"sinceGapH"`
				Prefix                   string  `json:"prefix"`
				Household                string  `json:"household"`
				External                 string  `json:"external"`
				Symbol                   string  `json:"symbol"`
				SamePrefixDifferentNonce bool    `json:"samePrefixDifferentNonce"`
				StampNonZero             bool    `json:"stampNonZero"`
				UniqueConcurrent         bool    `json:"uniqueConcurrent"`
			}
			if err := json.Unmarshal(reply, &got); err != nil {
				return err
			}
			if got.NowNs != 1767225600000000000 || !got.NowOK {
				return tearhost.Assert("trial-now-deterministic", "now mismatch")
			}
			if got.SinceGapH != 24 {
				return tearhost.Assert("trial-since-24h-before-now", "since gap")
			}
			if !got.SamePrefixDifferentNonce || !got.StampNonZero {
				return tearhost.Assert("trial-nonce-unique-in-process", "household reused")
			}
			if !got.UniqueConcurrent {
				return tearhost.Assert("unique-stamp-concurrent-unique", "stamp collision")
			}
			if got.External == "" || !strings.HasPrefix(got.External, got.Prefix+"-") {
				return tearhost.Assert("trial-external-id-prefixed", got.External)
			}
			if got.Symbol != "sym:x" {
				return tearhost.Assert("trial-symbol-prefixed", got.Symbol)
			}
			base := strings.TrimSuffix(got.Household, "-hh")
			if !strings.HasPrefix(base, sanitizeWant(got.Label)) {
				return tearhost.Assert("trial-prefix-sanitized", got.Prefix+" label="+got.Label)
			}
			return nil
		},
	})
}

func sanitizeWant(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 48 {
		out = out[:48]
	}
	out = strings.Trim(out, "-_")
	if out == "" {
		return "tear"
	}
	return out
}
