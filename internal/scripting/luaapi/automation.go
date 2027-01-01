package luaapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/MartinSimango/ticketer/internal/automation"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

var validRule = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ticketEvents are those about a ticket.
var ticketEvents = []api.EventType{api.TicketCreated, api.TicketUpdated, api.TicketMoved, api.TicketDeleted}

// NewForAutomations returns the API for a scripting.Manager of Automations: a
// function for rules, and what a condition can look up. Changing something is
// for the actions, so that the history shows it.
func NewForAutomations(svc Services, runner *automation.Runner) scripting.API {
	return func(p *scripting.Plugin) []scripting.Function {
		a := &pluginAPI{svc: svc, plugin: p}
		var file *automation.File // nil until it is needed
		return []scripting.Function{
			a.lasting("automation", func(_ context.Context, in arguments) (any, error) {
				rule, err := a.rule(in)
				if err != nil {
					return nil, err
				}
				if file == nil {
					if file, err = runner.NewFile(p); err != nil {
						return nil, err // it is too late
					}
				}
				if err := file.Add(rule); err != nil {
					return nil, scripting.Raise(err)
				}
				return nil, nil
			}),
			a.function("ticket.get", scripting.TicketsRead, a.getTicket),
			a.function("ticket.list", scripting.TicketsRead, a.listTickets),
			a.function("project.get", scripting.ProjectsRead, a.getProject),
			a.function("project.list", scripting.ProjectsRead, a.listProjects),
			a.function("column.list", scripting.ProjectsRead, a.listColumns),
		}
	}
}

// rule reads ticketer.automation{...}. What it needs a permission for is
// checked here, once: a version of the file never gets others.
func (a *pluginAPI) rule(in arguments) (r automation.Rule, err error) {
	fields, ok := in.get(1).(map[string]any)
	if !ok {
		return r, in.wrong(1, `must be a table, as in { name = "x", on = "ticket.created", run = "ticket.update", config = { assignee = "ada" } }`)
	}
	if r.Name, ok = fields["name"].(string); !ok || !validRule.MatchString(r.Name) {
		return r, scripting.Raise(errors.New("a rule needs a name, with up to 64 letters, digits, dots, dashes and underscores, that starts with a letter or digit"))
	}
	wrong := func(format string, args ...any) error {
		return scripting.Raise(fmt.Errorf("the rule %q: %w", r.Name, fmt.Errorf(format, args...)))
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		if !slices.Contains([]string{"name", "on", "when", "run", "config"}, key) {
			return r, wrong("there is no field %q, only name, on, when, run and config", key)
		}
	}

	on, _ := fields["on"].(string)
	r.On = api.EventType(on)
	permission, ok := eventPermissions[r.On]
	if !ok {
		return r, wrong("on is %q, and there is no such event; there are %v", on, events.Types)
	}
	if err := a.plugin.Require(permission); err != nil {
		return r, err
	}

	switch when := fields["when"].(type) {
	case nil:
	case *scripting.Callback:
		r.When = condition(when)
	case map[string]any:
		if r.Match, err = match(r.On, when); err != nil {
			return r, wrong("when: %w", err)
		}
	default:
		return r, wrong("when must be a table with names, or a function")
	}

	config, ok := fields["config"].(map[string]any)
	if !ok && fields["config"] != nil {
		return r, wrong("config must be a table with names")
	}
	if r.Action, ok = fields["run"].(string); !ok {
		return r, wrong(`run must be the name of an action, such as "ticket.update"`)
	}
	switch r.Action {
	case "ticket.move":
		err = a.ruleMoves(&r, config)
	case "ticket.update":
		err = a.ruleUpdates(&r, config)
	case "webhook.post":
		err = a.rulePosts(&r, config)
	default:
		err = a.ruleActs(&r, config)
	}
	var permissionErr *missingPermission
	switch {
	case errors.As(err, &permissionErr):
		return r, permissionErr.error
	case err != nil:
		return r, wrong("%w", err)
	}
	return r, nil
}

// missingPermission is an error that says all there is to say.
type missingPermission struct{ error }

func missing(err error) error {
	if err == nil {
		return nil
	}
	return &missingPermission{err}
}

// condition is a rule's function.
func condition(cb *scripting.Callback) func(context.Context, api.Event, bool) (bool, error) {
	return func(ctx context.Context, e api.Event, again bool) (bool, error) {
		call := cb.Call
		if again {
			call = cb.Retry
		}
		results, err := call(ctx, e)
		if err != nil {
			return false, fmt.Errorf("its condition failed: %w", err)
		}
		return len(results) > 0 && results[0] != nil && results[0] != false, nil
	}
}

// match reads a table of simple conditions. One that can't be met by any event
// of this type is a mistake.
func match(on api.EventType, when map[string]any) (m automation.Match, err error) {
	fields := map[string]struct {
		values *[]string
		events []api.EventType // nil for all
		valid  func(string) bool
	}{
		"project":  {&m.Project, nil, nil},
		"from":     {&m.From, []api.EventType{api.TicketMoved}, nil},
		"to":       {&m.To, []api.EventType{api.TicketMoved}, nil},
		"type":     {&m.Type, ticketEvents, service.ValidType},
		"priority": {&m.Priority, ticketEvents, service.ValidPriority},
		"effort":   {&m.Effort, ticketEvents, service.ValidEffort},
		"label": {&m.Label, ticketEvents, func(s string) bool {
			return slices.Equal(service.NormalizeLabels([]string{s}), []string{s})
		}},
	}
	for _, key := range slices.Sorted(maps.Keys(when)) {
		field, ok := fields[key]
		if !ok {
			return m, fmt.Errorf("there is no field %q, only %s. A function can look at everything", key, strings.Join(slices.Sorted(maps.Keys(fields)), ", "))
		}
		if field.events != nil && !slices.Contains(field.events, on) {
			return m, fmt.Errorf("%s only works with %v, and never with %s", key, field.events, on)
		}
		list, ok := when[key].([]any)
		if !ok {
			list = []any{when[key]}
		}
		for _, item := range list {
			value, ok := item.(string)
			if !ok {
				return m, fmt.Errorf("%s must be a text, or a list of texts of which one has to fit", key)
			}
			if value == "" || field.valid != nil && !field.valid(value) {
				return m, fmt.Errorf("%s can never be %q", key, value)
			}
			*field.values = append(*field.values, value)
		}
	}
	if len(m.From) > 0 && len(m.To) > 0 && len(slices.Compact(slices.Sorted(slices.Values(slices.Concat(m.From, m.To))))) == 1 {
		return m, errors.New("from and to are the same column, and moves inside a column never match")
	}
	return m, nil
}

// needsTicket refuses an action for events after which there is no ticket.
func needsTicket(r *automation.Rule, on []api.EventType) error {
	if !slices.Contains(on, r.On) {
		return fmt.Errorf("%s needs a ticket, so it works with %v, and not with %s", r.Action, on, r.On)
	}
	return nil
}

func (a *pluginAPI) ruleMoves(r *automation.Rule, config map[string]any) error {
	if err := needsTicket(r, ticketEvents[:3]); err != nil {
		return err
	}
	if err := missing(a.plugin.Require(scripting.TicketsWrite)); err != nil {
		return err
	}
	var to api.TicketMove
	if err := decode(config, &to); err != nil {
		return fmt.Errorf("config %w", err)
	}
	if to.Status == "" {
		return errors.New(`config needs the column to move to, as in { status = "done" }`)
	}
	if to.Position != nil && *to.Position < 0 {
		return errors.New("position can't be negative")
	}
	r.Status = to.Status
	r.Run = func(ctx context.Context, e api.Event, _ bool) (any, error) {
		_, err := a.svc.Tickets.Move(events.Reacting(ctx, a.plugin.Origin()), e.EntityId, to)
		return nil, a.outcome(ctx, err)
	}
	return nil
}

func (a *pluginAPI) ruleUpdates(r *automation.Rule, config map[string]any) error {
	if err := needsTicket(r, ticketEvents[:3]); err != nil {
		return err
	}
	if err := missing(a.plugin.Require(scripting.TicketsWrite)); err != nil {
		return err
	}
	var fields api.TicketUpdate
	if err := decode(config, &fields); err != nil {
		return fmt.Errorf("config %w", err)
	}
	switch {
	case fields == api.TicketUpdate{}:
		return errors.New(`config needs a field to change, as in { assignee = "ada" }`)
	case fields.Type != nil && !service.ValidType(string(*fields.Type)):
		return fmt.Errorf("there is no type %q", *fields.Type)
	case fields.Priority != nil && !service.ValidPriority(string(*fields.Priority)):
		return fmt.Errorf("there is no priority %q", *fields.Priority)
	case fields.Effort != nil && !service.ValidEffort(string(*fields.Effort)):
		return fmt.Errorf("there is no effort %q", *fields.Effort)
	}
	r.Status = deref(fields.Status)
	r.Run = func(ctx context.Context, e api.Event, _ bool) (any, error) {
		_, err := a.svc.Tickets.Update(events.Reacting(ctx, a.plugin.Origin()), e.EntityId, fields)
		return nil, a.outcome(ctx, err)
	}
	return nil
}

// outcome is the error of a service for the history. What a service refuses, it
// would refuse again.
func (a *pluginAPI) outcome(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return context.Cause(ctx)
	case errors.Is(err, events.ErrTooDeep):
		return events.Permanent(events.ErrTooDeep)
	}
	if message := explanation(err); message != "" {
		return events.Permanent(errors.New(message))
	}
	slog.Error("an action of an automation rule failed", "automation", a.plugin.Name(), "error", err)
	return errors.New("internal error")
}

func (a *pluginAPI) rulePosts(r *automation.Rule, config map[string]any) error {
	var to struct {
		URL string `json:"url"`
	}
	if err := decode(config, &to); err != nil {
		return fmt.Errorf("config %w", err)
	}
	if to.URL == "" {
		return errors.New(`config needs the address to send the event to, as in { url = "https://hooks.example.com/done" }`)
	}
	host, port, err := safehttp.HostPort(to.URL)
	if err != nil {
		return err
	}
	if err := missing(a.plugin.RequireNetwork(host, port)); err != nil {
		return err
	}
	if err := a.svc.HTTP.CheckURL(to.URL); err != nil {
		return err
	}
	r.Run = func(ctx context.Context, e api.Event, _ bool) (any, error) {
		body, err := toJSON(e)
		if err != nil {
			return nil, events.Permanent(fmt.Errorf("the event %w", err))
		}
		res, err := a.svc.send(ctx, to.URL, body)
		if err == nil {
			return map[string]any{"status": res.Status}, nil
		}
		// As for webhooks: an address isn't refused by chance, nor a request.
		_, blocked := errors.AsType[*safehttp.BlockedError](err)
		if blocked || res != nil && res.Status < 500 && res.Status != http.StatusRequestTimeout && res.Status != http.StatusTooManyRequests {
			return nil, events.Permanent(err)
		}
		return nil, err
	}
	return nil
}

// ruleActs is for an action of a plugin. The plugin may not be loaded yet, or
// have the action only later, so whether it exists is a question for later.
func (a *pluginAPI) ruleActs(r *automation.Rule, config map[string]any) error {
	if scripting.ReservedAction(r.Action) {
		return fmt.Errorf("there is no action %q; Ticketer has ticket.move, ticket.update and webhook.post", r.Action)
	}
	if err := scripting.CheckActionName(r.Action); err != nil {
		return err
	}
	if err := needsTicket(r, ticketEvents); err != nil {
		return err
	}
	if err := missing(a.plugin.Require(scripting.ActionPermission(r.Action))); err != nil {
		return err
	}
	if b, err := toJSON(config); err != nil {
		return fmt.Errorf("config %w", err)
	} else if len(b) > scripting.MaxActionConfig {
		return fmt.Errorf("config is larger than %d KiB", scripting.MaxActionConfig>>10)
	}
	name := r.Action
	r.Run = func(ctx context.Context, e api.Event, again bool) (any, error) {
		ticket, err := automation.Ticket(e)
		if err != nil {
			return nil, events.Permanent(err)
		}
		if e.Type != api.TicketDeleted { // it may have changed since
			now, err := a.svc.Tickets.Get(ctx, e.EntityId)
			if err != nil {
				return nil, a.outcome(ctx, err)
			}
			ticket = *now
		}
		action, err := a.svc.Actions.Find(name)
		if err != nil { // its plugin may be on its way
			if err := a.svc.Plugins.Settled(ctx); err != nil {
				return nil, err
			}
			if action, err = a.svc.Actions.Find(name); err != nil {
				return nil, fmt.Errorf("no running plugin has the action %q", name)
			}
		}
		run := action.Run
		if again {
			run = action.Retry
		}
		result, err := run(ctx, ticket, config)
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	return nil
}
