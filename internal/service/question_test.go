//go:build unit

package service_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func TestQuestionService(t *testing.T) {
	store := testsupport.NewStore(t)
	f, questions, history := fixtureOn(t, store), service.NewQuestionService(store), service.NewEventService(store)
	ctx := t.Context()
	agent := events.WithOrigin(ctx, events.OriginMCP, 0)
	add := func(project, title string) string {
		ticket, err := f.tickets.Create(ctx, api.TicketCreate{Project: project, Title: title})
		require.NoError(t, err)
		return ticket.Id
	}
	one, two := add("WEB", "One"), add("WEB", "Two")
	f.project("APP")
	other := add("APP", "Other")
	types := func() (out []string) {
		list, err := history.List(ctx, service.EventFilter{})
		require.NoError(t, err)
		for _, e := range list {
			if strings.HasPrefix(string(e.Type), "questions.") || strings.HasPrefix(string(e.Type), "spec.") {
				out = append(out, e.EntityId+" "+string(e.Type)+" "+e.Origin)
			}
		}
		return out
	}
	waiting, err := questions.List(ctx, "", "", true)
	require.NoError(t, err)
	assert.Equal(t, &api.Waiting{Questions: []api.Question{}, Specs: []api.Spec{}}, waiting)

	asked, err := questions.Ask(agent, strings.ToLower(one), []service.Question{
		{Question: " Which orders? ", Choices: []string{" all ", "new", "all"}, Suggestion: "all"}, {Question: "Secret plan?"},
	})
	require.NoError(t, err)
	require.Len(t, asked, 2)
	assert.NotEmpty(t, asked[0].AskedAt)
	asked[0].AskedAt = ""
	assert.Equal(t, api.Question{Id: "1", Ticket: one, TicketTitle: "One", Question: "Which orders?", Choices: []string{"all", "new"}, Suggestion: "all", AskedBy: "mcp"}, asked[0])
	_, err = questions.Ask(agent, other, []service.Question{{Question: "x"}})
	require.NoError(t, err)

	// What can't be asked.
	long := strings.Repeat("é", 2001)
	for want, in := range map[string][]service.Question{
		"questions can't be empty":                 {},
		"question 2: question is required":         {{Question: "x"}, {Question: " "}},
		"question 1: question can have up to":      {{Question: long}},
		"question 1: suggestion can have up to":    {{Question: "x", Suggestion: long}},
		"question 1: a choice can't be empty":      {{Question: "x", Choices: []string{""}}},
		"question 1: a choice can have up to":      {{Question: "x", Choices: []string{long}}},
		"question 1: there can be up to 6 choices": {{Question: "x", Choices: strings.Split("abcdefg", "")}},
	} {
		_, err := questions.Ask(agent, one, in)
		assertCode(t, err, service.CodeValidationFailed, "questions")
		assert.ErrorContains(t, err, want)
	}
	four := []service.Question{{Question: "a"}, {Question: "b"}, {Question: "c"}, {Question: "d"}}
	_, err = questions.Ask(agent, one, four)
	assertCode(t, err, service.CodeConflict)
	_, err = questions.Ask(agent, "WEB-999", four)
	assertCode(t, err, service.CodeNotFound)

	// Answers, in any order; the event comes with the last.
	_, err = questions.Answer(ctx, two, []api.Answer{{Question: "1", Answer: "x"}})
	assertCode(t, err, service.CodeConflict)
	_, err = questions.Answer(ctx, one, []api.Answer{{Question: "2", Answer: "x"}, {Question: "1", Answer: " "}})
	assertCode(t, err, service.CodeValidationFailed, "answers")
	_, err = questions.Answer(ctx, one, nil)
	assertCode(t, err, service.CodeValidationFailed, "answers")
	_, err = questions.Answer(ctx, one, []api.Answer{{Question: "2", Answer: "x"}, {Question: "nope", Answer: "x"}})
	assertCode(t, err, service.CodeConflict)
	waiting, err = questions.List(ctx, "WEB", "", false)
	require.NoError(t, err)
	assert.Len(t, waiting.Questions, 2, "all or none was saved")
	waiting, err = questions.Answer(ctx, one, []api.Answer{{Question: "2", Answer: " Private answer "}})
	require.NoError(t, err)
	require.Len(t, waiting.Questions, 2)
	assert.Equal(t, "Private answer", waiting.Questions[1].Answer)
	assert.NotNil(t, waiting.Questions[1].AnsweredAt)
	_, err = questions.Answer(ctx, one, []api.Answer{{Question: "2", Answer: "changed"}})
	assertCode(t, err, service.CodeConflict)
	assert.Equal(t, []string{one + " questions.asked mcp", other + " questions.asked mcp"}, types())
	_, err = questions.Answer(ctx, one, []api.Answer{{Question: "1", Answer: "all"}})
	require.NoError(t, err)
	assert.Equal(t, one+" questions.answered api", types()[2])
	waiting, err = questions.List(ctx, "WEB", "", false)
	require.NoError(t, err)
	assert.Empty(t, waiting.Questions)
	waiting, err = questions.List(ctx, "", one, true)
	require.NoError(t, err)
	assert.Len(t, waiting.Questions, 2, "answers stay")

	// Nothing of it is in the events, which go to webhooks.
	list, err := history.List(ctx, service.EventFilter{})
	require.NoError(t, err)
	b, err := json.Marshal(list)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "Secret plan")
	assert.NotContains(t, string(b), "Private answer")

	require.NoError(t, f.tickets.Delete(ctx, one))
	require.NoError(t, f.projects.Delete(ctx, "APP"))
	waiting, err = questions.List(ctx, "", "", true)
	require.NoError(t, err)
	assert.Empty(t, waiting.Questions, "they go with their ticket")
}

func TestQuestionService_Spec(t *testing.T) {
	store := testsupport.NewStore(t)
	f, questions, history := fixtureOn(t, store), service.NewQuestionService(store), service.NewEventService(store)
	ctx := t.Context()
	agent := events.WithOrigin(ctx, events.OriginMCP, 0)
	ticket, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "One", Description: p("My idea\n\n")})
	require.NoError(t, err)
	id := ticket.Id

	_, err = questions.Approve(ctx, id, api.SpecApprove{Spec: "1"})
	assertCode(t, err, service.CodeConflict)
	_, err = questions.Propose(agent, id, " ")
	assertCode(t, err, service.CodeValidationFailed, "text")
	first, err := questions.Propose(agent, id, "First\n")
	require.NoError(t, err)
	assert.Equal(t, "First", first.Text)
	second, err := questions.Propose(agent, id, "Second")
	require.NoError(t, err)
	_, err = questions.Approve(ctx, id, api.SpecApprove{Spec: first.Id})
	assertCode(t, err, service.CodeConflict)
	assert.ErrorContains(t, err, "another spec was proposed")
	unchanged, err := f.tickets.Get(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, ticket, unchanged, "until the user approves")

	// Rejecting tells the agent why, as an answer.
	_, err = questions.Reject(ctx, id, api.SpecReject{Spec: second.Id, Feedback: ""})
	assertCode(t, err, service.CodeValidationFailed, "feedback")
	waiting, err := questions.Reject(ctx, id, api.SpecReject{Spec: second.Id, Feedback: "Too long"})
	require.NoError(t, err)
	assert.Empty(t, waiting.Specs)
	require.Len(t, waiting.Questions, 1)
	assert.Equal(t, "Too long", waiting.Questions[0].Answer)
	list, err := history.List(ctx, service.EventFilter{Type: api.QuestionsAnswered})
	require.NoError(t, err)
	assert.Len(t, list, 1)
	assert.False(t, unchanged.Refined, "a rejected spec doesn't count")

	third, err := questions.Propose(agent, id, "Third")
	require.NoError(t, err)
	waiting, err = questions.List(ctx, "web", "", false)
	require.NoError(t, err)
	require.Len(t, waiting.Specs, 1)
	assert.Equal(t, "One", waiting.Specs[0].TicketTitle)
	approved, err := questions.Approve(ctx, id, api.SpecApprove{Spec: third.Id})
	require.NoError(t, err)
	assert.Equal(t, "My idea\n\n## Spec\n\nThird", approved.Description)
	assert.Equal(t, "todo", approved.Status)
	assert.True(t, approved.Refined)
	all, err := f.tickets.List(ctx, service.TicketFilter{})
	require.NoError(t, err)
	assert.True(t, all[0].Refined)
	list, err = history.List(ctx, service.EventFilter{})
	require.NoError(t, err)
	var types []api.EventType
	for _, e := range list[len(list)-3:] {
		types = append(types, e.Type)
	}
	assert.Equal(t, []api.EventType{api.TicketUpdated, api.TicketMoved, api.SpecApproved}, types)

	// One that is further along stays where it is, and the user can change the text.
	_, err = f.tickets.Move(ctx, id, api.TicketMove{Status: "in_progress"})
	require.NoError(t, err)
	fourth, err := questions.Propose(agent, id, "Fourth")
	require.NoError(t, err)
	approved, err = questions.Approve(ctx, id, api.SpecApprove{Spec: fourth.Id, Text: p("Mine")})
	require.NoError(t, err)
	assert.Equal(t, "in_progress", approved.Status)
	assert.True(t, strings.HasSuffix(approved.Description, "Third\n\n## Spec\n\nMine"), approved.Description)

	// Without a description there is nothing to keep apart, and without a column todo nowhere to go.
	empty, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "Two"})
	require.NoError(t, err)
	require.NoError(t, service.NewColumnService(store).Delete(ctx, "WEB", "todo", ""))
	fifth, err := questions.Propose(agent, empty.Id, "Fifth")
	require.NoError(t, err)
	approved, err = questions.Approve(ctx, empty.Id, api.SpecApprove{Spec: fifth.Id})
	require.NoError(t, err)
	assert.Equal(t, []string{"Fifth", "backlog"}, []string{approved.Description, approved.Status})
}
