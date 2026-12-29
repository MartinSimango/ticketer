// Package luavm runs untrusted Lua 5.1 code in a sandbox. It is the only
// package that knows the engine, gopher-lua: nothing it exports mentions it.
//
// The sandbox is made of what is added, not of what is removed: a new state
// has no functions at all, and gets those listed in lib.go. What the engine
// can't bound or interrupt is replaced; see compile.go, pattern.go and
// strings.go. There is no hard limit on memory, because the engine has none.
package luavm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/debug"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"
)

const (
	// MaxSource is the size limit of a script file.
	MaxSource = 256 << 10
	// maxString is the size limit of a text a script makes.
	maxString = 8 << 20
	// maxCallDepth is how deep calls may be nested.
	maxCallDepth = 200
	// maxCoroutineDepth is how many coroutines may be waiting for each other.
	// Each has its own call depth, and they share the Go stack.
	maxCoroutineDepth = 50
	// maxRegistry bounds the engine's stack of values: locals, arguments and
	// what a function such as unpack returns.
	maxRegistry = 64 << 10
	// maxError is the size limit of an error message.
	maxError = 2 << 10
)

func init() {
	// A list is stored up to its highest index. By default, t[67108863] = 1
	// takes a gigabyte at once.
	lua.MaxArrayIndex = 4 << 20
}

// Error is what went wrong in a script, with its file and line if known.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

func newError(message string) *Error {
	return &Error{Message: Truncate(message, maxError)}
}

// Truncate shortens text to about limit bytes, and makes it valid UTF-8.
func Truncate(text string, limit int) string {
	if len(text) <= limit {
		return strings.ToValidUTF8(text, "\uFFFD")
	}
	cut := limit
	for cut > limit-4 && text[cut]&0xC0 == 0x80 { // inside a character
		cut--
	}
	return strings.ToValidUTF8(text[:cut], "\uFFFD") + "..."
}

// raised is an error that a Function throws.
type raised struct{ error }

func (e raised) Unwrap() error { return e.error }

// Raise makes a Function throw err in the script, instead of returning nil
// and the message. It is for mistakes in the script, such as a wrong argument.
func Raise(err error) error { return raised{err} }

// Function is a Go function that scripts can call. The arguments are nil,
// bool, float64, string, []any, map[string]any or *Callback; an empty table is
// a map. Results are converted by way of JSON if they are something else. An
// error gives the script nil and the message. It must return soon after ctx is
// done.
type Function func(ctx context.Context, args []any) ([]any, error)

// Callback is a function of a script.
type Callback struct{ fn *lua.LFunction }

// Options says what a script has besides the standard functions.
type Options struct {
	// Functions are the members of the global table "ticketer", by name. Dots
	// make tables: "log.info".
	Functions map[string]Function
	// TakesCallbacks names the Functions whose arguments can also be tables with
	// functions as named fields. They get those as *Callback.
	TakesCallbacks map[string]bool
	// Values are more members of it.
	Values map[string]any
	// Log gets what the script prints and logs, not yet shortened.
	Log func(level slog.Level, message string)
	// Module finds a module for require. Without it there are none.
	Module func(name string) (file string, src []byte, err error)
}

// State is one isolated Lua state. It must be used by one goroutine at a time.
type State struct {
	opts    Options
	l       *lua.LState
	ctx     *callContext
	concats *lua.LFunction
	modules map[string]lua.LValue // nil while loading
	random  *rand.Rand
	began   time.Time
	steps   int
}

// callContext is the context of the call in progress. The engine keeps it, in
// each coroutine too, and asks it before every instruction. Its error is the
// cause, so that a script's error says why it was stopped.
type callContext struct{ context.Context }

func (c *callContext) Err() error { return context.Cause(c.Context) }

// New returns a state that has run nothing yet.
func New(opts Options) *State {
	s := &State{
		opts: opts,
		l: lua.NewState(lua.Options{
			SkipOpenLibs:     true,
			CallStackSize:    maxCallDepth,
			RegistrySize:     1 << 10,
			RegistryGrowStep: 4 << 10,
			RegistryMaxSize:  maxRegistry,
		}),
		ctx:     &callContext{context.Background()},
		modules: map[string]lua.LValue{},
		random:  rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())),
		began:   time.Now(),
	}
	s.l.SetContext(s.ctx)
	s.open()
	return s
}

// Run runs a script. If ctx ends, so does the script, but it may have caught
// that: check ctx too, even if there is no error.
func (s *State) Run(ctx context.Context, file string, src []byte) error {
	return s.protect(ctx, func() error {
		main, err := s.load(file, src)
		if err != nil {
			return err
		}
		s.l.Push(main)
		return s.l.PCall(0, 0, nil)
	})
}

// Eval is Run for a script that returns values.
func (s *State) Eval(ctx context.Context, file string, src []byte) (results []any, err error) {
	err = s.protect(ctx, func() error {
		main, err := s.load(file, src)
		if err != nil {
			return err
		}
		results, err = s.call(main, nil)
		return err
	})
	return results, err
}

// Call calls a function of the script. See Run about ctx.
func (s *State) Call(ctx context.Context, cb *Callback, args ...any) (results []any, err error) {
	err = s.protect(ctx, func() error {
		var err error
		results, err = s.call(cb.fn, args)
		return err
	})
	return results, err
}

func (s *State) call(fn *lua.LFunction, args []any) ([]any, error) {
	s.l.Push(fn)
	for _, arg := range args {
		v, err := s.toLua(arg)
		if err != nil {
			return nil, err
		}
		s.l.Push(v)
	}
	if err := s.l.PCall(len(args), lua.MultRet, nil); err != nil {
		return nil, err
	}
	results := make([]any, 0, s.l.GetTop())
	for i := range s.l.GetTop() {
		v, err := toGo(s.l.Get(i+1), false)
		if err != nil {
			return nil, fmt.Errorf("result %d: %w", i+1, err)
		}
		results = append(results, v)
	}
	return results, nil
}

// load compiles a script and returns its main function.
func (s *State) load(file string, src []byte) (*lua.LFunction, error) {
	proto, err := compile(file, src)
	if err != nil {
		return nil, err
	}
	s.l.Push(s.l.NewFunctionFromProto(proto))
	s.l.Push(s.concats)
	if err := s.l.PCall(1, 1, nil); err != nil {
		return nil, err
	}
	main := s.l.Get(-1).(*lua.LFunction)
	s.l.Pop(1)
	return main, nil
}

// protect runs fn, which uses the engine, and turns what goes wrong into an
// Error.
func (s *State) protect(ctx context.Context, fn func() error) (err error) {
	s.ctx.Context = ctx
	defer func() {
		if v := recover(); v != nil {
			slog.Error("the Lua engine panicked", "error", fmt.Sprintf("%T", v), "stack", string(debug.Stack()))
			err = &Error{Message: "internal error in the Lua engine"}
		}
		s.l.SetTop(0)
		s.l.G.CurrentThread = s.l // an error leaves the coroutine it came from
		s.ctx.Context = context.Background()
	}()
	err = fn()
	var own *Error
	var thrown *lua.ApiError
	switch {
	case err == nil || errors.As(err, &own):
		return err
	case errors.As(err, &thrown):
		return newError(describe(thrown.Object))
	}
	return newError(err.Error())
}

// describe is the message of a thrown value.
func describe(v lua.LValue) string {
	switch v := v.(type) {
	case lua.LString, lua.LNumber:
		return v.String()
	case *lua.LTable:
		if m, ok := v.RawGetString("message").(lua.LString); ok {
			return string(m)
		}
	}
	return "the script threw a " + v.Type().String() + " value"
}

// step counts n steps of work done by a Go function, and ends it with an error
// if the call must end.
func (s *State) step(l *lua.LState, n int) {
	if s.steps += n; s.steps < 1<<12 {
		return
	}
	s.steps = 0
	if err := s.ctx.Err(); err != nil {
		l.RaiseError("%s", err.Error())
	}
}

// goFunction makes a Function callable from Lua.
func (s *State) goFunction(name string, fn Function) lua.LGFunction {
	return func(l *lua.LState) int {
		args := make([]any, l.GetTop())
		for i := range args {
			v, err := toGo(l.Get(i+1), s.opts.TakesCallbacks[name])
			if err != nil {
				l.RaiseError("argument %d of ticketer.%s: %s", i+1, name, err.Error())
			}
			args[i] = v
		}
		results, err := s.callGo(name, fn, args)
		var throw raised
		if errors.As(err, &throw) {
			l.RaiseError("%s", err.Error())
		}
		if err != nil {
			l.Push(lua.LNil)
			l.Push(lua.LString(err.Error()))
			return 2
		}
		for _, r := range results {
			v, err := s.toLua(r)
			if err != nil {
				l.RaiseError("result of ticketer.%s: %s", name, err.Error())
			}
			l.Push(v)
		}
		return len(results)
	}
}

func (s *State) callGo(name string, fn Function, args []any) (results []any, err error) {
	defer func() {
		if v := recover(); v != nil {
			// The value may hold ticket contents, so only its type is logged.
			slog.Error("a function for scripts panicked", "function", name, "panic", fmt.Sprintf("%T", v), "stack", string(debug.Stack()))
			err = Raise(fmt.Errorf("internal error in ticketer.%s", name))
		}
	}()
	return fn(s.ctx.Context, args)
}
