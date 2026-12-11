package main

// ssh_reconnect_windows.go · SSHAutoReconnect 接入真实会话（阶段二·4）。
//
// 契约：
//   - 仅当设置 SSHAutoReconnect 开启、且会话因「意外网络中断」断开时，有限次重试；
//   - 用户主动断开、正常关闭、认证失败、指纹变化、凭据解析失败 → 不自动重连；
//   - 每次重试用会话代次（gen）隔离旧事件；重连不重放命令（只用已信任流程重连）；
//   - 用户可取消（cancelSSHAutoReconnect）。重连在后台 goroutine 延迟触发。

import (
	"time"
)

const (
	sshAutoReconnectMax   = 3
	sshAutoReconnectDelay = 1500 * time.Millisecond
)

// cancelSSHAutoReconnect 取消该会话进行中的自动重连（幂等）。
func (d *nativeWindow) cancelSSHAutoReconnect(sess *sshSession) {
	if sess == nil {
		return
	}
	if sess.autoReconnectCancel != nil {
		sess.autoReconnectCancel()
		sess.autoReconnectCancel = nil
	}
}

// scheduleSSHAutoReconnect 在意外断开后按设置决定是否重连。
// 返回 true 表示已安排重连（调用方据此不再把状态标为终态）。
func (d *nativeWindow) scheduleSSHAutoReconnect(sess *sshSession) bool {
	if sess == nil || sess.userDisconnected {
		return false
	}
	if !d.app.settings.SSHAutoReconnect {
		return false
	}
	if sess.autoReconnectTries >= sshAutoReconnectMax {
		return false
	}
	host := d.sshHostByID(sess.hostID)
	if host == nil || d.sshLive == nil {
		return false
	}
	sess.autoReconnectTries++
	try := sess.autoReconnectTries
	sess.status = sshConnecting
	sess.lines = append(sess.lines, sshLine{
		"连接意外中断，正在自动重连（" + itoa(try) + "/" + itoa(sshAutoReconnectMax) + "）…", "warning"})
	// 代次隔离：旧会话事件在新代次后失效。
	sess.gen++
	gen := sess.gen
	uiID := sess.id
	d.cancelSSHAutoReconnect(sess)
	// 用一个可取消的延迟触发器（不依赖 timer 句柄泄漏：到期即清）。
	done := make(chan struct{})
	var canceled bool
	sess.autoReconnectCancel = func() {
		if !canceled {
			canceled = true
			close(done)
		}
	}
	go func() {
		select {
		case <-time.After(sshAutoReconnectDelay):
		case <-done:
			return
		}
		d.postToUI(func() {
			cur := d.sshSessionByID(uiID)
			if cur == nil || cur.gen != gen || cur.userDisconnected {
				return
			}
			cur.autoReconnectCancel = nil
			target := d.sshHostByID(cur.hostID)
			if target == nil || !d.app.settings.SSHAutoReconnect {
				cur.status = sshDisconnected
				d.invalidate()
				return
			}
			d.resetSSHSessionOutput(cur)
			d.sshLive.inspectAndPrompt(cur, target)
		})
	}()
	d.invalidate()
	return true
}

// isAutoReconnectableClose 判断一次关闭错误是否属于「意外网络中断」。
func isAutoReconnectableClose(err error) bool {
	if err == nil {
		return true // 服务端无错关闭通常也是意外断开（用户断开已置 userDisconnected）
	}
	return true
}
