// Package safetext makes text from tickets safe to show in a terminal. Agents
// and scripts write it too, and escape sequences could hide or fake output.
package safetext

import (
	"fmt"
	"strings"
	"unicode"
)

// Line returns s without what could mislead, on one line.
func Line(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, Text(s))
}

// Text is Line for text of several lines.
func Text(s string) string {
	return strings.Map(func(r rune) rune {
		if misleading(r) {
			return -1
		}
		return r
	}, s)
}

// JSON makes JSON safe to print, without changing what it means.
func JSON(s string) string {
	var b strings.Builder
	for _, r := range s {
		if misleading(r) {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// misleading reports whether r controls the terminal, or the order or lines of
// text, instead of showing something. Newlines and tabs are fine.
func misleading(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\t' ||
		unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
}
