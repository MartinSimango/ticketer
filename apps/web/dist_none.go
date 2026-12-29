//go:build !webui

package web

import "io/fs"

// Files returns the output of `pnpm build`, or nil if this program was built
// without the webui tag.
func Files() fs.FS { return nil }
