package link

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const name = "ticketer.exe"

// Where Windows keeps the variables of new programs. PATH is the system's,
// followed by the user's.
const (
	userEnvironment   = `Environment` // in HKEY_CURRENT_USER
	systemEnvironment = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
	pathVariable      = "Path"
)

// maxPath is how long a variable can be, in UTF-16 units.
const maxPath = 32767

var errNoLink = errors.New("on Windows there is no link, so --dir can't be used: the folder that this ticketer is in goes on your PATH")

// Install adds the directory of exe to the user's PATH, unless searchPath, the
// PATH of new programs, has it. It changes nothing else in it.
func Install(exe, dir, searchPath string) (*Result, error) {
	if dir != "" {
		return nil, errNoLink
	}
	r, err := install(userEnvironment, exe, searchPath)
	if err == nil {
		announce()
	}
	return r, err
}

func install(key, exe, searchPath string) (*Result, error) {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, fmt.Errorf("finding the ticketer executable: %w", err)
	}
	dir := filepath.Dir(exe)
	r := &Result{Path: exe, Target: exe, OnPath: true}
	if !has(searchPath, dir) {
		if err := add(key, dir); err != nil {
			return nil, fmt.Errorf("adding %s to your PATH: %w", dir, err)
		}
		searchPath += ";" + dir
	}
	for _, d := range filepath.SplitList(searchPath) {
		if same(d, dir) {
			break
		}
		if other := filepath.Join(d, name); isFile(other) && !same(other, exe) {
			r.HiddenBy = other
			break
		}
	}
	r.Message = fmt.Sprintf("%s is on your PATH. Open a new terminal to use the ticketer command. If you move Ticketer, do this again.", dir)
	if r.HiddenBy != "" {
		r.Message += "\n\nAnother ticketer comes first on your PATH, and runs instead of this one: " + r.HiddenBy
	}
	return r, nil
}

// add appends dir to the PATH in the registry key given, of the current user.
// All that is there stays exactly as it is, and so does its type, which says
// whether it can use variables such as %USERPROFILE%.
func add(key, dir string) error {
	if strings.Contains(dir, ";") {
		return errors.New("a folder with a semicolon in its name can't be on it")
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	path, kind, err := k.GetStringValue(pathVariable)
	if errors.Is(err, fs.ErrNotExist) {
		path, kind, err = "", registry.SZ, nil
	}
	if err != nil {
		return err
	}
	if has(expand(path), dir) {
		return nil
	}
	if kind == registry.EXPAND_SZ && strings.Contains(dir, "%") {
		return errors.New("a folder with a percent sign in its name can't be on it")
	}
	if path != "" && !strings.HasSuffix(path, ";") {
		path += ";"
	}
	path += dir
	if utf16, err := windows.UTF16FromString(path); err != nil || len(utf16) > maxPath {
		return errors.Join(err, errors.New("it would be too long"))
	}
	return set(k, path, kind)
}

func set(k registry.Key, path string, kind uint32) error {
	if kind == registry.EXPAND_SZ {
		return k.SetExpandStringValue(pathVariable, path)
	}
	return k.SetStringValue(pathVariable, path)
}

// Remove takes the directory of exe off the user's PATH, and changes nothing
// else in it. The system's PATH stays as it is.
func Remove(exe, dir string) (*Removal, error) {
	if dir != "" {
		return nil, errNoLink
	}
	r, err := remove(userEnvironment, exe)
	if err == nil && r.Removed {
		announce()
	}
	return r, err
}

func remove(key, exe string) (*Removal, error) {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, fmt.Errorf("finding the ticketer executable: %w", err)
	}
	r := &Removal{Path: filepath.Dir(exe)}
	if r.Removed, err = drop(key, r.Path); err != nil {
		return nil, fmt.Errorf("taking %s off your PATH: %w", r.Path, err)
	}
	r.Message = r.Path + " isn't on your user's PATH, so nothing was changed."
	if r.Removed {
		r.Message = r.Path + " is no longer on your PATH. Terminals that are open keep it."
	}
	return r, nil
}

// drop removes the entries that name dir, and reports whether there were any.
// Another name for the same folder, such as a junction, stays: add didn't put
// it there.
func drop(key, dir string) (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = k.Close() }()
	path, kind, err := k.GetStringValue(pathVariable)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	all := entries(path)
	kept := slices.DeleteFunc(slices.Clone(all), func(entry string) bool {
		entry = strings.ReplaceAll(entry, `"`, "")
		if kind == registry.EXPAND_SZ {
			entry = expand(entry)
		}
		return entry != "" && strings.EqualFold(filepath.Clean(entry), dir)
	})
	if len(kept) == len(all) {
		return false, nil
	}
	return true, set(k, strings.Join(kept, ";"), kind)
}

// entries splits a PATH at its semicolons, except for those in quotes. Unlike
// filepath.SplitList it changes nothing, so joining them gives the same PATH.
func entries(path string) []string {
	var list []string
	start, quoted := 0, false
	for i, c := range path {
		switch {
		case c == '"':
			quoted = !quoted
		case c == ';' && !quoted:
			list = append(list, path[start:i])
			start = i + 1
		}
	}
	return append(list, path[start:])
}

// has reports whether a PATH, with its variables filled in, has dir.
func has(path, dir string) bool {
	return slices.ContainsFunc(filepath.SplitList(path), func(d string) bool {
		return d != "" && (strings.EqualFold(filepath.Clean(d), filepath.Clean(dir)) || same(d, dir))
	})
}

func expand(path string) string {
	if expanded, err := registry.ExpandString(path); err == nil {
		return expanded
	}
	return path
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// announce tells running programs, above all the one that starts terminals,
// that the environment has changed.
func announce() {
	const (
		broadcast     = 0xffff // HWND_BROADCAST
		settingChange = 0x1a   // WM_SETTINGCHANGE
		abortIfHung   = 0x2    // SMTO_ABORTIFHUNG
	)
	what, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	// A failure only means that they notice at the next login.
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		broadcast, settingChange, 0, uintptr(unsafe.Pointer(what)), abortIfHung, 2000, 0)
}

// LoginPath is the PATH of a new terminal. This process may have started before
// it changed. If it can't be read, it is this process's.
func LoginPath(context.Context) string {
	var paths []string
	for _, at := range []struct {
		root registry.Key
		key  string
	}{{registry.LOCAL_MACHINE, systemEnvironment}, {registry.CURRENT_USER, userEnvironment}} {
		k, err := registry.OpenKey(at.root, at.key, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if path, _, err := k.GetStringValue(pathVariable); err == nil && path != "" {
			paths = append(paths, expand(path))
		}
		_ = k.Close()
	}
	if len(paths) == 0 {
		return os.Getenv("PATH")
	}
	return strings.Join(paths, ";")
}
