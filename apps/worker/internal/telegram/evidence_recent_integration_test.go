package telegram

import (
	"context"
	"testing"
)

func ageEvidence(t *testing.T, ctx context.Context, f agentIntegrationFixture, documentID string, minutes int) {
	t.Helper()
	_, err := f.pool.Exec(ctx, `UPDATE document SET created_at=now()-make_interval(mins => $2) WHERE id=$1`, documentID, minutes)
	mustAgentTest(t, err)
}
