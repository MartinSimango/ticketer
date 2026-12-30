package cli

import (
	"errors"
	"io"
	"strings"
)

// maxHidden is how long a typed line can be: macOS drops what comes after it.
const maxHidden = 1022

// readLine reads up to the end of the line, and nothing after it.
func readLine(r io.Reader) (string, error) {
	var line strings.Builder
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 0 && err == nil {
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if n == 0 || b[0] == '\n' {
			break
		}
		line.WriteByte(b[0])
	}
	if line.Len() > maxHidden {
		return "", errors.New("that is too long to type or paste. Use a file or an environment variable")
	}
	return line.String(), nil
}
