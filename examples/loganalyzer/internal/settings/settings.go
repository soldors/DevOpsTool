// Package settings stores three non-sensitive preferences: theme, page size
// and default match-case. It never stores file paths, log content or queries.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	Version        = 1
	MinPageSize    = 20
	MaxPageSize    = 500
	DefaultPage    = 100
	maxConfigBytes = 64 << 10
)

var ErrInvalid = errors.New("settings: invalid configuration")

// Settings is the complete persisted configuration.
type Settings struct {
	Version   int    `json:"version"`
	Theme     string `json:"theme"`
	PageSize  int    `json:"pageSize"`
	MatchCase bool   `json:"matchCase"`
}

// Defaults returns the clean first-run configuration.
func Defaults() Settings {
	return Settings{Version: Version, Theme: "light", PageSize: DefaultPage, MatchCase: false}
}

func (s Settings) Dark() bool { return s.Theme == "dark" }

// Validate checks all fields and rejects unknown versions, themes and page
// sizes outside the documented range.
func (s Settings) Validate() error {
	if s.Version != Version {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalid, s.Version)
	}
	if s.Theme != "light" && s.Theme != "dark" {
		return fmt.Errorf("%w: theme must be light or dark", ErrInvalid)
	}
	if s.PageSize < MinPageSize || s.PageSize > MaxPageSize {
		return fmt.Errorf("%w: pageSize %d outside %d..%d", ErrInvalid, s.PageSize, MinPageSize, MaxPageSize)
	}
	return nil
}

// Load reads path. A missing file returns Defaults and nil. Corrupt JSON,
// unknown fields, trailing data, unsupported versions and out-of-range values
// return Defaults together with an error wrapping ErrInvalid (or the I/O
// error). Callers can therefore always start with safe defaults.
func Load(path string) (Settings, error) {
	if path == "" {
		return Defaults(), fmt.Errorf("%w: empty settings path", ErrInvalid)
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Defaults(), nil
		}
		return Defaults(), err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Defaults(), err
	}
	if !info.Mode().IsRegular() {
		return Defaults(), fmt.Errorf("%w: settings is not a regular file", ErrInvalid)
	}
	if info.Size() > maxConfigBytes {
		return Defaults(), fmt.Errorf("%w: settings file too large", ErrInvalid)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return Defaults(), err
	}
	if len(data) > maxConfigBytes {
		return Defaults(), fmt.Errorf("%w: settings file too large", ErrInvalid)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var s Settings
	if err := dec.Decode(&s); err != nil {
		return Defaults(), fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Defaults(), fmt.Errorf("%w: trailing data", ErrInvalid)
	}
	if err := s.Validate(); err != nil {
		return Defaults(), err
	}
	return s, nil
}

// Save validates s and atomically writes path through a 0600 temporary file in
// the same directory. Existing content is preserved if validation, write,
// sync, close or rename fails; temporary files are always cleaned up.
func Save(path string, s Settings) error {
	if path == "" {
		return fmt.Errorf("%w: empty settings path", ErrInvalid)
	}
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		closed = true
		return err
	}
	closed = true
	info, err := os.Stat(tmpName)
	if err != nil {
		return err
	}
	if info.Size() != int64(len(data)) {
		return fmt.Errorf("settings: short write")
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true
	return nil
}
