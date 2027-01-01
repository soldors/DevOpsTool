package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/host"
)

func p27WaitFile(t *testing.T, src *fileTextSource, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s: stats=%+v err=%v", desc, src.stats(), src.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func p27WaitPage(t *testing.T, src *fileTextSource, row int) string {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		got := src.At(row).Text
		if got != filePlaceholder {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out page row %d: stats=%+v err=%v", row, src.stats(), src.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestP27FileSourceEmptyInvalidBinaryAndLongLine(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0600); err != nil {
		t.Fatal(err)
	}
	src, err := openFileTextSource(empty, nil)
	if err != nil || !src.Ready() || src.Len() != 0 {
		t.Fatalf("empty file ready=%v len=%d err=%v", src != nil && src.Ready(), src.Len(), err)
	}
	src.Close()
	if err := os.Remove(empty); err != nil {
		t.Fatalf("empty file handle not released: %v", err)
	}

	badUTF8 := filepath.Join(dir, "bad-utf8.txt")
	if err := os.WriteFile(badUTF8, append([]byte("ok "), 0xff, 'x'), 0600); err != nil {
		t.Fatal(err)
	}
	src, err = openFileTextSource(badUTF8, nil)
	if err != nil {
		t.Fatal(err)
	}
	p27WaitFile(t, src, func() bool { return src.Err() != nil }, "invalid UTF-8 error")
	if !errors.Is(src.Err(), errFileUTF8) || src.Len() != 0 {
		t.Fatalf("invalid UTF-8 err=%v len=%d", src.Err(), src.Len())
	}
	src.Close()
	if err := os.Remove(badUTF8); err != nil {
		t.Fatalf("bad UTF-8 handle not released: %v", err)
	}
	binary := filepath.Join(dir, "binary.dat")
	if err := os.WriteFile(binary, []byte("a\x00b\n"), 0600); err != nil {
		t.Fatal(err)
	}
	src, _ = openFileTextSource(binary, nil)
	p27WaitFile(t, src, func() bool { return src.Err() != nil }, "NUL error")
	if !errors.Is(src.Err(), errFileBinary) {
		t.Fatalf("NUL error=%v", src.Err())
	}
	src.Close()
	_ = os.Remove(binary)

	// A real file with ~10 pages and one real 512 KiB line; no fake huge data.
	longLine := strings.Repeat("中文-LONG-", (512<<10)/len("中文-LONG-"))
	var sb strings.Builder
	const rows = 640
	for i := 0; i < rows; i++ {
		if i == 5*filePageLines+17 {
			sb.WriteString(longLine)
		} else {
			fmt.Fprintf(&sb, "row-%04d %s", i, strings.Repeat("x", 1000))
		}
		sb.WriteByte('\n')
	}
	content := sb.String()
	path := filepath.Join(dir, "pages-and-long-line.txt")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	t.Logf("P27 file fixture: %d bytes, %d rows requested, actual lines=%d", info.Size(), rows, rows+1)
	var calls atomic.Int32
	src, err = openFileTextSource(path, func() { calls.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	p27WaitFile(t, src, func() bool { return src.Ready() || src.Err() != nil }, "index ready")
	if src.Err() != nil {
		t.Fatal(src.Err())
	}
	if src.Len() != rows+1 { // trailing newline creates one final empty logical line
		t.Fatalf("file line count=%d want %d", src.Len(), rows+1)
	}
	if got := p27WaitPage(t, src, 0); !strings.HasPrefix(got, "row-0000 ") {
		t.Fatalf("page0 at0=%q", got)
	}
	longRow := 5*filePageLines + 17
	if got := p27WaitPage(t, src, longRow); got != longLine {
		t.Fatalf("long line len=%d want=%d", len(got), len(longLine))
	}
	if got := p27WaitPage(t, src, rows); got != "" {
		t.Fatalf("trailing empty line=%q", got)
	}
	// Touch every page; cache count stays bounded and cached bytes do not grow
	// to the whole file.
	for page := 0; page < 10; page++ {
		row := page * filePageLines
		_ = p27WaitPage(t, src, row)
		st := src.stats()
		if st.CachedPages > fileMaxCached {
			t.Fatalf("page cache grew beyond cap: %+v", st)
		}
	}
	st := src.stats()
	if st.CachedPages > fileMaxCached || st.CachedBytes >= info.Size() || st.Ready == false {
		t.Fatalf("file cache/file size report: %+v file=%d", st, info.Size())
	}
	t.Logf("P27 file cache: pages=%d cached_bytes=%d file_bytes=%d callbacks=%d", st.CachedPages, st.CachedBytes, info.Size(), calls.Load())
	if calls.Load() == 0 {
		t.Fatal("page load did not invoke repaint callback")
	}
	src.Close()
	if err := os.Remove(path); err != nil {
		t.Fatalf("large file still locked after Close: %v", err)
	}

	// Truncation and in-place replacement while open must surface an error
	// instead of serving misaligned pages or stale bytes.
	for _, mode := range []string{"truncate", "replace"} {
		p := filepath.Join(dir, "changing-"+mode+".txt")
		body := strings.Repeat("line-content-0123456789\n", 400)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		s, err := openFileTextSource(p, nil)
		if err != nil {
			t.Fatal(err)
		}
		p27WaitFile(t, s, func() bool { return s.Ready() || s.Err() != nil }, "changing file index")
		_ = p27WaitPage(t, s, 0)
		if mode == "truncate" {
			if err := os.Truncate(p, 12); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.WriteFile(p, []byte("replacement\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		_ = s.At(filePageLines) // trigger next page load after change
		p27WaitFile(t, s, func() bool { return s.Err() != nil }, mode+" change detection")
		if !errors.Is(s.Err(), errFileChanged) {
			t.Fatalf("%s: err=%v want changed", mode, s.Err())
		}
		s.Close()
		if err := os.Remove(p); err != nil {
			t.Fatalf("%s file not removable after Close: %v", mode, err)
		}
	}
}

func p27HandleCounts() (gdi, user, handles uintptr) {
	user32 := syscall.NewLazyDLL("user32.dll")
	getGUI := user32.NewProc("GetGuiResources")
	g, _, _ := getGUI.Call(^uintptr(0), 0)
	u, _, _ := getGUI.Call(^uintptr(0), 1)
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	getHandles := kernel32.NewProc("GetProcessHandleCount")
	getCurrent := kernel32.NewProc("GetCurrentProcess")
	var count uint32
	ph, _, _ := getCurrent.Call()
	_, _, _ = getHandles.Call(ph, uintptr(unsafe.Pointer(&count)))
	return g, u, uintptr(count)
}

func TestP27FileThirtyRoundCloseCancelAndReopen(t *testing.T) {
	dir := t.TempDir()
	round := func(i int) error {
		p := filepath.Join(dir, fmt.Sprintf("round-%02d.txt", i))
		body := strings.Repeat(fmt.Sprintf("round-%02d payload 中文\n", i), 2000)
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			return err
		}
		s, err := openFileTextSource(p, nil)
		if err != nil {
			return err
		}
		if i%3 == 0 {
			s.Close() // cancel while indexing/loading is in flight
		} else {
			deadline := time.Now().Add(5 * time.Second)
			for !s.Ready() && s.Err() == nil {
				if time.Now().After(deadline) {
					s.Close()
					return errors.New("file index timeout")
				}
				time.Sleep(2 * time.Millisecond)
			}
			_ = p27WaitPage(t, s, 0)
			s.Close()
		}
		if !s.Closed() {
			return errors.New("file source still open")
		}
		return os.Remove(p) // open handles on Windows would fail this
	}
	for i := 0; i < 10; i++ {
		if err := round(i); err != nil {
			t.Fatal(err)
		}
	}
	baseG, baseU, baseH := p27HandleCounts()
	for i := 10; i < 40; i++ {
		if err := round(i); err != nil {
			t.Fatalf("round %d: %v", i-10, err)
		}
	}
	g, u, h := p27HandleCounts()
	t.Logf("P27 30 file rounds handles: GDI %d->%d USER %d->%d process_handles %d->%d", baseG, g, baseU, u, baseH, h)
	if g > baseG || u > baseU {
		t.Fatalf("GDI/USER grew: GDI %d->%d USER %d->%d", baseG, g, baseU, u)
	}
	// Process handle count also includes Go runtime worker threads; log it as
	// a diagnostic while the strict file-handle check is os.Remove succeeding
	// immediately after every Close (and GDI/USER <= baseline).
	t.Logf("process handle diagnostics include Go runtime threads: %d -> %d", baseH, h)
}

func TestP27ExampleOpenFileButtonOnDemand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "explicit.txt")
	body := "第一行本地文件\n第二行按需读取\n" + strings.Repeat("padding line\n", 200)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	err := host.Run(func(a *host.App) error {
		w, d, err := openDemoWindow(a, false)
		if err != nil {
			return err
		}
		chosen := 0
		d.choose = func(o host.FileDialog) (string, bool, error) {
			chosen++
			if o.Title == "" || len(o.Filters) == 0 {
				return "", false, errors.New("missing dialog options")
			}
			return path, true, nil
		}
		var step func()
		step = func() {
			if d.file == nil {
				t.Fatal("file source not installed")
			}
			if d.file.Ready() {
				// Draw once to trigger on-demand page loading, then wait for callback.
				_ = w.Snapshot()
				if d.file.stats().CachedPages > 0 {
					if !d.tv.WrapEnabled() {
						t.Fatal("file rows must wrap without loading offscreen pages")
					}
					if !strings.Contains(d.fileName, "explicit.txt") {
						t.Errorf("file name=%q", d.fileName)
					}
					d.Activate(w, idOpenFile, cmdOpenFile) // close local file
					if d.file != nil || chosen != 1 || d.tv.WrapEnabled() {
						t.Errorf("close button failed file=%v chosen=%d", d.file, chosen)
					}
					if err := os.Remove(path); err != nil {
						t.Errorf("explicit file still locked after close: %v", err)
					}
					w.Close()
					return
				}
			} else if err := d.file.Err(); err != nil {
				t.Fatalf("file open error: %v", err)
			}
			time.AfterFunc(10*time.Millisecond, func() { _ = w.Post(step) })
		}
		if !w.Post(func() {
			d.Activate(w, idOpenFile, cmdOpenFile)
			if chosen != 1 {
				t.Errorf("file dialog not invoked once: %d", chosen)
			}
			step()
		}) {
			return errors.New("could not post file open step")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP27FilePageUTF8Boundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.txt")
	data := strings.Repeat("x\n", filePageLines) + strings.Repeat("a", fileReadChunk-filePageLines*2-1) + "中文"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := openFileTextSource(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p27WaitFile(t, s, func() bool { return s.Ready() || s.Err() != nil }, "UTF-8 page")
	if got := p27WaitPage(t, s, 0); got != "x" {
		t.Fatalf("first page %q error %v", got, s.Err())
	}
	if !strings.HasSuffix(p27WaitPage(t, s, filePageLines), "中文") {
		t.Fatal("next page lost characters")
	}
}

func TestP27FileOwnerClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "owner.log")
	if err := os.WriteFile(path, []byte("only local fixtures"), 0600); err != nil {
		t.Fatal(err)
	}
	var src *fileTextSource
	err := host.Run(func(a *host.App) error {
		w, d, err := openDemoWindow(a, false)
		if err != nil {
			return err
		}
		if err := d.openLocalText(w, path); err != nil {
			return err
		}
		src = d.file
		w.Close()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if src == nil {
		t.Fatal("no file")
	}
	p27WaitFile(t, src, src.Closed, "window release")
	src.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

func openFileTextSource(path string, onChange func()) (*fileTextSource, error) {
	s := newFileSource(path, onChange)
	if err := s.open(); err != nil {
		s.Close()
		return nil, err
	}
	s.wg.Add(1)
	go s.run()
	return s, nil
}

func TestP27FileLimitsAndQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long.txt")
	line := strings.Repeat("a", filePageTarget)
	if err := os.WriteFile(path, []byte(strings.Repeat(line+"\n", 10)), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := openFileTextSource(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p27WaitFile(t, s, func() bool { return s.Ready() || s.Err() != nil }, "byte pages")
	s.setDrawing(true)
	for row := 0; row < 10; row++ {
		s.At(row)
	}
	s.setDrawing(false)
	if st := s.stats(); st.CachedPages+st.Pending != 1 {
		t.Fatalf("placeholder rows scheduled extra reads: %+v", st)
	}
	for row := 0; row < 10; row++ {
		s.At(row)
	}
	if s.stats().Pending > fileMaxCached+1 {
		t.Fatal("unbounded page requests")
	}
	for row := 0; row < 10; row++ {
		if p27WaitPage(t, s, row) != line {
			t.Fatalf("row %d not preserved", row)
		}
		if s.stats().CachedBytes > fileCacheLimit {
			t.Fatal("cache over byte budget")
		}
	}
	s.Close()
	if err := os.WriteFile(path, []byte(strings.Repeat("b", fileLineLimit+1)), 0600); err != nil {
		t.Fatal(err)
	}
	s, err = openFileTextSource(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p27WaitFile(t, s, func() bool { return s.stats().IndexDone }, "oversize line")
	if !errors.Is(s.Err(), errFileLine) || s.Len() != 0 {
		t.Fatalf("unbounded line accepted: %v", s.Err())
	}
}
