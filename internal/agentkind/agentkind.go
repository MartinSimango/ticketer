// Package agentkind names the coding agents that Ticketer can start, and says
// what people need to know about each. How they are started is in agents.
package agentkind

import "strings"

// Claude is the one that looks after its sessions itself. It isn't a default:
// nobody has to have it, so whoever starts an agent says which.
const Claude = "claude"

type kind struct {
	name, title string
	open        func(session string) []string // the command that opens a session
	inFolder    bool                          // it has to be run in the session's folder
}

var kinds = []kind{
	{Claude, "Claude", func(s string) []string { return []string{"claude", "attach", s} }, false},
	{"codex", "Codex", func(s string) []string { return []string{"codex", "resume", s} }, true},
	{"opencode", "opencode", func(s string) []string { return []string{"opencode", "--session", s} }, true},
	{"gemini", "Gemini CLI", func(s string) []string { return []string{"gemini", "--resume", s} }, true},
	{"copilot", "Copilot CLI", func(s string) []string { return []string{"copilot", "--resume=" + s} }, true},
	{"cursor", "Cursor CLI", func(s string) []string { return []string{"cursor-agent", "--resume", s} }, true},
}

// Names are all agents.
func Names() []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = k.name
	}
	return out
}

func find(name string) (kind, bool) {
	for _, k := range kinds {
		if k.name == name {
			return k, true
		}
	}
	return kind{}, false
}

// Title is how people know an agent, for the start of a sentence too.
func Title(name string) string {
	if k, ok := find(name); ok {
		return k.title
	}
	return "The agent"
}

// OpenCommand is the shell command that opens a session, or empty if there is
// none to show. folder is where the agent was started.
func OpenCommand(name, session, folder string) string {
	k, ok := find(name)
	if !ok || session == "" {
		return ""
	}
	words := k.open(session)
	for i, w := range words {
		words[i] = quote(w)
	}
	command := strings.Join(words, " ")
	if k.inFolder && folder != "" {
		command = "cd " + quote(folder) + " && " + command
	}
	return command
}

// quote makes a word safe for a POSIX shell.
func quote(s string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:", r)
	}
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
