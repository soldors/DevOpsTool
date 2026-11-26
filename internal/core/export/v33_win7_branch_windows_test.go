//go:build windows

package export

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

func TestV33C3531Win7Branch(t *testing.T) {
	t.Run("C3531", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "extended.csv")
		c5WriteOldTarget(t, path)
		service, events := c9NewService()
		service.replaceFile = func(from, to string) error {
			return replaceTargetWith(from, to, func(handle windows.Handle, class uint32, info *byte, size uint32) error {
				if class != windows.FileRenameInfoEx || info == nil || size == 0 {
					t.Fatalf("extended rename payload class=%d info=%p size=%d", class, info, size)
				}
				return windows.SetFileInformationByHandle(handle, class, info, size)
			}, func(string, string) error {
				return errors.New("unexpected legacy fallback")
			})
		}
		id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"extended"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatalf("extended rename: %v", err)
		}
		service.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("extended terminal = %+v", event)
		}
		v33AssertRecords(t, c9ReadFile(t, path), [][]string{{"value"}, {"extended"}})
		c5AssertNoPart(t, dir)
	})
	t.Run("C3532", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "fallback.csv")
		c5WriteOldTarget(t, path)
		service, events := c9NewService()
		service.replaceFile = func(from, to string) error {
			return replaceTargetWith(from, to, func(windows.Handle, uint32, *byte, uint32) error {
				return windows.ERROR_NOT_SUPPORTED
			}, os.Rename)
		}
		id, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"fallback"}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			t.Fatalf("legacy fallback: %v", err)
		}
		service.Close()
		if event := c9Terminal(t, events, id); event.State != "succeeded" {
			t.Fatalf("fallback terminal = %+v", event)
		}
		v33AssertRecords(t, c9ReadFile(t, path), [][]string{{"value"}, {"fallback"}})
		c5AssertNoPart(t, dir)
	})
	t.Run("C3533", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "denied.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		fallbackCalls := 0
		service.replaceFile = func(from, to string) error {
			return replaceTargetWith(from, to, func(windows.Handle, uint32, *byte, uint32) error {
				return windows.ERROR_ACCESS_DENIED
			}, func(string, string) error {
				fallbackCalls++
				return os.Rename("unused", "unused")
			})
		}
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrStorage) || fallbackCalls != 0 {
			t.Fatalf("extended denial error=%v fallbackCalls=%d", err, fallbackCalls)
		}
		event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
		if event.State != "failed" || event.Err.Op != "export.rename" {
			t.Fatalf("extended denial terminal = %+v", event)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
	t.Run("C3534", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "fallback-denied.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		service.replaceFile = func(from, to string) error {
			return replaceTargetWith(from, to, func(windows.Handle, uint32, *byte, uint32) error {
				return windows.ERROR_INVALID_FUNCTION
			}, func(string, string) error {
				return errors.New("inject: legacy fallback failed")
			})
		}
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("fallback failure error = %v", err)
		}
		event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
		if event.State != "failed" || event.Err.Op != "export.rename" {
			t.Fatalf("fallback failure terminal = %+v", event)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
	})
}
