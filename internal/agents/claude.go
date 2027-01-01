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
	stdout, stderr, err := c.run(ctx, folder, append(args, prompt)...)
	if err != nil {
		return "", failed(ctx, stderr, err)
	}
	m := sessionID.FindStringSubmatch(stdout)
	if m == nil {
		return "", tell("claude didn't say which session it started. Look in `claude agents`, and update Claude Code")
	}
	return m[1], nil
}

// atWork returns the sessions that haven't finished: their names, by id. What it
// doesn't understand counts as at work.
func (c claude) atWork(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stdout, stderr, err := c.run(ctx, "", "agents", "--json")
	if err != nil {
		return nil, failed(ctx, stderr, err)
	}
	var sessions []struct{ ID, Name, State string }
	if err := json.Unmarshal([]byte(stdout), &sessions); err != nil {
		return nil, tell("claude's list of agents can't be read. Update Claude Code, or Ticketer")
	}
	out := map[string]string{}
	for _, s := range sessions {
		if s.ID != "" && !slices.Contains([]string{"done", "failed", "stopped"}, s.State) {
			out[s.ID] = s.Name
		}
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
	b.WriteString("If you can't go on without an answer, add your question at the end of the ticket's description, keep what is there, leave the ticket where it is, and stop.\n\n")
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
