// Package builtin has the plugins that come with Ticketer. Like all others they
// do nothing until the user enables them.
package builtin

import "embed"

// Plugins has a file for each.
//
//go:embed *.lua
var Plugins embed.FS
