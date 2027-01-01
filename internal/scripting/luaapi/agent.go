package luaapi

import (
	"context"

	"github.com/MartinSimango/ticketer/internal/agents"
)

// eventKey is for the id of the event that a handler is called for.
type eventKey struct{}

// startAgent asks for an agent. It returns at once, and how the start went goes
// to the user: that can name folders, which a plugin may not know.
func (a *pluginAPI) startAgent(ctx context.Context, in arguments) (any, error) {
	var r agents.Request
	if err := in.table(1, &r); err != nil {
		return nil, err
	}
	if err := r.Check(); err != nil {
		return nil, in.wrong(1, "%s", err)
	}
	run, err := a.svc.Agents.Request(ctx, a.cause(ctx), r)
	if err != nil {
		return nil, a.explain(ctx, in, err)
	}
	return map[string]any{"id": run.Id, "ticket": run.Ticket}, nil
}

// resumeAgent lets the last agent that the plugin started on a ticket go on. It
// returns false if there was none.
func (a *pluginAPI) resumeAgent(ctx context.Context, in arguments) (any, error) {
	id, err := in.text(1, "a ticket's id")
	if err != nil {
		return nil, err
	}
	run, err := a.svc.Agents.Resume(ctx, a.cause(ctx), id)
	if err != nil {
		return nil, a.explain(ctx, in, err)
	}
	if run == nil {
		return false, nil
	}
	return map[string]any{"id": run.Id, "ticket": run.Ticket}, nil
}

func (a *pluginAPI) cause(ctx context.Context) agents.Cause {
	event, _ := ctx.Value(eventKey{}).(string)
	return agents.Cause{Origin: a.plugin.Origin(), Event: event}
}
