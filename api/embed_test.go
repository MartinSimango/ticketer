//go:build unit

package api_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/MartinSimango/ticketer/api"
)

func TestVersioned(t *testing.T) {
	source := strings.Split(string(api.Spec), "\n")
	for _, version := range []string{"1.0.0", "2.0", "1.2.3-4-gfb066d4-dirty", "dev", `"`} {
		b := api.Versioned(version)

		var spec struct{ Info map[string]any }
		require.NoError(t, yaml.Unmarshal(b, &spec))
		assert.Equal(t, version, spec.Info["version"])

		lines, changed := strings.Split(string(b), "\n"), 0
		require.Len(t, lines, len(source))
		for i := range lines {
			if lines[i] != source[i] {
				changed++
			}
		}
		assert.Equal(t, 1, changed, "only the version may change")
	}
	assert.Contains(t, string(api.Spec), "\n  version: 0.0.0\n", "the source keeps its placeholder")
}
