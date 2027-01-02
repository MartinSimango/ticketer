package agents

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// How many tokens an agent uses is only known from what it writes down itself:
// Codex and Claude in the logs of their sessions, and opencode in what it exports.
// None of these formats is promised to stay. So what can't be read isn't counted,
// and nothing is ever guessed. Only ids, times and numbers are taken from them.

// keepUsage is how long it is known when tokens were used.
const keepUsage = 100 * 24 * time.Hour

// opencodeEvery is how often opencode is asked, which starts a program.
var opencodeEvery = 15 * time.Second

// tokens is what an agent used. What came from a cache isn't in input.
type tokens struct{ input, cached, output int64 }

func (t tokens) plus(o tokens) tokens {
	return tokens{t.input + o.input, t.cached + o.cached, t.output + o.output}
}

func (t tokens) minus(o tokens) tokens {
	return tokens{t.input - o.input, t.cached - o.cached, t.output - o.output}
}

func (t tokens) negative() bool { return t.input < 0 || t.cached < 0 || t.output < 0 }

// meter reads what the session of a run has used since a time. known is false
// as long as it says nothing. last says that the run has ended.
type meter interface {
	read(ctx context.Context, last bool) (used tokens, known bool, err error)
}

// newMeter is the meter for a run, or nil if its agent can't be counted.
func (s *Starter) newMeter(run db.AgentRun, since time.Time) meter {
	home, _ := os.UserHomeDir()
	in := func(variable, folder string) string {
		if v := os.Getenv(variable); v != "" {
			return v
		}
		return filepath.Join(home, folder)
	}
	if !validSession.MatchString(run.Session) {
		return nil
	}
	switch run.Agent {
	case agentkind.Claude:
		return &claudeMeter{dir: filepath.Join(in("CLAUDE_CONFIG_DIR", ".claude"), "projects"), session: run.Session, since: since, files: map[string]*tail{}, messages: map[string]tokens{}}
	case "codex":
		return &codexMeter{dir: filepath.Join(in("CODEX_HOME", ".codex"), "sessions"), session: run.Session, since: since, logs: map[string]*codexLog{}}
	case "opencode":
		return &opencodeMeter{program: func() (string, error) { return s.program("opencode") }, folder: run.Folder, session: run.Session, since: since}
	}
	return nil
}

// measure saves what a run has used by now. That it can't is no reason to stop
// what the caller does.
func (s *Starter) measure(ctx context.Context, run db.AgentRun, last bool) {
	if run.Session == "" {
		return
	}
	s.metersMu.Lock()
	defer s.metersMu.Unlock()
	m, ok := s.meters[run.ID]
	if !ok {
		since, err := s.countsFrom(ctx, run)
		if err != nil {
			slog.Error("can't count the tokens of an agent", "run", run.ID, "error", err)
			return
		}
		m = s.newMeter(run, since)
		s.meters[run.ID] = m
	}
	if last {
		defer delete(s.meters, run.ID)
	}
	if m == nil {
		return
	}
	used, known, err := m.read(ctx, last)
	if err != nil { // it can have paths in it
		slog.Warn("can't read how many tokens an agent used", "run", run.ID)
	}
	if !known {
		return
	}
	if err := s.saveTokens(ctx, run.ID, used); err != nil {
		slog.Error("can't save how many tokens an agent used", "run", run.ID, "error", err)
	}
}

// forgetMeters drops the meters of all but these runs: the ticket of one that is
// at work can be deleted.
func (s *Starter) forgetMeters(but []db.AgentRun) {
	s.metersMu.Lock()
	defer s.metersMu.Unlock()
	for id := range s.meters {
		if !slices.ContainsFunc(but, func(r db.AgentRun) bool { return r.ID == id }) {
			delete(s.meters, id)
		}
	}
}

// countsFrom is when a run began to use tokens: not before an earlier run of the same
// session had ended, or that one's last step would count twice.
func (s *Starter) countsFrom(ctx context.Context, run db.AgentRun) (since time.Time, err error) {
	var ended string
	if err := s.store.ReadTx(ctx, func(q *storage.Queries) (err error) {
		ended, err = q.LastEndOfSession(ctx, db.LastEndOfSessionParams{Agent: run.Agent, Session: run.Session, ID: run.ID})
		return err
	}); err != nil {
		return since, err
	}
	return time.Parse(time.RFC3339, max(run.CreatedAt, ended))
}

// saveTokens saves the total of a run, and when the new part of it was used.
func (s *Starter) saveTokens(ctx context.Context, id int64, used tokens) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		run, err := q.GetAgentRun(ctx, id)
		if storage.IsNotFound(err) { // the ticket was deleted
			return nil
		}
		if err != nil {
			return err
		}
		added := used.minus(tokens{run.Input, run.Cached, run.Output})
		if added.negative() || added == (tokens{}) && run.Counted != 0 { // a log that is gone takes nothing back
			return nil
		}
		if err := q.SetAgentTokens(ctx, db.SetAgentTokensParams{ID: id, Input: used.input, Cached: used.cached, Output: used.output}); err != nil {
			return err
		}
		return q.AddTokenUsage(ctx, db.AddTokenUsageParams{
			RunID: id, At: storage.FormatTime(time.Now().Truncate(time.Minute)), Input: added.input, Cached: added.cached, Output: added.output,
		})
	})
}

// deleteOldUsage forgets when tokens were used that no window can contain.
func (s *Starter) deleteOldUsage(ctx context.Context) error {
	return s.store.Tx(ctx, func(q *storage.Queries) error {
		return q.DeleteOldTokenUsage(ctx, storage.FormatTime(time.Now().Add(-keepUsage)))
	})
}

// tail reads a file with a JSON value on each line, from where it was.
type tail struct {
	path string
	at   int64
}

// lines gives each new line that is complete.
func (t *tail) lines(each func(line []byte)) error {
	f, err := os.Open(t.path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(t.at, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<16)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) { // the rest of the line is still to come
			return nil
		}
		if err != nil {
			return err
		}
		t.at += int64(len(line))
		each(line)
	}
}

// claudeMeter reads the transcripts of a session and its subagents:
// projects/<folder>/<id>.jsonl, and below projects/<folder>/<id>/. The id that
// Claude lists is the start of it.
type claudeMeter struct {
	dir, session string
	since        time.Time
	files        map[string]*tail
	// messages has each message once: it is written again with each of its parts.
	messages map[string]tokens
	used     tokens
}

func (m *claudeMeter) read(context.Context, bool) (tokens, bool, error) {
	paths, err := filepath.Glob(filepath.Join(globbed(m.dir), "*", m.session+"*"))
	for _, path := range paths {
		// The rest of the id comes after a dash.
		if rest := strings.TrimPrefix(filepath.Base(path), m.session); rest != "" && rest[0] != '-' && rest[0] != '.' {
			continue
		}
		err = errors.Join(err, filepath.WalkDir(path, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
				return err
			}
			if m.files[path] == nil {
				m.files[path] = &tail{path: path}
			}
			return m.files[path].lines(m.line)
		}))
	}
	return m.used, len(m.messages) > 0, err
}

func (m *claudeMeter) line(line []byte) {
	if !bytes.Contains(line, []byte(`"usage"`)) {
		return
	}
	var e struct {
		Timestamp time.Time `json:"timestamp"`
		Message   struct {
			ID    string `json:"id"`
			Usage *struct {
				Input   int64 `json:"input_tokens"`
				Written int64 `json:"cache_creation_input_tokens"`
				Cached  int64 `json:"cache_read_input_tokens"`
				Output  int64 `json:"output_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Message.ID == "" || e.Message.Usage == nil || e.Timestamp.Before(m.since) {
		return
	}
	u := e.Message.Usage
	now := tokens{u.Input + u.Written, u.Cached, u.Output}
	m.used = m.used.plus(now).minus(m.messages[e.Message.ID])
	m.messages[e.Message.ID] = now
}

// codexMeter reads the log of a session and those of its subagents, which have
// its id as their session_id: sessions/<year>/<month>/<day>/rollout-...-<id>.jsonl.
type codexMeter struct {
	dir, session string
	since        time.Time
	day          string               // the folder of the session's log, with its parents
	logs         map[string]*codexLog // nil for those of other sessions
	used         tokens
	known        bool
}

// codexLog is a log and the last total in it. That is of the whole log, also of
// the turns before this run.
type codexLog struct {
	tail
	total tokens
}

func (m *codexMeter) read(context.Context, bool) (tokens, bool, error) {
	if m.day == "" {
		found, err := filepath.Glob(filepath.Join(globbed(m.dir), "*", "*", "*", "rollout-*-"+m.session+".jsonl"))
		if err != nil || len(found) == 0 {
			return m.used, m.known, err
		}
		m.day = filepath.Dir(found[0])
		m.logs[found[0]] = &codexLog{tail: tail{path: found[0]}}
	}
	// Subagents are started on the same day or later.
	days, err := filepath.Glob(filepath.Join(globbed(m.dir), "*", "*", "*"))
	for _, day := range days {
		if day < m.day {
			continue
		}
		entries, problem := os.ReadDir(day)
		err = errors.Join(err, problem)
		for _, entry := range entries {
			path := filepath.Join(day, entry.Name())
			if _, seen := m.logs[path]; seen || filepath.Ext(path) != ".jsonl" {
				continue
			}
			if session, ok := codexSession(path); ok {
				m.logs[path] = nil
				if session == m.session {
					m.logs[path] = &codexLog{tail: tail{path: path}}
				}
			}
		}
	}
	for _, log := range m.logs {
		if log != nil {
			err = errors.Join(err, log.lines(func(line []byte) { m.line(log, line) }))
		}
	}
	return m.used, m.known, err
}

// codexSession is the session that a log belongs to, which its first line says.
func codexSession(path string) (session string, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	line, err := bufio.NewReader(io.LimitReader(f, maxOutput)).ReadBytes('\n')
	if err != nil { // it is being written
		return "", false
	}
	var e struct {
		Payload struct {
			Session string `json:"session_id"`
		} `json:"payload"`
	}
	_ = json.Unmarshal(line, &e)
	return e.Payload.Session, true
}

func (m *codexMeter) line(log *codexLog, line []byte) {
	if !bytes.Contains(line, []byte(`"token_count"`)) {
		return
	}
	var e struct {
		Timestamp time.Time `json:"timestamp"`
		Payload   struct {
			Type string `json:"type"`
			Info *struct {
				Total *struct {
					Input  int64 `json:"input_tokens"` // with what was cached
					Cached int64 `json:"cached_input_tokens"`
					Output int64 `json:"output_tokens"`
				} `json:"total_token_usage"`
			} `json:"info"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &e) != nil || e.Payload.Type != "token_count" || e.Payload.Info == nil || e.Payload.Info.Total == nil {
		return
	}
	t := e.Payload.Info.Total
	total := tokens{t.Input - t.Cached, t.Cached, t.Output}
	added := total.minus(log.total)
	if added.negative() { // it began to count again
		added = total
	}
	log.total = total
	if !e.Timestamp.Before(m.since) {
		m.used, m.known = m.used.plus(added), true
	}
}

// opencodeMeter asks opencode for the session and its subagents. What a run
// prints isn't enough: the last step is missing, and so are the subagents.
type opencodeMeter struct {
	program         func() (string, error)
	folder, session string
	since           time.Time
	asked           time.Time
	used            tokens
	known           bool
}

// opencodeExport is the part of an exported session that counts.
type opencodeExport struct {
	Messages []struct {
		Time struct {
			Created int64 `json:"created"` // in milliseconds
		} `json:"time"`
		Tokens *struct {
			Input     int64 `json:"input"`
			Output    int64 `json:"output"`
			Reasoning int64 `json:"reasoning"`
			Cache     struct {
				Read  int64 `json:"read"`
				Write int64 `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
		Content []struct {
			State struct {
				Metadata struct {
					Session string `json:"sessionID"` // of a subagent
				} `json:"metadata"`
			} `json:"state"`
		} `json:"content"`
	} `json:"messages"`
}

func (m *opencodeMeter) read(ctx context.Context, last bool) (tokens, bool, error) {
	if !last && time.Since(m.asked) < opencodeEvery {
		return m.used, m.known, nil
	}
	m.asked = time.Now()
	program, err := m.program()
	if err != nil {
		return m.used, m.known, err
	}
	var used tokens
	known := false
	sessions := []string{m.session}
	seen := map[string]bool{m.session: true}
	for i := 0; i < len(sessions); i++ {
		export, err := exportOpencode(ctx, program, m.folder, sessions[i])
		if err != nil { // a part of it would be too little
			return m.used, m.known, err
		}
		for _, message := range export.Messages {
			for _, c := range message.Content {
				if id := c.State.Metadata.Session; validSession.MatchString(id) && !seen[id] {
					seen[id] = true
					sessions = append(sessions, id)
				}
			}
			if t := message.Tokens; t != nil && !time.UnixMilli(message.Time.Created).Before(m.since) {
				used, known = used.plus(tokens{t.Input + t.Cache.Write, t.Cache.Read, t.Output + t.Reasoning}), true
			}
		}
	}
	if known {
		m.used, m.known = used, true
	}
	return m.used, m.known, nil
}

// exportOpencode reads a session. It can be long, and only its numbers are kept.
func exportOpencode(ctx context.Context, program, folder, session string) (out opencodeExport, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "session", "export", "--standalone", session)
	cmd.Dir, cmd.WaitDelay = folder, time.Second
	cmd.Env = append(os.Environ(), "PATH="+os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(program))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return out, err
	}
	if err := cmd.Start(); err != nil {
		return out, err
	}
	err = json.NewDecoder(stdout).Decode(&out)
	_, _ = io.Copy(io.Discard, stdout)
	return out, errors.Join(err, cmd.Wait())
}

// globbed is a folder as a pattern that matches only itself.
func globbed(dir string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(dir)
}
