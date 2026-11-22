package ssh

// G21 起协议夹具统一来自 fxtest 包（可复用入口）；本文件只保留
// ssh 包测试所需的轻量适配。

import (
	"path/filepath"
	"testing"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// testSSHServer 是共享夹具的别名。
type testSSHServer = fxtest.SSHServer

func newSSHServer(t *testing.T, allowedUser, allowedPass string) *testSSHServer {
	return fxtest.NewSSHServer(t, allowedUser, allowedPass)
}

func sshcfgOpen(t *testing.T) (*sshcfg.Store, error) {
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatalf("打开信任存储失败: %v", err)
	}
	return store, err
}

func targetFromAddr(addr string) core.Target {
	host, port := splitAddr(addr)
	tg := target(host, port)
	return tg
}

func splitAddr(addr string) (string, int) {
	idx := -1
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			idx = i
			break
		}
	}
	host := addr[:idx]
	port := 0
	for _, ch := range addr[idx+1:] {
		port = port*10 + int(ch-'0')
	}
	return host, port
}
