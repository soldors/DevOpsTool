package export

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"opstool/internal/core"
)

func TestNight30C43WindowsReplaceWithReader(t *testing.T) {
	for _, tc := range []struct {
		name  string
		share uint32
	}{
		{"shared delete", windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE},
		{"locked destination", windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "结果.csv")
			const old = "old complete bytes"
			if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
			name, err := windows.UTF16PtrFromString(path)
			if err != nil {
				t.Fatal(err)
			}
			handle, err := windows.CreateFile(name, windows.GENERIC_READ, tc.share, nil,
				windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
			if err != nil {
				t.Fatal(err)
			}
			reader := os.NewFile(uintptr(handle), path)
			defer reader.Close()

			svc := NewService(core.NewDispatcher())
			defer svc.Close()
			snapshot := snap([][]string{{"new"}}, core.Column{Name: "value"})
			_, exportErr := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
			opened, err := io.ReadAll(reader)
			if err != nil || string(opened) != old {
				t.Fatalf("open reader bytes = %q, err = %v", opened, err)
			}
			current, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			c5AssertNoPart(t, dir)
			major, _, _ := windows.RtlGetNtVersionNumbers()
			if tc.share&windows.FILE_SHARE_DELETE == 0 || major < 10 {
				if exportErr == nil || string(current) != old {
					t.Fatalf("locked file: export error = %v, current bytes = %q", exportErr, current)
				}
				return
			}
			if exportErr != nil || string(current) != "\xef\xbb\xbfvalue\r\nnew\r\n" {
				t.Fatalf("shared read: export error = %v, current bytes = %q", exportErr, current)
			}
		})
	}
}
