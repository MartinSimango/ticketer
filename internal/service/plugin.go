package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	defaultScriptName = "script.lua"
	maxScriptName     = 100
)

// PluginService manages the user's plugins, and runs scripts. What it does is
// for people only: with it, an agent could give itself permissions. So MCP must
// never have it. Like webhooks, plugins are configuration, and changes to them
// make no events.
type PluginService struct {
	plugins *scripting.Manager
}

// NewPluginService builds a PluginService.
func NewPluginService(plugins *scripting.Manager) *PluginService {
	return &PluginService{plugins: plugins}
}

// List returns every plugin, by name.
func (s *PluginService) List() ([]api.Plugin, error) {
	list, err := s.plugins.List()
	if err != nil {
		return nil, pluginError("", err)
	}
	out := make([]api.Plugin, len(list))
	for i, p := range list {
		out[i] = toPlugin(p)
	}
	return out, nil
}

// Get returns a plugin.
func (s *PluginService) Get(name string) (*api.Plugin, error) {
	return onePlugin(name)(s.plugins.Get(name))
}

// Enable grants a plugin the permissions that the user was shown, and loads it.
// If it asks for others, nothing changes.
func (s *PluginService) Enable(ctx context.Context, name string, in api.PluginEnable) (*api.Plugin, error) {
	if err := checkPermissions(scripting.Plugins, in.Permissions); err != nil {
		return nil, err
	}
	return onePlugin(name)(s.plugins.Enable(ctx, name, in.Permissions))
}

// Disable stops a plugin until it is enabled again.
func (s *PluginService) Disable(ctx context.Context, name string) (*api.Plugin, error) {
	if err := s.plugins.Disable(ctx, name); err != nil {
		return nil, pluginError(name, err)
	}
	p, err := s.plugins.Get(name)
	if errors.Is(err, scripting.ErrNotFound) { // its file is gone
		p, err = scripting.Status{Name: name, State: scripting.StateDisabled}, nil
	}
	return onePlugin(name)(p, err)
}

// Reload loads a plugin again, as its file is now.
func (s *PluginService) Reload(ctx context.Context, name string) (*api.Plugin, error) {
	return onePlugin(name)(s.plugins.ReloadPlugin(ctx, name))
}

// ReloadAll loads all plugins again, and returns them.
func (s *PluginService) ReloadAll(ctx context.Context) ([]api.Plugin, error) {
	if err := s.plugins.Reload(ctx); err != nil {
		return nil, pluginError("", err)
	}
	return s.List()
}

// Run runs a script once. That the script failed is not an error: see the
// result. Neither the script nor what it logged is written to the log.
func (s *PluginService) Run(ctx context.Context, in api.ScriptRun) (*api.ScriptResult, error) {
	name := defaultScriptName
	if in.Name != nil && *in.Name != "" {
		name = *in.Name
	}
	var invalid []FieldError
	if len(in.Source) > scripting.MaxScript {
		invalid = append(invalid, FieldError{"source", fmt.Sprintf("the script is larger than %d KiB", scripting.MaxScript>>10)})
	}
	if utf8.RuneCountInString(name) > maxScriptName || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		invalid = append(invalid, FieldError{"name", fmt.Sprintf("name must be up to %d characters that can be printed", maxScriptName)})
	}
	var permissions []string
	if in.Permissions != nil {
		var err error
		if permissions, err = scripting.Plugins.NormalizePermissions(*in.Permissions); err != nil {
			invalid = append(invalid, FieldError{"permissions", err.Error()})
		}
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}

	began := time.Now()
	messages, dropped, failure, err := s.plugins.Run(ctx, scripting.Script{File: name, Source: []byte(in.Source), Permissions: permissions})
	if err != nil {
		return nil, pluginError("", err)
	}
	slog.InfoContext(ctx, "ran a script", "permissions", permissions, "failed", failure != nil, "duration", time.Since(began).String())
	out := &api.ScriptResult{Log: make([]api.ScriptMessage, len(messages)), Dropped: dropped}
	for i, m := range messages {
		out.Log[i] = api.ScriptMessage{Level: toLogLevel(m.Level), Message: m.Text}
	}
	if failure != nil {
		out.Error = new(failure.Error())
	}
	return out, nil
}

func toLogLevel(l slog.Level) api.ScriptMessageLevel {
	switch {
	case l >= slog.LevelError:
		return api.LogError
	case l >= slog.LevelWarn:
		return api.LogWarn
	}
	return api.LogInfo
}

// checkPermissions checks what a person wants to grant.
func checkPermissions(kind scripting.Kind, permissions []string) error {
	if permissions == nil {
		return NewValidationError(FieldError{"permissions", "permissions is required: name all that it asks for"})
	}
	if _, err := kind.NormalizePermissions(permissions); err != nil {
		return NewValidationError(FieldError{"permissions", err.Error()})
	}
	return nil
}

func toPlugin(p scripting.Status) api.Plugin {
	out := api.Plugin{
		Name: p.Name, Description: p.Description, File: p.File, BuiltIn: p.BuiltIn, State: api.PluginState(p.State),
		Permissions: append([]string{}, p.Permissions...), Granted: append([]string{}, p.Granted...),
	}
	if p.Error != "" {
		out.Error = &p.Error
	}
	if p.Error != "" && !p.ErrorAt.IsZero() {
		out.ErrorAt = new(storage.FormatTime(p.ErrorAt))
	}
	return out
}

func onePlugin(name string) func(scripting.Status, error) (*api.Plugin, error) {
	return func(p scripting.Status, err error) (*api.Plugin, error) {
		if err != nil {
			return nil, pluginError(name, err)
		}
		return new(toPlugin(p)), nil
	}
}

// pluginError makes an error of package scripting one for the user.
func pluginError(name string, err error) error {
	var (
		changed *scripting.PermissionsChangedError
		file    *scripting.FileError
	)
	switch {
	case errors.Is(err, scripting.ErrNotFound):
		return NewError(CodeNotFound, "Plugin not found: "+name, err)
	case errors.As(err, &changed) || errors.As(err, &file):
		return NewError(CodeConflict, err.Error(), err)
	case errors.Is(err, scripting.ErrTooManyScripts) || errors.Is(err, scripting.ErrStopping):
		return NewError(CodeUnavailable, err.Error(), err)
	}
	return err
}
