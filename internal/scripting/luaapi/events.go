package luaapi

import (
	"context"
	"errors"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/scripting"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// eventPermissions says what a plugin needs for each event: the permission to
// read what is in it. An event that isn't listed can't be listened to.
var eventPermissions = map[api.EventType]string{
	api.TicketCreated:     scripting.TicketsRead,
	api.TicketUpdated:     scripting.TicketsRead,
	api.TicketMoved:       scripting.TicketsRead,
	api.TicketDeleted:     scripting.TicketsRead,
	api.ProjectCreated:    scripting.ProjectsRead,
	api.ProjectUpdated:    scripting.ProjectsRead,
	api.ProjectDeleted:    scripting.ProjectsRead,
	api.ColumnCreated:     scripting.ProjectsRead,
	api.ColumnUpdated:     scripting.ProjectsRead,
	api.ColumnReordered:   scripting.ProjectsRead,
	api.ColumnDeleted:     scripting.ProjectsRead,
	api.AgentStarted:      scripting.TicketsRead,
	api.AgentFailed:       scripting.TicketsRead,
	api.AgentChanged:      scripting.TicketsRead,
	api.AgentEnded:        scripting.TicketsRead,
	api.QuestionsAsked:    scripting.TicketsRead,
	api.QuestionsAnswered: scripting.TicketsRead,
	api.SpecProposed:      scripting.TicketsRead,
	api.SpecApproved:      scripting.TicketsRead,
}

// maxRemembered is how many events a listener remembers the results of.
const maxRemembered = 1000

var errHandler = errors.New("a handler of the plugin failed; the plugin's status says why")

func (a *pluginAPI) on(_ context.Context, in arguments) (any, error) {
	name, err := in.text(1, `an event, such as "ticket.moved"`)
	if err != nil {
		return nil, err
	}
	permission, ok := eventPermissions[api.EventType(name)]
	if !ok {
		return nil, in.wrong(1, "is %q, and there is no such event; there are %v", name, events.Types)
	}
	if err := a.plugin.Require(permission); err != nil {
		return nil, err
	}
	cb, err := in.callback(2)
	if err != nil {
		return nil, err
	}
	l := a.listener
	if l == nil {
		l = &listener{
			name: "plugin:" + a.plugin.Name(), dispatcher: a.svc.Events,
			handlers: map[api.EventType][]*scripting.Callback{}, results: map[string][]result{}, delivering: make(chan struct{}, 1),
		}
	}
	start, stop := func(context.Context) error { return nil }, func() {}
	if a.listener == nil {
		start, stop = l.start, l.stop
	}
	if err := a.plugin.WhileRunning(start, stop); err != nil {
		return nil, err // it is too late
	}
	a.listener = l
	l.handlers[api.EventType(name)] = append(l.handlers[api.EventType(name)], cb)
	return nil, nil
}

// listener is the event consumer of a plugin. It gives events to the handlers
// of the plugin, one at a time.
type listener struct {
	name       string // also its place in the event log, so it must never change
	dispatcher *events.Dispatcher
	handlers   map[api.EventType][]*scripting.Callback // set while the script loads

	// delivering holds a token during a delivery, and guards the rest. Unlike
	// with a mutex, waiting for it lets the time in a test's bubble go on.
	delivering chan struct{}
	stopped    bool
	// results are those of the latest events, by id and handler, so that a
	// handler that succeeded isn't called again if another one failed or the
	// event comes twice.
	results map[string][]result
	order   []string // the ids in results, oldest first
}

type result int

const (
	pending result = iota
	failed
	succeeded
)

func (l *listener) start(ctx context.Context) error { return l.dispatcher.Add(ctx, l) }

// stop lets a delivery in progress end. Remove would interrupt it, and the
// event would then come again.
func (l *listener) stop() {
	l.delivering <- struct{}{}
	l.stopped = true
	<-l.delivering
	l.dispatcher.Remove(l.name)
}

// Name implements events.Consumer.
func (l *listener) Name() string { return l.name }

// Handle implements events.Consumer.
func (l *listener) Handle(ctx context.Context, e api.Event) error {
	if len(l.handlers[e.Type]) == 0 {
		return nil
	}
	err := l.deliver(ctx, e)
	if errors.Is(err, scripting.ErrStopped) {
		<-ctx.Done() // the listener is about to be removed; the event comes again
	}
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (l *listener) deliver(ctx context.Context, e api.Event) error {
	l.delivering <- struct{}{}
	defer func() { <-l.delivering }()
	if l.stopped {
		return scripting.ErrStopped
	}
	// What the handlers do is a reaction to this event.
	ctx = context.WithValue(events.WithOrigin(ctx, e.Origin, e.Depth), eventKey{}, e.Id)
	results := l.resultsOf(e)
	var failure error
	for i, handler := range l.handlers[e.Type] {
		if results[i] == succeeded {
			continue
		}
		call := handler.Call
		if results[i] == failed {
			call = handler.Retry
		}
		_, err := call(ctx, e)
		switch {
		case err == nil:
			results[i] = succeeded
		case errors.Is(err, scripting.ErrStopped) || ctx.Err() != nil:
			return err
		case errors.Is(err, scripting.ErrBusy):
			failure = err
		default:
			results[i] = failed
			failure = errHandler // err may hold ticket contents
		}
	}
	return failure
}

func (l *listener) resultsOf(e api.Event) []result {
	r, ok := l.results[e.Id]
	if !ok {
		r = make([]result, len(l.handlers[e.Type]))
		l.results[e.Id] = r
		l.order = append(l.order, e.Id)
		if len(l.order) > maxRemembered {
			delete(l.results, l.order[0])
			l.order = l.order[1:]
		}
	}
	return r
}
