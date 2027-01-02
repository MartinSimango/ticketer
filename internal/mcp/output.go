package mcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// The types below are the API's, with the fields in the order that the first,
// TypeScript MCP server wrote them. Scripts parse this output, and agents have
// seen it many times.

type project struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

func toProject(p api.Project) project {
	return project{ID: p.Id, Key: p.Key, Name: p.Name, CreatedAt: p.CreatedAt}
}

type ticket struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	// Description is nil in a summary, and then left out.
	Description *string  `json:"description,omitzero"`
	Type        string   `json:"type"`
	Status      string   `json:"status"`
	Priority    string   `json:"priority"`
	Assignee    string   `json:"assignee"`
	Labels      []string `json:"labels"`
	Position    int      `json:"position"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
	// What the first server didn't have comes last, and only if it is set.
	Effort  string `json:"effort,omitempty"`
	Source  string `json:"source,omitempty"`
	Refined bool   `json:"refined,omitzero"`
}

func toTicket(t api.Ticket) ticket {
	effort := string(t.Effort)
	if t.Effort == api.EffortNone {
		effort = ""
	}
	return ticket{
		ID: t.Id, ProjectID: t.ProjectId, Title: t.Title, Description: &t.Description,
		Type: string(t.Type), Status: t.Status, Priority: string(t.Priority), Assignee: t.Assignee,
		Labels: t.Labels, Position: t.Position, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, Effort: effort, Source: t.Source, Refined: t.Refined,
	}
}

type label struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

func toLabel(l api.LabelCount) label { return label{Label: l.Label, Count: l.Count} }

type column struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Position int    `json:"position"`
	OnBoard  bool   `json:"on_board"`
}

func toColumn(c api.Column) column {
	return column{Slug: c.Slug, Name: c.Name, Position: c.Position, OnBoard: c.OnBoard}
}

type event struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Timestamp string         `json:"timestamp"`
	Project   *string        `json:"project,omitzero"`
	EntityID  string         `json:"entity_id"`
	Version   int            `json:"version"`
	Origin    string         `json:"origin"`
	Depth     int            `json:"depth"`
	Data      api.Event_Data `json:"data"`
}

func toEvent(e api.Event) event {
	return event{
		ID: e.Id, Type: string(e.Type), Timestamp: e.Timestamp, Project: e.Project, EntityID: e.EntityId,
		Version: e.Version, Origin: e.Origin, Depth: e.Depth, Data: e.Data,
	}
}

type action struct {
	Name   string `json:"name"`
	Plugin string `json:"plugin"`
}

func toAction(a api.Action) action { return action{Name: a.Name, Plugin: a.Plugin} }

type actionResult struct {
	Action string `json:"action"`
	Plugin string `json:"plugin"`
	Ticket string `json:"ticket"`
	Result any    `json:"result"`
}

func toActionResult(r api.ActionResult) actionResult {
	return actionResult{Action: r.Action, Plugin: r.Plugin, Ticket: r.Ticket, Result: r.Result}
}

type question struct {
	ID         string   `json:"id"`
	Ticket     string   `json:"ticket"`
	Question   string   `json:"question"`
	Choices    []string `json:"choices"`
	Suggestion string   `json:"suggestion"`
	Answer     string   `json:"answer"`
}

func toQuestion(q api.Question) question {
	return question{ID: q.Id, Ticket: q.Ticket, Question: q.Question, Choices: q.Choices, Suggestion: q.Suggestion, Answer: q.Answer}
}

type spec struct {
	ID     string `json:"id"`
	Ticket string `json:"ticket"`
	Text   string `json:"text"`
}

func toSpec(s api.Spec) spec { return spec{ID: s.Id, Ticket: s.Ticket, Text: s.Text} }

type deletion struct {
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
}

func convert[From, To any](in []From, f func(From) To) []To {
	out := make([]To, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// result is a tool result with data as JSON text, formatted as JavaScript's
// JSON.stringify(data, null, 2) does. Unlike encoding/json, v2 doesn't escape
// <, > and &.
func result(data any) *sdk.CallToolResult {
	text, err := json.Marshal(data, jsontext.WithIndent("  "))
	if err != nil {
		panic(err) // our own types always encode
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: string(text)}}}
}
