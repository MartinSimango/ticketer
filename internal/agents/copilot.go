package agents

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
)

// copilotAgent is GitHub Copilot CLI. Its options are those of 1.0.129; it was
// never run with an account that may use it.
var copilotAgent = &detached{
	name:       "copilot",
	efforts:    []string{"low", "medium", "high", "xhigh", "max"},
	newSession: newUUID,
	gone:       regexp.MustCompile(`(?i)no (saved )?(session|task).*(found|match)|session not found`),
	command: func(_ context.Context, _ string, c call) ([]string, []string, error) {
		server := map[string]any{
			"type": "local", "command": c.ticketer, "args": []string{"mcp"},
			"env": map[string]string{"TICKETER_DATA_DIR": c.dataDir}, "tools": []string{"*"},
		}
		mcp, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"ticketer": server}})
		if err != nil {
			return nil, nil, err
		}
		args := []string{"--output-format", "json", "--additional-mcp-config", string(mcp)}
		if c.resume {
			args = append(args, "--resume="+c.id)
		} else {
			args = append(args, "--session-id="+c.id, "--name="+c.name())
		}
		if c.Model != "" {
			args = append(args, "--model", c.Model)
		}
		if c.Effort != "" {
			args = append(args, "--reasoning-effort", c.Effort)
		}
		return append(args, "--prompt="+c.prompt), os.Environ(), nil
	},
}
