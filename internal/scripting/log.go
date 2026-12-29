package scripting

import (
	"context"
	"log/slog"
	"time"

	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
)

const (
	// maxLogMessage is the size limit of one message, in bytes.
	maxLogMessage = 2 << 10
	// A plugin can log logBurst messages at once, and one more each logEvery.
	logBurst = 50
	logEvery = 200 * time.Millisecond
)

// scriptLog is the output of a plugin: the daemon's log. The text is the plugin author's own, so
// it may hold ticket contents; nothing else in the log does. Only the plugin's
// goroutine uses it.
type scriptLog struct {
	noun    string // of its Kind
	name    string
	tokens  float64
	updated time.Time
	dropped int
}

func newScriptLog(noun, name string) *scriptLog {
	return &scriptLog{noun: noun, name: name, tokens: logBurst, updated: time.Now()}
}

func (l *scriptLog) write(level slog.Level, message string) {
	if l.allow() {
		slog.Log(context.Background(), level, l.noun+": "+luavm.Truncate(message, maxLogMessage), l.noun, l.name)
	}
}

// allow reports whether there may be one more message now.
func (l *scriptLog) allow() bool {
	now := time.Now()
	l.tokens = min(logBurst, l.tokens+float64(now.Sub(l.updated))/float64(logEvery))
	l.updated = now
	if l.tokens < 1 {
		l.dropped++
		return false
	}
	l.tokens--
	l.flush()
	return true
}

// flush says how much was left out since the last message.
func (l *scriptLog) flush() {
	if l.dropped > 0 {
		slog.Warn("a script logged too much, some messages were dropped", l.noun, l.name, "count", l.dropped)
		l.dropped = 0
	}
}
