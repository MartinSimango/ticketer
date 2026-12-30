// They need a Unix terminal.

//go:build integration && !windows

package tui

import (
	"fmt"
	"os"
	"os/exec"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

const panicEnv = "TICKETER_TEST_PANIC"

// panics is a UI that panics when a key is pressed.
type panics struct{ where string }

func (p panics) Init() tea.Cmd { return nil }

func (p panics) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.KeyPressMsg); ok {
		if p.where == "command" {
			return p, func() tea.Msg { panic("oh no") }
		}
		panic("oh no")
	}
	return p, nil
}

func (p panics) View() tea.View { return tea.View{Content: "ready", AltScreen: true} }

// The terminal must be usable after a bug, wherever it is.
func TestRun_RestoresTheTerminalAfterAPanic(t *testing.T) {
	if where := os.Getenv(panicEnv); where != "" { // this is the program in the terminal
		pressed := make(chan struct{})
		err := run(t.Context(), panics{where}, func(func(tea.Msg)) {
			if where == "watcher" {
				panic("oh no")
			}
			<-pressed
		})
		fmt.Println("it returned:", err)
		os.Exit(7)
	}
	for _, where := range []string{"update", "command", "watcher"} {
		t.Run(where, func(t *testing.T) {
			self, err := os.Executable()
			require.NoError(t, err)
			cmd := exec.Command(self, "-test.run=^TestRun_RestoresTheTerminalAfterAPanic$")
			cmd.Env = append(os.Environ(), panicEnv+"="+where)
			term := testsupport.StartInTerminal(t, cmd, 80, 24)
			if where != "watcher" {
				term.Sees("ready")
				term.Type("x")
			}
			assert.Equal(t, 7, term.Exits())
			assert.Contains(t, term.Output(), "oh no")
			assert.Contains(t, term.Screen(), "it returned: ")
			assert.Contains(t, term.Screen(), tea.ErrProgramPanic.Error())
		})
	}
}
