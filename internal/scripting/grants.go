package scripting

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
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

// grantsFile is the content of plugins.json: the grants by plugin name.
type grantsFile struct {
	Plugins map[string]grant `json:"plugins"`
}

// readGrants reads the file. One that is missing has no grants; one that can't
// be understood is an error, so it is never taken for no grants and replaced.
func readGrants(path string) (map[string]grant, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]grant{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading which plugins are allowed: %w", err)
	}
	var file grantsFile
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, fmt.Errorf("the file %q, which says which plugins are allowed, is not valid (%w). Correct it, or delete it to disable all plugins", path, err)
	}
	if file.Plugins == nil {
		file.Plugins = map[string]grant{}
	}
	return file.Plugins, nil
}

func writeGrants(path string, grants map[string]grant) error {
	if err := config.WriteJSON(path, grantsFile{grants}); err != nil {
		return fmt.Errorf("saving which plugins are allowed: %w", err)
	}
	return nil
}
