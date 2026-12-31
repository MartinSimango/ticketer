//go:build unit

package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func TestBoard_KeysMoveTheCursor(t *testing.T) {
	for _, keys := range [][4]string{{"right", "left", "down", "up"}, {"l", "h", "j", "k"}} {
		right, left, down, up := keys[0], keys[1], keys[2], keys[3]
		u := board(t)
		u.sees("Web App · Board", "4 tickets, 1 in backlog", "Todo 3", "In Progress 1", "Under Review 0", "Done 0")
		u.on("todo", "WEB-001")
		u.press(up, left)
		u.on("todo", "WEB-001")
		u.press(down, down)
		u.on("todo", "WEB-003")
		u.press(down)
		u.on("todo", "WEB-003")
		u.press(right)
		u.on("in_progress", "WEB-004")
		u.press(right, right, right, right)
		u.on("done", "")
		u.press(left, left, left)
		u.on("todo", "WEB-001")
	}
	u := board(t)
	for _, tc := range [][2]string{{"G", "WEB-003"}, {"g", "WEB-001"}, {"end", "WEB-003"}, {"home", "WEB-001"}, {"pgdown", "WEB-003"}, {"pgup", "WEB-001"}} {
		u.press(tc[0])
		u.on("todo", tc[1])
	}
}

func TestBoard_KeysMoveTheTicket(t *testing.T) {
	for _, keys := range [][2]string{{"<", ">"}, {"[", "]"}} {
		u := board(t)
		u.press("j", keys[1])
		u.on("in_progress", "WEB-002")
		u.sees("WEB-002 → In Progress", "Todo 2", "In Progress 2")
		assert.Equal(t, []string{`POST /tickets/WEB-002/move {"status":"in_progress"}`}, u.writes)
		assert.Equal(t, 1, u.get("WEB-002").Position, "at the end")

		// The cursor goes with it to the backlog and back.
		u.press(keys[0], keys[0])
		u.on("backlog", "WEB-002")
		u.sees("Web App · Backlog", "WEB-002 → Backlog")
		u.press(keys[0])
		assert.Len(t, u.writes, 3, "there is no column before it")
		u.press(keys[1])
		u.on("todo", "WEB-002")
		u.sees("Web App · Board")

		u.press("l", "l", keys[1])
		assert.Len(t, u.writes, 4, "there is no ticket")
		for range 4 {
			u.press(keys[1])
		}
		u.press("h", "h", "h", "g")
		for range 5 {
			u.press(keys[1])
		}
		u.on("done", u.m.cursor().ticket)
		assert.Equal(t, "done", u.get(u.m.cursor().ticket).Status)
	}
}

func TestBoard_QuickMovesHappenInOrder(t *testing.T) {
	u := board(t)
	u.held = true
	u.press(">", ">", ">")
	u.on("done", "WEB-001")
	u.sees("Todo 2", "Done 1")
	u.send(changed{"WEB"})
	u.release()
	u.on("done", "WEB-001")
	assert.Equal(t, "done", u.get("WEB-001").Status)
	assert.Len(t, u.writes, 3)
	assert.Empty(t, u.m.moves)
}

func TestBoard_FailedMoveIsUndone(t *testing.T) {
	u := board(t)
	u.broken.Store(true)
	u.press("<")
	u.on("todo", "WEB-001")
	u.sees("Web App · Board", "Todo 3", "something went wrong")

	u.broken.Store(false)
	require.NoError(t, u.c.DeleteColumn(t.Context(), "WEB", "under_review", api.DeleteColumnParams{}))
	u.press("l", ">")
	u.on("in_progress", "WEB-004")
	u.sees("Not moved. ", "under_review")
	u.misses("Under Review")
}

func TestBoard_Delete(t *testing.T) {
	u := board(t)
	for _, no := range []string{"n", "esc", "N"} {
		u.press("j", "d")
		u.sees("Delete WEB-002? (y/n) Todo 2")
		u.press("x", "enter", "q", "j", "space")
		u.sees("Delete WEB-002? (y/n)")
		u.press(no, "k")
		u.misses("Delete WEB-002")
	}
	assert.Empty(t, u.writes)

	u.press("j", "d", "y")
	assert.Equal(t, []string{"DELETE /tickets/WEB-002"}, u.writes)
	u.sees("Deleted WEB-002", " Todo 2 ")
	u.misses("WEB-002 medium")
	u.on("todo", "WEB-003")

	u.press("l", "l", "d")
	assert.Nil(t, u.m.ask, "there is no ticket")

	u.press("h", "d")
	u.broken.Store(true)
	u.press("y")
	u.sees("Not deleted. something went wrong", "WEB-004")
}

// The question is about one ticket, whatever happens before the answer.
func TestBoard_DeletesTheTicketAskedAbout(t *testing.T) {
	u := board(t)
	u.press("d")
	require.NoError(t, u.c.DeleteTicket(t.Context(), "WEB-001"))
	u.send(changed{"WEB"})
	u.on("todo", "WEB-002")
	u.press("y")
	assert.Equal(t, "DELETE /tickets/WEB-001", u.writes[len(u.writes)-1])
	u.sees("Ticket not found: WEB-001")
	u.get("WEB-002")
}

func TestBoard_Backlog(t *testing.T) {
	u := board(t)
	u.press("j", "b")
	u.sees("Web App · Backlog", "1 ticket ", "Later", "b board")
	u.on("backlog", "WEB-005")
	u.press("b")
	u.on("todo", "WEB-002")

	no := false
	for _, slug := range []string{"todo", "in_progress", "under_review", "done"} {
		_, err := u.c.UpdateColumn(t.Context(), "WEB", slug, api.ColumnUpdate{OnBoard: &no})
		require.NoError(t, err)
	}
	u.press("r")
	u.sees("No column is on the board. Press b")
	u.press("j", "l", ">", "d", "enter", "v", "G")
	u.press("b")
	u.sees("Backlog 1", "Todo 3", "columns 1-4 of 5", "5 tickets")
}

func TestBoard_Projects(t *testing.T) {
	u := board(t)
	u.project("API", "Backend")
	u.press("r")
	u.sees("Web App · Board")

	u.press("p")
	u.sees("Projects", "› WEB  Web App", "  API  Backend")
	for _, k := range []string{"esc", "q"} {
		u.press("j", k)
		u.sees("Web App · Board")
		u.press("p")
		u.sees("› WEB")
	}
	for _, tc := range [][2]string{{"down", "API"}, {"down", "API"}, {"up", "WEB"}, {"up", "WEB"}, {"j", "API"}, {"k", "WEB"},
		{"G", "API"}, {"g", "WEB"}, {"end", "API"}, {"home", "WEB"}, {"pgdown", "API"}, {"pgup", "WEB"}} {
		u.press(tc[0])
		u.sees("› " + tc[1])
	}
	u.press("j", "enter")
	u.sees("Backend · Board", "0 tickets")
	u.on("todo", "")

	// It stays on the old project if the new one can't be read.
	u.press("p", "k")
	u.broken.Store(true)
	u.press("enter")
	u.sees("Backend · Board", "something went wrong")
	u.broken.Store(false)
	u.press("r")
	u.sees("Backend · Board")
	u.misses("wrong")
}

func TestBoard_Refresh(t *testing.T) {
	u := board(t)
	u.ticket("todo", "New")
	u.held = true
	u.press("r")
	u.sees("Refreshing…")
	u.release()
	u.sees("Todo 4", "New")
	u.misses("Refreshing…")
}

func TestHelp(t *testing.T) {
	u := board(t)
	for _, k := range []string{"esc", "enter", "?", "q"} {
		u.press("?")
		u.sees("Move the ticket to the previous or next column", "Ctrl+S saves")
		u.press(k)
		u.sees("Web App · Board")
	}
	assert.False(t, u.quit)
	u.send(tea.WindowSizeMsg{Width: 30, Height: 8})
	u.press("?")
	u.misses("Ctrl+S saves")
	u.press("G")
	u.sees("Ctrl+S saves")
}

func TestQuit(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		u := board(t)
		u.press(k)
		assert.True(t, u.quit)
	}
	for _, before := range [][]string{{"d"}, {"n", "x"}, {"p"}, {"?"}, {"v"}, {"n", "x", "esc"}} {
		u := board(t)
		u.press(before...)
		u.press("ctrl+c")
		assert.True(t, u.quit, before)
	}
}

func TestQuit_WaitsForChanges(t *testing.T) {
	u := board(t)
	u.held = true
	u.press(">", ">", "q")
	u.step()
	assert.False(t, u.quit)
	u.sees("Saving…")
	u.release()
	assert.True(t, u.quit)
	assert.Equal(t, "under_review", u.get("WEB-001").Status)

	u = board(t)
	u.held = true
	u.press(">", "q", "q")
	u.held = false
	u.waiting = u.waiting[1:] // the move hangs
	u.release()
	assert.True(t, u.quit, "asked twice")

	u = board(t)
	u.broken.Store(true)
	u.held = true
	u.press(">", "q")
	u.release()
	assert.False(t, u.quit)
	u.sees("Not moved. something went wrong")
}

func TestDetails(t *testing.T) {
	u := board(t)
	long := "start\n\n\tcode\n" + strings.Repeat("filler\n", 40) + "the end"
	assignee, labels := "Ada", []string{"ui", "bug fix"}
	_, err := u.c.UpdateTicket(t.Context(), "WEB-002", api.TicketUpdate{Description: &long, Assignee: &assignee, Labels: &labels})
	require.NoError(t, err)
	u.press("r", "j")
	u.sees("WEB-002 medium")

	for _, open := range []string{"enter", "v", "space"} {
		for _, shut := range []string{"esc", "q", "v", "space"} {
			u.press(open)
			u.sees("Todo 2", "Status    Todo", "Priority  medium", "Assignee  Ada", "Labels    ui, bug fix", " start ", " │ code ")
			u.misses("the end")
			u.press(shut)
			u.closed()
			u.on("todo", "WEB-002")
		}
	}
	u.press("v")
	for _, tc := range []struct{ key, sees, misses string }{
		{"down", "Status", "the end"}, {"j", "start", "Todo 2"}, {"k", "start", ""}, {"up", "Todo 2", ""},
		{"pgdown", "filler", "start"}, {"pgup", "start", ""}, {"G", "the end", "start"}, {"g", "start", "the end"},
		{"end", "the end", "start"}, {"home", "start", "the end"},
	} {
		u.press(tc.key)
		u.sees(tc.sees)
		if tc.misses != "" {
			u.misses(tc.misses)
		}
	}

	u.press(">")
	u.sees("Status    In Progress", "WEB-002 → In Progress")
	u.press("enter")
	u.sees("Edit WEB-002")
	u.press("esc")
	u.sees("Status    In Progress")
	u.press("?", "esc")
	u.closed()
	u.on("in_progress", "WEB-002")
	u.press("v", "d", "y")
	u.closed()
	u.sees("Web App · Board", "Deleted WEB-002")
}

func TestDetails_OfADeletedTicketStay(t *testing.T) {
	u := board(t)
	u.press("v")
	require.NoError(t, u.c.DeleteTicket(t.Context(), "WEB-001"))
	u.send(changed{"WEB"})
	for range 2 {
		u.sees("This ticket was deleted.", "Todo 1", "Status    Todo", "WEB-001 was deleted")
		u.press("d")
	}
	u.press("enter", ">")
	assert.Nil(t, u.m.ask)
	assert.Nil(t, u.m.form)
	assert.Empty(t, u.writes)
	u.press("esc")
	u.on("todo", "WEB-002")
}

// What others do must not move the user away from a ticket.
func TestLive_CursorStays(t *testing.T) {
	u := board(t)
	u.press("j")
	first := 0
	_, err := u.c.MoveTicket(t.Context(), "WEB-004", api.TicketMove{Status: "todo", Position: &first})
	require.NoError(t, err)
	u.send(changed{"OTHER"})
	u.sees("Todo 3")
	u.send(changed{"WEB"})
	u.sees("Todo 4")
	u.on("todo", "WEB-002")
	u.misses("was")

	_, err = u.c.MoveTicket(t.Context(), "WEB-002", api.TicketMove{Status: "done"})
	require.NoError(t, err)
	u.send(changed{"WEB"})
	u.on("done", "WEB-002")

	_, err = u.c.MoveTicket(t.Context(), "WEB-002", api.TicketMove{Status: "backlog"})
	require.NoError(t, err)
	u.send(changed{""})
	u.on("done", "")
	u.sees("Web App · Board", "WEB-002 was moved to Backlog")

	u.press("h", "h", "h", "j")
	u.on("todo", "WEB-001")
	require.NoError(t, u.c.DeleteTicket(t.Context(), "WEB-001"))
	u.send(changed{"WEB"})
	u.on("todo", "WEB-003")
	u.sees("WEB-001 was deleted")

	name := "To do"
	_, err = u.c.UpdateColumn(t.Context(), "WEB", "todo", api.ColumnUpdate{Name: &name})
	require.NoError(t, err)
	_, err = u.c.ReorderColumns(t.Context(), "WEB", []string{"done", "in_progress", "under_review", "backlog", "todo"})
	require.NoError(t, err)
	u.send(changed{"WEB"})
	u.on("todo", "WEB-003")
	assert.Equal(t, 3, u.m.cursor().col)
	u.sees("To do 2")
}

func TestLive_BurstsLoadOnce(t *testing.T) {
	u := board(t)
	u.held = true
	for range 100 {
		u.send(changed{"WEB"})
	}
	assert.Len(t, u.waiting, 1)
	assert.Len(t, u.m.jobs, 1, "one more, for what the running one misses")
	u.release()
}

func TestLive_ProjectDeleted(t *testing.T) {
	u := board(t)
	u.project("API", "Backend")
	require.NoError(t, u.c.DeleteProject(t.Context(), "WEB"))
	u.send(changed{"WEB"})
	u.sees("Backend · Board", "Project WEB was deleted")
	u.press("j")
	u.sees("Backend · Board", "? help")
}

func TestLive_DaemonStopsAndComesBack(t *testing.T) {
	u := board(t)
	u.down.Store(true)
	u.send(connection{errDown})
	u.sees("Web App · Board", "not connected", "Ticketer doesn't answer. Trying again…", "WEB-001", "? help")
	u.press("j")
	u.on("todo", "WEB-002")
	u.press(">")
	u.sees("Not moved. Ticketer doesn't answer", "Todo 3")
	u.press("r")
	u.sees("Couldn't load the tickets.", "WEB-001")

	u.down.Store(false)
	u.ticket("done", "While away")
	u.send(connection{})
	u.sees("While away")
	u.misses("answer", "not connected", "Couldn't")
	u.on("todo", "WEB-002")
}

func TestFirstLoad(t *testing.T) {
	u := newUI(t)
	assert.Empty(t, u.m.View().Content, "the size isn't known")
	u.m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	u.sees("Loading…")
	u.broken.Store(true)
	u.start(80, 24)
	u.sees("Couldn't load the tickets. something went wrong", "Press r to try again")
	u.press("j", "l", "enter", "d", "b", "v", "<", "n")
	u.broken.Store(false)
	u.press("r")
	u.sees("No projects yet", "ticketer project create")
	u.press("n")
	u.sees("There is no project")
	u.press("p")
	u.sees("No projects.")
	u.press("j", "enter")

	u.project("WEB", "Web")
	u.send(changed{"WEB"}) // it isn't the one shown, as there is none
	u.send(changed{""})
	u.sees("Web · Board")
}

func TestBoard_ManyTickets(t *testing.T) {
	u := newUI(t)
	u.project("WEB", "Web")
	for i := range 30 {
		u.ticket("todo", fmt.Sprintf("Number %d.", i+1))
	}
	u.start(80, 24)
	u.sees("Number 1.", "Number 10.", "↓20", "Todo 30")
	u.misses("Number 11.", "↑")
	u.press("pgdown")
	u.on("todo", "WEB-011")
	u.sees("Number 11.", "Number 2.", "↑1", "↓19")
	u.press("k")
	u.sees("↑1") // it only scrolls when it has to
	u.press("G")
	u.sees("Number 30.", "↑20")
	u.misses("↓")

	u.send(tea.WindowSizeMsg{Width: 80, Height: 8})
	u.on("todo", "WEB-030")
	u.sees("Number 30.")
	u.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	u.sees("Number 30.", "Number 21.")

	// The place stays when leaving the column.
	u.press("l")
	u.sees("Number 30.")
}

func TestBoard_ManyColumns(t *testing.T) {
	u := board(t)
	for i := range 6 {
		_, err := u.c.CreateColumn(t.Context(), "WEB", api.ColumnCreate{Name: fmt.Sprintf("Extra %d", i+1)})
		require.NoError(t, err)
	}
	u.press("r")
	u.sees("columns 1-4 of 10")
	for range 9 {
		u.press("l")
	}
	u.on("extra_6", "")
	u.sees("columns 7-10 of 10", "Extra 3", "Extra 6")
	u.misses("Extra 2")
	u.press("h", "h", "h")
	u.sees("columns 7-10 of 10")
	u.press("h")
	u.sees("columns 6-9 of 10")
	u.send(tea.WindowSizeMsg{Width: 200, Height: 24})
	u.sees("Todo 3", "Extra 6")
	u.misses("columns")
	u.send(tea.WindowSizeMsg{Width: 20, Height: 24})
	u.sees("Extra 2")
	u.misses("Extra 1", "Extra 3")
	u.on("extra_2", "")
}

// u.check looks at the screen after each step.
func TestAnySize(t *testing.T) {
	u := board(t)
	description := strings.Repeat("漢字 and 👨‍👩‍👧 "+strings.Repeat("x", 90)+"\n", 5)
	title := "日本語のとても長いタイトル 🎉 with e\u0301 and 👩🏽‍💻 at the end"
	_, err := u.c.UpdateTicket(t.Context(), "WEB-001", api.TicketUpdate{Title: &title, Description: &description})
	require.NoError(t, err)
	u.press("r")
	screens := map[string][]string{
		"board": nil, "backlog": {"b"}, "details": {"v"}, "help": {"?"}, "projects": {"p"}, "question": {"d"},
		"form": {"e"}, "description": {"e", "down", "down", "down"}, "labels": {"e", "up"},
		"search": {"/"}, "no results": {"/", "~"}, "details from search": {"/", "enter"},
	}
	for name, keys := range screens {
		t.Run(name, func(t *testing.T) {
			u.send(tea.WindowSizeMsg{Width: 80, Height: 24})
			u.press(keys...)
			for _, offline := range []string{"", errDown.Error()} {
				u.m.offline = offline
				for _, w := range []int{2, 16, 17, 39, 80, 200} {
					for _, h := range []int{5, 6, 9, 24, 50} {
						u.send(tea.WindowSizeMsg{Width: w, Height: h})
						u.press("j")
						u.press("k")
					}
				}
			}
			u.m.offline = ""
			u.send(tea.WindowSizeMsg{Width: 80, Height: 24})
			if u.m.form != nil {
				u.m.form = nil
			}
			u.m.ask, u.m.screen, u.m.search, u.m.backlog = nil, boardScreen, nil, false
		})
	}
}

func TestTooSmall_KeysDoNothing(t *testing.T) {
	u := board(t)
	u.send(tea.WindowSizeMsg{Width: 15, Height: 24})
	u.sees("Terminal too s…")
	u.press(">", "d", "y", "enter", "x", "q")
	assert.Empty(t, u.writes)
	assert.False(t, u.quit)
	u.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	u.on("todo", "WEB-001")
	u.sees("Web App · Board")
	u.send(tea.WindowSizeMsg{Width: 15, Height: 24})
	u.press("ctrl+c")
	assert.True(t, u.quit)
}

// Tickets can hold anything. u.check looks for what must not get through.
func TestHostileText(t *testing.T) {
	const evil = "\x1b[2J\x1b]0;x\x07\u009b1m\u202eevil\r\n\ttext\u2028"
	u := newUI(t)
	u.project("WEB", evil)
	_, err := u.c.CreateColumn(t.Context(), "WEB", api.ColumnCreate{Name: evil})
	require.NoError(t, err)
	labels, assignee, description := []string{evil}, evil, evil
	_, err = u.c.CreateTicket(t.Context(), api.TicketCreate{Project: "WEB", Title: evil, Description: &description, Assignee: &assignee, Labels: &labels})
	require.NoError(t, err)
	u.start(120, 30)
	for _, keys := range [][]string{{"b"}, {"v"}, {"esc", "d"}, {"n", "p"}, {"esc", "/"}, {"esc", "e"}, {"down", "down", "down", "down"}, {"up"}} {
		u.press(keys...)
		u.sees("evil")
	}

	// Looking at the form changes nothing.
	u.press("ctrl+s")
	assert.Empty(t, u.writes)
	u.sees("Nothing changed")
}

func TestStyles(t *testing.T) {
	u := board(t)
	raw := u.m.View().Content
	assert.Contains(t, raw, "\x1b[7m›☑ Todo 1", "the selected ticket is reversed")

	hex := regexp.MustCompile(`^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$`)
	backgrounds := map[string][]string{"light": {"#ffffff", "#fdf6e3"}, "dark": {"#000000", "#1e1e1e", "#282a36"}, "either": {"#ffffff", "#000000"}}
	for i, h := range []hue{cyan, grey, blue, yellow, red} {
		for on, shade := range map[string]string{"light": h.light, "dark": h.dark, "either": h.either} {
			assert.Regexp(t, hex, shade)
			for _, background := range backgrounds[on] {
				assert.GreaterOrEqual(t, contrast(shade, background), 4.5, "colour %d on %s", i, background)
			}
		}
	}
}

func TestScrollTo(t *testing.T) {
	for _, tc := range [][5]int{{0, 0, 5, 3, 0}, {0, 5, 5, 10, 1}, {4, 2, 5, 10, 2}, {4, 6, 5, 10, 4}, {8, 9, 5, 10, 5}, {3, 0, 1, 0, 0}} {
		assert.Equal(t, tc[4], scrollTo(tc[0], tc[1], tc[2], tc[3]), "%v", tc)
	}
}

func TestLayout_BoxesLineUp(t *testing.T) {
	u := board(t)
	for _, l := range strings.Split(u.screen(), "\n")[1:23] {
		runes := []rune(l)
		require.Len(t, runes, 80)
		assert.True(t, slices.Contains([]rune("┏┃┗"), runes[0]) && slices.Contains([]rune("╮│╯"), runes[79]), l)
	}
}
