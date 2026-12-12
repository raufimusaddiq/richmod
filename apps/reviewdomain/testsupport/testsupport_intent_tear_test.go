package testsupport

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type trialOp struct {
	Op    string `json:"op"`
	Seed  int64  `json:"seed"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

var trialPrefixRe = regexp.MustCompile(`^[a-z0-9_-]+$`)

func init() {
	RegisterTear(tearhost.TestDef{
		Info:    tearhost.TestInfo{ID: "testsupport-trial", Description: "NewTrial deterministic per seed, stamps strictly increasing, ids sanitized by shape, golden path resolves", MaxSteps: 8, Hosts: []string{"app"}},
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
			zero := NewTrial(tearhost.Ctx{Seed: uint64(o.Seed)}, o.Label)
			seq := make([]int64, 0, 5)
			for i := 0; i < 5; i++ {
				seq = append(seq, UniqueStamp())
			}
			increasing := true
			for i := 1; i < len(seq); i++ {
				if seq[i] <= seq[i-1] {
					increasing = false
				}
			}
			goldenPath, gerr := GoldenPath("model-x", "file.json")
			root, rerr := RepoRoot()
			_, missingErr := ReadGolden("no-such-model-xyz", "nope.json")
			out, _ := json.Marshal(map[string]any{
				"seed": o.Seed, "label": o.Label, "kind": o.Kind,
				"nowNs": a.NowNs, "nowOK": a.Now.Equal(time.Unix(0, int64(a.NowNs)).UTC()),
				"sinceGapH": a.Now.Sub(a.Since).Hours(),
				"prefix": a.Prefix, "household": a.Household, "external": a.ExternalID(o.Kind), "symbol": a.Symbol("x"),
				"samePrefixDifferentNonce": a.Household != b.Household, "stampNonZero": a.Stamp != 0 && b.Stamp != 0,
				"zeroNowNs": zero.NowNs, "zeroNowOK": zero.Now.Equal(time.Unix(0, 1767225600000000000).UTC()),
				"increasing": increasing, "seq": seq,
				"goldenPath": goldenPath, "goldenErr": gerr != nil, "root": root, "rootErr": rerr != nil,
				"missingErr": missingErr != nil,
				"idempotentPrefix": prefixOf(a.Prefix) == prefixOf(a.Prefix),
			})
			w.Send("app", raw)
			return out, nil
		},
		Reply: func(w *tearhost.World, sent tearhost.Sent, reply tearhost.Raw) error {
			var got struct {
				Label                    string  `json:"label"`
				NowNs                    uint64  `json:"nowNs"`
				NowOK                    bool    `json:"nowOK"`
				SinceGapH                float64 `json:"sinceGapH"`
				Prefix                   string  `json:"prefix"`
				Household                string  `json:"household"`
				External                 string  `json:"external"`
				Symbol                   string  `json:"symbol"`
				SamePrefixDifferentNonce bool    `json:"samePrefixDifferentNonce"`
				StampNonZero             bool    `json:"stampNonZero"`
				ZeroNowNs                uint64  `json:"zeroNowNs"`
				ZeroNowOK                bool    `json:"zeroNowOK"`
				Increasing               bool    `json:"increasing"`
				GoldenPath               string  `json:"goldenPath"`
				GoldenErr                bool    `json:"goldenErr"`
				Root                     string  `json:"root"`
				RootErr                  bool    `json:"rootErr"`
				MissingErr               bool    `json:"missingErr"`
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
			if !got.Increasing {
				return tearhost.Assert("unique-stamp-strictly-increasing", "stamp not increasing")
			}
			if got.ZeroNowNs != 1767225600000000000 || !got.ZeroNowOK {
				return tearhost.Assert("trial-zero-nowns-default-epoch", "zero NowNs not defaulted")
			}
			if got.External == "" || !strings.HasPrefix(got.External, got.Prefix+"-") {
				return tearhost.Assert("trial-external-id-prefixed", got.External)
			}
			if got.Symbol != "sym:x" {
				return tearhost.Assert("trial-symbol-prefixed", got.Symbol)
			}
			base := strings.TrimSuffix(got.Household, "-hh")
			sanitized := prefixOf(base)
			if !trialPrefixRe.MatchString(base) || len(sanitized) > 48 || len(sanitized) == 0 {
				return tearhost.Assert("trial-prefix-shape", base)
			}
			if strings.TrimSpace(got.Label) == "" && !strings.HasPrefix(sanitized, "tear") {
				return tearhost.Assert("trial-prefix-blank-fallback-tear", base)
			}
			if strings.HasPrefix(sanitized, "-") || strings.HasSuffix(sanitized, "-") || strings.HasPrefix(sanitized, "_") {
				return tearhost.Assert("trial-prefix-no-edge-separators", base)
			}
			if got.RootErr || got.Root == "" {
				return tearhost.Assert("golden-repo-root-resolves", got.Root)
			}
			wantGolden := filepath.Join(got.Root, "verify", "tear", "golden", "model-x", "file.json")
			if got.GoldenErr || got.GoldenPath != wantGolden {
				return tearhost.Assert("golden-path-under-root", got.GoldenPath)
			}
			if !got.MissingErr {
				return tearhost.Assert("golden-missing-file-errors", "missing golden read succeeded")
			}
			again := NewTrial(tearhost.Ctx{Seed: 1, NowNs: 1767225600000000000}, base)
			if strings.HasPrefix(again.Prefix, "-") || strings.HasSuffix(again.Prefix, "-") {
				return tearhost.Assert("trial-prefix-idempotent-shape", again.Prefix)
			}
			return nil
		},
	})
}

func prefixOf(full string) string {
	parts := strings.Split(full, "-")
	if len(parts) < 3 {
		return full
	}
	return strings.Join(parts[:len(parts)-2], "-")
}
