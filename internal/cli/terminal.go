package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// maxHidden is how long a typed line can be: macOS drops what comes after it.
const maxHidden = 1022

// readHidden reads a line from a terminal without showing it.
func readHidden(terminal *os.File) (string, error) {
	fd := int(terminal.Fd())
	before, err := unix.IoctlGetTermios(fd, getTermios)
	if err != nil {
		return "", fmt.Errorf("reading from the terminal: %w", err)
	}
	restore := func() { _ = unix.IoctlSetTermios(fd, setTermios, before) }
	defer restore()

	// Ctrl+C must not leave the user's shell without echo.
	signals, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)
	defer close(done)
	go func() {
		select {
		case s := <-signals:
			restore()
			signal.Stop(signals)
			_ = syscall.Kill(os.Getpid(), s.(syscall.Signal))
		case <-done:
		}
	}()

	hidden := *before
	hidden.Lflag &^= unix.ECHO
	hidden.Lflag |= unix.ICANON | unix.ISIG
	hidden.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, setTermios, &hidden); err != nil {
		return "", fmt.Errorf("reading from the terminal: %w", err)
	}
	return readLine(terminal)
}

// readLine reads up to the end of the line, and nothing after it.
func readLine(r io.Reader) (string, error) {
	var line strings.Builder
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 0 && err == nil {
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if n == 0 || b[0] == '\n' {
			break
		}
		line.WriteByte(b[0])
	}
	if line.Len() > maxHidden {
		return "", errors.New("that is too long to type or paste. Use a file or an environment variable")
	}
	return line.String(), nil
}
