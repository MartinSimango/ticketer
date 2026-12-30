//go:build !windows

package testsupport

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// patience is how long a terminal waits for what a test expects.
const patience = 20 * time.Second

// Terminal is a program running in a real pseudo-terminal, and the screen that
// a terminal emulator makes of its output.
type Terminal struct {
	t       *testing.T
	cmd     *exec.Cmd
	control *os.File // the emulator's end
	before  *term.State
	exited  chan struct{}
	silent  chan struct{} // closed after the last output

	mu       sync.Mutex
	emulator *cvt.Emulator
	modes    map[ansi.Mode]bool // those that were set or reset
	output   []byte
}

// StartInTerminal starts a program in a terminal of its own. It is killed when
// the test ends, if it still runs then.
func StartInTerminal(t *testing.T, cmd *exec.Cmd, width, height int) *Terminal {
	t.Helper()
	s := &Terminal{
		t: t, cmd: cmd, exited: make(chan struct{}), silent: make(chan struct{}),
		emulator: cvt.NewEmulator(width, height), modes: map[ansi.Mode]bool{},
	}
	control, terminal, err := pty.Open()
	require.NoError(t, err)
	defer func() { _ = terminal.Close() }() // so that the output ends with the program
	s.control = control
	require.NoError(t, pty.Setsize(s.control, &pty.Winsize{Cols: uint16(width), Rows: uint16(height)}))
	s.before = s.settings()
	s.emulator.SetCallbacks(cvt.Callbacks{
		EnableMode:  func(m ansi.Mode) { s.modes[m] = true },
		DisableMode: func(m ansi.Mode) { s.modes[m] = false },
	})

	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "COLORTERM=truecolor", "NO_COLOR=", "CLICOLOR_FORCE=", "TMUX=", "TERM_PROGRAM=")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = terminal, terminal, terminal
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	require.NoError(t, cmd.Start())
	go func() {
		_ = cmd.Wait()
		close(s.exited)
	}()
	go func() {
		_, _ = io.Copy(s, s.control)
		close(s.silent)
	}()
	go func() { _, _ = io.Copy(s.control, s.emulator) }() // its answers to the program
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-s.exited
		_ = s.control.Close()
		_ = s.emulator.Close()
	})
	return s
}

// Write takes output of the program.
func (s *Terminal) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.output = append(s.output, p...)
	return s.emulator.Write(p)
}

// Screen is the text on the screen.
func (s *Terminal) Screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.emulator.String()
}

// Output is everything the program wrote so far.
func (s *Terminal) Output() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.output)
}

// Type sends text, or the characters that a key sends.
func (s *Terminal) Type(text string) {
	s.t.Helper()
	_, err := io.WriteString(s.control, text)
	require.NoError(s.t, err)
}

// Until waits for the screen to be as wanted, which what describes.
func (s *Terminal) Until(what string, wanted func(screen string) bool) {
	s.t.Helper()
	for deadline := time.Now().Add(patience); ; time.Sleep(5 * time.Millisecond) {
		screen := s.Screen()
		if wanted(screen) {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("still waiting for %s. The screen:\n%s", what, screen)
		}
	}
}

// Sees waits until all of the texts are on the screen.
func (s *Terminal) Sees(texts ...string) {
	s.t.Helper()
	for _, text := range texts {
		s.Until("the text "+text, func(screen string) bool { return strings.Contains(screen, text) })
	}
}

// Misses waits until none of the texts is on the screen.
func (s *Terminal) Misses(texts ...string) {
	s.t.Helper()
	for _, text := range texts {
		s.Until("no text "+text, func(screen string) bool { return !strings.Contains(screen, text) })
	}
}

// Resize changes the size, which the program gets a signal about.
func (s *Terminal) Resize(width, height int) {
	s.t.Helper()
	s.mu.Lock()
	s.emulator.Resize(width, height)
	s.mu.Unlock()
	require.NoError(s.t, pty.Setsize(s.control, &pty.Winsize{Cols: uint16(width), Rows: uint16(height)}))
}

// Signal sends the program a signal.
func (s *Terminal) Signal(signal os.Signal) {
	s.t.Helper()
	require.NoError(s.t, s.cmd.Process.Signal(signal))
}

// Exits waits for the program to end, checks that it left the terminal as it
// was, and returns its exit code.
func (s *Terminal) Exits() int {
	s.t.Helper()
	for _, done := range []chan struct{}{s.exited, s.silent} {
		select {
		case <-done:
		case <-time.After(patience):
			s.t.Fatalf("it doesn't exit. The screen:\n%s", s.Screen())
		}
	}
	assert.Equal(s.t, s.before, s.settings(), "the terminal's settings")

	s.mu.Lock()
	defer s.mu.Unlock()
	assert.False(s.t, s.emulator.IsAltScreen(), "the alternate screen is left")
	assert.False(s.t, s.emulator.CursorHidden(), "the cursor shows")
	for mode, set := range s.modes {
		usual := mode == ansi.ModeTextCursorEnable || mode == ansi.ModeAutoWrap
		assert.Equal(s.t, usual, set, "mode %d", mode.Mode())
	}
	return s.cmd.ProcessState.ExitCode()
}

func (s *Terminal) settings() *term.State {
	s.t.Helper()
	state, err := term.GetState(s.control.Fd())
	require.NoError(s.t, err)
	return state
}
