//go:build unit && !windows

package agents_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// becomes waits until the last run of a ticket has a state.
func (f *fixture) becomes(ticket string, want api.AgentState) (out api.AgentRun) {
	f.Helper()
	require.Eventually(f, func() bool {
		out = f.last(ticket)
		return out.State == want
	}, 20*time.Second, 5*time.Millisecond, "never became %s", want)
	return out
}

// states are those in the events of a type.
func (f *fixture) states(typ api.EventType) (out []string) {
	f.Helper()
	list, err := service.NewEventService(f.store).List(f.Context(), service.EventFilter{Type: typ})
	require.NoError(f, err)
	for _, e := range list {
		b, err := json.Marshal(e.Data)
		require.NoError(f, err)
		var data struct{ Ticket, State string }
		require.NoError(f, json.Unmarshal(b, &data))
		assert.Equal(f, "plugin:x", e.Origin)
		out = append(out, data.Ticket+" "+data.State)
	}
	return out
}

func TestFollow_Claude(t *testing.T) {
	agents.FollowOften(t)
	agents.Settle(t)
	for _, tc := range []struct {
		name   string
		listed map[string]any
		want   api.AgentState
		ended  bool
	}{
		{"done", map[string]any{"state": "done"}, api.AgentFinished, true},
		{"its turn is over", map[string]any{"state": "working", "status": "idle"}, api.AgentFinished, true},
		{"failed", map[string]any{"state": "failed"}, api.AgentBroken, true},
		{"stopped in Claude", map[string]any{"state": "stopped"}, api.AgentStopped, true},
		{"needs the user", map[string]any{"state": "blocked"}, api.AgentWaiting, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			working := map[string]any{"id": "s1", "state": "working", "status": "busy"}
			f.listed(working)
			f.try(agents.Request{Ticket: "WEB-001"})
			time.Sleep(50 * time.Millisecond)
			run := f.last("WEB-001")
			require.Equal(t, api.AgentWorking, run.State)
			require.Empty(t, run.EndedAt)

			tc.listed["id"] = "s1"
			f.listed(tc.listed)
			run = f.becomes("WEB-001", tc.want)
			assert.Equal(t, tc.ended, run.EndedAt != "")
			assert.Equal(t, api.AgentRunStarted, run.Status, "it did start")
			if tc.ended {
				assert.Equal(t, []string{"WEB-001 " + string(tc.want)}, f.states(api.AgentEnded))
				return
			}
			assert.Equal(t, []string{"WEB-001 waiting"}, f.states(api.AgentChanged))
			f.listed(working)
			f.becomes("WEB-001", api.AgentWorking)
			assert.Empty(t, f.states(api.AgentEnded))
		})
	}

	t.Run("removed", func(t *testing.T) {
		f := setup(t)
		f.try(agents.Request{Ticket: "WEB-001"})
		assert.NotEmpty(t, f.becomes("WEB-001", api.AgentUnknown).EndedAt)
	})

	t.Run("no answer changes nothing", func(t *testing.T) {
		f := setup(t)
		f.listed(map[string]any{"id": "s1", "state": "working"})
		f.try(agents.Request{Ticket: "WEB-001"})
		f.file("agents.err", "broken")
		time.Sleep(100 * time.Millisecond)
		assert.Equal(t, api.AgentWorking, f.last("WEB-001").State)
	})
}

// A new session may be missing from Claude's list, or look idle, for a while.
func TestFollow_NewSession(t *testing.T) {
	agents.FollowOften(t)
	f := setup(t)
	f.try(agents.Request{Ticket: "WEB-001"})
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, api.AgentWorking, f.last("WEB-001").State)
	f.listed(map[string]any{"id": "s1", "state": "working", "status": "idle"})
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, api.AgentWorking, f.last("WEB-001").State)
}

func TestFollow_Detached(t *testing.T) {
	agents.FollowOften(t)
	t.Run("ends well", func(t *testing.T) {
		f := withAgents(t)
		f.file("live", "")
		assert.Equal(t, api.AgentWorking, f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"}).State)
		f.remove("live")
		assert.NotEmpty(t, f.becomes("WEB-001", api.AgentFinished).EndedAt)
		assert.Equal(t, []string{"WEB-001 finished"}, f.states(api.AgentEnded))
	})
	t.Run("ends with an error", func(t *testing.T) {
		f := withAgents(t)
		f.file("live", "")
		f.file("codex", strings.Replace(otherAgent, "sleep 0.02; done", "sleep 0.02; done\necho 'You hit your usage limit' >&2; exit 3", 1))
		f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
		f.remove("live")
		run := f.becomes("WEB-001", api.AgentBroken)
		assert.Equal(t, "codex says: You hit your usage limit", run.Error)
		assert.Equal(t, api.AgentRunStarted, run.Status)
	})
	t.Run("ends while the daemon is down", func(t *testing.T) {
		f := withAgents(t)
		f.file("live", "")
		f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
		f.starter.Stop()
		f.start()
		time.Sleep(50 * time.Millisecond)
		require.Equal(t, api.AgentWorking, f.last("WEB-001").State, "a new daemon finds it at work")
		f.starter.Stop()
		f.ended()
		f.start()
		// It is this process that started it, but the new starter didn't see how it ended.
		assert.NotEmpty(t, f.becomes("WEB-001", api.AgentUnknown).EndedAt)
	})
}

// What an agent asked says that it waits, also after its turn.
func TestFollow_Questions(t *testing.T) {
	agents.FollowOften(t)
	f := withAgents(t)
	questions := service.NewQuestionService(f.store)
	ask := func(ticket string) api.Question {
		w, err := questions.Ask(t.Context(), ticket, []service.Question{{Question: "Which?"}})
		require.NoError(t, err)
		return w[0]
	}
	ask("WEB-002") // before the run, so it isn't the agent's
	f.file("live", "")
	f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
	f.try(agents.Request{Ticket: "WEB-002", Agent: "codex"})
	w := ask("WEB-001")
	assert.Equal(t, api.AgentWorking, f.last("WEB-001").State, "it may go on")
	f.remove("live")
	assert.NotEmpty(t, f.becomes("WEB-001", api.AgentWaiting).EndedAt)
	f.becomes("WEB-002", api.AgentFinished)

	active, err := f.runs.List(t.Context(), "WEB", "", true)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, "WEB-001", active[0].Ticket)
	_, err = f.starter.StopAgent(t.Context(), active[0].Id)
	assert.ErrorContains(t, err, "isn't at work on WEB-001 any more", "there is nothing to stop")

	_, err = questions.Answer(t.Context(), "WEB-001", []api.Answer{{Question: w.Id, Answer: "This"}})
	require.NoError(t, err)
	assert.Equal(t, api.AgentFinished, f.last("WEB-001").State)
}

// A start that fails doesn't hide the agent that is at work.
func TestFollow_Both(t *testing.T) {
	agents.FollowOften(t)
	f := withAgents(t)
	f.file("live", "")
	first := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
	second := f.try(agents.Request{Ticket: "WEB-001", Agent: "gemini"})
	assert.Equal(t, api.AgentBroken, second.State)
	runs, err := f.runs.List(t.Context(), "", "WEB-001", false)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, []string{second.Id, first.Id}, []string{runs[0].Id, runs[1].Id})
	runs, err = f.runs.List(t.Context(), "", "WEB-001", true)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, first.Id, runs[0].Id)

	// Nor does it once that one has ended, until another start.
	_, err = f.starter.StopAgent(t.Context(), first.Id)
	require.NoError(t, err)
	runs, err = f.runs.List(t.Context(), "", "WEB-001", false)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, api.AgentStopped, client.CurrentRuns(runs)["WEB-001"].State)
	third := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
	runs, err = f.runs.List(t.Context(), "", "WEB-001", false)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	assert.Equal(t, third.Id, runs[0].Id)
}

func TestStopAgent(t *testing.T) {
	agents.FollowOften(t)
	t.Run("a process", func(t *testing.T) {
		f := withAgents(t)
		f.file("live", "")
		run := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
		stopped, err := f.starter.StopAgent(t.Context(), run.Id)
		require.NoError(t, err)
		assert.Equal(t, api.AgentStopped, stopped.State)
		assert.NotEmpty(t, stopped.EndedAt)
		assert.Equal(t, run.Command, stopped.Command, "its session can still be opened")
		time.Sleep(50 * time.Millisecond)
		assert.Equal(t, api.AgentStopped, f.last("WEB-001").State, "and not failed, since it was ended")
		list, err := service.NewEventService(f.store).List(t.Context(), service.EventFilter{Type: api.AgentEnded})
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "api", list[0].Origin, "a person did it")
		assert.Equal(t, api.AgentRunStarted, f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"}).Status, "another may start")
	})
	t.Run("a process that doesn't want to", func(t *testing.T) {
		agents.StopGrace(t, 200*time.Millisecond)
		f := withAgents(t)
		f.file("live", "")
		f.file("codex", strings.Replace(otherAgent, "#!/bin/sh\n", "#!/bin/sh\ntrap '' TERM\n", 1))
		run := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
		stopped, err := f.starter.StopAgent(t.Context(), run.Id)
		require.NoError(t, err)
		assert.Equal(t, api.AgentStopped, stopped.State)
	})
	t.Run("never another process with its pid", func(t *testing.T) {
		f := withAgents(t)
		f.file("live", "")
		run := f.try(agents.Request{Ticket: "WEB-001", Agent: "codex"})
		f.starter.Stop() // so that only StopAgent looks at it
		var stored db.AgentRun
		require.NoError(t, f.store.Tx(t.Context(), func(q *storage.Queries) error {
			all, err := q.ListAgentProcesses(t.Context())
			if err != nil {
				return err
			}
			stored = all[0]
			return q.RecordAgentProcess(t.Context(), db.RecordAgentProcessParams{ID: stored.ID, Pid: stored.Pid, ProcessStart: "another", Folder: stored.Folder, Session: stored.Session})
		}))
		_, err := f.starter.StopAgent(t.Context(), run.Id)
		require.NoError(t, err)
		p, err := os.FindProcess(int(stored.Pid))
		require.NoError(t, err)
		assert.NoError(t, p.Signal(syscall.Signal(0)), "it is still there")
	})
	t.Run("Claude", func(t *testing.T) {
		f := setup(t)
		f.listed(map[string]any{"id": "s1", "state": "working"})
		run := f.try(agents.Request{Ticket: "WEB-001"})
		stopped, err := f.starter.StopAgent(t.Context(), run.Id)
		require.NoError(t, err)
		assert.Equal(t, api.AgentStopped, stopped.State)
		b, err := os.ReadFile(filepath.Join(f.bin, "stops"))
		require.NoError(t, err)
		assert.Equal(t, "s1\n", string(b))
	})
	t.Run("Claude refuses", func(t *testing.T) {
		f := setup(t)
		f.listed(map[string]any{"id": "s1", "state": "working"})
		run := f.try(agents.Request{Ticket: "WEB-001"})
		f.file("claude", strings.Replace(standIn, `echo "$2" >> "$d/stops"; exit;`, `echo "no such service" >&2; exit 1;`, 1))
		_, err := f.starter.StopAgent(t.Context(), run.Id)
		assert.ErrorContains(t, err, "Claude wasn't stopped: claude says: no such service")
		assert.Equal(t, api.AgentWorking, f.last("WEB-001").State)
	})
	t.Run("none", func(t *testing.T) {
		f := setup(t)
		for _, id := range []string{"7", "x", ""} {
			_, err := f.starter.StopAgent(t.Context(), id)
			assert.ErrorContains(t, err, "no start of an agent", id)
		}
		f.file("fail", "no")
		_, err := f.starter.StopAgent(t.Context(), f.try(agents.Request{Ticket: "WEB-001"}).Id)
		assert.ErrorContains(t, err, "isn't at work")
	})
}
