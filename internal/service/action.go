package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

const (
	// maxActionConfig is the size limit of an action's config, in bytes of JSON.
	maxActionConfig = 64 << 10
	// actionTimeout includes the time that an action waits for others of the
	// plugin. It is less than clients wait for an answer.
	actionTimeout = 25 * time.Second
)

// ActionService runs the actions that plugins offer. A plugin does no more in
// an action than what the user granted it, whoever runs it.
type ActionService struct {
	actions *scripting.Actions
	plugins *scripting.Manager
	tickets *TicketService
}

// NewActionService builds an ActionService. plugins are those that register
// the actions.
func NewActionService(actions *scripting.Actions, plugins *scripting.Manager, tickets *TicketService) *ActionService {
	return &ActionService{actions: actions, plugins: plugins, tickets: tickets}
}

// List returns the actions of the running plugins, by name.
func (s *ActionService) List() []api.Action {
	list := s.actions.List()
	out := make([]api.Action, len(list))
	for i, a := range list {
		out[i] = api.Action{Name: a.Name, Plugin: a.Plugin}
	}
	return out
}

// Run runs an action on a ticket and waits for it. What the action changes is a
// reaction to what ctx stands for, by default a person or agent.
func (s *ActionService) Run(ctx context.Context, name string, in api.ActionRun) (*api.ActionResult, error) {
	var config map[string]any
	if in.Config != nil {
		config = *in.Config
		if b, err := json.Marshal(config); err != nil || len(b) > maxActionConfig {
			return nil, NewValidationError(FieldError{"config", fmt.Sprintf("config is larger than %d KiB", maxActionConfig>>10)})
		}
	}
	action, err := s.find(name)
	if err != nil {
		return nil, err
	}
	ticket, err := s.tickets.Get(ctx, in.Ticket)
	if err != nil {
		return nil, err
	}

	errSlow := NewError(CodeUnavailable, fmt.Sprintf("The plugin %q is too busy: the action %s didn't end within %s, and may have done a part of its work", action.Plugin, name, actionTimeout), nil)
	ctx, cancel := context.WithTimeoutCause(ctx, actionTimeout, errSlow)
	defer cancel()
	result, err := action.Run(ctx, *ticket, config)
	var failed *scripting.ActionError
	switch {
	case errors.As(err, &failed):
		return nil, NewError(CodeScriptFailed, fmt.Sprintf("The action %s failed: %s", name, failed.Message), nil)
	case errors.Is(err, scripting.ErrBusy):
		return nil, NewError(CodeUnavailable, fmt.Sprintf("The plugin %q is too busy to run the action %s now. Try again", action.Plugin, name), err)
	case errors.Is(err, scripting.ErrStopped):
		return nil, NewError(CodeUnavailable, fmt.Sprintf("The plugin %q was stopped or reloaded before the action %s ended, which may have done a part of its work", action.Plugin, name), err)
	case err != nil:
		return nil, err
	}
	return &api.ActionResult{Action: name, Plugin: action.Plugin, Ticket: ticket.Id, Result: result}, nil
}

// find finds an action. While its plugin is being reloaded, it isn't there.
func (s *ActionService) find(name string) (scripting.Action, error) {
	action, err := s.actions.Find(name)
	if err == nil {
		return action, nil
	}
	if s.plugins.Changing() {
		return action, NewError(CodeUnavailable, "Plugins are being loaded, and none has the action "+name+" yet. Try again", err)
	}
	if action, err = s.actions.Find(name); err != nil { // it may have come back in between
		return action, NewError(CodeNotFound, "Action not found: "+name, err)
	}
	return action, nil
}
