package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/safetext"
)

// maxOutput is how much of what claude writes is read.
const maxOutput = 4 << 20

// tellableError is a failure of claude. Its text is for the user.
type tellableError struct{ error }

func (e tellableError) Unwrap() error { return e.error }

func tell(format string, args ...any) error { return tellableError{fmt.Errorf(format, args...)} }

// claude is the path of the program.
type claude string

// findProgram looks for the program of an agent. A daemon that is started at
// login has a short PATH, without the folders that the user's shell adds to it.
func findProgram(name, program, product, variable, configured string) (string, error) {
	if configured != "" {
		if _, err := exec.LookPath(configured); err != nil || !filepath.IsAbs(configured) {
			return "", tell("%s must be the full path of %s, but it is %s", variable, program, configured)
		}
		return configured, nil
	}
	if path, err := exec.LookPath(program); err == nil {
		return path, nil
	}
	home, _ := os.UserHomeDir()
	for _, folder := range []string{
		"~/.local/bin", "~/.claude/local", "/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin",
		"~/.npm-global/bin", "~/.volta/bin", "~/.bun/bin", "~/bin", "~/." + name + "/bin",
	} {
		if rest, ok := strings.CutPrefix(folder, "~"); ok {
			if home == "" {
				continue
			}
			folder = home + rest
		}
		if path, err := exec.LookPath(filepath.Join(folder, program)); err == nil {
			return path, nil
		}
	}
	return "", tell("can't find %s. Install %s, or start the daemon with %s set to its full path", program, product, variable)
}

func findClaude(configured string) (claude, error) {
	path, err := findProgram("claude", "claude", "Claude Code", "TICKETER_CLAUDE", configured)
	return claude(path), err
}

// run runs claude in a folder, and returns what it wrote. That goes to files:
// the background service that claude may start keeps what it inherits, so a pipe
// would never end, or break for the service.
func (c claude) run(ctx context.Context, folder string, args ...string) (stdout, stderr string, err error) {
	dir, err := os.MkdirTemp("", "ticketer-agent-")
	if err != nil {
		return "", "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		return "", "", err
	}
	defer func() { _ = out.Close() }()
	errs, err := os.Create(filepath.Join(dir, "err"))
	if err != nil {
		return "", "", err
	}
	defer func() { _ = errs.Close() }()

	cmd := exec.CommandContext(ctx, string(c), args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = folder, out, errs
	// Installed with npm, it needs node, which is next to it.
	cmd.Env = append(os.Environ(), "PATH="+os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(string(c)))
	err = cmd.Run()
	return contents(out), contents(errs), err
}

func contents(f *os.File) string {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	b, _ := io.ReadAll(io.LimitReader(f, maxOutput))
	return string(b)
}

// failed explains why claude failed, in its own words if it has any.
func failed(ctx context.Context, stderr string, err error) error {
	if ctx.Err() != nil {
		return tell("claude didn't answer in time. Look in `claude agents` whether it is at work")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return tell("can't run claude: %w", err)
	}
	said := strings.Join(strings.Fields(safetext.Line(stderr)), " ")
	if said == "" {
		said = "it ended with " + exit.String()
	}
	if r := []rune(said); len(r) > maxError {
		said = string(r[:maxError]) + "…"
	}
	return tell("claude says: %s", said)
}

var sessionID = regexp.MustCompile(`claude attach ([A-Za-z0-9_-]+)`)

// start starts a session in the background, and returns its id.
func (c claude) start(ctx context.Context, folder string, r Request, prompt string) (string, error) {
	args := []string{"--bg", "--name", r.name()}
	if r.Worktree {
		args = append(args, "--worktree", r.Ticket) // the same one when it is started again
	}
	for _, option := range [][2]string{{"--model", r.Model}, {"--effort", r.Effort}, {"--permission-mode", r.PermissionMode}} {
		if option[1] != "" {
			args = append(args, option[0], option[1])
		}
	}
	return c.startWith(ctx, folder, args, prompt)
}

func (c claude) startWith(ctx context.Context, folder string, args []string, prompt string) (string, error) {
	stdout, stderr, err := c.run(ctx, folder, append(args, "--", prompt)...)
	if err != nil {
		return "", failed(ctx, stderr, err)
	}
	return started(stdout)
}

// claudeAgent is Claude Code, which looks after its sessions itself.
type claudeAgent struct{}

func (claudeAgent) check(r Request) error {
	switch {
	case r.Effort != "" && !slices.Contains(Efforts, r.Effort):
		return fmt.Errorf("can't have the effort %q, only %s", r.Effort, strings.Join(Efforts, ", "))
	case r.PermissionMode != "" && !slices.Contains(PermissionModes, r.PermissionMode):
		return fmt.Errorf("can't have the permission mode %q, only %s", r.PermissionMode, strings.Join(PermissionModes, ", "))
	}
	return nil
}

func (claudeAgent) run(ctx context.Context, _ *Starter, program string, t task) (string, string, error) {
	c := claude(program)
	var session string
	var err error
	switch {
	case t.session != "":
		session, err = c.resume(ctx, t.session, t.prompt)
	case t.Refine:
		session, err = c.refine(ctx, t.folder, t.ticketer, t.dataDir, t.Request, t.graph, t.prompt)
	default:
		session, err = c.start(ctx, t.folder, t.Request, t.prompt)
	}
	return t.folder, session, err
}

// refineTools are what an agent that refines may do in Ticketer.
var refineTools = []string{"get_ticket", "search_tickets", "list_questions", "ask_questions", "propose_spec"}

// refine starts a session that can only read. --restricted ignores what the
// user's settings allow, and keeps it in the folder; dontAsk refuses all that
// isn't allowed here. It has no MCP server but Ticketer's. A session that goes on
// keeps all this. Tried with 2.1.358.
//
// dataDir is that of this Ticketer. Claude has one background service for all
// sessions, with the environment of whoever started it, so without this an agent
// could ask in another Ticketer.
func (c claude) refine(ctx context.Context, folder, ticketer, dataDir string, r Request, graph bool, prompt string) (string, error) {
	type server struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
	}
	mcp, err := json.Marshal(map[string]any{"mcpServers": map[string]server{"ticketer": {ticketer, []string{"mcp"}, map[string]string{"TICKETER_DATA_DIR": dataDir}}}})
	if err != nil {
		return "", err
	}
	args := []string{"--bg", "--name", r.name()}
	for _, option := range [][2]string{{"--model", r.Model}, {"--effort", r.Effort}} {
		if option[1] != "" {
			args = append(args, option[0], option[1])
		}
	}
	tools, allowed := "Read,Grep,Glob", []string{}
	if graph {
		tools += ",Bash"
		allowed = append(allowed, "Bash(graphify query *)")
	}
	for _, name := range refineTools {
		allowed = append(allowed, "mcp__ticketer__"+name)
	}
	args = append(args, "--restricted", "--strict-mcp-config", "--mcp-config", string(mcp), "--permission-mode", "dontAsk", "--tools", tools, "--allowedTools")
	return c.startWith(ctx, folder, append(args, allowed...), prompt)
}

// started finds the session in what claude says after it started one.
func started(stdout string) (string, error) {
	m := sessionID.FindStringSubmatch(stdout)
	if m == nil {
		return "", tell("claude didn't say which session it started. Look in `claude agents`, and update Claude Code")
	}
	return m[1], nil
}

// errGone means that there is no such session any more.
var errGone = errors.New("the session is gone")

// resume lets a session whose turn is over go on with a prompt. It keeps all that it
// was started with: with options of its own, claude would start a copy. An id it
// doesn't know would give an empty new session, so look for it first.
func (c claude) resume(ctx context.Context, id, prompt string) (string, error) {
	all, err := c.sessions(ctx, "--all")
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(all, func(s session) bool { return s.ID == id && s.SessionID != "" })
	if i < 0 {
		return "", errGone
	}
	if info, err := os.Stat(all[i].Cwd); err != nil || !info.IsDir() { // its worktree was removed
		return "", errGone
	}
	// While it is open, though idle, claude would start a copy too. An error
	// is fine: it may be stopped already.
	_, _, _ = c.run(ctx, all[i].Cwd, "stop", id)
	stdout, stderr, err := c.run(ctx, all[i].Cwd, "--bg", "--resume", all[i].SessionID, "--", prompt)
	if err != nil {
		return "", failed(ctx, stderr, err)
	}
	return started(stdout)
}

// unfinished returns the sessions that haven't finished, by id. Those with a
// state that it doesn't know are among them.
func (c claude) unfinished(ctx context.Context) (map[string]session, error) {
	list, err := c.sessions(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]session{}
	for _, s := range list {
		if s.ID != "" && !slices.Contains([]string{"done", "failed", "stopped"}, s.State) {
			out[s.ID] = s
		}
	}
	return out, nil
}

type session struct {
	ID, Name, State, Status, Cwd string
	SessionID                    string `json:"sessionId"`
}

// sessions is claude's own list of them.
func (c claude) sessions(ctx context.Context, options ...string) (out []session, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stdout, stderr, err := c.run(ctx, "", append([]string{"agents", "--json"}, options...)...)
	if err != nil {
		return nil, failed(ctx, stderr, err)
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		return nil, tell("claude's list of agents can't be read. Update Claude Code, or Ticketer")
	}
	return out, nil
}
