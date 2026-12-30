//go:build unit

package link

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows/registry"
)

// environment makes a registry key that stands in for the user's environment,
// which no test may touch.
func environment(t *testing.T) (string, registry.Key) {
	t.Helper()
	name := fmt.Sprintf(`Software\ticketer-test-%d`, os.Getpid())
	k, existed, err := registry.CreateKey(registry.CURRENT_USER, name, registry.ALL_ACCESS)
	require.NoError(t, err)
	require.False(t, existed)
	t.Cleanup(func() {
		_ = k.Close()
		assert.NoError(t, registry.DeleteKey(registry.CURRENT_USER, name))
	})
	return name, k
}

func program(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(append(parts, "ticketer.exe")...)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, nil, 0o755))
	path, err := filepath.EvalSymlinks(path) // the temporary directory can have a short name
	require.NoError(t, err)
	return path
}

func TestInstall_KeepsThePath(t *testing.T) {
	exe := program(t, t.TempDir(), "Tick et")
	dir := filepath.Dir(exe)
	t.Setenv("TICKETER_TEST_DIR", filepath.Dir(dir))
	long := strings.Repeat(`C:\a long path\;`, 400) // what setx cuts off at 1024

	for name, tc := range map[string]struct {
		path, want string
		expands    bool
	}{
		"some":            {path: `C:\a;C:\b`, want: `C:\a;C:\b;` + dir},
		"with variables":  {path: `%USERPROFILE%\bin;C:\b;`, want: `%USERPROFILE%\bin;C:\b;` + dir, expands: true},
		"strange":         {path: `;;"C:\x;y";C:\a\;;`, want: `;;"C:\x;y";C:\a\;;` + dir},
		"long":            {path: long, want: long + dir, expands: true},
		"has it":          {path: `C:\a;` + dir + `;C:\b`, want: `C:\a;` + dir + `;C:\b`},
		"in another way":  {path: strings.ToUpper(dir) + `\;C:\b`, want: strings.ToUpper(dir) + `\;C:\b`},
		"with a variable": {path: `%TICKETER_TEST_DIR%\Tick et;C:\b`, want: `%TICKETER_TEST_DIR%\Tick et;C:\b`, expands: true},
	} {
		t.Run(name, func(t *testing.T) {
			key, k := environment(t)
			kind := uint32(registry.SZ)
			set := k.SetStringValue
			if tc.expands {
				kind, set = registry.EXPAND_SZ, k.SetExpandStringValue
			}
			require.NoError(t, set("Path", tc.path))
			for range 2 { // the second time changes nothing
				r, err := install(key, exe, `C:\Windows`)
				require.NoError(t, err)
				assert.Equal(t, &Result{Path: exe, Target: exe, OnPath: true, Message: r.Message}, r)
				assert.Contains(t, r.Message, dir+" is on your PATH. Open a new terminal")
				got, gotKind, err := k.GetStringValue("Path")
				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
				assert.Equal(t, kind, gotKind)
			}
		})
	}
}

func TestInstall_WithoutAPath(t *testing.T) {
	key, k := environment(t)
	exe := program(t, t.TempDir())
	_, err := install(key, exe, `C:\Windows;`+filepath.Dir(exe))
	require.NoError(t, err)
	_, _, err = k.GetStringValue("Path")
	assert.ErrorIs(t, err, registry.ErrNotExist, "the system's PATH has it")

	_, err = install(key, exe, `C:\Windows`)
	require.NoError(t, err)
	got, _, err := k.GetStringValue("Path")
	require.NoError(t, err)
	assert.Equal(t, filepath.Dir(exe), got)
}

func TestInstall_RefusesWhatWouldBreakThePath(t *testing.T) {
	key, k := environment(t)
	unchanged := func(want string) {
		t.Helper()
		got, _, err := k.GetStringValue("Path")
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	require.NoError(t, k.SetExpandStringValue("Path", `C:\a`))
	_, err := install(key, program(t, t.TempDir(), "a;b"), "")
	assert.ErrorContains(t, err, "semicolon")
	_, err = install(key, program(t, t.TempDir(), "%a%"), "")
	assert.ErrorContains(t, err, "percent sign")
	unchanged(`C:\a`)

	full := strings.Repeat("x", maxPath-10)
	require.NoError(t, k.SetStringValue("Path", full))
	_, err = install(key, program(t, t.TempDir()), "")
	assert.ErrorContains(t, err, "too long")
	unchanged(full)

	require.NoError(t, k.DeleteValue("Path"))
	require.NoError(t, k.SetBinaryValue("Path", []byte("mine")))
	_, err = install(key, program(t, t.TempDir()), "")
	assert.ErrorIs(t, err, registry.ErrUnexpectedType)
	got, _, err := k.GetBinaryValue("Path")
	require.NoError(t, err)
	assert.Equal(t, "mine", string(got))

	_, err = Install(program(t, t.TempDir()), `C:\bin`, "")
	assert.ErrorContains(t, err, "--dir can't be used")
}

func TestInstall_SaysWhatHidesIt(t *testing.T) {
	key, _ := environment(t)
	exe, other := program(t, t.TempDir()), program(t, t.TempDir())
	r, err := install(key, exe, filepath.Dir(other))
	require.NoError(t, err)
	assert.Equal(t, other, r.HiddenBy)
	assert.Contains(t, r.Message, other)
	r, err = install(key, exe, filepath.Dir(exe)+";"+filepath.Dir(other))
	require.NoError(t, err)
	assert.Empty(t, r.HiddenBy)
}

func TestLoginPath(t *testing.T) {
	path := LoginPath(t.Context())
	assert.Contains(t, strings.ToLower(path), `\system32;`)
	assert.NotContains(t, path, "%SystemRoot%")
}

func TestRemove(t *testing.T) {
	exe := program(t, t.TempDir(), "Tick et")
	dir := filepath.Dir(exe)
	t.Setenv("TICKETER_TEST_DIR", filepath.Dir(dir))
	junk := `;;"C:\x;y";C:\a\;%NOT_SET%\b;`

	for name, tc := range map[string]struct {
		path, want string
		expands    bool
	}{
		"last":            {path: `C:\a;C:\b;` + dir, want: `C:\a;C:\b`},
		"first":           {path: dir + `;C:\a;`, want: `C:\a;`},
		"alone":           {path: dir, want: ``, expands: true},
		"several times":   {path: strings.ToUpper(dir) + `\;C:\a;"` + dir + `"`, want: `C:\a`},
		"with a variable": {path: `%USERPROFILE%\bin;%TICKETER_TEST_DIR%\Tick et;C:\b`, want: `%USERPROFILE%\bin;C:\b`, expands: true},
		"among junk":      {path: junk + dir + junk, want: junk + junk[1:], expands: true},
		"not there":       {path: junk + dir + `2;` + filepath.Dir(dir) + `;` + dir + `\bin`, want: junk + dir + `2;` + filepath.Dir(dir) + `;` + dir + `\bin`},
		"a plain value":   {path: `%TICKETER_TEST_DIR%\Tick et`, want: `%TICKETER_TEST_DIR%\Tick et`},
	} {
		t.Run(name, func(t *testing.T) {
			key, k := environment(t)
			kind := uint32(registry.SZ)
			if tc.expands {
				kind = registry.EXPAND_SZ
			}
			require.NoError(t, set(k, tc.path, kind))
			removed := tc.path != tc.want
			for range 2 { // the second time changes nothing
				r, err := remove(key, exe)
				require.NoError(t, err)
				assert.Equal(t, &Removal{Path: dir, Removed: removed, Message: r.Message}, r)
				got, gotKind, err := k.GetStringValue("Path")
				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
				assert.Equal(t, kind, gotKind)
				removed = false
			}
		})
	}
}

func TestRemove_WithoutAPath(t *testing.T) {
	key, k := environment(t)
	exe := program(t, t.TempDir())
	for _, key := range []string{key, key + "-missing"} {
		r, err := remove(key, exe)
		require.NoError(t, err)
		assert.False(t, r.Removed)
		assert.Contains(t, r.Message, "nothing was changed")
	}
	_, _, err := k.GetStringValue("Path")
	assert.ErrorIs(t, err, registry.ErrNotExist)
	require.NoError(t, k.SetBinaryValue("Path", []byte("mine")))
	_, err = remove(key, exe)
	assert.ErrorIs(t, err, registry.ErrUnexpectedType)

	_, err = Remove(exe, `C:\bin`)
	assert.ErrorContains(t, err, "--dir can't be used")
}
