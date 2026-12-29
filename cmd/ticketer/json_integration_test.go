//go:build integration

package main_test

import (
	"encoding/json"
	"net"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What the desktop app reads.
func TestDaemon_JSON(t *testing.T) {
	i := newInstance(t)
	run := func(command string) (int, map[string]any) {
		t.Helper()
		code, out := i.run("daemon", command, "--json")
		var v map[string]any
		require.NoError(t, json.Unmarshal([]byte(out), &v), out)
		return code, v
	}
	log := filepath.Join(i.dir, "logs", "ticketer.log")

	code, v := run("status")
	assert.Equal(t, 4, code)
	assert.Equal(t, map[string]any{
		"state": "stopped", "at_login": false, "data_dir": i.dir, "log_path": log,
		"cli_version": "v9.9.9-test", "temporary": true,
	}, v)

	code, v = run("start")
	assert.Zero(t, code)
	pid := v["pid"]
	assert.EqualValues(t, i.pid(), pid)
	assert.Equal(t, "running", v["state"])
	assert.Equal(t, i.base(), v["url"])
	assert.Equal(t, "v9.9.9-test", v["version"])
	assert.NotEmpty(t, v["started_at"])
	_, same := run("status")
	assert.Equal(t, v, same)

	code, v = run("restart")
	assert.Zero(t, code)
	assert.NotEqual(t, pid, v["pid"])

	i.must("daemon", "stop")
	l, err := net.Listen("tcp", i.base()[len("http://"):])
	require.NoError(t, err)
	defer l.Close()
	code, v = run("start")
	assert.Equal(t, 1, code)
	assert.Contains(t, v["message"], "the daemon didn't start: another program is using "+l.Addr().String())
	assert.Contains(t, v["message"], "\nLog: "+log)
}

// The link would break when the test's directory goes.
func TestLink_RefusesTemporaryExecutables(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bin")
	code, out := newInstance(t).run("link", "--dir", bin, "--json")
	assert.Equal(t, 1, code)
	var v map[string]string
	require.NoError(t, json.Unmarshal([]byte(out), &v), out)
	assert.Contains(t, v["message"], "a temporary file, or on a disk image")
	assert.NoDirExists(t, bin)
}
