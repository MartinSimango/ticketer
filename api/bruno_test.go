//go:build unit

package api_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/MartinSimango/ticketer/api"
)

var (
	bruRequest = regexp.MustCompile(`(?m)^(get|post|put|patch|delete) \{\n  url: \{\{baseUrl\}\}([^?\s]*)`)
	pathParam  = regexp.MustCompile(`\\\{[^}]+\\\}`)
)

// TestBrunoMatchesSpec checks that every operation in the spec has a Bruno
// request, and that every Bruno request is an operation in the spec.
func TestBrunoMatchesSpec(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]yaml.Node
	}
	require.NoError(t, yaml.Unmarshal(api.Spec, &spec))

	type request struct{ method, url, file string }
	var requests []request
	require.NoError(t, filepath.WalkDir("bruno", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".bru" {
			return err
		}
		b, err := os.ReadFile(path)
		if m := bruRequest.FindStringSubmatch(string(b)); m != nil {
			requests = append(requests, request{m[1], m[2], path})
		}
		return err
	}))
	require.NotEmpty(t, requests)

	// Literal paths before those with parameters: /columns/order is not a
	// column's slug.
	operationOf := func(r request) string {
		if _, ok := spec.Paths[r.url][r.method]; ok {
			return r.method + " " + r.url
		}
		for path, ops := range spec.Paths {
			if _, ok := ops[r.method]; !ok {
				continue
			}
			pattern := pathParam.ReplaceAllString(regexp.QuoteMeta(path), `[^/]+`)
			if regexp.MustCompile("^" + pattern + "$").MatchString(r.url) {
				return r.method + " " + path
			}
		}
		return ""
	}
	covered := map[string]bool{}
	for _, r := range requests {
		op := operationOf(r)
		assert.NotEmpty(t, op, "%s requests %s %s, which isn't in the spec", r.file, r.method, r.url)
		covered[op] = true
	}
	for path, ops := range spec.Paths {
		for method := range ops {
			if strings.Contains("get post put patch delete", method) {
				assert.True(t, covered[method+" "+path], "no Bruno request for %s %s", method, path)
			}
		}
	}
}
