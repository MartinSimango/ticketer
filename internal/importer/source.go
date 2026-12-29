package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/MartinSimango/ticketer/internal/db"
)

// DefaultSource is the database the old app uses, found as lib/settings.ts
// finds it: TICKETER_DB, else dbPath in dataDir's settings.json, else
// tickets.db in dataDir.
func DefaultSource(dataDir string) (string, error) {
	path := os.Getenv("TICKETER_DB")
	if path == "" {
		path = filepath.Join(dataDir, "tickets.db")
		var settings struct {
			DBPath string `json:"dbPath"`
		}
		// Like the old app, ignore a file that is missing or broken.
		if raw, err := os.ReadFile(filepath.Join(dataDir, "settings.json")); err == nil &&
			json.Unmarshal(raw, &settings) == nil && strings.TrimSpace(settings.DBPath) != "" {
			path = settings.DBPath
		}
	}
	return filepath.Abs(path)
}

// source is the content of the old database.
type source struct {
	projects []db.Project
	tickets  []oldTicket
}

type oldTicket struct {
	db.Ticket // without ColumnID, and Number and Position until check
	status    string
	labels    string // separated by commas
	position  any    // the old app didn't check that it was a whole number
}

// readSource reads the old database without changing it.
func readSource(ctx context.Context, path string) (*source, error) {
	// SQLite's own message for a missing file is obscure.
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	src, err := querySource(ctx, path)
	if err == nil || !needsCopy(path, err) {
		return src, err
	}

	dir, err := os.MkdirTemp("", "ticketer-import")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tmp := filepath.Join(dir, "tickets.db")
	if err := copyDatabase(path, tmp); err != nil {
		return nil, err
	}
	return querySource(ctx, tmp)
}

// needsCopy reports whether err is SQLite failing to read a database in WAL
// mode because it can't create the -shm file, in a directory that can't be
// written. Without that file no process has the database open, so it is safe
// to copy.
func needsCopy(path string, err error) bool {
	var e *sqlite.Error
	if !errors.As(err, &e) || (e.Code() != sqlite3.SQLITE_READONLY_DIRECTORY && e.Code()&0xff != sqlite3.SQLITE_CANTOPEN) {
		return false
	}
	_, statErr := os.Stat(path + "-shm")
	return errors.Is(statErr, fs.ErrNotExist)
}

func copyDatabase(from, to string) error {
	from, err := filepath.EvalSymlinks(from) // the WAL is next to the real file
	if err != nil {
		return err
	}
	if err := copyFile(from, to); err != nil {
		return err
	}
	if err := copyFile(from+"-wal", to+"-wal"); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// openReadOnly opens a database that other processes may be using.
//
// With mode=ro SQLite reads the WAL but never writes to it or to the database
// file. In particular, closing doesn't checkpoint (move the WAL into the
// database file), as the last connection normally does. It does use the -shm
// file, which is how it stops the others from checkpointing under it.
func openReadOnly(path string) (*sql.DB, error) {
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{
		"mode":    {"ro"},
		"_pragma": {"busy_timeout(10000)"},
	}.Encode()}
	return sql.Open("sqlite", dsn.String())
}

func querySource(ctx context.Context, path string) (*source, error) {
	conn, err := openReadOnly(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	// One transaction, so the projects and tickets are of the same moment.
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var src source
	// The old schema allows an id to be NULL.
	err = query(ctx, tx, "SELECT coalesce(id, ''), key, name, created_at FROM projects ORDER BY created_at, id",
		func(scan func(...any) error) error {
			var p db.Project
			err := scan(&p.ID, &p.Key, &p.Name, &p.CreatedAt)
			src.projects = append(src.projects, p)
			return err
		})
	if err != nil {
		return nil, fmt.Errorf("reading projects: %w", err)
	}
	err = query(ctx, tx, `SELECT coalesce(id, ''), project_id, title, description, type, status, priority, assignee,
		labels, position, created_at, updated_at FROM tickets ORDER BY project_id, id`,
		func(scan func(...any) error) error {
			var t oldTicket
			err := scan(&t.ID, &t.ProjectID, &t.Title, &t.Description, &t.Type, &t.status, &t.Priority, &t.Assignee,
				&t.labels, &t.position, &t.CreatedAt, &t.UpdatedAt)
			src.tickets = append(src.tickets, t)
			return err
		})
	if err != nil {
		return nil, fmt.Errorf("reading tickets: %w", err)
	}
	return &src, nil
}

func query(ctx context.Context, tx *sql.Tx, q string, row func(scan func(...any) error) error) error {
	rows, err := tx.QueryContext(ctx, q)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := row(rows.Scan); err != nil {
			return err
		}
	}
	return rows.Err()
}
