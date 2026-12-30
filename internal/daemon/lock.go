package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/osfile"
)

// The commands that write to the database, for Acquire.
const (
	CommandServe  = "serve"
	CommandImport = "import"
	commandMove   = "move" // no real command, see MoveData
)

// Files in the data directory.
const (
	lockFile      = "ticketer.lock" // held by the process that uses the directory
	stateFile     = "daemon.json"   // describes that process
	lifecycleFile = "lifecycle.lock"
)

// pollInterval is how often to look at something that is about to change.
const pollInterval = 20 * time.Millisecond

// lockPatience covers a holder that is just exiting.
const lockPatience = 250 * time.Millisecond

// Instance is a process that holds the lock.
type Instance struct {
	Command   string    `json:"command"`
	PID       int       `json:"pid"`
	URL       string    `json:"url,omitempty"` // of the API, for serve
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
}

func (i Instance) is(other *Instance) bool {
	return other != nil && i.PID == other.PID && i.StartedAt.Equal(other.StartedAt)
}

// InUseError reports that another process holds the lock.
type InUseError struct {
	What   string    // the data directory or the database
	Holder *Instance // nil if unknown
}

func (e *InUseError) Error() string {
	switch {
	case e.Holder == nil:
		return e.What + " is in use by another Ticketer process"
	case e.Holder.Command == CommandServe:
		return fmt.Sprintf(`Ticketer is already running at %s (pid %d) with %s. "ticketer daemon stop" stops it`,
			e.Holder.URL, e.Holder.PID, e.What)
	}
	return fmt.Sprintf(`%s is in use by "ticketer %s" (pid %d)`, e.What, e.Holder.Command, e.Holder.PID)
}

// Lock makes this process the only one that uses a data directory and a
// database. The OS releases it if the process dies.
type Lock struct {
	instance Instance
	files    []*os.File // in the order to release them
	stops    stopRequests
}

// Acquire takes the lock for cfg's data directory and database. Take it before
// opening the database for writing. It fails with *InUseError if another
// process has either.
func Acquire(cfg config.Config, command, version string) (_ *Lock, err error) {
	l := &Lock{instance: Instance{
		Command: command, PID: os.Getpid(), Version: version, StartedAt: time.Now().UTC(),
	}}
	if command == CommandServe {
		l.instance.URL = cfg.URL()
	}
	defer func() {
		if err != nil {
			_ = l.Release()
		}
	}()

	busy, err := l.take(filepath.Join(cfg.DataDir, lockFile))
	if err != nil {
		return nil, fmt.Errorf("locking the data directory: %w", err)
	}
	if busy {
		holder, _ := Current(cfg.DataDir)
		return nil, &InUseError{What: "the data directory " + cfg.DataDir, Holder: holder}
	}

	// The settings can point two data directories at one database.
	database, err := resolve(cfg.DatabasePath())
	if err != nil {
		return nil, fmt.Errorf("locking the database: %w", err)
	}
	if busy, err = l.take(database + "-lock"); err != nil {
		return nil, fmt.Errorf("locking the database: %w", err)
	}
	if busy {
		return nil, &InUseError{What: "the database " + cfg.DatabasePath()}
	}

	// Before anyone can find out about this process.
	if l.stops, err = listenForStop(l.instance); err != nil {
		return nil, err
	}
	if err := l.publish(filepath.Join(cfg.DataDir, stateFile)); err != nil {
		return nil, fmt.Errorf("writing the daemon's state: %w", err)
	}
	return l, nil
}

// Instance describes this process.
func (l *Lock) Instance() Instance { return l.instance }

// Context returns one that ends when parent does, or when a stop is requested
// in another way than with a signal; see Instance.RequestStop. Call cancel
// before Release.
func (l *Lock) Context(parent context.Context) (context.Context, context.CancelFunc) {
	return l.stops.context(parent)
}

// Release gives up the lock. The files stay: deleting a lock file would let
// two processes lock different files with the same name.
func (l *Lock) Release() error {
	var err error
	for _, f := range l.files {
		err = errors.Join(err, f.Close())
	}
	l.files = nil
	err = errors.Join(err, l.stops.Close())
	l.stops = stopRequests{}
	return err
}

func (l *Lock) take(path string) (busy bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	for deadline := time.Now().Add(lockPatience); ; time.Sleep(pollInterval) {
		locked, err := flock(f, true)
		if locked {
			l.files = append(l.files, f)
			return false, nil
		}
		if err != nil || time.Now().After(deadline) {
			_ = f.Close()
			return err == nil, err
		}
	}
}

// publish writes the state file for Current. It is a new file every time,
// locked before it gets its name: whoever finds it locked knows that the
// process that wrote it is alive, and that the pid in it isn't a leftover.
func (l *Lock) publish(path string) error {
	f, err := osfile.Open(path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	l.files = append(l.files, f)
	if err := json.NewEncoder(f).Encode(l.instance); err != nil {
		return err
	}
	if locked, err := flock(f, true); err != nil || !locked {
		return errors.Join(err, errors.New("can't lock "+path+".tmp"))
	}
	return osfile.Rename(path+".tmp", path)
}

// Current returns the process that holds the lock on dataDir, or nil. It
// changes nothing, and can be called at any time.
func Current(dataDir string) (*Instance, error) {
	f, err := osfile.Open(filepath.Join(dataDir, stateFile), os.O_RDONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the daemon's state: %w", err)
	}
	defer func() { _ = f.Close() }()
	free, err := flock(f, false)
	if err != nil {
		return nil, fmt.Errorf("checking the daemon's lock: %w", err)
	}
	if free {
		return nil, nil // left by a process that is gone
	}
	var i Instance
	if err := json.NewDecoder(f).Decode(&i); err != nil {
		return nil, fmt.Errorf("reading the daemon's state in %s: %w", f.Name(), err)
	}
	if i.PID <= 1 { // kill gives these, and negative ones, other meanings
		return nil, fmt.Errorf("the daemon's state in %s has the pid %d", f.Name(), i.PID)
	}
	return &i, nil
}

// resolve follows symbolic links, so that one database has one lock. The file
// itself may not exist yet.
func resolve(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return resolved, err
	}
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("%s is a symbolic link to a file that doesn't exist", path)
	}
	return path, nil // a link in its directory doesn't matter to flock
}
