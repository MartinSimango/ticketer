//go:generate go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.30.0 generate -f ../../db/sqlc.yaml

// Package storage keeps the daemon's data in SQLite. It runs the generated
// queries, alone or in transactions, and the operations that take several.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/pressly/goose/v3"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	migrations "github.com/MartinSimango/ticketer/db/migrations"
	"github.com/MartinSimango/ticketer/internal/db"
)

// Store is the database. Its embedded Queries each run on their own; use Tx
// for work that must succeed or fail together.
type Store struct {
	*Queries
	sql *sql.DB
}

// Queries runs queries, on the database or in a transaction.
type Queries struct {
	*db.Queries
}

// Open opens the database at path, creating it if needed, and brings its
// schema up to date.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := checkOurs(ctx, path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating the data directory: %w", err)
	}
	// Create the file ourselves, so only the user can read it. SQLite gives
	// its WAL files the same permissions.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	_ = f.Close()

	dsn := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{
		"_pragma": {
			"busy_timeout(10000)", // first, so it covers switching to WAL
			"journal_mode(WAL)",
			"foreign_keys(1)",
		},
		// Take the write lock when a transaction starts: one that reads
		// first and writes later could otherwise fail with "database is
		// locked" however long the timeout.
		"_txlock": {"immediate"},
	}.Encode()}
	conn, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	if err := migrate(ctx, conn); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("updating the database schema of %s: %w", path, err)
	}
	return &Store{Queries: &Queries{db.New(conn)}, sql: conn}, nil
}

// checkOurs refuses a file that isn't this daemon's database, such as the
// TypeScript app's under another name, before anything is written to it.
func checkOurs(ctx context.Context, path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening the database: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory", path)
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(10000)"}
	conn, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return fmt.Errorf("opening the database: %w", err)
	}
	defer func() { _ = conn.Close() }()
	var tables, ours int
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*), COUNT(CASE name WHEN 'goose_db_version' THEN 1 END) FROM sqlite_master WHERE type = 'table'",
	).Scan(&tables, &ours); err != nil {
		return fmt.Errorf("reading the database %s: %w", path, err)
	}
	if tables > 0 && ours == 0 {
		return fmt.Errorf("%s is the database of the old Ticketer app or of another program", path)
	}
	return nil
}

func migrate(ctx context.Context, conn *sql.DB) error {
	p, err := NewMigrator(conn)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

// NewMigrator returns a goose provider over the embedded migrations.
func NewMigrator(conn *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectSQLite3, conn, migrations.FS)
}

// Close closes the database.
func (s *Store) Close() error { return s.sql.Close() }

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error {
	var n int
	return s.sql.QueryRowContext(ctx, "SELECT COUNT(*) FROM counters").Scan(&n)
}

// Tx runs fn in a write transaction: it commits if fn returns nil, and rolls
// back otherwise. Inside fn, use only the queries it is given.
func (s *Store) Tx(ctx context.Context, fn func(*Queries) error) error {
	return s.tx(ctx, nil, fn)
}

// ReadTx runs fn in a read-only transaction, so all its reads see the same
// state. It doesn't block writers.
func (s *Store) ReadTx(ctx context.Context, fn func(*Queries) error) error {
	return s.tx(ctx, &sql.TxOptions{ReadOnly: true}, fn)
}

func (s *Store) tx(ctx context.Context, opts *sql.TxOptions, fn func(*Queries) error) error {
	tx, err := s.sql.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after a commit
	if err := fn(&Queries{db.New(tx)}); err != nil {
		return err
	}
	return tx.Commit()
}

// IsNotFound reports whether a query found no row.
func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// IsDuplicate reports whether a write broke a uniqueness rule.
func IsDuplicate(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) &&
		(e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || e.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
}

// timeFormat is what the TypeScript app wrote (Date.toISOString).
const timeFormat = "2006-01-02T15:04:05.000Z"

// Now is the current time as the database stores it.
func Now() string { return FormatTime(time.Now()) }

// FormatTime is t as the database stores it.
func FormatTime(t time.Time) string { return t.UTC().Format(timeFormat) }
