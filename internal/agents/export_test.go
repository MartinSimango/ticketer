//go:build unit

package agents

import (
	"testing"
	"time"
)

// Settle makes sessions settle at once, for a test.
func Settle(t *testing.T) {
	old := settling
	settling = -time.Second
	t.Cleanup(func() { settling = old })
}

// Find is findClaude.
func Find(configured string) (string, error) {
	c, err := findClaude(configured)
	return string(c), err
}

// MaxWaiting is how many starts may wait.
const MaxWaiting = maxWaiting
