package agents

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
)

// codexAgent is Codex. Tried with codex-cli 0.166.0.
var codexAgent = &detached{
	name:    "codex",
	efforts: []string{"low", "medium", "high", "xhigh"},
	refines: true,
	sessionIn: func(line []byte) string {
		var e struct {
			Type   string `json:"type"`
			Thread string `json:"thread_id"`
		}
		if json.Unmarshal(line, &e) != nil || e.Type != "thread.started" {
			return ""
		}
		return e.Thread
	},
	gone:    regexp.MustCompile(`no rollout found`),
	command: codexCommand,
}

// codexCommand builds `codex exec`. A session that goes on keeps none of it, so
// all of it is given again.
//
// An agent that refines doesn't load the user's config.toml, and so not the
// repository's either, which needs the user's trust. Its sandbox can't write or
// reach the network, and it has no MCP server but Ticketer's.
func codexCommand(_ context.Context, _ string, c call) (args, env []string, err error) {
	args = []string{"exec"}
	if c.resume {
		args = append(args, "resume")
	}
	args = append(args, "--json")
	set := func(key string, value any) {
		b, _ := json.Marshal(value) // strings and lists read the same in TOML
		args = append(args, "-c", key+"="+string(b))
	}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	if c.Effort != "" {
		set("model_reasoning_effort", c.Effort)
	}
	set("mcp_servers.ticketer.command", c.ticketer)
	set("mcp_servers.ticketer.args", []string{"mcp"})
	args = append(args, "-c", "mcp_servers.ticketer.env={TICKETER_DATA_DIR="+jsonString(c.dataDir)+"}")
	switch {
	case c.Refine:
		args = append(args, "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules")
		set("sandbox_mode", "read-only")
		set("approval_policy", "never")
		set("web_search", "disabled")
		for _, feature := range []string{"apps", "plugins", "hooks", "computer_use", "browser_use", "browser_use_external", "in_app_browser", "image_generation", "multi_agent", "goals"} {
			args = append(args, "--disable", feature)
		}
		set("mcp_servers.ticketer.enabled_tools", refineTools)
		// Without this, a call of these waits for an approval that nobody gives.
		set("mcp_servers.ticketer.default_tools_approval_mode", "approve")
	case len(c.writable) > 0:
		// Only counts if the user's sandbox lets it write in the worktree at all.
		set("sandbox_workspace_write.writable_roots", c.writable)
	}
	args = append(args, "--")
	if c.resume {
		args = append(args, c.id)
	}
	return append(args, c.prompt), os.Environ(), nil
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
