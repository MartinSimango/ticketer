//go:build !windows

package daemon

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// flock tries to lock f, for this process alone or shared with others that
// only look. It reports false if another process has it.
func flock(f *os.File, alone bool) (bool, error) {
	how := syscall.LOCK_SH
	if alone {
		how = syscall.LOCK_EX
	}
	for {
		err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		case !errors.Is(err, syscall.EINTR):
			return false, err
		}
	}
}

// stopRequests is what a daemon listens to besides signals. It needs nothing
// else here: RequestStop sends SIGTERM.
type stopRequests struct{}

func listenForStop(Instance) (stopRequests, error) { return stopRequests{}, nil }

func (stopRequests) context(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(parent)
}

func (stopRequests) Close() error { return nil }

// RequestStop asks a process that serves to stop, and doesn't wait for it. It
// is no error if the process is gone. Only call it for the holder of a lock:
// the pid can be another program's otherwise.
func (i Instance) RequestStop() error {
	if err := syscall.Kill(i.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

// startDetached starts cmd in a session of its own, so that it outlives this
// process and its terminal.
func startDetached(cmd *exec.Cmd) (*exec.Cmd, error) {
	cmd.Dir = "/" // don't keep the current directory in use
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, cmd.Start()
}

// passingDirs are where executables don't stay.
func passingDirs() []string {
	return []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders", "/private/var/folders"}
}

// onDiskImage reports whether a file is on a read-only volume of a Mac.
func onDiskImage(path string) bool {
	const rdonly = 1 // MNT_RDONLY, which the syscall package lacks
	var fs syscall.Statfs_t
	return runtime.GOOS == "darwin" && syscall.Statfs(path, &fs) == nil && fs.Flags&rdonly != 0
}

// process is a daemon that is stopping. What it does after it gave up the lock
// is in nobody's way here.
type process struct{}

func openProcess(int) process { return process{} }

func (process) wait(context.Context) {}

func (process) close() {}
