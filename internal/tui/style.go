package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MartinSimango/ticketer/internal/safetext"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// hue is a colour in three shades: for light backgrounds, for dark ones, and
// for when the terminal doesn't say which it has. Colours only repeat what
// text, borders or reversed cells show too, so nothing is lost without them.
type hue struct{ light, dark, either string }

var (
	cyan   = hue{"#0b6e85", "#5fd7ff", "#0a7f99"}
	grey   = hue{"#5a6069", "#a8b0ba", "#767676"}
	blue   = hue{"#1d4ed8", "#8ab4ff", "#3274d1"}
	yellow = hue{"#7d5200", "#e6b84a", "#977000"}
	red    = hue{"#b3261e", "#ff8a80", "#d63b2f"}
)

type styles struct {
	plain, bold, selected     lipgloss.Style
	accent, title, muted, bad lipgloss.Style
	priority                  map[api.TicketPriority]lipgloss.Style
}

func newStyles(shade func(hue) string) styles {
	color := func(h hue) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(shade(h))) }
	return styles{
		bold:     lipgloss.NewStyle().Bold(true),
		selected: lipgloss.NewStyle().Reverse(true),
		accent:   color(cyan),
		title:    color(cyan).Bold(true),
		muted:    color(grey),
		bad:      color(red).Bold(true),
		priority: map[api.TicketPriority]lipgloss.Style{
			api.Low: color(grey), api.Medium: color(blue), api.High: color(yellow), api.Urgent: color(red),
		},
	}
}

func onEither(h hue) string { return h.either }
func onLight(h hue) string  { return h.light }
func onDark(h hue) string   { return h.dark }

// span is a piece of a line in one style.
type span struct {
	text  string
	style lipgloss.Style
}

// line puts spans next to each other in exactly width cells. All text from
// outside goes on the screen through line, cut, wrap or wrapSpans, which leave out what
// could mislead.
func (m *model) line(width int, spans ...span) string {
	var b strings.Builder
	for _, s := range spans {
		text := m.cut(s.text, width)
		width -= m.cells.StringWidth(text)
		if text != "" {
			b.WriteString(s.style.Render(text))
		}
	}
	return b.String() + strings.Repeat(" ", max(0, width))
}

// cut makes text at most width cells wide.
func (m *model) cut(text string, width int) string {
	text = safetext.Line(text)
	if m.cells.StringWidth(text) <= width {
		return text
	}
	// Truncate decides by the width of graphemes whether to do anything, also
	// when it then measures in another way. The spaces make it always do it.
	return m.cells.Truncate(text+strings.Repeat(" ", max(0, width)+1), max(0, width), "…")
}

// wrap splits text into lines of at most width cells.
func (m *model) wrap(text string, width int) []string {
	text = strings.ReplaceAll(safetext.Text(text), "\t", "    ")
	return strings.Split(m.cells.Wrap(strings.TrimRight(text, "\n"), max(1, width), ""), "\n")
}

// wrapSpans is wrap for text in several styles. Entities in Markdown can hold
// anything, so it cleans the text once more before it measures it.
func (m *model) wrapSpans(spans []span, width int) (lines [][]span) {
	width = max(1, width)
	type piece struct{ span, from, to int } // of the text of a span
	clean := make([]string, len(spans))
	var line, word, space []piece
	var lineWidth, wordWidth, spaceWidth int

	push := func(to *[]piece, p piece) {
		if n := len(*to); n > 0 && (*to)[n-1].span == p.span && (*to)[n-1].to == p.from {
			(*to)[n-1].to = p.to
			return
		}
		*to = append(*to, p)
	}
	end := func() {
		out := make([]span, 0, len(line))
		for _, p := range line {
			out = append(out, span{clean[p.span][p.from:p.to], spans[p.span].style})
		}
		lines = append(lines, out)
		line, lineWidth, space, spaceWidth = line[:0], 0, space[:0], 0
	}
	place := func() { // puts the word on this line or the next
		if wordWidth == 0 {
			return
		}
		if lineWidth > 0 && lineWidth+spaceWidth+wordWidth > width {
			end()
		}
		if spaceWidth+wordWidth <= width {
			for _, p := range space {
				push(&line, p)
			}
			lineWidth += spaceWidth
		}
		for _, p := range word {
			push(&line, p)
		}
		lineWidth += wordWidth
		word, wordWidth, space, spaceWidth = word[:0], 0, space[:0], 0
	}
	for i, s := range spans {
		text := strings.ReplaceAll(safetext.Text(s.text), "\t", "    ")
		clean[i] = text
		for at := 0; at < len(text); {
			cluster, w := ansi.FirstGraphemeCluster(text[at:], m.cells)
			p := piece{i, at, at + len(cluster)}
			at = p.to
			switch {
			case cluster == "\n":
				place()
				end()
			case cluster == " ":
				place()
				push(&space, p)
				spaceWidth++
			default:
				if wordWidth > 0 && wordWidth+w > width {
					place()
					end()
				}
				push(&word, p)
				wordWidth += w
			}
		}
	}
	place()
	if len(line) > 0 || len(lines) == 0 {
		end()
	}
	return lines
}
