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
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/MartinSimango/ticketer/internal/scripting/luavm"
)

const configFile = "config.lua"

// maxDescription is how many characters a plugin's description may have.
const maxDescription = 200

// builtInDir is where the plugins that come with Ticketer are said to be. Grants
// are for a file, so one of the user that takes the place of such a plugin
// doesn't get what that was granted.
const builtInDir = "built-in"

// Kind is a kind of script that a Manager runs. They only differ in where their
// files are, how these start, and what they can ask for.
type Kind struct {
	noun string // for messages, and the origin of what they change
	dir  string // of the files, in the config directory; also the key in the file with the grants
	// declare is the call that a file starts with.
	declare string
	// listed says that declare takes just the list of permissions. Then the
	// name is always that of the file, and there are no settings in config.lua.
	listed bool
	// actions says that they can have the permission to run plugins' actions.
	actions bool
	// agents says that they can have the permission to start agents.
	agents bool
	// quiet keeps the text of errors out of the log.
	quiet bool
}

// Origin is what events say about what the script with a name changes.
func (k Kind) Origin(name string) string { return k.noun + ":" + name }

// one is the noun with its article.
func (k Kind) one() string {
	if strings.ContainsRune("aeiou", rune(k.noun[0])) {
		return "an " + k.noun
	}
	return "a " + k.noun
}

var (
	// Plugins are the scripts in plugins/. It is the Kind of a Manager by default.
	Plugins = Kind{noun: "plugin", dir: "plugins", declare: "ticketer.plugin", agents: true}
	// Automations are the files with rules in automations/.
	Automations = Kind{noun: "automation", dir: "automations", declare: "ticketer.permissions", listed: true, actions: true, quiet: true}
)

var (
	validName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	validModule = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
)

// found is a plugin as its file says it is. No code of it has run.
type found struct {
	kind        Kind
	file        string // from the config directory, such as plugins/notify.lua
	name        string
	description string // in one line; what its author says
	permissions []string
	declared    bool // it starts with Kind.declare
	src         []byte
	builtIn     bool  // it comes with Ticketer
	duplicate   bool  // another file has the name
	err         error // why it can't be loaded
}

// scan finds the scripts: <dir>/<name>.lua and <dir>/<name>/init.lua. The
// directory may be missing. Files that start with a dot are left out: editors
// and macOS make those.
//
// Those in builtIn come after them, except that a file of the user with the same
// name takes the place of one. builtIn may be nil.
func (k Kind) scan(dir string, builtIn fs.FS) ([]found, error) {
	entries, err := os.ReadDir(filepath.Join(dir, k.dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("looking for %ss: %w", k.noun, err)
	}
	var out []found
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		// Follow links: people keep their configuration elsewhere.
		info, err := os.Stat(filepath.Join(dir, k.dir, e.Name()))
		if err != nil {
			continue
		}
		f := found{kind: k, file: path.Join(k.dir, e.Name())}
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
		f.src, f.err = readScript(os.Stat, open, filepath.Join(dir, f.file))
		f.read()
		out = append(out, f)
	}
	if builtIn == nil {
		return out, nil
	}
	files, err := fs.Glob(builtIn, "*.lua")
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		f := found{kind: k, file: path.Join(builtInDir, file), name: strings.TrimSuffix(file, ".lua"), builtIn: true}
		f.src, f.err = fs.ReadFile(builtIn, file)
		f.read()
		if !slices.ContainsFunc(out, func(other found) bool { return other.name == f.name }) {
			out = append(out, f)
		}
	}
	return out, nil
}

// read reads what the script declares.
func (f *found) read() {
	if f.err != nil {
		f.err = fmt.Errorf("%s: %w", f.file, f.err)
		return
	}
	var declared map[string]any
	if f.kind.listed {
		var list []any
		if list, f.err = luavm.ListDeclaration(f.file, f.src, f.kind.declare); list != nil {
			declared = map[string]any{"permissions": list}
		}
	} else {
		declared, f.err = luavm.Declaration(f.file, f.src, f.kind.declare)
	}
	if f.err != nil {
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
		case "description":
			text, ok := value.(string)
			if !ok {
				f.err = fmt.Errorf("%s: description must be a text", f.file)
				return
			}
			f.description = strings.Join(strings.Fields(text), " ")
			if utf8.RuneCountInString(f.description) > maxDescription {
				f.err = fmt.Errorf("%s: description can have up to %d characters", f.file, maxDescription)
				return
			}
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
			var err error
			if f.permissions, err = f.kind.NormalizePermissions(list); err != nil {
				f.err = fmt.Errorf("%s: %w", f.file, err)
				return
			}
		default:
			f.err = fmt.Errorf("%s: %s has no field %q, only name, description and permissions", f.file, f.kind.declare, key)
			return
		}
	}
	if !validName.MatchString(f.name) {
		f.err = fmt.Errorf("%s: %s's name has up to 64 letters, digits, dots, dashes and underscores, and starts with a letter or digit", f.file, f.kind.one())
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
			return "", nil, fmt.Errorf("only %s with a directory of its own, %s/<name>/init.lua, has modules", f.kind.one(), f.kind.dir)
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
