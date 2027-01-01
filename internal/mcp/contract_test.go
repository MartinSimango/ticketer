//go:build integration

package mcp_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The contract test makes the calls in contractCalls and compares the answers
// with those of the first MCP server, which was written in TypeScript. They
// were recorded before it was removed (commit 20d0429 still has it), so the
// recording and the calls belong together and can't change any more. Only what
// is expected to differ can: now and why. Test anything new in tools_test.go.
const goldenFile = "testdata/contract.json"

// golden is what the TypeScript server answered.
type golden struct {
	Tools   []goldenTool   `json:"tools"`
	Answers []goldenAnswer `json:"answers"`
}

type goldenTool struct {
	Name        string         `json:"name"`
	InputSchema map[string]any `json:"inputSchema"`
}

type goldenAnswer struct {
	Tool      string `json:"tool"`
	Arguments any    `json:"arguments"`
	Text      string `json:"text"`
	IsError   bool   `json:"isError"`
}

type contractCall struct {
	tool string
	args string // JSON
	// The answer is the same as the old one, unless now turns the old one
	// into something else. why gives the reason.
	now func(old string) string
	why string
}

// is expects a wholly different answer.
func is(text string) func(string) string { return func(string) string { return text } }

func isError(message string) func(string) string {
	b, _ := json.Marshal(message)
	return is("{\n  \"error\": " + string(b) + "\n}")
}

// with expects the old answer with some texts replaced.
func with(oldnew ...string) func(string) string { return strings.NewReplacer(oldnew...).Replace }

const (
	wording    = "invalid arguments are refused as before, but reported as {\"error\": ...} like all other errors"
	lenient    = "null counts as left out"
	idsLenient = "ids and keys are found in any case and with spaces around them"
	noReuse    = "ids are never used again"
	toTheEnd   = "a new status puts the ticket at the end of the new column"
	anyStatus  = "status is checked against the project's columns"
)

var contractCalls = []contractCall{
	// The projects' keys, and so the tickets' ids, are in the order they are
	// made in: that decides between tickets of the same millisecond.
	{tool: "list_projects", args: `{}`},
	{tool: "list_tickets", args: `{}`},
	{tool: "list_labels", args: `{}`},
	{tool: "create_project", args: `{"key":"app","name":"  Mobile App "}`},
	{tool: "create_project", args: `{"key":" WEB","name":"Web <Shop> & \"Café\""}`},
	{tool: "create_project", args: `{"key":"WEB","name":"Again"}`},
	{tool: "create_project", args: `{"key":"1X","name":"Bad key"}`},
	{tool: "create_project", args: `{"key":"X","name":"Short key"}`},
	{tool: "create_project", args: `{"key":"OK","name":"  "}`},
	{tool: "list_projects", args: `{}`},
	{tool: "list_tickets", args: `{"project":"WEB"}`},

	{tool: "create_ticket", args: `{"project":"APP","title":"  Plan the launch  "}`},
	{tool: "create_ticket", args: `{"project":"web","title":"Fix <login> & \"signup\"","description":"Steps:\n\n1. Open C:\\shop\t\n2. if (a < b && c > d) { fail() }\n\u2028\u007f\u0001 ünï 🎟️","type":"bug","status":"todo","priority":"urgent","assignee":"Ada","labels":["frontend"," Auth ","auth","","FRONTEND"]}`},
	{tool: "create_ticket", args: `{"project":"PROJ-2","title":"Checkout","type":"epic","priority":"low","labels":["frontend","phase-1"]}`},
	{tool: "create_ticket", args: `{"project":"WEB","title":"Search page","type":"story","status":"todo","priority":"high","labels":["phase-1"]}`},
	{tool: "create_ticket", args: `{"project":"WEB","title":"Ship it","type":"task","status":"done","priority":"medium","description":"","labels":[]}`},
	{tool: "create_ticket", args: `{"project":"WEB","title":"Review it","status":"under_review","colour":"unknown arguments are ignored"}`},
	{tool: "create_ticket", args: `{"project":"NOPE","title":"x"}`},
	{tool: "create_ticket", args: `{"project":"","title":"x"}`},
	{tool: "create_ticket", args: `{"project":"WEB","title":"   "}`},
	{tool: "get_ticket", args: `{"id":"WEB-001"}`},
	{tool: "get_ticket", args: `{"id":"WEB-999"}`},
	{tool: "list_tickets", args: `{}`},
	{tool: "list_tickets", args: `{"project":"WEB"}`},
	{tool: "list_tickets", args: `{"project":"web","status":"todo"}`},
	{tool: "list_tickets", args: `{"project":"PROJ-2","label":"FrontEnd"}`},
	{tool: "list_tickets", args: `{"status":"in_progress"}`},
	{tool: "list_tickets", args: `{"label":"front"}`},
	{tool: "list_tickets", args: `{"project":"NOPE"}`},
	{tool: "search_tickets", args: `{"q":"LOGIN"}`},
	{tool: "search_tickets", args: `{"q":"c > d"}`},
	{tool: "search_tickets", args: `{"q":"web-00"}`},
	{tool: "search_tickets", args: `{"q":"phase","project":"WEB","status":"todo","label":"phase-1"}`},
	{tool: "search_tickets", args: `{"q":"nowhere"}`},
	{tool: "search_tickets", args: `{"q":""}`},
	{tool: "search_tickets", args: `{"q":"x","project":"NOPE"}`},
	{tool: "list_labels", args: `{}`},
	{tool: "list_labels", args: `{"project":"WEB"}`},
	{tool: "list_labels", args: `{"project":"APP"}`},
	{tool: "list_labels", args: `{"project":"NOPE"}`},

	{tool: "update_ticket", args: `{"id":"WEB-001","title":" Fix login ","description":"","type":"story","priority":"low","assignee":"Grace","labels":["b","a","B"]}`},
	{tool: "update_ticket", args: `{"id":"WEB-001","assignee":"","labels":[]}`},
	{tool: "update_ticket", args: `{"id":"WEB-001"}`},
	{tool: "update_ticket", args: `{"id":"WEB-003","status":"todo"}`},
	{tool: "update_ticket", args: `{"id":"WEB-002","status":"in_progress"}`},
	{tool: "update_ticket", args: `{"id":"WEB-999","title":"x"}`},
	{tool: "list_tickets", args: `{"project":"WEB"}`},

	{tool: "delete_ticket", args: `{"id":"WEB-003"}`},
	{tool: "delete_ticket", args: `{"id":"WEB-003"}`},
	{tool: "get_ticket", args: `{"id":"WEB-003"}`},
	{tool: "create_ticket", args: `{"project":"WEB","title":"After a deletion","status":"todo"}`},
	{tool: "delete_project", args: `{"id":"PROJ-99"}`},
	{tool: "delete_project", args: `{"id":"PROJ-1"}`},
	{tool: "delete_project", args: `{"id":"PROJ-1"}`},
	{tool: "get_ticket", args: `{"id":"APP-001"}`},
	{tool: "list_projects", args: `{}`},
	{tool: "list_tickets", args: `{}`},
	{tool: "create_project", args: `{"key":"NEW","name":"New"}`},

	// Everything that differs, on purpose. These calls are last because the
	// data differs after them.
	{tool: "create_ticket", args: `{"project":"WEB"}`, now: isError("title is required"), why: wording},
	{tool: "create_ticket", args: `{"project":"WEB","title":7}`, now: isError("title must be a string"), why: wording},
	{tool: "create_ticket", args: `{"project":"WEB","title":"x","labels":"a,b"}`, now: isError("labels must be an array of strings"), why: wording},
	{tool: "create_ticket", args: `{"project":"WEB","title":"x","type":"chore"}`,
		now: isError(`Invalid type: "chore" (use one of: story, task, bug, epic)`), why: wording},
	{tool: "update_ticket", args: `{"id":"WEB-001","priority":"asap"}`,
		now: isError(`Invalid priority: "asap" (use one of: low, medium, high, urgent)`), why: wording},
	{tool: "get_ticket", args: `{}`, now: isError("id is required"), why: wording},
	{tool: "create_ticket", args: `{"project":"WEB","title":"x","status":"doing"}`,
		now: isError(`Invalid status: "doing" (use one of: backlog, todo, in_progress, under_review, done)`), why: anyStatus},
	{tool: "list_tickets", args: `{"project":"WEB","status":"doing"}`,
		now: isError(`Invalid status: "doing" (use one of: backlog, todo, in_progress, under_review, done)`), why: anyStatus},
	{tool: "search_tickets", args: `{"q":"x","status":"doing"}`,
		now: isError(`Invalid status: "doing" (no project has this column)`), why: anyStatus},
	{tool: "list_labels", args: `{"project":null}`, now: is("[\n" + labelCounts("frontend", "phase-1") + "\n]"), why: lenient},
	{tool: "update_ticket", args: `{"id":"WEB-001","title":" "}`, now: isError("title is required"), why: "an empty title is rejected"},
	{tool: "search_tickets", args: `{"q":"p_"}`, now: is("[]"), why: "% and _ are searched for literally, not as wildcards"},
	{tool: "delete_ticket", args: `{"id":" web-004 "}`, now: with("false", "true"), why: idsLenient},
	{tool: "create_ticket", args: `{"project":"NEW","title":"One","status":"todo","labels":["beta","one,two"],"assignee":" Ada "}`,
		now: with("\"one,two\"", "\"one\",\n    \"two\"", `" Ada "`, `"Ada"`),
		why: "a label with a comma becomes two at once, not only when read again, and the assignee is trimmed"},
	{tool: "create_ticket", args: `{"project":"NEW","title":"Two","status":"done","labels":["Beta"]}`},
	{tool: "list_labels", args: `{"project":"NEW"}`, now: is("[\n" + labelCounts("Beta", "beta", "one", "two") + "\n]"),
		why: "labels used equally often are in ASCII order, not the locale's"},
	{tool: "update_ticket", args: `{"id":"NEW-001","status":"done"}`,
		now: with(`"position": 0`, `"position": 1`, `" Ada "`, `"Ada"`), why: toTheEnd},
	{tool: "delete_ticket", args: `{"id":"NEW-002"}`},
	{tool: "create_ticket", args: `{"project":"NEW","title":"Three"}`, now: with("NEW-002", "NEW-003"), why: noReuse},
	{tool: "delete_project", args: `{"id":"NEW"}`, now: with("false", "true"), why: "delete_project also takes a key"},
	{tool: "delete_project", args: `{"id":"PROJ-3"}`, now: with("true", "false"), why: "the call before has deleted it"},
	{tool: "create_project", args: `{"key":"NEW","name":"New again"}`, now: with("PROJ-3", "PROJ-4"), why: noReuse},
}

func labelCounts(labels ...string) string {
	out := make([]string, len(labels))
	for i, l := range labels {
		out[i] = "  {\n    \"label\": \"" + l + "\",\n    \"count\": 1\n  }"
	}
	return strings.Join(out, ",\n")
}

var timestamp = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`)

func ask(t *testing.T, c *stdioClient, call contractCall) goldenAnswer {
	t.Helper()
	res := c.call(call.tool, json.RawMessage(call.args))
	return goldenAnswer{
		Tool: call.tool, Arguments: decoded(t, call.args), IsError: res.IsError,
		Text: timestamp.ReplaceAllString(res.text(t), "<time>"),
	}
}

func decoded(t *testing.T, raw string) (v any) {
	t.Helper()
	require.NoError(t, json.Unmarshal([]byte(raw), &v))
	return v
}

func listTools(t *testing.T, c *stdioClient) []goldenTool {
	t.Helper()
	res := c.request("tools/list", map[string]any{})
	require.Nil(t, res.Error)
	var out struct{ Tools []goldenTool }
	require.NoError(t, json.Unmarshal(res.Result, &out))
	return out.Tools
}

func TestContract(t *testing.T) {
	raw, err := os.ReadFile(goldenFile)
	require.NoError(t, err)
	var old golden
	require.NoError(t, json.Unmarshal(raw, &old))
	require.Len(t, old.Answers, len(contractCalls), "the calls no longer match the recording")

	c := connect(t)
	for i, call := range contractCalls {
		want := old.Answers[i]
		require.Equal(t, call.tool, want.Tool, "the calls no longer match the recording")
		require.Equal(t, decoded(t, call.args), want.Arguments, "the calls no longer match the recording")
		got := ask(t, c, call)

		if call.now != nil {
			changed := call.now(want.Text)
			require.NotEqual(t, want.Text, changed, "%s %s no longer differs", call.tool, call.args)
			want.Text = changed
		}
		assert.Equal(t, want.Text, got.Text, "%s %s", call.tool, call.args)
		// Every failure is marked now; the old server marked only some.
		assert.Equal(t, strings.HasPrefix(want.Text, "{\n  \"error\": "), got.IsError, "%s %s", call.tool, call.args)
	}

	t.Run("tools", func(t *testing.T) {
		require.Len(t, old.Tools, 10)
		now := make(map[string]map[string]any)
		for _, tool := range listTools(t, c) {
			now[tool.Name] = tool.InputSchema
		}
		for _, tool := range old.Tools {
			want, got := tool.InputSchema, now[tool.Name]
			require.NotNil(t, got, tool.Name)
			delete(want, "$schema")
			before := want["properties"].(map[string]any)
			properties := got["properties"].(map[string]any)
			added := []string{}
			for name, p := range properties {
				p := p.(map[string]any)
				description := p["description"].(string)
				delete(p, "description")
				old, ok := before[name].(map[string]any)
				if !ok {
					added = append(added, name)
					delete(properties, name)
				} else if name == "status" {
					// The project's columns decide, but agents should still
					// see the usual values.
					for _, s := range old["enum"].([]any) {
						assert.Contains(t, description, s)
					}
					delete(old, "enum")
				}
			}
			assert.Equal(t, want, got, tool.Name)
			switch tool.Name {
			case "list_tickets", "search_tickets":
				assert.ElementsMatch(t, []string{"limit", "offset", "summary"}, added)
			case "create_ticket", "update_ticket":
				assert.ElementsMatch(t, []string{"effort", "source"}, added)
			default:
				assert.Empty(t, added, tool.Name)
			}
		}
	})
}
