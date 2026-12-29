//go:build unit

package safetext_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/internal/safetext"
)

func TestSafetext(t *testing.T) {
	const s = "\x1b[2Ja\r\nb\tc\u009b1m\u202e\u2028é漢👨‍👩‍👧\x7f"
	assert.Equal(t, "[2Ja b c1mé漢👨‍👩‍👧", safetext.Line(s))
	assert.Equal(t, "[2Ja\nb\tc1mé漢👨‍👩‍👧", safetext.Text(s))
	assert.Equal(t, `"\u001b\u009b\u202eé"`, safetext.JSON("\"\x1b\u009b\u202eé\""))
}
