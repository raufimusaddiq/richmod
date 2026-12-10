package testsupport

import (
	"testing"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

func TestNewTrialDeterministicFields(t *testing.T) {
	ctx := tearhost.Ctx{Seed: 42, NowNs: 1767225600000000000}
	a := NewTrial(ctx, "Counter Trial")
	if a.NowNs != 1767225600000000000 {
		t.Fatalf("NowNs = %d", a.NowNs)
	}
	if !a.Now.Equal(time.Unix(0, int64(a.NowNs)).UTC()) {
		t.Fatalf("Now = %v", a.Now)
	}
	if a.ExternalID("Source Event!") == "" {
		t.Fatal("empty external id")
	}
	b := NewTrial(ctx, "Counter Trial")
	if a.Household == b.Household {
		t.Fatal("nonces must differ across trials in one process")
	}
	if a.Stamp == 0 || b.Stamp == 0 {
		t.Fatal("stamp must be non-zero")
	}
}
