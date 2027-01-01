//go:build unit

package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// body is the JSON sent with the only change so far.
func (u *ui) body() string {
	u.t.Helper()
	require.Len(u.t, u.writes, 1)
	_, body, _ := strings.Cut(u.writes[0], " {")
	return "{" + body
}

func TestForm_Create(t *testing.T) {
	u := board(t)
	u.press("l", "n")
	u.sees("New ticket in WEB", "‹ task ›", "‹ In Progress ›", "‹ medium ›", "‹ none ›", "Ctrl+S save")
	u.typeText("Fix ünï ")
	u.send(tea.PasteMsg{Content: "漢字\nnow\x1b[2J"})
	u.press("tab")
	u.typeText("one")
	u.press("enter", "enter")
	u.typeText("two")
	u.send(tea.PasteMsg{Content: "\r\nthree"})
	u.press("tab", "right", "tab", "left", "tab", "right", "right", "tab", "left", "tab")
	u.sees("‹ bug ›", "‹ Todo ›", "‹ urgent ›", "‹ high ›")
	u.typeText("Ada")
	u.press("tab")
	u.typeText("ui, auth ,, UI")
	u.press("enter")

	assert.JSONEq(t, `{"project":"WEB","title":"Fix ünï 漢字 now[2J","description":"one\n\ntwo\nthree","type":"bug",
		"status":"todo","priority":"urgent","effort":"high","assignee":"Ada","labels":["ui"," auth ",""," UI"]}`, u.body())
	assert.Equal(t, []string{"ui", "auth"}, u.get("WEB-006").Labels)
	u.closed()
	u.sees("Web App · Board", "Created WEB-006", "Todo 4")
	u.on("todo", "WEB-006")
	u.send(tea.WindowSizeMsg{Width: 200, Height: 30})
	u.sees("WEB-006 urgent · Ada · effort high · ui")
	u.press("enter")
	u.sees("Effort    high")
}

func TestForm_CreateInTheOtherView(t *testing.T) {
	u := board(t)
	u.press("n")
	u.typeText("x")
	u.press("tab", "tab", "tab", "left", "ctrl+s")
	u.closed()
	u.sees("Web App · Backlog", "Created WEB-006")
	u.on("backlog", "WEB-006")
}

func TestForm_EditSendsOnlyChanges(t *testing.T) {
	assignee, labels, description := "Ada", []string{"ui", "auth"}, "a\r\nb\tc\u202e"
	for name, tc := range map[string]struct {
		keys []string
		want string
	}{
		"title":       {[]string{"!"}, `{"title":"Todo 1!"}`},
		"description": {[]string{"tab", "!"}, `{"description":"!a\nb    c\u202e"}`},
		"type":        {[]string{"tab", "tab", "left"}, `{"type":"story"}`},
		"status":      {[]string{"tab", "tab", "tab", "right"}, `{"status":"in_progress"}`},
		"priority":    {[]string{"up", "up", "up", "up", "left"}, `{"priority":"low"}`},
		"effort":      {[]string{"up", "up", "up", "right"}, `{"effort":"low"}`},
		"assignee":    {[]string{"up", "up", "ctrl+u"}, `{"assignee":""}`},
		"labels":      {[]string{"shift+tab", "ctrl+u", "x"}, `{"labels":["x"]}`},
		"two":         {[]string{"!", "up", "ctrl+u"}, `{"title":"Todo 1!","labels":[""]}`},
	} {
		t.Run(name, func(t *testing.T) {
			u := board(t)
			_, err := u.c.UpdateTicket(t.Context(), "WEB-001", api.TicketUpdate{Assignee: &assignee, Labels: &labels, Description: &description})
			require.NoError(t, err)
			u.press("r", "e")
			u.sees("Edit WEB-001", "Todo 1", "Ada", "ui, auth", " a ", " b    c ")
			u.press(tc.keys...)
			u.press("ctrl+s")
			assert.JSONEq(t, tc.want, u.body())
			assert.Equal(t, "PATCH /tickets/WEB-001", u.writes[0][:22])
			u.closed()
			u.sees("Web App · Board", "Saved WEB-001")
			u.on(u.get("WEB-001").Status, "WEB-001")
		})
	}
}

func TestForm_Source(t *testing.T) {
	u := board(t)
	path := t.TempDir()
	for _, name := range []string{"Shop", "API"} {
		u.press("r", "n")
		u.misses("Source") // nothing to choose yet
		u.press("esc")
		_, err := u.c.CreateSource(t.Context(), "WEB", api.SourceCreate{Path: path, Name: &name})
		require.NoError(t, err)
	}
	u.press("r", "n")
	u.sees("Source")
	u.typeText("x")
	u.press("up", "right", "right")
	u.sees("‹ Shop ›")
	u.press("enter")
	u.closed()
	assert.Equal(t, "shop", u.get("WEB-006").Source)
	u.press("enter")
	u.sees("Source    Shop")
	u.press("e", "shift+tab", "right")
	u.sees("‹ none ›")
	u.press("ctrl+s")
	assert.Empty(t, u.get("WEB-006").Source)
}

func TestForm_NothingChanged(t *testing.T) {
	for _, keys := range [][]string{{"ctrl+s"}, {"esc"}, {"x", "backspace", "esc"}, {"up", "enter"}, {"tab", "tab", "right", "left", "ctrl+s"}} {
		u := board(t)
		u.press("e")
		u.press(keys...)
		u.closed()
		assert.Empty(t, u.writes)
	}
}

func TestForm_MovesBetweenFields(t *testing.T) {
	u := board(t)
	u.press("e")
	at := func(want field) {
		t.Helper()
		assert.Equal(t, want, u.m.form.focus)
		u.sees("› " + fieldNames[want])
	}
	for _, k := range []string{"tab", "down"} {
		for i := range sourceField {
			at(i)
			u.press(k)
		}
	}
	for _, k := range []string{"shift+tab", "up"} {
		for i := range sourceField {
			u.press(k)
			at(sourceField - 1 - i)
		}
	}
	u.press("enter")
	at(descriptionField)

	// In the description, ↑ and ↓ only leave at the first and last line.
	u.typeText("a")
	u.press("enter", "b", "up")
	at(descriptionField)
	u.press("up")
	at(titleField)
	u.press("down", "down")
	at(descriptionField)
	u.press("down")
	at(typeField)
	for i := typeField; i < labelsField; i++ {
		u.press("enter")
		at(i + 1)
	}
}

func TestForm_EscAsksBeforeLosingText(t *testing.T) {
	u := board(t)
	u.press("n")
	u.typeText("Precious")
	u.press("esc")
	u.sees("Discard your changes? (y/n)", "Precious")
	assert.Nil(t, u.m.View().Cursor)
	u.press("x")
	u.send(tea.PasteMsg{Content: "pasted"})
	u.press("n", "!")
	u.sees("Precious!")
	u.press("esc", "y")
	u.closed()
	assert.Empty(t, u.writes)
}

func TestForm_KeepsTextWhenSavingFails(t *testing.T) {
	u := board(t)
	u.press("n", "ctrl+s")
	u.sees("Title is required", "New ticket")
	assert.Empty(t, u.writes)

	u.typeText("Precious")
	for _, broken := range []func(bool){u.broken.Store, u.down.Store} {
		broken(true)
		u.press("ctrl+s")
		u.sees("Not saved. ", "Precious", "New ticket in WEB")
		broken(false)
	}
	u.sees("The change\n may have been made")
	u.typeText("!")
	u.press("ctrl+s")
	u.sees("Created WEB-006", "Precious!")
}

func TestForm_WhileSaving(t *testing.T) {
	u := board(t)
	u.press("n")
	u.typeText("Slow")
	u.held = true
	u.press("ctrl+s", "x", "esc", "ctrl+s", "tab")
	u.send(tea.PasteMsg{Content: "x"})
	u.sees("Saving…", "Slow")
	assert.Nil(t, u.m.View().Cursor)
	u.release()
	u.sees("Created WEB-006")
	assert.Len(t, u.writes, 1)
	assert.Equal(t, "Slow", u.get("WEB-006").Title)
}

// Whatever happens in the meantime, a form stays open with its text.
func TestForm_StaysDuringUpdates(t *testing.T) {
	u := board(t)
	u.press("j", "e")
	u.typeText(" typed")
	u.press("tab")
	x := *u.m.View().Cursor
	high := api.High
	_, err := u.c.UpdateTicket(t.Context(), "WEB-002", api.TicketUpdate{Priority: &high})
	require.NoError(t, err)
	u.send(changed{"WEB"})
	u.sees("Todo 2 typed", "WEB-002 was changed in the meantime", "‹ medium ›")
	assert.Equal(t, x, *u.m.View().Cursor)

	u.send(connection{errDown})
	u.sees("Todo 2 typed", "not connected", "Trying again")
	u.send(connection{})
	u.press("ctrl+s")
	assert.JSONEq(t, `{"title":"Todo 2 typed"}`, u.body())
	assert.Equal(t, high, u.get("WEB-002").Priority)

	u.press("e", "!")
	require.NoError(t, u.c.DeleteTicket(t.Context(), "WEB-002"))
	u.send(changed{"WEB"})
	u.sees("Todo 2 typed!", "WEB-002 was deleted in the meantime")
	u.press("ctrl+s")
	u.sees("Todo 2 typed!", "Not saved. Ticket not found: WEB-002")

	require.NoError(t, u.c.DeleteProject(t.Context(), "WEB"))
	u.send(changed{"WEB"})
	u.sees("Todo 2 typed!")
	u.press("up", "right", "esc", "y")
	u.sees("No projects yet")
}

func TestForm_LongText(t *testing.T) {
	u := board(t)
	long := strings.Repeat("line\n", 300) + "the end"
	_, err := u.c.UpdateTicket(t.Context(), "WEB-001", api.TicketUpdate{Description: &long})
	require.NoError(t, err)
	u.press("r", "e")
	u.typeText(strings.Repeat("very ", 30) + "long")
	u.sees("very long", "Labels")
	u.press("tab", "pgdown", "pgdown", "!", "ctrl+s")
	got := u.get("WEB-001")
	assert.Len(t, strings.Split(got.Description, "\n"), 301, "nothing is cut off")
	assert.Equal(t, long, strings.Replace(got.Description, "!", "", 1))
	assert.Len(t, got.Title, 6+154)

	u.press("e")
	u.send(tea.WindowSizeMsg{Width: 80, Height: 6})
	u.press("up")
	u.sees("› Labels")
	u.misses("Title")

	// More than the text area can hold can't be edited, rather than lost.
	long = strings.Repeat("\n", maxLines)
	_, err = u.c.UpdateTicket(t.Context(), "WEB-002", api.TicketUpdate{Description: &long})
	require.NoError(t, err)
	u.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	u.press("esc", "r", "j", "e", "!", "tab", "x")
	u.sees("too long to edit here")
	u.press("ctrl+s")
	assert.Equal(t, long, u.get("WEB-002").Description)
	assert.Equal(t, "Todo 2!", u.get("WEB-002").Title)
}

func TestForm_DeletedStatus(t *testing.T) {
	u := board(t)
	u.press("l", "l", "n", "x")
	require.NoError(t, u.c.DeleteColumn(t.Context(), "WEB", "under_review", api.DeleteColumnParams{}))
	u.send(changed{"WEB"})
	u.press("ctrl+s")
	u.sees("Not saved. ", "under_review")
	u.press("tab", "tab", "tab", "right")
	u.sees("‹ Backlog ›")
	u.press("ctrl+s")
	u.sees("Created WEB-006")
}

func TestForm_CursorIsWhereTheTextGoes(t *testing.T) {
	u := board(t)
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 141, Height: 41}, {Width: 49, Height: 24}, {Width: 16, Height: 6}} {
		u.send(size)
		u.press("n")
		u.typeText("漢a")
		for _, text := range []string{"漢a", "漢b", "漢c"} { // title, description, assignee
			c := u.m.View().Cursor
			line := strings.Split(u.screen(), "\n")[c.Y]
			assert.True(t, strings.HasSuffix(u.m.slice(line, 0, c.X), text), "%v: %q in %q", size, text, line)
			switch text {
			case "漢a":
				u.press("tab")
				u.typeText("漢b")
			case "漢b":
				u.press("tab", "tab", "tab", "tab", "tab")
				u.typeText("漢c")
			}
		}
		u.press("esc", "y")
	}

	// Where nothing is around the form, in cells.
	u.send(tea.WindowSizeMsg{Width: 49, Height: 24})
	u.press("n")
	assert.Equal(t, tea.Position{X: 14, Y: 2}, u.m.View().Cursor.Position)
	u.typeText("漢a")
	assert.Equal(t, tea.Position{X: 17, Y: 2}, u.m.View().Cursor.Position)
	u.press("tab", "x", "enter")
	assert.Equal(t, tea.Position{X: 14, Y: 4}, u.m.View().Cursor.Position)
	u.press("tab")
	assert.Nil(t, u.m.View().Cursor)
	u.press("up", "up", "up", "home")
	assert.Equal(t, tea.Position{X: 14, Y: 2}, u.m.View().Cursor.Position)
}
