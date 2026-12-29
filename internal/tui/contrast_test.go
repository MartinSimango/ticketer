//go:build unit

package tui

import (
	"math"

	"charm.land/lipgloss/v2"
)

// contrast is the contrast ratio of two colours as WCAG defines it.
func contrast(a, b string) float64 {
	luminance := func(hex string) float64 {
		r, g, b, _ := lipgloss.Color(hex).RGBA()
		linear := func(v uint32) float64 {
			c := float64(v) / 0xffff
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}
