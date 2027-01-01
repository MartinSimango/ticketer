//go:build integration

package main_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// cli runs a command as a script would: without a terminal.
func (i *instance) cli(stdin string, args ...string) (code int, stdout, stderr string) {
	i.t.Helper()
	cmd, _ := command(i.t, i.port, args...)
	var out, errs bytes.Buffer
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+i.dir, "TICKETER_CONFIG_DIR="+i.lua)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &errs
	if err := cmd.Start(); err != nil {
		i.t.Fatal(err)
	}
	timeout := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	defer timeout.Stop()
	_ = cmd.Wait()
	return cmd.ProcessState.ExitCode(), out.String(), errs.String()
}

// ok runs a command that must succeed and say nothing on stderr.
func (i *instance) ok(args ...string) string {
	i.t.Helper()
	code, out, errs := i.cli("", args...)
	require.Zero(i.t, code, errs)
	require.Empty(i.t, errs)
	return out
}

// json runs a command with --json, and checks that stdout has one JSON value.
func (i *instance) json(into any, args ...string) string {
	i.t.Helper()
	out := i.ok(append(args, "--json")...)
	require.NoError(i.t, json.Unmarshal([]byte(out), into), out)
	return out
}

func (i *instance) api(path string) string {
	i.t.Helper()
	status, body := get(i.t, i.base()+"/api/v1"+path)
	require.Equal(i.t, http.StatusOK, status, body)
	return body
}

func running(t *testing.T) *instance {
	i := newInstance(t)
	i.must("daemon", "start")
	return i
}

type object = map[string]any

func TestCLI_Tables(t *testing.T) {
	i := running(t)
	code, out, errs := i.cli("", "project", "list")
	assert.Equal(t, []any{0, "", "No projects\n"}, []any{code, out, errs})

	assert.Equal(t, "Created project WEB: Web\n", i.ok("project", "create", "web", "Web"))
	assert.Equal(t, "KEY  NAME\nWEB  Web\n", i.ok("project", "list"))
	assert.Equal(t, "Renamed project WEB: Web App\n", i.ok("project", "rename", "web", "Web App"))
	assert.Regexp(t, `^Key:      WEB\nName:     Web App\nID:       PROJ-1\nCreated:  \d{4}-\d\d-\d\d \d\d:\d\d\n$`, i.ok("project", "show", "WEB"))

	assert.Equal(t, "Created column in_review: In Review\n", i.ok("column", "create", "WEB", "In Review"))
	assert.Equal(t, "Renamed column in_review: Review\n", i.ok("column", "rename", "WEB", "in_review", "Review"))
	want := `COLUMN        ON BOARD  NAME
backlog       no        Backlog
in_review     yes       Review
todo          yes       Todo
in_progress   yes       In Progress
under_review  yes       Under Review
done          yes       Done
`
	assert.Equal(t, want, i.ok("column", "move", "WEB", "in_review", "1"))
	assert.Equal(t, want, i.ok("column", "list", "WEB"))

	assert.Equal(t, "Column in_review is off the board\n", i.ok("column", "hide", "WEB", "in_review"))
	assert.Contains(t, i.ok("column", "list", "WEB"), "in_review     no ")
	assert.Equal(t, "Column in_review is on the board\n", i.ok("column", "show", "WEB", "in_review"))
	assert.Equal(t, want, i.ok("column", "list", "WEB"))

	assert.Equal(t, "Created WEB-001 in backlog: One\n", i.ok("ticket", "create", "WEB", "One"))
	assert.Equal(t, "Created WEB-002 in todo: Two\n", i.ok("ticket", "create", "WEB", "Two", "--status", "todo",
		"--type", "bug", "--priority", "high", "--effort", "low", "--assignee", "Ada", "--label", "auth", "--label", "ui,api", "--description", "a\nb"))
	assert.Regexp(t, `^ID:        WEB-002
Title:     Two
Status:    todo
Priority:  high
Effort:    low
Type:      bug
Assignee:  Ada
Labels:    auth, ui, api
Created:   .*
Updated:   .*

a
b
$`, i.ok("ticket", "show", "web-002"))
	assert.Equal(t, "Moved WEB-001 to todo\n", i.ok("ticket", "move", "WEB-001", "todo", "--position", "0"))
	assert.Equal(t, "Updated WEB-001: First\n", i.ok("ticket", "update", "WEB-001", "--title", "First"))
	assert.Equal(t, `ID       STATUS  PRIORITY  TYPE  TITLE
WEB-001  todo    medium    task  First
WEB-002  todo    high      bug   Two
`, i.ok("ticket", "list", "--project", "WEB"))
	assert.Equal(t, "TICKETS  LABEL\n1        api\n1        auth\n1        ui\n", i.ok("label", "list", "--project", "WEB"))

	assert.Equal(t, "Deleted WEB-001: First\n", i.ok("ticket", "delete", "WEB-001", "--yes"))
	assert.Equal(t, "Deleted column todo: Todo\n", i.ok("column", "delete", "WEB", "todo", "--move-to", "done", "--yes"))
	assert.Contains(t, i.ok("ticket", "show", "WEB-002"), "Status:    done\n")
	assert.Equal(t, "Deleted project WEB: Web App\n", i.ok("project", "delete", "WEB", "-y"))
	assert.Equal(t, "[]\n", i.api("/projects"))
}

// With --json, every command prints what the API answers.
func TestCLI_Sources(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web")
	var none []object
	assert.Equal(t, "[]\n", i.json(&none, "source", "list", "WEB"))
	here, err := os.Getwd() // the command resolves paths, as the daemon runs in another folder
	require.NoError(t, err)
	name := filepath.Base(here)
	assert.Equal(t, "Added source "+name+": "+here+"\n", i.ok("source", "add", "WEB", "."))
	assert.Equal(t, "Added source shop: "+filepath.Dir(here)+"\n", i.ok("source", "add", "WEB", "..", "--name", "Shop", "--git", "git@x.org:a/b.git"))
	table := i.ok("source", "list", "WEB")
	assert.Contains(t, table, "SOURCE ")
	assert.Regexp(t, "shop +Shop +"+regexp.QuoteMeta(filepath.Dir(here))+" +git@x.org:a/b.git\n", table)
	assert.Equal(t, "Updated source shop: "+here+"\n", i.ok("source", "update", "WEB", "shop", "--path", ".", "--git", ""))

	i.ok("ticket", "create", "WEB", "One", "--source", "shop")
	assert.Contains(t, i.ok("ticket", "show", "WEB-001"), "Source:    shop\n")
	_, complete, _ := i.cli("", "__complete", "ticket", "update", "WEB-001", "--source", "sh")
	assert.Contains(t, complete, "shop\tShop\n")

	var deleted object
	i.json(&deleted, "source", "delete", "WEB", "shop", "--yes")
	assert.Equal(t, "shop", deleted["slug"])
	assert.NotContains(t, i.ok("ticket", "show", "WEB-001"), "Source:")
	assert.Equal(t, "Forgot source "+name+": "+here+"\n", i.ok("source", "delete", "WEB", name, "-y"))

	for want, args := range map[int][]string{
		1: {"source", "add", "WEB", "./no/such/folder"},
		2: {"source", "update", "WEB", "shop"},
		3: {"source", "delete", "WEB", "shop", "--yes"},
	} {
		code, out, errs := i.cli("", args...)
		assert.Equal(t, want, code, errs)
		assert.Empty(t, out)
		assert.NotEmpty(t, errs)
	}
	assert.DirExists(t, here)
}

func TestCLI_JSON(t *testing.T) {
	i := running(t)
	var one object
	var list []object

	out := i.json(&one, "project", "create", "WEB", "Web")
	assert.Equal(t, i.api("/projects/WEB"), out)
	assert.Equal(t, i.api("/projects"), i.json(&list, "project", "list"))
	assert.Equal(t, i.api("/projects/WEB"), i.json(&one, "project", "show", "WEB"))
	out = i.json(&one, "project", "rename", "WEB", "Web App")
	assert.Equal(t, i.api("/projects/WEB"), out)

	out = i.json(&one, "column", "create", "WEB", "Ideas", "--off-board")
	assert.JSONEq(t, `{"slug":"ideas","name":"Ideas","position":5,"on_board":false}`, out)
	i.json(&one, "column", "rename", "WEB", "ideas", "Later")
	assert.Equal(t, "Later", one["name"])
	i.json(&one, "column", "show", "WEB", "ideas")
	assert.Equal(t, true, one["on_board"])
	i.json(&one, "column", "hide", "WEB", "ideas")
	assert.Equal(t, false, one["on_board"])
	out = i.json(&list, "column", "move", "WEB", "ideas", "99")
	assert.Equal(t, i.api("/projects/WEB/columns"), out)
	assert.Equal(t, i.api("/projects/WEB/columns"), i.json(&list, "column", "list", "WEB"))
	i.json(&one, "column", "delete", "WEB", "ideas", "--yes")
	assert.Equal(t, "ideas", one["slug"])

	assert.Equal(t, "[]\n", i.json(&list, "ticket", "list"), "nothing but JSON when there is nothing")
	out = i.json(&one, "ticket", "create", "WEB", "One <b> & \x1b[1m", "--label", "a")
	assert.Equal(t, i.api("/tickets/WEB-001"), out)
	assert.Equal(t, "One <b> & \x1b[1m", one["title"])
	i.json(&one, "ticket", "update", "WEB-001", "--description", "text", "--assignee", "Ada")
	assert.Equal(t, "text", one["description"])
	assert.Equal(t, []any{"a"}, one["labels"], "fields without a flag stay")
	out = i.json(&one, "ticket", "update", "WEB-001", "--description", "", "--label", "")
	assert.Equal(t, i.api("/tickets/WEB-001"), out)
	assert.Equal(t, []any{"", "Ada", []any{}}, []any{one["description"], one["assignee"], one["labels"]})
	out = i.json(&one, "ticket", "move", "WEB-001", "done")
	assert.Equal(t, i.api("/tickets/WEB-001"), out)
	assert.Equal(t, i.api("/tickets/WEB-001"), i.json(&one, "ticket", "show", "WEB-001"))

	i.ok("ticket", "create", "WEB", "Two", "--label", "b")
	for _, args := range [][]string{
		{"list", "--status", "done"}, {"list", "--project", "PROJ-1", "--status", "done"}, {"search", "<b> &"}, {"search", "web-", "--status", "done"},
	} {
		i.json(&list, append([]string{"ticket"}, args...)...)
		require.Len(t, list, 1, args)
		assert.Equal(t, "WEB-001", list[0]["id"])
	}
	assert.Equal(t, i.api("/labels"), i.json(&list, "label", "list"))
	last := i.api("/tickets/WEB-001")
	assert.Equal(t, last, i.json(&one, "ticket", "delete", "WEB-001", "--yes"), "the ticket as it was")
	i.json(&one, "project", "delete", "WEB", "--yes")
	assert.Equal(t, "WEB", one["key"])
}

func TestCLI_Description(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web")
	const text = "# Ünï\r\n\n\t- `code` \"quoted\" 'x' $HOME\n\n"
	file := filepath.Join(t.TempDir(), "a file.md")
	require.NoError(t, os.WriteFile(file, []byte(text), 0o600))
	description := func(id string) any {
		var ticket object
		i.json(&ticket, "ticket", "show", id)
		return ticket["description"]
	}

	code, _, errs := i.cli(text, "ticket", "create", "WEB", "From stdin", "--description-file", "-")
	require.Zero(t, code, errs)
	assert.Equal(t, text, description("WEB-001"), "as it is, byte for byte")
	i.ok("ticket", "create", "WEB", "From a file", "--description-file", file)
	assert.Equal(t, text, description("WEB-002"))
	code, _, errs = i.cli("", "ticket", "update", "WEB-002", "--description-file", "-")
	require.Zero(t, code, errs)
	assert.Equal(t, "", description("WEB-002"))

	code, _, errs = i.cli(strings.Repeat("a", 6<<20), "ticket", "update", "WEB-001", "--description-file", "-")
	assert.Equal(t, 1, code)
	assert.Contains(t, errs, "larger than 5 MiB")
	assert.Equal(t, text, description("WEB-001"))
}

func TestCLI_Errors(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web")
	i.ok("ticket", "create", "WEB", "One", "--status", "todo")
	before := i.api("/events")
	for _, tc := range []struct {
		args    string
		code    int
		apiCode string
		message string
	}{
		{"ticket show WEB-404", 3, "not_found", "Ticket not found: WEB-404"},
		{"ticket move WEB-404 done", 3, "not_found", "Ticket not found: WEB-404"},
		{"ticket delete WEB-404 --yes", 3, "not_found", "Ticket not found: WEB-404"},
		{"ticket show ..", 3, "not_found", "no such endpoint"},
		{"ticket create NOPE x", 3, "not_found", "Project not found: NOPE"},
		{"ticket list --project NOPE", 3, "not_found", "Project not found: NOPE"},
		{"project show NOPE", 3, "not_found", "Project not found: NOPE"},
		{"column rename WEB nope x", 3, "not_found", "Column not found in WEB: nope"},
		{"column hide WEB nope", 3, "not_found", "Column not found in WEB: nope"},
		{"webhook show 9", 3, "not_found", "Webhook not found: 9"},
		{"webhook create http://localhost:1", 1, "validation_failed", "event_types needs at least one event type"},
		{"webhook update 1", 2, "usage", "nothing to change"},
		{"webhook update 1 --ask-secret", 2, "usage", "there is no terminal to ask on"},
		{"webhook update 1 --ask-header X-A", 2, "usage", "there is no terminal to ask on"},
		{"webhook update 1 --generate-secret --no-secret", 2, "usage", "--generate-secret and --no-secret can't be used together"},
		{"webhook update 1 --secret-file - --header-file -", 2, "usage", "can't both read stdin"},
		{"webhook delete 1", 2, "usage", "Use --yes"},
		{"column move WEB nope 0", 3, "not_found", "Column not found in WEB: nope"},
		{"column delete WEB nope --yes", 3, "not_found", "Column not found in WEB: nope"},
		{"ticket move WEB-001 nope", 1, "validation_failed", `Invalid status: "nope" (use one of: backlog, todo, in_progress, under_review, done)`},
		{"ticket move WEB-001 todo --position=-1", 1, "validation_failed", "position can't be negative"},
		{"ticket create WEB x --type nope", 1, "validation_failed", `Invalid type: "nope" (use one of: story, task, bug, epic)`},
		{"project create WEB x", 1, "conflict", "already"},
		{"column delete WEB todo --yes", 1, "conflict", "has 1 ticket(s)"},
		{"ticket update WEB-001 --description-file /nope", 1, "error", "reading the description: open /nope: " + testsupport.NoFile},

		{"ticket", 2, "usage", ""},
		{"ticket nope", 2, "usage", `unknown command "ticket nope"`},
		{"ticket show", 2, "usage", "missing argument <ticket>"},
		{"ticket show WEB-001 extra", 2, "usage", `unexpected argument "extra"`},
		{"ticket show --nope", 2, "usage", "unknown flag: --nope"},
		{"ticket update WEB-001", 2, "usage", "nothing to change"},
		{"ticket update WEB-001 --description a --description-file b", 2, "usage", "can't be used together"},
		{"ticket move WEB-001 todo --position x", 2, "usage", "invalid argument"},
		{"column move WEB todo x", 2, "usage", `must be a number from 0, got "x"`},
		{"ticket delete WEB-001", 2, "usage", "Use --yes"},
		{"column delete WEB todo", 2, "usage", "Use --yes"},
		{"project delete WEB", 2, "usage", "Use --yes"},
		{"ticket list --server localhost:1", 2, "usage", "--server: the address must be like http://127.0.0.1:7331"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			args := strings.Fields(tc.args)
			code, out, errs := i.cli("y\n", args...)
			assert.Equal(t, tc.code, code)
			assert.Empty(t, out)
			assert.Contains(t, errs, tc.message)
			assert.Equal(t, tc.code == 2, strings.Contains(errs, "Usage: ticketer "+args[0]), errs)

			code, out, errs = i.cli("y\n", append(args, "--json")...)
			assert.Equal(t, tc.code, code)
			assert.Empty(t, out)
			var e struct{ Code, Message string }
			require.NoError(t, json.Unmarshal([]byte(errs), &e), errs)
			assert.Equal(t, tc.apiCode, e.Code)
			assert.Contains(t, e.Message, tc.message)
		})
	}
	code, _, errs := i.cli("", "ticket", "delete", "", "--yes")
	assert.Equal(t, 2, code)
	assert.Contains(t, errs, "missing argument <ticket>", "a script's unset variable")
	assert.Equal(t, before, i.api("/events"), "nothing changed")
}

func TestCLI_FindsTheServer(t *testing.T) {
	i := newInstance(t)
	unreachable := func(want string, args ...string) {
		t.Helper()
		code, out, errs := i.cli("", args...)
		assert.Equal(t, 4, code)
		assert.Empty(t, out)
		assert.Contains(t, errs, want)
	}
	unreachable(`Ticketer isn't running. "ticketer daemon start" starts it`, "ticket", "list")
	unreachable(`"code":"unreachable"`, "ticket", "list", "--json")
	unreachable("isn't running", "open")
	unreachable("isn't running", "ticket", "create", "WEB", "x", "--description-file", "-")
	assert.NoDirExists(t, i.dir, "nothing was started or written")

	i.must("daemon", "start")
	i.createProject()
	// The port the daemon has, whatever the settings say now.
	port := i.port
	i.port = freePort(t)
	for _, name := range []string{"HTTP_PROXY", "http_proxy", "ALL_PROXY"} {
		t.Setenv(name, fmt.Sprintf("http://127.0.0.1:%d", i.port))
	}
	assert.Contains(t, i.ok("project", "list"), "WEB")

	other := running(t)
	assert.Contains(t, other.ok("project", "list", "--server", fmt.Sprintf("http://127.0.0.1:%d/", port)), "WEB")
	code, out := other.run("project", "list")
	assert.Zero(t, code)
	assert.Equal(t, "No projects\n", out)

	nobody := fmt.Sprintf("http://127.0.0.1:%d", freePort(t))
	unreachable("Ticketer doesn't answer at "+nobody, "project", "list", "--server", nobody)
	i.port = port
}

func TestCLI_ServerFromTheEnvironment(t *testing.T) {
	i, other := running(t), newInstance(t)
	i.createProject()
	cmd, out := command(t, other.port, "project", "list")
	cmd.Env = append(cmd.Env, "TICKETER_DATA_DIR="+other.dir, "TICKETER_SERVER="+i.base())
	require.NoError(t, cmd.Run(), out)
	assert.Contains(t, out.String(), "WEB")

	cmd, out = command(t, other.port, "project", "list")
	cmd.Env = append(cmd.Env, "TICKETER_SERVER=nope")
	require.Error(t, cmd.Run())
	assert.Equal(t, 2, cmd.ProcessState.ExitCode())
	assert.Contains(t, out.String(), "TICKETER_SERVER: the address must be like")
}

func TestCLI_AnotherProgramOnThePort(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	code, out, errs := newInstance(t).cli("", "ticket", "show", "WEB-001", "--server", srv.URL)
	assert.Equal(t, 1, code, "not 3: nobody looked for the ticket")
	assert.Empty(t, out)
	assert.Contains(t, errs, "isn't one of Ticketer's")
}

func TestCLI_Open(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it would open a browser: a shell script can't stand in for what opens it")
	}
	i := running(t)
	bin := t.TempDir()
	opened := filepath.Join(bin, "opened")
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	require.NoError(t, os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho \"$@\" > \""+opened+"\"\n"), 0o700))
	t.Setenv("PATH", bin)
	assert.Equal(t, "Opened "+i.base()+"\n", i.ok("open"))
	got, err := os.ReadFile(opened)
	require.NoError(t, err)
	assert.Equal(t, i.base()+"\n", string(got))

	t.Setenv("PATH", t.TempDir())
	code, _, errs := i.cli("", "open")
	assert.Equal(t, 1, code)
	assert.Contains(t, errs, "The web UI is at "+i.base())
}

func TestCLI_Completion(t *testing.T) {
	i := newInstance(t)
	complete := func(args ...string) []string {
		t.Helper()
		code, out, errs := i.cli("", append([]string{"__complete"}, args...)...)
		require.Zero(t, code, errs)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return lines[:len(lines)-1] // the last one tells the shell what to do
	}
	assert.Empty(t, complete("ticket", "show", ""), "the daemon is stopped")
	assert.NoDirExists(t, i.dir)
	assert.Equal(t, []string{"story", "task", "bug", "epic"}, complete("ticket", "create", "WEB", "x", "--type", ""))

	i.must("daemon", "start")
	i.ok("project", "create", "WEB", "Web")
	i.ok("project", "create", "API", "Backend")
	i.ok("ticket", "create", "WEB", "One\ttwo\nthree")
	i.ok("column", "create", "WEB", "Extra")
	assert.Equal(t, []string{"WEB\tWeb"}, complete("project", "show", "w"))
	assert.Equal(t, []string{"WEB-001\tOne two three"}, complete("ticket", "move", ""))
	assert.Equal(t, []string{"extra\tExtra"}, complete("ticket", "move", "WEB-001", "ex"))
	assert.Equal(t, []string{"extra\tExtra"}, complete("column", "delete", "WEB", "todo", "--move-to", "ex"))
	assert.Equal(t, []string{"extra\tExtra"}, complete("ticket", "list", "--project", "WEB", "--status", "ex"))
	assert.Empty(t, complete("ticket", "list", "--project", "API", "--status", "ex"))
	assert.Empty(t, complete("ticket", "show", "WEB-001", ""), "no more arguments")

	for _, shell := range []string{"bash", "zsh", "fish"} {
		assert.Contains(t, i.ok("completion", shell), "__complete", shell)
	}
}
