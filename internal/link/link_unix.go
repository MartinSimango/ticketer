//go:build !windows

package link

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const name = "ticketer"

// inApp is how the path of a ticketer that belongs to the desktop app ends.
const inApp = ".app/Contents/MacOS/" + name

// Install links dir/ticketer to exe. It replaces a link to the desktop app,
// which breaks when the app moves, and refuses to replace anything else.
// searchPath is the user's PATH. An empty dir stands for ~/.local/bin.
func Install(exe, dir, searchPath string) (*Result, error) {
	dir, err := linkDir(dir)
	if err != nil {
		return nil, err
	}
	target, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, fmt.Errorf("finding the ticketer executable: %w", err)
	}
	r := &Result{Path: filepath.Join(dir, name), Target: target}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating the directory for the link: %w", err)
	}
	if err := replace(target, r.Path); err != nil {
		return nil, err
	}

	for _, d := range filepath.SplitList(searchPath) {
		if same(d, dir) {
			r.OnPath = true
			break
		}
		if other := filepath.Join(d, name); r.HiddenBy == "" && executable(other) && !same(other, target) {
			r.HiddenBy = other
		}
	}
	r.Message = r.message()
	return r, nil
}

// linkDir is the absolute path of the directory for the link.
func linkDir(dir string) (string, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("finding the home directory: %w", err)
		}
		dir = filepath.Join(home, ".local", "bin")
	}
	return filepath.Abs(dir)
}

// Remove deletes dir/ticketer if it is a symbolic link to exe, and changes
// nothing otherwise. An empty dir stands for ~/.local/bin.
func Remove(exe, dir string) (*Removal, error) {
	dir, err := linkDir(dir)
	if err != nil {
		return nil, err
	}
	r := &Removal{Path: filepath.Join(dir, name)}
	info, err := os.Lstat(r.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		r.Message = "There is no " + r.Path + ", so nothing was changed."
	case err != nil:
		return nil, err
	case info.Mode()&fs.ModeSymlink == 0 || !same(r.Path, exe):
		r.Message = r.Path + " isn't a link to this ticketer, so nothing was changed."
	default:
		if err := os.Remove(r.Path); err != nil {
			return nil, fmt.Errorf("removing the link: %w", err)
		}
		r.Removed, r.Message = true, "Removed the link "+r.Path+"."
	}
	return r, nil
}

func replace(target, path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.Symlink(target, path); err != nil {
			return fmt.Errorf("creating the link: %w", err)
		}
		return nil
	}
	if err != nil {
		return err
	}
	var current string
	if info.Mode()&fs.ModeSymlink != 0 {
		if current, err = os.Readlink(path); err != nil {
			return err
		}
	}
	if current != "" && same(path, target) {
		return nil
	}
	if !strings.HasSuffix(current, inApp) {
		return fmt.Errorf("%s exists, and isn't a link to Ticketer.app. Move it away first", path)
	}
	// A rename, so that the command is never missing.
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.Symlink(target, tmp); err != nil {
		return fmt.Errorf("creating the link: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replacing the link: %w", err)
	}
	return nil
}

func (r *Result) message() string {
	dir := filepath.Dir(r.Path)
	m := fmt.Sprintf("%s now runs %s.", r.Path, r.Target)
	if strings.HasSuffix(r.Target, inApp) {
		m += " If you move or rename the app, do this again."
	}
	if !r.OnPath {
		m += fmt.Sprintf("\n\n%s is not on your PATH. For zsh, add this line to ~/.zshrc and open a new terminal:\n\nexport PATH=\"%s:$PATH\"", dir, dir)
	}
	if r.HiddenBy != "" {
		m += fmt.Sprintf("\n\nAnother ticketer is on your PATH too, and runs instead of this one unless %s comes first: %s", dir, r.HiddenBy)
	}
	return m
}

func executable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0
}

// LoginPath is the PATH of a new terminal. An app that wasn't started from one
// has another, so this asks the user's shell. If that fails, it is this
// process's PATH.
func LoginPath(ctx context.Context) string {
	const mark = "__ticketer_path__"
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// The marks tell the PATH from what the user's profile prints.
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c",
		"echo "+mark+"; /usr/bin/printenv PATH; echo "+mark)
	cmd.WaitDelay = time.Second // for what the profile left running
	// An interactive shell would take the terminal away from this process.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, _ := cmd.Output()
	if parts := strings.Split(string(out), mark+"\n"); len(parts) == 3 {
		if path := strings.TrimSpace(parts[1]); path != "" {
			return path
		}
	}
	return os.Getenv("PATH")
}
