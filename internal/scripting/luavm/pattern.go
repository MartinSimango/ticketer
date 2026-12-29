package luavm

import (
	"strings"

	lua "github.com/yuin/gopher-lua"
)

const (
	maxCaptures = 32
	// maxPatternDepth bounds the matcher's recursion, as in Lua 5.2 and later.
	maxPatternDepth = 200

	// Lengths of captures that have no length.
	captureOpen     = -1
	capturePosition = -2
)

// matcher matches Lua patterns. It follows lstrlib.c of Lua 5.1, but checks
// now and then whether the call must end: a pattern such as (.-)(.-)(.-)x can
// take longer than the universe has. The engine's own matcher can't be
// interrupted, and its recursion can use up the Go stack.
type matcher struct {
	s        *State
	l        *lua.LState
	src, pat string
	depth    int
	level    int // number of captures, finished or not
	captures [maxCaptures]struct{ start, len int }
}

func (m *matcher) fail(message string) { m.l.RaiseError("%s", message) }

// match matches the pattern from p on against the text from i on. It returns
// where the match ends, or -1.
func (m *matcher) match(i, p int) int {
	if m.depth++; m.depth > maxPatternDepth {
		m.fail("pattern too complex")
	}
	end := m.matchHere(i, p)
	m.depth--
	return end
}

func (m *matcher) matchHere(i, p int) int {
	for {
		m.s.step(m.l, 1)
		if p == len(m.pat) {
			return i
		}
		switch m.pat[p] {
		case '(':
			if p+1 < len(m.pat) && m.pat[p+1] == ')' {
				return m.startCapture(i, p+2, capturePosition)
			}
			return m.startCapture(i, p+1, captureOpen)
		case ')':
			return m.endCapture(i, p+1)
		case '$':
			if p+1 == len(m.pat) {
				if i == len(m.src) {
					return i
				}
				return -1
			}
		case '%':
			if p+1 == len(m.pat) {
				break // classEnd reports it
			}
			switch c := m.pat[p+1]; {
			case c == 'b':
				if i = m.matchBalance(i, p+2); i < 0 {
					return -1
				}
				p += 4
				continue
			case c == 'f':
				p += 2
				if p >= len(m.pat) || m.pat[p] != '[' {
					m.fail("missing '[' after '%f' in pattern")
				}
				end := m.classEnd(p)
				before, after := byte(0), byte(0)
				if i > 0 {
					before = m.src[i-1]
				}
				if i < len(m.src) {
					after = m.src[i]
				}
				if m.matchSet(before, p, end-1) || !m.matchSet(after, p, end-1) {
					return -1
				}
				p = end
				continue
			case isDigit(c):
				if i = m.matchCapture(i, c); i < 0 {
					return -1
				}
				p += 2
				continue
			}
		}

		end := m.classEnd(p)
		var suffix byte
		if end < len(m.pat) {
			suffix = m.pat[end]
		}
		switch suffix {
		case '?':
			if m.single(i, p, end) {
				if res := m.match(i+1, end+1); res >= 0 {
					return res
				}
			}
			p = end + 1
		case '*':
			return m.maxExpand(i, p, end)
		case '+':
			if !m.single(i, p, end) {
				return -1
			}
			return m.maxExpand(i+1, p, end)
		case '-':
			return m.minExpand(i, p, end)
		default:
			if !m.single(i, p, end) {
				return -1
			}
			i++
			p = end
		}
	}
}

// classEnd is where the single-character class that starts at p ends.
func (m *matcher) classEnd(p int) int {
	c := m.pat[p]
	p++
	switch c {
	case '%':
		if p == len(m.pat) {
			m.fail("malformed pattern (ends with '%')")
		}
		return p + 1
	case '[':
		if p < len(m.pat) && m.pat[p] == '^' {
			p++
		}
		for first := true; first || p >= len(m.pat) || m.pat[p] != ']'; first = false {
			if p >= len(m.pat) {
				m.fail("malformed pattern (missing ']')")
			}
			c := m.pat[p]
			p++
			if c == '%' {
				p++ // skip what it escapes, such as %]
			}
		}
		return p + 1
	}
	return p
}

// single reports whether the character at i matches the class at p.
func (m *matcher) single(i, p, end int) bool {
	if i >= len(m.src) {
		return false
	}
	c := m.src[i]
	switch m.pat[p] {
	case '.':
		return true
	case '%':
		return matchClass(c, m.pat[p+1])
	case '[':
		return m.matchSet(c, p, end-1)
	}
	return m.pat[p] == c
}

// matchSet reports whether c is in the set that starts at p with "[" and ends
// at end with "]".
func (m *matcher) matchSet(c byte, p, end int) bool {
	m.s.step(m.l, 1+(end-p)/16)
	found := true
	p++
	if m.pat[p] == '^' {
		found = false
		p++
	}
	for ; p < end; p++ {
		switch {
		case m.pat[p] == '%':
			p++
			if matchClass(c, m.pat[p]) {
				return found
			}
		case p+2 < end && m.pat[p+1] == '-':
			if m.pat[p] <= c && c <= m.pat[p+2] {
				return found
			}
			p += 2
		case m.pat[p] == c:
			return found
		}
	}
	return !found
}

func matchClass(c, class byte) bool {
	var is bool
	switch class | 0x20 {
	case 'a':
		is = isLetter(c)
	case 'c':
		is = c < 0x20 || c == 0x7f
	case 'd':
		is = isDigit(c)
	case 'l':
		is = 'a' <= c && c <= 'z'
	case 'p':
		is = c > 0x20 && c < 0x7f && !isLetter(c) && !isDigit(c)
	case 's':
		is = c == ' ' || '\t' <= c && c <= '\r'
	case 'u':
		is = 'A' <= c && c <= 'Z'
	case 'w':
		is = isLetter(c) || isDigit(c)
	case 'x':
		is = isDigit(c) || 'a' <= c|0x20 && c|0x20 <= 'f'
	case 'z':
		is = c == 0
	default:
		return class == c
	}
	return is == (class >= 'a') // a capital means the opposite
}

func isDigit(c byte) bool  { return '0' <= c && c <= '9' }
func isLetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

func (m *matcher) matchBalance(i, p int) int {
	if p+1 >= len(m.pat) {
		m.fail("unbalanced pattern")
	}
	if i >= len(m.src) || m.src[i] != m.pat[p] {
		return -1
	}
	open, end := m.pat[p], m.pat[p+1]
	depth := 1
	for i++; i < len(m.src); i++ {
		m.s.step(m.l, 1)
		switch m.src[i] {
		case end:
			if depth--; depth == 0 {
				return i + 1
			}
		case open:
			depth++
		}
	}
	return -1
}

func (m *matcher) maxExpand(i, p, end int) int {
	n := 0
	for m.single(i+n, p, end) {
		m.s.step(m.l, 1)
		n++
	}
	for ; n >= 0; n-- {
		if res := m.match(i+n, end+1); res >= 0 {
			return res
		}
	}
	return -1
}

func (m *matcher) minExpand(i, p, end int) int {
	for {
		if res := m.match(i, end+1); res >= 0 {
			return res
		}
		if !m.single(i, p, end) {
			return -1
		}
		i++
	}
}

func (m *matcher) startCapture(i, p, what int) int {
	if m.level >= maxCaptures {
		m.fail("too many captures")
	}
	m.captures[m.level] = struct{ start, len int }{i, what}
	m.level++
	res := m.match(i, p)
	if res < 0 {
		m.level--
	}
	return res
}

func (m *matcher) endCapture(i, p int) int {
	n := m.level - 1
	for ; n >= 0; n-- {
		if m.captures[n].len == captureOpen {
			break
		}
	}
	if n < 0 {
		m.fail("invalid pattern capture")
	}
	m.captures[n].len = i - m.captures[n].start
	res := m.match(i, p)
	if res < 0 {
		m.captures[n].len = captureOpen
	}
	return res
}

// matchCapture matches what the capture %1 to %9 holds.
func (m *matcher) matchCapture(i int, digit byte) int {
	n := int(digit) - '1'
	if n < 0 || n >= m.level || m.captures[n].len == captureOpen {
		m.fail("invalid capture index")
	}
	c := m.captures[n]
	if c.len == capturePosition {
		return -1 // it has no text
	}
	m.s.step(m.l, 1+c.len/64)
	if strings.HasPrefix(m.src[i:], m.src[c.start:c.start+c.len]) {
		return i + c.len
	}
	return -1
}

// find looks for a match that starts at i or later.
func (m *matcher) find(i int) (start, end int) {
	p := 0
	anchored := strings.HasPrefix(m.pat, "^")
	if anchored {
		p = 1
	}
	for ; ; i++ {
		m.level = 0
		if end := m.match(i, p); end >= 0 {
			return i, end
		}
		if anchored || i >= len(m.src) {
			return -1, -1
		}
	}
}

// capture is capture n of the match from start to end, counted from 0. With
// no captures, capture 0 is the whole match.
func (m *matcher) capture(n, start, end int) lua.LValue {
	if n >= m.level {
		if n != 0 {
			m.fail("invalid capture index")
		}
		return lua.LString(m.src[start:end])
	}
	switch c := m.captures[n]; c.len {
	case captureOpen:
		m.fail("unfinished capture")
		return lua.LNil
	case capturePosition:
		return lua.LNumber(c.start + 1)
	default:
		return lua.LString(m.src[c.start : c.start+c.len])
	}
}

// pushCaptures pushes all captures, or the whole match if there are none.
func (m *matcher) pushCaptures(start, end int) int {
	n := max(m.level, 1)
	for i := range n {
		m.l.Push(m.capture(i, start, end))
	}
	return n
}
