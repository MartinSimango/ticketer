package scripting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

const (
	// maxActions is per plugin.
	maxActions = 50
	// maxActionResult is the size limit of a result as JSON, in bytes.
	maxActionResult = 64 << 10
	// MaxActionConfig is that of a config.
	MaxActionConfig = 64 << 10
)

var validAction = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)*$`)

// reservedActions are the beginnings of names that are kept for actions of
// Ticketer's own.
var reservedActions = []string{"ticketer.", "ticket.", "project.", "column.", "webhook."}

// ReservedAction reports whether a name can only be that of an action of
// Ticketer's own.
func ReservedAction(name string) bool {
	return slices.ContainsFunc(reservedActions, func(prefix string) bool { return strings.HasPrefix(name, prefix) })
}

// CheckActionName returns why a plugin's action can't have a name, or nil.
func CheckActionName(name string) error {
	switch {
	case len(name) > 64 || !validAction.MatchString(name):
		return errors.New(`an action's name has up to 64 lower case letters, digits, dashes and underscores, with dots between its parts, as in "github.create_branch"`)
	case ReservedAction(name):
		return fmt.Errorf("the name %q can't be used: names that start with %s are Ticketer's own", name, strings.Join(reservedActions, " "))
	}
	return nil
}

// ErrNoAction means that no running plugin has an action with that name.
var ErrNoAction = errors.New("there is no such action")

// ActionError is a failure of the action itself. The message is the plugin
// author's, and may hold ticket contents: it is for whoever ran the action, not
// for the log.
type ActionError struct{ Message string }

func (e *ActionError) Error() string { return e.Message }

// Action is something that a plugin offers to do with a ticket.
type Action struct {
	Name     string
	Plugin   string
	callback *Callback
}

// Actions are the actions of all running plugins. Each name belongs to one
// plugin at a time. The zero value has none.
type Actions struct {
	mu     sync.Mutex
	byName map[string]*Action
}

// Register offers fn as an action for as long as this version of the plugin
// runs. It is for a Function, while the script loads. The plugin is only loaded
// if no other running plugin has the name.
func (a *Actions) Register(p *Plugin, name string, fn *Callback) error {
	if err := p.Require(TicketsRead); err != nil {
		return err // the action gets a ticket
	}
	if err := CheckActionName(name); err != nil {
		return Raise(err)
	}
	switch {
	case p.actions[name]:
		return Raise(fmt.Errorf("the plugin has two actions with the name %q", name))
	case len(p.actions) == maxActions:
		return Raise(fmt.Errorf("a plugin can have at most %d actions", maxActions))
	}
	action := &Action{Name: name, Plugin: p.name, callback: fn}
	ready := func() error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if other := a.byName[name]; other != nil && other.Plugin != p.name {
			return fmt.Errorf("the plugin %q already has an action with the name %q", other.Plugin, name)
		}
		return nil
	}
	start := func(context.Context) error {
		if err := ready(); err != nil {
			return err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.byName == nil {
			a.byName = map[string]*Action{}
		}
		a.byName[name] = action
		return nil
	}
	stop := func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.byName[name] == action {
			delete(a.byName, name)
		}
	}
	if err := p.whileRunning(ready, start, stop); err != nil {
		return err
	}
	if p.actions == nil {
		p.actions = map[string]bool{}
	}
	p.actions[name] = true
	return nil
}

// List returns the actions there are now, by name.
func (a *Actions) List() []Action {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Action, 0, len(a.byName))
	for _, name := range slices.Sorted(maps.Keys(a.byName)) {
		out = append(out, *a.byName[name])
	}
	return out
}

// Find returns the action with a name, or ErrNoAction.
func (a *Actions) Find(name string) (Action, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if found := a.byName[name]; found != nil {
		return *found, nil
	}
	return Action{}, ErrNoAction
}

// Run calls the action with a ticket and a config, which may be nil, and
// returns its result as JSON. See Callback.Call about ctx: it says who or what
// the action is a reaction to.
//
// The error is ErrStopped, ErrBusy, that of ctx, or an *ActionError. The
// action fails if its function throws an error, or returns nil and a message.
// Only the first counts as a failure of the plugin.
func (a Action) Run(ctx context.Context, ticket api.Ticket, config map[string]any) (json.RawMessage, error) {
	return a.run(ctx, false, ticket, config)
}

// Retry is Run for something that has failed before. See Callback.Retry.
func (a Action) Retry(ctx context.Context, ticket api.Ticket, config map[string]any) (json.RawMessage, error) {
	return a.run(ctx, true, ticket, config)
}

func (a Action) run(ctx context.Context, again bool, ticket api.Ticket, config map[string]any) (json.RawMessage, error) {
	if config == nil {
		config = map[string]any{}
	}
	results, err := a.callback.call(ctx, again, []any{ticket, config})
	switch {
	case errors.Is(err, ErrStopped) || errors.Is(err, ErrBusy):
		return nil, err
	case err != nil && ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case err != nil:
		return nil, &ActionError{err.Error()}
	}
	results = append(results, nil, nil)
	if message, ok := results[1].(string); ok && results[0] == nil {
		return nil, &ActionError{message}
	}
	if _, ok := results[0].(*luavm.Callback); ok {
		return nil, &ActionError{"it ran, but it returned a function, which can't be a result"}
	}
	b, err := json.Marshal(results[0])
	if err != nil {
		return nil, &ActionError{"it ran, but its result has a number that is infinite or not a number"}
	}
	if len(b) > maxActionResult {
		return nil, &ActionError{fmt.Sprintf("it ran, but its result is larger than %d KiB", maxActionResult>>10)}
	}
	return b, nil
}
