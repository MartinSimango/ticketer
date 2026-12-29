//go:build webui

package web

import (
	"embed"
	"io/fs"
)

// all: includes names that start with "_", which Vite gives some files.
//
//go:embed all:dist
var dist embed.FS

// Files returns the output of `pnpm build`, or nil if this program was built
// without the webui tag.
func Files() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // only for an invalid path
	}
	return files
}
