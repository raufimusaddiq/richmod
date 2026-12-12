package telegram

import (
	"context"
	"testing"
)

func mustExecAgentTest(t *testing.T, f agentIntegrationFixture, ctx context.Context, sql string, args ...any) {
	t.Helper()
	_, err := f.pool.Exec(ctx, sql, args...)
	mustAgentTest(t, err)
}
