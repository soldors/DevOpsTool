package audit

import (
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

// TestRecordForSFTPDirection 上传/下载按载荷方向区分 Action，且字节统计一致。
func TestRecordForSFTPDirection(t *testing.T) {
	started := time.Now().Add(-time.Second)
	uploadEv := core.Event{
		Kind: core.EventSFTP, ID: "xfer-up-1", State: "succeeded",
		Payload: &ssh.TransferOutcome{TransferID: "xfer-up-1", RemotePath: "/tmp/a.bin",
			LocalPath: "C:/tmp/a.bin", Bytes: 1234, Elapsed: 20 * time.Millisecond,
			Upload: true, CompletedAt: time.Now()},
	}
	rec, ok := RecordForSFTP(uploadEv, "ops@127.0.0.1:22/a.bin", started)
	if !ok {
		t.Fatal("上传终态应生成审计记录")
	}
	if rec.Action != "sftp-upload" || rec.Module != ModuleSFTP || rec.State != "succeeded" {
		t.Fatalf("上传审计记录不符: %+v", rec)
	}
	if rec.Counts["bytes"] != 1234 {
		t.Fatalf("上传字节统计不符: %v", rec.Counts)
	}
	downloadEv := uploadEv
	downloadEv.ID = "xfer-down-1"
	downloadEv.Payload = &ssh.TransferOutcome{TransferID: "xfer-down-1", RemotePath: "/tmp/a.bin",
		LocalPath: "C:/tmp/a.bin", Bytes: 4321, Elapsed: 30 * time.Millisecond, CompletedAt: time.Now()}
	drec, ok := RecordForSFTP(downloadEv, "ops@127.0.0.1:22/a.bin", started)
	if !ok || drec.Action != "sftp-download" || drec.Counts["bytes"] != 4321 {
		t.Fatalf("下载审计记录不符: ok=%v rec=%+v", ok, drec)
	}
	// 失败/取消（无方向载荷）仍归下载，且保留错误与终态。
	failEv := core.Event{Kind: core.EventSFTP, ID: "xfer-up-2", State: "failed",
		Err: core.NewError(core.ErrState, "sftp.upload", "远端目标已存在", nil)}
	frec, ok := RecordForSFTP(failEv, "ops@127.0.0.1:22/a.bin", started)
	if !ok || frec.State != "failed" || frec.ErrorKind != core.ErrState || frec.Message == "" {
		t.Fatalf("失败审计记录不符: %+v", frec)
	}
	if _, ok := RecordForSFTP(core.Event{Kind: core.EventSFTP, ID: "x", State: "running"}, "t", started); ok {
		t.Fatal("非终态不应写入审计")
	}
}
