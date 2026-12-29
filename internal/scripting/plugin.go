package scripting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
)

// Limits bound what a plugin can use. Zero values mean the default.
type Limits struct {
	// Timeout is how long a call may take, loading the plugin included.
	// Default 5 s.
	Timeout time.Duration
	// Grace is how much longer a call that can't be interrupted gets before
	// the plugin is given up. Default 1 s.
	Grace time.Duration
	// Failures is how many calls in a row may fail before the plugin is
	// stopped. Default 5.
	Failures int
	// Queue is how many calls may wait. Default 32.
	Queue int
	// Memory is how many bytes the whole process may grow by during a call. It
	// is a guess at what the plugin uses, not a limit. Default 512 MiB.
	Memory uint64
}

func (l Limits) withDefaults() Limits {
	if l.Timeout == 0 {
		l.Timeout = 5 * time.Second
	}
	if l.Grace == 0 {
		l.Grace = time.Second
	}
	if l.Failures == 0 {
		l.Failures = 5
	}
	if l.Queue == 0 {
		l.Queue = 32
	}
	if l.Memory == 0 {
		l.Memory = 512 << 20
	}
	return l
}

var (
	// ErrStopped means that the plugin is no longer running, or no longer this
	// version of it.
	ErrStopped = errors.New("the plugin was stopped")
	// ErrBusy means that too many calls are waiting for the plugin.
	ErrBusy = errors.New("the plugin has too many calls waiting")

	errStuck  = errors.New("a call didn't end when it had to")
	errMemory = errors.New("used too much memory")
)

// Function is a Go function that plugins can call as ticketer.<Name>. Call
// gets nil, bool, float64, string, []any, map[string]any or *Callback values.
// Its results are converted, by way of JSON if need be. An error becomes nil
// and a message in the script, or is thrown if it comes from Raise.
//
// ctx has the values of the context given to Callback.Call, and ends with the
// call. Call must return soon after that. Changes made with ctx have the plugin
// as their origin; see Callback.Call about their depth.
type Function struct {
	Name string
	// Permission is needed to call it. Empty means none is, or that Call
	// checks with Plugin.Require or RequireNetwork.
	Permission string
	// Lasting marks one that has the plugin called later, such as by a timer. A
	// script that runs once can't use it. The fields of a table that it is given
	// can be functions too.
	Lasting bool
	Call    func(ctx context.Context, args []any) ([]any, error)
}

// API gives a plugin its functions. It is called once for each version of a
// plugin that is loaded, before the script runs, so what the functions keep in
// a closure belongs to that version alone.
type API func(p *Plugin) []Function

// Raise makes a Function throw err in the script. It is for mistakes in the
// script, such as a wrong argument.
func Raise(err error) error { return luavm.Raise(err) }

// Plugin is one loaded version of a plugin, or a script that runs once. A
// goroutine of its own runs its script, one call at a time.
type Plugin struct {
	kind        Kind
	name        string
	origin      string // of what it changes
	once        bool   // it is a script that runs once
	permissions []string
	limits      Limits
	state       *luavm.State // for the goroutine only
	log         output       // for the goroutine only
	failures    int          // in a row; for the goroutine only
	loading     bool         // failures while loading aren't counted
	hooks       []hook
	started     int             // how many hooks are
	actions     map[string]bool // the names it registered

	// failed is told about each failed call, and whether the plugin must stop
	// because of it. It must not block.
	failed func(p *Plugin, message string, fatal bool)

	calls   chan *call
	ctx     context.Context // ends calls in progress
	cancel  context.CancelFunc
	retired chan struct{} // closed to take no more calls
	retire  func()
	gone    chan struct{} // closed when the goroutine has ended or is given up
	giveUp  func()
	stuck   atomic.Bool // it was given up
}

type hook struct {
	ready func() error // whether start would work now; may be nil
	start func(ctx context.Context) error
	stop  func()
}

// output takes what a script logs.
type output interface {
	write(level slog.Level, message string)
	// allow reports whether there may be one more message now, and counts it.
	allow() bool
	// flush is called at the end.
	flush()
}

// setup is what a Plugin is made of.
type setup struct {
	kind        Kind // Plugins by default
	name        string
	once        bool
	permissions []string
	limits      Limits
	lua         luavm.Options
	apis        []API
	log         output
	// failed: see Plugin.failed. It may be nil.
	failed func(p *Plugin, message string, fatal bool)
}

type call struct {
	ctx    context.Context
	run    func(ctx context.Context) ([]any, error)
	again  bool        // it failed before
	taken  atomic.Bool // by the goroutine to run it, or by the caller to skip it
	done   chan struct{}
	result []any
	err    error
}

// newPlugin starts the goroutine of a plugin that has run nothing yet. It is
// loading until loading is set to false, which must happen between two calls.
// Whoever makes one must stop it.
func newPlugin(s setup) *Plugin {
	if s.kind.noun == "" {
		s.kind = Plugins
	}
	p := &Plugin{
		kind: s.kind, name: s.name, origin: s.kind.Origin(s.name), once: s.once, permissions: s.permissions, limits: s.limits, log: s.log,
		calls:   make(chan *call, s.limits.Queue),
		retired: make(chan struct{}),
		gone:    make(chan struct{}),
		failed:  s.failed,
		loading: true,
	}
	if p.once {
		p.origin = events.OriginScript
	}
	if p.log == nil {
		p.log = newScriptLog(s.kind.noun, s.name)
	}
	if p.failed == nil {
		p.failed = func(*Plugin, string, bool) {}
	}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.retire = sync.OnceFunc(func() { close(p.retired) })
	p.giveUp = sync.OnceFunc(func() { close(p.gone) })
	opts := s.lua
	opts.Log = p.log.write
	opts.Functions = maps.Clone(opts.Functions)
	if opts.Functions == nil {
		opts.Functions = map[string]luavm.Function{}
	}
	opts.TakesCallbacks = map[string]bool{}
	for _, api := range s.apis {
		for _, fn := range api(p) {
			opts.Functions[fn.Name] = p.function(fn)
			opts.TakesCallbacks[fn.Name] = fn.Lasting
		}
	}
	p.state = luavm.New(opts)
	go p.run()
	return p
}

// Name is the plugin's name. It is unique among the running plugins. A script
// that runs once is called "script".
func (p *Plugin) Name() string { return p.name }

// Origin is what events say about what the plugin changes.
func (p *Plugin) Origin() string { return p.origin }

// Cancelled is closed when the plugin has to end at once, without waiting for
// what it is doing, and when it has ended.
func (p *Plugin) Cancelled() <-chan struct{} { return p.ctx.Done() }

// Retired reports whether the plugin takes no more calls. After a failure that
// stops it, that is so before the call returns.
func (p *Plugin) Retired() bool {
	select {
	case <-p.retired:
		return true
	default:
		return false
	}
}

// WhileRunning runs start when this version of the plugin takes over, after
// its script has run and the previous version has ended, and stop when it
// ends. It is for what makes calls to the plugin, such as events and timers:
// a version that fails to load never gets that far. An API function may use it
// while the script loads, and not later.
//
// stop must see to it that there are no more calls, and may wait for those in
// progress to end.
func (p *Plugin) WhileRunning(start func(ctx context.Context) error, stop func()) error {
	return p.whileRunning(nil, start, stop)
}

// whileRunning is WhileRunning for a start that fails if something isn't free.
// ready says whether it is. While it returns an error, the new version doesn't
// take over, and the previous one goes on.
func (p *Plugin) whileRunning(ready func() error, start func(ctx context.Context) error, stop func()) error {
	if p.once {
		return errOnce("this")
	}
	if !p.loading {
		return Raise(errors.New("this can only be used while the " + p.kind.noun + " is loaded, not later in a function"))
	}
	p.hooks = append(p.hooks, hook{ready, start, stop})
	return nil
}

// ready reports whether start would work now, as far as is known.
func (p *Plugin) ready() error {
	for _, h := range p.hooks {
		if h.ready != nil {
			if err := h.ready(); err != nil {
				return err
			}
		}
	}
	return nil
}

func errOnce(function string) error {
	return Raise(fmt.Errorf("%s can't be used here: a script that is run with \"ticketer run\" ends at once, so nothing could call it later. Only a plugin can use it", function))
}

// Require returns an error to throw if the plugin lacks a permission.
func (p *Plugin) Require(permission string) error {
	if covers(p.permissions, []string{permission}) {
		return nil
	}
	return p.missing(permission)
}

// RequireNetwork returns an error to throw if the plugin may not connect to a
// host and port. network:<host> covers the ports 80 and 443, and
// network:<host>:<port> covers that one.
func (p *Plugin) RequireNetwork(host string, port int) error {
	if allowsNetwork(p.permissions, host, port) {
		return nil
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]" // as a permission has it
	}
	if port == 80 || port == 443 {
		return p.missing(networkPrefix + host)
	}
	return p.missing(fmt.Sprintf("%s%s:%d", networkPrefix, host, port))
}

// Report puts a problem in the plugin's status and in the log, without counting
// it as a failure. message must not hold ticket contents. Only a Function may
// use it, during a call.
func (p *Plugin) Report(message string) {
	if p.log.allow() {
		p.failed(p, message, false)
	}
}

func (p *Plugin) missing(permission string) error {
	if p.once {
		return Raise(fmt.Errorf("the script has no permission %q: run it with --allow %s", permission, permission))
	}
	where := "permissions in " + p.kind.declare
	if p.kind.listed {
		where = p.kind.declare
	}
	return Raise(fmt.Errorf("the %[1]s %[2]q has no permission %[3]q: add it to %[4]s{...} at the top of the %[1]s, then enable the %[1]s again", p.kind.noun, p.name, permission, where))
}

// function adds what every Function has: the permission, and callbacks that
// know their plugin.
func (p *Plugin) function(fn Function) luavm.Function {
	return func(ctx context.Context, args []any) ([]any, error) {
		if fn.Lasting && p.once {
			return nil, errOnce("ticketer." + fn.Name)
		}
		if fn.Permission != "" {
			if err := p.Require(fn.Permission); err != nil {
				return nil, err
			}
		}
		for i, arg := range args {
			switch arg := arg.(type) {
			case *luavm.Callback:
				args[i] = &Callback{p, arg}
			case map[string]any:
				for key, value := range arg {
					if cb, ok := value.(*luavm.Callback); ok {
						arg[key] = &Callback{p, cb}
					}
				}
			}
		}
		return fn.Call(ctx, args)
	}
}

// Callback is a function of a script.
type Callback struct {
	plugin *Plugin
	fn     *luavm.Callback
}

// Call calls the function, when the calls before it have ended, and returns
// its results. The error is ErrStopped, ErrBusy, that of ctx, or what went
// wrong in the script. That last one is the plugin author's text, which may
// hold ticket contents: the plugin's status has it, so don't store or log it
// elsewhere.
//
// What the plugin changes during the call is a reaction to what ctx stands for,
// and gets a depth of one more. For a call because of an event, pass
// events.WithOrigin with the origin and depth of the event. Without that, ctx
// stands for a person or agent.
func (c *Callback) Call(ctx context.Context, args ...any) ([]any, error) {
	return c.call(ctx, false, args)
}

// Retry is Call for something that has failed before. If it fails again, that
// doesn't count as one more of the failures in a row that stop the plugin.
func (c *Callback) Retry(ctx context.Context, args ...any) ([]any, error) {
	return c.call(ctx, true, args)
}

func (c *Callback) call(ctx context.Context, again bool, args []any) ([]any, error) {
	return c.plugin.do(ctx, again, func(ctx context.Context) ([]any, error) {
		return c.plugin.state.Call(ctx, c.fn, args...)
	})
}

type insideKey struct{ *Plugin }

// do has the plugin's goroutine run fn, and waits for the result. again says
// that it failed before.
func (p *Plugin) do(ctx context.Context, again bool, fn func(context.Context) ([]any, error)) ([]any, error) {
	if ctx.Value(insideKey{p}) != nil {
		return nil, errors.New("a plugin can't wait for a call to itself")
	}
	c := &call{ctx: ctx, run: fn, again: again, done: make(chan struct{})}
	select {
	case <-p.retired:
		return nil, ErrStopped
	default:
	}
	select {
	case p.calls <- c:
	default:
		return nil, ErrBusy
	}
	select {
	case <-c.done:
		return c.result, c.err
	case <-p.gone:
	case <-ctx.Done():
		if c.taken.CompareAndSwap(false, true) {
			return nil, context.Cause(ctx)
		}
		select {
		case <-c.done:
			return c.result, c.err
		case <-p.gone:
		case <-time.After(p.limits.Grace):
			return nil, context.Cause(ctx)
		}
	}
	// It may have been the last call before the end.
	select {
	case <-c.done:
		return c.result, c.err
	default:
	}
	if p.stuck.Load() {
		return nil, errStuck
	}
	return nil, ErrStopped
}

func (p *Plugin) run() {
	defer p.giveUp()
	defer p.cancel()
	defer func() { p.log.flush() }()
	for {
		select {
		case <-p.retired:
			return
		default:
		}
		select {
		case <-p.retired:
			return
		case c := <-p.calls:
			if c.taken.CompareAndSwap(false, true) {
				p.execute(c)
			}
		}
	}
}

// execute runs one call under the limits.
func (p *Plugin) execute(c *call) {
	defer close(c.done)
	ctx, cancel := context.WithCancelCause(events.Reacting(context.WithValue(c.ctx, insideKey{p}, true), p.origin))
	defer cancel(nil)
	defer context.AfterFunc(p.ctx, func() { cancel(ErrStopped) })()

	errTimeout := fmt.Errorf("stopped after %s", p.limits.Timeout)
	limited, release := context.WithTimeoutCause(ctx, p.limits.Timeout, errTimeout)
	defer release()
	stuck := time.AfterFunc(p.limits.Timeout+p.limits.Grace, func() {
		// Nothing can end the goroutine. The plugin is over without it, and it
		// ends if the call ever does.
		p.stuck.Store(true)
		p.retire()
		p.failed(p, errStuck.Error(), true)
		p.giveUp()
	})
	defer stuck.Stop()
	go watchMemory(limited, p.limits.Memory, func() { cancel(errMemory) })

	c.result, c.err = c.run(limited)
	// The script may have caught the end of its context, and it has no say in
	// that.
	cause := context.Cause(limited)
	switch {
	case cause == nil && c.err == nil:
		p.failures = 0
		return
	case cause != nil && !errors.Is(cause, errTimeout) && !errors.Is(cause, errMemory):
		c.err = cause // stopped from outside: not the plugin's fault
		return
	case cause != nil && c.err == nil:
		c.err = cause
	}
	c.result = nil
	if !c.again {
		p.failures++
	}
	fatal := !p.loading && (errors.Is(cause, errMemory) || p.failures >= p.limits.Failures)
	if fatal {
		p.retire()
	}
	p.failed(p, c.err.Error(), fatal)
}

// watchMemory calls stop if the process grows by more than limit before ctx is
// done. The engine can't say how much memory a script uses, so whatever else
// the daemon does in that time counts too.
func watchMemory(ctx context.Context, limit uint64, stop func()) {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	before := heapSize()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if heapSize() > before+limit {
				stop()
				return
			}
		}
	}
}

// heapSize is how many bytes the live objects take up, and the dead ones that
// aren't collected yet.
func heapSize() uint64 {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	return sample[0].Value.Uint64()
}

// start runs the hooks that WhileRunning collected.
func (p *Plugin) start(ctx context.Context) error {
	for i, h := range p.hooks {
		if err := h.start(ctx); err != nil {
			return err
		}
		p.started = i + 1
	}
	return nil
}

// stop undoes start, ends the plugin and waits for it. The call in progress
// may finish, unless the plugin was cancelled.
func (p *Plugin) stop() {
	for ; p.started > 0; p.started-- {
		p.hooks[p.started-1].stop()
	}
	p.retire()
	<-p.gone
}
