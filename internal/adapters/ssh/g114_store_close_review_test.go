package ssh

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestSFTPG114QueuedWriteCannotSurviveStoreClose(t *testing.T) {
	waitBlocked := func(name string) {
		t.Helper()
		var buf [256 << 10]byte
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			dump := string(buf[:runtime.Stack(buf[:], true)])
			for _, block := range strings.Split(dump, "\n\n") {
				if strings.Contains(block, "[sync.Mutex.Lock]") && strings.Contains(block, "(*TaskStore)."+name+"(") {
					return
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("%s never queued", name)
	}
	dir := t.TempDir()
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	spec := NewTransferTaskSpec(core.NewAssetID(), core.Target{}, "data.bin", filepath.Join(dir, "dest"), false)
	if _, err := store.RegisterTask(spec, "original"); err != nil {
		t.Fatal(err)
	}
	rec, err := store.LoadTask(spec.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	rec.TargetDisplay = "stale writer"
	closing, saving := make(chan error, 1), make(chan error, 1)
	store.mu.Lock()
	func() {
		defer store.mu.Unlock()
		go func() { closing <- store.Close() }()
		waitBlocked("Close")
		go func() { saving <- store.SaveTask(spec.TaskID, rec) }()
		waitBlocked("SaveTask")
	}()
	if err := <-closing; err != nil {
		t.Fatal(err)
	}
	saveErr := <-saving
	fresh, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	after, err := fresh.LoadTask(spec.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if !core.IsKind(saveErr, core.ErrState) || after.TargetDisplay != "original" {
		t.Fatalf("queued old writer passed Close: saveErr=%v next owner read=%q", saveErr, after.TargetDisplay)
	}
}
