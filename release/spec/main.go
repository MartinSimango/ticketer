// Command spec prints the OpenAPI spec with the version given, as a ticketer of
// that version serves it. It is for the copy attached to a release.
package main

import (
	"os"

	"github.com/MartinSimango/ticketer/api"
)

func main() { _, _ = os.Stdout.Write(api.Versioned(os.Args[1])) }
