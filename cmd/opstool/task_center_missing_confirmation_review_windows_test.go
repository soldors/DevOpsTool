package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
)

func TestTaskCenterReviewRejectsUnboundOverwriteAfterTargetDisappears(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	const name = "download.txt"
	if err := os.WriteFile(filepath.Join(root, name), []byte("download"), 0600); err != nil {
		t.Fatal(err)
	}
	d, bridge, _ := newTaskCenterWindow(t, t.TempDir())
	defer bridge.close()
	sess, _ := connectTaskCenterFixture(t, d, bridge, srv)
	local := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(local, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	reviewBeforeFingerprint = func(path string) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { reviewBeforeFingerprint = nil }()
	d.downloadDialogTarget = func(_, _ string) string { return local }
	d.downloadConfirmOverwrite = func() bool {
		if err := os.WriteFile(local, []byte("replacement"), 0600); err != nil {
			t.Fatal(err)
		}
		return true
	}
	d.startDownload(name)
	if sess.sftpTrans != nil && sess.sftpTrans.pending {
		if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
			t.Fatal("download did not finish")
		}
	}
	file, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	for _, view := range bridge.transfer.TaskViews() {
		attempts += len(view.Attempts)
	}
	if attempts != 0 || string(file) != "replacement" {
		t.Fatalf("unverified target was authorized: attempts=%d final=%q", attempts, file)
	}
}
