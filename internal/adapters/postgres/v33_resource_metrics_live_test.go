//go:build live && windows

package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
	"opstool/internal/core/export"
)

func TestV33C3581ResourceMetrics(t *testing.T) {
	pg := newV33PG(t, 16)
	var wide *core.ResultSnapshot
	t.Run("C3581", func(t *testing.T) {
		baseline := v33BackendCount(t, pg, v33ROUser)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		target, secrets := pg.target()
		snapshot, err := New().RunQuery(context.Background(), target, secrets, `SELECT generate_series(1, 100)`, 100)
		elapsed := time.Since(started)
		runtime.ReadMemStats(&after)
		if err != nil || len(snapshot.Rows) != 100 {
			t.Fatalf("query snapshot rows=%d err=%v", len(snapshot.Rows), err)
		}
		released := v33WaitBackendCount(t, pg, v33ROUser, baseline)
		v33LogMetric(t, "C3581", map[string]any{
			"rows": len(snapshot.Rows), "elapsed_ns": elapsed.Nanoseconds(),
			"heap_alloc_delta":  int64(after.HeapAlloc) - int64(before.HeapAlloc),
			"total_alloc_delta": int64(after.TotalAlloc) - int64(before.TotalAlloc),
			"backends_before":   baseline, "backends_after": released,
		})
	})
	t.Run("C3582", func(t *testing.T) {
		columns := []string{"g bigint", "g::text AS label", "g::numeric AS amount", "repeat('x', 64) AS payload"}
		for i := 4; i < 64; i++ {
			columns = append(columns, fmt.Sprintf("repeat('c%02d', 8) AS c%02d", i, i))
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		target, secrets := pg.target()
		snapshot, err := New().RunQuery(context.Background(), target, secrets, `SELECT `+strings.Join(columns, ",")+` FROM generate_series(1, 10000) AS g`, 10000)
		elapsed := time.Since(started)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		wide = snapshot
		if len(snapshot.Rows) != 10000 || len(snapshot.Columns) != 64 {
			t.Fatalf("wide snapshot rows=%d columns=%d", len(snapshot.Rows), len(snapshot.Columns))
		}
		v33LogMetric(t, "C3582", map[string]any{
			"rows": len(snapshot.Rows), "columns": len(snapshot.Columns), "cells": len(snapshot.Rows) * len(snapshot.Columns),
			"elapsed_ns": elapsed.Nanoseconds(), "heap_alloc_delta": int64(after.HeapAlloc) - int64(before.HeapAlloc),
			"total_alloc_delta": int64(after.TotalAlloc) - int64(before.TotalAlloc), "sys_delta": int64(after.Sys) - int64(before.Sys),
		})
	})
	t.Run("C3583", func(t *testing.T) {
		if wide == nil {
			t.Fatal("missing wide snapshot")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "wide.csv")
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		service := export.NewService(core.NewDispatcher())
		if _, err := service.StartSync(context.Background(), export.Request{TargetPath: path, Snapshot: wide, IncludeHeader: true}); err != nil {
			t.Fatal(err)
		}
		service.Close()
		elapsed := time.Since(started)
		runtime.ReadMemStats(&after)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != "wide.csv" {
			t.Fatalf("export directory not clean: %+v", entries)
		}
		v33LogMetric(t, "C3583", map[string]any{
			"rows": len(wide.Rows), "columns": len(wide.Columns), "file_bytes": info.Size(),
			"elapsed_ns": elapsed.Nanoseconds(), "heap_alloc_delta": int64(after.HeapAlloc) - int64(before.HeapAlloc),
			"total_alloc_delta": int64(after.TotalAlloc) - int64(before.TotalAlloc), "temporary_files": 0,
		})
	})
	t.Run("C3584", func(t *testing.T) {
		baseline := v33BackendCount(t, pg, v33ROUser)
		target, secrets := pg.target()
		target.CredentialRef = "credential-scale"
		service := exec.NewService(core.NewDispatcher(), v33StaticResolver{secrets: secrets})
		service.RegisterRunner(core.DriverPostgres, New())
		started := time.Now()
		totalRows := 0
		for i := 0; i < 25; i++ {
			result, err := service.Run(context.Background(), exec.Request{SessionID: "session-scale", Generation: uint64(i + 1), Target: target, SQL: `SELECT generate_series(1, 100)`, Preview: 100})
			if err != nil {
				t.Fatal(err)
			}
			totalRows += len(result.Snapshot.Rows)
		}
		elapsed := time.Since(started)
		released := v33WaitBackendCount(t, pg, v33ROUser, baseline)
		if totalRows != 2500 {
			t.Fatalf("scaled task rows=%d", totalRows)
		}
		if _, _, active := service.ActiveRun(); active {
			t.Fatal("scaled tasks retained active state")
		}
		v33LogMetric(t, "C3584", map[string]any{
			"tasks": 25, "rows": totalRows, "elapsed_ns": elapsed.Nanoseconds(),
			"backends_before": baseline, "backends_after": released,
		})
	})
	t.Run("C3585", func(t *testing.T) {
		baseline := v33BackendCount(t, pg, v33ROUser)
		target, secrets := pg.target()
		target.CredentialRef = "credential-steady"
		service := exec.NewService(core.NewDispatcher(), v33StaticResolver{secrets: secrets})
		service.RegisterRunner(core.DriverPostgres, New())
		started := time.Now()
		failures := 0
		for i := 0; i < 20; i++ {
			_, err := service.Run(context.Background(), exec.Request{SessionID: "session-steady", Generation: uint64(i + 1), Target: target, SQL: `SELECT * FROM missing_steady_relation`})
			if core.IsKind(err, core.ErrInternal) {
				failures++
			}
		}
		successRows := 0
		for i := 0; i < 20; i++ {
			result, err := service.Run(context.Background(), exec.Request{SessionID: "session-steady", Generation: uint64(i + 21), Target: target, SQL: `SELECT 1`})
			if err != nil {
				t.Fatal(err)
			}
			successRows += len(result.Snapshot.Rows)
		}
		elapsed := time.Since(started)
		released := v33WaitBackendCount(t, pg, v33ROUser, baseline)
		if failures != 20 || successRows != 20 {
			t.Fatalf("steady failures=%d success_rows=%d", failures, successRows)
		}
		v33LogMetric(t, "C3585", map[string]any{
			"failed_tasks": failures, "successful_tasks": 20, "success_rows": successRows,
			"elapsed_ns": elapsed.Nanoseconds(), "backends_before": baseline, "backends_after": released,
		})
	})
}

func v33BackendCount(t *testing.T, pg *v33PG, user string) int {
	t.Helper()
	var count int
	if err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_stat_activity WHERE usename = $1`, user).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func v33WaitBackendCount(t *testing.T, pg *v33PG, user string, want int) int {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := v33BackendCount(t, pg, user)
		if got == want {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("backend count got=%d want=%d", got, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func v33LogMetric(t *testing.T, round string, metric map[string]any) {
	t.Helper()
	data, err := json.Marshal(metric)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("metric=%s %s", round, data)
}
