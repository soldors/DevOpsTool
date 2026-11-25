package export

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV33C3541WidePerformance(t *testing.T) {
	t.Run("C3541", func(t *testing.T) {
		snapshot := v33WideSnapshot(10_000, 20)
		path := filepath.Join(t.TempDir(), "wide.csv")
		service := NewService(core.NewDispatcher())
		result := testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
					b.Fatal(err)
				}
			}
		})
		service.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if rows := v33CSVRowCount(t, data); rows != 10_001 {
			t.Fatalf("wide CSV rows = %d", rows)
		}
		t.Logf("10k wide export ns/op=%d B/op=%d allocs/op=%d bytes=%d", result.NsPerOp(), result.AllocedBytesPerOp(), result.AllocsPerOp(), len(data))
	})
	t.Run("C3542", func(t *testing.T) {
		large := strings.Repeat("x", 4<<20)
		snapshot := snap([][]string{{large}}, core.Column{Name: "value"})
		path := filepath.Join(t.TempDir(), "large.csv")
		service := NewService(core.NewDispatcher())
		result := testing.Benchmark(func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snapshot, IncludeHeader: true}); err != nil {
					b.Fatal(err)
				}
			}
		})
		service.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		records, err := csv.NewReader(strings.NewReader(string(data[3:]))).ReadAll()
		if err != nil || len(records) != 2 || len(records[1][0]) != len(large) {
			t.Fatalf("large cell readback rows=%d err=%v", len(records), err)
		}
		t.Logf("4MiB cell export ns/op=%d B/op=%d allocs/op=%d bytes=%d", result.NsPerOp(), result.AllocedBytesPerOp(), result.AllocsPerOp(), len(data))
	})
	t.Run("C3543", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "cancel-latency.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		service.progressEvery = 1
		progress := make(chan core.TransferID, 1)
		service.events.Subscribe(func(event core.Event) {
			if event.Kind == core.EventExport && event.State == "running" {
				if value, ok := event.Payload.(*Progress); ok && value.RowsWritten == 1 {
					select {
					case progress <- core.TransferID(event.ID):
					default:
					}
				}
			}
		})
		id, err := service.Start(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(100_000), IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		if signaled := c9WaitID(t, progress); signaled != id {
			t.Fatalf("progress id = %s, want %s", signaled, id)
		}
		started := time.Now()
		service.Cancel(id)
		event := c9WaitTerminal(t, events, id)
		latency := time.Since(started)
		service.Close()
		if event.State != "canceled" || latency > 2*time.Second {
			t.Fatalf("cancel terminal=%+v latency=%v", event, latency)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
		t.Logf("cancel-to-terminal latency=%v", latency)
	})
	t.Run("C3544", func(t *testing.T) {
		dir := t.TempDir()
		snapshot := v33WideSnapshot(10_000, 20)
		service, events := c9NewService()
		const tasks = 4
		ids := make([]core.TransferID, tasks)
		paths := make([]string, tasks)
		started := time.Now()
		for i := 0; i < tasks; i++ {
			paths[i] = filepath.Join(dir, fmt.Sprintf("parallel-%d.csv", i))
			id, err := service.Start(context.Background(), Request{TargetPath: paths[i], Snapshot: snapshot, IncludeHeader: true})
			if err != nil {
				t.Fatal(err)
			}
			ids[i] = id
		}
		var totalBytes int64
		for i, id := range ids {
			if event := c9WaitTerminal(t, events, id); event.State != "succeeded" {
				t.Fatalf("parallel terminal = %+v", event)
			}
			data, err := os.ReadFile(paths[i])
			if err != nil {
				t.Fatal(err)
			}
			if rows := v33CSVRowCount(t, data); rows != 10_001 {
				t.Fatalf("parallel file %d rows = %d", i, rows)
			}
			totalBytes += int64(len(data))
		}
		elapsed := time.Since(started)
		service.Close()
		c5AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
		t.Logf("4-way concurrent export elapsed=%v total_bytes=%d", elapsed, totalBytes)
	})
	t.Run("C3545", func(t *testing.T) {
		service, events := c9NewService()
		dir := t.TempDir()
		const tasks = 8
		ids := make([]core.TransferID, tasks)
		errs := make(chan error, tasks)
		var wg sync.WaitGroup
		for i := 0; i < tasks; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				id, err := service.StartSync(context.Background(), Request{
					TargetPath: filepath.Join(dir, fmt.Sprintf("race-%d.csv", i)),
					Snapshot:   c9LargeSnapshot(1000), IncludeHeader: true,
				})
				if err != nil {
					errs <- err
					return
				}
				ids[i] = id
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		service.Close()
		for _, id := range ids {
			if id == "" {
				continue
			}
			if event := c9Terminal(t, events, id); event.State != "succeeded" {
				t.Fatalf("race terminal = %+v", event)
			}
		}
		c9AssertSingleTerminals(t, events)
	})
}

func v33WideSnapshot(rows, columns int) *core.ResultSnapshot {
	metadata := make([]core.Column, columns)
	for i := range metadata {
		metadata[i] = core.Column{Name: fmt.Sprintf("c%d", i), TypeName: "text"}
	}
	result := &core.ResultSnapshot{Columns: metadata, Rows: make([]core.Row, rows)}
	for r := range result.Rows {
		row := make(core.Row, columns)
		for c := range row {
			text := fmt.Sprintf("r%05d-c%02d", r, c)
			row[c] = core.Cell{Value: text, Text: text}
		}
		result.Rows[r] = row
	}
	return result
}

func v33CSVRowCount(t *testing.T, data []byte) int {
	t.Helper()
	if len(data) < 3 || string(data[:3]) != "\xef\xbb\xbf" {
		t.Fatal("missing BOM")
	}
	records, err := csv.NewReader(strings.NewReader(string(data[3:]))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return len(records)
}
