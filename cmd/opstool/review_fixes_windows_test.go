package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core/audit"
)

func TestReviewFilterKeyCoversEveryField(t *testing.T) {
	var base tracer.FilterSpec
	for i := 0; i < reflect.TypeOf(base).NumField(); i++ {
		alt := base
		f := reflect.ValueOf(&alt).Elem().Field(i)
		switch f.Kind() {
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Float64:
			f.SetFloat(1)
		case reflect.String:
			f.SetString("changed")
		case reflect.Slice:
			f.Set(reflect.ValueOf([]string{"db"}))
		default:
			t.Fatalf("add a fixture for %s", reflect.TypeOf(base).Field(i).Name)
		}
		if sameTracerFilter(base, alt) {
			t.Errorf("filter key missing %s", reflect.TypeOf(base).Field(i).Name)
		}
	}
}

func TestReviewTemplateSkipsScopedAndPopulatedTabs(t *testing.T) {
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s := &d.app.tracer
	for i := 0; i < 4; i++ {
		tab := d.tracerSessionForTest(tracer.EngineMSSQL, &fakeTracerEngine{})
		tab.assetID, tab.status, tab.impl = "ms1", tracerStopped, nil
		tab.filter.Keyword = fmt.Sprint(i)
		switch i {
		case 0:
			tab.machine = &oracleMachine{}
		case 1:
			tab.client.pid = 7
		case 2:
			tab.apiWindow.start = time.Now()
		case 3:
			tab.ring.Append(tracer.TraceEvent{SQL: "keep"})
		}
	}
	d.tracerApplyTemplate(0)
	if len(s.sessions) != 5 || s.active != 4 || s.sessions[3].ring.Len() != 1 {
		t.Fatalf("wrong reuse %d/%d", s.active, len(s.sessions))
	}
	d.tracerActivateSession(2)
	if s.filter.Keyword != "2" || s.advancedDraft.Keyword != "2" {
		t.Fatal("filter not restored")
	}
}

func TestReviewSnapshotPublishAndReplay(t *testing.T) {
	dir := t.TempDir()
	save := func(sql string) string {
		path, err := tracer.SaveSnapshot(dir, tracer.SnapshotMeta{Name: "test"}, []tracer.TraceEvent{{SQL: sql}})
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	a, b := save("first"), save("second query")
	if a == b || len(tracer.ListSnapshots(dir)) != 2 {
		t.Fatal("overwritten snapshot")
	}
	d := tracerTestWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.tracerOpenReplay(a)
	if err := os.Rename(b, a); err != nil {
		t.Fatal(err)
	}
	d.tracerOpenReplay(a)
	if len(d.app.tracer.sessions) != 1 || d.tracerVisibleEvents()[0].SQL != "second query" {
		t.Fatal("stale replay")
	}
}

func TestReviewAuditHistoryPastResidentLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := audit.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	for i := 0; i < auditMemoryLimit+2; i++ {
		id := fmt.Sprintf("item-%05d", i)
		err := store.Append(audit.Record{ID: id, RefID: id, Module: audit.ModuleSQL, Action: "run-query", State: "succeeded", StartedAt: now, Duration: time.Duration(i) * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
	}
	w := auditDiskWindow{store: store, capacity: 10}
	if err := w.read(context.Background(), auditCriteria{query: "item-00000"}, "", false); err != nil {
		t.Fatal(err)
	}
	if w.all["all"] != 5002 || w.hits["all"] != 1 || len(w.rows) != 1 || w.rows[0].id != "item-00000" {
		t.Fatalf("unexpected totals %v %v", w.all, w.hits)
	}
	w = auditDiskWindow{store: store, capacity: 10, page: 500}
	if err := w.read(context.Background(), auditCriteria{}, "duration", false); err != nil {
		t.Fatal(err)
	}
	if len(w.rows) > 256 || w.rows[5000-w.offset].id != "item-00001" {
		t.Fatal("bad deep page")
	}
}

func TestReviewAsyncSnapshotRefresh(t *testing.T) {
	d := &nativeWindow{app: &appState{}}
	s := &d.app.tracer
	s.snapshotDir = t.TempDir()
	d.queueSnapshotScan(s.snapshotDir)
	s.snapshotDir = t.TempDir()
	if _, err := tracer.SaveSnapshot(s.snapshotDir, tracer.SnapshotMeta{Name: "latest"}, nil); err != nil {
		t.Fatal(err)
	}
	d.queueSnapshotScan(s.snapshotDir)
	deadline := time.Now().Add(5 * time.Second)
	for s.recordsLoading && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		d.drainPending()
	}
	if len(s.records) != 1 || s.records[0].Name != "latest" {
		t.Fatalf("stale list: %v", s.records)
	}
}
