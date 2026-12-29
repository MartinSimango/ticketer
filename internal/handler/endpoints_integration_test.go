//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
	"github.com/MartinSimango/ticketer/internal/webhooks"
)

func routes(t *testing.T) http.Handler {
	s := testsupport.NewStore(t)
	cfg, err := config.Config{DataDir: t.TempDir()}.Reload()
	require.NoError(t, err)
	client := safehttp.New(safehttp.Options{OwnPort: cfg.Port})
	sender := webhooks.NewSender(s, client, "test", time.Hour)
	return handler.NewHandler(handler.Services{
		Projects: service.NewProjectService(s),
		Columns:  service.NewColumnService(s),
		Tickets:  service.NewTicketService(s),
		Settings: service.NewSettingsService(cfg),
		Events:   service.NewEventService(s),
		Webhooks: service.NewWebhookService(s, client, sender),
	}, s).Routes()
}

// TestEndpoints walks through every endpoint in order on one database. want
// is the expected JSON body with only the fields that matter.
func TestEndpoints(t *testing.T) {
	h := routes(t)
	const P, C, T = "/api/v1/projects", "/api/v1/projects/WEB/columns", "/api/v1/tickets"
	const S = "/api/v1/settings"
	const E = "/api/v1/events"
	const W = "/api/v1/webhooks"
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
		{"POST", C, `{"name":"Blocked"}`, 201, `{"slug":"blocked","position":5,"on_board":true}`},
		{"POST", C, `{"name":"blocked"}`, 409, `{"code":"conflict"}`},
		{"POST", C, `{"name":"?"}`, 400, `{"code":"validation_failed"}`},
		{"PATCH", C + "/blocked", `{"name":"On hold"}`, 200, `{"slug":"blocked","name":"On hold"}`},
		{"PATCH", C + "/nope", `{}`, 404, `{"code":"not_found"}`},
		{"PUT", C + "/order", `{"slugs":["todo"]}`, 400, `{"code":"validation_failed"}`},
		{"PUT", C + "/order", `{"slugs":["todo","backlog","in_progress","blocked","under_review","done"]}`, 200, `[{"slug":"todo","position":0},{"slug":"backlog"},{"slug":"in_progress"},{"slug":"blocked"},{"slug":"under_review"},{"slug":"done"}]`},

		{"POST", T, `{"project":"WEB","title":"One","status":"blocked","labels":["a"]}`, 201, `{"id":"WEB-001","status":"blocked","labels":["a"],"type":"task","priority":"medium"}`},
		{"POST", T, `{"project":"WEB","title":"Two"}`, 201, `{"id":"WEB-002","status":"backlog","labels":[]}`},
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
	} {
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
