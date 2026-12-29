package scripting

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
)

const (
	// MaxScript is the size limit of a script, in bytes.
	MaxScript = luavm.MaxSource
	// maxScripts is how many scripts Run runs at once.
	maxScripts = 4
	// The limits of what a script can log. The texts are kept in memory until
	// it ends.
	maxOutput         = 1 << 20
	maxOutputMessages = 10_000
)

// ErrTooManyScripts means that no more scripts can run now.
var ErrTooManyScripts = errors.New("too many scripts are running")

// Script is one that runs once.
type Script struct {
	// File is what error messages call it.
	File   string
	Source []byte
	// Permissions are all it has, from NormalizePermissions.
	Permissions []string
}

// Message is something that a script logged.
type Message struct {
	Level slog.Level
	Text  string
}

// Run runs a script once, in the sandbox and with the limits of a plugin, and
// returns what it logged. Nothing of the script is left afterwards. What it
// changes is a reaction to what ctx stands for, as with Callback.Call, and has
// events.OriginScript as its origin.
//
// failure is what went wrong in the script. Like the messages, it is the
// author's text and may hold ticket contents: don't log it. err means that the
// script didn't run, or that ctx or the daemon ended it.
func (m *Manager) Run(ctx context.Context, s Script) (log []Message, dropped int, failure, err error) {
	select {
	case m.scripts <- struct{}{}:
		defer func() { <-m.scripts }()
	default:
		return nil, 0, nil, ErrTooManyScripts
	}
	m.mu.Lock()
	if m.closed || m.ctx.Err() != nil {
		m.mu.Unlock()
		return nil, 0, nil, ErrStopping
	}
	m.background.Add(1) // shutDown waits for it
	m.mu.Unlock()
	defer m.background.Done()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defer context.AfterFunc(m.ctx, func() { cancel(ErrStopping) })()

	out := &collector{}
	p := newPlugin(setup{name: "script", once: true, permissions: s.Permissions, limits: m.opts.Limits, apis: m.opts.APIs, log: out,
		lua: luavm.Options{
			Values: map[string]any{"config": map[string]any{}},
			Functions: map[string]luavm.Function{
				strings.TrimPrefix(Plugins.declare, "ticketer."): func(context.Context, []any) ([]any, error) {
					return nil, Raise(errors.New(Plugins.declare + "{...} can't be used here, since this is not run as a plugin. Give the script its permissions with --allow"))
				},
			},
		}})
	defer p.stop()
	defer p.cancel()
	_, failure = p.do(ctx, false, func(ctx context.Context) ([]any, error) { return nil, p.state.Run(ctx, s.File, s.Source) })
	if ctx.Err() != nil {
		return nil, 0, nil, context.Cause(ctx)
	}
	log, dropped = out.take()
	return log, dropped, failure, nil
}

// collector is the output of a script that runs once. Whoever ran it gets it,
// and nobody else.
type collector struct {
	mu       sync.Mutex // a call that hangs may still use it
	messages []Message
	size     int
	dropped  int
}

func (c *collector) write(level slog.Level, message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size >= maxOutput || len(c.messages) >= maxOutputMessages {
		c.dropped++
		return
	}
	message = luavm.Truncate(message, maxOutput-c.size)
	c.size += len(message)
	c.messages = append(c.messages, Message{level, message})
}

// allow is for problems that belong in a plugin's status, which a script
// doesn't have.
func (c *collector) allow() bool { return false }

func (c *collector) flush() {}

// take returns a copy.
func (c *collector) take() ([]Message, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Message{}, c.messages...), c.dropped
}
