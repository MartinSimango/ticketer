package agents

import (
	"context"
	"os"
	"regexp"
	"strings"
	"time"
)

// cursorAgent is Cursor CLI. Its options are those of 2026.12.29; it was never
// run with an account. It takes no MCP server as an option, so the user adds
// Ticketer's.
var cursorAgent = &detached{
	name: "cursor",
	// The chat is made first, so its id is known before anything runs.
	newSession: func(ctx context.Context, program, folder string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		stdout, stderr, err := claude(program).run(ctx, folder, "create-chat")
		id := strings.TrimSpace(lastLine(stdout))
		if err != nil || !validSession.MatchString(id) {
			return "", tell("cursor can't make a chat: %s", strings.Join(strings.Fields(lastLine(stderr)), " "))
		}
		return id, nil
	},
	gone: regexp.MustCompile(`(?i)(chat|session) .*not found`),
	command: func(_ context.Context, _ string, c call) ([]string, []string, error) {
		args := []string{"--print", "--output-format", "stream-json", "--resume", c.id}
		if c.Model != "" {
			args = append(args, "--model", c.Model)
		}
		return append(args, "--", c.prompt), os.Environ(), nil
	},
}
