// They need a Unix terminal.

//go:build integration && !windows

package main_test

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// tui opens the terminal UI in a terminal of its own.
func (i *instance) tui(width, height int, env ...string) *testsupport.Terminal {
	i.t.Helper()
	return testsupport.StartInTerminal(i.t, i.tuiCommand(env...), width, height)
}

func (i *instance) tuiCommand(env ...string) *exec.Cmd {
	cmd, _ := command(i.t, i.port, "tui")
	cmd.Env = append(append(cmd.Env, "TICKETER_DATA_DIR="+i.dir), env...)
	return cmd
}

func (i *instance) ticket(id string) (t struct{ Title, Description, Status, Priority string }) {
	i.t.Helper()
	require.NoError(i.t, json.Unmarshal([]byte(i.api("/tickets/"+id)), &t))
	return t
}

func TestTUI(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web App")
	i.ok("ticket", "create", "WEB", "First", "--status", "todo")
	i.ok("ticket", "create", "WEB", "Second 漢字 🎉", "--status", "todo")
	term := i.tui(80, 24)
	term.Sees("Web App · Board", "Todo 2", "›☑ First", "☑ Second 漢字 🎉", "Done 0", "? help")

	term.Type("j")
	term.Sees("›☑ Second")
	term.Type(">")
	term.Sees("In Progress 1", "WEB-002 → In Progress")
	term.Type("\x1b[D") // left
	term.Sees("›☑ First")
	term.Type("]")
	term.Sees("Todo 0", "In Progress 2")
	assert.Eventually(t, func() bool { return i.ticket("WEB-001").Status == "in_progress" }, 20*time.Second, 20*time.Millisecond)

	// Everything typed at once must arrive.
	term.Type("n")
	term.Sees("New ticket in WEB")
	term.Type("Ünï 漢字 ticket\tline 1\rline 2")
	term.Sees("line 2")
	term.Type("\x1b[200~\npasted\n\x1b[201~")
	term.Sees("pasted")
	term.Type("\x13") // Ctrl+S
	term.Sees("Created WEB-003", "›☑ Ünï 漢字")
	created := i.ticket("WEB-003")
	assert.Equal(t, "Ünï 漢字 ticket", created.Title)
	assert.Equal(t, "line 1\nline 2\npasted\n", created.Description)
	assert.Equal(t, "in_progress", created.Status)

	term.Type("\r")
	term.Sees("╭─ WEB-003 ─", "Status    In Progress", " line 1", "Web App · Board")
	term.Type("e")
	term.Sees("Edit WEB-003")
	term.Type("!\x1b[A\x1b[A\x1b[A\x1b[A\x1b[C\r\r\r\r")
	term.Sees("Saved WEB-003", "╭─ WEB-003 ─", "Priority  high")
	term.Type("\x1b")
	term.Misses("╭─ WEB-003 ─")
	term.Sees("WEB-003 high")
	assert.Equal(t, "Ünï 漢字 ticket!", i.ticket("WEB-003").Title)
	assert.Equal(t, "high", i.ticket("WEB-003").Priority)

	i.ok("ticket", "update", "WEB-001", "--description", "## Goal\n\n- [x] **found** it")
	term.Type("/FOUND")
	term.Sees("╭─ Search WEB ─", "› WEB-001  First", "1 ticket")
	term.Type("\r")
	term.Sees("╭─ WEB-001 ─", " Goal", "☑ found it")
	term.Type("\x1b")
	term.Sees("╭─ Search WEB ─", "› WEB-001")
	term.Type("\x15pasted\r")
	term.Sees("╭─ WEB-003 ─")
	term.Type("q")
	term.Sees("╭─ Search WEB ─")
	term.Type("\x1b")
	term.Misses("Search WEB")
	term.Sees("›☑ Ünï")

	// What others do shows up without a key.
	i.ok("ticket", "create", "WEB", "By an agent", "--status", "done")
	term.Sees("Done 1", "By an agent", "›☑ Ünï")
	i.ok("ticket", "move", "WEB-003", "under_review")
	term.Sees("Under Review 1", "›☑ Ünï")

	term.Resize(30, 10)
	term.Until("one column", func(s string) bool { return strings.Contains(s, "Under Review") && !strings.Contains(s, "Done") })
	term.Resize(10, 4)
	term.Sees("Terminal")
	term.Resize(100, 30)
	term.Sees("Web App · Board", "In Progress 2", "Done 1", "›☑ Ünï")

	term.Type("d")
	term.Sees("Delete WEB-003? (y/n)")
	term.Type("y")
	term.Sees("Deleted WEB-003", "Under Review 0")
	term.Misses("Ünï")
	code, _, _ := i.cli("", "ticket", "show", "WEB-003")
	assert.Equal(t, 3, code)

	term.Type("q")
	assert.Zero(t, term.Exits())
	assert.NotContains(t, term.Screen(), "Web App")
}

func TestTUI_RestoresTheTerminal(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web App")
	for name, stop := range map[string]func(*testsupport.Terminal){
		"q":       func(term *testsupport.Terminal) { term.Type("q") },
		"Ctrl+C":  func(term *testsupport.Terminal) { term.Type("\x03") },
		"SIGINT":  func(term *testsupport.Terminal) { term.Signal(syscall.SIGINT) },
		"SIGTERM": func(term *testsupport.Terminal) { term.Signal(syscall.SIGTERM) },
		"SIGHUP":  func(term *testsupport.Terminal) { term.Signal(syscall.SIGHUP) },
		"SIGQUIT": func(term *testsupport.Terminal) { term.Signal(syscall.SIGQUIT) },
		"in a form": func(term *testsupport.Terminal) {
			term.Type("nText")
			term.Sees("Text")
			term.Type("\x03")
		},
	} {
		t.Run(name, func(t *testing.T) {
			i := &instance{t: t, dir: i.dir, port: i.port}
			term := i.tui(80, 24)
			term.Sees("Web App · Board")
			stop(term)
			assert.Zero(t, term.Exits())
			assert.Empty(t, strings.TrimSpace(term.Screen()))
		})
	}
}

func TestTUI_DaemonStopsAndComesBack(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web App")
	i.ok("ticket", "create", "WEB", "First", "--status", "todo")
	term := i.tui(80, 24)
	term.Sees("›☑ First")
	term.Type("n")
	term.Sees("New ticket in WEB")
	term.Type("Precious")
	term.Sees("Precious")

	i.must("daemon", "stop")
	term.Sees("not connected", "Trying again", "Precious")
	term.Type(" text\x13")
	term.Sees("Not saved. Ticketer doesn't answer", "Precious text")

	i.must("daemon", "start")
	term.Misses("not connected")
	i.ok("ticket", "create", "WEB", "While you typed", "--status", "done")
	term.Type("\x13")
	term.Sees("Created WEB-003", "Precious text", "While you typed", "Todo 2")
	term.Type("q")
	assert.Zero(t, term.Exits())
}

func TestTUI_Colours(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web App")
	for _, noColor := range []string{"", "1", "yes"} {
		cmd := i.tuiCommand()
		term := testsupport.StartInTerminal(t, &exec.Cmd{Path: "/usr/bin/env", Args: append([]string{"env", "NO_COLOR=" + noColor}, cmd.Args...), Env: cmd.Env}, 80, 24)
		term.Sees("Web App · Board")
		term.Type("q")
		assert.Zero(t, term.Exits())
		coloured := strings.Contains(term.Output(), "38;2;") || strings.Contains(term.Output(), "38;5;")
		assert.Equal(t, noColor == "", coloured, "NO_COLOR=%s", noColor)
	}
}

func TestTUI_CannotStart(t *testing.T) {
	i := newInstance(t)
	code, out, errs := i.cli("", "tui")
	assert.Equal(t, 2, code)
	assert.Empty(t, out)
	assert.Contains(t, errs, "needs a terminal")

	term := i.tui(80, 24)
	assert.Equal(t, 4, term.Exits())
	assert.Contains(t, term.Screen(), `Ticketer isn't running. "ticketer daemon start" starts it`)
	assert.NoDirExists(t, i.dir, "nothing was started or written")

	i.must("daemon", "start")
	i.ok("project", "create", "WEB", "Web App")
	cmd := i.tuiCommand()
	term = testsupport.StartInTerminal(t, &exec.Cmd{Path: "/usr/bin/env", Args: append([]string{"env", "TERM=dumb"}, cmd.Args...), Env: cmd.Env}, 80, 24)
	assert.Equal(t, 2, term.Exits())
	assert.Contains(t, term.Screen(), "needs a terminal")

	// A server given by address, from another data directory.
	other := newInstance(t)
	server := "TICKETER_SERVER=" + i.base()
	cmd = other.tuiCommand(server)
	term = testsupport.StartInTerminal(t, cmd, 80, 24)
	term.Sees("Web App · Board")
	term.Type("q")
	assert.Zero(t, term.Exits())

	cmd = other.tuiCommand("TICKETER_SERVER=http://127.0.0.1:1")
	cmd.Args = append(cmd.Args, "--server", i.base())
	term = testsupport.StartInTerminal(t, cmd, 80, 24)
	term.Sees("Web App · Board")
	term.Type("q")
	assert.Zero(t, term.Exits())

	term = other.tui(80, 24, "TICKETER_SERVER="+fmt.Sprintf("http://127.0.0.1:%d", freePort(t)))
	assert.Equal(t, 4, term.Exits())
}

// A person in a terminal sees the permissions in plain words, and is asked.
func TestCLI_EnableAsks(t *testing.T) {
	i := running(t)
	i.plugin("titles", titlesPlugin)
	enable := func(answer string) (int, string) {
		cmd, _ := command(t, i.port, "plugin", "enable", "titles")
		cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+i.dir)
		cmd.Stdout, cmd.Stderr = nil, nil
		term := testsupport.StartInTerminal(t, cmd, 100, 24)
		term.Sees("Enable it? [y/N]")
		term.Sees("read all tickets, and see each change to them (tickets:read)")
		term.Sees("create, change and move tickets in all projects (tickets:write)")
		term.Type(answer)
		return term.Exits(), term.Screen()
	}
	code, screen := enable("n\r")
	assert.Equal(t, 1, code)
	assert.Contains(t, screen, "the plugin was not enabled")
	assert.Contains(t, i.api("/plugins/titles"), `"state":"disabled"`)
	code, screen = enable("y\r")
	assert.Zero(t, code)
	assert.Contains(t, screen, "Enabled the plugin titles.")
	assert.Contains(t, i.api("/plugins/titles"), `"state":"running"`)
}
