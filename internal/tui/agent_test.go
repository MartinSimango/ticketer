//go:build unit

package tui

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAgents(t *testing.T) {
	const at = `"status":"started","created_at":"2026-01-02T03:04:05.000Z"`
	u := board(t)
	u.press("s")
	u.sees("No agent is at work on WEB-001")

	u.runs = `[{"id":"9","ticket":"WEB-001","agent":"gemini","status":"failed","state":"failed","error":"Codex is still at work"},
		{"id":"7","ticket":"WEB-001","agent":"codex","purpose":"refine","state":"working",` + at + `},
		{"id":"5","ticket":"WEB-002","agent":"codex","purpose":"refine","state":"waiting","ended_at":"2026-01-02T03:04:05.000Z",` + at + `},
		{"id":"4","ticket":"WEB-003","agent":"codex","purpose":"work","state":"finished","ended_at":"2026-01-02T03:04:05.000Z",` + at + `}]`
	u.press("r")
	u.sees("▶ refi", "? asks")
	u.misses("finished", "Gemini")
	u.press("enter")
	u.sees("Agent", "Codex was started to refine it", "working")
	u.press("esc", "s")
	u.sees("Stop Codex on WEB-001? (y/n)")
	u.press("n")
	assert.Empty(t, u.writes)
	u.press("s", "y")
	assert.Equal(t, []string{"POST /agent-runs/7/stop"}, u.writes)
	u.sees("Stopped Codex on WEB-001")
	u.misses("▶ refi")
	u.press("down", "s")
	u.sees("No agent is at work on WEB-002")
}
