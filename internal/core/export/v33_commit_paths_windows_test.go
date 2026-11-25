//go:build windows

package export

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

func TestV33C3516CommitPaths(t *testing.T) {
	t.Run("C3516", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "locked.csv")
		before := c5WriteOldTarget(t, path)
		reader := v33OpenWindowsReader(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
		defer reader.Close()
		service := NewService(core.NewDispatcher())
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("locked target error = %v", err)
		}
		opened, readErr := io.ReadAll(reader)
		if readErr != nil || !bytes.Equal(opened, before) {
			t.Fatalf("locked reader = %q, err=%v", opened, readErr)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3517", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "shared.csv")
		before := c5WriteOldTarget(t, path)
		reader := v33OpenWindowsReader(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
		defer reader.Close()
		service, events := c9NewService()
		id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatalf("shared reader export: %v", err)
		}
		service.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("shared reader terminal = %+v", event)
		}
		opened, readErr := io.ReadAll(reader)
		if readErr != nil || !bytes.Equal(opened, before) {
			t.Fatalf("shared reader = %q, err=%v", opened, readErr)
		}
		data := c9ReadFile(t, path)
		v33AssertRecords(t, data, [][]string{{"value"}, {"new"}})
		if bytes.Equal(data, before) {
			t.Fatal("shared reader target retained old bytes")
		}
		c5AssertNoPart(t, dir)
	})
	t.Run("C3518", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "readonly-dir.csv")
		before := c5WriteOldTarget(t, path)
		service := NewService(core.NewDispatcher())
		service.createTemp = func(string, string) (*os.File, error) {
			return nil, os.ErrPermission
		}
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("read-only directory error = %v", err)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3519", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "appeared.csv")
		service, events := c9NewService()
		replace := service.replaceFile
		service.replaceFile = func(from, to string) error {
			if err := os.WriteFile(to, []byte("late-old-target"), 0o600); err != nil {
				return err
			}
			return replace(from, to)
		}
		id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatalf("late target export: %v", err)
		}
		service.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("late target terminal = %+v", event)
		}
		data := c9ReadFile(t, path)
		v33AssertRecords(t, data, [][]string{{"value"}, {"new"}})
		if bytes.Equal(data, []byte("late-old-target")) {
			t.Fatal("late target was not replaced completely")
		}
		c5AssertNoPart(t, dir)
	})
	t.Run("C3520", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "retry.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		replace := service.replaceFile
		attempts := 0
		service.replaceFile = func(from, to string) error {
			attempts++
			if attempts == 1 {
				return errors.New("inject: temporary commit denial")
			}
			return replace(from, to)
		}
		request := Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true}
		if _, err := service.StartSync(context.Background(), request); !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("first commit error = %v", err)
		}
		failed := c9Terminal(t, events, c2OnlyTerminalID(t, events))
		if failed.State != "failed" || failed.Err.Op != "export.rename" {
			t.Fatalf("first commit terminal = %+v", failed)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
		id, err := service.StartSync(context.Background(), request)
		if err != nil {
			t.Fatalf("retry commit: %v", err)
		}
		service.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("retry terminal = %+v", event)
		}
		v33AssertRecords(t, c9ReadFile(t, path), [][]string{{"value"}, {"new"}})
		if attempts != 2 {
			t.Fatalf("commit attempts = %d, want 2", attempts)
		}
		c5AssertNoPart(t, dir)
	})
}

func v33OpenWindowsReader(t *testing.T, path string, share uint32) *os.File {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(handle), path)
}
