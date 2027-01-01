//go:build unit

package mcp_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

type args = map[string]any

// withTickets returns a client of a server with project WEB and n tickets.
func withTickets(t *testing.T, n int) *stdioClient {
	t.Helper()
	c := connect(t)
	c.call("create_project", args{"key": "WEB", "name": "Web"}).text(t)
	for i := range n {
		res := c.call("create_ticket", args{"project": "WEB", "title": fmt.Sprintf("Ticket %d", i+1), "description": "Long text"})
		require.False(t, res.IsError)
	}
	return c
}

func parse[T any](t *testing.T, raw string) T {
	t.Helper()
	var out T
	require.NoError(t, json.Unmarshal([]byte(raw), &out), raw)
	return out
}

func ids(t *testing.T, raw string) []string {
	t.Helper()
	out := []string{}
	for _, v := range parse[[]struct{ ID string }](t, raw) {
		out = append(out, v.ID)
	}
	return out
}

func TestListTickets_InParts(t *testing.T) {
	c := withTickets(t, 5)
	for _, tool := range []string{"list_tickets", "search_tickets"} {
		for name, tc := range map[string]struct {
			args args
			want []string
			note string
		}{
			"the start":       {args{"limit": 2}, []string{"WEB-001", "WEB-002"}, "tickets 1 to 2 of 5. Call again with offset 2"},
			"the middle":      {args{"limit": 2, "offset": 2}, []string{"WEB-003", "WEB-004"}, "tickets 3 to 4 of 5. Call again with offset 4"},
			"the end":         {args{"limit": 2, "offset": 4}, []string{"WEB-005"}, ""},
			"all":             {args{"limit": 5}, []string{"WEB-001", "WEB-002", "WEB-003", "WEB-004", "WEB-005"}, ""},
			"only an offset":  {args{"offset": 3}, []string{"WEB-004", "WEB-005"}, ""},
			"past the end":    {args{"offset": 9, "limit": 1}, []string{}, "only 5 tickets"},
			"a huge limit":    {args{"offset": 4, "limit": 1 << 62}, []string{"WEB-005"}, ""},
			"nothing matches": {args{"limit": 1, "label": "none"}, []string{}, ""},
		} {
			t.Run(tool+"/"+name, func(t *testing.T) {
				tc.args["q"] = "ticket"
				res := c.call(tool, tc.args)
				assert.Equal(t, tc.want, ids(t, res.Content[0].Text))
				if tc.note == "" {
					assert.Len(t, res.Content, 1)
				} else {
					require.Len(t, res.Content, 2)
					assert.Contains(t, res.Content[1].Text, tc.note)
				}
			})
		}
	}
	for _, tc := range []struct {
		args args
		want string
	}{
		{args{"limit": 0}, "limit must be at least 1"},
		{args{"limit": -1}, "limit must be a whole number"},
		{args{"limit": 1.5}, "limit must be a whole number"},
		{args{"offset": "2"}, "offset must be a whole number"},
		{args{"summary": "yes"}, "summary must be true or false"},
	} {
		assertFails(t, c.call("list_tickets", tc.args), tc.want)
	}
}

func assertFails(t *testing.T, res toolResult, message string) {
	t.Helper()
	assert.True(t, res.IsError)
	assert.Equal(t, message, parse[struct{ Error string }](t, res.text(t)).Error)
}

func TestListTickets_Summary(t *testing.T) {
	c := withTickets(t, 1)
	full := parse[[]map[string]any](t, c.call("list_tickets", args{"summary": false}).text(t))[0]
	assert.Contains(t, full, "description")
	delete(full, "description")
	assert.Equal(t, full, parse[[]map[string]any](t, c.call("list_tickets", args{"summary": true}).text(t))[0])
}

// Other repositories parse these answers, so a ticket without an effort looks
// as it did before there was one.
func TestEffort(t *testing.T) {
	c := withTickets(t, 1)
	assert.NotContains(t, c.call("get_ticket", args{"id": "WEB-001"}).text(t), "effort")
	set := c.call("update_ticket", args{"id": "WEB-001", "effort": "high"}).text(t)
	assert.Regexp(t, `"updated_at": "[^"]+",\n  "effort": "high"\n}$`, set, "the last field")
	assert.Equal(t, set, c.call("get_ticket", args{"id": "WEB-001"}).text(t))
	assert.NotContains(t, c.call("update_ticket", args{"id": "WEB-001", "effort": "none"}).text(t), "effort")

	assert.Contains(t, c.call("create_ticket", args{"project": "WEB", "title": "x", "effort": "low"}).text(t), `"effort": "low"`)
	assert.True(t, c.call("create_ticket", args{"project": "WEB", "title": "x", "effort": "huge"}).IsError)
}

func TestSources(t *testing.T) {
	store := testsupport.NewStore(t)
	svc := servicesOn(store)
	c := startBridge(t, at(newServer(t, svc).URL))
	c.initialize()
	c.call("create_project", args{"key": "WEB", "name": "Web"})
	assert.Equal(t, "[]", c.call("list_sources", args{"project": "WEB"}).text(t))
	path, git := t.TempDir(), "git@github.com:ada/shop.git"
	_, err := service.NewSourceService(store).Create(t.Context(), "WEB", api.SourceCreate{Path: path, Name: new("Shop"), GitUrl: &git})
	require.NoError(t, err)
	assert.Equal(t, []map[string]any{{"slug": "shop", "name": "Shop", "path": path, "git_url": git, "found": true}},
		parse[[]map[string]any](t, c.call("list_sources", args{"project": "web"}).text(t)))
	assertFails(t, c.call("list_sources", args{"project": "NOPE"}), "Project not found: NOPE")

	made := c.call("create_ticket", args{"project": "WEB", "title": "x", "source": "shop", "effort": "low"}).text(t)
	assert.Regexp(t, `",\n  "effort": "low",\n  "source": "shop"\n}$`, made, "the last fields")
	assert.NotContains(t, c.call("update_ticket", args{"id": "WEB-001", "source": ""}).text(t), "source")
	assertFails(t, c.call("update_ticket", args{"id": "WEB-001", "source": "nope"}), `Invalid source: "nope" (use one of: shop)`)
}

func TestMoveTicket(t *testing.T) {
	c := withTickets(t, 3)
	moved := c.call("move_ticket", args{"id": "WEB-003", "status": "backlog", "position": 0}).text(t)
	assert.Contains(t, moved, `"position": 0`)
	assert.Equal(t, []string{"WEB-003", "WEB-001", "WEB-002"}, ids(t, c.call("list_tickets", args{}).text(t)))
	c.call("move_ticket", args{"id": "WEB-003", "status": "done"})
	assert.Equal(t, []string{"WEB-003"}, ids(t, c.call("list_tickets", args{"status": "done"}).text(t)))

	assertFails(t, c.call("move_ticket", args{"id": "WEB-001"}), "status is required")
	assertFails(t, c.call("move_ticket", args{"id": "WEB-009", "status": "done"}), "Ticket not found: WEB-009")
}

func TestColumns(t *testing.T) {
	c := withTickets(t, 1)
	assert.Equal(t, `{
  "slug": "in_qa",
  "name": "In QA",
  "position": 5,
  "on_board": true
}`, c.call("create_column", args{"project": "WEB", "name": "In QA"}).text(t))
	assert.Contains(t, c.call("create_column", args{"project": "WEB", "name": "Ideas", "on_board": false}).text(t), `"on_board": false`)
	assert.Contains(t, c.call("update_column", args{"project": "WEB", "slug": "in_qa", "name": "Testing"}).text(t), `"name": "Testing"`)
	columns := parse[[]struct{ Slug, Name string }](t, c.call("list_columns", args{"project": "web"}).text(t))
	require.Len(t, columns, 7)
	assert.Equal(t, "Testing", columns[5].Name)

	// Its tickets can use it at once.
	assert.Contains(t, c.call("update_ticket", args{"id": "WEB-001", "status": "in_qa"}).text(t), `"status": "in_qa"`)
	assert.Equal(t, []string{"WEB-001"}, ids(t, c.call("list_tickets", args{"status": "in_qa"}).text(t)))
	assertFails(t, c.call("create_column", args{"project": "WEB", "name": "in qa"}), "WEB already has a column in_qa")
	assertFails(t, c.call("list_columns", args{"project": "NOPE"}), "Project not found: NOPE")
}

func TestListEvents(t *testing.T) {
	c := withTickets(t, 25)
	first := c.call("list_events", args{})
	require.Len(t, first.Content, 2)
	events := parse[[]map[string]any](t, first.Content[0].Text)
	require.Len(t, events, 20, "the default limit")
	assert.Equal(t, "project.created", events[0]["type"])
	assert.Equal(t, "mcp", events[0]["origin"])
	last := events[19]["id"].(string)
	assert.Contains(t, first.Content[1].Text, fmt.Sprintf("after %q", last))

	rest := parse[[]map[string]any](t, c.call("list_events", args{"after": last}).text(t))
	assert.Len(t, rest, 6)
	c.call("update_ticket", args{"id": "WEB-002", "title": "a < b"})
	one := c.call("list_events", args{"project": "web", "entity_id": "web-002", "type": "ticket.updated", "limit": 5}).text(t)
	assert.True(t, strings.HasPrefix(one, "[\n  {\n    \"id\": "), one)
	assert.Contains(t, one, `"title": "a < b"`)
	assertFails(t, c.call("list_events", args{"limit": 501}), "limit must be between 1 and 500")
	assertFails(t, c.call("list_events", args{"type": "nope"}), `Invalid type: "nope"`)
}

func TestTools_TellWhatTheyDo(t *testing.T) {
	c := connect(t)
	var list struct {
		Tools []struct {
			Name, Description string
			Annotations       struct{ ReadOnlyHint, DestructiveHint, IdempotentHint, OpenWorldHint bool }
			InputSchema       struct {
				Properties map[string]struct{ Description string }
			}
		}
	}
	require.NoError(t, json.Unmarshal(c.request("tools/list", args{}).Result, &list))
	var readOnly, destructive, repeatable []string
	for _, tool := range list.Tools {
		assert.NotEmpty(t, tool.Description, tool.Name)
		assert.Equal(t, tool.Name == "run_action", tool.Annotations.OpenWorldHint, tool.Name)
		for name, p := range tool.InputSchema.Properties {
			assert.NotEmpty(t, p.Description, "%s %s", tool.Name, name)
		}
		if tool.Annotations.ReadOnlyHint {
			readOnly = append(readOnly, tool.Name)
		}
		if tool.Annotations.DestructiveHint {
			destructive = append(destructive, tool.Name)
		}
		if tool.Annotations.IdempotentHint {
			repeatable = append(repeatable, tool.Name)
		}
	}
	assert.Len(t, list.Tools, 21)
	assert.ElementsMatch(t, []string{"list_projects", "list_tickets", "get_ticket", "search_tickets", "list_labels", "list_columns", "list_sources", "list_events", "list_actions", "list_questions"}, readOnly)
	changes := []string{"delete_project", "delete_ticket", "update_ticket", "move_ticket", "update_column"}
	assert.ElementsMatch(t, append([]string{"run_action"}, changes...), destructive)
	assert.ElementsMatch(t, append(readOnly, changes...), repeatable, "an action may do something each time")
}

// An agent must not be able to widen its own access: only the user enables
// plugins, grants them permissions and runs scripts. A new tool has to be added
// here by hand, after thinking about that.
func TestTools_CantChangeWhatPluginsMayDo(t *testing.T) {
	c := connect(t)
	var list struct{ Tools []struct{ Name string } }
	require.NoError(t, json.Unmarshal(c.request("tools/list", args{}).Result, &list))
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		assert.NotRegexp(t, "plugin|script|permission|grant|enable|reload|allow", tool.Name)
	}
	assert.ElementsMatch(t, []string{
		"list_projects", "create_project", "delete_project", "list_tickets", "search_tickets", "get_ticket", "create_ticket",
		"update_ticket", "delete_ticket", "list_labels", "move_ticket", "list_columns", "list_sources", "create_column", "update_column",
		"list_events", "list_actions", "run_action", "ask_questions", "list_questions", "propose_spec",
	}, names)

	// What the tools are built on can't do it either.
	services := reflect.TypeFor[mcp.Services]()
	for i := range services.NumField() {
		assert.NotContains(t, []reflect.Type{reflect.TypeFor[*service.PluginService](), reflect.TypeFor[*service.QuestionService](), reflect.TypeFor[*scripting.Manager]()}, services.Field(i).Type)
	}
	for _, name := range []string{"enable_plugin", "reload_plugins", "run_script", "answer_questions", "approve_spec"} {
		assert.NotNil(t, c.request("tools/call", args{"name": name, "arguments": args{}}).Error, name)
	}
}

// Agents ask and propose, and read the answers. Only the user answers.
func TestQuestions(t *testing.T) {
	store := testsupport.NewStore(t)
	c := startBridge(t, at(newServer(t, servicesOn(store)).URL))
	c.initialize()
	c.call("create_project", args{"key": "WEB", "name": "Web"}).text(t)
	c.call("create_ticket", args{"project": "WEB", "title": "One"}).text(t)
	assert.Equal(t, "[]", c.call("list_questions", args{"id": "WEB-001"}).text(t))
	asked := `[
  {
    "id": "1",
    "ticket": "WEB-001",
    "question": "Which?",
    "choices": [
      "a",
      "b"
    ],
    "suggestion": "a",
    "answer": "%s"
  }
]`
	assert.Equal(t, fmt.Sprintf(asked, ""), c.call("ask_questions", args{"id": "WEB-001", "questions": []any{
		args{"question": "Which?", "choices": []string{"a", "b"}, "suggestion": "a"},
	}}).text(t))
	_, err := service.NewQuestionService(store).Answer(t.Context(), "WEB-001", []api.Answer{{Question: "1", Answer: "b"}})
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf(asked, "b"), c.call("list_questions", args{"id": "WEB-001"}).text(t))

	for _, wrong := range []any{"x", []any{"x"}, []any{nil}, []any{args{"question": 1}}} {
		assert.Contains(t, c.call("ask_questions", args{"id": "WEB-001", "questions": wrong}).Content[0].Text, "questions must be an array of objects")
	}
	assert.Contains(t, c.call("ask_questions", args{"id": "WEB-001", "questions": []any{}}).Content[0].Text, "questions can't be empty")
	assert.Contains(t, c.call("list_questions", args{"id": "WEB-009"}).Content[0].Text, "not found")

	assert.JSONEq(t, `{"id": "1", "ticket": "WEB-001", "text": "Do it"}`, c.call("propose_spec", args{"id": "WEB-001", "text": "Do it"}).text(t))
	assert.NotContains(t, c.call("get_ticket", args{"id": "WEB-001"}).text(t), "Do it")
}

func TestActions(t *testing.T) {
	store := testsupport.NewStore(t)
	plugins := testsupport.NewPlugins(t, store, 20*time.Second)
	svc := servicesOn(store)
	svc.Actions = plugins.Actions
	c := startBridge(t, at(newServer(t, svc).URL))
	c.initialize()
	c.call("create_project", args{"key": "WEB", "name": "Web"}).text(t)
	c.call("create_ticket", args{"project": "WEB", "title": "One"}).text(t)
	assert.Equal(t, "[]", c.call("list_actions", args{}).text(t))

	plugins.Run(t, "titles", `
		ticketer.plugin{ permissions = { "tickets:read", "tickets:write" } }
		ticketer.action.register("title.set", function(ticket, config)
			if not config.title then return nil, "config.title is missing" end
			assert(ticketer.ticket.update(ticket.id, config))
			return { was = ticket.title }
		end)`)
	plugins.Write(t, "waiting", `ticketer.plugin{ permissions = { "tickets:read" } }`)
	assert.Equal(t, `[
  {
    "name": "title.set",
    "plugin": "titles"
  }
]`, c.call("list_actions", args{}).text(t), "only what the user enabled")
	assert.Equal(t, `{
  "action": "title.set",
  "plugin": "titles",
  "ticket": "WEB-001",
  "result": {
    "was": "One"
  }
}`, c.call("run_action", args{"action": "title.set", "id": "web-001", "config": args{"title": "Two"}}).text(t))
	event := c.call("list_events", args{"type": "ticket.updated"}).text(t)
	assert.Contains(t, event, `"origin": "plugin:titles"`)
	assert.Contains(t, event, `"depth": 1`)

	assertFails(t, c.call("run_action", args{"action": "title.set", "id": "WEB-001"}), "The action title.set failed: config.title is missing")
	assertFails(t, c.call("run_action", args{"action": "title.set", "id": "WEB-009"}), "Ticket not found: WEB-009")
	assertFails(t, c.call("run_action", args{"action": "waiting.go", "id": "WEB-001"}), "Action not found: waiting.go")
	assertFails(t, c.call("run_action", args{"action": "title.set", "id": "WEB-001", "config": "x"}), "config must be an object")
	assertFails(t, c.call("run_action", args{"id": "WEB-001"}), "action is required")
}

func TestTools_KeepInternalErrorsPrivate(t *testing.T) {
	store := testsupport.NewStore(t)
	svc := mcp.Services{Projects: service.NewProjectService(store)} // no Tickets: using them panics
	require.NoError(t, store.Close())
	c := startBridge(t, at(newServer(t, svc).URL))
	c.initialize()
	assertFails(t, c.call("list_projects", args{}), "internal server error")
	assertFails(t, c.call("get_ticket", args{"id": "WEB-001"}), "internal server error")
	assertFails(t, c.call("list_projects", args{}), "internal server error")
}

func TestHandler_OffersNoStream(t *testing.T) {
	srv := newServer(t, newServices(t))
	req, err := http.NewRequest("GET", srv.URL, nil)
	require.NoError(t, err)
	req.Header.Set("Accept", "text/event-stream")
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	assert.Equal(t, http.StatusMethodNotAllowed, res.StatusCode)

	// The 2026-07-28 version's stream ends at once, as there is nothing to
	// tell on it.
	body := `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{"notifications":{"toolsListChanged":true},` +
		`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	req, err = http.NewRequest("POST", srv.URL, strings.NewReader(body))
	require.NoError(t, err)
	for k, v := range map[string]string{
		"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
		"Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "subscriptions/listen",
	} {
		req.Header.Set(k, v)
	}
	res, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	events, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	assert.Contains(t, string(events), `"result"`)
}
