package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func TestTaskCenterIndependentReviewDeletedAssetRejectsLookalike(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.ssh.hosts = []sshHost{{id: "new", host: "127.0.0.1", port: "1234", user: "fixture"}}
	spec := ssh.NewTransferTaskSpec("deleted", taskTargetOf(d.app.ssh.hosts[0]), "remote.txt", "local.txt", false)
	if host := d.sshHostForTask(spec); host != nil {
		t.Fatalf("deleted asset resolved to replacement asset %q, with the same connection target=%t",
			host.id, taskTargetOf(*host) == spec.Target)
	}
}

func TestTaskCenterIndependentReviewReconfirmBindsDisplayedTarget(t *testing.T) {
	d, sl, _ := newTaskCenterWindow(t, t.TempDir())
	defer sl.close()

	local := filepath.Join(t.TempDir(), "download.txt")
	if err := os.WriteFile(local, []byte("displayed"), 0600); err != nil {
		t.Fatal(err)
	}
	spec := ssh.NewTransferTaskSpec("fixture", core.Target{Host: "127.0.0.1", Port: 1234}, "remote.txt", local, false)
	if _, err := sl.transfer.DownloadTask(context.Background(), spec, core.Secrets{}, nil); err == nil {
		t.Fatal("existing target should require authorization")
	}
	v, ok := sl.transfer.TaskView(spec.TaskID)
	if !ok || v.State != ssh.TaskConflict || v.Overwrite {
		t.Fatalf("fixture did not create an unapproved conflict: %+v", v)
	}
	d.app.ssh.downloadsRows, d.app.ssh.downloadsSel = []ssh.TaskView{v}, 0
	d.reconfirmOverwriteConfirm = func() bool {
		if err := os.WriteFile(local, []byte("replacement during confirmation"), 0600); err != nil {
			t.Fatal(err)
		}
		return true
	}
	d.reconfirmTaskFromCenter()
	got, _ := sl.transfer.TaskSpec(spec.TaskID)
	if got.Overwrite {
		t.Fatalf("replacement was authorized without being the confirmed file: overwrite=%v fingerprintSet=%v",
			got.Overwrite, got.TargetFingerprint != "")
	}
}

func TestTaskCenterIndependentReviewAuditKeepsOriginalEnvironment(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "prod.txt"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl := openSSHLiveNoAudit(t, dir)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer sl.close()
	sess, host := connectTaskCenterFixture(t, d, sl, srv)
	host.env = envProd

	local := filepath.Join(t.TempDir(), "download.txt")
	sess.sftpTrans = &sftpTransfer{pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, host, "prod.txt", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id, sess.sftpTrans.taskID = id, taskID
	if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("fixture download did not finish")
	}
	sl.close()
	srv.Close()

	_, restarted, history := newTaskCenterWindow(t, dir)
	defer restarted.close()
	waitAuditTotal(t, history, taskID, 1, 8*time.Second)
	rows, total, err := history.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 5})
	if err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("expected one backfilled record: count=%d error=%v", total, err)
	}
	if rows[0].Environment != core.EnvProduction {
		t.Fatalf("production download was backfilled as %q", rows[0].Environment)
	}
}
