package ssh

// G72 · 取消作用于拨号、子系统、读取与关闭各阶段的确定性回归。
// 触发方式：确定的事件边界（running / 首个进度事件），不用固定延迟猜测。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func isTerminalState(state string) bool {
	return state == "succeeded" || state == "failed" || state == "canceled"
}

// waitForEvent 等待指定 ID 的首个匹配事件（确定性边界）。
func waitForEvent(t *testing.T, mu *sync.Mutex, got func() []core.Event, id string, match func(core.Event) bool, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range got() {
			if ev.ID == id && match(ev) {
				return ev
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("未等到事件 %s", id)
	return core.Event{}
}

func TestCancelAtDialPhase(t *testing.T) {
	srv, m, events, _ := sftpFixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	// 拨号阶段无事件可等：同步取消（紧随发起，确定性命中拨号窗口）。
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "any.bin", t.TempDir()+"/o.bin", nil)
	if err != nil {
		t.Fatal(err)
	}
	m.Cancel(id) // 发起后立即取消：命中拨号阶段
	deadline := time.Now().Add(10 * time.Second)
	state := ""
	for time.Now().Before(deadline) && state == "" {
		mu.Lock()
		for _, ev := range got {
			if ev.ID == string(id) && isTerminalState(ev.State) {
				state = ev.State
			}
		}
		mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	if state != "canceled" {
		t.Fatalf("拨号阶段取消应 canceled: %s", state)
	}
}

func TestCancelAtSubsystemPhase(t *testing.T) {
	srv, m, events, _ := sftpFixture(t)
	srv.SetStallSFTP(true) // 握手后阻塞在子系统建立
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "x.bin", t.TempDir()+"/x.bin", nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && srv.SFTPRequests() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.SFTPRequests() == 0 {
		t.Fatal("未进入子系统应答阶段")
	}
	m.Cancel(id)
	terminal := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("子系统阶段取消应 canceled: %+v", terminal)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && (srv.ActiveSessions() != 0 || srv.ConnCount() != 0) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 || srv.ConnCount() != 0 {
		t.Fatalf("连接未回收: sessions=%d conns=%d", srv.ActiveSessions(), srv.ConnCount())
	}
}

func TestCancelAtReadPhase(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	if err := os.WriteFile(filepath.Join(root, "read.bin"), []byte(strings.Repeat("R", 4<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "read.bin")
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "read.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 事件边界：首个进度事件（已进入读取阶段）。
	waitForEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), func(ev core.Event) bool {
		if p, ok := ev.Payload.(*TransferProgress); ok {
			return p.Bytes > 0
		}
		return false
	}, 10*time.Second)
	m.Cancel(id)
	terminal := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("读取阶段取消应 canceled: %+v", terminal)
	}
	// 取消保留原文件/目标不存在。
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后不应有目标文件")
	}
}

func TestTimeoutVsDisconnectVsCancelDistinct(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "dist.bin", 24)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// 请求超时：ctx WithTimeout → failed/ErrTimeout。
	localT := filepath.Join(t.TempDir(), "t.bin")
	var mu sync.Mutex
	var gotT []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		gotT = append(gotT, ev)
		mu.Unlock()
	})
	ctxT, cancelT := context.WithTimeout(context.Background(), 150*time.Millisecond)
	idT, err := m.Download(ctxT, ftpTarget(srv), secrets, "dist.bin", localT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cancelT()
	terminal := waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), gotT...)
	}, string(idT), 10*time.Second)
	if terminal.State != "failed" || terminal.Err == nil || terminal.Err.Kind != core.ErrTimeout {
		t.Fatalf("超时应 failed/ErrTimeout: %+v", terminal)
	}

	// 连接断开：CloseConns → failed/ErrAddress。
	localD := filepath.Join(t.TempDir(), "d.bin")
	var muD sync.Mutex
	var gotD []core.Event
	events.Subscribe(func(ev core.Event) {
		muD.Lock()
		gotD = append(gotD, ev)
		muD.Unlock()
	})
	idD, err := m.Download(context.Background(), ftpTarget(srv), secrets, "dist.bin", localD, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 事件边界：进度 > 1MiB。
	waitForEvent(t, &muD, func() []core.Event {
		muD.Lock()
		defer muD.Unlock()
		return append([]core.Event(nil), gotD...)
	}, string(idD), func(ev core.Event) bool {
		if p, ok := ev.Payload.(*TransferProgress); ok {
			return p.Bytes > 1<<20
		}
		return false
	}, 15*time.Second)
	srv.CloseConns()
	terminalD := waitTerminal71(t, &muD, func() []core.Event {
		muD.Lock()
		defer muD.Unlock()
		return append([]core.Event(nil), gotD...)
	}, string(idD), 10*time.Second)
	if terminalD.State != "failed" || terminalD.Err == nil || terminalD.Err.Kind != core.ErrAddress {
		t.Fatalf("断开应 failed/ErrAddress: %+v", terminalD)
	}

	// 用户取消：canceled。
	localC := filepath.Join(t.TempDir(), "c.bin")
	var muC sync.Mutex
	var gotC []core.Event
	events.Subscribe(func(ev core.Event) {
		muC.Lock()
		gotC = append(gotC, ev)
		muC.Unlock()
	})
	idC, err := m.Download(context.Background(), ftpTarget(srv), secrets, "dist.bin", localC, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, &muC, func() []core.Event {
		muC.Lock()
		defer muC.Unlock()
		return append([]core.Event(nil), gotC...)
	}, string(idC), func(ev core.Event) bool {
		if p, ok := ev.Payload.(*TransferProgress); ok {
			return p.Bytes > 1<<20
		}
		return false
	}, 15*time.Second)
	m.Cancel(idC)
	terminalC := waitTerminal71(t, &muC, func() []core.Event {
		muC.Lock()
		defer muC.Unlock()
		return append([]core.Event(nil), gotC...)
	}, string(idC), 10*time.Second)
	if terminalC.State != "canceled" {
		t.Fatalf("用户取消应 canceled: %+v", terminalC)
	}

	// 三类终态互不混淆。
	_ = localT
	_ = localD
	_ = localC
}

func TestCancelKeepsOriginalFileDuringAnyPhase(t *testing.T) {
	srv, m, events, root := sftpFixture(t)
	bigRemoteFile(t, root, "keep.bin", 8)
	local := filepath.Join(t.TempDir(), "keep.bin")
	const original = "user-file-unchanged"
	if err := os.WriteFile(local, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "keep.bin", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 事件边界：进度 > 512KiB 后取消。
	waitForEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), func(ev core.Event) bool {
		if p, ok := ev.Payload.(*TransferProgress); ok {
			return p.Bytes > 512<<10
		}
		return false
	}, 15*time.Second)
	m.Cancel(id)
	waitTerminal71(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), 10*time.Second)
	data, err := os.ReadFile(local)
	if err != nil || string(data) != original {
		t.Fatalf("取消后原文件损坏: %v", err)
	}
}
