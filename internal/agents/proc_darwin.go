package agents

import (
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

// zombie is SZOMB of sys/proc.h: it has ended, and nobody asked how.
const zombie = 5

// processStart is when a process started, which tells it from a later one with
// the same pid. errNoProcess means that none runs.
func processStart(pid int) (string, error) {
	gone := func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	if gone() {
		return "", errNoProcess
	}
	p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		if gone() { // it ended just now
			return "", errNoProcess
		}
		return "", fmt.Errorf("can't look at process %d: %w", pid, err)
	}
	if p.Proc.P_stat == zombie {
		return "", errNoProcess
	}
	return fmt.Sprintf("%d.%06d", p.Proc.P_starttime.Sec, p.Proc.P_starttime.Usec), nil
}
