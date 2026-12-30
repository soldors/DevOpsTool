package main

// zz_ssh_hostlist_test.go · 阶段三：主机过滤/键盘选择/滚动/测试连接（可达 vs 认证）。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core/credentials"
)

func sshHostListWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSSH
	d.app.ssh = sshState{hostSel: -1, hosts: []sshHost{
		{id: "h1", name: "alpha", host: "10.0.0.1", port: "22", user: "root"},
		{id: "h2", name: "beta", host: "10.0.0.2", port: "2222", user: "ops"},
		{id: "h3", name: "gamma", host: "10.0.0.3", port: "22", user: "root"},
	}}
	return d
}

func TestSSHHostFilter(t *testing.T) {
	d := sshHostListWindow(t)
	if got := d.app.ssh.sshFilteredHosts(); len(got) != 3 {
		t.Fatalf("no filter len=%d", len(got))
	}
	d.app.ssh.hostFilter = "beta"
	got := d.app.ssh.sshFilteredHosts()
	if len(got) != 1 || d.app.ssh.hosts[got[0]].id != "h2" {
		t.Fatalf("filter beta=%v", got)
	}
	d.app.ssh.hostFilter = "ROOT" // 命中 user，大小写不敏感
	if got := d.app.ssh.sshFilteredHosts(); len(got) != 2 {
		t.Fatalf("filter ROOT len=%d", len(got))
	}
	d.app.ssh.hostFilter = "2222"
	if got := d.app.ssh.sshFilteredHosts(); len(got) != 1 {
		t.Fatalf("filter port len=%d", len(got))
	}
}

func TestSSHHostKeyboardNav(t *testing.T) {
	d := sshHostListWindow(t)
	// 下：选中第一个
	if !d.sshHostListKey(0x28) {
		t.Fatal("down key not handled")
	}
	if d.app.ssh.hostSel != 0 {
		t.Fatalf("sel=%d", d.app.ssh.hostSel)
	}
	d.sshHostListKey(0x28)
	d.sshHostListKey(0x28)
	if d.app.ssh.hostSel != 2 {
		t.Fatalf("sel after 3 down=%d want 2", d.app.ssh.hostSel)
	}
	// 到底不再越界
	d.sshHostListKey(0x28)
	if d.app.ssh.hostSel != 2 {
		t.Fatalf("sel overflow=%d", d.app.ssh.hostSel)
	}
	d.sshHostListKey(0x26)
	if d.app.ssh.hostSel != 1 {
		t.Fatalf("up sel=%d", d.app.ssh.hostSel)
	}
}

func TestSSHHostProbeReachableVsAuth(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	host, port := srv.HostPort()
	d, sl, mp := newSSHLiveWindow(t, srv)
	defer sl.close()
	_ = mp.Put("cred://ssh/ok", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"})
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "good", name: "good", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/ok"}}

	// 可达 + 认证成功
	d.probeSSHHost("good")
	if !drainUntil(t, d, func() bool { return !d.app.ssh.probing && d.app.ssh.probeText != "" }, 6*time.Second) {
		t.Fatal("probe did not finish")
	}
	if !strings.Contains(d.app.ssh.probeText, "认证成功") {
		t.Fatalf("expected auth success, got %q", d.app.ssh.probeText)
	}

	// 可达但认证失败：错误凭据
	d.app.ssh.hosts[0].credRef = "cred://ssh/bad"
	_ = mp.Put("cred://ssh/bad", credentials.KindUserPass, map[string]string{"username": "ops", "password": "WRONG"})
	d.probeSSHHost("good")
	if !drainUntil(t, d, func() bool { return !d.app.ssh.probing }, 6*time.Second) {
		t.Fatal("probe2 did not finish")
	}
	if !strings.Contains(d.app.ssh.probeText, "认证失败") {
		t.Fatalf("expected auth failure, got %q", d.app.ssh.probeText)
	}
}
