//go:build integration && windows

package daemon

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// The uninstaller has no console, and gives the program none.
func TestStop_WithoutAConsole(t *testing.T) {
	newManager(t) // sets the environment
	for _, dir := range []string{os.Getenv("TICKETER_DATA_DIR"), filepath.Join(t.TempDir(), "missing")} {
		t.Setenv("TICKETER_DATA_DIR", dir)
		_, handle, err := syscall.StartProcess(binary, []string{binary, "daemon", "stop"}, &syscall.ProcAttr{
			Env: os.Environ(), Files: []uintptr{0, 0, 0},
			Sys: &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS},
		})
		require.NoError(t, err)
		process := windows.Handle(handle)
		got, err := windows.WaitForSingleObject(process, 10_000)
		require.NoError(t, err)
		if !assert.EqualValues(t, windows.WAIT_OBJECT_0, got, "it hangs") {
			_ = windows.TerminateProcess(process, 1)
		}
		var code uint32
		require.NoError(t, windows.GetExitCodeProcess(process, &code))
		assert.Zero(t, code)
		_ = windows.CloseHandle(process)
	}
}

// Programs can end all that they started when they exit, with a job.
func TestStart_OutlivesTheJobOfItsStarter(t *testing.T) {
	m, _ := newManager(t)
	job, err := windows.CreateJobObject(nil, nil)
	require.NoError(t, err)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	require.NoError(t, err)

	starter := exec.Command(binary, "daemon", "start")
	starter.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	require.NoError(t, starter.Start())
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(starter.Process.Pid))
	require.NoError(t, err)
	require.NoError(t, windows.AssignProcessToJobObject(job, process))
	require.NoError(t, windows.CloseHandle(process))
	require.NoError(t, resume(starter.Process.Pid))
	require.NoError(t, starter.Wait())
	require.NoError(t, windows.CloseHandle(job))

	time.Sleep(300 * time.Millisecond)
	s, err := m.Status(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, s.Health)
}

// An update renames the program while its daemon runs, and an uninstaller
// deletes it right after the daemon stopped.
func TestExecutable_CanBeReplacedAndDeleted(t *testing.T) {
	m, _ := newManager(t)
	program, err := os.ReadFile(binary)
	require.NoError(t, err)
	m.executable = filepath.Join(t.TempDir(), "ticketer.exe")
	require.NoError(t, os.WriteFile(m.executable, program, 0o700))
	_, _, err = m.Start(t.Context())
	require.NoError(t, err)

	old := strings.TrimSuffix(m.executable, ".exe") + ".old"
	require.NoError(t, os.Rename(m.executable, old))
	require.NoError(t, os.WriteFile(m.executable, program, 0o700))
	s, err := m.Status(t.Context())
	require.NoError(t, err)
	assert.NotNil(t, s.Health)
	_, err = m.Stop(t.Context())
	require.NoError(t, err)
	assert.NoError(t, os.Remove(old))
}
