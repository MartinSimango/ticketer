// Command ticketer is the Ticketer daemon and its tools.
package main

import (
	"os"

	"github.com/MartinSimango/ticketer/internal/cli"
)

// Version is injected at build time via -ldflags.
var Version = "dev"

func main() { os.Exit(cli.Run(Version, os.Args[1:])) }
