package main

// G-TC-M3 · 下载任务恢复操作（显式、按用户触发）。
//
// 取消只作用于当前在途尝试（按 TransferID，内核幂等）；重试保留 TaskID
// 并由内核生成新 TransferID、尝试序号递增；重试前解析凭据并复核任务资
// 产与连接身份——资产删除/身份变化/凭据不可用均明确阻止，防止误连。
// 目标冲突经确认对话框展示实际目标后调用 ReconfirmOverwrite，再重试。
// commit-unknown 恢复材料提示先核对本地文件；成功仅在发布证据支持时由
// 内核判定，界面不代猜。

import (
	"strconv"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

// taskTargetOf 由当前主机记录构造连接目标（与登记时同构，便于比对）。
func taskTargetOf(host sshHost) core.Target {
	port, _ := strconv.Atoi(host.port)
	return core.Target{Host: host.host, Port: port, ConnectUser: host.user}
}

// sshHostForTask 解析任务的当前主机记录（G-TC-FIX1）：任务有冻结资产
// ID 时只按该 ID 查找——原 ID 缺失即返回 nil（同地址/同用户名的新资产
// 不得接管），归属不明确（多条同名匹配）同样拒绝。仅为确实缺少资产 ID
// 的历史记录保留 host:port:user 兼容匹配。调用方在解析凭据、拨号和新尝
// 试登记之前拒绝 nil。
func (d *nativeWindow) sshHostForTask(spec ssh.TransferTaskSpec) *sshHost {
	if string(spec.AssetID) != "" {
		for i := range d.app.ssh.hosts {
			if h := &d.app.ssh.hosts[i]; h.id == string(spec.AssetID) {
				return h
			}
		}
		return nil
	}
	var found *sshHost
	for i := range d.app.ssh.hosts {
		h := &d.app.ssh.hosts[i]
		port, _ := strconv.Atoi(h.port)
		if h.host == spec.Target.Host && port == spec.Target.Port &&
			(spec.Target.ConnectUser == "" || h.user == spec.Target.ConnectUser) {
			if found != nil {
				return nil // 归属不明确：拒绝
			}
			found = h
		}
	}
	return found
}

// selectedTaskView 返回本帧选中任务视图（无选中返回 false）。
func (d *nativeWindow) selectedTaskView() (ssh.TaskView, bool) {
	s := &d.app.ssh
	if s.downloadsSel < 0 || s.downloadsSel >= len(s.downloadsRows) {
		return ssh.TaskView{}, false
	}
	return s.downloadsRows[s.downloadsSel], true
}

// cancelSelectedTask 取消选中任务的当前在途尝试（仅 TransferID；
// 重复点击幂等，迟到事件由终态守卫丢弃）。
func (d *nativeWindow) cancelSelectedTask() {
	v, ok := d.selectedTaskView()
	if !ok || v.InFlight == "" || d.sshLive == nil {
		return
	}
	d.sshLive.cancelTransfer(v.InFlight)
	d.setToast("已请求取消当前尝试")
	d.invalidate()
}

// retryTaskFromCenter 显式重试选中任务：解析凭据前先复核资产归属与连
// 接身份；冻结 spec 原样执行（远端/本地/覆盖授权不变），TaskID 不变。
func (d *nativeWindow) retryTaskFromCenter() {
	s := &d.app.ssh
	v, ok := d.selectedTaskView()
	if !ok {
		return
	}
	if d.sshLive == nil {
		d.setToast("SSH 桥不可用")
		d.invalidate()
		return
	}
	if d.sshLive.taskCenterErr != nil {
		d.setToast("下载任务存储不可用：" + sshErrText(d.sshLive.taskCenterErr))
		d.invalidate()
		return
	}
	switch v.State {
	case ssh.TaskInFlight:
		d.setToast("任务仍在途，可先取消当前尝试")
		d.invalidate()
		return
	case ssh.TaskSucceeded, ssh.TaskIdle:
		d.setToast("任务已交付，无需重试")
		d.invalidate()
		return
	case ssh.TaskConflict:
		if !v.Overwrite {
			// 未重新确认（或任务本就无授权）→ 主推重新确认覆盖入口。
			d.setToast("目标冲突：请先重新确认覆盖授权再重试")
			d.invalidate()
			return
		}
		// 已重新确认（spec.Overwrite=true）：内核复核目标指纹后放行。
	}
	spec, ok := d.sshLive.transfer.TaskSpec(v.TaskID)
	if !ok {
		d.setToast("任务已不存在")
		d.invalidate()
		return
	}
	host := d.sshHostForTask(spec)
	if host == nil {
		d.setToast("任务的资产已删除或不可识别，为防误连已阻止重试")
		d.invalidate()
		return
	}
	if taskTargetOf(*host) != spec.Target {
		d.setToast("连接身份已变化（任务冻结于 " + v.HostDisplay + "）；如需下载新目标请重新发起下载")
		d.invalidate()
		return
	}
	secrets, err := d.sshLive.creds.Resolve(d.sshLive.ctx, core.CredentialRef(host.credRef))
	if err != nil {
		d.setToast("凭据不可用，已阻止重试：" + sshErrText(err))
		d.invalidate()
		return
	}
	id, err := d.sshLive.transfer.RetryTask(d.sshLive.ctx, v.TaskID, secrets, nil)
	if err != nil {
		d.setToast("无法重试：" + sshErrText(err))
		d.invalidate()
		return
	}
	uiID := 0
	if sess := s.activeSession(); sess != nil {
		uiID = sess.id
	}
	d.sshLive.mu.Lock()
	d.sshLive.transfers[id] = transferOwner{uiID: uiID, host: *host, started: time.Now(), taskID: v.TaskID}
	d.sshLive.mu.Unlock()
	d.setToast("已开始重试 " + v.FileName + "（尝试 " + itoa(len(v.Attempts)+1) + "）")
	d.invalidate()
}

// confirmReconfirmOverwrite 展示实际目标并请求确认（测试可注入）。
func (d *nativeWindow) confirmReconfirmOverwrite(localPath string) bool {
	if d.reconfirmOverwriteConfirm != nil {
		return d.reconfirmOverwriteConfirm()
	}
	msg := "目标文件已存在或已变化：\n" + localPath +
		"\n\n重新确认覆盖授权（绑定目标当前内容）？确认后重试将完整替换该文件。"
	return wapi.MessageBoxW(d.hwnd, msg, windowTitle,
		wapi.MB_YesNo|wapi.MB_IconWarning|wapi.MB_DefButton2) == wapi.ID_YES
}

// reconfirmTaskFromCenter 重新绑定覆盖授权（仅冲突终态；G-TC-FIX2）：
// 弹框前读取目标指纹（用户确认时看到的文件），确认后交给内核
// ReconfirmOverwriteConfirmed 条件式复核——确认期间内容变化/被替换/
// 由无到有/无法核验时保留原授权与现有文件并提示重新确认。随后由用户
// 显式重试。
func (d *nativeWindow) reconfirmTaskFromCenter() {
	v, ok := d.selectedTaskView()
	if !ok {
		return
	}
	if v.State != ssh.TaskConflict {
		d.setToast("任务不处于目标冲突状态")
		d.invalidate()
		return
	}
	if d.sshLive == nil || d.sshLive.taskCenterErr != nil {
		d.setToast("任务库不可用")
		d.invalidate()
		return
	}
	confirmed, err := ssh.FingerprintTarget(v.LocalPath)
	if err != nil {
		d.setToast("无法核验目标文件状态：" + sshErrText(err))
		d.invalidate()
		return
	}
	if !d.confirmReconfirmOverwrite(v.LocalPath) {
		d.setToast("已保留目标文件，未重新确认覆盖")
		d.invalidate()
		return
	}
	if err := d.sshLive.transfer.ReconfirmOverwriteConfirmed(v.TaskID, confirmed); err != nil {
		d.setToast(sshErrText(err))
	} else {
		d.setToast("已重新绑定覆盖授权，可重试")
	}
	d.invalidate()
}
