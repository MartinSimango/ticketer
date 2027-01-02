package agents

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/safetext"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// keepOutput is how long what an agent wrote stays in the data directory.
const keepOutput = 14 * 24 * time.Hour

// startGrace is how long an agent has to live after it gave its session's id,
// before it counts as started: a wrong login or model ends it at once.
var startGrace = 3 * time.Second

var validSession = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// detached is an agent that has no background service of its own. Ticketer starts
// it in a process session of its own, so it goes on when the daemon ends, and
// records its pid and start time to see whether it is still at work. A process
// that has ended is a turn that is over.
type detached struct {
	name string
	// efforts are those that the agent takes, if it has any.
	efforts []string
	refines bool
	// newSession chooses the id of a new session. Without it, sessionIn finds the
	// id in a line that the agent writes.
	newSession func(ctx context.Context, program, folder string) (string, error)
	sessionIn  func(line []byte) string
	// exists says whether there is a session, for an agent that would make a new
	// one with an id that it doesn't know.
	exists func(ctx context.Context, program, folder, session string) bool
	// gone is what the agent says if it can't find the session to go on with.
	gone *regexp.Regexp
	// command gives the arguments and the environment of a start.
	command func(ctx context.Context, program string, c call) (args, env []string, err error)
}

// call is what a command is built from.
type call struct {
	task
	dir    string // where it runs
	id     string // of the session, if it is known
	resume bool
	// writable are folders of Git outside dir that a commit in a worktree needs.
	writable []string
}

func (d *detached) check(r Request) error {
	switch {
	case r.PermissionMode != "":
		return fmt.Errorf("can't have a permission_mode with %s: only claude has them", d.name)
	case r.Effort != "" && len(d.efforts) == 0:
		return fmt.Errorf("can't have an effort with %s, which has none", d.name)
	case r.Effort != "" && !slices.Contains(d.efforts, r.Effort):
		return fmt.Errorf("can't have the effort %q with %s, only %s", r.Effort, d.name, strings.Join(d.efforts, ", "))
	case r.Refine && !d.refines:
		return fmt.Errorf("can't refine with %s: Ticketer can't hold it to reading only. claude, codex and opencode can", d.name)
	}
	return nil
}

func (d *detached) run(ctx context.Context, s *Starter, program string, t task) (string, string, error) {
	c := call{task: t, dir: t.folder, id: t.session, resume: t.session != ""}
	if c.resume {
		c.dir = t.previous
		if info, err := os.Stat(c.dir); err != nil || !info.IsDir() { // its worktree was removed
			return "", "", errGone
		}
		if d.exists != nil && !d.exists(ctx, program, c.dir, c.id) {
			return "", "", errGone
		}
	}
	if t.Worktree {
		dir, writable, err := worktree(ctx, t.dataDir, t.folder, t.Ticket)
		if err != nil {
			return t.folder, "", err
		}
		c.writable = writable
		if !c.resume {
			c.dir = dir
		}
	}
	if !c.resume && d.newSession != nil {
		id, err := d.newSession(ctx, program, c.dir)
		if err != nil {
			return c.dir, "", err
		}
		c.id = id
	}
	args, env, err := d.command(ctx, program, c)
	if err != nil {
		return c.dir, "", err
	}
	session, err := s.spawn(ctx, d, program, c, args, env)
	return c.dir, session, err
}

// spawn starts the process, and waits until it is clear that it runs.
func (s *Starter) spawn(ctx context.Context, d *detached, program string, c call, args, env []string) (string, error) {
	out, errs, err := outputs(c.dataDir, c.task.id)
	if err != nil {
		return "", err
	}
	defer func() { _, _ = out.Close(), errs.Close() }()

	cmd := exec.Command(program, args...) //nolint:gosec // only a known agent, and it outlives this request
	cmd.Dir, cmd.Stdout, cmd.Stderr = c.dir, out, errs
	// Installed with npm, it needs node, which is next to it.
	cmd.Env = append(env, "TICKETER_DATA_DIR="+c.dataDir, "PATH="+os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(program))
	ownSession(cmd)
	if err := cmd.Start(); err != nil {
		return "", tell("can't run %s: %w", d.name, err)
	}
	s.waitFor(c.task.id)
	ended := make(chan error, 1)
	go func() { // or it stays as a zombie
		failure := cmd.Wait()
		s.exited(c.task.id, failure)
		ended <- failure
	}()

	start, err := processStart(cmd.Process.Pid)
	if err == nil {
		err = s.store.Tx(ctx, func(q *storage.Queries) error {
			return q.RecordAgentProcess(ctx, db.RecordAgentProcessParams{
				ID: c.task.id, Pid: int64(cmd.Process.Pid), ProcessStart: start, Folder: c.dir, Session: c.id,
			})
		})
	}
	select {
	case failure := <-ended: // before its start could be read, or already over
		return s.over(ctx, d, c, out, errs, failure)
	default:
	}
	if err != nil { // nobody could tell later whether it is at work
		kill(cmd.Process.Pid)
		return "", err
	}

	session, known := c.id, time.Time{}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if session == "" {
			session = d.find(out)
		}
		if session != "" && known.IsZero() {
			known = time.Now()
		}
		select {
		case failure := <-ended:
			c.id = session
			return s.over(ctx, d, c, out, errs, failure)
		case <-ctx.Done():
			kill(cmd.Process.Pid)
			_ = s.forget(context.WithoutCancel(ctx), c.task.id)
			return "", tell("%s didn't say which session it started, and was stopped", d.name)
		case <-tick.C:
			if session != "" && time.Since(known) >= startGrace {
				return session, nil
			}
		}
	}
}

// over is how a start went whose process has ended.
func (s *Starter) over(ctx context.Context, d *detached, c call, out, errs *os.File, failure error) (string, error) {
	if err := s.forget(context.WithoutCancel(ctx), c.task.id); err != nil {
		return "", err
	}
	session := c.id
	if session == "" {
		session = d.find(out)
	}
	if failure == nil && session != "" {
		return session, nil
	}
	if c.resume && d.gone != nil && d.gone.MatchString(contents(errs)+contents(out)) {
		return "", errGone
	}
	return "", tell("%s says: %s", d.name, said(contents(errs), contents(out), failure))
}

// said is what an agent wrote last, to say why it ended.
func said(errs, out string, failure error) string {
	text := errs
	if strings.TrimSpace(text) == "" {
		text = lastLine(out)
	}
	text = strings.Join(strings.Fields(safetext.Line(text)), " ")
	if text == "" {
		text = "it ended without saying which session it started"
		if failure != nil {
			text = "it ended with " + failure.Error()
		}
	}
	if r := []rune(text); len(r) > maxError { // the end says more than the start
		text = "…" + string(r[len(r)-maxError:])
	}
	return text
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndexByte(s, '\n')+1:]
}

// find looks for the session's id in what was written so far.
func (d *detached) find(out *os.File) string {
	if d.sessionIn == nil {
		return ""
	}
	b, err := io.ReadAll(io.NewSectionReader(out, 0, maxOutput))
	if err != nil {
		return ""
	}
	for line := range bytes.Lines(b) {
		if id := d.sessionIn(bytes.TrimSpace(line)); validSession.MatchString(id) {
			return id
		}
	}
	return ""
}

// outputs are the files that an agent writes to, in the data directory. They can
// hold what tickets say. Old ones are removed.
func outputs(dataDir string, run int64) (out, errs *os.File, err error) {
	dir := filepath.Join(dataDir, "agents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() && time.Since(info.ModTime()) > keepOutput {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	name := filepath.Join(dir, strconv.FormatInt(run, 10))
	open := func(path string) (*os.File, error) {
		return os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_RDWR|os.O_APPEND, 0o600)
	}
	if out, err = open(name + ".out"); err != nil {
		return nil, nil, err
	}
	if errs, err = open(name + ".err"); err != nil {
		_ = out.Close()
		return nil, nil, err
	}
	return out, errs, nil
}

// processAlive says whether the process that was recorded still runs. Another one
// that was given its pid doesn't count.
func processAlive(pid int, start string) (bool, error) {
	now, err := processStart(pid)
	if errors.Is(err, errNoProcess) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return now == start, nil
}

var errNoProcess = errors.New("there is no such process")

// newUUID is a random session id, for the agents that take one.
func newUUID(context.Context, string, string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
