//go:build integration

package daemon

import "golang.org/x/sys/windows"

func suspend(pid int) error { return control(pid, "NtSuspendProcess") }

func resume(pid int) error { return control(pid, "NtResumeProcess") }

func control(pid int, function string) error {
	p, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, uint32(pid))
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(p) }()
	if status, _, _ := windows.NewLazySystemDLL("ntdll.dll").NewProc(function).Call(uintptr(p)); status != 0 {
		return windows.NTStatus(status)
	}
	return nil
}
