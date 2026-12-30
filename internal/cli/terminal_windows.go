package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// readHidden reads a line from a console without showing it.
func readHidden(console *os.File) (string, error) {
	handle := windows.Handle(console.Fd())
	var before uint32
	if err := windows.GetConsoleMode(handle, &before); err != nil {
		return "", fmt.Errorf("reading from the terminal: %w", err)
	}
	restore := func() { _ = windows.SetConsoleMode(handle, before) }
	defer restore()

	// Ctrl+C must not leave the user's shell without echo.
	signals, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	defer close(done)
	go func() {
		select {
		case <-signals:
			restore()
			os.Exit(int(windows.STATUS_CONTROL_C_EXIT))
		case <-done:
		}
	}()

	hidden := before&^windows.ENABLE_ECHO_INPUT | windows.ENABLE_LINE_INPUT | windows.ENABLE_PROCESSED_INPUT
	if err := windows.SetConsoleMode(handle, hidden); err != nil {
		return "", fmt.Errorf("reading from the terminal: %w", err)
	}
	line, err := readLine(console)
	return strings.TrimSuffix(line, "\r"), err
}
