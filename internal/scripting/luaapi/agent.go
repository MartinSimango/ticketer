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
	event, _ := ctx.Value(eventKey{}).(string)
	run, err := a.svc.Agents.Request(ctx, agents.Cause{Origin: a.plugin.Origin(), Event: event}, r)
	if err != nil {
		return nil, a.explain(ctx, in, err)
	}
	return map[string]any{"id": run.Id, "ticket": run.Ticket}, nil
}
