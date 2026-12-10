package testsupport

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

type Trial struct {
	Seed      uint64
	Nonce     uint64
	Stamp     int64
	Prefix    string
	Now       time.Time
	NowNs     uint64
	Household string
	Since     time.Time
}

var trialNonce atomic.Uint64

var processSalt = mix64(uint64(os.Getpid())<<32 ^ uint64(time.Now().UnixNano()))

func NewTrial(ctx tearhost.Ctx, label string) Trial {
	nonce := trialNonce.Add(1) ^ processSalt
	mixed := mix64(ctx.Seed ^ (nonce * 0x9E3779B97F4A7C15))
	stamp := int64(mixed % 900000000000000000)
	if stamp <= 0 {
		stamp = 1
	}
	prefix := sanitize(label)
	if prefix == "" {
		prefix = "tear"
	}
	fullPrefix := fmt.Sprintf("%s-%d-%d", prefix, ctx.Seed, stamp)
	nowNs := ctx.NowNs
	if nowNs == 0 {
		nowNs = 1767225600000000000
	}
	now := time.Unix(0, int64(nowNs)).UTC()
	return Trial{
		Seed:      ctx.Seed,
		Nonce:     nonce,
		Stamp:     stamp,
		Prefix:    fullPrefix,
		Now:       now,
		NowNs:     nowNs,
		Household: fullPrefix + "-hh",
		Since:     now.Add(-24 * time.Hour),
	}
}

func (t Trial) ExternalID(kind string) string {
	return fmt.Sprintf("%s-%s", t.Prefix, sanitize(kind))
}

func (t Trial) Symbol(id string) string {
	return "sym:" + id
}

func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}

func sanitize(s string) string {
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
	return strings.Trim(out, "-_")
}
