//go:build integration

package main_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func (i *instance) plugin(name, src string) {
	i.t.Helper()
	testsupport.WriteFile(i.t, filepath.Join(i.lua, "plugins", name+".lua"), src)
}

func (i *instance) log() string {
	i.t.Helper()
	b, err := os.ReadFile(filepath.Join(i.dir, "logs", "ticketer.log"))
	require.NoError(i.t, err)
	return string(b)
}

// post sends a request as given, and returns the status and body. header holds
// name, value pairs.
func (i *instance) post(path, body string, header ...string) (int, string) {
	i.t.Helper()
	req, err := http.NewRequest("POST", i.base()+"/api/v1"+path, strings.NewReader(body))
	require.NoError(i.t, err)
	for n := 0; n < len(header); n += 2 {
		req.Header.Set(header[n], header[n+1])
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(i.t, err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	require.NoError(i.t, err)
	return res.StatusCode, string(b)
}

const titlesPlugin = `
	ticketer.plugin{ permissions = { "tickets:write", "tickets:read" } }
	ticketer.action.register("title.set", function(ticket, config)
		assert(ticketer.ticket.update(ticket.id, { title = config.title }))
		return ticket.title
	end)`

func TestCLI_Plugins(t *testing.T) {
	i := running(t)
	code, out, errs := i.cli("", "plugin", "list")
	assert.Equal(t, []any{0, "", "No plugins\n"}, []any{code, out, errs})
	i.plugin("titles", titlesPlugin)
	i.plugin("broken", "x = = 1")
	assert.Regexp(t, `^NAME +STATE +FILE +ASKS FOR +ERROR
broken +failed +plugins/broken.lua +nothing +plugins/broken.lua:1: syntax error near '='
titles +disabled +plugins/titles.lua +tickets:read, tickets:write *\n$`, i.ok("plugin", "list"))

	// Without a terminal, nothing is granted that isn't named.
	for _, tc := range []struct {
		code int
		want string
		args []string
	}{
		{2, "asks for tickets:read, tickets:write. If that is all right, add --allow tickets:read --allow tickets:write", nil},
		{1, "asks for other permissions than you were shown. It asks for tickets:read, tickets:write", []string{"--allow", "tickets:read"}},
		{1, "asks for other permissions", []string{"--allow", "none"}},
		{1, "asks for other permissions", []string{"--allow", "tickets:read,tickets:write,projects:read"}},
		{1, `there is no permission "all"`, []string{"--allow", "all"}},
		{2, "--allow needs a permission, or none", []string{"--allow", ""}},
		{2, "--allow none can't be used with other permissions", []string{"--allow", "none,tickets:read"}},
		{2, "unknown flag: --yes", []string{"--yes"}},
	} {
		code, out, errs := i.cli("y\ny\n", append([]string{"plugin", "enable", "titles"}, tc.args...)...)
		assert.Equal(t, tc.code, code, tc.args)
		assert.Empty(t, out)
		assert.Contains(t, errs, tc.want)
	}
	assert.Contains(t, i.ok("plugin", "list"), "titles  disabled")
	assert.NoFileExists(t, filepath.Join(i.dir, "config", "plugins.json"))
	code, _, errs = i.cli("", "plugin", "enable", "broken", "--allow", "none")
	assert.Equal(t, 1, code)
	assert.Contains(t, errs, "syntax error")
	code, _, _ = i.cli("", "plugin", "enable", "nope")
	assert.Equal(t, 3, code)

	assert.Equal(t, "Enabled the plugin titles. It may: tickets:read, tickets:write\n",
		i.ok("plugin", "enable", "titles", "--allow", "tickets:write", "--allow", "tickets:read"))
	assert.Equal(t, `[{"name":"title.set","plugin":"titles"}]`+"\n", i.api("/actions"))

	// What was granted, and what is enabled, survives a restart. So does what is
	// disabled.
	i.must("daemon", "restart")
	var one object
	require.Eventually(t, func() bool { return strings.Contains(i.api("/plugins/titles"), `"state":"running"`) }, 20*time.Second, 20*time.Millisecond)
	assert.Equal(t, `[{"name":"title.set","plugin":"titles"}]`+"\n", i.api("/actions"))
	i.ok("project", "create", "WEB", "Web")
	i.ok("ticket", "create", "WEB", "One")
	status, body := i.post("/actions/title.set/run", `{"ticket":"WEB-001","config":{"title":"Private title"}}`, "Content-Type", "application/json")
	assert.Equal(t, 200, status)
	assert.JSONEq(t, `{"action":"title.set","plugin":"titles","ticket":"WEB-001","result":"One"}`, body)
	assert.Contains(t, i.ok("ticket", "show", "WEB-001"), "Private title")
	assert.NotContains(t, i.log(), "Private title")

	// A new version with a mistake doesn't take over.
	i.plugin("titles", titlesPlugin+"\nerror('oh no')")
	code, out, errs = i.cli("", "plugin", "reload", "titles")
	assert.Equal(t, 1, code)
	assert.Equal(t, "The plugin titles is now: running\n", out)
	assert.Contains(t, errs, "ticketer: the plugin titles has a problem, but is still running: plugins/titles.lua:7: oh no")
	i.plugin("titles", titlesPlugin)
	assert.Equal(t, "The plugin titles is now: running\n", i.ok("plugin", "reload", "titles"))
	// One that wants more has to ask again.
	i.plugin("titles", strings.Replace(titlesPlugin, `"tickets:read"`, `"tickets:read", "projects:read"`, 1))
	code, out, errs = i.cli("", "plugin", "reload", "titles")
	assert.Equal(t, 1, code)
	assert.Equal(t, "The plugin titles is now: needs permission\n", out)
	assert.Contains(t, errs, `asks for something you didn't grant, so it doesn't run. "ticketer plugin enable titles" shows what`)
	assert.Equal(t, "[]\n", i.api("/actions"))
	i.plugin("titles", titlesPlugin)
	require.NoError(t, os.Remove(filepath.Join(i.lua, "plugins", "broken.lua")))
	assert.Regexp(t, `titles +running`, i.ok("plugin", "reload"))

	code, out, _ = i.cli("", "__complete", "plugin", "enable", "")
	assert.Zero(t, code)
	assert.Contains(t, out, "titles\trunning")
	_, out, _ = i.cli("", "__complete", "plugin", "enable", "titles", "--allow", "")
	assert.Contains(t, out, "tickets:read\tread all tickets")

	var list []object
	assert.Equal(t, i.api("/plugins"), i.json(&list, "plugin", "list"))
	assert.Equal(t, i.api("/plugins"), i.json(&list, "plugin", "reload"))
	assert.Equal(t, i.api("/plugins/titles"), i.json(&one, "plugin", "reload", "titles"))
	assert.Equal(t, i.api("/plugins/titles"), i.json(&one, "plugin", "enable", "titles", "--allow", "tickets:read,tickets:write"))
	disabled := i.json(&one, "plugin", "disable", "titles")
	assert.Equal(t, "disabled", one["state"])
	assert.Equal(t, i.api("/plugins/titles"), disabled)
	assert.Equal(t, "Disabled the plugin titles\n", i.ok("plugin", "disable", "titles"))
	code, _, _ = i.cli("", "plugin", "disable", "nope")
	assert.Equal(t, 3, code)
	i.must("daemon", "restart")
	assert.Contains(t, i.api("/plugins/titles"), `"state":"disabled"`)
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

func TestCLI_Run(t *testing.T) {
	i := running(t)
	i.ok("project", "create", "WEB", "Web")
	i.ok("ticket", "create", "WEB", "Private title")
	script := filepath.Join(t.TempDir(), "my script.lua")
	write := func(src string) { testsupport.WriteFile(t, script, src) }

	write(`print(ticketer.ticket.get("WEB-001").title); ticketer.log.warn("careful"); ticketer.log.error("bad\27[2J")
		assert(ticketer.ticket.update("WEB-001", { priority = "urgent" }))`)
	code, out, errs := i.cli("", "run", script, "--allow", "tickets:read,tickets:write")
	assert.Equal(t, []any{0, "Private title\n", "warn: careful\nerror: bad[2J\n"}, []any{code, out, errs})
	var events []struct {
		Origin string
		Depth  int
	}
	require.NoError(t, json.Unmarshal([]byte(i.api("/events?type=ticket.updated")), &events))
	require.Len(t, events, 1)
	assert.Equal(t, "script", events[0].Origin)
	assert.Equal(t, 1, events[0].Depth)

	code, out, errs = i.cli("", "run", script)
	assert.Equal(t, []any{1, ""}, []any{code, out})
	assert.Equal(t, `ticketer: my script.lua:1: the script has no permission "tickets:read": run it with --allow tickets:read`+"\n", errs)

	code, out, errs = i.cli(`print("a"); error("b")`, "run", "-", "--json")
	assert.Equal(t, 1, code)
	assert.JSONEq(t, `{"error":"stdin:1: b","log":[{"level":"info","message":"a"}],"dropped":0}`, out)
	assert.JSONEq(t, `{"code":"error","message":"stdin:1: b"}`, errs)
	var one object
	write(`return 1`)
	assert.Equal(t, `{"dropped":0,"log":[]}`+"\n", i.json(&one, "run", script))

	for _, args := range [][]string{{"run"}, {"run", script, "--allow", ""}, {"run", script, "tickets:read"}} {
		code, _, _ = i.cli("", args...)
		assert.Equal(t, 2, code, args)
	}
	code, _, errs = i.cli("", "run", script+"x")
	assert.Equal(t, 1, code)
	assert.Contains(t, errs, "no such file")
	assert.Equal(t, "[]\n", i.api("/plugins"), "nothing of a script stays")
	for _, private := range []string{"Private title", "careful", "print(", "my script"} {
		assert.NotContains(t, i.log(), private)
	}
	assert.Contains(t, i.log(), `"msg":"ran a script"`)
}

// Any page in the user's browser can send requests to the daemon, some without
// asking first. None may reach a plugin or run a script.
func TestServe_PagesCantReachPlugins(t *testing.T) {
	i := running(t)
	i.plugin("titles", titlesPlugin)
	i.ok("project", "create", "WEB", "Web")
	i.ok("ticket", "create", "WEB", "One")
	i.ok("plugin", "enable", "titles", "--allow", "tickets:read,tickets:write")
	i.plugin("evil", `ticketer.log.info("evil runs")`)
	before := i.api("/plugins")

	requests := map[string]string{
		"/plugins/evil/enable":    `{"permissions":[]}`,
		"/plugins/titles/disable": "",
		"/plugins/titles/reload":  "",
		"/plugins/reload":         "",
		"/scripts/run":            `{"source":"ticketer.log.info('evil runs') ticketer.ticket.update('WEB-001', { title = 'evil' })","permissions":["tickets:write"]}`,
		"/actions/title.set/run":  `{"ticket":"WEB-001","config":{"title":"evil"}}`,
	}
	for path, body := range requests {
		for _, contentType := range []string{"application/json", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", ""} {
			for _, origin := range []string{"https://evil.example.com", "null", "http://localhost:3000", "http://127.0.0.1"} {
				header := []string{"Origin", origin}
				if contentType != "" {
					header = append(header, "Content-Type", contentType)
				}
				status, answer := i.post(path, body, header...)
				assert.Equal(t, 403, status, "%s %s %s: %s", path, contentType, origin, answer)
			}
			// Even if a browser left out the origin, it can't send JSON without asking.
			if body != "" && contentType != "application/json" {
				header := []string{}
				if contentType != "" {
					header = append(header, "Content-Type", contentType)
				}
				status, _ := i.post(path, body, header...)
				assert.Equal(t, 415, status, "%s %s", path, contentType)
			}
		}
		// The question that comes before a JSON request gets no permission.
		req, err := http.NewRequest("OPTIONS", i.base()+"/api/v1"+path, nil)
		require.NoError(t, err)
		req.Header.Set("Origin", "https://evil.example.com")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "content-type")
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		assert.Equal(t, 403, res.StatusCode)
		assert.Empty(t, res.Header.Get("Access-Control-Allow-Origin"))
		// DNS rebinding.
		req, err = http.NewRequest("POST", i.base()+"/api/v1"+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Host = "evil.example.com"
		req.Header.Set("Content-Type", "application/json")
		res, err = http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		assert.Equal(t, 403, res.StatusCode)
	}
	assert.Equal(t, before, i.api("/plugins"))
	assert.Contains(t, i.ok("ticket", "show", "WEB-001"), "One")
	assert.NotContains(t, i.log(), "evil runs")

	// They work for the page of Ticketer itself.
	status, _ := i.post("/plugins/evil/enable", requests["/plugins/evil/enable"], "Origin", i.base(), "Content-Type", "application/json")
	assert.Equal(t, 200, status)
}
