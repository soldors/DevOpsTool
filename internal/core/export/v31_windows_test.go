//go:build windows

package export

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

func TestV31C31WindowsFS(t *testing.T) {
	t.Run("C3261", func(t *testing.T) { testV31C3261(t) })
	t.Run("C3262", func(t *testing.T) { testV31C3262(t) })
	t.Run("C3263", func(t *testing.T) { testV31C3263(t) })
	t.Run("C3264", func(t *testing.T) { testV31C3264(t) })
	t.Run("C3265", func(t *testing.T) { testV31C3265(t) })
}

func testV31C3261(t *testing.T) {
	path := filepath.Join(t.TempDir(), "first.csv")
	snapshot := snap([][]string{{"new", "1"}, {"second", "2"}}, core.Column{Name: "value"}, core.Column{Name: "n"})
	data, outcome := v31ExportSync(t, Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
	immediate, err := os.ReadFile(path)
	if err != nil || string(immediate) != string(data) {
		t.Fatalf("immediate read = %q, err=%v", immediate, err)
	}
	if outcome.RowsWritten != 2 || sha256.Sum256(immediate) != sha256.Sum256(data) {
		t.Fatalf("first commit outcome/hash mismatch: %+v", outcome)
	}
	t.Logf("new_path=true immediate_read=complete rows=2 bytes=%d sha256=%x", len(data), sha256.Sum256(data))
}

func testV31C3262(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared-delete.csv")
	old := []byte("old complete bytes")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	reader := v31WindowsOpen(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	defer reader.Close()
	snapshot := snap([][]string{{"new"}}, core.Column{Name: "value"})
	data, _ := v31ExportSync(t, Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
	oldHandleData, err := io.ReadAll(reader)
	if err != nil || string(oldHandleData) != string(old) {
		t.Fatalf("old handle = %q, err=%v", oldHandleData, err)
	}
	current, err := os.ReadFile(path)
	if err != nil || string(current) != string(data) {
		t.Fatalf("current path = %q, err=%v", current, err)
	}
	t.Logf("share_delete=true old_handle=old_bytes current_path=new_csv old_sha=%x new_sha=%x", sha256.Sum256(old), sha256.Sum256(current))
}

func testV31C3263(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new-reader.csv")
	snapshot := snap([][]string{{"a"}, {"b"}, {"c"}}, core.Column{Name: "value"})
	data, _ := v31ExportSync(t, Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
	first := v31WindowsOpen(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	defer first.Close()
	second := v31WindowsOpen(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	defer second.Close()
	firstData, firstErr := io.ReadAll(first)
	secondData, secondErr := io.ReadAll(second)
	if firstErr != nil || secondErr != nil || string(firstData) != string(data) || string(secondData) != string(data) {
		t.Fatalf("new readers incomplete: first=%q/%v second=%q/%v", firstData, firstErr, secondData, secondErr)
	}
	t.Logf("new_readers=2 complete=true sha256=%x bytes=%d", sha256.Sum256(firstData), len(firstData))
}

func testV31C3264(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "exclusive.csv")
	old := []byte("old exclusive bytes")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	reader := v31WindowsOpen(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
	defer reader.Close()
	service := NewService(core.NewDispatcher())
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("exclusive target error = %v, want storage", err)
	}
	current, readErr := os.ReadFile(path)
	if readErr != nil || string(current) != string(old) {
		t.Fatalf("exclusive target changed = %q, err=%v", current, readErr)
	}
	c5AssertNoPart(t, dir)
	t.Logf("exclusive_target=true export_error=storage old_file=unchanged temp_residue=0")
}

func testV31C3265(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "denied.csv")
	old := []byte("old denied bytes")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	username := os.Getenv("USERNAME")
	if username == "" {
		t.Skip("USERNAME unavailable for temporary-directory ACL test")
	}
	deny := exec.Command("icacls", dir, "/deny", username+":(W)")
	if output, err := deny.CombinedOutput(); err != nil {
		t.Skipf("temporary ACL deny unavailable: %v: %s", err, output)
	}
	restored := false
	restore := func() {
		if restored {
			return
		}
		command := exec.Command("icacls", dir, "/reset", "/T", "/C")
		if output, err := command.CombinedOutput(); err != nil {
			t.Errorf("restore temporary ACL: %v: %s", err, output)
		}
		restored = true
	}
	t.Cleanup(restore)
	service := NewService(core.NewDispatcher())
	_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
	service.Close()
	restore()
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("denied parent error = %v, want storage", err)
	}
	current, readErr := os.ReadFile(path)
	if readErr != nil || string(current) != string(old) {
		t.Fatalf("denied parent target changed = %q, err=%v", current, readErr)
	}
	c5AssertNoPart(t, dir)
	t.Logf("parent_acl_deny_write=true error_kind=storage old_file=unchanged temp_residue=0")
}

func v31WindowsOpen(t *testing.T, path string, share uint32) *os.File {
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

func v31WindowsHash(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
