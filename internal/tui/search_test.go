//go:build unit

package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// finds checks what the search shows, in order, and which one is chosen.
func (u *ui) finds(chosen string, want ...string) {
	u.t.Helper()
	got := []string{}
	for _, t := range u.m.search.found {
		got = append(got, t.Id)
	}
	assert.Equal(u.t, append([]string{}, want...), got)
	assert.Equal(u.t, chosen, u.m.search.ticket)
	if chosen != "" {
		u.sees("› " + chosen)
	}
}

func (u *ui) look(text string) {
	u.t.Helper()
	u.press("ctrl+u")
	u.typeText(text)
}

func TestSearch(t *testing.T) {
	u := board(t)
	labels, description := []string{"Größe"}, "Some **doing** here\nand there"
	_, err := u.c.UpdateTicket(t.Context(), "WEB-001", api.TicketUpdate{Labels: &labels, Description: &description})
	require.NoError(t, err)
	u.press("r", "/")
	u.finds("WEB-005", "WEB-005", "WEB-001", "WEB-002", "WEB-003", "WEB-004")
	u.sees("Later", "Backlog", "5 tickets", "Esc back")

	for text, want := range map[string][]string{
		"todo": {"WEB-001", "WEB-002", "WEB-003"}, " TODO 2 ": {"WEB-002"}, "web-004": {"WEB-004"}, "005": {"WEB-005"},
		"AND THERE": {"WEB-001"}, "größe": {"WEB-001"},
		"doing": {"WEB-004", "WEB-001"}, // the title comes first
	} {
		u.look(text)
		u.finds(want[0], want...)
		// The daemon finds the same.
		same := must[[]api.Ticket](t)(u.c.ListTickets(t.Context(), api.ListTicketsParams{Q: &want[0]}))
		assert.NotEmpty(t, same)
	}
	u.look("qux")
	u.finds("")
	u.sees("Nothing has “qux” in its ID", "0 tickets")
	u.press("enter", "down", "up")
	u.sees("Search WEB")
	u.press("ctrl+u")
	u.send(tea.PasteMsg{Content: "Todo\n3"})
	u.finds("WEB-003", "WEB-003")
	assert.Empty(t, u.writes)
	u.press("esc")
	u.closed()
	u.on("todo", "WEB-001")
}

// The keys of the board are text here.
func TestSearch_TypesEveryKey(t *testing.T) {
	u := board(t)
	u.press("/")
	u.typeText("qd<>nbpr?/ v")
	assert.Equal(t, "qd<>nbpr?/ v", u.m.search.input.Value())
	assert.Empty(t, u.writes)
	u.press("ctrl+c")
	assert.True(t, u.quit)
}

func TestSearch_OpensAndComesBack(t *testing.T) {
	u := board(t)
	u.press("/")
	u.typeText("todo")
	u.press("down", "enter")
	u.sees("╭─ WEB-002 ─", "Todo 2", "Status    Todo")
	u.press("esc")
	u.finds("WEB-002", "WEB-001", "WEB-002", "WEB-003")
	u.sees(" / todo")

	// Editing, moving and deleting work from there.
	u.press("enter", "e", "!", "ctrl+s")
	u.sees("╭─ WEB-002 ─", "Todo 2!", "Saved WEB-002")
	u.press(">", "esc")
	u.finds("WEB-002", "WEB-001", "WEB-003", "WEB-002")
	u.sees("In Progress")
	u.press("enter", "d", "y")
	u.sees("Search WEB", "Deleted WEB-002")
	u.finds("WEB-003", "WEB-001", "WEB-003")

	// The board is where the opened ticket is, also off the board.
	u.look("later")
	u.press("enter")
	u.sees("Web App · Backlog", "╭─ WEB-005 ─")
	u.press("esc", "esc")
	u.closed()
	u.on("backlog", "WEB-005")
}

func TestSearch_FollowsChanges(t *testing.T) {
	u := board(t)
	u.press("/")
	u.typeText("todo")
	u.press("down")
	u.ticket("backlog", "Todo first")
	u.send(changed{"WEB"})
	u.finds("WEB-002", "WEB-006", "WEB-001", "WEB-002", "WEB-003")
	require.NoError(t, u.c.DeleteTicket(t.Context(), "WEB-002"))
	u.send(changed{"WEB"})
	u.finds("WEB-003", "WEB-006", "WEB-001", "WEB-003")
	u.press("x")
	u.finds("")
	require.NoError(t, u.c.DeleteProject(t.Context(), "WEB"))
	u.send(changed{"WEB"})
	u.press("ctrl+u")
	u.sees("There are no tickets.")
}

func TestSearch_ManyResults(t *testing.T) {
	u := newUI(t)
	u.project("WEB", "Web")
	for i := range 40 {
		u.ticket("todo", fmt.Sprintf("Number %d.", i+1))
	}
	u.start(80, 24)
	u.press("/")
	u.sees("Number 1.", "Number 16.", "40 tickets")
	u.misses("Number 17.")
	u.press("pgdown")
	u.sees("› WEB-017", "Number 2.")
	u.press("pgup", "up")
	u.sees("› WEB-001")
	u.press("pgdown", "pgdown", "pgdown", "down")
	u.sees("› WEB-040")
	u.press("4")
	u.sees("› WEB-004")
	u.send(tea.WindowSizeMsg{Width: 16, Height: 6})
	u.sees("Search WEB", "/ 4", "› WEB-004")
}
