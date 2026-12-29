//go:build unit

package main

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVersion(t *testing.T) {
	for name, tt := range map[string]struct {
		injected, module string
		noInfo           bool
		want             string
	}{
		"release":           {injected: "1.2.3", module: "v9.9.9", want: "1.2.3"},
		"go install":        {module: "v1.2.3", want: "1.2.3"},
		"unknown to Go":     {module: "(devel)", want: "dev"},
		"without a version": {want: "dev"},
		"without the info":  {noInfo: true, want: "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			read := func() (*debug.BuildInfo, bool) {
				return &debug.BuildInfo{Main: debug.Module{Version: tt.module}}, !tt.noInfo
			}
			assert.Equal(t, tt.want, version(tt.injected, read))
		})
	}
}
