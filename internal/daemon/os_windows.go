package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// flock tries to lock f, for this process alone or shared with others that
// only look. It reports false if another process has it.
//
// It locks one byte far past the end of any file: Windows doesn't let others
// read what is locked, and the state file has to stay readable.
func flock(f *os.File, alone bool) (bool, error) {
	how := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if alone {
		how |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	at := &windows.Overlapped{OffsetHigh: 1 << 30}
	err := windows.LockFileEx(windows.Handle(f.Fd()), how, 0, 1, 0, at)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_IO_PENDING) {
		return false, nil
	}
	return err == nil, err
}

// stopRequests is the event with which RequestStop asks this process to stop.
// Windows has no signal for a process without a console.
type stopRequests struct{ event windows.Handle }

// stopEvent names the event of a process. All sessions of the user see it, so
// that one opened over SSH can stop the daemon of the desktop.
func stopEvent(i Instance) (*uint16, error) {
	return windows.UTF16PtrFromString(fmt.Sprintf(`Global\ticketer-stop-%d-%d`, i.PID, i.StartedAt.UnixNano()))
}

func listenForStop(i Instance) (stopRequests, error) {
	name, err := stopEvent(i)
	if err != nil {
		return stopRequests{}, err
	}
	// Its default protection lets only this user and administrators use it.
	event, err := windows.CreateEvent(nil, 1, 0, name)
	if err != nil && event != 0 {
		_ = windows.CloseHandle(event) // it exists, so it isn't ours
	}
	if err != nil {
		return stopRequests{}, fmt.Errorf("creating the event that stops it: %w", err)
	}
	return stopRequests{event}, nil
}

// context returns one that ends when parent does, or when a stop is requested.
// Call cancel before Close.
func (s stopRequests) context(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := windows.WaitForSingleObject(s.event, windows.INFINITE); err == nil {
			cancel()
		}
	}()
	return ctx, func() {
		cancel()
		_ = windows.SetEvent(s.event) // ends the wait
		<-done
	}
}

func (s stopRequests) Close() error {
	if s.event == 0 {
		return nil
	}
	return windows.CloseHandle(s.event)
}

// RequestStop asks a process that serves to stop, and doesn't wait for it. It
// is no error if the process is gone.
func (i Instance) RequestStop() error {
	name, err := stopEvent(i)
	if err != nil {
		return err
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(event) }()
	return windows.SetEvent(event)
}

// startDetached starts cmd without a console, so that it shows no window and
// outlives this process and its terminal.
func startDetached(cmd *exec.Cmd) (*exec.Cmd, error) {
	cmd.Dir = filepath.VolumeName(cmd.Path) + `\` // don't keep the current directory in use
	const flags = windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP
	// Programs such as editors end all processes of their job when they exit.
	// Not every job can be left.
	free := *cmd
	free.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags | windows.CREATE_BREAKAWAY_FROM_JOB}
	err := free.Start()
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return &free, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	return cmd, cmd.Start()
}

// passingDirs are where executables don't stay.
func passingDirs() []string {
	dirs := []string{os.TempDir()}
	// It can have a short name, such as RUNNER~1.
	if long, err := filepath.EvalSymlinks(dirs[0]); err == nil {
		dirs = append(dirs, long)
	}
	return dirs
}

func onDiskImage(string) bool { return false }

// process is a daemon that is stopping. Its executable can't be deleted until
// it has ended, which is a moment after it gave up the lock.
type process struct{ handle windows.Handle }

// openProcess needs the pid of a daemon that holds its lock.
func openProcess(pid int) process {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return process{}
	}
	return process{h}
}

// wait returns when the process has ended, or ctx has.
func (p process) wait(ctx context.Context) {
	for p.handle != 0 && ctx.Err() == nil {
		if got, err := windows.WaitForSingleObject(p.handle, 50); err != nil || got == windows.WAIT_OBJECT_0 {
			return
		}
	}
}

func (p process) close() {
	if p.handle != 0 {
		_ = windows.CloseHandle(p.handle)
	}
}
