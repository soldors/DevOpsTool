package httpsvc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestTransferV040Multipart(t *testing.T) {
	dir := t.TempDir()
	data := map[string][]byte{"first.bin": {0, 1, 255, 13, 10}, "second.bin": bytes.Repeat([]byte{0xff, 0x80, 0x0a, 0}, 20000)}
	var files []UploadFile
	for _, name := range []string{"first.bin", "second.bin"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data[name], 0600); err != nil {
			t.Fatal(err)
		}
		files = append(files, UploadFile{Field: "f", Path: path})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			http.Error(w, "multipart", 400)
			return
		}
		defer r.MultipartForm.RemoveAll()
		if r.FormValue("label") != "demo" || r.FormValue("expr") != "a=b" {
			t.Errorf("unexpected text fields %v", r.MultipartForm.Value)
		}
		parts := r.MultipartForm.File["f"]
		if len(parts) != len(files) {
			t.Errorf("got %d files", len(parts))
		}
		seen := map[string]bool{}
		for _, part := range parts {
			file, err := part.Open()
			if err != nil {
				t.Error(err)
				return
			}
			b, err := io.ReadAll(file)
			file.Close()
			want, ok := data[part.Filename]
			if err != nil || !ok || seen[part.Filename] || !bytes.Equal(b, want) {
				t.Errorf("invalid file %q (%d bytes): %v", part.Filename, len(b), err)
			}
			seen[part.Filename] = true
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, svc := fixture(t)
	var sent atomic.Int64
	ctx := WithTransfer(context.Background(), Transfer{Files: files, Progress: func(direction string, done, total int64) {
		if direction == "upload" {
			sent.Store(done)
		}
	}})
	req := frozen("POST", srv.URL)
	req.Body = "label=demo\nexpr=a=b"
	_, resp, err := svc.Send(ctx, req, nil, 0)
	if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("upload failed: %v", err)
	}
	if n := sent.Load(); n < int64(len(data["first.bin"])+len(data["second.bin"])) {
		t.Fatalf("upload progress: %d", n)
	}
}

func TestTransferV040Download(t *testing.T) {
	data := bytes.Repeat([]byte{0, 0xff, 0x80, 0x0a}, core.PreviewByteLimit/4+4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	_, svc := fixture(t)
	t.Run("full binary beyond preview", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "payload.bin")
		var received atomic.Int64
		ctx := WithTransfer(context.Background(), Transfer{DownloadPath: path, Progress: func(direction string, done, total int64) {
			if direction == "download" {
				received.Store(done)
			}
		}})
		_, resp, err := svc.Send(ctx, frozen("GET", srv.URL), nil, 0)
		if err != nil || resp == nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("download failed: %v", err)
		}
		b, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(b, data) {
			t.Fatalf("saved %d of %d bytes: %v", len(b), len(data), err)
		}
		if n := received.Load(); n != int64(len(data)) {
			t.Fatalf("download progress: %d", n)
		}
	})
	t.Run("existing destination", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "keep.bin")
		if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		ctx := WithTransfer(context.Background(), Transfer{DownloadPath: path})
		if _, _, err := svc.Send(ctx, frozen("GET", srv.URL), nil, 0); err == nil {
			t.Fatal("expected destination conflict")
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
			t.Fatalf("destination replaced: %v", err)
		}
	})
	t.Run("not found", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "missing.bin")
		ctx := WithTransfer(context.Background(), Transfer{DownloadPath: path})
		_, resp, err := svc.Send(ctx, frozen("GET", srv.URL+"/missing"), nil, 0)
		if err == nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
			t.Fatal("missing HTTP failure")
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("404 saved to disk: %v", err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatalf("unexpected leftovers %v: %v", files, err)
		}
	})
}

func TestTransferV040CancelDownload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4194304")
		_, _ = w.Write(make([]byte, 2<<20))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer srv.Close()
	_, svc := fixture(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "keep.bin")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var once sync.Once
	ctx = WithTransfer(ctx, Transfer{DownloadPath: path, Progress: func(direction string, done, total int64) {
		if direction == "download" && done > 0 {
			once.Do(func() {
				// A second application creates the destination while the download is active.
				if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
					t.Error(err)
				}
				cancel()
			})
		}
	}})
	if _, _, err := svc.Send(ctx, frozen("GET", srv.URL), nil, 0); err == nil {
		t.Fatal("canceled download succeeded")
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("progress did not trigger cancellation: %v", ctx.Err())
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatalf("concurrent destination changed: %v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected leftovers %v: %v", files, err)
	}
}

func TestTransferV040MaskedJSON(t *testing.T) {
	if v := scrubAPIPreview("{\"order\":9007199254740993,\"ok\":true}", map[string]string{"id": "9007199254740993"}); v != "{\"order\":\"******\",\"ok\":true}" {
		t.Fatal(v)
	}
}
