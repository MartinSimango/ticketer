package daemon

import (
	"os"
	"path/filepath"

	"github.com/MartinSimango/ticketer/internal/config"
)

// MoveData moves the data of Ticketer 0.1 to ~/.ticketer, if it is still where
// that version had it. Call it before config.Load in a process that is about to
// use the database. It fails with *InUseError while another process does.
func MoveData() error {
	agent, err := systemAgent()
	if err != nil {
		return err
	}
	return moveData(agent)
}

func moveData(agent *launchAgent) error {
	old, err := config.Unmoved()
	if err != nil || old == "" {
		return err
	}
	lock, err := Acquire(config.Config{DataDir: old}, commandMove, "")
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	if err := config.MoveData(); err != nil {
		return err
	}
	if dir, err := config.DataDir(); err == nil && dir != old {
		agent.moveStderr(old, dir)
	}
	return nil
}

// moveStderr makes the LaunchAgent write to the new directory. If that fails
// it goes on writing to the old one, whose logs directory is kept for this:
// launchd can't start a job that has nowhere to write.
func (a *launchAgent) moveStderr(old, dir string) {
	if a == nil {
		return
	}
	j, err := a.read()
	if err != nil || j == nil || j.stderr != stderrPath(old) {
		return
	}
	j.stderr = stderrPath(dir)
	if os.MkdirAll(filepath.Dir(j.stderr), 0o700) == nil {
		_ = os.WriteFile(a.path(), writePlist(a.label, *j), 0o644)
	}
}

// followData moves the data if necessary, and makes m use the directory where it
// is now. Another process may have moved it since m was made: "ticketer mcp"
// runs for days. It reports whether the directory changed.
func (m *Manager) followData() (bool, error) {
	old, err := config.OldDataDir()
	if err != nil || m.dataDir != old {
		return false, nil // without a home directory there was nothing to move
	}
	if err := moveData(m.agent); err != nil {
		return false, err
	}
	dir, err := config.DataDir()
	if err != nil || dir == m.dataDir {
		return false, err
	}
	m.dataDir = dir
	return true, nil
}
