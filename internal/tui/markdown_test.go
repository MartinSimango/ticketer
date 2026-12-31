//go:build unit

package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func rendered(source string, width int) string {
	m := &model{style: newStyles(onDark)}
	return strings.Join(m.markdownLines(source, width), "\n")
}

func TestMarkdown(t *testing.T) {
	for name, tc := range map[string][2]string{
		"heading":        {"# One\ntext\n\n### Two #", "One\ntext\n\nTwo"},
		"emphasis":       {"a **b** *c* _d_ ~~e~~ **f *g***", "a b c d ~~e~~ f g"},
		"not emphasis":   {"snake_case 2 * 3 * 4", "snake_case 2 * 3 * 4"},
		"code":           {"do `make **test**`", "do `make **test**`"},
		"code block":     {"```go\nif x {\n\treturn\n}\n```", "│ if x {\n│     return\n│ }"},
		"indented code":  {"a\n\n    b  c", "a\n\n│ b  c"},
		"bullets":        {"- a\n* b\n+ c", "• a\n• b\n• c"},
		"nested":         {"- a\n  - b\n    more\n- c", "• a\n  • b\n    more\n• c"},
		"numbers":        {"3. a\n4. b\n\n1) c", "3. a\n4. b\n\n1) c"},
		"tasks":          {"- [ ] a\n- [x] **b**\n- c", "☐ a\n☑ b\n• c"},
		"loose list":     {"- a\n\n- b\n\n  c", "• a\n\n• b\n\n  c"},
		"quote":          {"> a\n> b\n>\n> - c", "│ a\n│ b\n│ \n│ • c"},
		"rule":           {"a\n\n---\n\nb", "a\n\n────────────────────\n\nb"},
		"link":           {"[a](b.md) <http://x.y>", "a (b.md) http://x.y"},
		"image":          {"![a](b.png)", "Image: a (b.png)"},
		"line breaks":    {"a\nb  \nc\\\nd", "a\nb\nc\nd"},
		"empty lines":    {"a\n\n\n\nb\n\n", "a\n\nb"},
		"escapes":        {`\*a\* &lt;b&gt; &#65;`, "*a* <b> A"},
		"html":           {"<div>\n a <b>\n</div>\n\nput <id> in <!-- x -->", "<div>\n a <b>\n</div>\n\nput <id> in <!-- x\n-->"},
		"not a link":     {"[WEB-1]: done\n\n[WEB-2]", "[WEB-1]: done\n\n[WEB-2]"},
		"table":          {"| a | b |\n|---|---|\n| 1 | 2 |", "| a | b |\n|---|---|\n| 1 | 2 |"},
		"long line":      {"- one two three four five six", "• one two three four\n  five six"},
		"long word":      {"a " + strings.Repeat("x", 25), "a\n" + strings.Repeat("x", 20) + "\nxxxxx"},
		"wide":           {"漢字漢字漢字漢字漢字漢字", "漢字漢字漢字漢字漢字\n漢字"},
		"across styles":  {"aaaa **bbbb**cccc `dddd` eeee", "aaaa bbbbcccc `dddd`\neeee"},
		"nothing":        {" \n", ""},
		"unclosed marks": {"**a `b [c](", "**a `b [c]("},
	} {
		assert.Equal(t, tc[1], ansi.Strip(rendered(tc[0], 20)), name)
	}
	assert.Contains(t, rendered("a **b** *c* ~~d~~", 20), "\x1b[1mb\x1b[m \x1b[3mc\x1b[m \x1b[9m~")
}

// Entities could smuggle in what the text itself may not have.
func TestMarkdown_Hostile(t *testing.T) {
	out := ansi.Strip(rendered("a&#27;[2J&#x202e;b&#7; `c&#27;` [d](e&#27;)\n\n\x1b[2J```\n\x1b[2J&#27;\n```", 60))
	assert.NotRegexp(t, "[\x00-\x09\x0b-\x1f\x7f\u0080-\u009f\u202a-\u202e]", out)
	assert.Contains(t, out, "a[2Jb")
}

// awkward has what can be made very deep, or take a parser long.
var awkward = map[string]string{
	"quotes": ">", "lists": "- ", "brackets": "[", "stars": "*a **b ", "ticks": "`a``b", "links": "[a](", "html": "<a ", "entities": "&#x41;",
	"nested list": "- a\n  ", "underscores": "_a__", "images": "![", "words": "word ", "wide": "漢`👩🏽‍💻` ",
}

func TestMarkdown_AwkwardText(t *testing.T) {
	for name, part := range awkward {
		for _, width := range []int{1, 14, 96} {
			for _, l := range strings.Split(rendered(strings.Repeat(part, 4000/len(part)), width), "\n") {
				if w := ansi.WcWidth.StringWidth(l); w > width {
					t.Errorf("%s: %d cells instead of %d: %q", name, w, width, l)
				}
			}
		}
	}
	// Longer text shows as it is.
	assert.Contains(t, rendered(strings.Repeat("**a** ", maxMarkdown/5), 60), "**a** **a**")
}

func TestDetails_DrawsTheDescriptionOnce(t *testing.T) {
	u := board(t)
	text := "## Goal\n\n- [x] " + strings.Repeat("word ", 400)
	u.edit("WEB-001", text)
	u.press("r", "enter")
	u.sees(" Goal", " ☑ word word")
	first := &u.m.drawn.lines[0]
	u.press("j", "pgdown", "k")
	u.ticket("todo", "Other")
	u.send(changed{"WEB"})
	assert.Same(t, first, &u.m.drawn.lines[0])

	u.edit("WEB-001", "## Changed")
	u.send(changed{"WEB"})
	u.press("g")
	u.sees(" Changed")
	u.press("e")
	u.press("tab")
	u.sees("## Changed") // the form has the text itself
}

func (u *ui) edit(id, description string) {
	u.t.Helper()
	_, err := u.c.UpdateTicket(u.t.Context(), id, api.TicketUpdate{Description: &description})
	assert.NoError(u.t, err)
}

func BenchmarkMarkdown(b *testing.B) {
	source := strings.Repeat("## Goal\n\nMake **it** work with `code` and [a link](docs/x.md), as *asked*.\n\n- [x] first thing that is long enough to need more than a line at this width, or so\n- [ ] second\n\n", 80)
	b.SetBytes(int64(len(source)))
	for b.Loop() {
		rendered(source, 84)
	}
}

// The worst there is for each, at the size where it stops being drawn.
func BenchmarkMarkdown_Awkward(b *testing.B) {
	for name, part := range awkward {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				rendered(strings.Repeat(part, maxMarkdown/len(part)), 96)
			}
		})
	}
}
