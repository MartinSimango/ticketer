// Command ticketer is the Ticketer daemon and its tools.
package main

import (
	"os"
	"runtime/debug"
	"strings"

	"github.com/MartinSimango/ticketer/internal/cli"
)

// Version is injected at build time via -ldflags.
var Version string

func main() { os.Exit(cli.Run(version(Version, debug.ReadBuildInfo), os.Args[1:])) }

// version is the injected one, or else what Go knows: after "go install", that
// is the module's version.
func version(injected string, read func() (*debug.BuildInfo, bool)) string {
	if injected != "" {
		return injected
	}
	if info, ok := read(); ok && strings.HasPrefix(info.Main.Version, "v") {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}
