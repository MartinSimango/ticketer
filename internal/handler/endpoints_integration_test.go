//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
	"github.com/MartinSimango/ticketer/internal/webhooks"
)

func routes(t *testing.T, pluginTimeout time.Duration) (http.Handler, *testsupport.Plugins) {
	return routesOn(t, testsupport.NewStore(t), pluginTimeout)
}

func routesOn(t *testing.T, s *storage.Store, pluginTimeout time.Duration) (http.Handler, *testsupport.Plugins) {
	cfg, err := config.Config{DataDir: t.TempDir()}.Reload()
	require.NoError(t, err)
	client := safehttp.New(safehttp.Options{OwnPort: cfg.Port})
	sender := webhooks.NewSender(s, client, "test", time.Hour)
	plugins := testsupport.NewPlugins(t, s, pluginTimeout)
	return handler.NewHandler(handler.Services{
		Projects:    service.NewProjectService(s),
		Columns:     service.NewColumnService(s),
		Sources:     service.NewSourceService(s),
		Questions:   service.NewQuestionService(s),
		Agents:      service.NewAgentService(s),
		Tickets:     service.NewTicketService(s),
		Settings:    service.NewSettingsService(cfg),
		Events:      service.NewEventService(s),
		Webhooks:    service.NewWebhookService(s, client, sender),
		Plugins:     plugins.Service,
		Actions:     plugins.Actions,
		Automations: plugins.Automations,
	}, s).Routes(), plugins
}

// TestEndpoints walks through every endpoint in order on one database. want
// is the expected JSON body with only the fields that matter.
func TestEndpoints(t *testing.T) {
	store := testsupport.NewStore(t)
	h, plugins := routesOn(t, store, 20*time.Second)
	questions := service.NewQuestionService(store)
	plugins.Write(t, "a", `
		ticketer.plugin{ permissions = { "tickets:read" } }
		ticketer.action.register("a.title", function(ticket, config) return { title = ticket.title, add = config.add } end)
		ticketer.action.register("a.fail", function() return nil, "it can't" end)`)
	plugins.Write(t, "broken", `x = = 1`)
	testsupport.WriteFile(t, filepath.Join(plugins.Dir, "automations", "f.lua"), `
		ticketer.permissions{ "tickets:read", "tickets:write", "action:a.title" }
		ticketer.automation{ name = "one", on = "ticket.created", when = { type = "bug" }, run = "ticket.update", config = { assignee = "ada" } }
		ticketer.automation{ name = "two", on = "ticket.moved", when = { to = "done" }, run = "a.title" }`)
	const P, C, T = "/api/v1/projects", "/api/v1/projects/WEB/columns", "/api/v1/tickets"
	const S, O = "/api/v1/settings", "/api/v1/projects/WEB/sources"
	const E, Q = "/api/v1/events", "/api/v1/questions"
	const W = "/api/v1/webhooks"
	const L, A, R = "/api/v1/plugins", "/api/v1/actions", "/api/v1/scripts/run"
	const M, H = "/api/v1/automations", "/api/v1/automation-runs"
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) }))
	defer receiver.Close()
	for _, tc := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{"GET", P, "", 200, `[]`},
		{"POST", P, `{"key":"web","name":"Web"}`, 201, `{"id":"PROJ-1","key":"WEB","name":"Web"}`},
		{"POST", P, `{"key":"WEB","name":"Web"}`, 409, `{"code":"conflict"}`},
		{"POST", P, `{"key":"W","name":""}`, 400, `{"code":"validation_failed","fields":[{"field":"key"},{"field":"name"}]}`},
		{"POST", P, `{"key":"API","nmae":"x"}`, 400, `{"code":"bad_request","message":"unknown field \"nmae\""}`},
		{"POST", P, ``, 400, `{"message":"request body is empty"}`},
		{"POST", P, `{"key":`, 400, `{"message":"request body is not valid JSON"}`},
		{"POST", P, `{"key":1}`, 400, `{"message":"field key has the wrong type"}`},
		{"POST", P, `{"key":"API","name":"x"} {}`, 400, `{"message":"request body must be a single JSON value"}`},
		{"GET", P, "", 200, `[{"key":"WEB"}]`},
		{"GET", P + "/web", "", 200, `{"key":"WEB"}`},
		{"GET", P + "/NOPE", "", 404, `{"code":"not_found"}`},
		{"PATCH", P + "/WEB", `{"name":"Site"}`, 200, `{"name":"Site"}`},
		{"PATCH", P + "/NOPE", `{"name":"Site"}`, 404, `{"code":"not_found"}`},
		{"PATCH", P + "/WEB", `{"name":""}`, 400, `{"code":"validation_failed"}`},

		{"GET", C, "", 200, `[{"slug":"backlog","on_board":false},{"slug":"todo"},{"slug":"in_progress"},{"slug":"under_review"},{"slug":"done"}]`},
		{"GET", P + "/NOPE/columns", "", 404, `{"code":"not_found"}`},

		{"GET", O, "", 200, `[]`},
		{"GET", P + "/NOPE/sources", "", 404, `{"code":"not_found"}`},
		{"GET", "/api/v1/agent-runs?project=WEB", "", 200, `[]`},
		{"GET", "/api/v1/agent-runs?project=NOPE", "", 404, `{"code":"not_found"}`},
		{"POST", O, `{"path":"/"}`, 400, `{"fields":[{"field":"name"}]}`},
		{"POST", O, `{"path":"code"}`, 400, `{"code":"validation_failed","fields":[{"field":"path"}]}`},
		{"POST", O, `{"path":"/","name":"All","git_url":"https://github.com/a/b"}`, 201, `{"slug":"all","name":"All","path":"/","git_url":"https://github.com/a/b","found":true}`},
		{"POST", O, `{"path":"/","name":"all"}`, 409, `{"code":"conflict"}`},
		{"PATCH", O + "/all", `{"name":"Everything","git_url":""}`, 200, `{"slug":"all","name":"Everything","git_url":""}`},
		{"PATCH", O + "/all", `{"git_url":"https://a:b@x/y"}`, 400, `{"fields":[{"field":"git_url"}]}`},
		{"PATCH", O + "/nope", `{}`, 404, `{"code":"not_found"}`},
		{"GET", O, "", 200, `[{"slug":"all"}]`},
		{"DELETE", O + "/all", "", 204, ``},
		{"DELETE", O + "/all", "", 404, `{"code":"not_found"}`},

		{"POST", C, `{"name":"Blocked"}`, 201, `{"slug":"blocked","position":5,"on_board":true}`},
		{"POST", C, `{"name":"blocked"}`, 409, `{"code":"conflict"}`},
		{"POST", C, `{"name":"?"}`, 400, `{"code":"validation_failed"}`},
		{"PATCH", C + "/blocked", `{"name":"On hold"}`, 200, `{"slug":"blocked","name":"On hold"}`},
		{"PATCH", C + "/nope", `{}`, 404, `{"code":"not_found"}`},
		{"PUT", C + "/order", `{"slugs":["todo"]}`, 400, `{"code":"validation_failed"}`},
		{"PUT", C + "/order", `{"slugs":["todo","backlog","in_progress","blocked","under_review","done"]}`, 200, `[{"slug":"todo","position":0},{"slug":"backlog"},{"slug":"in_progress"},{"slug":"blocked"},{"slug":"under_review"},{"slug":"done"}]`},

		{"POST", T, `{"project":"WEB","title":"One","status":"blocked","labels":["a"]}`, 201, `{"id":"WEB-001","status":"blocked","labels":["a"],"type":"task","priority":"medium"}`},
		{"POST", T, `{"project":"WEB","title":"Two"}`, 201, `{"id":"WEB-002","status":"backlog","labels":[]}`},
		{"GET", Q, "", 200, `{"questions":[],"specs":[]}`},
		{"GET", Q + "?project=NOPE", "", 404, `{"code":"not_found"}`},
		{"GET", Q + "?ticket=WEB-009", "", 404, `{"code":"not_found"}`},
		{"POST", "ask", "", 0, ``},
		{"GET", Q + "?project=web", "", 200, `{"questions":[{"id":"1","ticket":"WEB-002","ticket_title":"Two","question":"Which?","choices":["a"],"suggestion":"a","answer":"","asked_by":"api"}],"specs":[{"id":"1","ticket":"WEB-002","text":"Do it"}]}`},
		{"POST", T + "/WEB-002/answers", `{}`, 400, `{"fields":[{"field":"answers"}]}`},
		{"POST", T + "/WEB-002/answers", `{"answers":[{"question":"9","answer":"a"}]}`, 409, `{"code":"conflict"}`},
		{"POST", T + "/WEB-009/answers", `{"answers":[{"question":"1","answer":"a"}]}`, 404, `{"code":"not_found"}`},
		{"POST", T + "/web-002/answers", `{"answers":[{"question":"1","answer":"b"}]}`, 200, `{"questions":[{"id":"1","answer":"b"}],"specs":[{"id":"1"}]}`},
		{"GET", Q + "?ticket=WEB-002", "", 200, `{"questions":[]}`},
		{"GET", Q + "?ticket=WEB-002&all=true", "", 200, `{"questions":[{"id":"1"}]}`},
		{"GET", Q + "?all=x", "", 400, `{"code":"bad_request"}`},
		{"POST", T + "/WEB-002/spec/reject", `{"spec":"1"}`, 400, `{"fields":[{"field":"feedback"}]}`},
		{"POST", T + "/WEB-002/spec/reject", `{"spec":"1","feedback":"no"}`, 200, `{"questions":[{"answer":"b"},{"answer":"no"}],"specs":[]}`},
		{"POST", T + "/WEB-002/spec/approve", `{"spec":"1"}`, 409, `{"code":"conflict"}`},
		{"POST", "ask", "", 0, ``},
		{"POST", T + "/WEB-002/spec/approve", `{"spec":"2","text":""}`, 400, `{"fields":[{"field":"text"}]}`},
		{"POST", T + "/WEB-002/spec/approve", `{"spec":"2"}`, 200, `{"id":"WEB-002","description":"Do it"}`},
		{"PATCH", T + "/WEB-002", `{"status":"backlog","description":""}`, 200, `{"status":"backlog"}`},
		{"POST", T, `{"project":"WEB","title":""}`, 400, `{"fields":[{"field":"title"}]}`},
		{"POST", T, `{"project":"NOPE","title":"x"}`, 404, `{"code":"not_found"}`},
		{"GET", T, "", 200, `[{"id":"WEB-002"},{"id":"WEB-001"}]`},
		{"GET", T + "?project=WEB&status=blocked&label=A&q=one", "", 200, `[{"id":"WEB-001"}]`},
		{"GET", T + "?q=%25", "", 200, `[]`},
		{"GET", T + "?project=NOPE", "", 404, `{"code":"not_found"}`},
		{"GET", T + "/WEB-001", "", 200, `{"title":"One"}`},
		{"GET", T + "/WEB-009", "", 404, `{"code":"not_found","message":"Ticket not found: WEB-009"}`},
		{"PATCH", T + "/WEB-002", `{"title":"Second","type":"bug"}`, 200, `{"title":"Second","type":"bug"}`},
		{"PATCH", T + "/WEB-002", `{"type":"nope"}`, 400, `{"fields":[{"field":"type"}]}`},
		{"PATCH", T + "/WEB-009", `{}`, 404, `{"code":"not_found"}`},
		{"POST", T + "/WEB-002/move", `{"status":"blocked","position":0}`, 200, `{"status":"blocked","position":0}`},
		{"POST", T + "/WEB-002/move", `{"status":"nope"}`, 400, `{"fields":[{"field":"status"}]}`},
		{"POST", T + "/WEB-009/move", `{"status":"todo"}`, 404, `{"code":"not_found"}`},
		{"GET", "/api/v1/labels?project=WEB", "", 200, `[{"label":"a","count":1}]`},
		{"GET", "/api/v1/labels?project=NOPE", "", 404, `{"code":"not_found"}`},

		{"GET", S, "", 200, `{"port":7331,"allowed_origins":[],"fixed_by_env":[],"restart_required":false}`},
		{"PATCH", S, `{"port":8001,"allowed_origins":["http://localhost:5173"]}`, 200, `{"port":8001,"allowed_origins":["http://localhost:5173"],"restart_required":true}`},
		{"PATCH", S, `{"port":80,"database_path":"x"}`, 400, `{"code":"validation_failed","fields":[{"field":"port"},{"field":"database_path"}]}`},
		{"PATCH", S, `{"dbPath":"/x"}`, 400, `{"code":"bad_request","message":"unknown field \"dbPath\""}`},
		{"GET", S, "", 200, `{"port":8001}`},

		{"DELETE", C + "/blocked", "", 409, `{"code":"conflict"}`},
		{"DELETE", C + "/blocked?move_to=nope", "", 400, `{"fields":[{"field":"move_to"}]}`},
		{"DELETE", C + "/blocked?move_to=done", "", 204, ``},
		{"DELETE", C + "/blocked", "", 404, `{"code":"not_found"}`},
		{"GET", T + "?status=done", "", 200, `[{"id":"WEB-002","position":0},{"id":"WEB-001","position":1}]`},
		{"DELETE", T + "/WEB-001", "", 204, ``},
		{"DELETE", T + "/WEB-001", "", 404, `{"code":"not_found"}`},
		{"DELETE", P + "/WEB", "", 204, ``},
		{"DELETE", P + "/WEB", "", 404, `{"code":"not_found"}`},
		{"GET", T, "", 200, `[]`},

		{"GET", E + "?limit=2", "", 200, `[{"id":"1","type":"project.created","project":"WEB","entity_id":"PROJ-1","version":1,"origin":"api","depth":0,"data":{"project":{"key":"WEB"}}},{"id":"2","type":"project.updated","data":{"previous":{"name":"Web"}}}]`},
		{"GET", E + "?after=2&limit=1", "", 200, `[{"id":"3","type":"column.created","entity_id":"blocked"}]`},
		{"GET", E + "?type=ticket.moved&project=web&entity_id=web-001", "", 200, `[{"type":"ticket.moved","data":{"from":"blocked","to":"done","from_position":1,"to_position":1,"ticket":{"id":"WEB-001","status":"done"}}}]`},
		{"GET", E + "?after=999", "", 200, `[]`},
		{"GET", E + "?after=x", "", 400, `{"code":"validation_failed","fields":[{"field":"after"}]}`},
		{"GET", E + "?limit=501&type=nope", "", 400, `{"code":"validation_failed","fields":[{"field":"type"},{"field":"limit"}]}`},
		{"GET", E + "?limit=x", "", 400, `{"code":"bad_request"}`},

		{"GET", W, "", 200, `[]`},
		{"POST", W, `{"url":"` + receiver.URL + `","event_types":["*"],"headers":{"x-key":"v"},"secret":"s"}`, 201, `{"id":"1","event_types":["*"],"header_names":["X-Key"],"has_secret":true,"enabled":true,"retry_limit":8}`},
		{"POST", W, `{"url":"http://169.254.169.254","event_types":["x"]}`, 400, `{"code":"validation_failed","fields":[{"field":"url"},{"field":"event_types"}]}`},
		{"POST", W, `{"url":"http://x","event_types":["*"],"signature":"x"}`, 400, `{"code":"bad_request"}`},
		{"GET", W, "", 200, `[{"id":"1"}]`},
		{"GET", W + "/1", "", 200, `{"id":"1"}`},
		{"GET", W + "/2", "", 404, `{"code":"not_found"}`},
		{"PATCH", W + "/1", `{"headers":{"X-Key":null},"enabled":false}`, 200, `{"header_names":[],"enabled":false}`},
		{"PATCH", W + "/1", `{"retry_limit":99}`, 400, `{"fields":[{"field":"retry_limit"}]}`},
		{"PATCH", W + "/x", `{}`, 404, `{"code":"not_found"}`},
		{"POST", W + "/1/test", "", 200, `{"id":"1","webhook_id":"1","event_type":"webhook.test","reason":"test","status":"failed","attempts":1,"status_code":410}`},
		{"POST", W + "/2/test", "", 404, `{"code":"not_found"}`},
		{"POST", W + "/1/deliveries/1/redeliver", "", 409, `{"code":"conflict"}`},
		{"PATCH", W + "/1", `{"enabled":true}`, 200, `{"enabled":true}`},
		{"POST", W + "/1/deliveries/1/redeliver", "", 202, `{"id":"2","reason":"redelivery","status":"pending","attempts":0}`},
		{"POST", W + "/1/deliveries/9/redeliver", "", 404, `{"code":"not_found"}`},
		{"GET", W + "/1/deliveries", "", 200, `[{"id":"2"},{"id":"1"}]`},
		{"GET", W + "/1/deliveries?status=failed", "", 200, `[{"id":"1"}]`},
		{"GET", W + "/1/deliveries?before=2&limit=5", "", 200, `[{"id":"1"}]`},
		{"GET", W + "/1/deliveries?limit=1", "", 200, `[{"id":"2"}]`},
		{"GET", W + "/1/deliveries?limit=0&status=nope&before=x", "", 400, `{"fields":[{"field":"before"},{"field":"status"},{"field":"limit"}]}`},
		{"GET", W + "/2/deliveries", "", 404, `{"code":"not_found"}`},
		{"DELETE", W + "/1", "", 204, ``},
		{"DELETE", W + "/1", "", 404, `{"code":"not_found"}`},

		{"GET", L, "", 200, `[{"name":"a","file":"plugins/a.lua","state":"disabled","permissions":["tickets:read"],"granted":[]},{"name":"broken","state":"failed","error":"plugins/broken.lua:1: syntax error near '='","permissions":[]}]`},
		{"GET", L + "/a", "", 200, `{"name":"a","state":"disabled"}`},
		{"GET", L + "/nope", "", 404, `{"code":"not_found","message":"Plugin not found: nope"}`},
		{"GET", A, "", 200, `[]`},
		{"POST", L + "/a/enable", "", 400, `{"code":"bad_request"}`},
		{"POST", L + "/a/enable", `{}`, 400, `{"fields":[{"field":"permissions"}]}`},
		{"POST", L + "/a/enable", `{"permissions":[]}`, 409, `{"code":"conflict"}`},
		{"POST", L + "/a/enable", `{"permissions":["x"]}`, 400, `{"fields":[{"field":"permissions"}]}`},
		{"POST", L + "/a/reload", "", 200, `{"state":"disabled"}`},
		{"POST", L + "/a/enable", `{"permissions":["tickets:read"]}`, 200, `{"name":"a","state":"running","granted":["tickets:read"]}`},
		{"POST", L + "/broken/enable", `{"permissions":[]}`, 409, `{"code":"conflict"}`},
		{"POST", L + "/nope/enable", `{"permissions":[]}`, 404, `{"code":"not_found"}`},
		{"POST", L + "/a/reload", "", 200, `{"state":"running"}`},
		{"POST", L + "/nope/reload", "", 404, `{"code":"not_found"}`},
		{"POST", L + "/reload", "", 200, `[{"name":"a","state":"running"},{"name":"broken","state":"failed"}]`},
		{"GET", A, "", 200, `[{"name":"a.fail","plugin":"a"},{"name":"a.title","plugin":"a"}]`},
		{"POST", P, `{"key":"NEW","name":"New"}`, 201, `{"key":"NEW"}`},
		{"POST", T, `{"project":"NEW","title":"One"}`, 201, `{"id":"NEW-001"}`},
		{"POST", A + "/a.title/run", `{"ticket":"new-001","config":{"add":[1,"x"]}}`, 200, `{"action":"a.title","plugin":"a","ticket":"NEW-001","result":{"title":"One","add":[1,"x"]}}`},
		{"POST", A + "/a.title/run", `{"ticket":"NEW-001"}`, 200, `{"result":{"title":"One"}}`},
		{"POST", A + "/a.title/run", `{"ticket":"NEW-009"}`, 404, `{"message":"Ticket not found: NEW-009"}`},
		{"POST", A + "/a.title/run", `{"ticket":"NEW-001","config":[]}`, 400, `{"code":"bad_request"}`},
		{"POST", A + "/a.nope/run", `{"ticket":"NEW-001"}`, 404, `{"message":"Action not found: a.nope"}`},
		{"POST", A + "/a.fail/run", `{"ticket":"NEW-001"}`, 422, `{"code":"script_failed","message":"The action a.fail failed: it can't"}`},
		{"POST", R, `{"source":"print(1); error('no')","name":"x.lua"}`, 200, `{"error":"x.lua:1: no","log":[{"level":"info","message":"1"}],"dropped":0}`},
		{"POST", R, `{"source":"print(#ticketer.ticket.list())","permissions":["tickets:read"]}`, 200, `{"log":[{"level":"info","message":"1"}]}`},
		{"POST", R, `{"source":"","permissions":["all"]}`, 400, `{"fields":[{"field":"permissions"}]}`},
		{"POST", L + "/a/disable", "", 200, `{"name":"a","state":"disabled"}`},
		{"POST", L + "/nope/disable", "", 404, `{"code":"not_found"}`},
		{"POST", A + "/a.title/run", `{"ticket":"NEW-001"}`, 404, `{"message":"Action not found: a.title"}`},

		{"GET", M, "", 200, `[{"name":"f","file":"automations/f.lua","state":"disabled","permissions":["action:a.title","tickets:read","tickets:write"],"granted":[],"rules":[]}]`},
		{"GET", M + "/nope", "", 404, `{"code":"not_found","message":"Automation not found: nope"}`},
		{"POST", M + "/f/enable", `{}`, 400, `{"fields":[{"field":"permissions"}]}`},
		{"POST", M + "/f/enable", `{"permissions":["action:ticket.move"]}`, 400, `{"fields":[{"field":"permissions"}]}`},
		{"POST", M + "/f/enable", `{"permissions":["tickets:read"]}`, 409, `{"code":"conflict"}`},
		{"POST", M + "/nope/enable", `{"permissions":[]}`, 404, `{"code":"not_found"}`},
		{"POST", M + "/f/enable", `{"permissions":["tickets:read","tickets:write","action:a.title"]}`, 200,
			`{"state":"running","rules":[{"name":"one","on":"ticket.created","run":"ticket.update"},{"name":"two","on":"ticket.moved","run":"a.title","problem":"no running plugin has the action \"a.title\""}]}`},
		{"POST", L + "/a/enable", `{"permissions":["tickets:read"]}`, 200, `{"state":"running"}`},
		{"GET", M + "/f", "", 200, `{"name":"f","state":"running","rules":[{"name":"one"},{"name":"two"}]}`},
		{"POST", M + "/f/reload", "", 200, `{"state":"running"}`},
		{"POST", M + "/nope/reload", "", 404, `{"code":"not_found"}`},
		{"POST", M + "/reload", "", 200, `[{"name":"f","state":"running"}]`},
		{"GET", H, "", 200, `[]`},
		{"GET", H + "?automation=f&rule=one&status=failed&before=9&limit=5", "", 200, `[]`},
		{"GET", H + "?limit=0&status=nope&before=x", "", 400, `{"fields":[{"field":"before"},{"field":"status"},{"field":"limit"}]}`},
		{"POST", M + "/f/disable", "", 200, `{"name":"f","state":"disabled","rules":[]}`},
		{"POST", M + "/nope/disable", "", 404, `{"code":"not_found"}`},
	} {
		if tc.path == "ask" { // only agents do, over MCP
			_, err := questions.Ask(t.Context(), "WEB-002", []service.Question{{Question: "Which?", Choices: []string{"a"}, Suggestion: "a"}})
			require.NoError(t, err)
			_, err = questions.Propose(t.Context(), "WEB-002", "Do it")
			require.NoError(t, err)
			continue
		}
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.want == "" {
				assert.Empty(t, rec.Body.String())
				return
			}
			var want, got any
			require.NoError(t, json.Unmarshal([]byte(tc.want), &want))
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
			assertContains(t, want, got, "$")
		})
	}
}

// assertContains checks got against want, ignoring object fields want lacks.
func assertContains(t *testing.T, want, got any, at string) {
	t.Helper()
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		require.True(t, ok, "%s: want an object, got %v", at, got)
		for k, v := range w {
			require.Contains(t, g, k, at)
			assertContains(t, v, g[k], at+"."+k)
		}
	case []any:
		g, ok := got.([]any)
		require.True(t, ok, "%s: want an array, got %v", at, got)
		require.Len(t, g, len(w), at)
		for i := range w {
			assertContains(t, w[i], g[i], at+"[]")
		}
	default:
		assert.Equal(t, want, got, at)
	}
}

// An action that never ends is stopped, and everything else goes on.
func TestRunAction_TimesOut(t *testing.T) {
	h, plugins := routes(t, 2*time.Second)
	send := func(method, path, body string) (int, string) {
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	plugins.Run(t, "a", `
		ticketer.plugin{ permissions = { "tickets:read" } }
		ticketer.action.register("a.loop", function()
			while true do pcall(function() while true do end end) end
		end)
		ticketer.action.register("a.title", function(ticket) return ticket.title end)`)
	status, body := send("POST", "/projects", `{"key":"WEB","name":"Web"}`)
	require.Equal(t, 201, status, body)
	status, body = send("POST", "/tickets", `{"project":"WEB","title":"One"}`)
	require.Equal(t, 201, status, body)

	done := make(chan struct{})
	go func() {
		defer close(done)
		status, body := send("POST", "/actions/a.loop/run", `{"ticket":"WEB-001"}`)
		assert.Equal(t, 422, status)
		assert.Contains(t, body, `"code":"script_failed"`)
		assert.Contains(t, body, "stopped after 2s")
	}()
	status, _ = send("GET", "/tickets/WEB-001", "") // most likely while it runs
	assert.Equal(t, 200, status)
	<-done
	status, body = send("POST", "/actions/a.title/run", `{"ticket":"WEB-001"}`)
	assert.Equal(t, 200, status)
	assert.Contains(t, body, `"result":"One"`)
	_, body = send("GET", "/plugins/a", "")
	assert.Contains(t, body, `"state":"running"`)
}
