//go:build unit

package cli

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func TestQuestions(t *testing.T) {
	s := testsupport.NewStore(t)
	svc := handler.Services{
		Projects: service.NewProjectService(s), Tickets: service.NewTicketService(s), Agents: service.NewAgentService(s), Questions: service.NewQuestionService(s),
	}
	srv := httptest.NewServer(handler.NewHandler(svc, s).Routes())
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)
	ctx := t.Context()
	_, err := svc.Projects.Create(ctx, api.ProjectCreate{Key: "WEB", Name: "Web"})
	require.NoError(t, err)
	_, err = svc.Tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "One"})
	require.NoError(t, err)

	assert.Equal(t, "No open questions\n", onTerminal("", "questions").errOut)
	assert.Equal(t, "Nothing about WEB-001 waits for you\n", onTerminal("", "ticket", "answer", "WEB-001").out)
	assert.Equal(t, exitNotFound, onTerminal("", "ticket", "answer", "WEB-009").code)
	assert.NotContains(t, onTerminal("", "ticket", "show", "WEB-001").out, "Waiting")

	_, err = svc.Questions.Ask(ctx, "WEB-001", []service.Question{
		{Question: "Which\x1b[2J orders?", Choices: []string{"all", "new"}, Suggestion: "all"},
		{Question: "Name?"}, {Question: "When?", Suggestion: "now"}, {Question: "Where?", Suggestion: "here"},
	})
	require.NoError(t, err)
	_, err = svc.Questions.Propose(ctx, "WEB-001", "Do it")
	require.NoError(t, err)
	r := onTerminal("", "questions", "--project", "WEB")
	assert.Contains(t, r.out, "Name?")
	assert.Contains(t, r.out, "A spec to approve")
	assert.NotContains(t, r.out, "\x1b")
	assert.Contains(t, onTerminal("", "ticket", "show", "WEB-001").out, "ticketer ticket answer WEB-001 (4 questions, a spec to approve)")
	answers := func() (out []string) {
		w, err := svc.Questions.List(ctx, "", "WEB-001", true)
		require.NoError(t, err)
		for _, q := range w.Questions {
			out = append(out, q.Answer)
		}
		return out
	}

	// A number, later, the suggested one, and then Ctrl+D, which must not take a suggestion.
	r = onTerminal("2\n\n\n", "ticket", "answer", "WEB-001")
	assert.Zero(t, r.code, r.errOut)
	assert.NotContains(t, r.errOut, "\x1b")
	assert.Contains(t, r.errOut, "WEB-001 One, question 1 of 4")
	assert.Equal(t, []string{"new", "", "now", ""}, answers())
	assert.Equal(t, "Still waiting: ticketer ticket answer WEB-001 (2 questions, a spec to approve)\n", r.out)

	// Own words, later although there is a suggestion, and what is wrong with the spec.
	r = onTerminal("Ada \n-\nn\nToo short\n", "ticket", "answer", "WEB-001")
	assert.Equal(t, "Still waiting: ticketer ticket answer WEB-001 (1 question)\n", r.out, r.errOut)
	assert.Equal(t, []string{"new", "Ada", "now", "", "Too short"}, answers())

	_, err = svc.Questions.Propose(ctx, "WEB-001", "Do it well")
	require.NoError(t, err)
	r = onTerminal("there\n\n\n", "ticket", "answer", "WEB-001") // decides about the spec later
	assert.Equal(t, "Still waiting: ticketer ticket answer WEB-001 (a spec to approve)\n", r.out, r.errOut)
	r = onTerminal("y\n", "ticket", "answer", "WEB-001")
	assert.Contains(t, r.errOut, "Do it well")
	assert.Contains(t, r.errOut, "WEB-001 is in todo")
	assert.Equal(t, "Nothing about WEB-001 waits for you any more\n", r.out)

	// Scripts and agents have no terminal.
	var out, errOut bytes.Buffer
	a := &app{version: "test", in: bytes.NewBufferString("y\n"), out: &out, errOut: &errOut}
	assert.Equal(t, exitUsage, a.run([]string{"ticket", "answer", "WEB-001"}))
	assert.Contains(t, errOut.String(), "no terminal")
}
