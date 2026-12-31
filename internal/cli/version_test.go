//go:build unit

package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
)

// noDaemon gives the commands a data directory of their own, and a home
// without a LaunchAgent.
func noDaemon(t *testing.T) (dataDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(serverEnv, "")
	dataDir = filepath.Join(home, "data")
	t.Setenv("TICKETER_DATA_DIR", dataDir)
	return dataDir
}

// fakeDaemon makes this process look like a daemon. Don't stop it: that would
// stop the tests.
func fakeDaemon(t *testing.T, version string, answers bool) (address string) {
	t.Helper()
	dir := noDaemon(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !answers {
			<-release
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"service": daemon.Service, "status": "ok", "pid": os.Getpid(), "version": version, "started_at": time.Now(),
		})
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	lock, err := daemon.Acquire(config.Config{DataDir: dir, Port: port}, daemon.CommandServe, version)
	require.NoError(t, err)
	t.Cleanup(func() { _ = lock.Release() })
	return srv.URL
}

const (
	hintRestart = "\nThe daemon runs another version than this command. To change that: ticketer daemon restart\n"
	hintUpgrade = "\nThis command (0.7.0) is older than the daemon. To upgrade it: " + upgradeURL + "\n"
)

// asVersion runs a command of another version than "test".
func asVersion(version string, args ...string) result {
	var out, errOut strings.Builder
	a := &app{version: version, in: strings.NewReader(""), out: &out, errOut: &errOut}
	return result{a.run(args), out.String(), errOut.String()}
}

func TestVersion_Local(t *testing.T) {
	for daemonVersion, hint := range map[string]string{
		"0.7.0": "", "0.6.0": hintRestart, "0.7.0-2-gabc": hintRestart, "dev": hintRestart, "0.10.0": hintUpgrade,
	} {
		t.Run(daemonVersion, func(t *testing.T) {
			at := fakeDaemon(t, daemonVersion, true)
			r := asVersion("0.7.0", "version")
			assert.Equal(t, result{0, fmt.Sprintf("Command:  0.7.0\nDaemon:   %s, at %s (pid %d)\n%s", daemonVersion, at, os.Getpid(), hint), ""}, r)

			r = asVersion("0.7.0", "version", "--json")
			assert.Equal(t, result{0, fmt.Sprintf(`{"cli_version":"0.7.0","daemon":{"state":"running","url":"%s","pid":%d,"version":"%s"}}`+"\n", at, os.Getpid(), daemonVersion), ""}, r)

			r = asVersion("0.7.0", "daemon", "start")
			assert.Equal(t, result{0, fmt.Sprintf("Ticketer is already running at %s (pid %d)\n%s", at, os.Getpid(), hint), ""}, r)

			r = asVersion("0.7.0", "daemon", "status")
			assert.Zero(t, r.code)
			_, after, _ := strings.Cut(r.out, "\nLog: ")
			_, after, _ = strings.Cut(after, "\n")
			assert.Equal(t, hint, after)
		})
	}
}

func TestVersion_WithoutAnAnswer(t *testing.T) {
	at := fakeDaemon(t, "0.6.0", false)
	began := time.Now()
	r := asVersion("0.7.0", "version")
	assert.Less(t, time.Since(began), 5*time.Second)
	assert.Equal(t, result{0, fmt.Sprintf("Command:  0.7.0\nDaemon:   0.6.0, not answering at %s (pid %d)\n%s", at, os.Getpid(), hintRestart), ""}, r)

	r = asVersion("0.7.0", "version", "--server", at)
	assert.Equal(t, result{0, "Command:  0.7.0\nDaemon:   not answering at " + at + "\n", ""}, r)

	noDaemon(t)
	assert.Equal(t, result{0, "Command:  0.7.0\nDaemon:   not running\n", ""}, asVersion("0.7.0", "version"))
	assert.Equal(t, result{0, `{"cli_version":"0.7.0","daemon":{"state":"stopped"}}` + "\n", ""}, asVersion("0.7.0", "version", "--json"))
}

// The hint is about the local daemon, so there is none for a chosen server.
func TestVersion_ChosenServer(t *testing.T) {
	at := fakeDaemon(t, "0.6.0\x1b[2J", true)
	noDaemon(t)
	want := result{0, fmt.Sprintf("Command:  0.7.0\nDaemon:   0.6.0%s, at %s (pid %d)\n", cleanLine("\x1b[2J"), at, os.Getpid()), ""}
	assert.NotContains(t, want.out, "\x1b")
	assert.Equal(t, want, asVersion("0.7.0", "version", "--server", at))
	t.Setenv(serverEnv, at)
	assert.Equal(t, want, asVersion("0.7.0", "version"))

	r := asVersion("0.7.0", "version", "--server", "nonsense")
	assert.Equal(t, exitUsage, r.code)
	assert.Contains(t, r.errOut, "--server: the address must be like")
}

func TestVersion_Flag(t *testing.T) {
	assert.Equal(t, result{0, "test\n", ""}, onTerminal("", "--version"))
	assert.Equal(t, exitUsage, onTerminal("", "-v").code)
}

func TestVersionHint_AnotherCopyStartsAtLogin(t *testing.T) {
	var out strings.Builder
	s := daemon.Status{Daemon: &daemon.Instance{Version: "0.6.0"}, Installed: true, OtherProgram: true}
	(&app{version: "0.7.0"}).versionHint(&out, s)
	assert.Contains(t, out.String(), "ticketer daemon install")
	assert.NotContains(t, out.String(), "restart")
}

func TestOlder(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"0.6.0", "0.7.0", true}, {"v0.6.0", "0.6.1", true}, {"0.9.9", "0.10.0", true}, {"0.10.0", "1.0.0-rc.1", true},
		{"0.7.0", "0.7.0", false}, {"0.7.0", "0.6.9", false}, {"0.7.0", "0.7.0-2-gabc", false},
		{"dev", "0.7.0", false}, {"0.7.0", "dev", false}, {"", "", false},
	} {
		assert.Equal(t, tc.want, older(tc.a, tc.b), "%s < %s", tc.a, tc.b)
	}
}
