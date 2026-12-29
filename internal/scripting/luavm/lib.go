package luavm

import (
	"log/slog"
	"math"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	lua "github.com/yuin/gopher-lua"
)

// standard has the engine's own functions, by library and name. The engine
// doesn't export them, so they are read once from a state with everything in
// it. No script ever runs in that state. The base library is "_G".
var standard = sync.OnceValue(func() map[string]map[string]lua.LGFunction {
	l := lua.NewState()
	defer l.Close()
	out := map[string]map[string]lua.LGFunction{}
	for _, lib := range []string{"_G", "string", "table", "math", "coroutine", "os"} {
		out[lib] = map[string]lua.LGFunction{}
		l.GetGlobal(lib).(*lua.LTable).ForEach(func(k, v lua.LValue) {
			if fn, ok := v.(*lua.LFunction); ok {
				out[lib][k.String()] = fn.GFunction
			}
		})
	}
	// These two return a helper, which they keep as an upvalue.
	for _, name := range []string{"pairs", "ipairs"} {
		out["_G"][name+" helper"] = l.GetGlobal(name).(*lua.LFunction).Upvalues[0].Value().(*lua.LFunction).GFunction
	}
	return out
})

// pick returns the named functions. A name that isn't there would be a
// function missing from every script, so it panics.
func pick(from map[string]lua.LGFunction, names ...string) map[string]lua.LGFunction {
	out := make(map[string]lua.LGFunction, len(names))
	for _, name := range names {
		if from[name] == nil {
			panic("gopher-lua has no function " + name)
		}
		out[name] = from[name]
	}
	return out
}

// open gives the state its functions. Everything a script can reach is here.
func (s *State) open() {
	l, std := s.l, standard()

	base := pick(std["_G"], "assert", "error", "getmetatable", "next", "pcall", "rawequal", "rawget", "rawset",
		"select", "tonumber", "type", "unpack", "xpcall")
	base["setmetatable"] = func(l *lua.LState) int {
		l.CheckTable(1) // the engine would change the metatable of all strings, or of all numbers
		return std["_G"]["setmetatable"](l)
	}
	base["tostring"] = func(l *lua.LState) int {
		l.Push(toString(l, l.CheckAny(1)))
		return 1
	}
	base["print"] = s.logFunction(slog.LevelInfo)
	base["require"] = s.require
	for name, fn := range base {
		l.SetGlobal(name, l.NewFunction(fn))
	}
	for _, name := range []string{"pairs", "ipairs"} {
		l.SetGlobal(name, l.NewClosure(std["_G"][name], l.NewFunction(std["_G"][name+" helper"])))
	}
	l.SetGlobal("_G", l.G.Global)
	l.SetGlobal("_VERSION", lua.LString(lua.LuaVersion))

	library := func(name string, functions map[string]lua.LGFunction) *lua.LTable {
		t := l.NewTable()
		for name, fn := range functions {
			t.RawSetString(name, l.NewFunction(fn))
		}
		l.SetGlobal(name, t)
		return t
	}

	str := library("string", s.strings(std["string"]))
	meta := l.NewTable()
	meta.RawSetString("__index", str)
	meta.RawSetString("__metatable", lua.LFalse) // hidden from getmetatable
	l.SetMetatable(lua.LString(""), meta)

	table := pick(std["table"], "getn", "maxn", "remove")
	table["concat"] = s.tableConcat
	table["insert"] = func(l *lua.LState) int {
		if l.CheckTable(1).Len() >= lua.MaxArrayIndex-1 {
			l.RaiseError("the list has more than %d items", lua.MaxArrayIndex-1)
		}
		return std["table"]["insert"](l)
	}
	table["sort"] = s.tableSort
	library("table", table)

	numbers := pick(std["math"], "abs", "acos", "asin", "atan", "atan2", "ceil", "cos", "cosh", "deg", "exp", "floor",
		"fmod", "frexp", "ldexp", "log", "log10", "max", "min", "mod", "modf", "pow", "rad", "sin", "sinh", "sqrt", "tan", "tanh")
	numbers["random"] = s.mathRandom
	numbers["randomseed"] = func(l *lua.LState) int { // the engine's seeds the whole process
		s.random = rand.New(rand.NewPCG(math.Float64bits(float64(l.CheckNumber(1))), 0))
		return 0
	}
	t := library("math", numbers)
	t.RawSetString("pi", lua.LNumber(math.Pi))
	t.RawSetString("huge", lua.LNumber(math.Inf(1)))

	coroutines := pick(std["coroutine"], "running")
	coroutines["create"] = s.coCreate
	coroutines["resume"] = coResume
	coroutines["status"] = coStatus
	coroutines["wrap"] = s.coWrap
	coroutines["yield"] = coYield
	library("coroutine", coroutines)

	clock := pick(std["os"], "difftime", "time")
	clock["clock"] = func(l *lua.LState) int { // since the script was loaded
		l.Push(lua.LNumber(time.Since(s.began).Seconds()))
		return 1
	}
	clock["date"] = func(l *lua.LState) int {
		if len(l.OptString(1, "")) > 256 { // the engine recurses into it
			l.ArgError(1, "the format is longer than 256 bytes")
		}
		return std["os"]["date"](l)
	}
	library("os", clock)

	s.concats = l.NewFunction(s.concat)
	s.openTicketer()
}

// openTicketer adds the global table "ticketer".
func (s *State) openTicketer() {
	root := s.l.NewTable()
	s.l.SetGlobal("ticketer", root)
	for name, v := range s.opts.Values {
		lv, err := s.toLua(v)
		if err != nil {
			panic(err) // a mistake in the program
		}
		root.RawSetString(name, lv)
	}
	functions := map[string]lua.LGFunction{
		"log.info":  s.logFunction(slog.LevelInfo),
		"log.warn":  s.logFunction(slog.LevelWarn),
		"log.error": s.logFunction(slog.LevelError),
	}
	for name, fn := range s.opts.Functions {
		functions[name] = s.goFunction(name, fn)
	}
	for name, fn := range functions {
		t, parts := root, strings.Split(name, ".")
		for _, part := range parts[:len(parts)-1] {
			next, ok := t.RawGetString(part).(*lua.LTable)
			if !ok {
				next = s.l.NewTable()
				t.RawSetString(part, next)
			}
			t = next
		}
		t.RawSetString(parts[len(parts)-1], s.l.NewFunction(fn))
	}
}

func toString(l *lua.LState, v lua.LValue) lua.LString {
	s, ok := l.ToStringMeta(v).(lua.LString)
	if !ok {
		l.RaiseError("'__tostring' must return a string")
	}
	return s
}

// logFunction logs its arguments like print does, separated by a space.
func (s *State) logFunction(level slog.Level) lua.LGFunction {
	return func(l *lua.LState) int {
		var out strings.Builder
		for i := 1; i <= l.GetTop() && out.Len() < 64<<10; i++ {
			if i > 1 {
				out.WriteByte(' ')
			}
			out.WriteString(string(toString(l, l.Get(i))))
		}
		if s.opts.Log != nil {
			s.opts.Log(level, out.String())
		}
		return 0
	}
}

// require runs a module once and returns what it returned.
func (s *State) require(l *lua.LState) int {
	name := l.CheckString(1)
	if v, ok := s.modules[name]; ok {
		if v == nil {
			l.RaiseError("module '%s' requires itself, or failed to load before", Truncate(name, 100))
		}
		l.Push(v)
		return 1
	}
	if s.opts.Module == nil {
		l.RaiseError("there are no modules here")
	}
	file, src, err := s.opts.Module(name)
	if err != nil {
		l.RaiseError("module '%s': %s", Truncate(name, 100), err.Error())
	}
	proto, err := compile(file, src)
	if err != nil {
		l.RaiseError("module '%s': %s", name, err.Error())
	}
	s.modules[name] = nil
	l.Push(l.NewFunctionFromProto(proto))
	l.Push(s.concats)
	l.Call(1, 1)
	l.Push(lua.LString(name))
	l.Call(1, 1)
	v := l.Get(-1)
	if v == lua.LNil {
		v = lua.LTrue
	}
	s.modules[name] = v
	l.Push(v)
	return 1
}

func (s *State) tableConcat(l *lua.LState) int {
	t, sep := l.CheckTable(1), l.OptString(2, "")
	first, last := l.OptInt(3, 1), l.OptInt(4, t.Len())
	var out strings.Builder
	for i := first; i <= last; i++ {
		v := t.RawGetInt(i)
		if !lua.LVCanConvToString(v) {
			l.RaiseError("invalid value (%s) at index %d in table for 'concat'", v.Type().String(), i)
		}
		out.WriteString(v.String())
		if i < last {
			out.WriteString(sep)
		}
		checkSize(l, out.Len())
		s.step(l, 1+(len(sep)>>10))
	}
	l.Push(lua.LString(out.String()))
	return 1
}

// tableSort sorts a copy, so an error, or a comparison that changes the table,
// does no harm.
func (s *State) tableSort(l *lua.LState) int {
	t := l.CheckTable(1)
	less := l.LessThan
	if l.GetTop() > 1 && l.Get(2) != lua.LNil {
		fn := l.CheckFunction(2)
		less = func(a, b lua.LValue) bool {
			l.Push(fn)
			l.Push(a)
			l.Push(b)
			l.Call(2, 1)
			res := lua.LVAsBool(l.Get(-1))
			l.Pop(1)
			return res
		}
	}
	items := make([]lua.LValue, t.Len())
	for i := range items {
		if items[i] = t.RawGetInt(i + 1); items[i] == lua.LNil {
			l.RaiseError("the list has gaps")
		}
	}
	sort.Slice(items, func(i, j int) bool {
		s.step(l, 16+max(textLen(items[i]), textLen(items[j]))/16)
		return less(items[i], items[j])
	})
	for i, v := range items {
		t.RawSetInt(i+1, v)
	}
	return 0
}

// textLen is how much there is to compare.
func textLen(v lua.LValue) int {
	text, _ := v.(lua.LString)
	return len(text)
}

func (s *State) mathRandom(l *lua.LState) int {
	low, high := int64(1), int64(0)
	switch l.GetTop() {
	case 0:
		l.Push(lua.LNumber(s.random.Float64()))
		return 1
	case 1:
		high = integer(l, 1)
	default:
		low, high = integer(l, 1), integer(l, 2)
	}
	if high < low {
		l.RaiseError("math.random: the interval is empty")
	}
	l.Push(lua.LNumber(low + s.random.Int64N(high-low+1)))
	return 1
}

func (s *State) coCreate(l *lua.LState) int {
	// The engine would derive a context for the thread from the current call's,
	// and the coroutine couldn't be resumed in the next call. Without one it
	// derives none.
	l.RemoveContext()
	n := standard()["coroutine"]["create"](l)
	l.SetContext(s.ctx)
	l.Get(-1).(*lua.LState).SetContext(s.ctx)
	return n
}

// coResume adds two checks. Resuming a coroutine that waits for the current
// one corrupts the engine's state, and each level takes from the Go stack.
func coResume(l *lua.LState) int {
	thread := l.CheckThread(1)
	waiting := waitingFor(l)
	switch {
	case thread != l && slices.Contains(waiting, thread):
		l.Push(lua.LFalse)
		l.Push(lua.LString("can not resume a coroutine that is waiting for this one"))
		return 2
	case len(waiting) > maxCoroutineDepth:
		l.Push(lua.LFalse)
		l.Push(lua.LString("too many coroutines inside each other"))
		return 2
	}
	return standard()["coroutine"]["resume"](l)
}

// waitingFor returns the thread and those waiting for it, up to the main one.
func waitingFor(l *lua.LState) []*lua.LState {
	var out []*lua.LState
	for ; l != nil; l = l.Parent {
		out = append(out, l)
	}
	return out
}

func coStatus(l *lua.LState) int {
	thread := l.CheckThread(1)
	status := "suspended"
	switch {
	case thread.Dead:
		status = "dead"
	case thread == l:
		status = "running"
	case slices.Contains(waitingFor(l), thread):
		status = "normal"
	}
	l.Push(lua.LString(status))
	return 1
}

func (s *State) coWrap(l *lua.LState) int {
	s.coCreate(l)
	thread := l.Get(-1)
	l.Push(l.NewFunction(func(l *lua.LState) int {
		l.Insert(thread, 1)
		n := coResume(l)
		if n > 0 && !lua.LVAsBool(l.Get(-n)) {
			l.Error(l.Get(-1), 0)
		}
		return n - 1
	}))
	return 1
}

// coYield refuses to yield through a Go function such as pcall, which the
// engine gets wrong without noticing. C Lua refuses it too.
func coYield(l *lua.LState) int {
	for level := 1; ; level++ {
		frame, ok := l.GetStack(level)
		if !ok {
			return standard()["coroutine"]["yield"](l)
		}
		if _, err := l.GetInfo("S", frame, lua.LNil); err == nil && frame.What == "G" {
			l.RaiseError("attempt to yield across pcall or another built-in function")
		}
	}
}
