package agents

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

var (
	// followEvery is how often the agents at work are looked at. Asking Claude
	// starts a program, so that is done less often.
	followEvery = 3 * time.Second
	claudeEvery = 15 * time.Second
	// stopGrace is how long an agent has to end by itself when it is stopped.
	stopGrace = 5 * time.Second
)

// stopWait is how long stopping an agent may take in all.
const stopWait = 30 * time.Second

// waitFor says that exited will be called for a run.
func (s *Starter) waitFor(run int64) {
	s.exitsMu.Lock()
	defer s.exitsMu.Unlock()
	s.own[run] = true
}

// waitedFor says that the process of a run may look gone, but how it ended isn't
// known yet.
func (s *Starter) waitedFor(run int64) bool {
	s.exitsMu.Lock()
	defer s.exitsMu.Unlock()
	return s.own[run]
}

// exited remembers how a process of this daemon ended, until that is saved.
func (s *Starter) exited(run int64, failure error) {
	s.exitsMu.Lock()
	defer s.exitsMu.Unlock()
	delete(s.own, run)
	s.exits[run] = failure
}

// exit is how the process of a run ended, if this daemon saw it, and forgets it.
func (s *Starter) exit(run int64) (failure error, known bool) {
	s.exitsMu.Lock()
	defer s.exitsMu.Unlock()
	failure, known = s.exits[run]
	delete(s.exits, run)
	return failure, known
}

// follow looks at the agents at work, and saves what changed. Only the loop of
// Start calls it, as it shares began with the starts.
func (s *Starter) follow(ctx context.Context) {
	runs, err := s.followed(ctx)
	if err != nil {
		slog.Error("can't look at the agents", "error", err)
		return
	}
	if time.Since(s.cleaned) > 24*time.Hour {
		s.cleaned = time.Now()
		if err := s.deleteOldUsage(ctx); err != nil {
			slog.Error("can't delete old token counts", "error", err)
		}
	}
	s.forgetMeters(runs)
	var ofClaude []db.AgentRun
	for _, run := range runs {
		s.measure(ctx, run, false)
		if run.Agent == agentkind.Claude {
			ofClaude = append(ofClaude, run)
		} else if err := s.look(ctx, run); err != nil {
			slog.Error("can't look at an agent", "run", run.ID, "error", err)
		}
	}
	if len(ofClaude) == 0 || time.Since(s.asked) < claudeEvery {
		return
	}
	s.asked = time.Now()
	program, err := s.program(agentkind.Claude)
	if err != nil {
		return // it was uninstalled: nothing can be told
	}
	list, err := claude(program).sessions(ctx, "--all")
	if err != nil {
		slog.Warn("can't ask claude about its agents")
		return
	}
	for _, run := range ofClaude {
		i := slices.IndexFunc(list, func(l session) bool { return l.ID == run.Session })
		var listed *session
		if i >= 0 {
			listed = &list[i]
		}
		state, ended := claudeState(listed, time.Since(s.began[run.Session]) <= settling)
		message := ""
		if state == api.AgentBroken {
			message = "Claude says that it failed. Open its session to see why"
		}
		if err := s.change(ctx, run, state, ended, message); err != nil {
			slog.Error("can't save what an agent does", "run", run.ID, "error", err)
		}
	}
}

// claudeState is what a session does, as Claude lists it, and whether it has
// ended. One that is new may not be listed yet, or look idle.
func claudeState(s *session, isNew bool) (state api.AgentState, ended bool) {
	switch {
	case s == nil && isNew:
		return api.AgentWorking, false
	case s == nil: // it was removed
		return api.AgentUnknown, true
	case s.State == "done":
		return api.AgentFinished, true
	case s.State == "failed":
		return api.AgentBroken, true
	case s.State == "stopped":
		return api.AgentStopped, true
	case s.Status == "idle" && !isNew:
		return api.AgentFinished, true
	case s.State == "blocked":
		return api.AgentWaiting, false
	}
	return api.AgentWorking, false
}

func (s *Starter) followed(ctx context.Context) (out []db.AgentRun, err error) {
	err = s.store.ReadTx(ctx, func(q *storage.Queries) error {
		out, err = q.ListFollowedAgentRuns(ctx)
		return err
	})
	return out, err
}

// look notices that the process of an agent has ended.
func (s *Starter) look(ctx context.Context, run db.AgentRun) error {
	if run.Pid != 0 {
		if alive, err := processAlive(int(run.Pid), run.ProcessStart); err != nil || alive {
			return err
		}
	}
	if s.waitedFor(run.ID) {
		return nil // the next look knows
	}
	failure, known := s.exit(run.ID)
	switch {
	case !known: // the daemon wasn't there
		return s.change(ctx, run, api.AgentUnknown, true, "")
	case failure != nil:
		name := filepath.Join(s.opts.DataDir, "agents", strconv.FormatInt(run.ID, 10))
		return s.change(ctx, run, api.AgentBroken, true, run.Agent+" says: "+said(readOutput(name+".err"), readOutput(name+".out"), failure))
	}
	return s.change(ctx, run, api.AgentFinished, true, "")
}

func readOutput(name string) string {
	f, err := os.Open(name)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	return contents(f)
}

// endOthers ends what is left of earlier agents on a ticket. mayStart has found
// that none of them is at work.
func (s *Starter) endOthers(ctx context.Context, ticket string) error {
	runs, err := s.followed(ctx)
	if err != nil {
		return err
	}
	for _, run := range runs {
		switch {
		case run.TicketID != ticket:
			continue
		case run.Agent == agentkind.Claude:
			err = s.change(ctx, run, api.AgentFinished, true, "")
		default:
			err = s.look(ctx, run)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// change saves what an agent does now, and tells others, if that is new.
func (s *Starter) change(ctx context.Context, run db.AgentRun, state api.AgentState, ended bool, message string) error {
	if !ended && string(state) == run.State {
		return nil
	}
	s.changing.Lock() // or a stop that is under way would look like an end
	defer s.changing.Unlock()
	return s.save(events.WithOrigin(ctx, run.StartedBy, 1), run, state, ended, message)
}

// save is change for who has the lock, and for an origin of its own.
func (s *Starter) save(ctx context.Context, run db.AgentRun, state api.AgentState, ended bool, message string) error {
	typ, at := api.AgentChanged, ""
	if ended {
		s.measure(ctx, run, true) // nobody looks at it again
		typ, at = api.AgentEnded, storage.Now()
	}
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		n, err := q.SetAgentState(ctx, db.SetAgentStateParams{ID: run.ID, State: string(state), EndedAt: at, Error: message})
		if err != nil || n == 0 { // it was stopped in the meantime, or the ticket is gone
			return err
		}
		return s.record(ctx, q, typ, run, &state)
	})
}

// StopAgent ends what an agent does now. Its session and what it changed stay.
func (s *Starter) StopAgent(ctx context.Context, id string) (*api.AgentRun, error) {
	// Somebody who doesn't wait for the answer wants it stopped all the same.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWait)
	defer cancel()
	notFound := service.NewError(service.CodeNotFound, "There is no start of an agent with the id "+id, nil)
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, notFound
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	get := func() (run db.AgentRun, err error) {
		err = s.store.ReadTx(ctx, func(q *storage.Queries) error {
			run, err = q.GetAgentRun(ctx, number)
			return err
		})
		return run, err
	}
	run, err := get()
	if storage.IsNotFound(err) {
		return nil, notFound
	}
	if err != nil {
		return nil, err
	}
	name := agentkind.Title(run.Agent)
	switch api.AgentState(run.State) {
	case api.AgentWorking, api.AgentWaiting:
	case api.AgentStarting:
		return nil, service.NewError(service.CodeConflict, name+" is still being started. Try again in a moment", nil)
	default:
		return nil, service.NewError(service.CodeConflict, name+" isn't at work on "+run.TicketID+" any more", nil)
	}
	if run.Agent == agentkind.Claude {
		err = s.stopClaude(ctx, run.Session)
	} else {
		err = stopProcess(ctx, int(run.Pid), run.ProcessStart)
	}
	if err != nil {
		var tellable tellableError
		if errors.As(err, &tellable) {
			return nil, service.NewError(service.CodeConflict, name+" wasn't stopped: "+err.Error(), err)
		}
		return nil, err
	}
	s.exit(run.ID)
	if err := s.save(ctx, run, api.AgentStopped, true, ""); err != nil {
		return nil, err
	}
	slog.Info("stopped an agent", "run", run.ID, "ticket", run.TicketID)
	if run, err = get(); err != nil {
		return nil, err
	}
	return s.show(ctx, run)
}

func (s *Starter) stopClaude(ctx context.Context, session string) error {
	program, err := s.program(agentkind.Claude)
	if err != nil {
		return err
	}
	if _, stderr, err := claude(program).run(ctx, "", "stop", session); err != nil {
		return failed(ctx, stderr, err)
	}
	return nil
}

// stopProcess ends a process that Ticketer started, and what that started. It
// never touches another one that was given its pid.
func stopProcess(ctx context.Context, pid int, start string) error {
	if pid == 0 {
		return nil
	}
	// gone waits until the process has ended, and says whether it has.
	gone := func(wait time.Duration) (bool, error) {
		for end := time.Now().Add(wait); ; {
			alive, err := processAlive(pid, start)
			if err != nil || !alive {
				return !alive, err
			}
			if time.Now().After(end) || ctx.Err() != nil {
				return false, nil
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	for _, end := range []func(int){terminate, kill} {
		if over, err := gone(0); err != nil || over {
			return err
		}
		end(pid)
		if over, err := gone(stopGrace); err != nil || over {
			return err
		}
	}
	return tell("its process %d doesn't end", pid)
}
