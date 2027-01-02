//go:build unit

package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// refineAPI is a daemon with the ticket WEB-001. started is the run that the
// action refine.start makes, as JSON; without it there is no such action.
func refineAPI(t *testing.T, started string) *string {
	t.Helper()
	runs, waiting := "[]", `{"questions":[],"specs":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/agent-runs":
			_, _ = io.WriteString(w, runs)
		case r.URL.Path == "/api/v1/questions":
			_, _ = io.WriteString(w, waiting)
		case strings.HasPrefix(r.URL.Path, "/api/v1/tickets/"):
			_, _ = io.WriteString(w, `{"id":"WEB-001","refined":`+strconv.FormatBool(strings.Contains(started, "again"))+`}`)
		case started == "":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"not_found","message":"Action not found: refine.start"}`)
		default:
			assert.Equal(t, "/api/v1/actions/refine.start/run", r.URL.Path)
			runs = "[" + started + "]"
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(started, "again") {
				assert.JSONEq(t, `{"ticket":"WEB-001","config":{"again":true}}`, string(b))
			} else {
				assert.JSONEq(t, `{"ticket":"WEB-001"}`, string(b))
			}
			_, _ = io.WriteString(w, `{"action":"refine.start","plugin":"refine","ticket":"WEB-001","result":{}}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)
	return &waiting
}

func TestRefine(t *testing.T) {
	old := startWait
	startWait = 0
	t.Cleanup(func() { startWait = old })
	refine := func(args ...string) result {
		return onTerminal("", append([]string{"ticket", "refine", "WEB-001"}, args...)...)
	}

	refineAPI(t, "")
	r := refine()
	assert.Equal(t, exitError, r.code)
	assert.Contains(t, r.errOut, "ticketer plugin enable refine")

	refineAPI(t, `{"id":"1","ticket":"WEB-001","agent":"claude","purpose":"refine","status":"failed","error":"claude says: no"}`)
	r = refine()
	assert.Equal(t, exitError, r.code)
	assert.Contains(t, r.errOut, "Claude wasn't started: claude says: no")
	assert.Contains(t, refine("--discuss").errOut, "no agent refines WEB-001")

	refineAPI(t, `{"id":"1","ticket":"WEB-001","agent":"claude","purpose":"refine","status":"starting"}`)
	assert.Contains(t, refine().out, "The agent is being started")

	waiting := refineAPI(t, `{"id":"1","ticket":"WEB-001","agent":"claude","purpose":"refine","status":"started","session":"ab12","command":"claude attach ab12"}`)
	assert.Contains(t, refine().out, "Claude is refining WEB-001")
	*waiting = `{"questions":[{"id":"1","ticket":"WEB-001","ticket_title":"One","question":"Which?","choices":[],"suggestion":"","answer":""}],"specs":[]}`
	assert.Contains(t, refine().errOut, "Which?", "it asks what the agent asked")

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\necho \"opened $*\"\n"), 0o755))
	t.Setenv("PATH", fmt.Sprintf("%s%c%s", dir, os.PathListSeparator, os.Getenv("PATH")))
	assert.Equal(t, "opened attach ab12\n", refine("--discuss").out)

	// Another agent is named, and opened with its command.
	*waiting = `{"questions":[],"specs":[]}`
	waiting = refineAPI(t, `{"id":"1","ticket":"WEB-001","agent":"codex","purpose":"refine","status":"started","session":"th1","command":"echo opened codex th1"}`)
	out := refine().out
	assert.Contains(t, out, "Codex is refining WEB-001")
	assert.NotContains(t, out, "Claude")
	assert.Equal(t, "opened codex th1\n", refine("--discuss").out)
}

// A ticket that was refined already is only refined again if the user says so.
func TestRefine_Again(t *testing.T) {
	old := startWait
	startWait = 0
	t.Cleanup(func() { startWait = old })
	const run = `{"id":"1","ticket":"WEB-001","agent":"codex","purpose":"refine","status":"started","session":"again"}`
	refineAPI(t, run)
	r := onTerminal("n\n", "ticket", "refine", "WEB-001")
	assert.Equal(t, exitError, r.code)
	assert.Contains(t, r.errOut, "WEB-001 was refined already, and you approved its spec. Refine it again? [y/N]")
	assert.Contains(t, r.errOut, "nothing was started")
	assert.Contains(t, onTerminal("y\n", "ticket", "refine", "WEB-001").out, "Codex is refining WEB-001")

	refineAPI(t, run)
	r = onTerminal("", "ticket", "refine", "WEB-001", "--again")
	assert.Contains(t, r.out, "Codex is refining WEB-001")
	assert.NotContains(t, r.errOut, "already")
}
