package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/MartinSimango/ticketer/internal/automation"
	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	defaultRunLimit = 100
	maxRunLimit     = 500
)

// AutomationService manages the files with automation rules, and shows what the
// rules did. Like PluginService, it is for people only, so MCP must never have
// it.
type AutomationService struct {
	store    *storage.Store
	files    *scripting.Manager
	runner   *automation.Runner
	actions  *scripting.Actions
	plugins  *scripting.Manager
	projects *ProjectService
	columns  *ColumnService
}

// NewAutomationService builds an AutomationService. files are what runner runs
// the rules of, and plugins are those that register the actions.
func NewAutomationService(store *storage.Store, files *scripting.Manager, runner *automation.Runner, actions *scripting.Actions, plugins *scripting.Manager) *AutomationService {
	return &AutomationService{
		store: store, files: files, runner: runner, actions: actions, plugins: plugins,
		projects: NewProjectService(store), columns: NewColumnService(store),
	}
}

// List returns every automation, by name.
func (s *AutomationService) List(ctx context.Context) ([]api.Automation, error) {
	list, err := s.files.List()
	if err != nil {
		return nil, automationError("", err)
	}
	out := make([]api.Automation, len(list))
	for i, status := range list {
		a, err := s.toAutomation(ctx, status)
		if err != nil {
			return nil, err
		}
		out[i] = *a
	}
	return out, nil
}

// Get returns an automation.
func (s *AutomationService) Get(ctx context.Context, name string) (*api.Automation, error) {
	return s.one(ctx, name)(s.files.Get(name))
}

// Enable grants an automation the permissions that the user was shown, and loads
// it. If it asks for others, nothing changes.
func (s *AutomationService) Enable(ctx context.Context, name string, in api.PluginEnable) (*api.Automation, error) {
	if err := checkPermissions(scripting.Automations, in.Permissions); err != nil {
		return nil, err
	}
	return s.loaded(ctx, name)(s.files.Enable(ctx, name, in.Permissions))
}

// Disable stops an automation until it is enabled again.
func (s *AutomationService) Disable(ctx context.Context, name string) (*api.Automation, error) {
	if err := s.files.Disable(ctx, name); err != nil {
		return nil, automationError(name, err)
	}
	status, err := s.files.Get(name)
	if errors.Is(err, scripting.ErrNotFound) { // its file is gone
		status, err = scripting.Status{Name: name, State: scripting.StateDisabled}, nil
	}
	return s.one(ctx, name)(status, err)
}

// Reload loads an automation again, as its file is now.
func (s *AutomationService) Reload(ctx context.Context, name string) (*api.Automation, error) {
	return s.loaded(ctx, name)(s.files.ReloadPlugin(ctx, name))
}

// ReloadAll loads all automations again, and returns them.
func (s *AutomationService) ReloadAll(ctx context.Context) ([]api.Automation, error) {
	if err := s.files.Reload(ctx); err != nil {
		return nil, automationError("", err)
	}
	if err := s.plugins.Settled(ctx); err != nil {
		return nil, automationError("", err)
	}
	return s.List(ctx)
}

// LogProblems logs which rules can't work, once everything is loaded.
func (s *AutomationService) LogProblems(ctx context.Context) {
	if s.plugins.Settled(ctx) != nil || s.files.Settled(ctx) != nil {
		return // stopping
	}
	list, err := s.List(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("can't check the automation rules", "error", err)
		}
		return
	}
	for _, a := range list {
		for _, r := range a.Rules {
			if r.Problem != nil {
				slog.Warn("an automation rule can't work; ticketer automation list says why", "automation", a.Name, "rule", r.Name)
			}
		}
	}
}

// RunFilter picks runs. Empty fields match everything.
type RunFilter struct {
	Automation string
	Rule       string
	Status     api.AutomationRunStatus
	Before     string // run id
	Limit      *int   // 100 if nil, at most 500
}

// Runs returns the runs that match, newest first.
func (s *AutomationService) Runs(ctx context.Context, f RunFilter) ([]api.AutomationRun, error) {
	var invalid []FieldError
	var before any
	if f.Before != "" {
		n, err := strconv.ParseInt(f.Before, 10, 64)
		if err != nil {
			invalid = append(invalid, FieldError{"before", fmt.Sprintf("Invalid before: %q (use a run's id)", f.Before)})
		}
		before = n
	}
	statuses := []api.AutomationRunStatus{"", api.RunRunning, api.RunRetrying, api.RunSucceeded, api.RunFailed, api.RunCancelled}
	if !slices.Contains(statuses, f.Status) {
		invalid = append(invalid, FieldError{"status", fmt.Sprintf("Invalid status: %q (use running, retrying, succeeded, failed or cancelled)", f.Status)})
	}
	limit := defaultRunLimit
	if f.Limit != nil {
		limit = *f.Limit
	}
	if limit < 1 || limit > maxRunLimit {
		invalid = append(invalid, FieldError{"limit", fmt.Sprintf("limit must be between 1 and %d", maxRunLimit)})
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}
	rows, err := s.store.ListAutomationRuns(ctx, db.ListAutomationRunsParams{
		Automation: optional(f.Automation), Rule: optional(f.Rule), Status: optional(string(f.Status)), Before: before, Max: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]api.AutomationRun, len(rows))
	for i, r := range rows {
		out[i] = toRun(r)
	}
	return out, nil
}

func toRun(r db.AutomationRun) api.AutomationRun {
	out := api.AutomationRun{
		Id: strconv.FormatInt(r.ID, 10), Automation: r.Automation, Rule: r.Rule, Action: r.Action,
		EventId: strconv.FormatInt(r.EventID, 10), EventType: api.EventType(r.EventType), EntityId: r.EntityID,
		Status: api.AutomationRunStatus(r.Status), Attempts: int(r.Attempts), CreatedAt: r.CreatedAt, LastAttemptAt: r.LastAttemptAt,
	}
	if r.DurationMs != nil {
		out.DurationMs = new(int(*r.DurationMs))
	}
	if r.Result != "" {
		out.Result = &r.Result
	}
	if r.Error != "" {
		out.Error = &r.Error
	}
	return out
}

func (s *AutomationService) toAutomation(ctx context.Context, status scripting.Status) (*api.Automation, error) {
	p := toPlugin(status)
	out := &api.Automation{
		Name: p.Name, File: p.File, State: p.State, Permissions: p.Permissions, Granted: p.Granted,
		Error: p.Error, ErrorAt: p.ErrorAt, Rules: []api.AutomationRule{},
	}
	if status.State != scripting.StateRunning {
		return out, nil
	}
	for _, r := range s.runner.Rules(status.Name) {
		problem, err := s.problem(ctx, r)
		if err != nil {
			return nil, err
		}
		rule := api.AutomationRule{Name: r.Name, On: r.On, Run: r.Action}
		if problem != "" {
			rule.Problem = &problem
		}
		out.Rules = append(out.Rules, rule)
	}
	return out, nil
}

// problem says which things that a rule names don't exist now. Actions, projects
// and columns come and go, so that is no reason not to load it.
func (s *AutomationService) problem(ctx context.Context, r automation.Rule) (string, error) {
	var problems []string
	if _, err := s.actions.Find(r.Action); err != nil && !scripting.ReservedAction(r.Action) && !s.plugins.Changing() {
		problems = append(problems, fmt.Sprintf("no running plugin has the action %q", r.Action))
	}
	var projects []string
	for _, key := range r.Match.Project {
		p, err := s.projects.Get(ctx, key)
		if err == nil && strings.EqualFold(p.Key, key) { // and not its id
			projects = append(projects, p.Key)
		} else if err == nil || isRefusal(err) {
			problems = append(problems, fmt.Sprintf("there is no project with the key %q", key))
		} else {
			return "", err
		}
	}
	column := func(slug string, everywhere bool) error {
		if len(r.Match.Project) == 0 {
			err := s.columns.CheckStatus(ctx, "", slug)
			if isRefusal(err) {
				problems = append(problems, fmt.Sprintf("no project has the column %q", slug))
				err = nil
			}
			return err
		}
		var without []string
		for _, p := range projects {
			err := s.columns.CheckStatus(ctx, p, slug)
			if isRefusal(err) {
				without = append(without, p)
			} else if err != nil {
				return err
			}
		}
		if len(without) > 0 && (everywhere || len(without) == len(projects)) {
			problems = append(problems, fmt.Sprintf("%s has no column %q", strings.Join(without, ", "), slug))
		}
		return nil
	}
	for _, slug := range slices.Concat(r.Match.From, r.Match.To) {
		if err := column(slug, false); err != nil {
			return "", err
		}
	}
	if r.Status != "" {
		if err := column(r.Status, true); err != nil {
			return "", err
		}
	}
	return strings.Join(problems, "; "), nil
}

// isRefusal reports whether a service refused what it was asked, and nothing
// went wrong.
func isRefusal(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code != CodeInternal
}

func (s *AutomationService) one(ctx context.Context, name string) func(scripting.Status, error) (*api.Automation, error) {
	return func(status scripting.Status, err error) (*api.Automation, error) {
		if err != nil {
			return nil, automationError(name, err)
		}
		return s.toAutomation(ctx, status)
	}
}

// loaded is one for after loading it. The user wants to know what is wrong with
// the rules, so it waits for plugins that are being loaded too.
func (s *AutomationService) loaded(ctx context.Context, name string) func(scripting.Status, error) (*api.Automation, error) {
	return func(status scripting.Status, err error) (*api.Automation, error) {
		if err == nil {
			err = s.plugins.Settled(ctx)
		}
		return s.one(ctx, name)(status, err)
	}
}

func automationError(name string, err error) error {
	if errors.Is(err, scripting.ErrNotFound) {
		return NewError(CodeNotFound, "Automation not found: "+name, err)
	}
	return pluginError(name, err)
}
