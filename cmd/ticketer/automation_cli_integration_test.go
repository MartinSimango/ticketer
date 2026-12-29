//go:build integration

package main_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

const triage = `
	ticketer.permissions{ "tickets:read", "tickets:write", "action:title.set" }
	ticketer.automation{ name = "assign", on = "ticket.created", when = { project = "WEB" }, run = "ticket.update", config = { assignee = "ada" } }
	ticketer.automation{ name = "title", on = "ticket.moved", when = { to = "done" }, run = "title.set", config = { title = "Private title" } }
	ticketer.automation{ name = "fails", on = "ticket.created", when = function(event) error("about " .. event.data.ticket.title) end, run = "title.set" }`

func TestCLI_Automations(t *testing.T) {
	i := running(t)
	write := func(src string) {
		testsupport.WriteFile(t, filepath.Join(i.lua, "automations", "triage.lua"), src)
	}
	code, out, errs := i.cli("", "automation", "list")
	assert.Equal(t, []any{0, "", "No automations\n"}, []any{code, out, errs})
	write(triage)
	i.plugin("titles", titlesPlugin)
	i.ok("project", "create", "WEB", "Web")
	assert.Regexp(t, `^NAME +STATE +RULE +ON +RUNS +ERROR\ntriage +disabled *\n$`, i.ok("automation", "list"))

	code, _, errs = i.cli("", "automation", "enable", "triage")
	assert.Equal(t, 2, code)
	assert.Contains(t, errs, "The automation triage asks for action:title.set, tickets:read, tickets:write. If that is all right, add --allow action:title.set --allow tickets:read")
	code, _, errs = i.cli("", "automation", "enable", "triage", "--allow", "tickets:read")
	assert.Equal(t, 1, code)
	assert.Contains(t, errs, `the automation "triage" asks for other permissions than you were shown`)
	allow := []string{"automation", "enable", "triage", "--allow", "tickets:read,tickets:write,action:title.set"}
	code, out, errs = i.cli("", allow...)
	assert.Equal(t, 1, code)
	assert.Equal(t, "Enabled the automation triage. It may: action:title.set, tickets:read, tickets:write\n", out)
	assert.Contains(t, errs, `the rule title of the automation triage can't work: no running plugin has the action "title.set"`)
	i.ok("plugin", "enable", "titles", "--allow", "tickets:read,tickets:write")
	i.ok("automation", "reload", "triage")
	assert.Regexp(t, `triage +running +assign +ticket.created +ticket.update *\ntriage +running +title +ticket.moved +title.set *\n`, i.ok("automation", "reload"))

	// Rules run, and the history has what the log must not.
	i.ok("ticket", "create", "WEB", "Secret one")
	i.ok("ticket", "move", "WEB-001", "done")
	succeeded := func(rule string) func() bool {
		return func() bool {
			return strings.Contains(i.api("/automation-runs?rule="+rule), `"status":"succeeded"`)
		}
	}
	require.Eventually(t, succeeded("title"), 20*time.Second, 20*time.Millisecond)
	require.Eventually(t, succeeded("assign"), 20*time.Second, 20*time.Millisecond)
	assert.Contains(t, i.ok("ticket", "show", "WEB-001"), "Private title")
	assert.Contains(t, i.ok("ticket", "show", "WEB-001"), "ada")
	history := i.ok("automation", "history", "triage")
	assert.Regexp(t, `^ID +CREATED +AUTOMATION +RULE +EVENT +ABOUT +ACTION +STATUS +ATTEMPTS +TOOK +RESULT\n`, history)
	assert.Regexp(t, `triage +title +ticket.moved +WEB-001 +title.set +succeeded +1 +\d+ ms +"(Secret one|Private title)"`, history)
	assert.Regexp(t, `fails +ticket.created +WEB-001 +title.set +retrying +\d+ +\d+ ms +its condition failed: automations/triage.lua:5: about`, history)
	var runs []object
	i.json(&runs, "automation", "history", "--rule", "assign", "--status", "succeeded", "--limit", "5")
	assert.Len(t, runs, 1)
	code, _, _ = i.cli("", "automation", "history", "--status", "nope")
	assert.Equal(t, 1, code)
	for _, private := range []string{"Secret one", "Private title", "its condition failed", "title.set"} {
		assert.NotContains(t, strings.ReplaceAll(i.log(), `"permissions":["action:title.set"`, ""), private)
	}

	// After a restart they go on, and nothing that is done runs again.
	i.ok("ticket", "update", "WEB-001", "--title", "New", "--assignee", "bob")
	i.must("daemon", "restart")
	var one object
	require.Eventually(t, func() bool {
		return strings.Contains(i.api("/automations/triage"), `"state":"running"`) && !strings.Contains(i.api("/automations/triage"), "problem")
	}, 20*time.Second, 20*time.Millisecond)
	i.ok("ticket", "create", "WEB", "Two")
	require.Eventually(t, func() bool { return strings.Contains(i.ok("ticket", "show", "WEB-002"), "ada") }, 20*time.Second, 20*time.Millisecond)
	assert.Contains(t, i.ok("ticket", "show", "WEB-001"), "bob")

	write(strings.Replace(triage, "ticket.moved", "ticket.mooved", 1))
	code, out, errs = i.cli("", "automation", "reload", "triage")
	assert.Equal(t, 1, code)
	assert.Equal(t, "The automation triage is now: running\n", out)
	assert.Contains(t, errs, `has a problem, but is still running: automations/triage.lua:4: the rule "title": on is "ticket.mooved", and there is no such event`)

	_, out, _ = i.cli("", "__complete", "automation", "enable", "")
	assert.Contains(t, out, "triage\trunning")
	_, out, _ = i.cli("", "__complete", "automation", "enable", "triage", "--allow", "")
	assert.Contains(t, out, "action:title.set\trun the action title.set, which can do all that you granted its plugin")

	disabled := i.json(&one, "automation", "disable", "triage")
	assert.Equal(t, "disabled", one["state"])
	assert.Equal(t, i.api("/automations/triage"), disabled)
	assert.NotContains(t, i.api("/automation-runs"), "retrying")
	i.must("daemon", "restart")
	assert.Contains(t, i.api("/automations/triage"), `"state":"disabled"`)
	code, _, _ = i.cli("", "automation", "disable", "nope")
	assert.Equal(t, 3, code)
}
