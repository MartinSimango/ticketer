package luavm

import (
	"fmt"
	"strconv"
	"strings"

	lua "github.com/yuin/gopher-lua"
)

// checkSize raises an error if a text of n bytes is too long.
func checkSize(l *lua.LState, n int) {
	if n > maxString || n < 0 {
		l.RaiseError("the text is longer than %d MiB", maxString>>20)
	}
}

// strings returns the string library. The functions the engine could make run
// away with are written anew: patterns, format, rep.
func (s *State) strings(std map[string]lua.LGFunction) map[string]lua.LGFunction {
	lib := pick(std, "byte", "char", "len", "reverse", "sub")
	for _, name := range []string{"lower", "upper"} {
		lib[name] = func(l *lua.LState) int { // may grow, for letters beyond ASCII
			n := std[name](l)
			checkSize(l, len(l.ToString(-1)))
			return n
		}
	}
	lib["rep"] = strRep
	lib["format"] = s.strFormat
	lib["find"] = func(l *lua.LState) int { return s.strFind(l, true) }
	lib["match"] = func(l *lua.LState) int { return s.strFind(l, false) }
	lib["gmatch"] = s.strGmatch
	lib["gsub"] = s.strGsub
	return lib
}

func strRep(l *lua.LState) int {
	text, n := l.CheckString(1), l.CheckInt(2)
	if n <= 0 || text == "" {
		l.Push(lua.LString(""))
		return 1
	}
	if n > maxString/len(text) {
		checkSize(l, maxString+1)
	}
	l.Push(lua.LString(strings.Repeat(text, n)))
	return 1
}

func (s *State) strFind(l *lua.LState, find bool) int {
	src, pat := l.CheckString(1), l.CheckString(2)
	start := l.OptInt(3, 1)
	if start < 0 {
		start += len(src) + 1
	}
	start = min(max(start, 1)-1, len(src))
	if find && (lua.LVAsBool(l.Get(4)) || !strings.ContainsAny(pat, "^$*+?.([%-")) {
		i := strings.Index(src[start:], pat)
		if i < 0 {
			l.Push(lua.LNil)
			return 1
		}
		l.Push(lua.LNumber(start + i + 1))
		l.Push(lua.LNumber(start + i + len(pat)))
		return 2
	}
	m := &matcher{s: s, l: l, src: src, pat: pat}
	from, to := m.find(start)
	if from < 0 {
		l.Push(lua.LNil)
		return 1
	}
	if !find {
		return m.pushCaptures(from, to)
	}
	l.Push(lua.LNumber(from + 1))
	l.Push(lua.LNumber(to))
	if m.level == 0 {
		return 2
	}
	return 2 + m.pushCaptures(from, to)
}

func (s *State) strGmatch(l *lua.LState) int {
	src, pat := l.CheckString(1), l.CheckString(2)
	next := 0
	l.Push(l.NewFunction(func(l *lua.LState) int {
		m := &matcher{s: s, l: l, src: src, pat: pat}
		for i := next; i <= len(src); i++ {
			m.level = 0
			if end := m.match(i, 0); end >= 0 {
				next = end
				if end == i {
					next++ // an empty match: move on
				}
				return m.pushCaptures(i, end)
			}
		}
		next = len(src) + 1
		return 0
	}))
	return 1
}

func (s *State) strGsub(l *lua.LState) int {
	src, pat, repl := l.CheckString(1), l.CheckString(2), l.Get(3)
	switch repl.Type() {
	case lua.LTString, lua.LTNumber, lua.LTTable, lua.LTFunction:
	default:
		l.ArgError(3, "string/function/table expected")
	}
	limit := l.OptInt(4, len(src)+1)
	p := 0
	anchored := strings.HasPrefix(pat, "^")
	if anchored {
		p = 1
	}
	m := &matcher{s: s, l: l, src: src, pat: pat}
	var out strings.Builder
	i, count := 0, 0
	for count < limit {
		m.level = 0
		end := m.match(i, p)
		if end >= 0 {
			count++
			s.replace(m, &out, repl, i, end)
			checkSize(l, out.Len())
		}
		switch {
		case end > i:
			i = end
		case i < len(src):
			out.WriteByte(src[i])
			i++
		default:
			i++
		}
		if i > len(src) || anchored {
			break
		}
	}
	if i < len(src) {
		out.WriteString(src[i:])
	}
	checkSize(l, out.Len())
	l.Push(lua.LString(out.String()))
	l.Push(lua.LNumber(count))
	return 2
}

// replace writes what replaces the match from start to end.
func (s *State) replace(m *matcher, out *strings.Builder, repl lua.LValue, start, end int) {
	var v lua.LValue
	switch repl := repl.(type) {
	case *lua.LTable:
		v = m.l.GetTable(repl, m.capture(0, start, end))
	case *lua.LFunction:
		m.l.Push(repl)
		n := m.pushCaptures(start, end)
		m.l.Call(n, 1)
		v = m.l.Get(-1)
		m.l.Pop(1)
	default:
		text := repl.String()
		for i := 0; i < len(text); i++ {
			if text[i] != '%' || i+1 == len(text) {
				out.WriteByte(text[i])
				continue
			}
			i++
			switch c := text[i]; {
			case c == '0':
				out.WriteString(m.src[start:end])
			case isDigit(c):
				out.WriteString(m.capture(int(c-'1'), start, end).String())
			default:
				out.WriteByte(c)
			}
			m.s.step(m.l, 1)
			checkSize(m.l, out.Len())
		}
		return
	}
	switch {
	case !lua.LVAsBool(v):
		out.WriteString(m.src[start:end])
	case lua.LVCanConvToString(v):
		out.WriteString(v.String())
	default:
		m.l.RaiseError("invalid replacement value (a %s)", v.Type().String())
	}
}

// strFormat supports what C Lua does. The engine's own hands the format to
// Go, with its widths up to a million, argument indexes and %v.
func (s *State) strFormat(l *lua.LState) int {
	format := l.CheckString(1)
	var out strings.Builder
	arg := 1
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			out.WriteByte(format[i])
			continue
		}
		i++
		if i < len(format) && format[i] == '%' {
			out.WriteByte('%')
			continue
		}
		begin := i
		for i < len(format) && strings.IndexByte("-+ #0", format[i]) >= 0 {
			i++
		}
		flags := format[begin:i]
		digits := func() bool {
			from := i
			for i < len(format) && isDigit(format[i]) {
				i++
			}
			return i-from <= 2
		}
		ok := len(flags) <= 5 && digits()
		precise := i < len(format) && format[i] == '.'
		if ok && precise {
			i++
			ok = digits()
		}
		if !ok || i >= len(format) {
			l.RaiseError("invalid conversion in the format: %s", "'%' takes flags, a width and a precision of at most 2 digits, and a letter")
		}
		spec := "%" + format[begin:i]
		arg++
		switch verb := format[i]; verb {
		case 'c':
			out.WriteByte(byte(int64(number(l, arg))))
		case 'd', 'i':
			fmt.Fprintf(&out, spec+"d", int64(number(l, arg)))
		case 'u':
			fmt.Fprintf(&out, spec+"d", uint64(int64(number(l, arg))))
		case 'o', 'x', 'X':
			fmt.Fprintf(&out, spec+string(verb), uint64(int64(number(l, arg))))
		case 'e', 'E', 'f', 'g', 'G':
			if !precise {
				spec += ".6"
			}
			fmt.Fprintf(&out, spec+string(verb), number(l, arg))
		case 'q':
			quote(&out, l.CheckString(arg))
		case 's':
			l.CheckAny(arg)
			text := l.ToStringMeta(l.Get(arg)).String()
			checkSize(l, out.Len()+len(text))
			if spec == "%" {
				out.WriteString(text)
			} else {
				fmt.Fprintf(&out, "%"+strings.Map(onlyMinus, flags)+spec[1+len(flags):]+"s", text)
			}
		default:
			l.RaiseError("invalid conversion '%%%c' in the format", rune(verb))
		}
		checkSize(l, out.Len())
		s.step(l, 1)
	}
	l.Push(lua.LString(out.String()))
	return 1
}

// number is argument n as a number. As in C Lua, it may be a text that holds
// one, such as what a pattern found.
func number(l *lua.LState, n int) float64 {
	if text, ok := l.Get(n).(lua.LString); ok {
		text := strings.TrimSpace(string(text))
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f
		}
		if i, err := strconv.ParseInt(text, 0, 64); err == nil {
			return float64(i)
		}
	}
	return float64(l.CheckNumber(n))
}

func onlyMinus(r rune) rune {
	if r == '-' {
		return r
	}
	return -1
}

// quote writes text as a Lua string literal.
func quote(out *strings.Builder, text string) {
	out.WriteByte('"')
	for i := range len(text) {
		switch c := text[i]; c {
		case '"', '\\', '\n':
			out.WriteByte('\\')
			out.WriteByte(c)
		case '\r':
			out.WriteString(`\r`)
		case 0:
			out.WriteString(`\000`)
		default:
			out.WriteByte(c)
		}
	}
	out.WriteByte('"')
}

// concat does what ".." does, for all operands at once.
func (s *State) concat(l *lua.LState) int {
	n := l.GetTop()
	right := l.Get(n)
	for i := n - 1; i >= 1; {
		left := l.Get(i)
		if !lua.LVCanConvToString(left) || !lua.LVCanConvToString(right) {
			op := l.GetMetaField(left, "__concat")
			if op == lua.LNil {
				op = l.GetMetaField(right, "__concat")
			}
			if op.Type() != lua.LTFunction {
				l.RaiseError("attempt to concatenate a %s value with a %s value", left.Type().String(), right.Type().String())
			}
			l.Push(op)
			l.Push(left)
			l.Push(right)
			l.Call(2, 1)
			right = l.Get(-1)
			l.Pop(1)
			i--
			continue
		}
		parts := []string{right.String()}
		size := len(parts[0])
		for ; i >= 1 && lua.LVCanConvToString(l.Get(i)); i-- {
			part := l.Get(i).String()
			parts = append(parts, part)
			size += len(part)
			checkSize(l, size)
		}
		var out strings.Builder
		out.Grow(size)
		for j := len(parts) - 1; j >= 0; j-- {
			out.WriteString(parts[j])
		}
		right = lua.LString(out.String())
	}
	l.Push(right)
	return 1
}
