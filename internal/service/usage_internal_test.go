//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func TestWindowStart(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	at := func(s string) time.Time {
		out, err := time.ParseInLocation("2006-01-02 15:04", s, berlin)
		require.NoError(t, err)
		return out
	}
	for now, want := range map[string][2]string{
		"2027-01-31 23:59": {"2027-01-30 23:00", "2026-12-31 23:00"},
		"2027-02-01 00:00": {"2027-01-31 23:00", "2027-01-31 23:00"},
		"2027-03-28 12:00": {"2027-03-27 23:00", "2027-02-28 23:00"}, // summer time begins
		"2027-03-29 12:00": {"2027-03-28 22:00", "2027-02-28 23:00"},
	} {
		got := [2]string{}
		for i, window := range []api.UsageWindowWindow{api.UsageDay, api.UsageMonth} {
			got[i] = windowStart(window, at(now)).UTC().Format("2006-01-02 15:04")
		}
		assert.Equal(t, want, got, now)
	}
}
