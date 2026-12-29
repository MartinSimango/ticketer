// Command ticketer is the Ticketer daemon and its tools.
package main

import (
	"fmt"
	"os"

	"github.com/MartinSimango/ticketer/internal/wire"
)

// Version is injected at build time via -ldflags.
var Version = "dev"

const usage = `Ticketer: a local-first, programmable Kanban board.

Usage: ticketer <command>

Commands:
  daemon    Run the server in the background (ticketer daemon help)
  serve     Run the server in the foreground
  mcp       Serve MCP over stdio, for AI agents that start a command
  import    Copy the data of the old app (ticketer import -h)
  version   Print the version
  help      Show this help
`

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	if len(args) > 0 && args[0] == "import" {
		return runImport(args[1:])
	}
	if len(args) > 0 && args[0] == "daemon" {
		return runDaemon(args[1:])
	}
	if len(args) != 1 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return wire.Run(Version)
	case "mcp":
		return runMCP()
	case "version":
		fmt.Println(Version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	return 0
}
