// Package api embeds the OpenAPI spec, so the daemon can serve the exact
// document it was built from.
package api

import _ "embed"

// Spec is the contents of spec.yaml.
//
//go:embed spec.yaml
var Spec []byte
