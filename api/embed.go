// Package api embeds the OpenAPI spec, so the daemon can serve the document it
// was built from.
package api

import (
	"bytes"
	_ "embed"
	"strconv"
)

// Spec is the contents of spec.yaml. Its info.version is a placeholder.
//
//go:embed spec.yaml
var Spec []byte

// placeholder is the line of spec.yaml with info.version.
const placeholder = "\n  version: 0.0.0\n"

// Versioned is the spec with version as its info.version, and otherwise byte
// for byte the same. The daemon serves it, and each release has it attached.
func Versioned(version string) []byte {
	// Quoted, or YAML takes some versions for numbers.
	return bytes.Replace(Spec, []byte(placeholder), []byte("\n  version: "+strconv.Quote(version)+"\n"), 1)
}
