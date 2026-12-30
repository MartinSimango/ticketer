// Package osfile has what differs between systems about files. Above all it opens
// and renames files that may be in use, which every Unix allows and Windows only
// if whoever opened them agreed to it.
package osfile
