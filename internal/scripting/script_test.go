//go:build unit

package scripting

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (f *fixture) run(src string) ([]Message, int, error) {
	f.t.Helper()
	log, dropped, failure, err := f.Run(f.t.Context(), Script{File: "x.lua", Source: []byte(src)})
	require.NoError(f.t, err)
	return log, dropped, failure
}

func TestRun_CantHarmTheDaemon(t *testing.T) {
	f := newFixture(t, quick).start()
	f.enable("a", echo)
	for src, want := range map[string]string{
		`print("before"); while true do pcall(function() while true do end end) end`: "stopped after 300ms",
		`print("before"); ticketer.hang()`:                                           "a call didn't end when it had to",
		`print("before"); ticketer.crash()`:                                          "internal error in ticketer.crash",
		`print("before"); ticketer.handle(print)`:                                    "this can't be used here",
		`print("before"); local function f() return f() .. "" end f()`:               "stack overflow",
	} {
		log, _, failure := f.run(src)
		require.Error(t, failure, src)
		assert.Contains(t, failure.Error(), want, src)
		assert.Equal(t, []Message{{slog.LevelInfo, "before"}}, log, src)
	}
	assert.Empty(t, f.handlers["script"])
	got, err := f.call("a", "still here")
	require.NoError(t, err)
	assert.Equal(t, "still here", got)
}

func TestRun_Memory(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.Limits = Limits{Timeout: time.Minute, Memory: 64 << 20} }).start()
	_, _, failure := f.run(`local t = {}; for i = 1, 1e9 do t[i % 1e6] = ("x"):rep(1000) .. i end`)
	assert.ErrorContains(t, failure, "used too much memory")
}

func TestRun_LogLimits(t *testing.T) {
	f := newFixture(t).start()
	log, dropped, failure := f.run(`for i = 1, 10005 do print(i) end`)
	require.NoError(t, failure)
	assert.Len(t, log, 10_000)
	assert.Equal(t, 5, dropped)
	log, dropped, failure = f.run(`print("\255"); for i = 1, 3 do print(("x"):rep(600 * 1024)) end`)
	require.NoError(t, failure)
	require.Len(t, log, 3)
	assert.Equal(t, "\uFFFD", log[0].Text)
	assert.Less(t, len(log[1].Text)+len(log[2].Text), 1<<20+100)
	assert.True(t, strings.HasSuffix(log[2].Text, "x..."))
	assert.Equal(t, 1, dropped)
}
