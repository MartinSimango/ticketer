//go:build unit

package client

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func TestCurrentRuns(t *testing.T) {
	failed := api.AgentRun{Id: "9", Ticket: "A-1", State: api.AgentBroken, CreatedAt: "2026-01-01T10:05", EndedAt: "2026-01-01T10:05"}
	working := api.AgentRun{Id: "7", Ticket: "A-1", State: api.AgentWorking, CreatedAt: "2026-01-01T10:00"}
	pick := func(runs ...api.AgentRun) string { return CurrentRuns(runs)["A-1"].Id }
	assert.Equal(t, "7", pick(failed, working))
	working.State, working.EndedAt = api.AgentStopped, "2026-01-01T10:10"
	assert.Equal(t, "7", pick(failed, working), "what the other start says is over")
	working.EndedAt = "2026-01-01T10:04"
	assert.Equal(t, "9", pick(failed, working))
	assert.Empty(t, CurrentRuns(nil))
}
