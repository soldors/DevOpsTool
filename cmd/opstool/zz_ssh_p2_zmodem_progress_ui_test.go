package main

import (
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
)

func TestSSHP2ZmodemProgressUpdatesTransfer(t *testing.T) {
	sshP2ResetHooks(t)
	d := sshP2Window(t, sshP2Hosts())
	sess := sshP2Session(t, d, "h1")
	trans := &sshZmodemTransfer{direction: ssh.ZmodemDownload, started: time.Now()}
	sess.zmodem = &sshZmodemSession{transfer: trans}

	d.sshZmodemProgress(sess, ssh.ZmodemProgress{
		Direction: ssh.ZmodemDownload, FileName: "report.bin", Bytes: 1024, Total: 4096,
	})
	info := trans.info()
	if info.fileName != "report.bin" || info.total != 4096 || info.bytes != 1024 {
		t.Fatalf("progress info = %+v, want report.bin 1024/4096", info)
	}
	// 协议管道字节计数不应再覆盖已上报的 payload 进度。
	trans.addBytes(77)
	if info = trans.info(); info.bytes != 1024 {
		t.Fatalf("payload progress overwritten by wire bytes: %+v", info)
	}
	d.sshZmodemProgress(sess, ssh.ZmodemProgress{
		Direction: ssh.ZmodemDownload, FileName: "report.bin", Bytes: 4096, Total: 4096,
	})
	if info = trans.info(); info.bytes != 4096 || info.total != 4096 {
		t.Fatalf("final progress info = %+v", info)
	}
}
