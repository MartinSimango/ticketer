package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

const (
	minWidth, minHeight = 16, 6
	maxFooter           = 3 // lines of a long message
)

func (m *model) tooSmall() bool { return m.width < minWidth || m.height < minHeight }

// View draws the whole screen: a header, a body and a footer.
func (m *model) View() tea.View {
	v := tea.View{AltScreen: true}
	if m.width == 0 {
		return v // the size isn't known yet
	}
	if m.tooSmall() {
		v.SetContent(m.cut("Terminal too small", m.width))
		return v
	}
	var body []string
	height := m.bodyHeight()
	switch {
	case m.modal():
		body, v.Cursor = m.modalLines()
	case m.screen == boardScreen:
		body = m.boardLines(height)
	case m.screen == projectsScreen:
		body = m.projectLines(height)
	default:
		body = m.pageLines()[m.scroll:]
	}
	if m.ask != nil {
		v.Cursor = nil
	}
	lines := append([]string{m.header()}, body...)
	for len(lines) < height+1 {
		lines = append(lines, "")
	}
	v.SetContent(strings.Join(append(lines[:height+1], m.footer()...), "\n"))
	return v
}

func (m *model) bodyHeight() int { return m.height - 1 - len(m.footer()) }

// header says what is shown on the left, and how much of it on the right.
func (m *model) header() string {
	left := span{" Ticketer", m.style.title}
	right := span{style: m.style.muted}
	switch {
	case m.modal() && !m.framed():
		title, more := m.modalTitle()
		left.text, right.text = " "+title, more+" "
	case m.screen == projectsScreen:
		left.text = " Projects"
	case m.screen == helpScreen:
		left.text = " Ticketer keys"
	case m.loaded && len(m.projects) > 0:
		view := " · Board"
		if m.backlog {
			view = " · Backlog"
		}
		left.text = " " + m.project.Name + view
		right.text = m.counts()
	}
	if m.offline != "" {
		right = span{"not connected ", m.style.bad}
	}
	room := m.width - m.cells.StringWidth(right.text)
	if m.offline == "" && m.cells.StringWidth(left.text) >= room {
		return m.line(m.width, left)
	}
	return m.line(room, left) + m.line(m.width-room, right)
}

// counts says how many columns and tickets there are, and how many are hidden.
func (m *model) counts() string {
	columns, shown, hidden := m.shown(), 0, 0
	for _, c := range m.columns {
		if c.OnBoard != m.backlog {
			shown += len(m.cards[c.Slug])
		} else {
			hidden += len(m.cards[c.Slug])
		}
	}
	text := fmt.Sprintf("%d tickets", shown)
	if shown == 1 {
		text = "1 ticket"
	}
	if hidden > 0 && !m.backlog {
		text += fmt.Sprintf(", %d in backlog", hidden)
	}
	if fits := m.columnsThatFit(len(columns)); fits < len(columns) {
		first := m.cursor().first
		text = fmt.Sprintf("columns %d-%d of %d · %s", first+1, first+fits, len(columns), text)
	}
	return text + " "
}

// footer has what needs attention, or else the most useful keys.
func (m *model) footer() []string {
	var lines []string
	add := func(style func(...string) string, text string, most int) {
		wrapped := m.wrap(text, m.width-2)
		if len(wrapped) > most {
			wrapped = append(wrapped[:most-1], m.cut(strings.Join(wrapped[most-1:], " "), m.width-2))
		}
		for _, l := range wrapped {
			lines = append(lines, " "+style(l))
		}
	}
	most := min(maxFooter, m.height-minHeight+1)
	if m.offline != "" {
		add(m.style.bad.Render, m.offline+". Trying again…", 1)
	}
	switch {
	case m.ask != nil:
		add(m.style.bad.Render, m.ask.text, most)
	case m.form != nil:
		if m.form.err != "" {
			add(m.style.bad.Render, m.form.err, most)
		} else if m.form.note != "" {
			add(m.style.bold.Render, m.form.note, most)
		}
		if m.form.saving {
			add(m.style.plain.Render, "Saving…", 1)
		} else {
			lines = append(lines, m.hints("Ctrl+S save", "Esc cancel", "Tab ↑↓ field", "←→ option"))
		}
	case m.failed && m.notice != "":
		add(m.style.bad.Render, m.notice, most)
	case m.notice != "":
		add(m.style.plain.Render, m.notice, most)
	case m.screen == detailsScreen:
		lines = append(lines, m.hints("Esc back", "↑↓ scroll", "Enter edit", "<> move", "d delete"))
	case m.screen == searchScreen:
		lines = append(lines, m.hints("Esc back", "Enter open", "↑↓ choose"))
	case m.screen == projectsScreen:
		lines = append(lines, m.hints("Esc back", "Enter select", "↑↓ choose"))
	case m.screen == helpScreen:
		lines = append(lines, m.hints("Esc back", "↑↓ scroll"))
	default:
		other := "b backlog"
		if m.backlog {
			other = "b board"
		}
		lines = append(lines, m.hints("? help", "q quit", "/ search", "Enter open", "n new", "<> move", other, "d delete", "e edit", "p projects"))
	}
	return lines
}

// hints is as many of the keys as fit, the most useful first.
func (m *model) hints(keys ...string) string {
	text := ""
	for i, k := range keys {
		if i > 0 {
			k = " · " + k
		}
		if m.cells.StringWidth(text+k) > m.width-2 {
			break
		}
		text += k
	}
	return " " + m.style.muted.Render(text)
}

// details is the ticket on the details screen.
type details struct {
	ticket api.Ticket
	gone   bool   // it was deleted, but it stays on the screen
	from   screen // where it was opened, which closing it goes back to
}

func (m *model) openDetails(t api.Ticket) {
	m.details = details{ticket: t, from: m.screen}
	m.screen, m.scroll = detailsScreen, 0
}

func (d *details) refresh(tickets []api.Ticket) {
	i := slices.IndexFunc(tickets, func(t api.Ticket) bool { return t.Id == d.ticket.Id })
	d.gone = i < 0
	if i >= 0 {
		d.ticket = tickets[i]
	}
}

func (m *model) detailsKey(k string) tea.Cmd {
	switch k {
	case "esc", "q", "v", "space":
		m.screen = m.details.from
		return nil
	case "?":
		m.screen, m.scroll, m.search = helpScreen, 0, nil
		return nil
	}
	if m.scrollKey(k) {
		return nil
	}
	if m.details.gone {
		m.fail(m.details.ticket.Id + " was deleted")
		return nil
	}
	return m.ticketKey(k)
}

func (m *model) helpKey(k string) tea.Cmd {
	switch k {
	case "esc", "enter", "q", "?":
		m.screen = boardScreen
	default:
		m.scrollKey(k)
	}
	return nil
}

// scrollKey scrolls the page, and reports whether the key was for that.
func (m *model) scrollKey(k string) bool {
	_, height := m.room()
	switch k {
	case "up", "k":
		m.scroll--
	case "down", "j":
		m.scroll++
	case "pgup":
		m.scroll -= height
	case "pgdown":
		m.scroll += height
	case "home", "g":
		m.scroll = 0
	case "end", "G":
		m.scroll = len(m.pageLines())
	default:
		return false
	}
	return true
}

// pageLines is all of the details or the help, however long.
func (m *model) pageLines() []string {
	if m.screen == helpScreen {
		return m.helpLines()
	}
	t := m.details.ticket
	width, _ := m.room()
	width -= 2
	var lines []string
	add := func(style func(...string) string, text string) {
		for _, l := range m.wrap(text, width) {
			if l != "" {
				l = " " + style(l)
			}
			lines = append(lines, l)
		}
	}
	plain := m.style.plain.Render
	if m.details.gone {
		add(m.style.bad.Render, "This ticket was deleted.")
	}
	add(m.style.bold.Render, strings.Join(strings.Fields(t.Title), " "))
	lines = append(lines, "")
	slug, i := m.find(t.Id)
	if i < 0 {
		slug = t.Status
	}
	effort := string(t.Effort)
	if t.Effort == api.EffortNone {
		effort = ""
	}
	refined := ""
	if t.Refined {
		refined = "yes"
	}
	for _, f := range [][2]string{
		{"Status", m.column(slug).Name}, {"Type", string(t.Type)}, {"Priority", string(t.Priority)}, {"Effort", effort}, {"Source", m.source(t.Source)}, {"Assignee", t.Assignee},
		{"Labels", strings.Join(t.Labels, ", ")}, {"Refined", refined}, {"Agent", m.agentText(t.Id)}, {"Tokens", m.tokensText(t.Id)}, {"Created", localTime(t.CreatedAt)}, {"Updated", localTime(t.UpdatedAt)},
	} {
		if f[1] != "" {
			add(plain, fmt.Sprintf("%-9s %s", f[0], strings.Join(strings.Fields(f[1]), " ")))
		}
	}
	if strings.TrimSpace(t.Description) != "" {
		lines = append(lines, "")
		for _, l := range m.markdownLines(t.Description, width) {
			lines = append(lines, " "+l)
		}
	}
	return lines
}

func localTime(timestamp string) string {
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return timestamp
	}
	return t.Local().Format("2006-01-02 15:04")
}

var help = [][2]string{
	{"←→ h l", "Move between columns"},
	{"↑↓ j k", "Move between tickets"},
	{"PgUp PgDn", "Move by a screenful"},
	{"g G", "First and last ticket"},
	{"< > [ ]", "Move the ticket to the previous or next column"},
	{"Enter Space", "Open the ticket; Esc closes it, Enter edits it"},
	{"e", "Edit the ticket"},
	{"/", "Search the tickets, on the board and in the backlog"},
	{"n", "Create a ticket in this column"},
	{"s", "Stop the agent that is at work on the ticket; asks first"},
	{"d", "Delete the ticket; asks first"},
	{"b", "Switch between the board and the backlog"},
	{"p", "Switch project"},
	{"r", "Refresh"},
	{"q Ctrl+C", "Quit"},
	{"", ""},
	{"Editing", "Tab or ↑↓ moves between fields, ←→ changes an option"},
	{"", "Enter goes to the next field, and saves on the last one"},
	{"", "Ctrl+S saves, Esc cancels"},
}

func (m *model) helpLines() []string {
	const indent = 13
	lines := []string{""}
	for _, h := range help {
		for i, text := range m.wrap(h[1], max(1, m.width-indent-1)) {
			key := h[0]
			if i > 0 {
				key = ""
			}
			key += strings.Repeat(" ", max(0, indent-1-m.cells.StringWidth(key)))
			lines = append(lines, " "+m.style.accent.Render(key)+text)
		}
	}
	return lines
}

func (m *model) projectsKey(k string) tea.Cmd {
	switch k {
	case "esc", "q":
		m.screen = boardScreen
	case "up", "k":
		m.picked--
	case "down", "j":
		m.picked++
	case "pgup":
		m.picked -= m.bodyHeight()
	case "pgdown":
		m.picked += m.bodyHeight()
	case "home", "g":
		m.picked = 0
	case "end", "G":
		m.picked = len(m.projects) - 1
	case "enter":
		m.screen = boardScreen
		if m.picked < len(m.projects) && m.projects[m.picked].Key != m.wanted {
			p := m.projects[m.picked]
			m.wanted = p.Key
			m.say("Opening " + p.Name + "…")
			m.loading = true
			return m.reload()
		}
	}
	return nil
}

func (m *model) projectLines(height int) []string {
	if len(m.projects) == 0 {
		return []string{"", " No projects."}
	}
	keys := 0
	for _, p := range m.projects {
		keys = max(keys, len(p.Key))
	}
	var lines []string
	first := scrollTo(0, m.picked, height, len(m.projects))
	for i := first; i < min(first+height, len(m.projects)); i++ {
		p, mark, style := m.projects[i], "  ", m.style.plain
		if i == m.picked {
			mark, style = "› ", m.style.selected
		}
		lines = append(lines, style.Render(m.line(m.width, span{fmt.Sprintf("%s%-*s  %s", mark, keys, p.Key, p.Name), m.style.plain})))
	}
	return lines
}
