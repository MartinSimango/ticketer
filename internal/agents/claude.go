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
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// maxOutput is how much of what claude writes is read.
const maxOutput = 4 << 20

// tellableError is a failure of claude. Its text is for the user.
type tellableError struct{ error }

func (e tellableError) Unwrap() error { return e.error }

func tell(format string, args ...any) error { return tellableError{fmt.Errorf(format, args...)} }

// claude is the path of the program.
type claude string

// findClaude looks for the program. A daemon that is started at login has a
// short PATH, without the folders that the user's shell adds to it.
func findClaude(configured string) (claude, error) {
	if configured != "" {
		if _, err := exec.LookPath(configured); err != nil || !filepath.IsAbs(configured) {
			return "", tell("TICKETER_CLAUDE must be the full path of claude, but it is %s", configured)
		}
		return claude(configured), nil
	}
	if path, err := exec.LookPath("claude"); err == nil {
		return claude(path), nil
	}
	home, _ := os.UserHomeDir()
	for _, folder := range []string{
		"~/.local/bin", "~/.claude/local", "/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin",
		"~/.npm-global/bin", "~/.volta/bin", "~/.bun/bin", "~/bin",
	} {
		if rest, ok := strings.CutPrefix(folder, "~"); ok {
			if home == "" {
				continue
			}
			folder = home + rest
		}
		if path, err := exec.LookPath(filepath.Join(folder, "claude")); err == nil {
			return claude(path), nil
		}
	}
	return "", tell("can't find claude. Install Claude Code, or start the daemon with TICKETER_CLAUDE set to its full path")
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
	args := []string{"--bg", "--name", r.Ticket}
	if r.Worktree {
		args = append(args, "--worktree", r.Ticket) // the same one when it is started again
	}
	for _, option := range [][2]string{{"--model", r.Model}, {"--effort", r.Effort}, {"--permission-mode", r.PermissionMode}} {
		if option[1] != "" {
			args = append(args, option[0], option[1])
		}
	}
	stdout, stderr, err := c.run(ctx, folder, append(args, "--", prompt)...)
	if err != nil {
		return "", failed(ctx, stderr, err)
	}
	return started(stdout)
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

// prompt is what the agent is told. It has the ticket's id, not its text: other
// users of the computer can see it in the list of processes.
func prompt(ticket, folder string, worktree bool, columns []api.Column) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Work on the ticket %[1]s in Ticketer. Read it first, with the tool get_ticket of the MCP server ticketer, or else with the command: ticketer ticket show %[1]s\n\n", ticket)
	b.WriteString("Follow the instructions of this repository, such as its AGENTS.md or CLAUDE.md. ")
	b.WriteString("Ticketer started you because the user moved the ticket, and nobody is watching. ")
	b.WriteString("Then read what was asked and decided about it, with list_questions. ")
	b.WriteString("If you can't go on without an answer, ask with ask_questions, leave the ticket where it is, commit nothing unfinished, and stop: you are started again when the user has answered.\n\n")
	if worktree {
		fmt.Fprintf(&b, "You are in a Git worktree of your own. The main copy of the code is %s. Files that Git ignores are only there: you may read them, but change nothing in it. "+
			"Commit your work on the branch of your worktree. Don't push or merge it, whatever the repository's instructions say: the user does that.\n\n", folder)
	}
	if slices.ContainsFunc(columns, func(c api.Column) bool { return c.Slug == "under_review" }) {
		b.WriteString("When you are done, move the ticket to under_review. ")
	} else {
		b.WriteString("When you are done, leave the ticket where it is. ")
	}
	b.WriteString("Add to the end of its description what you did, how you checked it, and what the user should look at.")
	return b.String()
}

// resumePrompt is what an agent is told after the user answered its questions.
func resumePrompt(ticket string) string {
	return fmt.Sprintf("The user answered your questions about %s. Read the answers with list_questions, and the ticket again with get_ticket, since it may have changed. Then go on. If you can't without another answer, ask again in the same way, and stop.", ticket)
}
