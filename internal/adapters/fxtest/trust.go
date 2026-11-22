package fxtest

import (
	"path/filepath"
	"testing"

	"opstool/internal/core/sshcfg"
)

// OpenTrustStore 在临时目录创建独立的主机信任存储。
func OpenTrustStore(t *testing.T) *sshcfg.Store {
	t.Helper()
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatalf("打开信任存储失败: %v", err)
	}
	return store
}

// ConfirmServer 以服务器的当前指纹预写信任记录（等价 UI 首次确认后的状态）。
func ConfirmServer(t *testing.T, store *sshcfg.Store, srv *SSHServer) {
	t.Helper()
	host, port := srv.HostPort()
	if err := store.Confirm(host, port, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatalf("预写信任失败: %v", err)
	}
}
