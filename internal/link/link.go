// Package link puts the ticketer command on the user's PATH: with a symbolic
// link, or on Windows, where links need special rights, by adding the folder of
// the program to it.
package link

import "os"

// Result says what Install did.
type Result struct {
	Path     string `json:"path"`                // the link; on Windows the program itself
	Target   string `json:"target"`              // what it points at
	OnPath   bool   `json:"on_path"`             // whether PATH has the directory of Path
	HiddenBy string `json:"hidden_by,omitempty"` // another ticketer that comes first on PATH
	Message  string `json:"message"`             // all of it, for people
}

// Removal says what Remove did.
type Removal struct {
	Path    string `json:"path"`    // the link; on Windows the folder
	Removed bool   `json:"removed"` // false if there was nothing to remove
	Message string `json:"message"` // for people
}

func same(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}
