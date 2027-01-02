//go:build unit

package agents

import (
	"testing"
	"time"
)

// Settle makes sessions settle at once, for a test.
func Settle(t *testing.T) {
	old, every := settling, resumeEvery
	settling, resumeEvery = -time.Second, 5*time.Millisecond
	t.Cleanup(func() { settling, resumeEvery = old, every })
}

// FollowOften makes changes of agents show at once.
func FollowOften(t *testing.T) {
	every, ofClaude, ofOpencode := followEvery, claudeEvery, opencodeEvery
	followEvery, claudeEvery, opencodeEvery = 5*time.Millisecond, 0, 0
	t.Cleanup(func() { followEvery, claudeEvery, opencodeEvery = every, ofClaude, ofOpencode })
}

// StopGrace shortens how long an agent that is stopped has to end by itself.
func StopGrace(t *testing.T, d time.Duration) {
	old := stopGrace
	stopGrace = d
	t.Cleanup(func() { stopGrace = old })
}

// DontWait makes Resume give up at once on a session that hasn't finished.
func DontWait(t *testing.T) {
	old := resumeWait
	resumeWait = 0
	t.Cleanup(func() { resumeWait = old })
}

// Find is findClaude.
func Find(configured string) (string, error) {
	c, err := findClaude(configured)
	return string(c), err
}

// MaxWaiting is how many starts may wait.
const MaxWaiting = maxWaiting

// GraceFor shortens how long a process has to live to count as started.
func GraceFor(t *testing.T, d time.Duration) {
	old := startGrace
	startGrace = d
	t.Cleanup(func() { startGrace = old })
}
