package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/MartinSimango/ticketer/internal/safetext"
)

const (
	maxMarkdown = 32 << 10 // bytes; longer text shows as it is, since some takes the parser quadratic time
	maxNesting  = 8        // deeper quotes and lists get no more indentation
)

// markdownParser leaves out link definitions. "[WEB-1]: done" looks like one,
// and would not show at all.
var markdownParser = goldmark.New(
	goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(parser.DefaultBlockParsers()...),
		parser.WithInlineParsers(parser.DefaultInlineParsers()...),
	)),
	goldmark.WithExtensions(extension.Strikethrough, extension.TaskList),
).Parser()

// markdown keeps the lines of the last text, so that scrolling and changes to
// other tickets don't parse it again.
type markdown struct {
	source string
	width  int
	lines  []string
}

// markdownLines draws Markdown in lines of width cells. What it doesn't know,
// such as tables and HTML, shows as it was written, and so do line breaks.
func (m *model) markdownLines(source string, width int) []string {
	if m.drawn.lines != nil && m.drawn.source == source && m.drawn.width == width {
		return m.drawn.lines
	}
	var lines []string
	clean := strings.TrimRight(safetext.Text(source), "\n")
	if len(clean) > maxMarkdown {
		for _, l := range m.wrap(clean, width) {
			lines = append(lines, m.style.plain.Render(l))
		}
	} else {
		r := renderer{m, []byte(clean)}
		for _, l := range r.blocks(markdownParser.Parse(text.NewReader(r.source)), width, 0) {
			lines = append(lines, strings.TrimRight(m.line(width, l...), " "))
		}
	}
	m.drawn = markdown{source, width, lines}
	return lines
}

type renderer struct {
	m      *model
	source []byte
}

// blocks draws what is in parent, with an empty line where the text has one.
func (r renderer) blocks(parent ast.Node, width, depth int) (lines [][]span) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		if n.PreviousSibling() != nil && n.HasBlankPreviousLines() {
			lines = append(lines, nil)
		}
		lines = append(lines, r.block(n, width, depth)...)
	}
	return lines
}

func (r renderer) block(n ast.Node, width, depth int) [][]span {
	style := &r.m.style
	switch n := n.(type) {
	case *ast.Heading:
		return r.m.wrapSpans(r.inline(n, style.title), width)
	case *ast.Paragraph, *ast.TextBlock:
		return r.m.wrapSpans(r.inline(n, style.plain), width)
	case *ast.ThematicBreak:
		return [][]span{{{strings.Repeat("─", width), style.muted}}}
	case *ast.Blockquote:
		bar := span{"│ ", style.muted}
		return r.indented(n, bar, bar, width, depth)
	case *ast.List:
		var lines [][]span
		number := n.Start
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			if item.PreviousSibling() != nil && item.HasBlankPreviousLines() {
				lines = append(lines, nil)
			}
			mark := "• "
			if n.IsOrdered() {
				mark = fmt.Sprintf("%d%c ", number, n.Marker)
				number++
			} else if box := checkbox(item); box != nil {
				mark = "☐ "
				if box.IsChecked {
					mark = "☑ "
				}
			}
			rest := strings.Repeat(" ", r.m.cells.StringWidth(mark))
			lines = append(lines, r.indented(item, span{mark, style.accent}, span{rest, style.plain}, width, depth)...)
		}
		return lines
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		var lines [][]span
		for _, l := range r.m.wrap(r.raw(n), max(1, width-2)) {
			lines = append(lines, []span{{"│ ", style.muted}, {l, style.plain}})
		}
		return lines
	default: // HTML
		return r.m.wrapSpans([]span{{strings.TrimRight(r.raw(n), "\n"), style.plain}}, width)
	}
}

// indented draws what is in n with first before its first line and rest before
// the others.
func (r renderer) indented(n ast.Node, first, rest span, width, depth int) [][]span {
	indent := r.m.cells.StringWidth(first.text)
	if depth >= maxNesting || width-indent < 8 {
		return r.blocks(n, width, depth+1)
	}
	lines := r.blocks(n, width-indent, depth+1)
	if len(lines) == 0 {
		lines = [][]span{nil}
	}
	for i, l := range lines {
		before := rest
		if i == 0 {
			before = first
		}
		lines[i] = append([]span{before}, l...)
	}
	return lines
}

// checkbox is the box at the start of a list item, or nil.
func checkbox(item ast.Node) *extast.TaskCheckBox {
	if first := item.FirstChild(); first != nil {
		box, _ := first.FirstChild().(*extast.TaskCheckBox)
		return box
	}
	return nil
}

// raw is the text of a block as it was written.
func (r renderer) raw(n ast.Node) string {
	var b strings.Builder
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		b.Write(line.Value(r.source))
	}
	if html, ok := n.(*ast.HTMLBlock); ok && html.HasClosure() {
		b.Write(html.ClosureLine.Value(r.source))
	}
	return b.String()
}

// inline is the text in n. Marks stay where the text could be misread without
// colours or attributes, as those around code.
func (r renderer) inline(parent ast.Node, style lipgloss.Style) (spans []span) {
	muted, accent := r.m.style.muted, r.m.style.accent
	add := func(text string, style lipgloss.Style) { spans = append(spans, span{text, style}) }
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Text:
			value := n.Segment.Value(r.source)
			if !n.IsRaw() {
				value = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(value)))
			}
			add(string(value), style)
			if n.SoftLineBreak() || n.HardLineBreak() {
				add("\n", style)
			}
		case *ast.String:
			add(string(n.Value), style)
		case *ast.CodeSpan:
			code := ""
			for _, s := range r.inline(n, style) {
				code += strings.ReplaceAll(s.text, "\n", " ")
			}
			add("`"+code+"`", accent)
		case *ast.Emphasis:
			if n.Level >= 2 {
				spans = append(spans, r.inline(n, style.Bold(true))...)
			} else {
				spans = append(spans, r.inline(n, style.Italic(true))...)
			}
		case *extast.Strikethrough: // not every terminal can, and it changes the meaning
			style := style.Strikethrough(true)
			add("~~", style)
			spans = append(spans, r.inline(n, style)...)
			add("~~", style)
		case *ast.Link:
			spans = append(spans, r.inline(n, accent)...)
			add(" ("+string(n.Destination)+")", muted)
		case *ast.Image:
			add("Image: ", muted)
			spans = append(spans, r.inline(n, accent)...)
			add(" ("+string(n.Destination)+")", muted)
		case *ast.AutoLink:
			add(string(n.Label(r.source)), accent)
		case *ast.RawHTML:
			for i := range n.Segments.Len() {
				segment := n.Segments.At(i)
				add(string(segment.Value(r.source)), style)
			}
		case *extast.TaskCheckBox: // the item has it
		default:
			spans = append(spans, r.inline(n, style)...)
		}
	}
	return spans
}
