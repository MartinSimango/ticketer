//go:build unit && !windows

package agents_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// otherAgent stands in for the agents that run as processes. It notes how it was
// called, says which session it started as the real one does, and lives while
// the file "live" is there.
const otherAgent = `#!/bin/sh
d=$(dirname "$0")
[ "$1" = --version ] && { cat "$d/version" 2>/dev/null || echo "opencode v2.1.0"; exit; }
[ "$1 $2" = "session export" ] && { [ -f "$d/export-$4" ] && { cat "$d/export-$4"; exit; }; [ -f "$d/lost" ] && echo "Session not found" || echo '{}'; exit; }
[ "$1" = create-chat ] && { echo chat1; exit; }
n=$(( $(cat "$d/count" 2>/dev/null || echo 0) + 1 ))
echo $n > "$d/count"
env > "$d/env$n"
{ pwd -P; for a in "$@"; do printf '%s\n' "$a"; done; } > "$d/next$n"
mv "$d/next$n" "$d/call$n"
[ -f "$d/fail" ] && { cat "$d/fail" >&2; exit 1; }
case "$(basename "$0")" in
codex) echo '{"type":"thread.started","thread_id":"th1"}' ;;
opencode) echo '{"type":"step_start","sessionID":"ses_1"}' ;;
esac
while [ -f "$d/live" ]; do sleep 0.02; done
`

var others = []string{"codex", "opencode", "gemini", "copilot", "cursor"}

// withAgents gives the fixture a stand-in for every agent.
func withAgents(t *testing.T) *fixture {
	agents.Settle(t) // a turn that isn't over yet is asked about again at once
	agents.GraceFor(t, 100*time.Millisecond)
	f := setup(t)
	f.starter.Stop()
	for _, kind := range others {
		name := kind
		if kind == "cursor" {
			name = "cursor-agent"
		}
		f.file(name, otherAgent)
		require.NoError(t, os.Chmod(filepath.Join(f.bin, name), 0o755))
		f.opts.Programs[kind] = filepath.Join(f.bin, name)
	}
	f.opts.DataDir = t.TempDir()
	f.start()
	t.Cleanup(func() {
		_ = os.Remove(filepath.Join(f.bin, "live")) // let them all end
	})
	return f
}

func (f *fixture) read(name string) string {
	f.Helper()
	b, err := os.ReadFile(filepath.Join(f.bin, name))
	require.NoError(f, err)
	return string(b)
}

// ended lets the processes end, and waits for them.
func (f *fixture) ended() {
	f.Helper()
	f.remove("live")
	time.Sleep(300 * time.Millisecond)
}

func TestDetached_Start(t *testing.T) {
	session := map[string]string{"codex": "th1", "opencode": "ses_1", "cursor": "chat1"}
	opens := map[string]string{"codex": "codex resume ", "opencode": "opencode --session ", "gemini": "gemini --resume ", "copilot": "copilot --resume=", "cursor": "cursor-agent --resume "}
	for _, kind := range others {
		t.Run(kind, func(t *testing.T) {
			f := withAgents(t)
			run := f.try(agents.Request{Ticket: "WEB-001", Agent: kind, Model: "m1"})
			require.Equal(t, api.AgentRunStarted, run.Status, run.Error)
			assert.Equal(t, api.AgentKind(kind), run.Agent)
			if want := session[kind]; want != "" {
				assert.Equal(t, want, run.Session)
			} else {
				assert.Len(t, run.Session, 36)
			}
			assert.Equal(t, "cd "+f.code+" && "+opens[kind]+run.Session, run.Command)

			// One that chooses its own id may count as started before it wrote.
			require.Eventually(t, func() bool { return f.calls() == 1 }, 10*time.Second, 10*time.Millisecond)
			call := f.read("call1")
			assert.True(t, strings.HasPrefix(call, f.code+"\n"), "runs in the source")
			assert.Contains(t, call, "m1")
			assert.Contains(t, call, "Work on the ticket WEB-001")
			assert.NotContains(t, call, "Secret title")
			for _, flag := range []string{"bypass", "yolo", "--auto\n", "--force", "allow-all", "--trust", "--skip-trust", "approve-mcps", "--sandbox\n"} {
				assert.NotContains(t, call, flag)
			}
			assert.Contains(t, f.read("env1"), "TICKETER_DATA_DIR="+f.opts.DataDir+"\n")

			// The user answered: the same session goes on.
			resumed, err := f.starter.Resume(events.WithOrigin(t.Context(), "plugin:x", 1), agents.Cause{Origin: "plugin:x"}, "WEB-001")
			require.NoError(t, err)
			require.Eventually(t, func() bool { return f.calls() == 2 }, 10*time.Second, 10*time.Millisecond)
			assert.Contains(t, f.read("call2"), run.Session)
			assert.Contains(t, f.read("call2"), "The user answered")
			require.Eventually(t, func() bool {
				last := f.last("WEB-001")
				return last.Id == resumed.Id && last.Status == api.AgentRunStarted && last.Session == run.Session
			}, 10*time.Second, 10*time.Millisecond)
		})
	}
}

func TestDetached_Refine(t *testing.T) {
	f := withAgents(t)
	run := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex", Refine: true})
	require.Equal(t, api.AgentRunStarted, run.Status, run.Error)
	call := f.read("call1")
	for _, want := range []string{"--ignore-user-config", "--ignore-rules", `sandbox_mode="read-only"`, `approval_policy="never"`, `web_search="disabled"`, `"get_ticket","search_tickets"`} {
		assert.Contains(t, call, want)
	}

	run = f.try(agents.Request{Ticket: "WEB-002", Agent: "opencode", Refine: true})
	require.Equal(t, api.AgentRunStarted, run.Status, run.Error)
	env := f.read("env2")
	assert.Contains(t, env, "OPENCODE_DISABLE_PROJECT_CONFIG=1\n")
	assert.Contains(t, env, "HOME="+filepath.Join(f.opts.DataDir, "agents", "opencode-home")+"\n")
	assert.Contains(t, env, `{"action":"*","resource":"*","effect":"deny"}`)
	assert.Contains(t, env, `"codemode":false`)
	assert.NotContains(t, env, "ticketer_create_ticket")

	f.file("version", "1.4.0\n")
	run = f.try(agents.Request{Ticket: "WEB-003", Agent: "opencode", Refine: true})
	assert.Equal(t, api.AgentRunFailed, run.Status)
	assert.Contains(t, run.Error, "version 2")
	assert.Equal(t, 2, f.calls(), "nothing ran")
}

func TestDetached_Refused(t *testing.T) {
	for _, tc := range []struct {
		r    agents.Request
		want string
	}{
		{agents.Request{Agent: "gemini", Refine: true}, "can't refine with gemini"},
		{agents.Request{Agent: "copilot", Refine: true}, "can't refine with copilot"},
		{agents.Request{Agent: "cursor", Refine: true}, "can't refine with cursor"},
		{agents.Request{Agent: "codex", PermissionMode: "auto"}, "only claude"},
		{agents.Request{Agent: "codex", Effort: "max"}, "effort"},
		{agents.Request{Agent: "opencode", Effort: "low"}, "which has none"},
		{agents.Request{Agent: "gemini", Effort: "low"}, "which has none"},
		{agents.Request{Agent: "cursor", Effort: "low"}, "which has none"},
		{agents.Request{}, "needs its kind in the field agent: claude, codex, opencode"},
		{agents.Request{Agent: "aider"}, "only claude, codex"},
	} {
		tc.r.Ticket = "WEB-001"
		assert.ErrorContains(t, tc.r.Check(), tc.want, "%+v", tc.r)
	}
	assert.NoError(t, agents.Request{Ticket: "WEB-001", Agent: "copilot", Effort: "max"}.Check())
}

func TestDetached_Failure(t *testing.T) {
	f := withAgents(t)
	f.file("fail", "you are not logged in")
	run := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
	assert.Equal(t, api.AgentRunFailed, run.Status)
	assert.Equal(t, "codex says: you are not logged in", run.Error)
	assert.Empty(t, run.Command)
}

func TestDetached_SessionIsGone(t *testing.T) {
	f := withAgents(t)
	require.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001", Agent: "opencode"}).Status)
	f.file("lost", "")
	_, err := f.starter.Resume(events.WithOrigin(t.Context(), "plugin:x", 1), agents.Cause{Origin: "plugin:x"}, "WEB-001")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return f.calls() == 2 }, 10*time.Second, 10*time.Millisecond)
	assert.NotContains(t, f.read("call2"), "--session", "a new one")
	assert.Contains(t, f.read("call2"), "Work on the ticket")
}

func TestDetached_AtWork(t *testing.T) {
	f := withAgents(t)
	f.file("live", "")
	first := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
	require.Equal(t, api.AgentRunStarted, first.Status, first.Error)

	t.Run("no second agent on the ticket, of any kind", func(t *testing.T) {
		for _, kind := range []string{"codex", "gemini", "claude"} {
			run := f.try(agents.Request{Ticket: "WEB-001", Agent: kind})
			assert.Contains(t, run.Error, "Codex is still at work on this ticket", kind)
		}
	})

	t.Run("a restart of the daemon leaves it running", func(t *testing.T) {
		f.starter.Stop()
		f.start()
		run := f.try(agents.Request{Ticket: "WEB-001", Agent: "gemini"})
		assert.Contains(t, run.Error, "still at work")
	})

	t.Run("three at most, of all kinds together", func(t *testing.T) {
		require.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-002", Agent: "gemini"}).Status)
		claude := f.try(agents.Request{Ticket: "WEB-003"})
		require.Equal(t, api.AgentRunStarted, claude.Status)
		f.listed(map[string]any{"id": claude.Session, "name": "WEB-003", "state": "working"})
		assert.Contains(t, f.try(agents.Request{Ticket: "WEB-004", Agent: "copilot"}).Error, "3 agents")
	})

	t.Run("claude's list is needed once it has runs", func(t *testing.T) {
		f.file("agents.err", "broken")
		assert.Contains(t, f.try(agents.Request{Ticket: "WEB-005", Agent: "codex"}).Error, "can't find out")
		f.remove("agents.err")
	})

	t.Run("a process that ended is a turn that is over", func(t *testing.T) {
		f.ended()
		f.listed()
		assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"}).Status)
	})
}

func TestDetached_WithoutClaude(t *testing.T) {
	f := withAgents(t)
	require.NoError(t, os.Remove(filepath.Join(f.bin, "claude")))
	assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"}).Status)
}

// A pid that another process has by now doesn't count.
func TestDetached_ReusedPID(t *testing.T) {
	f := withAgents(t)
	f.file("live", "")
	require.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"}).Status)
	var run db.AgentRun
	require.NoError(t, f.store.ReadTx(t.Context(), func(q *storage.Queries) error {
		all, err := q.ListAgentProcesses(t.Context())
		require.Len(t, all, 1)
		run = all[0]
		return err
	}))
	pid := int(run.Pid)
	require.NoError(t, syscall.Kill(pid, 0))
	sid, err := exec.Command("ps", "-o", "pgid=", "-p", strconv.Itoa(pid)).Output()
	require.NoError(t, err)
	assert.Equal(t, strconv.Itoa(pid), strings.TrimSpace(string(sid)), "in a group of its own")
	require.NoError(t, f.store.Tx(t.Context(), func(q *storage.Queries) error {
		return q.RecordAgentProcess(t.Context(), db.RecordAgentProcessParams{ID: run.ID, Pid: run.Pid, ProcessStart: "another", Folder: run.Folder, Session: run.Session})
	}))
	assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"}).Status)
}

func TestDetached_Worktree(t *testing.T) {
	f := withAgents(t)
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@b"}, args...)...)
		cmd.Dir = f.code
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
		return string(out)
	}
	run := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex", Worktree: true})
	assert.Contains(t, run.Error, "Git says", "the source isn't a repository")

	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "x")
	want := filepath.Join(f.opts.DataDir, "worktrees", "WEB-001")
	for range 2 {
		run = f.try(agents.Request{Ticket: "WEB-001", Agent: "codex", Worktree: true})
		require.Equal(t, api.AgentRunStarted, run.Status, run.Error)
		assert.Equal(t, want, run.Folder)
		time.Sleep(200 * time.Millisecond)
	}
	assert.Contains(t, git("branch", "--list"), "ticketer/WEB-001")
	call := f.read("call2")
	assert.Contains(t, call, "sandbox_workspace_write.writable_roots=")
	assert.NotContains(t, call, ".git/hooks")
}
