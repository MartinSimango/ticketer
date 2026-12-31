package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// search finds tickets of the project, on the board and off it. They are all
// here already, so it asks the daemon nothing. It looks where the API does.
type search struct {
	input  textinput.Model
	found  []api.Ticket
	ticket string // the chosen one, which stays chosen when others come and go
	at     int
	first  int // first ticket on the screen
}

func (m *model) openSearch() tea.Cmd {
	m.screen = searchScreen
	m.search = &search{input: newInput("")}
	m.look()
	return m.search.input.Focus()
}

// look finds the tickets again, after the text or the tickets changed.
func (m *model) look() {
	s := m.search
	if s == nil {
		return
	}
	text := strings.ToLower(strings.TrimSpace(s.input.Value()))
	has := func(in string) bool { return strings.Contains(strings.ToLower(in), text) }
	s.found = nil
	var rest []api.Ticket
	for _, c := range m.columns {
		for _, t := range m.cards[c.Slug] {
			if has(t.Id) || has(t.Title) {
				s.found = append(s.found, t)
			} else if slices.ContainsFunc(t.Labels, has) || has(t.Description) {
				rest = append(rest, t)
			}
		}
	}
	s.found = append(s.found, rest...)
}

// count says how many there are.
func (s *search) count() string {
	if len(s.found) == 1 {
		return "1 ticket"
	}
	return fmt.Sprintf("%d tickets", len(s.found))
}

func (m *model) settleSearch() {
	s := m.search
	if i := slices.IndexFunc(s.found, func(t api.Ticket) bool { return t.Id == s.ticket }); i >= 0 {
		s.at = i
	}
	s.at = max(0, min(s.at, len(s.found)-1))
	s.ticket = ""
	if len(s.found) > 0 {
		s.ticket = s.found[s.at].Id
	}
	width, height := m.room()
	s.first = scrollTo(s.first, s.at, height-2, len(s.found))
	s.input.SetWidth(max(1, width-4)) // the mark, and the cursor after the text
	s.input.SetCursor(s.input.Position())
}

func (m *model) searchKey(msg tea.KeyPressMsg) tea.Cmd {
	s := m.search
	_, height := m.room()
	by := 0
	switch msg.String() {
	case "esc":
		m.screen, m.search = boardScreen, nil
		return nil
	case "enter":
		if len(s.found) > 0 {
			t := s.found[s.at]
			m.follow(t)
			m.openDetails(t)
		}
		return nil
	case "up", "ctrl+p":
		by = -1
	case "down", "ctrl+n":
		by = 1
	case "pgup":
		by = 2 - height
	case "pgdown":
		by = height - 2
	default:
		return m.searchText(msg)
	}
	s.at, s.ticket = s.at+by, ""
	return nil
}

// searchText passes typed or pasted text on. Other text starts at the best one.
func (m *model) searchText(msg tea.Msg) (cmd tea.Cmd) {
	s := m.search
	before := s.input.Value()
	s.input, cmd = s.input.Update(msg)
	if s.input.Value() != before {
		s.at, s.ticket = 0, ""
		m.look()
	}
	return cmd
}

// searchLines draws the text and what it finds, and says where the cursor is.
func (m *model) searchLines(width, height int) ([]string, *tea.Cursor) {
	s := m.search
	cursor := s.input.Cursor()
	if cursor != nil {
		cursor.X += 3
	}
	lines := []string{m.line(width, span{" / ", m.style.accent}, span{s.input.View(), m.style.plain}), ""}
	if len(s.found) == 0 {
		text := "There are no tickets."
		if typed := strings.TrimSpace(s.input.Value()); typed != "" {
			text = "Nothing has “" + typed + "” in its ID, title, description or labels."
		}
		for _, l := range m.wrap(text, width-2) {
			lines = append(lines, " "+m.style.muted.Render(l))
		}
	}
	ids, names := 0, 0
	for _, t := range s.found {
		ids = max(ids, m.cells.StringWidth(t.Id))
		names = max(names, m.cells.StringWidth(m.cut(m.column(t.Status).Name, 16)))
	}
	if width < 40 {
		names = 0 // the title matters more
	}
	for i := s.first; i < min(s.first+height-2, len(s.found)); i++ {
		t, mark, title, muted := s.found[i], "  ", m.style.plain, m.style.muted
		if i == s.at {
			mark, title, muted = "› ", m.style.selected, m.style.selected
		}
		room := max(0, width-names-2)
		line := title.Render(m.line(room, span{mark + t.Id + strings.Repeat(" ", ids-m.cells.StringWidth(t.Id)+2) + t.Title, m.style.plain}))
		if names > 0 {
			line += muted.Render(m.line(width-room, span{"  " + m.cut(m.column(t.Status).Name, names), m.style.plain}))
		}
		lines = append(lines, line)
	}
	for len(lines) < height { // so that it stays in place while typing
		lines = append(lines, "")
	}
	return lines, cursor
}
