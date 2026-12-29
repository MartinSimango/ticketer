// Package web holds the web UI's files, for the daemon to serve.
package web

import _ "embed"

// SecurityHeaders is a JSON object of the headers to send with every page and
// file of the UI. Vite sends the same ones in `vite preview`.
//
//go:embed security-headers.json
var SecurityHeaders []byte
