//go:build unit

package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
	"github.com/MartinSimango/ticketer/internal/webhooks"
)

// webhookSetup returns the webhook service, which sends nothing because its
// sender isn't started.
func webhookSetup(t *testing.T) (fixture, *service.WebhookService) {
	store := testsupport.NewStore(t)
	client := safehttp.New(safehttp.Options{OwnPort: 7331})
	return fixtureOn(t, store), service.NewWebhookService(store, client, webhooks.NewSender(store, client, "test", time.Hour))
}

const hookURL = "http://localhost:9999/hook"

func TestWebhooks_CreateAndUpdate(t *testing.T) {
	f, hooks := webhookSetup(t)
	ctx := t.Context()

	w, err := hooks.Create(ctx, api.WebhookCreate{Url: " " + hookURL + " ", EventTypes: []string{"ticket.moved", "ticket.moved"}})
	require.NoError(t, err)
	assert.Equal(t, api.Webhook{
		Id: "1", Url: hookURL, EventTypes: []string{"ticket.moved"}, HeaderNames: []string{}, Enabled: true, RetryLimit: 8,
		CreatedAt: w.CreatedAt, UpdatedAt: w.CreatedAt,
	}, *w)

	w, err = hooks.Update(ctx, "1", api.WebhookUpdate{
		EventTypes: &[]string{"ticket.moved", "*"}, Project: new("proj-1"), ToColumn: new("done"), Secret: new("s"), RetryLimit: new(0),
		Headers: &map[string]*string{"authorization": new("a"), "X-One": new("1")},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"*"}, w.EventTypes)
	assert.Equal(t, "WEB", *w.Project)
	assert.Equal(t, "done", *w.ToColumn)
	assert.Equal(t, []string{"Authorization", "X-One"}, w.HeaderNames)
	assert.True(t, w.HasSecret)
	assert.Zero(t, w.RetryLimit)

	w, err = hooks.Update(ctx, "1", api.WebhookUpdate{Headers: &map[string]*string{"x-one": nil, "X-Two": new("2"), "X-Gone": nil}})
	require.NoError(t, err)
	assert.Equal(t, []string{"Authorization", "X-Two"}, w.HeaderNames, "the others stay")

	same, err := hooks.Update(ctx, "1", api.WebhookUpdate{Enabled: new(true)})
	require.NoError(t, err)
	assert.Equal(t, w, same, "nothing changed, so updated_at stays")

	// What the webhook refers to can go; the webhook can still be changed.
	require.NoError(t, f.projects.Delete(ctx, "WEB"))
	_, err = hooks.Update(ctx, "1", api.WebhookUpdate{Enabled: new(false)})
	require.NoError(t, err)
	w, err = hooks.Update(ctx, "1", api.WebhookUpdate{Project: new(""), ToColumn: new(""), Secret: new("")})
	require.NoError(t, err)
	assert.Nil(t, w.Project)
	assert.Nil(t, w.ToColumn)
	assert.False(t, w.HasSecret)
	assert.False(t, w.Enabled)

	got, err := hooks.Get(ctx, "1")
	require.NoError(t, err)
	assert.Equal(t, w, got)
	assert.Empty(t, f.history("2"), "webhooks make no events")

	require.NoError(t, hooks.Delete(ctx, "1"))
	all, err := hooks.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, all)
	_, err = hooks.Create(ctx, api.WebhookCreate{Url: hookURL, EventTypes: []string{"*"}})
	require.NoError(t, err)
	_, err = hooks.Get(ctx, "1")
	assert.ErrorContains(t, err, "Webhook not found: 1", "ids aren't reused")
}

func TestWebhooks_Validation(t *testing.T) {
	_, hooks := webhookSetup(t)
	const private = "do-not-show"
	valid := api.WebhookCreate{Url: hookURL, EventTypes: []string{"ticket.moved"}}
	for name, tc := range map[string]struct {
		change func(w *api.WebhookCreate)
		field  string
		want   string
	}{
		"no url":            {func(w *api.WebhookCreate) { w.Url = "" }, "url", "url is required"},
		"another scheme":    {func(w *api.WebhookCreate) { w.Url = "file:///etc/passwd" }, "url", "http://"},
		"password in url":   {func(w *api.WebhookCreate) { w.Url = "http://ada:" + private + "@localhost" }, "url", "username or password"},
		"metadata":          {func(w *api.WebhookCreate) { w.Url = "http://169.254.169.254/latest" }, "url", "link-local"},
		"the daemon":        {func(w *api.WebhookCreate) { w.Url = "http://127.0.0.1:7331/api/v1/projects" }, "url", "Ticketer itself"},
		"long url":          {func(w *api.WebhookCreate) { w.Url = hookURL + strings.Repeat("x", 2048) }, "url", "longer than"},
		"no event types":    {func(w *api.WebhookCreate) { w.EventTypes = nil }, "event_types", "at least one"},
		"unknown type":      {func(w *api.WebhookCreate) { w.EventTypes = []string{"ticket.moved", "ticket.move"} }, "event_types", `"ticket.move"`},
		"the test type":     {func(w *api.WebhookCreate) { w.EventTypes = []string{"webhook.test"} }, "event_types", "webhook.test"},
		"unknown type at *": {func(w *api.WebhookCreate) { w.EventTypes = []string{"*", "x"} }, "event_types", `"x"`},
		"unknown project":   {func(w *api.WebhookCreate) { w.Project = new("NOPE") }, "project", "Project not found: NOPE"},
		"unknown column": {func(w *api.WebhookCreate) { w.Project, w.ToColumn = new("WEB"), new("nope") }, "to_column",
			"use one of: backlog, todo, in_progress, under_review, done"},
		"column without moves": {func(w *api.WebhookCreate) { w.EventTypes, w.ToColumn = []string{"ticket.created"}, new("done") }, "to_column", "needs ticket.moved"},
		"negative retries":     {func(w *api.WebhookCreate) { w.RetryLimit = new(-1) }, "retry_limit", "between 0 and 20"},
		"too many retries":     {func(w *api.WebhookCreate) { w.RetryLimit = new(21) }, "retry_limit", "between 0 and 20"},
		"long secret":          {func(w *api.WebhookCreate) { w.Secret = new(strings.Repeat(private, 100)) }, "secret", "longer than"},
		"host":                 {headers("host", private), "headers", "the header Host is set by Ticketer"},
		"content-length":       {headers("Content-length", private), "headers", "set by Ticketer"},
		"content-type":         {headers("content-type", private), "headers", "set by Ticketer"},
		"transfer-encoding":    {headers("transfer-encoding", private), "headers", "set by Ticketer"},
		"our own":              {headers("x-ticketer-signature", private), "headers", "set by Ticketer"},
		"any of our own":       {headers("X-TICKETER-New", private), "headers", "set by Ticketer"},
		"bad header name":      {headers("X Y", private), "headers", "not a valid header name"},
		"no header name":       {headers("", private), "headers", "not a valid header name"},
		"line break":           {headers("X-Y", private+"\r\nHost: x"), "headers", "line break"},
		"long header":          {headers("X-Y", strings.Repeat(private, 1000)), "headers", "longer than"},
		"header given twice":   {func(w *api.WebhookCreate) { w.Headers = &map[string]string{"X-A": private, "x-a": private} }, "headers", "given twice"},
	} {
		t.Run(name, func(t *testing.T) {
			in := valid
			tc.change(&in)
			_, err := hooks.Create(t.Context(), in)
			var svcErr *service.Error
			require.ErrorAs(t, err, &svcErr)
			assert.Equal(t, service.CodeValidationFailed, svcErr.Code)
			require.Len(t, svcErr.Fields, 1)
			assert.Equal(t, tc.field, svcErr.Fields[0].Field)
			assert.Contains(t, svcErr.Message, tc.want)
			assert.NotContains(t, err.Error(), private)
		})
	}
	all, err := hooks.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, all)

	t.Run("an update that would leave it invalid", func(t *testing.T) {
		in := valid
		in.ToColumn = new("done")
		w, err := hooks.Create(t.Context(), in)
		require.NoError(t, err)
		_, err = hooks.Update(t.Context(), w.Id, api.WebhookUpdate{EventTypes: &[]string{"ticket.created"}})
		assert.ErrorContains(t, err, "to_column needs ticket.moved")
		got, err := hooks.Get(t.Context(), w.Id)
		require.NoError(t, err)
		assert.Equal(t, w, got)
	})
}

func headers(name, value string) func(*api.WebhookCreate) {
	return func(w *api.WebhookCreate) { w.Headers = &map[string]string{name: value} }
}
