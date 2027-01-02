//go:build unit && !windows

package agents_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// standIn is a claude that notes how it was called, one line per argument, and
// starts nothing. Its sessions are s1, s2 and so on, and agents.json is its list.
const standIn = `#!/bin/sh
d=$(dirname "$0")
if [ "$1" = agents ]; then
  [ -f "$d/agents.err" ] && { cat "$d/agents.err" >&2; exit 1; }
  cat "$d/agents.json"
  exit
fi
[ "$1" = stop ] && { echo "$2" >> "$d/stops"; exit; }
n=$(( $(cat "$d/count" 2>/dev/null || echo 0) + 1 ))
echo $n > "$d/count"
{ pwd -P; for a in "$@"; do printf '%s\n' "$a"; done; } > "$d/call$n"
[ -f "$d/wait" ] && while [ -f "$d/wait" ]; do sleep 0.02; done
[ -f "$d/fail" ] && { cat "$d/fail" >&2; exit 1; }
[ -f "$d/odd" ] && { echo "All right"; exit; }
[ "$2" = --resume ] && n=1
echo "backgrounded · s$n · x"
echo "  claude attach s$n    open in this terminal"
`

type fixture struct {
	*testing.T
	store   *storage.Store
	tickets *service.TicketService
	sources *service.SourceService
	runs    *service.AgentService
	opts    agents.Options
	starter *agents.Starter
	bin     string // where the stand-in is
	code    string // the folder of the source
}

func setup(t *testing.T) *fixture {
	store := testsupport.NewStore(t)
	// Never the logs of the user's own sessions.
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	f := &fixture{
		T: t, store: store, tickets: service.NewTicketService(store), sources: service.NewSourceService(store),
		runs: service.NewAgentService(store), bin: t.TempDir(),
	}
	var err error
	f.code, err = filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	_, err = service.NewProjectService(store).Create(t.Context(), api.ProjectCreate{Key: "WEB", Name: "Web"})
	require.NoError(t, err)
	_, err = f.sources.Create(t.Context(), "WEB", api.SourceCreate{Path: f.code, Name: new("Code")})
	require.NoError(t, err)
	for range 5 {
		_, err = f.tickets.Create(t.Context(), api.TicketCreate{Project: "WEB", Title: "Secret title"})
		require.NoError(t, err)
	}
	f.file("claude", standIn)
	require.NoError(t, os.Chmod(filepath.Join(f.bin, "claude"), 0o755))
	f.file("agents.json", "[]")
	f.opts = agents.Options{Tickets: f.tickets, Sources: f.sources, Columns: service.NewColumnService(store), Questions: service.NewQuestionService(store), DataDir: "/data of ada", Programs: map[string]string{"claude": filepath.Join(f.bin, "claude")}}
	f.start()
	t.Cleanup(func() { f.starter.Stop() })
	return f
}

func (f *fixture) start() {
	f.starter = agents.NewStarter(f.store, f.opts)
	require.NoError(f, f.starter.Start(f.Context()))
}

func (f *fixture) file(name, content string) {
	f.Helper()
	require.NoError(f, os.WriteFile(filepath.Join(f.bin, name), []byte(content), 0o644))
}

func (f *fixture) remove(name string) { require.NoError(f, os.Remove(filepath.Join(f.bin, name))) }

// calls is how often claude was asked to start something.
func (f *fixture) calls() int {
	files, err := filepath.Glob(filepath.Join(f.bin, "call*"))
	require.NoError(f, err)
	return len(files)
}

func (f *fixture) request(event string, r agents.Request) *api.AgentRun {
	f.Helper()
	if r.Agent == "" { // most of these tests are about Claude
		r.Agent = "claude"
	}
	ctx := events.WithOrigin(f.Context(), "plugin:x", 1)
	run, err := f.starter.Request(ctx, agents.Cause{Origin: "plugin:x", Event: event}, r)
	require.NoError(f, err)
	return run
}

// last is the last run for a ticket, once it is no longer starting.
func (f *fixture) last(ticket string) (out api.AgentRun) {
	f.Helper()
	require.Eventually(f, func() bool {
		runs, err := f.runs.List(f.Context(), "", ticket, false)
		require.NoError(f, err)
		if len(runs) > 0 { // those after the first are earlier ones, still at work
			out = runs[0]
		}
		return len(runs) > 0 && out.Status != api.AgentRunStarting
	}, 20*time.Second, 5*time.Millisecond)
	return out
}

// try starts an agent and returns how that went.
func (f *fixture) try(r agents.Request) api.AgentRun {
	f.Helper()
	id := f.request("", r).Id
	out := f.last(r.Ticket)
	require.Equal(f, id, out.Id)
	return out
}

func (f *fixture) listed(sessions ...map[string]any) {
	b, err := json.Marshal(sessions)
	require.NoError(f, err)
	// In one step: a starter that waits may read it at any moment.
	f.file("agents.next", string(b))
	require.NoError(f, os.Rename(filepath.Join(f.bin, "agents.next"), filepath.Join(f.bin, "agents.json")))
}

func TestStarter(t *testing.T) {
	f := setup(t)
	run := f.try(agents.Request{Ticket: "web-001", Model: "opus", Effort: "high", PermissionMode: "acceptEdits", Worktree: true})
	assert.NotEmpty(t, run.CreatedAt)
	run.CreatedAt = ""
	run.TicketTokens = api.Tokens{} // usage_test.go
	assert.Equal(t, api.AgentRun{
		Id: "1", Agent: api.AgentClaude, Command: "claude attach s1", Ticket: "WEB-001", StartedBy: "plugin:x", Purpose: api.AgentWork, Status: api.AgentRunStarted, State: api.AgentWorking, Model: "opus", Effort: "high", Folder: f.code, Session: "s1",
	}, run)

	b, err := os.ReadFile(filepath.Join(f.bin, "call1"))
	require.NoError(t, err)
	head, prompt, _ := strings.Cut(string(b), "Work on ")
	assert.Equal(t, []string{
		f.code, "--bg", "--name", "WEB-001", "--worktree", "WEB-001", "--model", "opus", "--effort", "high", "--permission-mode", "acceptEdits", "--", "",
	}, strings.Split(head, "\n"))
	assert.Contains(t, prompt, "ticketer ticket show WEB-001")
	assert.Contains(t, prompt, "main copy of the code is "+f.code)
	assert.Contains(t, prompt, "move the ticket to under_review")
	assert.NotContains(t, prompt, "Secret title", "others can see the arguments of a program")

	f.try(agents.Request{Ticket: "WEB-002"})
	b, err = os.ReadFile(filepath.Join(f.bin, "call2"))
	require.NoError(t, err)
	assert.Equal(t, []string{f.code, "--bg", "--name", "WEB-002"}, strings.Split(string(b), "\n")[:4], "the rest is up to the user's settings")
	assert.NotContains(t, string(b), "--model")
	assert.NotContains(t, string(b), "worktree")

	list, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{Type: api.AgentStarted})
	require.NoError(t, err)
	require.Len(t, list, 2)
	e := list[0]
	assert.Equal(t, []any{"WEB-001", "WEB", "plugin:x", 1}, []any{e.EntityId, *e.Project, e.Origin, e.Depth})
	data, err := e.Data.AsAgentEventData()
	require.NoError(t, err)
	assert.Equal(t, api.AgentEventData{Ticket: "WEB-001", Agent: api.AgentClaude, StartedBy: "plugin:x", Purpose: api.AgentWork, Model: "opus", Effort: "high"}, data)
}

// Two agents on one ticket would undo each other's work.
func TestStarter_OneForATicket(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	r := agents.Request{Ticket: "WEB-001"}
	require.Equal(t, api.AgentRunStarted, f.try(r).Status)
	for _, state := range []string{"working", "blocked", "something new", ""} {
		f.listed(map[string]any{"id": "s1", "state": state})
		run := f.try(r)
		assert.Equal(t, api.AgentRunFailed, run.Status, state)
		assert.Contains(t, run.Error, "still at work on this ticket. To see it: `claude attach s1`")
	}
	f.file("agents.json", "what?")
	assert.Contains(t, f.try(r).Error, "can't find out what other agents are doing, so none was started: claude's list of agents can't be read")
	f.file("agents.err", "unknown command agents\n")
	assert.Contains(t, f.try(r).Error, "claude says: unknown command agents")
	f.remove("agents.err")
	require.Equal(t, 1, f.calls())

	f.listed(map[string]any{"id": "s1", "state": "done"}, map[string]any{"kind": "interactive", "pid": 7})
	assert.Equal(t, "s2", f.try(r).Session)
	f.listed() // stopped and removed
	assert.Equal(t, "s3", f.try(r).Session)
}

// What a failed start left running counts too: it has the ticket's name.
func TestStarter_StartedAllTheSame(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	f.file("odd", "")
	require.Equal(t, api.AgentRunFailed, f.try(agents.Request{Ticket: "WEB-001"}).Status)
	f.remove("odd")
	f.listed(map[string]any{"id": "x9", "name": "WEB-001", "state": "working"})
	assert.Contains(t, f.try(agents.Request{Ticket: "WEB-001"}).Error, "`claude attach x9`")
	assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-002"}).Status)
	f.listed(map[string]any{"id": "x9", "name": "WEB-001", "state": "done"})
	assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001"}).Status)
}

func TestStarter_NewSessionCountsAtOnce(t *testing.T) {
	f := setup(t)
	require.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001"}).Status)
	assert.Contains(t, f.try(agents.Request{Ticket: "WEB-001"}).Error, "still at work", "though it isn't in the list yet")
}

// One that waits for the user's answers does nothing, so it takes no place.
func TestStarter_WaitingTakesNoPlace(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	var sessions []map[string]any
	for i := 1; i <= 4; i++ {
		ticket := fmt.Sprintf("WEB-%03d", i)
		require.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: ticket}).Status, ticket)
		sessions = append(sessions, map[string]any{"id": fmt.Sprintf("s%d", i), "name": ticket, "state": "working", "status": "idle"})
		f.listed(sessions...)
	}
}

func TestStarter_ThreeAtMost(t *testing.T) {
	f := setup(t)
	for i := 1; i <= 4; i++ {
		run := f.try(agents.Request{Ticket: fmt.Sprintf("WEB-%03d", i)})
		if i == 4 {
			assert.Equal(t, api.AgentRunFailed, run.Status)
			assert.Contains(t, run.Error, "3 agents that Ticketer started are still at work")
		} else {
			assert.Equal(t, api.AgentRunStarted, run.Status, run.Error)
		}
	}
	assert.Equal(t, 3, f.calls())
}

// An event can be delivered twice.
func TestStarter_OncePerEvent(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	r := agents.Request{Ticket: "WEB-001"}
	first := f.request("7", r)
	assert.Equal(t, api.AgentRunStarting, first.Status)
	f.last("WEB-001")
	again := f.request("7", r)
	assert.Equal(t, first.Id, again.Id)
	assert.Equal(t, "s1", again.Session)
	assert.NotEqual(t, first.Id, f.request("8", r).Id)
	assert.Equal(t, "s2", f.last("WEB-001").Session)
	assert.Equal(t, 2, f.calls())
}

// Nobody knows whether a start that was cut off worked, so it isn't repeated.
func TestStarter_Crash(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	f.starter.Stop()
	cut := f.request("7", agents.Request{Ticket: "WEB-001"}) // nobody takes it
	f.start()
	run := f.last("WEB-001")
	assert.Equal(t, cut.Id, run.Id)
	assert.Equal(t, api.AgentRunFailed, run.Status)
	assert.Contains(t, run.Error, "Ticketer ended while it was starting Claude")
	assert.Equal(t, cut.Id, f.request("7", agents.Request{Ticket: "WEB-001"}).Id, "the event comes again")
	assert.Equal(t, 0, f.calls())
	assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001"}).Status)
}

func TestStarter_Failures(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	r := agents.Request{Ticket: "WEB-001"}
	f.file("fail", "Workspace not trusted.\n  Run `claude` in "+f.code+" once\x1b[31m\n")
	run := f.try(r)
	assert.Equal(t, api.AgentRunFailed, run.Status)
	assert.Contains(t, run.Error, "claude says: Workspace not trusted. Run `claude` in "+f.code+" once")
	assert.NotContains(t, run.Error, "\x1b")
	f.file("fail", strings.Repeat("é", 5000))
	assert.Less(t, len(f.try(r).Error), 1300)
	f.file("fail", "")
	assert.Contains(t, f.try(r).Error, "it ended with exit status 1")
	f.remove("fail")
	f.file("odd", "")
	assert.Contains(t, f.try(r).Error, "didn't say which session it started")
	f.remove("odd")

	api2, err := f.sources.Create(t.Context(), "WEB", api.SourceCreate{Path: t.TempDir(), Name: new("API")})
	require.NoError(t, err)
	assert.Contains(t, f.try(r).Error, "the ticket doesn't say which one")
	_, err = f.tickets.Update(t.Context(), "WEB-001", api.TicketUpdate{Source: new("api")})
	require.NoError(t, err)
	assert.Equal(t, api2.Path, f.try(r).Folder)
	require.NoError(t, os.Remove(api2.Path))
	assert.Contains(t, f.try(r).Error, "the folder of the ticket's source isn't there")
	require.NoError(t, f.sources.Delete(t.Context(), "WEB", "api"))
	require.NoError(t, f.sources.Delete(t.Context(), "WEB", "code"))
	assert.Contains(t, f.try(r).Error, "doesn't say where its code is")

	// The reason can name folders, and events go to webhooks.
	list, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{Type: api.AgentFailed})
	require.NoError(t, err)
	b, err := json.Marshal(list)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "orkspace")
	assert.NotContains(t, string(b), f.code)
}

func TestStarter_TooManyWaiting(t *testing.T) {
	f := setup(t)
	f.file("wait", "")
	f.request("", agents.Request{Ticket: "WEB-001"})
	require.Eventually(t, func() bool { return f.calls() == 1 }, 20*time.Second, 5*time.Millisecond)
	for range agents.MaxWaiting {
		assert.Equal(t, api.AgentRunStarting, f.request("", agents.Request{Ticket: "WEB-002"}).Status)
	}
	assert.Equal(t, api.AgentRunFailed, f.request("", agents.Request{Ticket: "WEB-003"}).Status)
	assert.Contains(t, f.last("WEB-003").Error, "too many other agents are waiting")
	require.NoError(t, f.tickets.Delete(t.Context(), "WEB-001"), "while it is being started")
	f.remove("wait")
	f.last("WEB-002")
}

func TestStarter_Request(t *testing.T) {
	f := setup(t)
	for want, r := range map[string]agents.Request{
		"needs the ticket's id": {},
		`the model "--yolo"`:    {Agent: "claude", Ticket: "WEB-001", Model: "--yolo"},
		`the model "a b"`:       {Agent: "claude", Ticket: "WEB-001", Model: "a b"},
		`the effort "none"`:     {Agent: "claude", Ticket: "WEB-001", Effort: "none"},
		"nobody watches":        {Agent: "claude", Ticket: "WEB-001", PermissionMode: "bypassPermissions"},
		`permission mode "x"`:   {Agent: "claude", Ticket: "WEB-001", PermissionMode: "x"},
		"None is assumed":       {Ticket: "WEB-001"},
		"not found":             {Agent: "claude", Ticket: "WEB-999"},
	} {
		_, err := f.starter.Request(t.Context(), agents.Cause{Origin: "x"}, r)
		assert.ErrorContains(t, err, want)
	}
	for _, model := range []string{"opus", "claude-opus-4-5", "opus[1m]", "us.anthropic.claude-x:0"} {
		assert.NoError(t, agents.Request{Agent: "claude", Ticket: "x", Model: model}.Check())
	}
	deep := events.WithOrigin(t.Context(), "plugin:x", events.MaxDepth+1)
	_, err := f.starter.Request(deep, agents.Cause{Origin: "plugin:x"}, agents.Request{Agent: "claude", Ticket: "WEB-001"})
	assert.ErrorIs(t, err, events.ErrTooDeep)
	runs, err := f.runs.List(t.Context(), "WEB", "", false)
	require.NoError(t, err)
	assert.Equal(t, []api.AgentRun{}, runs)
	_, err = f.runs.List(t.Context(), "NOPE", "", false)
	assert.ErrorContains(t, err, "not found")
	_, err = f.runs.List(t.Context(), "", "WEB-999", false)
	assert.ErrorContains(t, err, "not found")
}

func TestFind(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	program := func(path string) string {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755))
		return path
	}
	local := program(filepath.Join(home, ".local", "bin", "claude"))
	got, err := agents.Find("")
	require.NoError(t, err)
	assert.Equal(t, local, got)
	t.Setenv("PATH", filepath.Dir(program(filepath.Join(home, "path", "claude"))))
	got, err = agents.Find("")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "path", "claude"), got)
	other := program(filepath.Join(home, "other"))
	got, err = agents.Find(other)
	require.NoError(t, err)
	assert.Equal(t, other, got)
	for _, bad := range []string{"claude", filepath.Join(home, "nope")} {
		_, err = agents.Find(bad)
		assert.ErrorContains(t, err, "TICKETER_CLAUDE must be the full path")
	}
}

// After the user's answers the same session goes on, with what it was started with.
func TestStarter_Resume(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	resume := func(event, ticket string) *api.AgentRun {
		run, err := f.starter.Resume(events.WithOrigin(t.Context(), "plugin:x", 1), agents.Cause{Origin: "plugin:x", Event: event}, ticket)
		require.NoError(t, err)
		return run
	}
	call := func(n int) []string {
		b, err := os.ReadFile(filepath.Join(f.bin, fmt.Sprintf("call%d", n)))
		require.NoError(t, err)
		return strings.Split(string(b), "\n")
	}
	assert.Nil(t, resume("1", "WEB-001"), "no agent was started on it")
	f.try(agents.Request{Ticket: "WEB-001", Model: "opus", Effort: "high", PermissionMode: "plan", Worktree: true})
	other, err := f.starter.Resume(t.Context(), agents.Cause{Origin: "plugin:y"}, "WEB-001")
	require.NoError(t, err)
	assert.Nil(t, other, "another plugin's agent")
	_, err = f.starter.Resume(t.Context(), agents.Cause{Origin: "plugin:x"}, "WEB-999")
	assert.ErrorContains(t, err, "not found")

	worktree, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	listed := map[string]any{"id": "s1", "sessionId": "s1-long", "name": "WEB-001", "state": "working", "cwd": worktree}
	f.listed(listed)
	run := resume("2", "WEB-001")
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, 1, f.calls(), "its turn isn't over")
	listed["status"] = "idle" // Claude may go on calling it working
	f.listed(listed)
	last := f.last("WEB-001")
	assert.Equal(t, []string{run.Id, "s1", "opus", "high", string(api.AgentRunStarted)}, []string{last.Id, last.Session, last.Model, last.Effort, string(last.Status)}, last.Error)
	got := call(2)
	assert.Equal(t, []string{worktree, "--bg", "--resume", "s1-long", "--"}, got[:5], "options would start a copy")
	assert.Contains(t, got[5], "list_questions")
	stops, err := os.ReadFile(filepath.Join(f.bin, "stops"))
	require.NoError(t, err)
	assert.Equal(t, "s1\n", string(stops))
	assert.Equal(t, run.Id, resume("2", "WEB-001").Id, "the event comes again")
	assert.Equal(t, 2, f.calls())
	f.try(agents.Request{Ticket: "WEB-001"})
	assert.Contains(t, f.last("WEB-001").Error, "still at work", "another one is never started beside it")
	assert.Equal(t, 2, f.calls())

	// Without its folder, or removed, a new one starts like the first.
	require.NoError(t, os.Remove(worktree))
	listed["state"] = "done"
	f.listed(listed)
	resume("3", "WEB-001")
	require.Equal(t, api.AgentRunStarted, f.last("WEB-001").Status)
	f.listed()
	resume("4", "WEB-001")
	require.Equal(t, api.AgentRunStarted, f.last("WEB-001").Status)
	for _, n := range []int{3, 4} {
		assert.Equal(t, call(1), call(n))
	}
}

// It may be waiting for the user, who doesn't come.
func TestStarter_ResumeGivesUp(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	f.try(agents.Request{Ticket: "WEB-001"})
	f.listed(map[string]any{"id": "s1", "sessionId": "s1", "name": "WEB-001", "state": "blocked", "cwd": f.code})
	agents.DontWait(t)
	_, err := f.starter.Resume(t.Context(), agents.Cause{Origin: "plugin:x"}, "WEB-001")
	require.NoError(t, err)
	assert.Contains(t, f.last("WEB-001").Error, "still at work on this ticket. To see it: `claude attach s1`")
}

// An agent that refines can only read, whatever the user's settings allow.
func TestStarter_Refine(t *testing.T) {
	agents.Settle(t)
	f := setup(t)
	call := func(n int) []string {
		b, err := os.ReadFile(filepath.Join(f.bin, fmt.Sprintf("call%d", n)))
		require.NoError(t, err)
		return strings.Split(string(b), "\n")
	}
	self, err := os.Executable()
	require.NoError(t, err)
	mcp := fmt.Sprintf(`{"mcpServers":{"ticketer":{"command":%q,"args":["mcp"],"env":{"TICKETER_DATA_DIR":"/data of ada"}}}}`, self)
	want := func(tools string, allowed ...string) []string {
		return slices.Concat([]string{
			f.code, "--bg", "--name", "WEB-001 refine", "--model", "haiku",
			"--restricted", "--strict-mcp-config", "--mcp-config", mcp, "--permission-mode", "dontAsk", "--tools", tools, "--allowedTools",
		}, allowed, []string{
			"mcp__ticketer__get_ticket", "mcp__ticketer__search_tickets", "mcp__ticketer__list_questions", "mcp__ticketer__ask_questions", "mcp__ticketer__propose_spec", "--",
		})
	}
	refine := agents.Request{Ticket: "WEB-001", Model: "haiku", Refine: true, Graphify: true}
	assert.Equal(t, api.AgentRefine, f.try(refine).Purpose)
	got := call(1)
	assert.Equal(t, want("Read,Grep,Glob"), got[:len(want(""))], "the source has no graph")
	text := strings.Join(got, "\n")
	assert.NotContains(t, text, "graphify")
	assert.NotContains(t, text, "Secret title")
	assert.Contains(t, text, "ask with ask_questions")

	require.NoError(t, os.Mkdir(filepath.Join(f.code, "graphify-out"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.code, "graphify-out", "graph.json"), []byte("{}"), 0o644))
	f.try(refine)
	got = call(2)
	assert.Equal(t, want("Read,Grep,Glob,Bash", "Bash(graphify query *)"), got[:len(want("", ""))])
	assert.Contains(t, strings.Join(got, "\n"), "graphify query")
	refine.Graphify = false
	f.try(refine)
	assert.NotContains(t, strings.Join(call(3), "\n"), "graphify")

	// It goes on twice, and is to come to an end the second time.
	for _, more := range []string{"ask with ask_questions", "Don't ask anything more"} {
		f.listed(map[string]any{"id": f.last("WEB-001").Session, "sessionId": "long", "name": "WEB-001 refine", "state": "working", "status": "idle", "cwd": f.code})
		_, err := f.starter.Resume(t.Context(), agents.Cause{Origin: "plugin:x"}, "WEB-001")
		require.NoError(t, err)
		run := f.last("WEB-001")
		require.Equal(t, api.AgentRunStarted, run.Status, run.Error)
		assert.Equal(t, api.AgentRefine, run.Purpose)
		got := strings.Join(call(f.calls()), "\n")
		assert.Contains(t, got, "--resume\nlong\n--\n")
		assert.Contains(t, got, more)
	}

	session := f.last("WEB-001").Session

	// While something waits for the user, another one would only ask the same.
	_, err = f.opts.Questions.Propose(t.Context(), "WEB-001", "Do it")
	require.NoError(t, err)
	assert.Contains(t, f.try(refine).Error, "`ticketer ticket answer WEB-001`")

	// One that waits doesn't keep an agent from the work; one that reads does.
	refining := map[string]any{"id": session, "name": "WEB-001 refine", "state": "working", "status": "busy"}
	f.listed(refining)
	assert.Contains(t, f.try(agents.Request{Ticket: "WEB-001"}).Error, "still at work")
	refining["status"] = "idle"
	f.listed(refining)
	assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001"}).Status)
	f.listed()
	gone, err := f.starter.Resume(t.Context(), agents.Cause{Origin: "plugin:refine"}, "WEB-001")
	require.NoError(t, err)
	assert.Nil(t, gone, "the last agent isn't one of that plugin")
}

func TestStarter_NotForAgents(t *testing.T) {
	f := setup(t)
	ctx := agents.AskedByAgent(t.Context())
	_, err := f.starter.Request(ctx, agents.Cause{Origin: "plugin:x"}, agents.Request{Agent: "claude", Ticket: "WEB-001", Refine: true})
	assert.ErrorContains(t, err, "an agent can't start another one")
	_, err = f.starter.Resume(ctx, agents.Cause{Origin: "plugin:x"}, "WEB-001")
	assert.ErrorContains(t, err, "an agent can't start another one")
	assert.Zero(t, f.calls())
}
