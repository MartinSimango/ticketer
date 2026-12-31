//go:build unit

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// rows is the screen by line.
func (u *ui) rows() []string { return strings.Split(u.screen(), "\n") }

// row is the number of the line with text in it.
func (u *ui) row(text string) int {
	u.t.Helper()
	for i, l := range u.rows() {
		if strings.Contains(l, text) {
			return i
		}
	}
	u.t.Fatalf("no %q in\n%s", text, u.screen())
	return 0
}

func TestModal_LeavesTheBoardAround(t *testing.T) {
	u := board(t)
	u.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	for _, tc := range []struct{ key, title string }{{"enter", "╭─ WEB-001 ─"}, {"e", "╭─ Edit WEB-001 ─"}, {"n", "╭─ New ticket in WEB ─"}, {"/", "╭─ Search WEB ─"}} {
		u.press(tc.key)
		u.sees(tc.title, "Web App · Board", "4 tickets, 1 in backlog", "┏ Todo 3")
		assert.Contains(t, u.m.View().Content, u.m.style.muted.Render("┏ Todo 3 " + strings.Repeat("━", 19) + "┓╭ In Progress 1 " + strings.Repeat("─", 13) + "╮╭ Under Review 0 " + strings.Repeat("─", 12) + "╮╭ Done 0 " + strings.Repeat("─", 20) + "╮")[:20])
		u.press("esc")
		u.closed()
	}

	// What others do shows behind it.
	u.press("n")
	u.ticket("done", "Meanwhile")
	u.send(changed{"WEB"})
	u.sees("New ticket in WEB", "Done 1")

	// Without space for both, it has the screen.
	for _, size := range []tea.WindowSizeMsg{{Width: 49, Height: 40}, {Width: 120, Height: 13}} {
		u.send(size)
		u.sees(" New ticket in WEB")
		u.misses("╭", "Todo 3", "Web App")
	}
	u.send(tea.WindowSizeMsg{Width: 50, Height: 14})
	u.sees("╭─ New ticket in WEB ─")
}

// Characters of any width under the edge must not move it.
func TestModal_EdgesLineUp(t *testing.T) {
	u := newUI(t)
	u.project("WEB", "Web")
	for _, title := range []string{strings.Repeat("漢字", 20), "a" + strings.Repeat("漢字", 20), strings.Repeat("👨‍👩‍👧", 20), strings.Repeat("e\u0301", 60)} {
		for _, status := range []string{"todo", "in_progress", "under_review", "done"} {
			u.ticket(status, title)
		}
	}
	u.start(80, 24)
	for _, cells := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
		u.m.cells = cells
		u.press("/")
		for width := 50; width < 130; width += 7 { // odd and even
			u.send(tea.WindowSizeMsg{Width: width, Height: 24})
			inner, _ := u.m.room()
			left := (width - inner - 2) / 2
			top := u.row("╭─ Search")
			for _, l := range u.rows()[top : top+20] {
				assert.Equal(t, width, cells.StringWidth(l), l)
				assert.Contains(t, "╭│╰", u.m.slice(l, left, left+1), l)
				assert.Contains(t, "╮│╯", u.m.slice(l, left+inner+1, left+inner+2), l)
			}
		}
		u.press("esc")
	}
}

func TestModal_StaysInPlace(t *testing.T) {
	u := board(t)
	u.press("e", "tab")
	at := u.row("╭─ Edit")
	u.press("enter", "enter") // more lines
	assert.Equal(t, at, u.row("╭─ Edit"))
	high := api.High
	_, err := u.c.UpdateTicket(t.Context(), "WEB-001", api.TicketUpdate{Priority: &high})
	require.NoError(t, err)
	u.send(changed{"WEB"})
	u.sees("was changed in the meantime")
	assert.Equal(t, at, u.row("╭─ Edit"))
	for range 30 {
		u.press("enter")
	}
	u.sees("╭─ Edit", "Labels", "╰─")
}

func TestModal_SaysHowMuchThereIs(t *testing.T) {
	u := board(t)
	long := strings.Repeat("line\n", 100)
	_, err := u.c.UpdateTicket(t.Context(), "WEB-001", api.TicketUpdate{Description: &long})
	require.NoError(t, err)
	u.press("r", "enter")
	u.sees("─ ↓90 ╯")
	u.press("j")
	u.sees("─ ↑1 ↓89 ╯")
	u.press("G")
	u.sees("─ ↑90 ╯")
	u.send(tea.WindowSizeMsg{Width: 40, Height: 24})
	u.sees("↑")
}

func TestSlice(t *testing.T) {
	m := &model{}
	for _, tc := range []struct {
		text     string
		from, to int
		want     string
	}{
		{"abcdef", 0, 3, "abc"}, {"abcdef", 2, 4, "cd"}, {"abc", 2, 5, "c  "}, {"abc", 5, 7, "  "}, {"abc", 2, 2, ""},
		{"漢字x", 0, 3, "漢 "}, {"漢字x", 1, 5, " 字x"}, {"漢字x", 1, 3, "  "}, {"e\u0301x", 1, 2, "x"},
	} {
		assert.Equal(t, tc.want, m.slice(tc.text, tc.from, tc.to), "%q %d-%d", tc.text, tc.from, tc.to)
	}
}
