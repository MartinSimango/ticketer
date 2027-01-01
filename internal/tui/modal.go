package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	maxModal = 100 // cells; longer lines are hard to read
	// In a smaller terminal than this, what would be a modal fills the screen.
	minModalWidth, minModalHeight = 50, 14
)

// modal reports whether something is open that belongs over the board.
func (m *model) modal() bool {
	return m.form != nil || m.screen == detailsScreen || m.screen == searchScreen
}

// framed reports whether that has a frame, with the board around it.
func (m *model) framed() bool {
	return m.modal() && m.width >= minModalWidth && m.height >= minModalHeight
}

// room is the space for what is open: in the frame, or on the whole screen.
func (m *model) room() (width, height int) {
	if !m.framed() {
		return m.width, m.bodyHeight()
	}
	most := m.height - 2 // the header and one line of the footer
	return min(m.width*7/8, maxModal) - 2, min(most-most/10, m.bodyHeight()) - 2
}

// modalTop is the line of the body where a frame of this height starts. A
// message in the footer, or a new line in the form, only moves it if there is
// no space left below.
func (m *model) modalTop(height int) int {
	middle := height
	if m.form != nil {
		middle = min(height, int(m.form.count)+minDescription+2)
	}
	return max(0, min((m.height-2-middle)/2, m.bodyHeight()-height))
}

// modalTitle says what is open, and how much of it isn't on the screen.
func (m *model) modalTitle() (title, more string) {
	_, height := m.room()
	first, n := m.scroll, 0
	switch {
	case m.form != nil:
		title = "New ticket in " + m.form.project
		if m.form.base != nil {
			title = "Edit " + m.form.base.Id
		}
		return title, ""
	case m.screen == searchScreen:
		return "Search " + m.project.Key, m.search.count()
	default:
		title, n = m.details.ticket.Id, len(m.pageLines())
	}
	if first > 0 {
		more = fmt.Sprintf("↑%d ", first)
	}
	if below := n - first - height; below > 0 {
		more += fmt.Sprintf("↓%d", below)
	}
	return title, strings.TrimSpace(more)
}

// modalLines draws what is open, over the board if there is space for both,
// and says where the cursor is.
func (m *model) modalLines() ([]string, *tea.Cursor) {
	var lines []string
	var cursor *tea.Cursor
	width, height := m.room()
	switch {
	case m.form != nil:
		lines, cursor = m.formLines(width, height)
	case m.screen == searchScreen:
		lines, cursor = m.searchLines(width, height)
	default:
		lines = m.pageLines()[m.scroll:]
	}
	lines = lines[:min(len(lines), height)]
	x, y := 0, 1 // the header
	if m.framed() {
		title, more := m.modalTitle()
		box := m.frame(title, more, lines, width)
		under := m.boardLines(m.bodyHeight())
		left, top := (m.width-width-2)/2, m.modalTop(len(box))
		lines = m.over(under, box, left, top, width+2)
		x, y = left+1, y+top+1
	}
	if cursor != nil {
		cursor.X += x
		cursor.Y += y
	}
	return lines, cursor
}

// frame puts a border around lines, whose styles and text are ready.
func (m *model) frame(title, more string, lines []string, width int) []string {
	border := m.style.accent
	title = " " + m.cut(title, width-3) + " "
	box := []string{m.line(width+2, span{"╭─", border}, span{title, m.style.title},
		span{strings.Repeat("─", max(0, width-1-m.cells.StringWidth(title))), border}, span{"╮", border})}
	for _, l := range lines {
		pad := strings.Repeat(" ", max(0, width-m.cells.StringWidth(l)))
		box = append(box, border.Render("│")+l+pad+border.Render("│"))
	}
	if more != "" {
		more = " " + more + " "
	}
	return append(box, m.line(width+2, span{"╰", border},
		span{strings.Repeat("─", max(0, width-m.cells.StringWidth(more))), border}, span{more, m.style.muted}, span{"╯", border}))
}

// over puts box over the board, which turns grey: keys don't go there now.
func (m *model) over(under, box []string, left, top, width int) []string {
	for len(under) < m.bodyHeight() {
		under = append(under, "")
	}
	for y, l := range under {
		l = ansi.Strip(l)
		if y < top || y >= top+len(box) {
			under[y] = m.style.muted.Render(m.slice(l, 0, m.width))
			continue
		}
		under[y] = m.style.muted.Render(m.slice(l, 0, left)) + box[y-top] + m.style.muted.Render(m.slice(l, left+width, m.width))
	}
	return under
}

// slice is the text between two cells of a line, with spaces for what isn't
// there and for half a wide character. ansi.Cut can't be used: it is wrong for
// ansi.WcWidth.
func (m *model) slice(text string, from, to int) string {
	var b strings.Builder
	at, done := 0, from
	for text != "" && at < to {
		cluster, width := ansi.FirstGraphemeCluster(text, m.cells)
		text = text[len(cluster):]
		if at >= from && at+width <= to {
			b.WriteString(strings.Repeat(" ", at-done) + cluster)
			done = at + width
		}
		at += width
	}
	return b.String() + strings.Repeat(" ", max(0, to-done))
}
