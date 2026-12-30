package storage

import (
	"net/url"
	"path/filepath"
	"strings"
)

// Address is what sql.Open needs to open the database at path with SQLite's
// options and pragmas.
func Address(path string, options url.Values) string {
	// C:\x\y.db is /C:/x/y.db in a URL.
	path = filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: options.Encode()}
	return u.String()
}
