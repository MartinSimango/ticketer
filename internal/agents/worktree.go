package agents

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/MartinSimango/ticketer/internal/safetext"
)

var ticketID = regexp.MustCompile(`^[A-Za-z0-9]+-[0-9]+$`)

// worktree gives a ticket a Git worktree of its own under the data directory, on
// its own branch, and the same one when it starts again. dir is the source's
// folder in it. writable are the folders of the repository outside it that a
// commit writes to: not its hooks or settings. Claude makes its own worktrees.
func worktree(ctx context.Context, dataDir, source, ticket string) (dir string, writable []string, err error) {
	if !ticketID.MatchString(ticket) {
		return "", nil, tell("can't make a worktree for the ticket %s", ticket)
	}
	git := func(folder string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = folder
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			said := strings.Join(strings.Fields(safetext.Line(stderr.String())), " ")
			return "", tell("can't make a worktree. Git says: %s (%w). Without one, set worktree = false", said, err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	common := func(folder string) (string, error) {
		return git(folder, "rev-parse", "--path-format=absolute", "--git-common-dir")
	}
	repository, err := common(source)
	if err != nil {
		return "", nil, err
	}
	below, err := git(source, "rev-parse", "--show-prefix")
	if err != nil {
		return "", nil, err
	}
	root := filepath.Join(dataDir, "worktrees", ticket)
	if _, err := os.Stat(root); err == nil {
		if of, err := common(root); err != nil || of != repository {
			return "", nil, tell("%s is there, and isn't a worktree of the ticket's source. Move it away", root)
		}
	} else {
		if _, err := git(source, "worktree", "prune"); err != nil {
			return "", nil, err
		}
		branch := "ticketer/" + ticket
		args := []string{"worktree", "add", root, branch}
		if _, err := git(source, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
			args = []string{"worktree", "add", "-b", branch, root}
		}
		if _, err := git(source, args...); err != nil {
			return "", nil, err
		}
	}
	own, err := git(root, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return "", nil, err
	}
	writable = []string{own, filepath.Join(repository, "objects"), filepath.Join(repository, "refs"), filepath.Join(repository, "logs")}
	return filepath.Join(root, below), writable, nil
}
