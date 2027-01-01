// Package agents starts Claude Code on tickets, for plugins that ask for it.
//
// It isn't a way to run commands: it only ever starts `claude --bg`, and only in
// a folder that the user made a source of the ticket's project. Claude then goes
// on by itself, in its own background service, where `claude agents` lists it. So
// Ticketer has no processes to look after, and restarting it ends no agent.
//
// docs/start-agent.md describes it to users.
package agents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	// maxActive is how many agents that Ticketer started may be at work.
	maxActive = 3
	// maxWaiting is how many starts may wait for their turn.
	maxWaiting = 20
	// stopTimeout is how long Stop waits for a start in progress.
	stopTimeout = 4 * time.Second

	maxError = 600
)

// Efforts and PermissionModes are what Claude takes. bypassPermissions is left
// out: nobody watches these agents.
var (
	Efforts         = []string{"low", "medium", "high", "xhigh", "max"}
	PermissionModes = []string{"acceptEdits", "auto", "manual", "dontAsk", "plan"}

	// settling is how long a new session counts as at work, whatever Claude says:
	// it may not be in its list at once.
	settling = 15 * time.Second
	// Before a session can go on, its turn has to be over. It is asked about again
	// and again until then, but not forever: it may be waiting for the user.
	resumeEvery = 10 * time.Second
	resumeWait  = 10 * time.Minute

	validModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@\[\]-]{0,99}$`)
)

// Request says what to start. Empty fields are left to the user's own settings
// of Claude.
type Request struct {
	Ticket         string `json:"ticket"`
	Model          string `json:"model"`
	Effort         string `json:"effort"`
	PermissionMode string `json:"permission_mode"`
	// Worktree gives the agent a copy of the code of its own.
	Worktree bool `json:"worktree"`
	// Refine is for an agent that changes nothing. It reads the code, asks the
	// user what is unclear, and proposes a spec for the ticket.
	Refine bool `json:"refine"`
	// Graphify lets such an agent query the source's graph, if it has one.
	Graphify bool `json:"graphify"`
}

func (r Request) purpose() api.AgentPurpose {
	if r.Refine {
		return api.AgentRefine
	}
	return api.AgentWork
}

// name is that of the session.
func (r Request) name() string {
	if r.Refine {
		return refineName(r.Ticket)
	}
	return r.Ticket
}

func refineName(ticket string) string { return ticket + " refine" }

// Check finds mistakes in everything but the ticket.
func (r Request) Check() error {
	switch {
	case r.Ticket == "":
		return errors.New("needs the ticket's id")
	case r.Model != "" && !validModel.MatchString(r.Model):
		return fmt.Errorf("can't have the model %q", r.Model)
	case r.Effort != "" && !slices.Contains(Efforts, r.Effort):
		return fmt.Errorf("can't have the effort %q, only %s", r.Effort, strings.Join(Efforts, ", "))
	case r.PermissionMode == "bypassPermissions":
		return errors.New("can't have the permission mode bypassPermissions: nobody watches this agent")
	case r.PermissionMode != "" && !slices.Contains(PermissionModes, r.PermissionMode):
		return fmt.Errorf("can't have the permission mode %q, only %s", r.PermissionMode, strings.Join(PermissionModes, ", "))
	case r.Refine && (r.PermissionMode != "" || r.Worktree):
		return errors.New("can't have a permission_mode or a worktree with refine: such an agent can only read")
	case r.Graphify && !r.Refine:
		return errors.New("can have graphify only with refine. Otherwise your repository's AGENTS.md or CLAUDE.md says what agents use")
	}
	return nil
}

// Cause says who asks for a start.
type Cause struct {
	Origin string // such as plugin:start-agent
	// Event is the id of the event that it is a reaction to, if any. An event
	// can come twice, but starts only one agent.
	Event string
}

// Options configure a Starter.
type Options struct {
	Tickets *service.TicketService
	Sources *service.SourceService
	Columns *service.ColumnService
	// Questions says what of a ticket waits for the user.
	Questions *service.QuestionService
	// DataDir is the data directory, with which an agent's MCP server finds this
	// daemon.
	DataDir string
	// Program is the path of claude, or empty to look for it.
	Program string
}

// Starter starts agents, one after the other.
type Starter struct {
	store *storage.Store
	opts  Options
	queue chan job
	began map[string]time.Time // when sessions were started, for settling; only do uses it

	stopping chan struct{}
	stopped  chan struct{}
	stopOnce sync.Once
}

type job struct {
	ctx context.Context // only for who caused it
	run db.AgentRun
	Request
	// session goes on, if it isn't empty and still exists.
	session string
	until   time.Time // when to stop waiting for it to finish
}

type askedKey struct{}

// AskedByAgent marks what an AI agent asks for. It can't start another agent,
// also not with an action of a plugin: that costs the user money.
func AskedByAgent(ctx context.Context) context.Context {
	return context.WithValue(ctx, askedKey{}, true)
}

func check(ctx context.Context) error {
	if ctx.Value(askedKey{}) != nil {
		return service.NewError(service.CodeConflict, "an agent can't start another one. Ask the user to do it", nil)
	}
	return events.CheckDepth(ctx)
}

// NewStarter builds a Starter. Nothing is started before Start.
func NewStarter(store *storage.Store, opts Options) *Starter {
	return &Starter{store: store, opts: opts, queue: make(chan job, maxWaiting), began: map[string]time.Time{}, stopping: make(chan struct{}), stopped: make(chan struct{})}
}

// Start begins to work until Stop. First it gives up what the last daemon didn't
// finish: nobody knows whether that started an agent.
func (s *Starter) Start(ctx context.Context) error {
	left, err := s.unfinished(ctx)
	if err != nil {
		return err
	}
	for _, run := range left {
		s.finish(events.WithOrigin(ctx, run.StartedBy, 1), run, "", "", tell(
			"Ticketer ended while it was starting Claude. Look in `claude agents` whether it is at work; if not, move the ticket away and back"))
	}
	go func() {
		defer close(s.stopped)
		for {
			select {
			case <-s.stopping:
				return
			default:
			}
			select {
			case <-s.stopping:
				return
			case j := <-s.queue:
				s.do(j)
			}
		}
	}()
	return nil
}

// Stop lets a start in progress end, but doesn't wait for long.
func (s *Starter) Stop() {
	s.stopOnce.Do(func() { close(s.stopping) })
	select {
	case <-s.stopped:
	case <-time.After(stopTimeout):
		slog.Warn("starting an agent didn't end in time")
	}
}

func (s *Starter) unfinished(ctx context.Context) (out []db.AgentRun, err error) {
	err = s.store.ReadTx(ctx, func(q *storage.Queries) error {
		out, err = q.ListUnfinishedAgentRuns(ctx)
		return err
	})
	return out, err
}

// Request records that an agent is to be started, and returns at once. Whether
// that works is in the run later, for the user to see. The error is about the
// request or the ticket. ctx has the origin of the events.
func (s *Starter) Request(ctx context.Context, cause Cause, r Request) (*api.AgentRun, error) {
	if err := r.Check(); err != nil {
		return nil, service.NewValidationError(service.FieldError{Field: "agent", Message: "an agent " + err.Error()})
	}
	if err := check(ctx); err != nil { // or how it went couldn't be recorded
		return nil, err
	}
	ticket, err := s.opts.Tickets.Get(ctx, r.Ticket)
	if err != nil {
		return nil, err
	}
	r.Ticket = ticket.Id
	return s.request(ctx, cause, r, "", 1)
}

// Resume lets the last agent that was started on a ticket go on, since the user
// answered its questions. It returns as Request does, or nil if this origin
// didn't start it. A session that is gone is replaced by a new one, started in
// the same way.
func (s *Starter) Resume(ctx context.Context, cause Cause, ticket string) (*api.AgentRun, error) {
	if err := check(ctx); err != nil {
		return nil, err
	}
	t, err := s.opts.Tickets.Get(ctx, ticket)
	if err != nil {
		return nil, err
	}
	var last db.AgentRun
	err = s.store.ReadTx(ctx, func(q *storage.Queries) (err error) {
		last, err = q.FindStartedAgentRun(ctx, t.Id)
		return err
	})
	if storage.IsNotFound(err) || err == nil && last.StartedBy != cause.Origin {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.request(ctx, cause, Request{
		Ticket: t.Id, Model: last.Model, Effort: last.Effort, PermissionMode: last.PermissionMode, Worktree: last.Worktree != 0,
		Refine: last.Purpose == string(api.AgentRefine), Graphify: last.Graphify != 0,
	}, last.Session, last.Round+1)
}

// request records a start, and puts it in the queue. session is the one to go on
// with, or empty.
func (s *Starter) request(ctx context.Context, cause Cause, r Request, session string, round int64) (_ *api.AgentRun, err error) {
	var run db.AgentRun
	known := false
	if err := s.store.Tx(ctx, func(q *storage.Queries) error {
		if cause.Event != "" {
			run, err = q.FindAgentRun(ctx, db.FindAgentRunParams{TicketID: r.Ticket, StartedBy: cause.Origin, EventID: cause.Event})
			if known = err == nil; known || !storage.IsNotFound(err) {
				return err
			}
		}
		run, err = q.CreateAgentRun(ctx, db.CreateAgentRunParams{
			TicketID: r.Ticket, StartedBy: cause.Origin, EventID: cause.Event, Model: r.Model, Effort: r.Effort,
			PermissionMode: r.PermissionMode, Worktree: toInt(r.Worktree), Purpose: string(r.purpose()), Graphify: toInt(r.Graphify), Round: round, CreatedAt: storage.Now(),
		})
		return err
	}); err != nil {
		return nil, err
	}
	if !known {
		ctx := context.WithoutCancel(ctx)
		select {
		case s.queue <- job{ctx, run, r, session, time.Now().Add(resumeWait)}:
		default:
			s.finish(ctx, run, "", "", tell("too many other agents are waiting to be started"))
			run.Status = string(api.AgentRunFailed)
		}
	}
	return new(service.ToAgentRun(run)), nil
}

func (s *Starter) do(j job) {
	ctx, cancel := context.WithTimeout(j.ctx, time.Minute)
	defer cancel()
	folder, session, err := s.start(ctx, j)
	if errors.Is(err, errStillAtWork) && j.session != "" && time.Now().Before(j.until) {
		time.AfterFunc(resumeEvery, func() { // it is still writing its last words
			select {
			case s.queue <- j:
			case <-s.stopping: // the next daemon says that it was cut off
			}
		})
		return
	}
	if err == nil {
		s.began[session] = time.Now()
	}
	s.finish(j.ctx, j.run, folder, session, err)
}

// start checks that an agent may be started now, and does it.
func (s *Starter) start(ctx context.Context, j job) (folder, session string, err error) {
	if runtime.GOOS == "windows" {
		return "", "", tell("Ticketer can't start Claude on Windows yet")
	}
	ticket, err := s.opts.Tickets.Get(ctx, j.Ticket) // again: it may have waited
	if err != nil {
		return "", "", err
	}
	if folder, err = s.folder(ctx, *ticket); err != nil {
		return "", "", err
	}
	claude, err := findClaude(s.opts.Program)
	if err != nil {
		return folder, "", err
	}
	if err := s.mayStart(ctx, claude, ticket.Id, j.session); err != nil {
		return folder, "", err
	}
	if j.Refine && j.session == "" {
		if err := s.nothingWaits(ctx, ticket.Id); err != nil {
			return folder, "", err
		}
	}
	if j.session != "" {
		prompt := resumePrompt(ticket.Id)
		if j.Refine {
			prompt = resumeRefinePrompt(ticket.Id, j.run.Round)
		}
		switch session, err = claude.resume(ctx, j.session, prompt); {
		case err == nil:
			return folder, session, nil
		case !errors.Is(err, errGone):
			return folder, "", err
		}
	}
	if j.Refine {
		_, err := os.Stat(filepath.Join(folder, "graphify-out", "graph.json"))
		graph := j.Graphify && err == nil
		ticketer, err := os.Executable()
		if err != nil {
			return folder, "", err
		}
		dataDir, err := filepath.Abs(s.opts.DataDir)
		if err != nil {
			return folder, "", err
		}
		session, err = claude.refine(ctx, folder, ticketer, dataDir, j.Request, graph, refinePrompt(ticket.Id, graph, j.run.Round))
		return folder, session, err
	}
	columns, err := s.opts.Columns.List(ctx, ticket.ProjectId)
	if err != nil {
		return folder, "", err
	}
	session, err = claude.start(ctx, folder, j.Request, prompt(ticket.Id, folder, j.Worktree, columns))
	return folder, session, err
}

// nothingWaits keeps a second agent from asking the same again.
func (s *Starter) nothingWaits(ctx context.Context, ticket string) error {
	waiting, err := s.opts.Questions.List(ctx, "", ticket, false)
	if err == nil && len(waiting.Questions)+len(waiting.Specs) > 0 {
		err = tell("something about this ticket waits for your answer already: `ticketer ticket answer %s`", ticket)
	}
	return err
}

// folder is where the code is that the ticket is about.
func (s *Starter) folder(ctx context.Context, ticket api.Ticket) (string, error) {
	sources, err := s.opts.Sources.List(ctx, ticket.ProjectId)
	if err != nil {
		return "", err
	}
	if len(sources) == 0 {
		return "", tell("the project doesn't say where its code is. Add a source: see `ticketer source add --help`")
	}
	i := 0
	if ticket.Source != "" {
		i = slices.IndexFunc(sources, func(s api.Source) bool { return s.Slug == ticket.Source })
	} else if len(sources) > 1 {
		return "", tell("the project has several sources, and the ticket doesn't say which one it is about")
	}
	if i < 0 || !sources[i].Found {
		return "", tell("the folder of the ticket's source isn't there")
	}
	return sources[i].Path, nil
}

// mayStart keeps two agents from working on one ticket, and too many from
// working at all. If it can't be sure, it says no. resume is the session that is
// to go on, or empty. Its turn has to be over, but it needn't have finished: to
// Claude, one that waits for the user's answers can look unfinished for good.
func (s *Starter) mayStart(ctx context.Context, claude claude, ticket, resume string) error {
	var started []db.AgentRun
	if err := s.store.ReadTx(ctx, func(q *storage.Queries) (err error) {
		started, err = q.ListStartedAgentRuns(ctx)
		return err
	}); err != nil {
		return err
	}
	unfinished, err := claude.unfinished(ctx)
	if err != nil {
		return tell("can't find out what other agents are doing, so none was started: %w", err)
	}
	// A start that failed or was cut off may have started one all the same.
	isIdle := func(id string) bool { return unfinished[id].Status == "idle" && time.Since(s.began[id]) > settling }
	for id, session := range unfinished {
		switch session.Name {
		case ticket:
			if id == resume && isIdle(id) {
				continue
			}
		case refineName(ticket):
			if isIdle(id) { // it did what it could, and changes nothing
				continue
			}
		default:
			continue
		}
		return stillAtWork(id)
	}
	active := map[string]bool{} // by session, as one that went on has several runs
	for _, run := range started {
		if _, ok := unfinished[run.Session]; !ok && time.Since(s.began[run.Session]) > settling {
			continue
		}
		idle := isIdle(run.Session)
		if run.TicketID == ticket && (!idle || run.Session != resume && run.Purpose != string(api.AgentRefine)) {
			return stillAtWork(run.Session)
		}
		if !idle { // it waits for the user, and does nothing until then
			active[run.Session] = true
		}
	}
	if len(active) >= maxActive {
		return tell("%d agents that Ticketer started are still at work, and that is the most. See `claude agents`", len(active))
	}
	return nil
}

func toInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

var errStillAtWork = errors.New("Claude is still at work on this ticket")

func stillAtWork(session string) error {
	return tell("%w. To see it: `claude attach %s`", errStillAtWork, session)
}

// finish saves how a start went, and tells others. The event has no folder and
// no error, which can hold one: events go to webhooks.
func (s *Starter) finish(ctx context.Context, run db.AgentRun, folder, session string, failure error) {
	status, typ, message := api.AgentRunStarted, api.AgentStarted, ""
	if failure != nil {
		status, typ, message = api.AgentRunFailed, api.AgentFailed, s.explain(run, failure)
	}
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		n, err := q.FinishAgentRun(ctx, db.FinishAgentRunParams{ID: run.ID, Status: string(status), Folder: folder, Session: session, Error: message})
		if err != nil || n == 0 { // the ticket is gone, and the run with it
			return err
		}
		ticket, err := q.GetTicket(ctx, run.TicketID)
		if err != nil {
			return err
		}
		p, err := q.GetProject(ctx, ticket.Ticket.ProjectID)
		if err != nil {
			return err
		}
		return events.Record(ctx, q, typ, p.Key, run.TicketID, api.AgentEventData{
			Ticket: run.TicketID, StartedBy: run.StartedBy, Purpose: api.AgentPurpose(run.Purpose), Model: run.Model, Effort: run.Effort,
		})
	})
	log := slog.With("run", run.ID, "ticket", run.TicketID, "by", run.StartedBy)
	switch {
	case err != nil:
		log.Error("can't save how starting an agent went", "error", err)
	case failure != nil:
		log.Warn("an agent wasn't started") // why is for the user, with folders in it
	default:
		log.Info("started an agent", "session", session)
	}
}

// explain is the error for the user. Internal ones are only logged.
func (s *Starter) explain(run db.AgentRun, err error) string {
	var svcErr *service.Error
	var tellable tellableError
	if errors.As(err, &svcErr) && svcErr.Code != service.CodeInternal {
		return svcErr.Message
	}
	if errors.As(err, &tellable) {
		return err.Error()
	}
	slog.Error("starting an agent failed", "run", run.ID, "error", err)
	return "internal error; the log of the daemon says more"
}
