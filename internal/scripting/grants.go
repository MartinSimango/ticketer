package scripting

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/osfile"
)

// grant is what the user decided about a plugin. File is what the decision was
// about: another file that takes the plugin's name gets nothing.
type grant struct {
	Enabled     bool      `json:"enabled"`
	File        string    `json:"file"`
	Permissions []string  `json:"permissions"`
	GrantedAt   time.Time `json:"granted_at"`
}

// allows reports whether the plugin in f may run: the user enabled this file,
// and granted at least what it asks for now.
func (g grant) allows(f found) bool {
	return g.Enabled && g.File == f.file && covers(g.Permissions, f.permissions)
}

// grantsFile is the content of the file: the grants by name, under Kind.dir.
type grantsFile map[string]map[string]grant

// readGrants reads the file. One that is missing has no grants; one that can't
// be understood is an error, so it is never taken for no grants and replaced.
func (k Kind) readGrants(path string) (map[string]grant, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]grant{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading which %ss are allowed: %w", k.noun, err)
	}
	var file grantsFile
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, fmt.Errorf("the file %[1]s, which says which %[2]ss are allowed, is not valid (%[3]w). Correct it, or delete it to disable all %[2]ss", osfile.Quote(path), k.noun, err)
	}
	if file[k.dir] == nil {
		return map[string]grant{}, nil
	}
	return file[k.dir], nil
}

func (k Kind) writeGrants(path string, grants map[string]grant) error {
	if err := config.WriteJSON(path, grantsFile{k.dir: grants}); err != nil {
		return fmt.Errorf("saving which %ss are allowed: %w", k.noun, err)
	}
	return nil
}
