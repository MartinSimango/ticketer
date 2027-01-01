package agents

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// opencodeAgent is opencode. Tried with 2.1.0.
var opencodeAgent = &detached{
	name:    "opencode",
	refines: true,
	sessionIn: func(line []byte) string {
		var e struct {
			Session string `json:"sessionID"`
		}
		_ = json.Unmarshal(line, &e)
		return e.Session
	},
	exists:  opencodeHas,
	command: opencodeCommand,
}

// opencodeHas says whether there is a session: with an id that it doesn't know,
// opencode would start an empty one.
func opencodeHas(ctx context.Context, program, folder, session string) bool {
	stdout, _, err := claude(program).run(ctx, folder, "session", "export", "--standalone", session)
	return err == nil && strings.HasPrefix(strings.TrimSpace(stdout), "{")
}

var opencodeVersion = regexp.MustCompile(`(^|[ v])2\.\d+`)

// opencodeCommand builds `opencode run`. --standalone gives it a server of its
// own: the shared one has the environment of whoever started it.
//
// An agent that refines has an empty home folder and doesn't load the project's
// settings, so that nobody's plugins, MCP servers or permissions count. Its login
// stays, which is in the data folder. Code mode is off: its `execute` tool can
// reach the web whatever the permissions say.
func opencodeCommand(ctx context.Context, program string, c call) (args, env []string, err error) {
	args = []string{"run", "--standalone", "--format", "json"}
	if c.resume {
		args = append(args, "--session", c.id)
	} else {
		args = append(args, "--title", c.name())
	}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	args = append(args, "--", c.prompt)

	server := map[string]any{
		"type": "local", "command": []string{c.ticketer, "mcp"},
		"environment": map[string]string{"TICKETER_DATA_DIR": c.dataDir},
	}
	config := map[string]any{"mcp": map[string]any{"servers": map[string]any{"ticketer": server}}}
	env = os.Environ()
	if c.Refine {
		// Other versions know other settings, and would ignore these.
		checked, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		version, err := exec.CommandContext(checked, program, "--version").Output()
		if err != nil || !opencodeVersion.Match(version) {
			return nil, nil, tell("can't refine with this version of opencode: Ticketer can only hold version 2 to reading")
		}
		server["codemode"] = false
		type rule struct {
			Action   string `json:"action"`
			Resource string `json:"resource"`
			Effect   string `json:"effect"`
		}
		rules := []rule{{"*", "*", "deny"}, {"read", "*", "allow"}, {"grep", "*", "allow"}, {"glob", "*", "allow"}}
		for _, tool := range refineTools {
			rules = append(rules, rule{"ticketer_" + tool, "*", "allow"})
		}
		config["permissions"] = rules
		if env, err = emptyHome(c.dataDir); err != nil {
			return nil, nil, err
		}
	}
	b, err := json.Marshal(config)
	if err != nil {
		return nil, nil, err
	}
	return args, append(env, "OPENCODE_CONFIG_CONTENT="+string(b)), nil
}

// emptyHome is the environment of an opencode without the user's settings.
func emptyHome(dataDir string) ([]string, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	home := filepath.Join(dataDir, "agents", "opencode-home")
	if err := os.RemoveAll(filepath.Join(home, ".config")); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o700); err != nil {
		return nil, err
	}
	var env []string
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "OPENCODE_") && !strings.HasPrefix(v, "XDG_") {
			env = append(env, v)
		}
	}
	or := func(variable, folder string) string {
		if v := os.Getenv(variable); v != "" {
			return v
		}
		return filepath.Join(user, folder)
	}
	return append(env,
		"HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "XDG_STATE_HOME="+filepath.Join(home, "state"),
		"XDG_DATA_HOME="+or("XDG_DATA_HOME", ".local/share"), "XDG_CACHE_HOME="+or("XDG_CACHE_HOME", ".cache"),
		"OPENCODE_DISABLE_PROJECT_CONFIG=1"), nil
}
