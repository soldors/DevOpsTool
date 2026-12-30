package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/soldors/winui/host"
)

// persistence_windows.go — application-owned versioned JSON persistence for the
// workspace example. Framework never writes files or registry: only this example
// serializes to an explicit caller-supplied path. Only window geometry, logical
// keys, active page and version are persisted — never credentials, edit text or
// business data.

const (
	workspaceStateVersion  = 1
	workspacePageCount     = 2
	maxWorkspaceStateBytes = 64 * 1024 // 64 KiB hard limit for file read and write
	workspaceTempPattern   = ".workspace-state-*.tmp"
	mainWindowKey          = "main-window"
	secondaryWindowKey     = "secondary-window"
)

// Test seams (never modified outside tests) to deterministically exercise
// write/rename failure cleanup and old-file preservation.
var (
	renameWorkspaceFile    = os.Rename
	writeWorkspaceTempFile = func(f *os.File, data []byte) error {
		_, err := f.Write(data)
		return err
	}
)

type workspaceFileState struct {
	Version    int                         `json:"version"`
	ActivePage int                         `json:"activePage"`
	Windows    map[string]host.WindowState `json:"windows"`
}

func defaultWorkspaceState() workspaceFileState {
	return workspaceFileState{Version: workspaceStateVersion, ActivePage: 0, Windows: make(map[string]host.WindowState)}
}

func validateWorkspaceFileState(st workspaceFileState) error {
	if st.Version != workspaceStateVersion {
		return fmt.Errorf("unsupported workspace state version %d", st.Version)
	}
	if st.ActivePage < 0 || st.ActivePage >= workspacePageCount {
		return fmt.Errorf("invalid active page %d", st.ActivePage)
	}
	if st.Windows == nil {
		return errors.New("windows map is nil")
	}
	for key, ws := range st.Windows {
		if key == "" || len(key) > 128 {
			return fmt.Errorf("invalid window map key %q", key)
		}
		if ws.Key != key {
			return fmt.Errorf("window entry key %q does not match map key %q", ws.Key, key)
		}
		if err := ws.Validate(); err != nil {
			return fmt.Errorf("window %q invalid state: %w", key, err)
		}
	}
	return nil
}

// loadWorkspaceState reads at most maxWorkspaceStateBytes bytes, rejects trailing
// data, unknown fields, truncation, unknown versions and invalid fields.
func loadWorkspaceState(path string) (workspaceFileState, error) {
	if path == "" {
		return workspaceFileState{}, errors.New("explicit state path required")
	}
	f, err := os.Open(path)
	if err != nil {
		return workspaceFileState{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxWorkspaceStateBytes+1))
	if err != nil {
		return workspaceFileState{}, err
	}
	if len(data) > maxWorkspaceStateBytes {
		return workspaceFileState{}, fmt.Errorf("state file exceeds %d byte limit", maxWorkspaceStateBytes)
	}

	var st workspaceFileState
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&st); err != nil {
		return workspaceFileState{}, fmt.Errorf("decode workspace JSON: %w", err)
	}
	// Reject any trailing JSON value or non-whitespace garbage after first object.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return workspaceFileState{}, errors.New("trailing data after workspace JSON object")
	}
	if err := validateWorkspaceFileState(st); err != nil {
		return workspaceFileState{}, err
	}
	return st, nil
}

// loadOrDefaultWorkspaceState returns validated file state or safe defaults.
// Caller always gets a usable state and never crashes on corrupt/unknown files.
func loadOrDefaultWorkspaceState(path string) (workspaceFileState, bool) {
	if path == "" {
		return defaultWorkspaceState(), false
	}
	st, err := loadWorkspaceState(path)
	if err != nil {
		return defaultWorkspaceState(), false
	}
	return st, true
}

// saveWorkspaceState validates and marshals st under size limit, writes a temp
// file in the SAME directory as target, fsyncs and atomically replaces target
// via os.Rename (Windows MoveFileEx MOVEFILE_REPLACE_EXISTING). Any failure
// before rename removes the temp file and leaves an existing old file intact.
func saveWorkspaceState(path string, st workspaceFileState) error {
	if path == "" {
		return errors.New("explicit state path required")
	}
	if err := validateWorkspaceFileState(st); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxWorkspaceStateBytes {
		return fmt.Errorf("serialized state exceeds %d byte limit", maxWorkspaceStateBytes)
	}
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("state directory unavailable: %s", dir)
	}

	tmp, err := os.CreateTemp(dir, workspaceTempPattern)
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		_ = tmp.Close()
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()

	if err := writeWorkspaceTempFile(tmp, data); err != nil {
		return fmt.Errorf("write temp state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temp state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state: %w", err)
	}
	if err := renameWorkspaceFile(tmpName, path); err != nil {
		return fmt.Errorf("replace state file: %w", err)
	}
	committed = true
	return nil
}
