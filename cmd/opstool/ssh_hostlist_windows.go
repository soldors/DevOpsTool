package main

// ssh_hostlist_windows.go · 主机列表过滤/滚动/键盘选择与「测试连接」（阶段三）。
//
// 测试连接区分两级：先 InspectHostKey（TCP+SSH 握手，零凭据）判定「服务可达」，
// 再 Ping（含凭据解析）判定「认证成功」。两者结果分别提示。

import (
	"context"
	"strings"
	"time"

	"opstool/internal/core"
)

const sshHostRowH = 46

// sshFilteredHosts 返回命主机过滤词的主机（索引对齐原切片）。
func (a *sshState) sshFilteredHosts() []int {
	q := strings.ToLower(strings.TrimSpace(a.hostFilter))
	if q == "" {
		idx := make([]int, len(a.hosts))
		for i := range idx {
			idx[i] = i
		}
		return idx
	}
	var out []int
	for i, h := range a.hosts {
		if strings.Contains(strings.ToLower(h.name), q) ||
			strings.Contains(strings.ToLower(h.host), q) ||
			strings.Contains(strings.ToLower(h.port), q) ||
			strings.Contains(strings.ToLower(h.user), q) {
			out = append(out, i)
		}
	}
	return out
}

// probeSSHHost 测试连接：服务可达（InspectHostKey）→ 认证（Ping）。
// st.hostID 指向要测的主机。结果写入 probeText 并刷新。
func (d *nativeWindow) probeSSHHost(hostID string) {
	a := &d.app.ssh
	selected := d.sshHostByID(hostID)
	if selected == nil {
		d.setToast("主机不存在")
		return
	}
	host := *selected
	if d.sshLive == nil || d.sshLive.client == nil {
		// 演示模式：直接给结论（无原生后端）。
		a.probeText = "演示模式：无法测试真实连接"
		d.setToast(a.probeText)
		return
	}
	if a.probing {
		return
	}
	a.probing = true
	a.probeText = "正在测试 " + host.name + " …"
	d.invalidate()
	port := 22
	if p := atoiPos(host.port); p > 0 {
		port = p
	}
	client := d.sshLive.client
	ctx, cancel := context.WithTimeout(d.sshLive.ctx, 8*time.Second)
	go func() {
		defer cancel()
		// 1) 服务可达（零凭据）
		_, state, ierr := client.InspectHostKey(ctx, host.host, port)
		reachable := ierr == nil || core.IsKind(ierr, core.ErrHostKey)
		if !reachable {
			d.postToUI(func() {
				a.probing = false
				a.probeText = "服务不可达：" + probeErrSummary(ierr)
				d.setToast(a.probeText)
				d.invalidate()
			})
			return
		}
		// 2) 认证（需凭据）
		secrets := core.Secrets{}
		if d.authProv != nil && host.credRef != "" {
			if s, err := d.authProv.Resolve(ctx, core.CredentialRef(host.credRef)); err == nil {
				secrets = s
			}
		}
		target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
		_, perr := client.Ping(ctx, target, secrets)
		d.postToUI(func() {
			a.probing = false
			switch {
			case perr == nil:
				a.probeText = host.name + "：服务可达，认证成功"
			case core.IsKind(perr, core.ErrHostKey):
				a.probeText = host.name + "：服务可达，需确认主机指纹"
			default:
				a.probeText = host.name + "：服务可达，但认证失败（" + probeErrSummary(perr) + "）"
			}
			_ = state
			d.setToast(a.probeText)
			d.invalidate()
		})
	}()
}

func probeErrSummary(err error) string {
	if err == nil {
		return "未知"
	}
	if ce, ok := err.(*core.Error); ok && ce.Message != "" {
		return ce.Message
	}
	return err.Error()
}

// atoiPos 解析正整数端口；失败返回 0。
func atoiPos(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// sshHostIndexByID 返回主机在切片中的索引（-1 无）。
func (d *nativeWindow) sshHostIndexByID(id string) int {
	for i := range d.app.ssh.hosts {
		if d.app.ssh.hosts[i].id == id {
			return i
		}
	}
	return -1
}

// sshHostListKey 处理主机列表键盘：↑/↓ 移动选中、Enter 新建会话、PgUp/PgDn 滚动。
func (d *nativeWindow) sshHostListKey(wParam uintptr) bool {
	a := &d.app.ssh
	vis := a.sshVisibleHostOrder()
	if len(vis) == 0 {
		return false
	}
	// 当前选中在可见列表中的位置。
	pos := -1
	for i, hi := range vis {
		if hi == a.hostSel {
			pos = i
			break
		}
	}
	switch wParam {
	case 0x26: // Up
		if pos > 0 {
			a.hostSel = vis[pos-1]
		} else {
			a.hostSel = vis[0]
		}
	case 0x28: // Down
		if pos < 0 {
			a.hostSel = vis[0]
		} else if pos < len(vis)-1 {
			a.hostSel = vis[pos+1]
		}
	case 0x21: // PageUp
		a.hostScroll = max(0, a.hostScroll-3*int(d.px(sshHostRowH)))
		d.invalidate()
		return true
	case 0x22: // PageDown
		a.hostScroll += 3 * int(d.px(sshHostRowH))
		d.invalidate()
		return true
	default:
		// Enter/其它按键交给既有焦点派发（sftp-download / 主机指纹确认等），
		// 避免抢占普通按钮的 Enter 行为。
		return false
	}
	// 选中变化后确保选中行可见。
	d.sshEnsureHostVisible()
	d.invalidate()
	return true
}

// sshEnsureHostVisible 把选中主机滚入可视区（粗略按行估算，绘制帧会再钳位）。
func (d *nativeWindow) sshEnsureHostVisible() {
	a := &d.app.ssh
	if a.hostSel < 0 {
		return
	}
	top, height, ok := a.sshHostRowOffset(a.hostSel)
	if !ok {
		return
	}
	topPx, rowPx := int(d.px(int32(top))), int(d.px(int32(height)))
	viewH := int(a.sidebar.view.Bottom - a.sidebar.view.Top)
	if topPx < a.hostScroll {
		a.hostScroll = topPx
	}
	if viewH > 0 && topPx+rowPx > a.hostScroll+viewH {
		a.hostScroll = topPx + rowPx - viewH
	}
	if a.hostScroll < 0 {
		a.hostScroll = 0
	}
}
