package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/webhooks"
)

const (
	defaultRetryLimit = 8
	maxRetryLimit     = 20
	maxURLLength      = 2048
	maxSecretLength   = 1024
	maxHeaders        = 20
	maxHeaderLength   = 8 << 10

	defaultDeliveryLimit = 100
	maxDeliveryLimit     = 500
)

// WebhookService manages webhooks. Unlike the board, they are configuration:
// changes to them make no events. No error or result contains a secret or a
// header's value.
type WebhookService struct {
	store  *storage.Store
	client *safehttp.Client
	sender *webhooks.Sender
}

// NewWebhookService builds a WebhookService. sender sends with client.
func NewWebhookService(store *storage.Store, client *safehttp.Client, sender *webhooks.Sender) *WebhookService {
	return &WebhookService{store: store, client: client, sender: sender}
}

// List returns every webhook, oldest first.
func (s *WebhookService) List(ctx context.Context) ([]api.Webhook, error) {
	rows, err := s.store.ListWebhooks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.Webhook, len(rows))
	for i, w := range rows {
		if out[i], err = toWebhook(w); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Get returns a webhook.
func (s *WebhookService) Get(ctx context.Context, id string) (*api.Webhook, error) {
	w, err := getWebhook(ctx, s.store.Queries, id)
	if err != nil {
		return nil, err
	}
	out, err := toWebhook(w)
	return &out, err
}

// Create adds a webhook. It gets the events from now on.
func (s *WebhookService) Create(ctx context.Context, in api.WebhookCreate) (*api.Webhook, error) {
	change := api.WebhookUpdate{
		Url: &in.Url, EventTypes: &in.EventTypes, Project: in.Project, ToColumn: in.ToColumn,
		Secret: in.Secret, Enabled: in.Enabled, RetryLimit: in.RetryLimit,
	}
	if in.Headers != nil {
		headers := map[string]*string{}
		for name, value := range *in.Headers {
			headers[name] = &value
		}
		change.Headers = &headers
	}
	now := storage.Now()
	w := db.Webhook{Headers: "{}", Enabled: true, RetryLimit: defaultRetryLimit, CreatedAt: now, UpdatedAt: now}
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		if err := s.apply(ctx, q, &w, change); err != nil {
			return err
		}
		var err error
		if w.AfterEvent, err = q.LastEventID(ctx); err != nil {
			return err
		}
		w, err = q.CreateWebhook(ctx, db.CreateWebhookParams{
			Url: w.Url, EventTypes: w.EventTypes, Project: w.Project, ToColumn: w.ToColumn, Headers: w.Headers,
			Secret: w.Secret, Enabled: w.Enabled, RetryLimit: w.RetryLimit, AfterEvent: w.AfterEvent,
			CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out, err := toWebhook(w)
	return &out, err
}

// Update changes the fields that are set.
func (s *WebhookService) Update(ctx context.Context, id string, in api.WebhookUpdate) (*api.Webhook, error) {
	var w db.Webhook
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		var err error
		if w, err = getWebhook(ctx, q, id); err != nil {
			return err
		}
		before := w
		if err := s.apply(ctx, q, &w, in); err != nil {
			return err
		}
		if w == before {
			return nil
		}
		if w.Enabled && !before.Enabled {
			if w.AfterEvent, err = q.LastEventID(ctx); err != nil {
				return err
			}
		}
		w.UpdatedAt = storage.Now()
		return q.UpdateWebhook(ctx, db.UpdateWebhookParams{
			ID: w.ID, Url: w.Url, EventTypes: w.EventTypes, Project: w.Project, ToColumn: w.ToColumn, Headers: w.Headers,
			Secret: w.Secret, Enabled: w.Enabled, RetryLimit: w.RetryLimit, AfterEvent: w.AfterEvent, UpdatedAt: w.UpdatedAt,
		})
	})
	if err != nil {
		return nil, err
	}
	s.sender.Wake() // it may have been enabled
	out, err := toWebhook(w)
	return &out, err
}

// Delete removes a webhook with its deliveries, sent or not.
func (s *WebhookService) Delete(ctx context.Context, id string) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		w, err := getWebhook(ctx, q, id)
		if err != nil {
			return err
		}
		_, err = q.DeleteWebhook(ctx, w.ID)
		return err
	})
}

// DeliveryFilter picks deliveries. Empty fields match everything.
type DeliveryFilter struct {
	Status api.WebhookDeliveryStatus
	Before string // delivery id
	Limit  *int   // 100 if nil, at most 500
}

// Deliveries returns a webhook's deliveries that match, newest first.
func (s *WebhookService) Deliveries(ctx context.Context, id string, f DeliveryFilter) ([]api.WebhookDelivery, error) {
	var invalid []FieldError
	var before any
	if f.Before != "" {
		n, err := strconv.ParseInt(f.Before, 10, 64)
		if err != nil {
			invalid = append(invalid, FieldError{"before", fmt.Sprintf("Invalid before: %q (use a delivery's id)", f.Before)})
		}
		before = n
	}
	statuses := []api.WebhookDeliveryStatus{"", api.DeliveryPending, api.DeliverySucceeded, api.DeliveryFailed}
	if !slices.Contains(statuses, f.Status) {
		invalid = append(invalid, FieldError{"status", fmt.Sprintf("Invalid status: %q (use pending, succeeded or failed)", f.Status)})
	}
	limit := defaultDeliveryLimit
	if f.Limit != nil {
		limit = *f.Limit
	}
	if limit < 1 || limit > maxDeliveryLimit {
		invalid = append(invalid, FieldError{"limit", fmt.Sprintf("limit must be between 1 and %d", maxDeliveryLimit)})
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	var rows []db.WebhookDelivery
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		w, err := getWebhook(ctx, q, id)
		if err != nil {
			return err
		}
		rows, err = q.ListDeliveries(ctx, db.ListDeliveriesParams{
			WebhookID: w.ID, Before: before, Status: optional(string(f.Status)), Max: int64(limit),
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]api.WebhookDelivery, len(rows))
	for i, d := range rows {
		out[i] = toDelivery(d)
	}
	return out, nil
}

// Test sends a sample event now and returns how it went. That the receiver
// failed is a result, not an error.
func (s *WebhookService) Test(ctx context.Context, id string) (*api.WebhookDelivery, error) {
	w, err := getWebhook(ctx, s.store.Queries, id)
	if err != nil {
		return nil, err
	}
	d, err := s.sender.Test(ctx, w.ID)
	if storage.IsNotFound(err) {
		return nil, webhookNotFound(id, err)
	}
	if err != nil {
		return nil, err
	}
	out := toDelivery(d)
	return &out, nil
}

// Redeliver queues a new delivery of what an earlier one sent.
func (s *WebhookService) Redeliver(ctx context.Context, id, delivery string) (*api.WebhookDelivery, error) {
	var d db.WebhookDelivery
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		w, err := getWebhook(ctx, q, id)
		if err != nil {
			return err
		}
		notFound := "Webhook delivery not found: " + delivery
		n, err := strconv.ParseInt(delivery, 10, 64)
		if err != nil {
			return NewError(CodeNotFound, notFound, err)
		}
		if !w.Enabled {
			return NewError(CodeConflict, "the webhook is disabled; enable it first", nil)
		}
		d, err = q.RepeatDelivery(ctx, db.RepeatDeliveryParams{ID: n, WebhookID: w.ID, Now: storage.Now()})
		if storage.IsNotFound(err) {
			return NewError(CodeNotFound, notFound, err)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	s.sender.Wake()
	out := toDelivery(d)
	return &out, nil
}

// apply checks the fields that are set and puts them in w.
func (s *WebhookService) apply(ctx context.Context, q *storage.Queries, w *db.Webhook, in api.WebhookUpdate) error {
	var invalid []FieldError
	fail := func(field, format string, args ...any) {
		invalid = append(invalid, FieldError{field, fmt.Sprintf(format, args...)})
	}

	if in.Url != nil {
		w.Url = strings.TrimSpace(*in.Url)
		if w.Url == "" {
			fail("url", "url is required")
		} else if len(w.Url) > maxURLLength {
			fail("url", "url is longer than %d characters", maxURLLength)
		} else if err := s.client.CheckURL(w.Url); err != nil {
			fail("url", "Invalid url: %s", err)
		}
	}
	if in.EventTypes != nil {
		types, err := normalizeEventTypes(*in.EventTypes)
		if err != nil {
			invalid = append(invalid, *err)
		}
		w.EventTypes = types
	}
	if in.Headers != nil {
		if err := applyHeaders(w, *in.Headers); err != nil {
			invalid = append(invalid, *err)
		}
	}
	if in.Secret != nil {
		w.Secret = *in.Secret
		if len(w.Secret) > maxSecretLength {
			fail("secret", "secret is longer than %d characters", maxSecretLength)
		}
	}
	if in.Enabled != nil {
		w.Enabled = *in.Enabled
	}
	if in.RetryLimit != nil {
		w.RetryLimit = int64(*in.RetryLimit)
		if w.RetryLimit < 0 || w.RetryLimit > maxRetryLimit {
			fail("retry_limit", "retry_limit must be between 0 and %d", maxRetryLimit)
		}
	}

	// The project and column may be gone since they were set, so they are only
	// looked up when they change.
	var project *db.Project
	if in.Project != nil {
		w.Project = strings.ToUpper(strings.TrimSpace(*in.Project))
		if w.Project != "" {
			p, err := q.GetProject(ctx, w.Project)
			if storage.IsNotFound(err) {
				fail("project", "Project not found: %s", *in.Project)
			} else if err != nil {
				return err
			} else {
				w.Project, project = p.Key, &p
			}
		}
	}
	if in.ToColumn != nil {
		w.ToColumn = strings.TrimSpace(*in.ToColumn)
		if project == nil && in.Project == nil && w.Project != "" {
			if p, err := q.GetProject(ctx, w.Project); err == nil {
				project = &p
			} else if !storage.IsNotFound(err) {
				return err
			}
		}
	}
	if project != nil && w.ToColumn != "" {
		_, err := ticketColumn(ctx, q, project.ID, w.ToColumn, "to_column")
		if e, ok := err.(*Error); ok {
			invalid = append(invalid, e.Fields...)
		} else if err != nil {
			return err
		}
	}
	if len(invalid) > 0 {
		return NewValidationError(invalid[0], invalid[1:]...)
	}
	if w.ToColumn != "" {
		types, err := webhooks.EventTypes(*w)
		if err != nil {
			return err
		}
		if !slices.Contains(types, webhooks.AllEvents) && !slices.Contains(types, string(api.TicketMoved)) {
			return NewValidationError(FieldError{"to_column", "to_column needs ticket.moved in event_types"})
		}
	}
	return nil
}

// normalizeEventTypes returns event types as they are stored: once each, and
// just "*" if it is among them.
func normalizeEventTypes(in []string) (string, *FieldError) {
	const field = "event_types"
	if len(in) == 0 {
		return "", &FieldError{field, `event_types needs at least one event type, or "*" for all`}
	}
	types := []string{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t != webhooks.AllEvents && !slices.Contains(events.Types, api.EventType(t)) {
			return "", &FieldError{field, fmt.Sprintf(`Invalid event type: %q (use "*" for all, or some of: %s)`, t, eventTypeList())}
		}
		if !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	if slices.Contains(types, webhooks.AllEvents) {
		types = []string{webhooks.AllEvents}
	}
	b, err := json.Marshal(types)
	if err != nil {
		panic(err) // strings always encode
	}
	return string(b), nil
}

func eventTypeList() string {
	names := make([]string, len(events.Types))
	for i, t := range events.Types {
		names[i] = string(t)
	}
	return strings.Join(names, ", ")
}

var headerName = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// reservedHeaders are set by the sender or by HTTP itself.
var reservedHeaders = []string{
	"Host", "Content-Length", "Content-Type", "User-Agent", "Connection", "Keep-Alive", "Proxy-Connection",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade", "Expect",
}

// applyHeaders sets the headers that have a value and removes those that are
// nil. Its errors name headers, never their values.
func applyHeaders(w *db.Webhook, change map[string]*string) *FieldError {
	invalid := func(format string, args ...any) *FieldError {
		return &FieldError{"headers", fmt.Sprintf(format, args...)}
	}
	headers, err := webhooks.Headers(*w)
	if err != nil {
		headers = map[string]string{} // start over
	}
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(change)) {
		value := change[name]
		if !headerName.MatchString(name) || len(name) > 256 {
			return invalid("not a valid header name: %.50q", name)
		}
		name = http.CanonicalHeaderKey(name)
		switch {
		case slices.Contains(reservedHeaders, name) || strings.HasPrefix(name, "X-Ticketer-"):
			return invalid("the header %s is set by Ticketer", name)
		case seen[name]:
			return invalid("the header %s is given twice", name)
		case value == nil:
			delete(headers, name)
		case len(*value) > maxHeaderLength:
			return invalid("the value of the header %s is longer than %d characters", name, maxHeaderLength)
		case strings.ContainsFunc(*value, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f }):
			return invalid("the value of the header %s contains a line break or control character", name)
		default:
			headers[name] = strings.Trim(*value, " \t")
		}
		seen[name] = true
	}
	if len(headers) > maxHeaders {
		return invalid("a webhook can have at most %d headers", maxHeaders)
	}
	b, err := json.Marshal(headers)
	if err != nil {
		panic(err) // strings always encode
	}
	w.Headers = string(b)
	return nil
}

func getWebhook(ctx context.Context, q *storage.Queries, id string) (db.Webhook, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return db.Webhook{}, webhookNotFound(id, err)
	}
	w, err := q.GetWebhook(ctx, n)
	if storage.IsNotFound(err) {
		return w, webhookNotFound(id, err)
	}
	return w, err
}

func webhookNotFound(id string, err error) error {
	return NewError(CodeNotFound, "Webhook not found: "+id, err)
}

func toWebhook(w db.Webhook) (api.Webhook, error) {
	types, err := webhooks.EventTypes(w)
	if err != nil {
		return api.Webhook{}, err
	}
	headers, err := webhooks.Headers(w)
	if err != nil {
		return api.Webhook{}, err
	}
	return api.Webhook{
		Id: strconv.FormatInt(w.ID, 10), Url: w.Url, EventTypes: types, Project: present(w.Project), ToColumn: present(w.ToColumn),
		HeaderNames: append([]string{}, slices.Sorted(maps.Keys(headers))...), HasSecret: w.Secret != "",
		Enabled: w.Enabled, RetryLimit: int(w.RetryLimit), CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}, nil
}

func toDelivery(d db.WebhookDelivery) api.WebhookDelivery {
	return api.WebhookDelivery{
		Id: strconv.FormatInt(d.ID, 10), WebhookId: strconv.FormatInt(d.WebhookID, 10),
		EventId: d.EventID, EventType: d.EventType,
		Reason: api.WebhookDeliveryReason(d.Reason), Status: api.WebhookDeliveryStatus(d.Status),
		Attempts: int(d.Attempts), CreatedAt: d.CreatedAt, NextAttemptAt: d.NextAttemptAt, LastAttemptAt: d.LastAttemptAt,
		DurationMs: toInt(d.DurationMs), StatusCode: toInt(d.StatusCode), Error: present(d.Error), ResponseBody: present(d.ResponseBody),
	}
}

// present is s, or nil if it is empty.
func present(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toInt(n *int64) *int {
	if n == nil {
		return nil
	}
	i := int(*n)
	return &i
}
