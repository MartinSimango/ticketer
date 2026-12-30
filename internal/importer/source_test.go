//go:build unit

package importer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/importer"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func TestDefaultSource(t *testing.T) {
	wd, err := os.Getwd()
	require.NoError(t, err)
	dir := t.TempDir()
	inDir := filepath.Join(dir, "tickets.db")

	for name, tc := range map[string]struct {
		env, settings, want string
	}{
		"no settings":            {want: inDir},
		"dbPath":                 {settings: `{"port": 5164, "dbPath": "` + filepath.ToSlash(testsupport.Path("/data/work.db")) + `"}`, want: testsupport.Path("/data/work.db")},
		"relative dbPath":        {settings: `{"dbPath": "work.db"}`, want: filepath.Join(wd, "work.db")},
		"blank dbPath":           {settings: `{"dbPath": "  "}`, want: inDir},
		"no dbPath":              {settings: `{"port": 5164}`, want: inDir},
		"broken settings":        {settings: `{"dbPath": `, want: inDir},
		"TICKETER_DB":            {env: testsupport.Path("/env/work.db"), settings: `{"dbPath": "` + filepath.ToSlash(testsupport.Path("/data/work.db")) + `"}`, want: testsupport.Path("/env/work.db")},
		"a relative TICKETER_DB": {env: "work.db", want: filepath.Join(wd, "work.db")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TICKETER_DB", tc.env)
			settings := filepath.Join(dir, "settings.json")
			_ = os.Remove(settings)
			if tc.settings != "" {
				require.NoError(t, os.WriteFile(settings, []byte(tc.settings), 0o600))
			}
			got, err := importer.DefaultSource(dir)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
