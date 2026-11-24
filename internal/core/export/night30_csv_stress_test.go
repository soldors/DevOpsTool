package export

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestNight30C40EmptyFirstRecords(t *testing.T) {
	cases := []struct {
		name    string
		rows    [][]string
		columns []core.Column
		header  bool
		project []int
		raw     string
		records int
	}{
		{"single_empty_header", [][]string{{""}}, []core.Column{{Name: "v"}}, true, nil, "v\r\n\r\n", 1},
		{"single_empty_no_header", [][]string{{""}}, []core.Column{{Name: "v"}}, false, nil, "\r\n", 0},
		{"multi_empty", [][]string{{"", ""}}, []core.Column{{Name: "a"}, {Name: "b"}}, false, nil, ",\r\n", 1},
		{"empty_projection", [][]string{{"x"}}, []core.Column{{Name: "v"}}, true, []int{}, "\r\n\r\n", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "empty.csv")
			svc := NewService(core.NewDispatcher())
			if _, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap(tc.rows, tc.columns...), Columns: tc.project, IncludeHeader: tc.header}); err != nil {
				t.Fatal(err)
			}
			svc.Close()
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(data[3:]); got != tc.raw {
				t.Fatalf("raw bytes = %q, want %q", got, tc.raw)
			}
			records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if len(records) != tc.records {
				t.Fatalf("standard reader records = %d, want %d", len(records), tc.records)
			}
		})
	}
}

func TestNight30C42WideCSVAndCancel(t *testing.T) {
	const rows, cols = 10_000, 20
	columns := make([]core.Column, cols)
	data := make([][]string, rows)
	for c := range columns {
		columns[c] = core.Column{Name: fmt.Sprintf("c%d", c), TypeName: "text"}
	}
	for r := range data {
		data[r] = make([]string, cols)
		for c := range data[r] {
			data[r][c] = fmt.Sprintf("r%d-c%d", r, c)
		}
	}
	snapshot := snap(data, columns...)
	path := filepath.Join(t.TempDir(), "wide.csv")
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 1)
	events.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && isTerminalExport(ev.State) {
			terminal <- ev
		}
	})
	svc := NewService(events)
	started := time.Now()
	id, err := svc.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(started)
	ev := waitC4Event(t, terminal, id)
	outcome := c9Outcome(t, ev)
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.RowsWritten != rows || outcome.Bytes != int64(len(file)) {
		t.Fatalf("wide outcome = %+v, file bytes = %d", outcome, len(file))
	}
	t.Logf("wide rows=%d cols=%d bytes=%d elapsed=%s", rows, cols, len(file), elapsed)

	oldPath := filepath.Join(t.TempDir(), "cancel.csv")
	before := c5WriteOldTarget(t, oldPath)
	cancelSvc, tracked := c9NewService()
	cancelSvc.progressEvery = 1
	progress := make(chan struct{})
	var once sync.Once
	tracked.dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventExport && ev.State == "running" {
			if p, ok := ev.Payload.(*Progress); ok && p.RowsWritten == 1 {
				once.Do(func() { close(progress) })
			}
		}
	})
	cancelID, err := cancelSvc.Start(context.Background(), Request{TargetPath: oldPath, Snapshot: snapshot, IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, progress, "wide first row")
	cancelStarted := time.Now()
	cancelSvc.Cancel(cancelID)
	cancelEv := c9WaitTerminal(t, tracked, cancelID)
	cancelElapsed := time.Since(cancelStarted)
	if cancelEv.State != "canceled" || !bytes.Equal(c9ReadFile(t, oldPath), before) {
		t.Fatalf("wide cancel = %+v", cancelEv)
	}
	cancelSvc.Close()
	svc.Close()
	c5AssertNoPart(t, filepath.Dir(oldPath))
	t.Logf("cancel_terminal=%s cancel_elapsed=%s", cancelEv.State, cancelElapsed)
}

func TestNight30C43AtomicReplaceReadability(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "atomic.csv")
	old := []byte("old-complete")
	next := append([]byte{0xEF, 0xBB, 0xBF}, []byte("value\r\nnew\r\n")...)
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	observed := make(chan error, 1)
	releaseReader := make(chan struct{})
	readerDone := make(chan error, 1)
	go func() {
		file, err := night30OpenShared(path)
		if err != nil {
			observed <- err
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			observed <- err
			return
		}
		if !bytes.Equal(data, old) {
			observed <- fmt.Errorf("partial file observed: %q", data)
			return
		}
		observed <- nil
		<-releaseReader
		readerDone <- nil
	}()
	if err := <-observed; err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, ".replace-one")
	if err := os.WriteFile(temp, next, 0o600); err != nil {
		t.Fatal(err)
	}
	replaceErr := os.Rename(temp, path)
	if replaceErr != nil && runtime.GOOS != "windows" {
		t.Fatalf("rename with shared reader: %v", replaceErr)
	}
	close(releaseReader)
	if err := <-readerDone; err != nil {
		t.Fatal(err)
	}
	if replaceErr != nil {
		if !bytes.Equal(c9ReadFile(t, path), old) {
			t.Fatal("failed Windows replacement changed old target")
		}
		if err := os.Rename(temp, path); err != nil {
			t.Fatalf("rename after reader close: %v", err)
		}
	}
	if !bytes.Equal(c9ReadFile(t, path), next) {
		t.Fatalf("final file = %q", c9ReadFile(t, path))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".replace-") {
			t.Fatalf("temporary file left: %s", entry.Name())
		}
	}
	t.Logf("complete_open_reader=true replace_with_reader=%v immediate_read=true", replaceErr)
}
