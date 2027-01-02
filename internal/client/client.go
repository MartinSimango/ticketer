// Package client talks to the daemon over its HTTP API. The CLI and the TUI
// use it; it prints nothing.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/client/gen"
	"github.com/MartinSimango/ticketer/internal/daemon"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

const timeout = 30 * time.Second

// ErrNotRunning reports that there is no daemon to talk to.
var ErrNotRunning = errors.New("Ticketer isn't running")

// Find returns the address of the daemon that uses dataDir, usually
// config.DataDir(). It fails with ErrNotRunning if there is none.
func Find(dataDir string) (string, error) {
	i, err := daemon.Current(dataDir)
	if err != nil {
		return "", err
	}
	if i == nil || i.Command != daemon.CommandServe {
		return "", ErrNotRunning
	}
	return i.URL, nil
}

// Client calls the API. Its methods fail with *Error if the daemon refuses the
// request, and with *UnreachableError if it doesn't answer.
type Client struct {
	url      string
	gen      *gen.Client
	streams  *gen.Client // without a timeout, as streams stay open
	onAnswer func([]byte)

	maxSilence time.Duration
}

// Option changes how a Client works.
type Option func(*Client)

// WithAnswers calls f with the JSON of every successful answer, as it came.
func WithAnswers(f func(answer []byte)) Option {
	return func(c *Client) { c.onAnswer = f }
}

// New returns a Client for the API at address, such as http://127.0.0.1:7331.
func New(address string, opts ...Option) (*Client, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(address, "?#") {
		return nil, fmt.Errorf("the address must be like http://127.0.0.1:7331, got %q", address)
	}
	c := &Client{url: strings.TrimRight(address, "/"), onAnswer: func([]byte) {}, maxSilence: maxSilence}
	for _, opt := range opts {
		opt(c)
	}
	hc := http.Client{
		Transport: &http.Transport{}, // no proxy: the daemon is on this machine
		// The API has no redirects, so another program sent it.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if c.streams, err = gen.NewClient(c.url, gen.WithHTTPClient(&hc)); err != nil {
		return nil, err
	}
	timed := hc
	timed.Timeout = timeout
	c.gen, err = gen.NewClient(c.url, gen.WithHTTPClient(&timed))
	return c, err
}

// URL is the address the Client uses.
func (c *Client) URL() string { return c.url }

// Error is the API's refusal of a request.
type Error struct {
	Status  int    // of the HTTP response
	Code    string // see Error in the spec, or CodeUnexpected
	Message string
	Fields  []api.FieldError
}

// CodeUnexpected is the Code of an answer that isn't one of the API's.
const CodeUnexpected = "unexpected_answer"

func (e *Error) Error() string { return e.Message }

// UnreachableError reports that nothing answered.
type UnreachableError struct {
	URL string
	// Unsure is set if the request may have changed something.
	Unsure bool
	Err    error
}

func (e *UnreachableError) Error() string {
	s := fmt.Sprintf("Ticketer doesn't answer at %s: %v", e.URL, e.Err)
	if e.Unsure {
		s += ". The change may have been made"
	}
	return s
}

func (e *UnreachableError) Unwrap() error { return e.Err }

// Health returns the daemon's health.
func (c *Client) Health(ctx context.Context) (api.Health, error) {
	res, err := c.gen.GetHealth(ctx)
	return decode[api.Health](c, res, err)
}

// ListProjects returns every project, oldest first.
func (c *Client) ListProjects(ctx context.Context) ([]api.Project, error) {
	res, err := c.gen.ListProjects(ctx)
	return decode[[]api.Project](c, res, err)
}

// CreateProject creates a project.
func (c *Client) CreateProject(ctx context.Context, in api.ProjectCreate) (api.Project, error) {
	res, err := c.gen.CreateProject(ctx, in)
	return decode[api.Project](c, res, err)
}

// GetProject returns a project. Here and below, project is a key or an id.
func (c *Client) GetProject(ctx context.Context, project string) (api.Project, error) {
	res, err := c.gen.GetProject(ctx, project)
	return decode[api.Project](c, res, err)
}

// UpdateProject renames a project.
func (c *Client) UpdateProject(ctx context.Context, project string, in api.ProjectUpdate) (api.Project, error) {
	res, err := c.gen.UpdateProject(ctx, project, in)
	return decode[api.Project](c, res, err)
}

// DeleteProject deletes a project with its columns and tickets.
func (c *Client) DeleteProject(ctx context.Context, project string) error {
	res, err := c.gen.DeleteProject(ctx, project)
	return c.deleted(res, err)
}

// ListColumns returns a project's columns in order.
func (c *Client) ListColumns(ctx context.Context, project string) ([]api.Column, error) {
	res, err := c.gen.ListColumns(ctx, project)
	return decode[[]api.Column](c, res, err)
}

// CreateColumn adds a column at the end.
func (c *Client) CreateColumn(ctx context.Context, project string, in api.ColumnCreate) (api.Column, error) {
	res, err := c.gen.CreateColumn(ctx, project, in)
	return decode[api.Column](c, res, err)
}

// UpdateColumn renames a column, or shows or hides it on the board.
func (c *Client) UpdateColumn(ctx context.Context, project, slug string, in api.ColumnUpdate) (api.Column, error) {
	res, err := c.gen.UpdateColumn(ctx, project, slug, in)
	return decode[api.Column](c, res, err)
}

// ReorderColumns sets the order of a project's columns, and returns them.
func (c *Client) ReorderColumns(ctx context.Context, project string, slugs []string) ([]api.Column, error) {
	res, err := c.gen.ReorderColumns(ctx, project, api.ColumnOrder{Slugs: slugs})
	return decode[[]api.Column](c, res, err)
}

// DeleteColumn deletes a column.
func (c *Client) DeleteColumn(ctx context.Context, project, slug string, params api.DeleteColumnParams) error {
	res, err := c.gen.DeleteColumn(ctx, project, slug, &params)
	return c.deleted(res, err)
}

// ListTickets returns the tickets that match params, by status, then position.
func (c *Client) ListTickets(ctx context.Context, params api.ListTicketsParams) ([]api.Ticket, error) {
	res, err := c.gen.ListTickets(ctx, &params)
	return decode[[]api.Ticket](c, res, err)
}

// ListSources returns where a project's code is.
func (c *Client) ListSources(ctx context.Context, project string) ([]api.Source, error) {
	res, err := c.gen.ListSources(ctx, project)
	return decode[[]api.Source](c, res, err)
}

// CreateSource adds a folder with a project's code.
func (c *Client) CreateSource(ctx context.Context, project string, in api.SourceCreate) (api.Source, error) {
	res, err := c.gen.CreateSource(ctx, project, in)
	return decode[api.Source](c, res, err)
}

// UpdateSource changes the given fields of a source.
func (c *Client) UpdateSource(ctx context.Context, project, slug string, in api.SourceUpdate) (api.Source, error) {
	res, err := c.gen.UpdateSource(ctx, project, slug, in)
	return decode[api.Source](c, res, err)
}

// DeleteSource forgets a source.
func (c *Client) DeleteSource(ctx context.Context, project, slug string) error {
	res, err := c.gen.DeleteSource(ctx, project, slug)
	return c.deleted(res, err)
}

// ListAgentRuns returns the last start of an agent for each ticket, and those
// still at work.
func (c *Client) ListAgentRuns(ctx context.Context, params api.ListAgentRunsParams) ([]api.AgentRun, error) {
	res, err := c.gen.ListAgentRuns(ctx, &params)
	return decode[[]api.AgentRun](c, res, err)
}

// ProjectUsage returns how many tokens the agents of a project used.
func (c *Client) ProjectUsage(ctx context.Context, project string) (api.ProjectUsage, error) {
	res, err := c.gen.GetProjectUsage(ctx, project)
	return decode[api.ProjectUsage](c, res, err)
}

// StopAgentRun stops an agent.
func (c *Client) StopAgentRun(ctx context.Context, id string) (api.AgentRun, error) {
	res, err := c.gen.StopAgentRun(ctx, id)
	return decode[api.AgentRun](c, res, err)
}

// ListQuestions returns what agents wait for the user to answer or approve.
func (c *Client) ListQuestions(ctx context.Context, params api.ListQuestionsParams) (api.Waiting, error) {
	res, err := c.gen.ListQuestions(ctx, &params)
	return decode[api.Waiting](c, res, err)
}

// AnswerQuestions answers open questions about a ticket.
func (c *Client) AnswerQuestions(ctx context.Context, ticket string, answers ...api.Answer) (api.Waiting, error) {
	res, err := c.gen.AnswerQuestions(ctx, ticket, api.Answers{Answers: answers})
	return decode[api.Waiting](c, res, err)
}

// ApproveSpec adds the spec that an agent proposed to a ticket.
func (c *Client) ApproveSpec(ctx context.Context, ticket string, in api.SpecApprove) (api.Ticket, error) {
	res, err := c.gen.ApproveSpec(ctx, ticket, in)
	return decode[api.Ticket](c, res, err)
}

// RejectSpec says what is wrong with the spec that an agent proposed.
func (c *Client) RejectSpec(ctx context.Context, ticket string, in api.SpecReject) (api.Waiting, error) {
	res, err := c.gen.RejectSpec(ctx, ticket, in)
	return decode[api.Waiting](c, res, err)
}

// CreateTicket creates a ticket at the end of its column.
func (c *Client) CreateTicket(ctx context.Context, in api.TicketCreate) (api.Ticket, error) {
	res, err := c.gen.CreateTicket(ctx, in)
	return decode[api.Ticket](c, res, err)
}

// GetTicket returns a ticket.
func (c *Client) GetTicket(ctx context.Context, id string) (api.Ticket, error) {
	res, err := c.gen.GetTicket(ctx, id)
	return decode[api.Ticket](c, res, err)
}

// UpdateTicket changes the fields that are set in in.
func (c *Client) UpdateTicket(ctx context.Context, id string, in api.TicketUpdate) (api.Ticket, error) {
	res, err := c.gen.UpdateTicket(ctx, id, in)
	return decode[api.Ticket](c, res, err)
}

// MoveTicket moves a ticket within or between columns.
func (c *Client) MoveTicket(ctx context.Context, id string, in api.TicketMove) (api.Ticket, error) {
	res, err := c.gen.MoveTicket(ctx, id, in)
	return decode[api.Ticket](c, res, err)
}

// DeleteTicket deletes a ticket.
func (c *Client) DeleteTicket(ctx context.Context, id string) error {
	res, err := c.gen.DeleteTicket(ctx, id)
	return c.deleted(res, err)
}

// ListLabels returns labels with their ticket counts, most used first.
func (c *Client) ListLabels(ctx context.Context, params api.ListLabelsParams) ([]api.LabelCount, error) {
	res, err := c.gen.ListLabels(ctx, &params)
	return decode[[]api.LabelCount](c, res, err)
}

// ListWebhooks returns every webhook, oldest first.
func (c *Client) ListWebhooks(ctx context.Context) ([]api.Webhook, error) {
	res, err := c.gen.ListWebhooks(ctx)
	return decode[[]api.Webhook](c, res, err)
}

// CreateWebhook creates a webhook.
func (c *Client) CreateWebhook(ctx context.Context, in api.WebhookCreate) (api.Webhook, error) {
	res, err := c.gen.CreateWebhook(ctx, in)
	return decode[api.Webhook](c, res, err)
}

// GetWebhook returns a webhook.
func (c *Client) GetWebhook(ctx context.Context, id string) (api.Webhook, error) {
	res, err := c.gen.GetWebhook(ctx, id)
	return decode[api.Webhook](c, res, err)
}

// UpdateWebhook changes the fields that are set in in.
func (c *Client) UpdateWebhook(ctx context.Context, id string, in api.WebhookUpdate) (api.Webhook, error) {
	res, err := c.gen.UpdateWebhook(ctx, id, in)
	return decode[api.Webhook](c, res, err)
}

// DeleteWebhook deletes a webhook and its deliveries.
func (c *Client) DeleteWebhook(ctx context.Context, id string) error {
	res, err := c.gen.DeleteWebhook(ctx, id)
	return c.deleted(res, err)
}

// TestWebhook sends a sample event now. That the receiver failed is not an
// error: see the delivery's status.
func (c *Client) TestWebhook(ctx context.Context, id string) (api.WebhookDelivery, error) {
	res, err := c.gen.TestWebhook(ctx, id)
	return decode[api.WebhookDelivery](c, res, err)
}

// ListWebhookDeliveries returns a webhook's deliveries, newest first.
func (c *Client) ListWebhookDeliveries(ctx context.Context, id string, params api.ListWebhookDeliveriesParams) ([]api.WebhookDelivery, error) {
	res, err := c.gen.ListWebhookDeliveries(ctx, id, &params)
	return decode[[]api.WebhookDelivery](c, res, err)
}

// RedeliverWebhookDelivery queues a delivery again, and returns the new one.
func (c *Client) RedeliverWebhookDelivery(ctx context.Context, id, delivery string) (api.WebhookDelivery, error) {
	res, err := c.gen.RedeliverWebhookDelivery(ctx, id, delivery)
	return decode[api.WebhookDelivery](c, res, err)
}

// ListPlugins returns every plugin, by name.
func (c *Client) ListPlugins(ctx context.Context) ([]api.Plugin, error) {
	res, err := c.gen.ListPlugins(ctx)
	return decode[[]api.Plugin](c, res, err)
}

// GetPlugin returns a plugin.
func (c *Client) GetPlugin(ctx context.Context, name string) (api.Plugin, error) {
	res, err := c.gen.GetPlugin(ctx, name)
	return decode[api.Plugin](c, res, err)
}

// EnablePlugin grants a plugin the permissions that the user was shown, and
// loads it. That it can't be loaded is not an error: see its state.
func (c *Client) EnablePlugin(ctx context.Context, name string, permissions []string) (api.Plugin, error) {
	res, err := c.gen.EnablePlugin(ctx, name, api.PluginEnable{Permissions: append([]string{}, permissions...)})
	return decode[api.Plugin](c, res, err)
}

// DisablePlugin stops a plugin until it is enabled again.
func (c *Client) DisablePlugin(ctx context.Context, name string) (api.Plugin, error) {
	res, err := c.gen.DisablePlugin(ctx, name)
	return decode[api.Plugin](c, res, err)
}

// ReloadPlugin loads a plugin again. See EnablePlugin about failures.
func (c *Client) ReloadPlugin(ctx context.Context, name string) (api.Plugin, error) {
	res, err := c.gen.ReloadPlugin(ctx, name)
	return decode[api.Plugin](c, res, err)
}

// ReloadPlugins loads all plugins again, and returns them.
func (c *Client) ReloadPlugins(ctx context.Context) ([]api.Plugin, error) {
	res, err := c.gen.ReloadPlugins(ctx)
	return decode[[]api.Plugin](c, res, err)
}

// ListAutomations returns every automation, by name.
func (c *Client) ListAutomations(ctx context.Context) ([]api.Automation, error) {
	res, err := c.gen.ListAutomations(ctx)
	return decode[[]api.Automation](c, res, err)
}

// GetAutomation returns an automation.
func (c *Client) GetAutomation(ctx context.Context, name string) (api.Automation, error) {
	res, err := c.gen.GetAutomation(ctx, name)
	return decode[api.Automation](c, res, err)
}

// EnableAutomation is EnablePlugin for an automation.
func (c *Client) EnableAutomation(ctx context.Context, name string, permissions []string) (api.Automation, error) {
	res, err := c.gen.EnableAutomation(ctx, name, api.PluginEnable{Permissions: append([]string{}, permissions...)})
	return decode[api.Automation](c, res, err)
}

// DisableAutomation stops an automation until it is enabled again.
func (c *Client) DisableAutomation(ctx context.Context, name string) (api.Automation, error) {
	res, err := c.gen.DisableAutomation(ctx, name)
	return decode[api.Automation](c, res, err)
}

// ReloadAutomation loads an automation again. See EnablePlugin about failures.
func (c *Client) ReloadAutomation(ctx context.Context, name string) (api.Automation, error) {
	res, err := c.gen.ReloadAutomation(ctx, name)
	return decode[api.Automation](c, res, err)
}

// ReloadAutomations loads all automations again, and returns them.
func (c *Client) ReloadAutomations(ctx context.Context) ([]api.Automation, error) {
	res, err := c.gen.ReloadAutomations(ctx)
	return decode[[]api.Automation](c, res, err)
}

// ListAutomationRuns returns what automations did, newest first.
func (c *Client) ListAutomationRuns(ctx context.Context, params api.ListAutomationRunsParams) ([]api.AutomationRun, error) {
	res, err := c.gen.ListAutomationRuns(ctx, &params)
	return decode[[]api.AutomationRun](c, res, err)
}

// RunScript runs a script once. That the script failed is not an error: see the
// result.
func (c *Client) RunScript(ctx context.Context, in api.ScriptRun) (api.ScriptResult, error) {
	res, err := c.gen.RunScript(ctx, in)
	return decode[api.ScriptResult](c, res, err)
}

// ListActions returns the actions of the running plugins, by name.
func (c *Client) ListActions(ctx context.Context) ([]api.Action, error) {
	res, err := c.gen.ListActions(ctx)
	return decode[[]api.Action](c, res, err)
}

// RunAction runs an action on a ticket.
func (c *Client) RunAction(ctx context.Context, action string, in api.ActionRun) (api.ActionResult, error) {
	res, err := c.gen.RunAction(ctx, action, in)
	return decode[api.ActionResult](c, res, err)
}

// decode reads the result of a request.
func decode[T any](c *Client, res *http.Response, err error) (T, error) {
	var out T
	body, err := c.read(res, err)
	if err != nil {
		return out, err
	}
	if json.Unmarshal(body, &out) != nil {
		return out, c.unexpected(res)
	}
	c.onAnswer(body)
	return out, nil
}

func (c *Client) deleted(res *http.Response, err error) error {
	_, err = c.read(res, err)
	if err == nil && res.StatusCode != http.StatusNoContent {
		return c.unexpected(res)
	}
	return err
}

// read returns the body of a successful response, and the error of any other.
func (c *Client) read(res *http.Response, err error) ([]byte, error) {
	if err != nil {
		return nil, c.unreachable(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, c.unreachable(&url.Error{Op: res.Request.Method, Err: err})
	}
	if res.StatusCode/100 == 2 {
		return body, nil
	}
	var e api.Error
	if json.Unmarshal(body, &e) != nil || e.Code == "" {
		return nil, c.unexpected(res)
	}
	out := &Error{Status: res.StatusCode, Code: e.Code, Message: e.Message}
	if e.Fields != nil {
		out.Fields = *e.Fields
	}
	return nil, out
}

func (c *Client) unreachable(err error) error {
	var request *url.Error
	if errors.Is(err, context.Canceled) || !errors.As(err, &request) {
		return err // the caller gave up, or the request couldn't be built
	}
	var network *net.OpError
	dialing := errors.As(err, &network) && network.Op == "dial"
	return &UnreachableError{
		URL:    c.url,
		Unsure: !dialing && !strings.EqualFold(request.Op, http.MethodGet),
		Err:    request.Err, // without the URL, which can hold ticket text
	}
}

func (c *Client) unexpected(res *http.Response) error {
	return &Error{Status: res.StatusCode, Code: CodeUnexpected,
		Message: fmt.Sprintf("the answer from %s (%s) isn't one of Ticketer's. Is it another program, or another version?", c.url, res.Status)}
}
