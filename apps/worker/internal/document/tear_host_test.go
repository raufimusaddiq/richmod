package document

import (
	"os"
	"testing"

	"github.com/raufimusaddiq/richmod/apps/reviewdomain/tearhost"
)

var tearTests []tearhost.TestDef

func RegisterTear(defs ...tearhost.TestDef) {
	tearTests = append(tearTests, defs...)
}

func ptr(value string) *string { return &value }

func TestTearHost(t *testing.T) {
	if os.Getenv("TEAR_CHANNEL_FDS") == "" && os.Getenv("TEAR_SOCKET") == "" && os.Getenv("TEAR_CHANNEL_ADDR") == "" {
		t.Skip("run under tear")
	}
	if err := tearhost.Serve(tearTests...); err != nil {
		t.Fatal(err)
	}
}
