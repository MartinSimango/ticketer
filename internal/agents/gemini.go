package agents

import (
	"context"
	"os"
	"regexp"
)

// geminiAgent is Gemini CLI. Its options are those of 0.74.1; it was never run
// with an account. It takes no MCP server as an option, so the user adds
// Ticketer's.
var geminiAgent = &detached{
	name:       "gemini",
	newSession: newUUID,
	gone:       regexp.MustCompile(`Invalid session identifier|No previous sessions found`),
	command: func(_ context.Context, _ string, c call) ([]string, []string, error) {
		args := []string{"--output-format", "stream-json", "--session-id", c.id}
		if c.resume {
			args = []string{"--output-format", "stream-json", "--resume", c.id}
		}
		if c.Model != "" {
			args = append(args, "--model", c.Model)
		}
		return append(args, "--prompt="+c.prompt), os.Environ(), nil
	},
}
