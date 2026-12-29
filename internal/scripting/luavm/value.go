package luavm

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"

	lua "github.com/yuin/gopher-lua"
)

const (
	// maxTableDepth and maxTableItems bound a table that goes from Lua to Go,
	// where it is copied. A table that contains itself reaches the first.
	maxTableDepth = 32
	maxTableItems = 100_000
)

// toGo copies a value. Functions are only allowed as arguments and results
// themselves, not inside tables, except that callbacks allows them as the named
// fields of a table.
func toGo(v lua.LValue, callbacks bool) (any, error) {
	if fn, ok := v.(*lua.LFunction); ok {
		return &Callback{fn}, nil
	}
	items := 0
	t, ok := v.(*lua.LTable)
	if !callbacks || !ok {
		return copyValue(v, 0, &items)
	}
	fields, plain := map[string]any{}, &lua.LTable{}
	t.ForEach(func(k, v lua.LValue) {
		name, named := k.(lua.LString)
		if fn, ok := v.(*lua.LFunction); ok && named {
			fields[string(name)] = &Callback{fn}
		} else {
			plain.RawSet(k, v)
		}
	})
	out, err := copyValue(plain, 0, &items)
	if len(fields) == 0 || err != nil {
		return out, err
	}
	all, ok := out.(map[string]any)
	if !ok {
		return nil, errors.New("the table must be a list or have names, not both")
	}
	maps.Copy(all, fields)
	return all, nil
}

func copyValue(v lua.LValue, depth int, items *int) (any, error) {
	switch v := v.(type) {
	case *lua.LNilType:
		return nil, nil
	case lua.LBool:
		return bool(v), nil
	case lua.LNumber:
		return float64(v), nil
	case lua.LString:
		return string(v), nil
	case *lua.LTable:
		return copyTable(v, depth, items)
	}
	return nil, fmt.Errorf("a %s can't be used here", v.Type().String())
}

// copyTable reads the table as it is: metatables have no say.
func copyTable(t *lua.LTable, depth int, items *int) (any, error) {
	if depth >= maxTableDepth {
		return nil, fmt.Errorf("the table has more than %d tables inside each other, or contains itself", maxTableDepth)
	}
	n := t.Len()
	if n > maxTableItems {
		return nil, fmt.Errorf("the table has more than %d items", maxTableItems)
	}
	list, fields := make([]any, 0, n), map[string]any{}
	var err error
	t.ForEach(func(k, v lua.LValue) {
		if err != nil {
			return
		}
		if *items++; *items > maxTableItems {
			err = fmt.Errorf("the table has more than %d items", maxTableItems)
			return
		}
		var item any
		if item, err = copyValue(v, depth+1, items); err != nil {
			return
		}
		switch k := k.(type) {
		case lua.LString:
			fields[string(k)] = item
		case lua.LNumber:
			if int(k) != len(list)+1 {
				err = errors.New("the list has gaps")
			}
			list = append(list, item)
		default:
			err = fmt.Errorf("a %s can't be a key here", k.Type().String())
		}
	})
	switch {
	case err != nil:
		return nil, err
	case len(list) == 0:
		return fields, nil
	case len(fields) > 0:
		return nil, errors.New("the table must be a list or have names, not both")
	}
	return list, nil
}

// toLua copies a value. Scripts never get a Go value.
func (s *State) toLua(v any) (lua.LValue, error) {
	switch v := v.(type) {
	case nil:
		return lua.LNil, nil
	case bool:
		return lua.LBool(v), nil
	case string:
		return lua.LString(v), nil
	case int:
		return lua.LNumber(v), nil
	case float64:
		return lua.LNumber(v), nil
	case *Callback:
		return v.fn, nil
	case []any:
		t := s.l.CreateTable(len(v), 0)
		for i, item := range v {
			lv, err := s.toLua(item)
			if err != nil {
				return nil, err
			}
			t.RawSetInt(i+1, lv)
		}
		return t, nil
	case map[string]any:
		t := s.l.CreateTable(0, len(v))
		for k, item := range v {
			lv, err := s.toLua(item)
			if err != nil {
				return nil, err
			}
			t.RawSetString(k, lv)
		}
		return t, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("a %T can't be given to a script: %w", v, err)
	}
	var plain any
	if err := json.Unmarshal(b, &plain); err != nil {
		return nil, err
	}
	return s.toLua(plain)
}

// integer is argument n, which must be a whole number.
func integer(l *lua.LState, n int) int64 {
	f := float64(l.CheckNumber(n))
	if f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		l.ArgError(n, "a whole number expected")
	}
	return int64(f)
}
