package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MartinSimango/ticketer/internal/osfile"
)

// The settings' names, in JSON and in error messages.
const (
	FieldPort           = "port"
	FieldDatabasePath   = "database_path"
	FieldAllowedOrigins = "allowed_origins"
)

const (
	minPort = 1024
	maxPort = 65535
)

// Settings are the values a user can change. nil means not set.
type Settings struct {
	Port           *int      `json:"port,omitempty"`
	DatabasePath   *string   `json:"database_path,omitempty"`
	AllowedOrigins *[]string `json:"allowed_origins,omitempty"`
}

// Has reports whether the named field is set.
func (s Settings) Has(field string) bool {
	switch field {
	case FieldPort:
		return s.Port != nil
	case FieldDatabasePath:
		return s.DatabasePath != nil
	case FieldAllowedOrigins:
		return s.AllowedOrigins != nil
	}
	return false
}

// FieldError says what is wrong with one setting.
type FieldError struct{ Field, Message string }

// Normalize checks the values that are set, and returns them in the form they
// are stored in.
func (s Settings) Normalize() (Settings, []FieldError) {
	var invalid []FieldError
	if s.Port != nil && (*s.Port < minPort || *s.Port > maxPort) {
		invalid = append(invalid, FieldError{FieldPort,
			fmt.Sprintf("port must be a number between %d and %d, got %d", minPort, maxPort, *s.Port)})
	}
	if s.DatabasePath != nil {
		path, err := normalizeDatabasePath(*s.DatabasePath)
		if err != nil {
			invalid = append(invalid, FieldError{FieldDatabasePath, err.Error()})
		}
		s.DatabasePath = &path
	}
	if s.AllowedOrigins != nil {
		origins := make([]string, 0, len(*s.AllowedOrigins))
		for _, raw := range *s.AllowedOrigins {
			origin, err := normalizeOrigin(raw)
			if err != nil {
				invalid = append(invalid, FieldError{FieldAllowedOrigins, err.Error()})
				break
			}
			if !slices.Contains(origins, origin) {
				origins = append(origins, origin)
			}
		}
		s.AllowedOrigins = &origins
	}
	return s, invalid
}

// normalizeDatabasePath refuses tickets.db: it is the old app's, kept as a
// backup, and this daemon must never write to it. storage.Open refuses a renamed one.
func normalizeDatabasePath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", errors.New("database_path must be an absolute path to a file")
	}
	path = filepath.Clean(path)
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	}
	for _, p := range []string{path, target} {
		if strings.EqualFold(filepath.Base(p), "tickets.db") {
			return "", errors.New("database_path can't be tickets.db, the database of the old Ticketer app; choose another file name")
		}
	}
	return path, nil
}

// normalizeOrigin returns an origin the way browsers send it, so that it can
// be compared as text.
func normalizeOrigin(raw string) (string, error) {
	invalid := fmt.Errorf("allowed_origins must hold origins like http://localhost:5173, got %q", raw)
	u, err := url.Parse(strings.ToLower(strings.TrimSpace(raw)))
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return "", invalid
	}
	if u.Path == "/" {
		u.Path = ""
	}
	origin := u.Scheme + "://" + u.Host
	// Anything besides the scheme and host, such as a path, makes these differ.
	if u.String() != origin || strings.HasSuffix(u.Host, ":") {
		return "", invalid
	}
	for _, c := range u.Host {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && !strings.ContainsRune("-._:[]", c) {
			return "", invalid // a wildcard, or a name browsers send in punycode
		}
	}
	if u.Scheme == "http" {
		origin = strings.TrimSuffix(origin, ":80")
	}
	if u.Scheme == "https" {
		origin = strings.TrimSuffix(origin, ":443")
	}
	return origin, nil
}

// settingsPath isn't <data dir>/settings.json: that one is the old app's.
func (c Config) settingsPath() string { return filepath.Join(c.DataDir, "config", "settings.json") }

// ReadSettings reads and checks the settings file. A missing file has no
// settings.
func (c Config) ReadSettings() (Settings, error) {
	path := c.settingsPath()
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("reading the settings: %w", err)
	}
	defer func() { _ = f.Close() }()

	var s Settings
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields() // a typo shouldn't be ignored
	err = dec.Decode(&s)
	if err == nil {
		if _, end := dec.Token(); !errors.Is(end, io.EOF) {
			err = errors.New("there is text after the settings")
		}
	}
	if err != nil {
		reason := "is not valid JSON"
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) || strings.HasPrefix(err.Error(), "json: unknown field") {
			reason = "is not valid"
		}
		return Settings{}, &SettingsFileError{Path: path, Reason: reason + ": " + err.Error()}
	}
	s, invalid := s.Normalize()
	if len(invalid) > 0 {
		return Settings{}, &SettingsFileError{Path: path, Reason: "is not valid: " + invalid[0].Message}
	}
	return s, nil
}

// SettingsFileError reports a settings file whose content is wrong.
type SettingsFileError struct{ Path, Reason string }

func (e *SettingsFileError) Error() string {
	return "the settings file " + osfile.Quote(e.Path) + " " + e.Reason + ". Correct it, or delete it to use the defaults"
}

// SaveSettings replaces the settings file.
func (c Config) SaveSettings(s Settings) error {
	if err := WriteJSON(c.settingsPath(), s); err != nil {
		return fmt.Errorf("saving the settings: %w", err)
	}
	return nil
}

// WriteJSON replaces a file that only the user may read. A crash leaves the
// old one or the new one, never part of one.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp") // mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
