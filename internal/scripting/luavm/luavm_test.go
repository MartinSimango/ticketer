//go:build unit

package luavm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	lua "github.com/yuin/gopher-lua"
)

// eval runs a script in a new state and returns its results.
func eval(t *testing.T, src string) ([]any, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	return New(Options{}).Eval(ctx, "test.lua", []byte(src))
}

func TestLanguage(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want []any
	}{
		{`return 1 + 1, "a", true, nil, {1, 2}, {a = {b = 1}}`, []any{2.0, "a", true, nil, []any{1.0, 2.0}, map[string]any{"a": map[string]any{"b": 1.0}}}},
		{`local n = 0; for i = 1, 10 do n = n + i end; return n`, []any{55.0}},
		{`local t = {}; for k, v in pairs({a = 1, b = 2}) do t[#t + 1] = k .. v end; table.sort(t); return unpack(t)`, []any{"a1", "b2"}},
		{`local s = 0; for i, v in ipairs({5, 6}) do s = s + i * v end; return s`, []any{17.0}},
		{`return pcall(error, {code = 7})`, []any{false, map[string]any{"code": 7.0}}},
		{`return pcall(function() error("boom") end)`, []any{false, "test.lua:1: boom"}},
		{`return xpcall(function() error("x", 0) end, function(e) return e .. "!" end)`, []any{false, "x!"}},
		{`return select("#", 1, nil, nil), select(2, "a", "b")`, []any{3.0, "b"}},
		{`return tostring(setmetatable({}, {__tostring = function() return "me" end}))`, []any{"me"}},
		{`return math.floor(1.5), math.max(1, 3), math.huge > 1e308, math.random(3, 3)`, []any{1.0, 3.0, true, 3.0}},
		{`math.randomseed(1); local a = math.random(1000); math.randomseed(1); return a == math.random(1000)`, []any{true}},
		{`return type(os.time()), os.date("!%Y", 0), type(os.clock()), os.difftime(3, 1)`, []any{"number", "1970", "number", 2.0}},
		{`return table.concat({1, "b", 3}, ", "), table.concat({}), table.concat({1, 2, 3}, "", 2, 3)`, []any{"1, b, 3", "", "23"}},
		{`local t = {3, 1, 2}; table.sort(t, function(a, b) return a > b end); return t`, []any{[]any{3.0, 2.0, 1.0}}},
		{`local t = {1, 3}; table.insert(t, 2, 2); table.insert(t, 4); return t, table.remove(t, 1)`, []any{[]any{2.0, 3.0, 4.0}, 1.0}},
		{`local function f(...) return ... end; return f(1, 2, 3)`, []any{1.0, 2.0, 3.0}},
		{`return (function(n) return n end)(4)`, []any{4.0}},
		{`local t = {n = 0}; function t:add(x) self.n = self.n + x; return self end; return t:add(1):add(2).n`, []any{3.0}},
		{`return ("x"):rep(3), #"abc", ("abc"):upper():lower():reverse(), ("abc"):sub(-2), ("a"):byte(), string.char(72, 105)`,
			[]any{"xxx", 3.0, "cba", "bc", 97.0, "Hi"}},
		{`local co = coroutine.wrap(function(a) local b = coroutine.yield(a + 1); return b * 2 end); return co(1), co(5)`, []any{2.0, 10.0}},
		{`local co = coroutine.create(function() error("x") end); return coroutine.resume(co)`, []any{false, "test.lua:1: x"}},
		{`local co; co = coroutine.create(function() return coroutine.status(co) end)
		  local a = coroutine.status(co); local _, b = coroutine.resume(co); return a, b, coroutine.status(co)`, []any{"suspended", "running", "dead"}},
		{`return pcall(coroutine.wrap(function() error("inside") end))`, []any{false, "test.lua:1: inside"}},
		// The engine's compiler gets these wrong.
		{`local function g(x) return x .. "y", 2 end; local function f(s) s = (g(s)); return s end; return f("x")`, []any{"xy"}},
		{`local function g(x) return x .. "y", 2 end; local function f(s) local b; s, b = g(s), 1; return s, b end; return f("x")`, []any{"xy", 1.0}},
		{`local function g(x) return x .. "y", 2 end; local function f(s) local b; s, b = (g(s)); return s, b end; return f("x")`, []any{"xy", nil}},
		{`local function g(x) return x .. "y", 2 end; local function f(s) local b; b, s = 1, (g(s)); return s, b end; return f("x")`, []any{"xy", 1.0}},
		{`local function g(x) return x .. "y", 2 end; local function f(s) s = g(s), 3; return s end; return f("x")`, []any{"xy"}},
		{`local function g(x) return x .. "y", 2 end; local function f(s) local b; s, b = g(s); return s, b end; return f("x")`, []any{"xy", 2.0}},
		{`local function f(s) local b; s, b = s .. "y", s .. "z"; return s, b end; return f("x")`, []any{"xy", "xz"}},
		{`local function f(s) s = s and s .. "y" or s; return s end; return f("x")`, []any{"xy"}},
		{`local a, b = 1, 2; a, b = b, a; return a, b`, []any{2.0, 1.0}},
		{`local a, b, c = 1, 2, 3; a, b, c = c, a, b; return a, b, c`, []any{3.0, 1.0, 2.0}},
		{`local function f(a, b) a, b = b, a; return a, b end; return f(1, 2)`, []any{2.0, 1.0}},
		{`a, b = 1, 2; a, b = b, a; return a, b`, []any{2.0, 1.0}},
		{`local t, a = {1, 2}, 3; t[1], t[2], a = t[2], a, t[1]; return t, a`, []any{[]any{2.0, 3.0}, 1.0}},
		{`local i, t = 1, {}; i, t[i] = i + 1, 20; return i, t`, []any{2.0, []any{20.0}}},
		{`local i, t = 1, {}; t[i], i = 20, i + 1; return i, t`, []any{2.0, []any{20.0}}},
		{`local t = {x = {}}; local x = t.x; t.x, t.x.y = 1, 2; return t.x, x.y`, []any{1.0, 2.0}},
		{`local t = {x = {}}; local x = t.x; t.x.y, t.x = 2, 1; return t.x, x.y`, []any{1.0, 2.0}},
		{`local function f() return 1, 2, 3 end; local a, b, c, d; a, b, c, d = 0, f(); return a, b, c, d`, []any{0.0, 1.0, 2.0, 3.0}},
		{`local function f(...) local a, b, c; a, b, c = ...; return a, b, c end; return f(1, 2)`, []any{1.0, 2.0, nil}},
		{`local a, b = 1, 2; a, b = 5; return a, b`, []any{5.0, nil}},
		{`local n = 0; local function f() n = n + 1; return n end; local a; a = f(), f(); return a, n`, []any{1.0, 2.0}},
		{`local a, f = 1; a, f = 2, function() return a end; return a, f()`, []any{2.0, 2.0}},
		{`local t = {}; t.a, t["b"], t[1] = 1, 2; return t.a, t.b, t[1]`, []any{1.0, 2.0, nil}},
		{`return _VERSION, _G._G == _G`, []any{"Lua 5.1", true}},
		{`#!/usr/bin/lua`, nil},
	} {
		got, err := eval(t, tc.src)
		if tc.want == nil {
			assert.Error(t, err, tc.src)
			continue
		}
		require.NoError(t, err, tc.src)
		assert.Equal(t, tc.want, got, tc.src)
	}
}

func TestStringFunctions(t *testing.T) {
	for src, want := range map[string][]any{
		// Results of Lua 5.1.5.
		`string.find("hello world", "o w")`:                                           {5.0, 7.0},
		`string.find("hello", "l+")`:                                                  {3.0, 4.0},
		`string.find("hello", "(l)(l)")`:                                              {3.0, 4.0, "l", "l"},
		`string.find("a.b", ".", 1, true)`:                                            {2.0, 2.0},
		`string.find("abc", "", 10)`:                                                  {4.0, 3.0},
		`string.find("abc", "b", -1)`:                                                 {nil},
		`string.find("", "")`:                                                         {1.0, 0.0},
		`string.match("key = value", "^(%w+)%s*=%s*(%w+)$")`:                          {"key", "value"},
		`string.match("2026-12-29", "(%d+)-(%d+)-(%d+)")`:                             {"2026", "12", "29"},
		`string.match("abc", "()b()")`:                                                {2.0, 3.0},
		`string.match("[[x]]", "%[(%b[])%]")`:                                         {"[x]"},
		`string.match("THE (quick) fox", "%((%a+)%)")`:                                {"quick"},
		`string.match("say 'hi' x", "(['\"])(.-)%1")`:                                 {"'", "hi"},
		`string.match("x-]y", "[]%-]+")`:                                              {"-]"},
		`string.match("aXb", "[^%l]")`:                                                {"X"},
		`string.match("f00", "[a-f0-9]+")`:                                            {"f00"},
		`string.match("abc", "()%1")`:                                                 {nil},
		`string.match("abc", "z")`:                                                    {nil},
		`string.match("  trim  ", "^%s*(.-)%s*$")`:                                    {"trim"},
		`string.gsub("THE (quick) fox", "%f[%a]%a+", "X")`:                            {"X (X) X", 3.0},
		`string.gsub("hello world", "o", "0", 1)`:                                     {"hell0 world", 1.0},
		`string.gsub("hello", "", "-")`:                                               {"-h-e-l-l-o-", 6.0},
		`string.gsub("abc", "%w", "%0%0")`:                                            {"aabbcc", 3.0},
		`string.gsub("abc def", "(%w+) (%w+)", "%2 %1")`:                              {"def abc", 1.0},
		`string.gsub("abc", "^a", "x")`:                                               {"xbc", 1.0},
		`string.gsub("$name!", "%$(%w+)", {name = "Lua"})`:                            {"Lua!", 1.0},
		`string.gsub("abc", "%w", function(c) if c == "b" then return "[b]" end end)`: {"a[b]c", 3.0},
		`string.gsub("100%", "%%", "%%%%")`:                                           {"100%%", 1.0},
		`(function() local t = {}; for k, v in string.gmatch("a=1, b=2", "(%w+)=(%w+)") do t[#t+1] = k..v end; return unpack(t) end)()`: {"a1", "b2"},
		`(function() local n = 0; for _ in string.gmatch("abc", "") do n = n + 1 end; return n end)()`:                                  {4.0},
		`string.format("%5d|%-5d|%05d|%+d", 42, 42, 42, 42)`:                                                                            {"   42|42   |00042|+42"},
		`string.format("%x %X %#x %o %c %u", 255, 255, 255, 8, 65, 7)`:                                                                  {"ff FF 0xff 10 A 7"},
		`string.format("%.2f %5.1f %e %g %g", 3.14159, 2.55, 12345.678, 0.1, 1e20)`:                                                     {"3.14   2.5 1.234568e+04 0.1 1e+20"},
		`string.format("%s %s %10s|%-4s|%.2s", "a", nil, "b", "c", "defg")`:                                                             {"a nil          b|c   |de"},
		`string.format("%q", 'a "quote"\n\\')`:                                                                                          {"\"a \\\"quote\\\"\\\n\\\\\""},
		`string.format("%d%%", 50)`:                                                                                                     {"50%"},
		`string.format("%d", 3.7)`:                                                                                                      {"3"},
		`string.format("%i", "12")`:                                                                                                     {"12"},
	} {
		got, err := eval(t, "return "+src)
		require.NoError(t, err, src)
		assert.Equal(t, want, got, src)
	}
	for src, want := range map[string]string{
		`string.format("%1000000d", 1)`:                   "at most 2 digits",
		`string.format("%.100f", 1)`:                      "at most 2 digits",
		`string.format("%*d", 1000000, 1)`:                "invalid conversion",
		`string.format("%[1]1000d", 1)`:                   "invalid conversion '%['",
		`string.format("%v", {})`:                         "invalid conversion '%v'",
		`string.format("%p", {})`:                         "invalid conversion '%p'",
		`string.format("%")`:                              "invalid conversion",
		`string.format("%d")`:                             "number expected",
		`string.match("a", "[a")`:                         "missing ']'",
		`string.match("a", "[a%")`:                        "missing ']'",
		`string.match("a", "%")`:                          "ends with '%'",
		`string.match("a", "(a")`:                         "unfinished capture",
		`string.match("a", "a)")`:                         "invalid pattern capture",
		`string.match("a", "%1")`:                         "invalid capture index",
		`string.match("a", "%b")`:                         "unbalanced pattern",
		`string.match("a", "%f")`:                         "missing '['",
		`string.gsub("a", "a", "%2")`:                     "invalid capture index",
		`string.gsub("a", "a", true)`:                     "string/function/table expected",
		`string.gsub("a", "a", function() return {} end)`: "invalid replacement value (a table)",
		`math.random(0)`:                                  "interval is empty",
		`math.random(1, 1e300)`:                           "whole number",
		`table.concat({1, {}})`:                           "invalid value (table) at index 2",
		`"a" .. {}`:                                       "attempt to concatenate a string value with a table value",
		`"a" .. nil .. "b"`:                               "attempt to concatenate a nil value with a string value",
		`setmetatable("", {})`:                            "table expected",
		`setmetatable(1, {})`:                             "table expected",
	} {
		_, err := eval(t, "return "+src)
		assert.ErrorContains(t, err, want, src)
		assert.ErrorContains(t, err, "test.lua:1:", src)
	}
}

// The compiler changes ".." and tail calls. That must not show.
func TestCompile_SameResultsAsTheEngine(t *testing.T) {
	for _, src := range []string{
		`return "a" .. "b"`,
		`return "a" .. 1 .. "b" .. 2.5`,
		`return ("a" .. "b") .. "c"`,
		`local s = "x"; s = s .. "y"; s = "z" .. s .. s; return s`,
		`local function f(s) s = s .. "y"; return s end; return f("x")`,
		`local function f(a, s) s = s .. a; return s end; return f("1", "x")`,
		`local function f(a, s) local r = s .. a; return r, s, a end; return f("1", "x")`,
		`local t = {k = "a"}; t.k = t.k .. "b"; t["x" .. "y"] = "z" .. t.k; return t.xy, t.k`,
		`x = "g"; x = x .. x; return x`,
		`local function two() return "p", "q" end; return "a" .. two()`,
		`local function two() return "p", "q" end; return "a" .. two(), "end"`,
		`local function two() return "p", "q" end; return (two()) .. "z"`,
		`local function f(...) return "a" .. ... end; return f("x", "y")`,
		`local function f(...) return {"a" .. ...} end; return #f("x", "y")`,
		`local function id(...) return ... end; return id("a" .. "b", "c")`,
		`local up = "u"; local function f() up = up .. "v"; return function() return up .. "w" end end; return f()()`,
		`local s = ""; for i = 1, 5 do s = s .. i end; return s`,
		`local s = ""; local i = 0; while #(s .. "x") < 4 do s = s .. "y" end; return s`,
		`local s = ""; repeat local n = s .. "r"; s = n until n .. "" == "rrr"; return s`,
		`return ("a" .. "b" == "ab") and "yes" .. "!" or "no"`,
		`local a = nil; return (a or "d") .. "e", not ("a" .. "b"), #("a" .. "bc")`,
		`local mt = {__concat = function(a, b) return (type(a) == "table" and "T" or a) .. "+" .. (type(b) == "table" and "T" or b) end}
		 local t = setmetatable({}, mt); return "a" .. t, t .. "b", "a" .. "b" .. t, t .. "a" .. "b", t .. t`,
		`local function fact(n, acc) if n == 0 then return acc end; return fact(n - 1, acc * n) end; return fact(10, 1)`,
		`local function f(n) if n == 0 then return 1, 2, 3 end; return f(n - 1) end; return f(5)`,
		`local t = {}; function t:m(x) return x, self == t end; local function f() return t:m(4) end; return f()`,
		`local function f() return tostring(12) end; return f()`,
		`local function f(...) return select("#", ...) end; return f(nil, nil)`,
		`local function f() return pcall(function() return 1, 2 end) end; return f()`,
		`local callable = setmetatable({}, {__call = function(_, a) return a, 9 end}); local function f() return callable(8) end; return f()`,
		`return (function(...) local a, b = ...; return b, a end)(1, 2)`,
	} {
		l := lua.NewState()
		require.NoError(t, l.DoString(src), src)
		want := []any{}
		for i := range l.GetTop() {
			v, err := toGo(l.Get(i+1), false)
			require.NoError(t, err)
			want = append(want, v)
		}
		l.Close()
		got, err := eval(t, src)
		require.NoError(t, err, src)
		assert.Equal(t, want, got, src)
	}
}

func TestErrors(t *testing.T) {
	for src, want := range map[string]string{
		"x = = 1":                     "bad.lua:1: syntax error near '='",
		"if true then":                "bad.lua: syntax error at the end of the file",
		"\n\nerror('boom')":           "bad.lua:3: boom",
		"\nlocal t = nil\nreturn t.x": "bad.lua:3: attempt to index a non-table object(nil) with key 'x'",
		"error({message = 'custom'})": "custom",
		"error({})":                   "the script threw a table value",
		"error()":                     "",
		"break":                       "bad.lua:1: no loop to break",
		"goto nowhere":                "no visible label",
		"local x = '" + strings.Repeat("é", 3000): "bad.lua",
		"error(('é'):rep(100000))":                "bad.lua:1: éé",
	} {
		err := New(Options{}).Run(t.Context(), "bad.lua", []byte(src))
		var e *Error
		if assert.ErrorAs(t, err, &e, src) {
			assert.Contains(t, e.Message, want)
			assert.LessOrEqual(t, len(e.Message), maxError+3)
			assert.True(t, strings.ToValidUTF8(e.Message, "") == e.Message)
		}
	}
}

func TestStateIsUsableAfterErrors(t *testing.T) {
	s := New(Options{Functions: map[string]Function{
		"keep": func(_ context.Context, args []any) ([]any, error) { return args, nil },
	}})
	results, err := s.Eval(t.Context(), "a.lua", []byte(`
		local n = 0
		local gen = coroutine.wrap(function() while true do n = n + 1; coroutine.yield(n) end end)
		return function() return gen() end,
			function() local function f() return 1 + f() end; f() end,
			function() while true do end end,
			function() return coroutine.wrap(function() while true do end end)() end,
			function() return coroutine.wrap(function() error("x") end)() end,
			function() return coroutine.running() == nil end`))
	require.NoError(t, err)
	next := results[0].(*Callback)
	for i := range 3 {
		got, err := s.Call(t.Context(), next)
		require.NoError(t, err)
		assert.Equal(t, []any{float64(i + 1)}, got, "a coroutine outlives the call it was made in")
		for _, bad := range results[1:5] {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			_, err := s.Call(ctx, bad.(*Callback))
			cancel()
			assert.Error(t, err)
		}
		got, err = s.Call(t.Context(), results[5].(*Callback))
		require.NoError(t, err)
		assert.Equal(t, []any{true}, got)
		assert.Zero(t, s.l.GetTop())
	}
}

func TestFunctions(t *testing.T) {
	var got []any
	type ticket struct {
		ID     string   `json:"id"`
		Labels []string `json:"labels"`
		None   *string  `json:"none"`
	}
	s := New(Options{
		Values: map[string]any{"config": map[string]any{"token": "t", "list": []any{1, "b"}}},
		Functions: map[string]Function{
			"echo":       func(_ context.Context, args []any) ([]any, error) { got = args; return args, nil },
			"ticket.get": func(context.Context, []any) ([]any, error) { return []any{ticket{"WEB-1", []string{"x"}, nil}}, nil },
			"fail":       func(context.Context, []any) ([]any, error) { return nil, errors.New("not found: 100%s") },
			"throw":      func(context.Context, []any) ([]any, error) { return nil, Raise(errors.New("wrong: 100%s")) },
			"panic":      func(context.Context, []any) ([]any, error) { panic("secret") },
		},
	})
	run := func(src string) ([]any, error) { return s.Eval(t.Context(), "f.lua", []byte(src)) }

	res, err := run(`return ticketer.echo(1, "a", nil, {1, 2}, {a = true}, {}, false)`)
	require.NoError(t, err)
	want := []any{1.0, "a", nil, []any{1.0, 2.0}, map[string]any{"a": true}, map[string]any{}, false}
	assert.Equal(t, want, got)
	assert.Equal(t, want, res)

	res, err = run(`local t = ticketer.ticket.get(); return t.id, t.labels, t.none, type(t), getmetatable(t)`)
	require.NoError(t, err)
	assert.Equal(t, []any{"WEB-1", []any{"x"}, nil, "table", nil}, res)

	res, err = run(`return ticketer.config.token, ticketer.config.list[2]`)
	require.NoError(t, err)
	assert.Equal(t, []any{"t", "b"}, res)

	res, err = run(`return ticketer.fail()`)
	require.NoError(t, err)
	assert.Equal(t, []any{nil, "not found: 100%s"}, res)

	_, err = run(`return ticketer.throw()`)
	assert.EqualError(t, err, "f.lua:1: wrong: 100%s")
	_, err = run(`return ticketer.panic()`)
	assert.EqualError(t, err, "f.lua:1: internal error in ticketer.panic")

	res, err = run(`return function(x) return x + 1 end`)
	require.NoError(t, err)
	res, err = s.Call(t.Context(), res[0].(*Callback), 41)
	require.NoError(t, err)
	assert.Equal(t, []any{42.0}, res)

	for src, want := range map[string]string{
		`local t = {}; t.t = t; ticketer.echo(t)`:                           "contains itself",
		`ticketer.echo({1, a = 2})`:                                         "not both",
		`ticketer.echo({1, nil, 3})`:                                        "gaps",
		`ticketer.echo({[0.5] = 1})`:                                        "gaps",
		`ticketer.echo({[{}] = 1})`:                                         "a table can't be a key",
		`ticketer.echo({f = function() end})`:                               "a function can't be used here",
		`ticketer.echo(coroutine.create(function() end))`:                   "a thread can't be used here",
		`local t = {}; for i = 1, 200000 do t[i] = 1 end; ticketer.echo(t)`: "more than 100000 items",
		`local t = {}; for i = 1, 40 do t = {t, t} end; ticketer.echo(t)`:   "tables inside each other",
		`local t = {}; for i = 1, 30 do t = {t, t} end; ticketer.echo(t)`:   "more than 100000 items",
	} {
		_, err := run(src)
		assert.ErrorContains(t, err, want, src)
		assert.ErrorContains(t, err, "f.lua:1: argument 1 of ticketer.echo: ", src)
	}
}

func TestLog(t *testing.T) {
	var got []string
	s := New(Options{Log: func(level slog.Level, m string) { got = append(got, level.String()+" "+m) }})
	require.NoError(t, s.Run(t.Context(), "a.lua", []byte(`
		print("a", 1, nil, true)
		ticketer.log.info("i")
		ticketer.log.warn("w", 2)
		ticketer.log.error(setmetatable({}, {__tostring = function() return "obj" end}))
		print()`)))
	assert.Equal(t, []string{"INFO a 1 nil true", "INFO i", "WARN w 2", "ERROR obj", "INFO "}, got)
	require.NoError(t, New(Options{}).Run(t.Context(), "a.lua", []byte(`print("x")`)), "a log is optional")
}

func TestRequire(t *testing.T) {
	files := map[string]string{
		"util":  `n = (n or 0) + 1; return {name = ..., count = function() return n end}`,
		"none":  `loaded = true`,
		"loop":  `require("loop")`,
		"bad":   `x = =`,
		"throw": `error("no")`,
	}
	module := func(name string) (string, []byte, error) {
		src, ok := files[name]
		if !ok {
			return "", nil, errors.New("not found")
		}
		return name + ".lua", []byte(src), nil
	}
	for src, want := range map[string]any{
		`local a, b = require("util"), require("util"); return a == b and a.name .. a.count()`: "util1",
		`return require("none") == true and loaded`:                                            true,
	} {
		res, err := New(Options{Module: module}).Eval(t.Context(), "main.lua", []byte(src))
		require.NoError(t, err)
		assert.Equal(t, []any{want}, res)
	}
	for src, want := range map[string]string{
		`require("missing")`:                        "main.lua:1: module 'missing': not found",
		`require("loop")`:                           "loop.lua:1: module 'loop' requires itself",
		`require("bad")`:                            "module 'bad': bad.lua:1: syntax error",
		`require("throw")`:                          "throw.lua:1: no",
		`pcall(require, "throw"); require("throw")`: "failed to load before",
	} {
		assert.ErrorContains(t, New(Options{Module: module}).Run(t.Context(), "main.lua", []byte(src)), want)
	}
}

func TestDeclaration(t *testing.T) {
	read := func(src string) (map[string]any, error) {
		return Declaration("p.lua", []byte(src), "ticketer.plugin")
	}
	got, err := read("-- comment\nticketer.plugin{ name = 'x', permissions = {'a', \"b\"}, ok = true }\nerror('never run')")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"name": "x", "permissions": []any{"a", "b"}, "ok": true}, got)

	for _, src := range []string{"", "print(1)", "local x = 1", "other.plugin{}", "plugin{}", "ticketer.plugin.x{}", "ticketer['a' .. 'b']{}",
		"ticketer:plugin{}", "local a = 1; ticketer.plugin{name = 'x'}", "x" + strings.Repeat(".x", 50000) + "()"} {
		got, err := read(src)
		require.NoError(t, err, "%.100s", src)
		assert.Nil(t, got, "%.100s", src)
	}
	for src, want := range map[string]string{
		"x = = 1":                                  "p.lua:1: syntax error",
		"ticketer.plugin()":                        "takes one table",
		"ticketer.plugin(name)":                    "written out in place",
		"ticketer.plugin{'x'}":                     "named fields",
		"ticketer.plugin{name = 'a' .. 'b'}":       "written out",
		"ticketer.plugin{name = f()}":              "written out",
		"\nticketer.plugin{permissions = {x}}":     "p.lua:2: ticketer.plugin: \"permissions\" must be a text or a list",
		"ticketer.plugin{permissions = {{'a'}}}":   "written out",
		"ticketer.plugin{permissions = {a = 'b'}}": "written out",
		"ticketer.plugin{name = 'a', name = 'b'}":  "twice",
		strings.Repeat("x = 1\n", MaxSource/6+1):   "larger than 256 KiB",
		"\x1bLuaQ":                                 "compiled Lua",
	} {
		_, err := read(src)
		assert.ErrorContains(t, err, want, "%.100s", src)
	}
}

// Nothing outside the allow-list is within reach, wherever a script looks.
func TestSandbox_OnlyKnownGlobals(t *testing.T) {
	res, err := eval(t, `
		local seen, names = {}, {}
		local function walk(t, path)
			if seen[t] then return end
			seen[t] = true
			for k, v in pairs(t) do
				names[#names + 1] = path .. tostring(k)
				if type(v) == "table" then walk(v, path .. tostring(k) .. ".") end
			end
		end
		walk(_G, "")
		table.sort(names)
		return table.concat(names, " ")`)
	require.NoError(t, err)
	assert.Equal(t, "_G _VERSION assert coroutine coroutine.create coroutine.resume coroutine.running coroutine.status "+
		"coroutine.wrap coroutine.yield error getmetatable ipairs math math.abs math.acos math.asin math.atan math.atan2 "+
		"math.ceil math.cos math.cosh math.deg math.exp math.floor math.fmod math.frexp math.huge math.ldexp math.log "+
		"math.log10 math.max math.min math.mod math.modf math.pi math.pow math.rad math.random math.randomseed math.sin "+
		"math.sinh math.sqrt math.tan math.tanh next os os.clock os.date os.difftime os.time pairs pcall print rawequal "+
		"rawget rawset require select setmetatable string string.byte string.char string.find string.format string.gmatch "+
		"string.gsub string.len string.lower string.match string.rep string.reverse string.sub string.upper table "+
		"table.concat table.getn table.insert table.maxn table.remove table.sort ticketer ticketer.log ticketer.log.error "+
		"ticketer.log.info ticketer.log.warn tonumber tostring type unpack xpcall", res[0])
}

func TestSandbox_Escapes(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.lua")
	require.NoError(t, os.WriteFile(secret, []byte(`return "secret"`), 0o600))
	t.Setenv("SECRET", "secret")
	for _, src := range []string{
		`return io.open(FILE)`, `return dofile(FILE)`, `return loadfile(FILE)()`,
		`return os.getenv("SECRET")`, `return os.execute("true")`, `return os.exit(3)`, `return os.remove(FILE)`,
		`return os.rename(FILE, FILE .. "2")`, `return os.tmpname()`, `return os.setenv("A", "b")`,
		`return debug.getinfo(1)`, `return debug.getregistry()`, `return debug.sethook()`,
		`return package.loadlib("x", "y")`, `return package.loaded.os`, `return package.path`,
		`return load(function() return "return 1" end)`, `return loadstring("return 1")()`,
		`return string.dump(print)`, `return getfenv(0)`, `return getfenv(print)`, `return setfenv(1, {})`,
		`return module("x")`, `return newproxy(true)`, `return collectgarbage()`, `return channel.make()`,
		`return require("os")`, `return require("io").open(FILE)`, `return require(FILE)`, `return require("../secret")`,
		`return _printregs()`, `return _G["io"].open`, `return rawget(_G, "io").open`,
		`return getmetatable(_G).__index`, `return getmetatable("").__index`, `return getmetatable(print).x`,
		`return (concat)("a")`, `return _G["(concat)"]("a")`,
		`return ("x").gfind("a", "b")`,
	} {
		res, err := eval(t, "local FILE = "+fmt.Sprintf("%q", secret)+"; "+src)
		assert.Error(t, err, "%s returned %v", src, res)
	}
	// Standard, but without the parts that reach out of the state.
	res, err := eval(t, `return getmetatable(""), getmetatable(print), getmetatable(coroutine.create(print)), next({})`)
	require.NoError(t, err)
	assert.Equal(t, []any{false, nil, nil, nil}, res)
	assert.FileExists(t, secret)
}

// Whatever one state does to its functions and metatables, others don't see.
func TestSandbox_StatesShareNothing(t *testing.T) {
	probe := `local s = ""
		for _, lib in ipairs({string, table, math, coroutine, os, ticketer, ticketer.log, _G}) do
			for k, v in pairs(lib) do
				if v == "poisoned" then s = s .. k .. " " end
			end
		end
		return s, ("abc"):upper(), leaked, #ticketer.config.list, pcall(function() return ("x").poison end)`
	opts := Options{Values: map[string]any{"config": map[string]any{"list": []any{1}}}}
	a, b := New(opts), New(opts)
	require.NoError(t, a.Run(t.Context(), "a.lua", []byte(`
		leaked = "yes"
		table.insert(ticketer.config.list, 2)
		string.poison = "yes"
		setmetatable(_G, {__index = function() return "poisoned" end})
		for _, lib in ipairs({string, table, math, coroutine, os, ticketer.log, ticketer}) do
			local names = {}
			for k in pairs(lib) do names[#names + 1] = k end
			for _, k in ipairs(names) do lib[k] = "poisoned" end
		end
		string, table, print, pcall = "poisoned", "poisoned", "poisoned", "poisoned"`)))
	for _, s := range []*State{b, New(opts)} {
		res, err := s.Eval(t.Context(), "b.lua", []byte(probe))
		require.NoError(t, err)
		assert.Equal(t, []any{"", "ABC", nil, 1.0, true, nil}, res)
	}
	// A seed is for one state only.
	require.NoError(t, b.Run(t.Context(), "r.lua", []byte(`math.randomseed(7)`)))
	first, err := b.Eval(t.Context(), "r.lua", []byte(`return math.random(1e9)`))
	require.NoError(t, err)
	c := New(opts)
	require.NoError(t, c.Run(t.Context(), "r.lua", []byte(`math.randomseed(7)`)))
	require.NoError(t, New(opts).Run(t.Context(), "r.lua", []byte(`math.randomseed(1)`)))
	again, err := c.Eval(t.Context(), "r.lua", []byte(`return math.random(1e9)`))
	require.NoError(t, err)
	assert.Equal(t, first, again)
}

// Each of these would run forever, or for a very long time.
func TestTimeout(t *testing.T) {
	errStop := errors.New("took longer than allowed")
	for name, src := range map[string]string{
		"loop":                     `while true do end`,
		"for loop":                 `for i = 1, math.huge do end`,
		"empty goto":               `::a:: goto a`,
		"in a function":            `local function f() while true do end end; f()`,
		"caught by pcall":          `while true do pcall(function() while true do end end) end`,
		"caught by a last pcall":   `return pcall(function() while true do end end)`,
		"caught by nested pcalls":  `local function f() while true do pcall(f) end end; return pcall(pcall, pcall, f)`,
		"caught by xpcall":         `while true do xpcall(function() while true do end end, function() while true do end end) end`,
		"caught by a last xpcall":  `return xpcall(function() while true do end end, function(e) return e end)`,
		"in a coroutine":           `coroutine.wrap(function() while true do end end)()`,
		"caught by resume":         `while true do coroutine.resume(coroutine.create(function() while true do end end)) end`,
		"caught by a last resume":  `return coroutine.resume(coroutine.create(function() while true do end end))`,
		"new coroutines":           `while true do coroutine.wrap(function() coroutine.yield() end)() end`,
		"yielding":                 `local f = coroutine.wrap(function() while true do coroutine.yield() end end); while true do f() end`,
		"in __index":               `local t = setmetatable({}, {__index = function() while true do end end}); return t.x`,
		"in __tostring":            `print(setmetatable({}, {__tostring = function() while true do end end}))`,
		"in __concat":              `return "" .. setmetatable({}, {__concat = function() while true do end end})`,
		"in __eq":                  `local mt = {__eq = function() while true do end end}; return setmetatable({}, mt) == setmetatable({}, mt)`,
		"in an iterator":           `for _ in function() while true do end end do end`,
		"endless iterator":         `for _ in function() return 1 end do end`,
		"in a comparison":          `table.sort({3, 2, 1}, function() while true do end end)`,
		"in a replacement":         `string.gsub("a", "a", function() while true do end end)`,
		"in a replacement table":   `string.gsub("a", "a", setmetatable({}, {__index = function() while true do end end}))`,
		"exponential pcalls":       `local function f() pcall(f); pcall(f) end; f()`,
		"backtracking":             `string.find(("a"):rep(5000), (".-"):rep(20) .. "b")`,
		"backtracking with sets":   `string.match(("a"):rep(5000), ("[a-z]*"):rep(20) .. "%d")`,
		"backtracking in gsub":     `string.gsub(("a"):rep(5000), (".-"):rep(20) .. "b", "")`,
		"backtracking in gmatch":   `for _ in string.gmatch(("a"):rep(5000), (".-"):rep(20) .. "b") do end`,
		"backtracking, caught":     `while true do pcall(string.find, ("a"):rep(5000), (".-"):rep(20) .. "b") end`,
		"unbalanced":               `string.find(("("):rep(8000000), "%b()")`,
		"long back reference":      `local s = ("a"):rep(8000000); string.find(s, "(.+)%1b")`,
		"sorting long equal texts": `local t = {}; for i = 1, 1000 do t[i] = ("a"):rep(4000000) .. i end; table.sort(t)`,
		"sorting without an order": `local t = {}; for i = 1, 1000000 do t[i] = i end; while true do table.sort(t, function() return true end) end`,
		"joining nothing, forever": `local t = {}; for i = 1, 100000 do t[i] = "" end; while true do table.concat(t) end`,
		"formatting":               `while true do string.format(("%99.99f"):rep(100), unpack((function() local t = {}; for i = 1, 100 do t[i] = i end; return t end)())) end`,
		"tail calls":               `local function f() return f() end; while true do pcall(f) end`,
		"unpacking":                `while true do pcall(unpack, {}, 1, 1e18) end`,
		"replacing long texts":     `local s = ("a"):rep(1000000); while true do string.gsub(s, "a", "b") end`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeoutCause(t.Context(), 100*time.Millisecond, errStop)
			defer cancel()
			began := time.Now()
			s := New(Options{})
			err := s.Run(ctx, "slow.lua", []byte(src))
			assert.Less(t, time.Since(began), 3*time.Second)
			assert.ErrorIs(t, context.Cause(ctx), errStop, "ended by itself: %v", err)
			if err != nil {
				assert.ErrorContains(t, err, errStop.Error())
			}
			assert.NoError(t, s.Run(t.Context(), "next.lua", []byte(`assert(1 + 1 == 2)`)), "the state still works")
		})
	}
}

// Each of these fails at once, instead of using up memory or the Go stack.
func TestLimits(t *testing.T) {
	deep := func(open, middle, end string) string {
		n := (MaxSource - 100) / (len(open) + len(end))
		return strings.Repeat(open, n) + middle + strings.Repeat(end, n)
	}
	for name, tc := range map[string]struct{ src, want string }{
		"recursion":              {`local function f() return 1 + f() end; f()`, "stack overflow"},
		"tail recursion":         {`local function f() return f() end; f()`, "stack overflow"},
		"mutual recursion":       {`local a, b; function a() b() end; function b() a() end; a()`, "stack overflow"},
		"recursion by pcall":     {`local function f() local _, e = pcall(f); error(e, 0) end; f()`, "stack overflow"},
		"recursion by __index":   {`local t = {}; setmetatable(t, {__index = function(t, k) return t[k .. "x"] end}); return t.x`, "stack overflow"},
		"__index loop":           {`local a, b = {}, {}; setmetatable(a, {__index = b}); setmetatable(b, {__index = a}); return a.x`, "too many recursions"},
		"recursion by tostring":  {`local t = {}; setmetatable(t, {__tostring = function(t) return tostring(t) end}); tostring(t)`, "stack overflow"},
		"recursion by gsub":      {`local function f() return (string.gsub("a", "a", f)) end; f()`, "stack overflow"},
		"recursion by sort":      {`local function f() table.sort({1, 2}, f) end; f()`, "stack overflow"},
		"nested coroutines":      {`local function f() local ok, e = coroutine.resume(coroutine.create(f)); error(e, 0) end; f()`, "too many coroutines"},
		"nested wraps":           {`local function f() coroutine.wrap(f)() end; f()`, "too many coroutines"},
		"deep nested coroutines": {`local function f(n) if n > 0 then return 1 + f(n - 1) end; coroutine.wrap(function() f(100) end)(); return 1 end; f(100)`, "too many coroutines"},
		"coroutine in a circle": {`local a, b
			a = coroutine.create(function() local ok, e = coroutine.resume(b); error(e, 0) end)
			b = coroutine.create(function() local ok, e = coroutine.resume(a); error(e, 0) end)
			error(select(2, coroutine.resume(a)), 0)`, "waiting for this one"},
		"resuming itself":    {`local a; a = coroutine.create(function() return coroutine.resume(a) end); error(select(3, coroutine.resume(a)), 0)`, "running"},
		"yield across pcall": {`error(select(2, coroutine.resume(coroutine.create(function() assert(pcall(coroutine.yield)) end))), 0)`, "yield across"},
		"yield in a sort":    {`coroutine.wrap(function() table.sort({1, 2}, coroutine.yield) end)()`, "yield across"},
		"yield outside":      {`coroutine.yield()`, "outside of a coroutine"},
		"values":             {`return unpack({}, 1, 1e8)`, "registry overflow"},
		"values, by byte":    {`return ("x"):rep(1e6):byte(1, -1)`, "registry overflow"},
		"rep":                {`return ("x"):rep(1e10)`, "longer than 8 MiB"},
		"rep, overflow":      {`return ("xxxxxxxx"):rep(2 ^ 61)`, "longer than 8 MiB"},
		"doubling":           {`local s = "x"; while true do s = s .. s end`, "longer than 8 MiB"},
		"multiplying":        {`local s = "x"; while true do s = s .. s .. s .. s .. s .. s .. s .. s .. s .. s .. s .. s .. s end`, "longer than 8 MiB"},
		"table.concat":       {`local t = {}; for i = 1, 100 do t[i] = ("x"):rep(1e6) end; return table.concat(t)`, "longer than 8 MiB"},
		"separators":         {`local t = {}; for i = 1, 1e5 do t[i] = "" end; return table.concat(t, ("x"):rep(1e6))`, "longer than 8 MiB"},
		"gsub":               {`return ("x"):rep(1e5):gsub("x", ("y"):rep(1e5))`, "longer than 8 MiB"},
		"gsub with captures": {`return ("x"):rep(1e5):gsub(".+", ("%0"):rep(1e5))`, "longer than 8 MiB"},
		"format":             {`local s = ("x"):rep(8e6); return ("%s%s"):format(s, s)`, "longer than 8 MiB"},
		"upper":              {`return ("\255"):rep(8e6):lower()`, "longer than 8 MiB"},
		"pattern captures":   {`return ("x"):find(("("):rep(1e6))`, "too many captures"},
		"pattern depth":      {`return ("x"):rep(1000):find(("x?"):rep(1000) .. "y")`, "pattern too complex"},
		"date format":        {`return os.date(("%%"):rep(1e6))`, "longer than 256 bytes"},
		"deep parentheses":   {deep("return (", "1", ")"), ""},
		"deep brackets":      {"return " + deep("(", "x", ")"), ""},
		"deep tables":        {"return " + deep("{", "", "}"), "inside each other"},
		"deep signs":         {"return " + deep("- ", "x", ""), "inside each other"},
		"deep nots":          {"return " + deep("not ", "x", ""), "inside each other"},
		"deep sums":          {"return " + deep("x+", "x", ""), "inside each other"},
		"deep powers":        {"return " + deep("x^", "x", ""), "inside each other"},
		"deep indexes":       {"return x" + deep(".x", "", ""), "inside each other"},
		"deep calls":         {"x" + deep("()", "", ""), "inside each other"},
		"deep blocks":        {deep("do ", "", " end"), "inside each other"},
		"deep functions":     {deep("function f() ", "", " end"), "inside each other"},
		"deep ifs":           {"if x then " + deep("elseif x then ", "", "") + " end", "inside each other"},
		"deep ands":          {"return " + deep("x and ", "x", ""), "inside each other"},
		"many joins":         {"return " + deep("x..", "x", ""), "overflow"},
		"many constants": {"local t = {" + func() string {
			var b strings.Builder
			for i := 0; b.Len() < MaxSource/8; i++ {
				fmt.Fprintf(&b, "%d,", i)
			}
			return b.String()
		}() + "}; error('fine')", "fine"},
		"too many constants": {"local t = {" + func() string {
			var b strings.Builder
			for i := 0; b.Len() < MaxSource-60; i++ {
				fmt.Fprintf(&b, "%d,", i)
			}
			return b.String()
		}() + "}", "more than 16384 different"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Each takes a second or two at most; the rest is for a busy computer.
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			err := New(Options{}).Run(ctx, "big.lua", []byte(tc.src))
			require.NoError(t, ctx.Err())
			if tc.want == "" && err == nil {
				return
			}
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

// Odd uses that have broken the engine, or might. None may take the process
// down or leave the state unusable.
func TestOddities(t *testing.T) {
	for _, src := range []string{
		`coroutine.wrap(pcall)(coroutine.yield)`,
		`local co = coroutine.create(pcall); coroutine.resume(co, coroutine.yield, 1); coroutine.resume(co); coroutine.resume(co)`,
		`local co = coroutine.wrap(function() for _ in coroutine.yield do end end); co(); co(); co()`,
		`local t = setmetatable({}, {__index = function() return coroutine.yield() end})
		 local co = coroutine.create(function() return t.x, t.y end); for i = 1, 5 do coroutine.resume(co) end`,
		`local mt = {__lt = function() coroutine.yield() return true end}; local a, b = setmetatable({}, mt), setmetatable({}, mt)
		 local co = coroutine.create(function() table.sort({a, b, a, b}) end); for i = 1, 5 do coroutine.resume(co) end`,
		`coroutine.wrap(function() return coroutine.yield() end)()`,
		`local co = coroutine.create(coroutine.yield); for i = 1, 4 do coroutine.resume(co, i) end`,
		`local co = coroutine.create(coroutine.running); coroutine.resume(co)`,
		`local t = {1, 2, 3, 4, 5}; table.sort(t, function(a, b) table.remove(t); return a < b end)`,
		`local t = {1, 2, 3}; for k in pairs(t) do t[k] = nil; t[k + 10] = 1; if k > 100 then break end end`,
		`next({}, "no such key")`,
		`local t = {}; t[4194302] = 1; t[1e15] = 1; t[-1] = 1; t[0.5] = 1; t[math.huge] = 1; return #t`,
		`local t = {}; table.insert(t, 4194302, 1); table.insert(t, 1e15, 1); table.insert(t, -5, 1); table.remove(t, -1); table.remove(t, 1e15)`,
		`local t = {}; t[0/0] = 1`,
		`local t = setmetatable({}, {__metatable = "locked"}); setmetatable(t, {})`,
		`error(setmetatable({}, {__tostring = function() error("again") end}))`,
		`xpcall(error, error, "x")`, `xpcall(function() error() end, function() error() end)`,
		`tonumber("z", 99)`, `tonumber("1", 1)`, `tonumber(("9"):rep(1e6))`, `return tonumber("0x")`,
		`select(-1)`, `select(0, 1)`, `select(1e18, 1)`, `select(-1e18, 1)`,
		`unpack({}, -1e18, 1e18)`, `unpack({1}, 1, -1)`,
		`("x"):sub(-1e18, 1e18)`, `("x"):sub(1e18, -1e18)`, `("x"):byte(-1e18, 1e18)`, `("x"):byte(1e18)`,
		`string.char(-1, 1e18)`, `("x"):rep(-1e18)`, `("x"):find("x", -1e18)`, `("x"):find("x", 1e18)`, `("x"):gsub("x", "y", -1e18)`,
		`table.concat({}, "", -1e18, 1e18)`, `math.ldexp(1, 1e18)`, `os.date("%c", 1e18)`, `os.date("*t", -1e18)`,
		`os.time({year = 1e18, month = 1e18, day = 1e18})`,
		`rawset(_G, "print", nil); rawset(string, "find", nil); ("x"):find("x")`,
		`_G = nil; setmetatable(_ENV or {}, {})`,
		`ticketer = nil; ticketer.log.info("x")`,
		`for i = 1, 10, 0 do break end`, `for i = 0/0, 1 do end`,
		`return -"x"`, `return {} < {}`, `return {} + 1`, `return #5`, `return 1 < "2"`,
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		s := New(Options{})
		_, _ = s.Eval(ctx, "odd.lua", []byte(src))
		cancel()
		assert.NoError(t, s.Run(t.Context(), "next.lua", []byte(`
			local co = coroutine.wrap(function() coroutine.yield(1) end)
			assert(co() == 1 and pcall(error) == false)`)), src)
	}
}

// A long history of failed calls must leave nothing behind.
func TestState_DoesNotGrow(t *testing.T) {
	s := New(Options{})
	res, err := s.Eval(t.Context(), "a.lua", []byte(`return function() coroutine.wrap(function() error("x") end)() end`))
	require.NoError(t, err)
	for range 5000 {
		_, err := s.Call(t.Context(), res[0].(*Callback))
		require.Error(t, err)
	}
	assert.Zero(t, s.l.GetTop())
}

func TestTruncate(t *testing.T) {
	assert.Equal(t, "abc", Truncate("abc", 3))
	assert.Equal(t, "ab...", Truncate("abc", 2))
	assert.Equal(t, "é...", Truncate("éé", 3))
	assert.Equal(t, "\uFFFD", Truncate("\xff", 3))
}

func TestListDeclaration(t *testing.T) {
	read := func(src string) ([]any, error) {
		return ListDeclaration("p.lua", []byte(src), "ticketer.permissions")
	}
	got, err := read("-- comment\nticketer.permissions{ 'a', \"b\" }\nerror('never run')")
	require.NoError(t, err)
	assert.Equal(t, []any{"a", "b"}, got)
	got, err = read("ticketer.permissions{}")
	require.NoError(t, err)
	assert.Equal(t, []any{}, got, "not nil: it is there")
	got, err = read("ticketer.plugin{}")
	require.NoError(t, err)
	assert.Nil(t, got)
	for _, src := range []string{"ticketer.permissions(x)", "ticketer.permissions{ x }", "ticketer.permissions{ a = 'b' }", "ticketer.permissions{ {'a'} }", "ticketer.permissions({}, {})"} {
		_, err := read(src)
		assert.ErrorContains(t, err, "p.lua:1: ticketer.permissions takes", src)
	}
}

// Functions can be fields of a table only where that is expected.
func TestTakesCallbacks(t *testing.T) {
	var got []any
	keep := func(_ context.Context, args []any) ([]any, error) { got = args; return nil, nil }
	s := New(Options{Functions: map[string]Function{"yes": keep, "no": keep}, TakesCallbacks: map[string]bool{"yes": true}})
	run := func(src string) error { return s.Run(t.Context(), "x.lua", []byte(src)) }
	require.NoError(t, run(`ticketer.yes({ a = 1, f = function(x) return x + 1 end, list = { 1 } }, print)`))
	require.Len(t, got, 2)
	fields := got[0].(map[string]any)
	assert.Equal(t, 1.0, fields["a"])
	assert.Equal(t, []any{1.0}, fields["list"])
	assert.IsType(t, &Callback{}, got[1])
	res, err := s.Call(t.Context(), fields["f"].(*Callback), 2)
	require.NoError(t, err)
	assert.Equal(t, []any{3.0}, res)
	require.NoError(t, run(`ticketer.yes({ 1, 2 })`))
	assert.Equal(t, []any{[]any{1.0, 2.0}}, got)
	for _, src := range []string{`ticketer.no({ f = print })`, `ticketer.yes({ t = { f = print } })`, `ticketer.yes({ print })`} {
		assert.ErrorContains(t, run(src), "a function can't be used here", src)
	}
	assert.ErrorContains(t, run(`ticketer.yes({ 1, f = print })`), "a list or have names")
}
