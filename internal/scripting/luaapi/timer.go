package luaapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/MartinSimango/ticketer/internal/scripting"
)

const (
	// minInterval also slows down a loop that MaxDepth can't stop: a handler
	// that leaves work for a timer, whose changes call the handler again.
	minInterval = 5 * time.Second
	maxInterval = 30 * 24 * time.Hour
	// maxTimers is per plugin. Each can have a call waiting, and there must be
	// room for others.
	maxTimers = 16
)

func (a *pluginAPI) every(_ context.Context, in arguments) (any, error) {
	seconds, ok := in.get(1).(float64)
	if !ok || !(seconds >= minInterval.Seconds() && seconds <= maxInterval.Seconds()) {
		return nil, in.wrong(1, "must be a number of seconds from %.0f to %.0f", minInterval.Seconds(), maxInterval.Seconds())
	}
	cb, err := in.callback(2)
	if err != nil {
		return nil, err
	}
	if a.timers == maxTimers {
		return nil, scripting.Raise(fmt.Errorf("a plugin can have at most %d timers", maxTimers))
	}
	t := &timer{
		plugin: a.plugin.Name(), interval: time.Duration(seconds * float64(time.Second)), callback: cb,
		stopping: make(chan struct{}), stopped: make(chan struct{}),
	}
	if err := a.plugin.WhileRunning(t.start, t.stop); err != nil {
		return nil, err
	}
	a.timers++
	return nil, nil
}

// timer calls a function now and then. One goroutine does, so its runs never
// overlap.
type timer struct {
	plugin   string
	interval time.Duration
	callback *scripting.Callback
	stopping chan struct{}
	stopped  chan struct{}
}

func (t *timer) start(ctx context.Context) error {
	go func() {
		defer close(t.stopped)
		// It drops ticks while a run takes longer than the interval.
		ticker := time.NewTicker(t.interval)
		defer ticker.Stop()
		for {
			select {
			case <-t.stopping:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			select {
			case <-t.stopping: // both at once
				return
			default:
			}
			_, err := t.callback.Call(ctx)
			switch {
			case errors.Is(err, scripting.ErrStopped):
				return
			case errors.Is(err, scripting.ErrBusy):
				slog.Warn("a plugin was too busy for its timer", "plugin", t.plugin)
			}
			// Any other error is in the plugin's status and in the log already.
		}
	}()
	return nil
}

// stop waits for a run in progress.
func (t *timer) stop() {
	close(t.stopping)
	<-t.stopped
}
