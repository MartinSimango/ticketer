package scripting

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
)

const (
	configFile = "config.lua"
	pluginsDir = "plugins"
	// declare is the call that a plugin starts with.
	declare = "ticketer.plugin"
)

var (
	validName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	validModule = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
)

// found is a plugin as its file says it is. No code of it has run.
type found struct {
	file        string // from the config directory, such as plugins/notify.lua
	name        string
	permissions []string
	declared    bool // it starts with ticketer.plugin{...}
	src         []byte
	duplicate   bool  // another file has the name
	err         error // why it can't be loaded
}

// scan finds the plugins: plugins/<name>.lua and plugins/<name>/init.lua. The
// directory may be missing. Files that start with a dot are left out: editors
// and macOS make those.
func scan(dir string) ([]found, error) {
	entries, err := os.ReadDir(filepath.Join(dir, pluginsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("looking for plugins: %w", err)
	}
	var out []found
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		// Follow links: people keep their configuration elsewhere.
		info, err := os.Stat(filepath.Join(dir, pluginsDir, e.Name()))
		if err != nil {
			continue
		}
		f := found{file: path.Join(pluginsDir, e.Name())}
		if info.IsDir() {
			f.name = e.Name()
			f.file = path.Join(f.file, "init.lua")
			if _, err := os.Stat(filepath.Join(dir, f.file)); errors.Is(err, fs.ErrNotExist) {
				continue
			}
		} else if name, ok := strings.CutSuffix(e.Name(), ".lua"); ok {
			f.name = name
		} else {
			continue
		}
		f.read(dir)
		out = append(out, f)
	}
	return out, nil
}

// read reads the file and what it declares.
func (f *found) read(dir string) {
	if f.src, f.err = readScript(os.Stat, open, filepath.Join(dir, f.file)); f.err != nil {
		f.err = fmt.Errorf("%s: %w", f.file, f.err)
		return
	}
	declared, err := luavm.Declaration(f.file, f.src, declare)
	if err != nil {
		f.err = err
		return
	}
	f.declared = declared != nil
	for key, value := range declared {
		switch key {
		case "name":
			name, ok := value.(string)
			if !ok {
				f.err = fmt.Errorf("%s: name must be a text", f.file)
				return
			}
			f.name = name
		case "permissions":
			var list []string
			items, ok := value.([]any)
			for _, item := range items {
				p, isText := item.(string)
				ok = ok && isText
				list = append(list, p)
			}
			if !ok {
				f.err = fmt.Errorf("%s: permissions must be a list of texts", f.file)
				return
			}
			if f.permissions, err = NormalizePermissions(list); err != nil {
				f.err = fmt.Errorf("%s: %w", f.file, err)
				return
			}
		default:
			f.err = fmt.Errorf("%s: %s has no field %q, only name and permissions", f.file, declare, key)
			return
		}
	}
	if !validName.MatchString(f.name) {
		f.err = fmt.Errorf("%s: a plugin's name has up to 64 letters, digits, dots, dashes and underscores, and starts with a letter or digit", f.file)
	}
}

func open(name string) (io.ReadCloser, error) { return os.Open(name) }

// readScript reads a script. It asks first what it is, since opening a pipe
// would wait for a writer.
func readScript(stat func(string) (fs.FileInfo, error), open func(string) (io.ReadCloser, error), name string) ([]byte, error) {
	info, err := stat(name)
	if err != nil {
		return nil, plainPathError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a file")
	}
	f, err := open(name)
	if err != nil {
		return nil, plainPathError(err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, luavm.MaxSource+1))
	if err != nil {
		return nil, plainPathError(err)
	}
	return b, nil // one that is too long is refused by luavm
}

// plainPathError leaves out the path, which the message has already.
func plainPathError(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// modules returns the function that finds the modules of a plugin. They are in
// its own directory, so a plugin that is a single file has none.
func modules(dir string, f found) func(string) (string, []byte, error) {
	own, ok := strings.CutSuffix(f.file, "/init.lua")
	if !ok {
		return func(string) (string, []byte, error) {
			return "", nil, fmt.Errorf("only a plugin with a directory of its own, %s/<name>/init.lua, has modules", pluginsDir)
		}
	}
	return func(name string) (string, []byte, error) {
		if len(name) > 200 || !validModule.MatchString(name) {
			return "", nil, errors.New("a module's name has letters, digits, dashes and underscores, with dots for directories, as in require(\"lib.util\")")
		}
		// A Root refuses whatever is outside, by way of a link too.
		root, err := os.OpenRoot(filepath.Join(dir, own))
		if err != nil {
			return "", nil, plainPathError(err)
		}
		defer func() { _ = root.Close() }()
		file := strings.ReplaceAll(name, ".", "/") + ".lua"
		src, err := readScript(root.Stat, func(name string) (io.ReadCloser, error) { return root.Open(name) }, file)
		if err != nil {
			return "", nil, fmt.Errorf("%s: %w", path.Join(own, file), err)
		}
		return path.Join(own, file), src, nil
	}
}
