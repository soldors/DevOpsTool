package export

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Capacity(t *testing.T) {
	t.Run("C3286", func(t *testing.T) { testV31C3286(t) })
	t.Run("C3287", func(t *testing.T) { testV31C3287(t) })
	t.Run("C3288", func(t *testing.T) { testV31C3288(t) })
	t.Run("C3289", func(t *testing.T) { testV31C3289(t) })
	t.Run("C3290", func(t *testing.T) { testV31C3290(t) })
}

func testV31C3286(t *testing.T) {
	snapshot := v31WideSnapshot(10_000, 20)
	durations := make([]time.Duration, 3)
	var size int64
	var digest string
	for i := range durations {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("wide-%d.csv", i))
		started := time.Now()
		service := NewService(core.NewDispatcher())
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true})
		durations[i] = time.Since(started)
		service.Close()
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		size = info.Size()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		digest = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	if durations[1] > 5*time.Second {
		t.Fatalf("wide export too slow: %v", durations[1])
	}
	t.Logf("rows=10000 columns=20 runs=3 median_ns=%d bytes=%d sha256=%s", durations[1].Nanoseconds(), size, digest)
}

func testV31C3287(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pressure.csv")
	old := []byte("old")
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{fmt.Sprintf("%x", sha256.Sum256(old)): true}
	for version := 1; version <= 20; version++ {
		data := append([]byte{0xEF, 0xBB, 0xBF}, []byte(fmt.Sprintf("value\r\nv%d\r\n", version))...)
		allowed[fmt.Sprintf("%x", sha256.Sum256(data))] = true
	}
	done := make(chan struct{})
	readErrors := make(chan error, 4)
	var readers sync.WaitGroup
	var readCount atomic.Int64
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				data, err := v31PressureRead(path)
				if err != nil {
					readErrors <- err
					return
				}
				digest := fmt.Sprintf("%x", sha256.Sum256(data))
				if !allowed[digest] {
					readErrors <- fmt.Errorf("observed incomplete or unknown digest %s", digest)
					return
				}
				readCount.Add(1)
			}
		}()
	}
	service := NewService(core.NewDispatcher())
	for version := 1; version <= 20; version++ {
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{fmt.Sprintf("v%d", version)}}, core.Column{Name: "value"}), IncludeHeader: true})
		if err != nil {
			close(done)
			readers.Wait()
			service.Close()
			t.Fatalf("version %d: %v: %v", version, err, errors.Unwrap(err))
		}
	}
	close(done)
	readers.Wait()
	service.Close()
	close(readErrors)
	for err := range readErrors {
		t.Fatal(err)
	}
	if readCount.Load() == 0 {
		t.Fatal("no concurrent reads completed")
	}
	final := c9ReadFile(t, path)
	finalDigest := fmt.Sprintf("%x", sha256.Sum256(final))
	if !allowed[finalDigest] || !bytes.Contains(final, []byte("v20")) {
		t.Fatalf("final pressure file = %q", final)
	}
	t.Logf("replacements=20 readers=4 successful_reads=%d allowed_versions=20 final_sha256=%s", readCount.Load(), finalDigest)
}

func testV31C3288(t *testing.T) {
	original := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(original)
	for _, cpus := range []int{1, 2, 4} {
		runtime.GOMAXPROCS(cpus)
		service, events := c9NewService()
		var flush, syncCount, closeCount, rename atomic.Int32
		service.flushWriter = func(writer *bufio.Writer) error {
			flush.Add(1)
			return writer.Flush()
		}
		service.syncFile = func(file *os.File) error {
			syncCount.Add(1)
			return file.Sync()
		}
		service.closeFile = func(file *os.File) error {
			closeCount.Add(1)
			return file.Close()
		}
		service.replaceFile = func(from, to string) error {
			rename.Add(1)
			return os.Rename(from, to)
		}
		const tasks = 20
		ids := make([]core.TransferID, 0, tasks)
		for i := 0; i < tasks; i++ {
			id, err := service.Start(context.Background(), Request{
				TargetPath: filepath.Join(t.TempDir(), fmt.Sprintf("cpu%d-%d.csv", cpus, i)),
				Snapshot:   snap([][]string{{"x"}}, core.Column{Name: "value"}), IncludeHeader: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		for _, id := range ids {
			if event := c9WaitTerminal(t, events, id); event.State != "succeeded" {
				t.Fatalf("CPU%d task terminal = %+v", cpus, event)
			}
		}
		service.Close()
		got := []int32{flush.Load(), syncCount.Load(), closeCount.Load(), rename.Load()}
		for _, count := range got {
			if count != tasks {
				t.Fatalf("CPU%d stage counts = %v", cpus, got)
			}
		}
		c9AssertSingleTerminals(t, events)
		t.Logf("gomaxprocs=%d tasks=%d flush=%d sync=%d close=%d rename=%d", cpus, tasks, got[0], got[1], got[2], got[3])
	}
}

func testV31C3289(t *testing.T) {
	service, events := c9NewService()
	service.progressEvery = 1
	var mu sync.Mutex
	progress := make(map[core.TransferID][]int64)
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if value, ok := event.Payload.(*Progress); ok {
				mu.Lock()
				id := core.TransferID(event.ID)
				progress[id] = append(progress[id], value.RowsWritten)
				mu.Unlock()
			}
		}
	})
	const tasks = 5
	const rows = 50
	ids := make([]core.TransferID, 0, tasks)
	for i := 0; i < tasks; i++ {
		id, err := service.Start(context.Background(), Request{
			TargetPath: filepath.Join(t.TempDir(), fmt.Sprintf("task-%d.csv", i)),
			Snapshot:   c9LargeSnapshot(rows), IncludeHeader: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	for _, id := range ids {
		event := c9WaitTerminal(t, events, id)
		if event.State != "succeeded" || c9Outcome(t, event).RowsWritten != rows {
			t.Fatalf("task %s terminal = %+v", id, event)
		}
	}
	service.Close()
	mu.Lock()
	gotProgress := make(map[core.TransferID][]int64, len(progress))
	for id, values := range progress {
		gotProgress[id] = append([]int64(nil), values...)
	}
	mu.Unlock()
	if len(gotProgress) != tasks {
		t.Fatalf("progress task IDs = %d", len(gotProgress))
	}
	for _, id := range ids {
		values := gotProgress[id]
		if len(values) != rows {
			t.Fatalf("task %s progress count = %d", id, len(values))
		}
		for i, value := range values {
			if value != int64(i+1) {
				t.Fatalf("task %s progress[%d] = %d", id, i, value)
			}
		}
	}
	c9AssertSingleTerminals(t, events)
	t.Logf("task_ids=%d progress_events=%d terminal_events=%d duplicates=0", tasks, tasks*rows, tasks)
}

func testV31C3290(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "closing.csv")
	before := c9WriteOldTarget(t, path)
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	service, events := c9NewService()
	service.progressEvery = 1
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseProgress := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseProgress()
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if value, ok := event.Payload.(*Progress); ok && value.RowsWritten == 1 {
				close(started)
				<-release
			}
		}
	})
	id, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "write progress")
	closed := make(chan struct{})
	go func() { service.Close(); close(closed) }()
	c9WaitClosed(t, service)
	releaseProgress()
	c9WaitSignal(t, closed, "service close")
	event := c9Terminal(t, events, id)
	if event.State != "canceled" {
		t.Fatalf("close terminal = %+v", event)
	}
	oldHandleData, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if string(oldHandleData) != string(before) {
		t.Fatalf("old handle data = %q", oldHandleData)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("close_reclaimed=true reader_handle_closed=true old_target=unchanged temp_residue=0")
}

func v31WideSnapshot(rows, columns int) *core.ResultSnapshot {
	definitions := make([]core.Column, columns)
	for i := range definitions {
		definitions[i] = core.Column{Name: fmt.Sprintf("c%d", i), TypeName: "text"}
	}
	data := make([]core.Row, rows)
	for r := range data {
		row := make(core.Row, columns)
		for c := range row {
			text := fmt.Sprintf("r%05d-c%02d-数据", r, c)
			row[c] = core.Cell{Value: text, Text: text}
		}
		data[r] = row
	}
	return &core.ResultSnapshot{RunID: core.NewRunID(), Columns: definitions, Rows: data}
}
