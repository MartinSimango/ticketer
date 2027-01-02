package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

const (
	minColumn  = 18 // the width below which fewer columns are shown
	cardHeight = 2
)

var typeGlyphs = map[api.TicketType]string{api.Story: "◆", api.Task: "☑", api.Bug: "✸", api.Epic: "⬢"}

// cursor is a place in the board or the backlog. It belongs to a ticket and
// follows it. When the ticket goes away it stays where it was.
type cursor struct {
	column, ticket string
	col, row       int
	first          int            // first column on the screen
	top            map[string]int // first ticket on the screen, by column
}

func (m *model) cursor() *cursor {
	if m.backlog {
		return &m.cursors[1]
	}
	return &m.cursors[0]
}

// shown returns the columns of the board, or of the backlog.
func (m *model) shown() []api.Column {
	return slices.DeleteFunc(slices.Clone(m.columns), func(c api.Column) bool { return c.OnBoard == m.backlog })
}

// selected returns the ticket that keys act on.
func (m *model) selected() (api.Ticket, bool) {
	if m.screen == detailsScreen {
		return m.details.ticket, !m.details.gone
	}
	c := m.cursor()
	cards := m.cards[c.column]
	if c.ticket == "" || c.row >= len(cards) {
		return api.Ticket{}, false
	}
	return cards[c.row], true
}

// follow puts the cursor on a ticket, on the board or in the backlog.
func (m *model) follow(t api.Ticket) {
	m.backlog = !m.column(t.Status).OnBoard
	m.cursor().ticket = t.Id
}

// settle makes the cursor and the scrolling fit after any change.
func (m *model) settle() {
	if m.tooSmall() {
		return // nothing shows, and keys do nothing
	}
	m.settleBoard()
	if m.form != nil {
		m.layoutForm()
	}
	if m.search != nil {
		m.settleSearch()
	}
	switch m.screen {
	case detailsScreen, helpScreen:
		_, height := m.room()
		m.scroll = max(0, min(m.scroll, len(m.pageLines())-height))
	case projectsScreen:
		m.picked = max(0, min(m.picked, len(m.projects)-1))
	}
}

func (m *model) settleBoard() {
	c, columns := m.cursor(), m.shown()
	if len(columns) == 0 {
		c.column, c.ticket = "", ""
		return
	}
	if slug, row := m.find(c.ticket); row >= 0 && columnIndex(columns, slug) >= 0 {
		c.column, c.row = slug, row
	}
	if i := columnIndex(columns, c.column); i >= 0 {
		c.col = i
	}
	c.col = min(c.col, len(columns)-1)
	c.column = columns[c.col].Slug
	cards := m.cards[c.column]
	c.row = max(0, min(c.row, len(cards)-1))
	c.ticket = ""
	if len(cards) > 0 {
		c.ticket = cards[c.row].Id
	}

	fits := m.columnsThatFit(len(columns))
	c.first = scrollTo(c.first, c.col, fits, len(columns))
	if c.top == nil {
		c.top = map[string]int{}
	}
	for _, column := range columns {
		n, row := len(m.cards[column.Slug]), c.top[column.Slug]
		if column.Slug == c.column {
			row = c.row
		}
		c.top[column.Slug] = scrollTo(c.top[column.Slug], row, m.cardsThatFit(), n)
	}
}

// scrollTo returns the first of n things to show, so that at is on the screen
// and no space is wasted. It changes first as little as possible.
func scrollTo(first, at, fits, n int) int {
	first = max(min(first, at), at-fits+1)
	return max(0, min(first, n-fits))
}

func (m *model) columnsThatFit(n int) int { return max(1, min(m.width/minColumn, n)) }
func (m *model) cardsThatFit() int        { return max(1, (m.bodyHeight()-2)/cardHeight) }

// boardKey handles a key on the board or in the backlog.
func (m *model) boardKey(k string) tea.Cmd {
	c := m.cursor()
	switch k {
	case "left", "h":
		m.goTo(c.col-1, c.row)
	case "right", "l":
		m.goTo(c.col+1, c.row)
	case "up", "k":
		m.goTo(c.col, c.row-1)
	case "down", "j":
		m.goTo(c.col, c.row+1)
	case "pgup":
		m.goTo(c.col, c.row-m.cardsThatFit())
	case "pgdown":
		m.goTo(c.col, c.row+m.cardsThatFit())
	case "home", "g":
		m.goTo(c.col, 0)
	case "end", "G":
		m.goTo(c.col, len(m.cards[c.column])-1)
	case "b":
		m.backlog = !m.backlog && len(m.columns) > 0
	case "enter", "v", "space":
		if t, ok := m.selected(); ok {
			m.openDetails(t)
		}
	case "/":
		return m.openSearch()
	case "p":
		m.screen = projectsScreen
		m.picked = slices.IndexFunc(m.projects, func(p api.Project) bool { return p.Key == m.project.Key })
	case "?":
		m.screen, m.scroll = helpScreen, 0
	case "r":
		m.say("Refreshing…")
		m.loading = true
		return m.reload()
	case "n":
		if len(m.columns) == 0 {
			m.fail("There is no project to put a ticket in")
			return nil
		}
		return m.newTicket()
	case "q":
		return m.quit()
	default:
		return m.ticketKey(k)
	}
	return nil
}

// goTo moves the cursor to a column and a row, or as near as there is one.
func (m *model) goTo(col, row int) {
	columns, c := m.shown(), m.cursor()
	if len(columns) == 0 {
		return
	}
	c.col = max(0, min(col, len(columns)-1))
	c.column, c.row, c.ticket = columns[c.col].Slug, row, ""
}

// ticketKey handles the keys that act on the selected ticket.
func (m *model) ticketKey(k string) tea.Cmd {
	t, ok := m.selected()
	if !ok {
		return nil
	}
	switch k {
	case "<", "[":
		return m.moveBy(t, -1)
	case ">", "]":
		return m.moveBy(t, 1)
	case "enter", "e":
		return m.editTicket(t)
	case "s":
		return m.stopAgent(t)
	case "d":
		ctx, c := m.ctx, m.api
		m.ask = &question{
			text: fmt.Sprintf("Delete %s? (y/n) %s", t.Id, t.Title),
			yes: func() tea.Cmd {
				m.say("Deleting " + t.Id + "…")
				return m.write(func() tea.Msg { return deleted{t.Id, c.DeleteTicket(ctx, t.Id)} })
			},
		}
	}
	return nil
}

// moveBy moves a ticket to the end of the next column or the one before. The
// columns off the board count too, and the cursor goes with it.
func (m *model) moveBy(t api.Ticket, by int) tea.Cmd {
	slug, _ := m.find(t.Id) // t can be from before the last move
	i := columnIndex(m.columns, slug)
	if i < 0 || i+by < 0 || i+by >= len(m.columns) {
		return nil
	}
	to := m.columns[i+by]
	m.moves = append(m.moves, move{t.Id, to.Slug})
	m.arrange()
	t.Status = to.Slug
	m.follow(t)
	m.say(t.Id + " → " + to.Name)
	ctx, c := m.ctx, m.api
	return m.write(func() tea.Msg {
		moving, err := c.MoveTicket(ctx, t.Id, api.TicketMove{Status: to.Slug})
		return moved{moving, err}
	})
}

// boardLines draws the board or the backlog.
func (m *model) boardLines(height int) []string {
	columns := m.shown()
	switch {
	case !m.loaded && m.failed:
		return []string{"", " Press r to try again."}
	case !m.loaded:
		return []string{"", " Loading…"}
	case len(m.projects) == 0:
		return append([]string{""}, m.wrap(` No projects yet. This creates one: ticketer project create WEB "Web App"`, m.width)...)
	case len(columns) == 0 && m.backlog:
		return []string{"", m.cut(" Every column is on the board. Press b to go back.", m.width)}
	case len(columns) == 0:
		return []string{"", m.cut(" No column is on the board. Press b to see the others.", m.width)}
	}

	c := m.cursor()
	fits := m.columnsThatFit(len(columns))
	boxes := make([][]string, fits)
	for i := range fits {
		// The columns share the width, and the first ones what is left over.
		width := m.width / fits
		if i < m.width%fits {
			width++
		}
		boxes[i] = m.columnBox(columns[c.first+i], c.first+i == c.col, width, height)
	}
	lines := make([]string, height)
	for y := range lines {
		for _, box := range boxes {
			lines[y] += box[y]
		}
	}
	return lines
}

// columnBox draws a column with its border, which holds the name, the number
// of tickets and how many of them are above and below.
func (m *model) columnBox(column api.Column, active bool, width, height int) []string {
	border, style, name := [6]string{"╭", "─", "╮", "│", "╰", "╯"}, m.style.muted, m.style.bold
	if active {
		border, style, name = [6]string{"┏", "━", "┓", "┃", "┗", "┛"}, m.style.accent, m.style.title
	}
	c, cards := m.cursor(), m.cards[column.Slug]
	inner, rows := width-2, height-2
	first := c.top[column.Slug]
	last := min(first+m.cardsThatFit(), len(cards))

	edge := func(left, right, label, more string) string {
		if more != "" {
			more = " " + more + " "
		}
		label = m.cut(label, inner-1-m.cells.StringWidth(more))
		fill := inner - m.cells.StringWidth(label) - m.cells.StringWidth(more)
		return m.line(width, span{left, style}, span{label, name},
			span{strings.Repeat(border[1], max(0, fill)), style}, span{more, m.style.muted}, span{right, style})
	}
	more := func(arrow string, n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprint(arrow, n)
	}

	// The count stays whole when the name is cut.
	count := fmt.Sprintf(" %d ", len(cards))
	above := more("↑", first)
	room := inner - 2 - m.cells.StringWidth(count) - m.cells.StringWidth(above)
	lines := []string{edge(border[0], border[2], " "+m.cut(column.Name, room)+count, above)}
	var content []string
	if len(cards) == 0 {
		content = []string{m.line(inner, span{" —", m.style.muted})}
	}
	for i := first; i < last; i++ {
		content = append(content, m.card(cards[i], active && i == c.row, inner)...)
	}
	for y := range rows {
		text := strings.Repeat(" ", inner)
		if y < len(content) {
			text = content[y]
		}
		lines = append(lines, style.Render(border[3])+text+style.Render(border[3]))
	}
	return append(lines, edge(border[4], border[5], "", more("↓", len(cards)-last)))
}

func (m *model) card(t api.Ticket, selected bool, width int) []string {
	glyph, ok := typeGlyphs[t.Type]
	if !ok {
		glyph = "•"
	}
	title, id := m.style.plain, m.style.muted
	mark := " "
	if selected {
		title, id, mark = m.style.selected, m.style.accent, "›"
	}
	agent := m.agentMark(t.Id)
	if agent != "" {
		agent += " · "
	}
	rest, effort := "", ""
	if t.Effort != "" && t.Effort != api.EffortNone {
		effort = "effort " + string(t.Effort)
	}
	for _, text := range append([]string{t.Assignee, effort}, t.Labels...) {
		if text != "" {
			rest += " · " + text
		}
	}
	return []string{
		title.Render(m.line(width, span{mark + glyph + " " + t.Title, m.style.plain})),
		m.line(width, span{"   " + t.Id + " ", id}, span{agent, m.style.accent}, span{string(t.Priority), m.style.priority[t.Priority]}, span{rest, m.style.muted}),
	}
}
