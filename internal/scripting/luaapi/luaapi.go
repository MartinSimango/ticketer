// Package luaapi is what plugins can call: tickets, projects, columns, events,
// timers, actions, HTTP and agents. It translates between Lua and the services; the rules live
// in the services. scripting has the sandbox, the permissions and the limits.
//
// docs/lua-api.md is the reference for those who write plugins.
package luaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

// maxInput is the size limit of a table as JSON, in bytes. It is that of a
// request to the HTTP API.
const maxInput = 5 << 20

// HTTPTimeout is for a whole request. It is less than what a call to a plugin
// may take, so that the script can deal with a slow receiver.
const HTTPTimeout = 4 * time.Second

// Services are what the functions use.
type Services struct {
	Projects *service.ProjectService
	Columns  *service.ColumnService
	Tickets  *service.TicketService
	Events   *events.Dispatcher
	// Actions is where plugins register theirs, and where rules find them.
	Actions *scripting.Actions
	// Plugins are those that register the actions. Only NewForAutomations needs
	// them.
	Plugins *scripting.Manager
	// Agents starts agents. Only New needs it.
	Agents interface {
		Request(ctx context.Context, cause agents.Cause, r agents.Request) (*api.AgentRun, error)
		Resume(ctx context.Context, cause agents.Cause, ticket string) (*api.AgentRun, error)
	}
	// HTTP sends requests, with HTTPTimeout.
	HTTP *safehttp.Client
	// UserAgent is what requests say they come from.
	UserAgent string
}

// New returns the API for a scripting.Manager.
func New(svc Services) scripting.API {
	return func(p *scripting.Plugin) []scripting.Function {
		a := &pluginAPI{svc: svc, plugin: p}
		return []scripting.Function{
			a.function("ticket.get", scripting.TicketsRead, a.getTicket),
			a.function("ticket.list", scripting.TicketsRead, a.listTickets),
			a.function("ticket.create", scripting.TicketsWrite, a.createTicket),
			a.function("ticket.update", scripting.TicketsWrite, a.updateTicket),
			a.function("ticket.move", scripting.TicketsWrite, a.moveTicket),
			a.function("project.get", scripting.ProjectsRead, a.getProject),
			a.function("project.list", scripting.ProjectsRead, a.listProjects),
			a.function("column.list", scripting.ProjectsRead, a.listColumns),
			a.lasting("on", a.on),
			a.lasting("timer.every", a.every),
			a.lasting("action.register", a.register),
			a.function("webhook.post", "", a.post),
			a.function("agent.start", scripting.AgentsStart, a.startAgent),
			a.function("agent.resume", scripting.AgentsStart, a.resumeAgent),
		}
	}
}

// pluginAPI is the API of one version of a plugin.
type pluginAPI struct {
	svc      Services
	plugin   *scripting.Plugin
	listener *listener // nil until it is needed
	timers   int
}

// function makes run a Function with one result.
func (a *pluginAPI) function(name, permission string, run func(ctx context.Context, in arguments) (any, error)) scripting.Function {
	return scripting.Function{Name: name, Permission: permission, Call: func(ctx context.Context, args []any) ([]any, error) {
		out, err := run(ctx, arguments{"ticketer." + name, args})
		if err != nil {
			return nil, err
		}
		return []any{out}, nil
	}}
}

// lasting is function for one that has the plugin called later. It checks the
// permission itself.
func (a *pluginAPI) lasting(name string, run func(ctx context.Context, in arguments) (any, error)) scripting.Function {
	f := a.function(name, "", run)
	f.Lasting = true
	return f
}

// register offers a function as an action. The rules are those of
// scripting.Actions.
func (a *pluginAPI) register(_ context.Context, in arguments) (any, error) {
	name, err := in.text(1, `an action's name, such as "github.create_branch"`)
	if err != nil {
		return nil, err
	}
	cb, err := in.callback(2)
	if err != nil {
		return nil, err
	}
	return nil, a.svc.Actions.Register(a.plugin, name, cb)
}

// explain turns a service's error, if there is one, into what the script gets.
// What the script can't do anything about is logged, and its details kept from
// the script.
func (a *pluginAPI) explain(ctx context.Context, in arguments, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if errors.Is(err, events.ErrTooDeep) {
		a.plugin.Report(events.ErrTooDeep.Error())
		return events.ErrTooDeep
	}
	if message := explanation(err); message != "" {
		return errors.New(message)
	}
	slog.Error("a function for scripts failed", "script", a.plugin.Origin(), "function", in.function, "error", err)
	return errors.New("internal error")
}

// explanation is what a service's error tells the user, or "" for an internal
// one.
func explanation(err error) string {
	var svcErr *service.Error
	if !errors.As(err, &svcErr) || svcErr.Code == service.CodeInternal {
		return ""
	}
	if len(svcErr.Fields) < 2 {
		return svcErr.Message
	}
	messages := make([]string, len(svcErr.Fields))
	for i, f := range svcErr.Fields {
		messages[i] = f.Message
	}
	return strings.Join(messages, "; ")
}

func (a *pluginAPI) getTicket(ctx context.Context, in arguments) (any, error) {
	id, err := in.text(1, "a ticket's id")
	if err != nil {
		return nil, err
	}
	out, err := a.svc.Tickets.Get(ctx, id)
	return out, a.explain(ctx, in, err)
}

func (a *pluginAPI) listTickets(ctx context.Context, in arguments) (any, error) {
	var filter api.ListTicketsParams
	if in.has(1) {
		if err := in.table(1, &filter); err != nil {
			return nil, err
		}
	}
	out, err := a.svc.Tickets.List(ctx, service.TicketFilter{
		Project: deref(filter.Project), Status: deref(filter.Status), Label: deref(filter.Label), Query: deref(filter.Q),
	})
	return out, a.explain(ctx, in, err)
}

func (a *pluginAPI) createTicket(ctx context.Context, in arguments) (any, error) {
	var fields api.TicketCreate
	if err := in.table(1, &fields); err != nil {
		return nil, err
	}
	out, err := a.svc.Tickets.Create(ctx, fields)
	return a.written(out), a.explain(ctx, in, err)
}

func (a *pluginAPI) updateTicket(ctx context.Context, in arguments) (any, error) {
	id, err := in.text(1, "a ticket's id")
	if err != nil {
		return nil, err
	}
	var fields api.TicketUpdate
	if err := in.table(2, &fields); err != nil {
		return nil, err
	}
	out, err := a.svc.Tickets.Update(ctx, id, fields)
	return a.written(out), a.explain(ctx, in, err)
}

func (a *pluginAPI) moveTicket(ctx context.Context, in arguments) (any, error) {
	id, err := in.text(1, "a ticket's id")
	if err != nil {
		return nil, err
	}
	var to api.TicketMove
	if err := in.table(2, &to); err != nil {
		return nil, err
	}
	out, err := a.svc.Tickets.Move(ctx, id, to)
	return a.written(out), a.explain(ctx, in, err)
}

// written is what a plugin gets back for a ticket it changed: only the id if it
// may not read tickets, because it may not have known the rest.
func (a *pluginAPI) written(t *api.Ticket) any {
	if t != nil && a.plugin.Require(scripting.TicketsRead) != nil {
		return map[string]any{"id": t.Id}
	}
	return t
}

func (a *pluginAPI) getProject(ctx context.Context, in arguments) (any, error) {
	ref, err := in.text(1, "a project's key or id")
	if err != nil {
		return nil, err
	}
	out, err := a.svc.Projects.Get(ctx, ref)
	return out, a.explain(ctx, in, err)
}

func (a *pluginAPI) listProjects(ctx context.Context, in arguments) (any, error) {
	out, err := a.svc.Projects.List(ctx)
	return out, a.explain(ctx, in, err)
}

func (a *pluginAPI) listColumns(ctx context.Context, in arguments) (any, error) {
	ref, err := in.text(1, "a project's key or id")
	if err != nil {
		return nil, err
	}
	out, err := a.svc.Columns.List(ctx, ref)
	return out, a.explain(ctx, in, err)
}

// arguments are what a script called a function with. What is wrong with them
// is thrown.
type arguments struct {
	function string
	values   []any
}

// get returns argument n, counted from 1, or nil.
func (in arguments) get(n int) any {
	if n > len(in.values) {
		return nil
	}
	return in.values[n-1]
}

func (in arguments) has(n int) bool { return in.get(n) != nil }

// wrong is the error about argument n. It doesn't quote the value.
func (in arguments) wrong(n int, format string, args ...any) error {
	return scripting.Raise(fmt.Errorf("argument %d of %s %s", n, in.function, fmt.Sprintf(format, args...)))
}

func (in arguments) text(n int, what string) (string, error) {
	s, ok := in.get(n).(string)
	if !ok {
		return "", in.wrong(n, "must be a text: %s", what)
	}
	return s, nil
}

func (in arguments) callback(n int) (*scripting.Callback, error) {
	cb, ok := in.get(n).(*scripting.Callback)
	if !ok {
		return nil, in.wrong(n, "must be a function")
	}
	return cb, nil
}

// table decodes a table with names into the api type at out.
func (in arguments) table(n int, out any) error {
	fields, ok := in.get(n).(map[string]any)
	if !ok {
		return in.wrong(n, "must be a table with names, as in { title = \"x\" }")
	}
	if err := decode(fields, out); err != nil {
		return in.wrong(n, "%s", err)
	}
	return nil
}

func (in arguments) json(n int, value any) ([]byte, error) {
	b, err := toJSON(value)
	if err != nil {
		return nil, in.wrong(n, "%s", err)
	}
	return b, nil
}

// decode puts a script's table into the api type at out. The error is the end
// of a sentence about the table.
func decode(fields map[string]any, out any) error {
	if labels, ok := fields["labels"].(map[string]any); ok && len(labels) == 0 {
		fields["labels"] = []any{} // an empty table could be either
	}
	b, err := toJSON(fields)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var typeErr *json.UnmarshalTypeError
	switch err := dec.Decode(out); {
	case err == nil:
		return nil
	case errors.As(err, &typeErr) && typeErr.Field != "":
		return fmt.Errorf("has the wrong type of value in the field %q", typeErr.Field)
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return fmt.Errorf("can't have the field %s", strings.TrimPrefix(err.Error(), "json: unknown field "))
	}
	return errors.New("can't be understood")
}

func toJSON(value any) ([]byte, error) {
	b, err := json.Marshal(value)
	if err != nil {
		return nil, errors.New("has a number that is infinite or not a number")
	}
	if len(b) > maxInput {
		return nil, fmt.Errorf("is larger than %d MiB", maxInput>>20)
	}
	return b, nil
}

// deref is an optional field's value, or "" without one.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
