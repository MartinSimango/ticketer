package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	// maxRules is per file.
	maxRules = 100
	// keepRuns is how many finished runs of each automation the history holds.
	// The spec mentions it.
	keepRuns = 500
	// runTimeout is for one attempt at an action. A plugin's own limit is
	// shorter, but the action may have to wait for other calls to it.
	runTimeout = 25 * time.Second
	// The size limits of what the history keeps, in bytes.
	maxResult = 1 << 10
	maxError  = 2 << 10
)

// errRun is what the event log gets to know: the history has the rest, which may
// hold ticket contents.
var errRun = errors.New("a rule failed; ticketer automation history says why")

// Runner runs the rules of all files, and keeps the history.
type Runner struct {
	store      *storage.Store
	dispatcher *events.Dispatcher

	mu    sync.Mutex
	files map[string]*File // those that run, by name
}

// NewRunner builds a Runner. It must exist before the dispatcher starts, which
// also has it delete old runs.
func NewRunner(store *storage.Store, dispatcher *events.Dispatcher) *Runner {
	r := &Runner{store: store, dispatcher: dispatcher, files: map[string]*File{}}
	dispatcher.OnPrune(r.prune)
	return r
}

// Rules returns the rules of a file, if it runs.
func (r *Runner) Rules(name string) []Rule {
	r.mu.Lock()
	defer r.mu.Unlock()
	if f := r.files[name]; f != nil {
		return f.rules
	}
	return nil
}

// Forget ends what a file that doesn't run any more has left to do. If it runs
// again, it starts with what happens after that. It is for scripting.Options.
func (r *Runner) Forget(ctx context.Context, name string) error {
	if err := r.store.Tx(ctx, func(q *storage.Queries) error {
		return q.CancelAutomationRuns(ctx, db.CancelAutomationRunsParams{
			Automation: name, Reason: "the automation was disabled or removed before this was done",
		})
	}); err != nil {
		return fmt.Errorf("cancelling the runs of the automation %q: %w", name, err)
	}
	return r.dispatcher.Forget(ctx, scripting.Automations.Origin(name))
}

func (r *Runner) prune(ctx context.Context, before string) {
	var n int64
	err := r.store.Tx(ctx, func(q *storage.Queries) (err error) {
		n, err = q.DeleteOldAutomationRuns(ctx, before)
		return err
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("can't delete old automation runs", "error", err)
	}
	if n > 0 {
		slog.Info("deleted old automation runs", "count", n)
	}
}

// File is one loaded version of a file with rules. It is an event consumer.
type File struct {
	runner *Runner
	script *scripting.Plugin
	rules  []Rule // set while the script loads
	loaded bool

	// delivering holds a token during a delivery. Unlike with a mutex, waiting
	// for it lets the time in a test's bubble go on.
	delivering chan struct{}
	stopping   chan struct{} // closed to start no more actions
}

// NewFile returns a File without rules, which runs while the script does. Use
// it while the script loads.
func (r *Runner) NewFile(script *scripting.Plugin) (*File, error) {
	f := &File{runner: r, script: script, delivering: make(chan struct{}, 1), stopping: make(chan struct{})}
	return f, script.WhileRunning(f.start, f.stop)
}

// Add adds a rule. Use it only while the script loads.
func (f *File) Add(rule Rule) error {
	if f.loaded {
		return errors.New("rules can only be added while the file is loaded, not later in a function")
	}
	if f.rule(rule.Name) != nil {
		return fmt.Errorf("there are two rules with the name %q", rule.Name)
	}
	if len(f.rules) == maxRules {
		return fmt.Errorf("a file can have at most %d rules", maxRules)
	}
	f.rules = append(f.rules, rule)
	return nil
}

func (f *File) rule(name string) *Rule {
	i := slices.IndexFunc(f.rules, func(r Rule) bool { return r.Name == name })
	if i < 0 {
		return nil
	}
	return &f.rules[i]
}

func (f *File) start(ctx context.Context) error {
	f.loaded = true
	if err := f.runner.dispatcher.Add(ctx, f); err != nil {
		return err
	}
	f.runner.mu.Lock()
	defer f.runner.mu.Unlock()
	f.runner.files[f.script.Name()] = f
	return nil
}

// stop lets the action in progress end, unless the file was disabled. What is
// left comes again.
func (f *File) stop() {
	close(f.stopping)
	select {
	case f.delivering <- struct{}{}: // and keep it
	case <-f.script.Cancelled():
	}
	f.runner.dispatcher.Remove(f.Name())
	f.runner.mu.Lock()
	defer f.runner.mu.Unlock()
	delete(f.runner.files, f.script.Name())
}

// Name implements events.Consumer. It is also in the queries that delete runs.
func (f *File) Name() string { return f.script.Origin() }

// Handle implements events.Consumer.
func (f *File) Handle(ctx context.Context, e api.Event) error {
	err := f.deliver(ctx, e)
	if errors.Is(err, scripting.ErrStopped) {
		<-ctx.Done() // the consumer is about to be removed; the event comes again
	}
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// deliver runs the rules that an event is for. If one has to be tried again, the
// error says so. Then the event comes again, and only what isn't done is run.
func (f *File) deliver(ctx context.Context, e api.Event) error {
	select {
	case f.delivering <- struct{}{}:
		defer func() { <-f.delivering }()
	case <-ctx.Done():
		return ctx.Err()
	}
	id, err := strconv.ParseInt(e.Id, 10, 64)
	if err != nil {
		return events.Permanent(err)
	}
	ctx = events.WithOrigin(ctx, e.Origin, e.Depth) // that is what the rules react to
	runs, err := f.runner.store.ListEventRuns(ctx, db.ListEventRunsParams{Automation: f.script.Name(), EventID: id})
	if err != nil {
		return fmt.Errorf("reading the automation runs: %w", err)
	}
	first := len(runs) == 0
	if first {
		if runs, err = f.begin(ctx, id, e); err != nil {
			return err
		}
	}
	again := false
	for _, run := range runs {
		if first && run.Status == string(api.RunRetrying) { // its condition has just failed
			again = true
			continue
		}
		if run.Status != string(api.RunRunning) && run.Status != string(api.RunRetrying) {
			continue
		}
		if f.ending() {
			return scripting.ErrStopped
		}
		if err := f.attempt(ctx, e, &run, !first); err != nil {
			return err
		}
		again = again || run.Status == string(api.RunRetrying)
	}
	if again {
		return errRun
	}
	return nil
}

// ending reports whether the file is being stopped, or will be because the
// script failed too often.
func (f *File) ending() bool {
	select {
	case <-f.stopping:
		return true
	default:
		return f.script.Retired()
	}
}

// begin finds the rules that an event is for, and stores a run for each. So if
// the event comes again, it isn't for other rules, such as one that was renamed.
func (f *File) begin(ctx context.Context, id int64, e api.Event) ([]db.AutomationRun, error) {
	var runs []db.AutomationRun
	for _, rule := range f.rules {
		if rule.On != e.Type {
			continue
		}
		began := time.Now()
		ok, err := rule.holds(ctx, e, false)
		if stopped(ctx, err) {
			return nil, err
		}
		if err == nil && !ok {
			continue
		}
		run := db.AutomationRun{
			Automation: f.script.Name(), Rule: rule.Name, Action: rule.Action, EventID: id, EventType: string(e.Type), EntityID: e.EntityId,
			Status: string(api.RunRunning), CreatedAt: storage.FormatTime(began),
		}
		if err != nil {
			ended(ctx, &run, began, nil, err)
		}
		runs = append(runs, run)
	}
	if len(runs) == 0 {
		return nil, nil
	}
	err := f.runner.store.Tx(ctx, func(q *storage.Queries) error {
		for i, r := range runs {
			var err error
			if runs[i], err = q.CreateAutomationRun(ctx, db.CreateAutomationRunParams{
				Automation: r.Automation, Rule: r.Rule, Action: r.Action, EventID: r.EventID, EventType: r.EventType, EntityID: r.EntityID,
				Status: r.Status, Attempts: r.Attempts, CreatedAt: r.CreatedAt, LastAttemptAt: r.LastAttemptAt, DurationMs: r.DurationMs, Error: r.Error,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("storing the automation runs: %w", err)
	}
	for _, run := range runs {
		if run.Status != string(api.RunRunning) {
			logRun(run)
		}
	}
	return runs, nil
}

// attempt runs a rule as it is now, and stores the result in run and the
// database. check says that some time went by since its conditions were checked.
// If the action was interrupted, there is no result, and it runs again.
func (f *File) attempt(ctx context.Context, e api.Event, run *db.AutomationRun, check bool) error {
	began := time.Now()
	rule := f.rule(run.Rule)
	if rule == nil || rule.On != e.Type {
		return f.cancel(ctx, run, "the rule was changed or removed before this was done")
	}
	again := run.Attempts > 0
	if check {
		ok, err := rule.holds(ctx, e, again)
		if stopped(ctx, err) {
			return err
		}
		if err != nil {
			ended(ctx, run, began, nil, err)
			return f.save(ctx, run)
		}
		if !ok {
			return f.cancel(ctx, run, "the rule's condition was no longer met")
		}
	}
	run.Action = rule.Action
	limited, cancel := context.WithTimeoutCause(ctx, runTimeout, fmt.Errorf("it took longer than %s, and may have done a part of its work", runTimeout))
	defer cancel()
	result, err := rule.Run(limited, e, again)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	ended(ctx, run, began, result, err)
	return f.save(ctx, run)
}

// stopped reports whether a condition wasn't checked because the script or the
// daemon is ending.
func stopped(ctx context.Context, err error) bool {
	return err != nil && (ctx.Err() != nil || errors.Is(err, scripting.ErrStopped))
}

// ended puts the result of an attempt in run.
func ended(ctx context.Context, run *db.AutomationRun, began time.Time, result any, err error) {
	at, took := storage.FormatTime(began), time.Since(began).Milliseconds()
	run.Attempts++
	run.LastAttemptAt, run.DurationMs = &at, &took
	run.Result, run.Error = "", ""
	switch {
	case err == nil:
		run.Status = string(api.RunSucceeded)
		if b, err := json.Marshal(result); err == nil && string(b) != "null" {
			run.Result = luavm.Truncate(string(b), maxResult)
		}
		return
	case events.IsPermanent(err) || events.LastAttempt(ctx):
		run.Status = string(api.RunFailed)
	default:
		run.Status = string(api.RunRetrying)
	}
	run.Error = luavm.Truncate(err.Error(), maxError)
}

func (f *File) cancel(ctx context.Context, run *db.AutomationRun, reason string) error {
	run.Status, run.Error = string(api.RunCancelled), reason
	return f.save(ctx, run)
}

func (f *File) save(ctx context.Context, run *db.AutomationRun) error {
	// A result is worth keeping even if we are stopping.
	ctx = context.WithoutCancel(ctx)
	if err := f.runner.store.Tx(ctx, func(q *storage.Queries) error {
		if err := q.SetAutomationRunResult(ctx, db.SetAutomationRunResultParams{
			ID: run.ID, Action: run.Action, Status: run.Status, Attempts: run.Attempts,
			LastAttemptAt: run.LastAttemptAt, DurationMs: run.DurationMs, Result: run.Result, Error: run.Error,
		}); err != nil {
			return err
		}
		return q.DeleteExtraAutomationRuns(ctx, db.DeleteExtraAutomationRunsParams{Automation: run.Automation, Keep: keepRuns})
	}); err != nil {
		return fmt.Errorf("storing the result of an automation rule: %w", err)
	}
	logRun(*run)
	return nil
}

// logRun leaves out the error, the result and the action, which are the user's.
func logRun(run db.AutomationRun) {
	level := slog.LevelDebug
	switch api.AutomationRunStatus(run.Status) {
	case api.RunRetrying:
		level = slog.LevelWarn
	case api.RunFailed:
		level = slog.LevelError
	}
	slog.Log(context.Background(), level, "an automation rule ran", "automation", run.Automation, "rule", run.Rule, "status", run.Status,
		"eventId", run.EventID, "type", run.EventType, "attempt", run.Attempts)
}
