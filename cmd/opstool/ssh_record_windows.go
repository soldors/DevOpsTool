package main

// ssh_record_windows.go · SSH 会话日志录制（P2-4）。
//
// 记录器状态挂在 sshSession 上：UI 线程负责开始/停止，输出路径在
// recordMu 下写入 ssh.SessionRecorder。关闭会话/断线/重连/退出窗口时统一
// 停止并等待落盘；重复停止幂等。开始与结束都会写入审计记录，记录日志路径。

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
)

// recordLock 返回会话记录锁（首次使用时分配，sshSession 因此保持可复制）。
func (s *sshSession) recordLock() *sync.Mutex {
	if s.recordMu == nil {
		s.recordMu = &sync.Mutex{}
	}
	return s.recordMu
}

// sshAuditService 返回当前可用的审计服务（live 工作台或 SSH 桥）。
func (d *nativeWindow) sshAuditService() *audit.Service {
	if d == nil {
		return nil
	}
	if d.sshLive != nil && d.sshLive.audit != nil {
		return d.sshLive.audit
	}
	if d.live != nil && d.live.records != nil {
		return d.live.records
	}
	return nil
}

// sshAuditParts 返回会话对应的审计目标、资产与环境。
func (d *nativeWindow) sshAuditParts(sess *sshSession) (string, core.AssetID, core.Environment) {
	if sess == nil {
		return "", "", core.EnvTesting
	}
	if host := d.sshHostByID(sess.hostID); host != nil {
		return auditSSHTarget(*host), core.AssetID(host.id), auditSSHEnv(*host)
	}
	return sess.title, "", core.EnvTesting
}

// sshAuditAppend 写入一条审计记录（去重键为 Module+RefID），并同步历史列表。
func (d *nativeWindow) sshAuditAppend(rec audit.Record) {
	svc := d.sshAuditService()
	if svc == nil {
		return
	}
	appended, err := svc.RecordOnce(rec)
	if appended {
		d.postToUI(func() {
			if d.app == nil {
				return
			}
			d.app.history = append([]historyEntry{auditHistoryEntry(rec)}, d.app.history...)
			d.invalidate()
		})
	} else if err != nil {
		d.postToUI(func() { d.setToast("无法写入审计记录") })
	}
}

// sshRecordingActive 报告会话是否正在录制。
func sshRecordingActive(sess *sshSession) bool {
	if sess == nil {
		return false
	}
	mu := sess.recordLock()
	mu.Lock()
	defer mu.Unlock()
	return sess.recorder != nil
}

// sshRecordingElapsed 返回当前录制时长（未录制时为零）。
func (s *sshSession) sshRecordingElapsed() time.Duration {
	if s == nil {
		return 0
	}
	mu := s.recordLock()
	mu.Lock()
	defer mu.Unlock()
	if s.recorder == nil || s.recordStarted.IsZero() {
		return 0
	}
	return time.Since(s.recordStarted)
}

// sshRecordingTick 在录制期间每秒触发一次重绘，刷新耗时显示。
func (d *nativeWindow) sshRecordingTick(sess *sshSession) {
	time.AfterFunc(time.Second, func() {
		d.postToUI(func() {
			if d.closed {
				return
			}
			if !sshRecordingActive(sess) {
				return
			}
			if d.sshSessionByID(sess.id) == sess {
				d.invalidate()
				d.sshRecordingTick(sess)
			}
		})
	})
}

// sshStartRecording 为已连接会话启动日志录制。已录制时幂等返回 true。
func (d *nativeWindow) sshStartRecording(sess *sshSession) bool {
	if d == nil || sess == nil || sess.status != sshConnected {
		return false
	}
	mu := sess.recordLock()
	mu.Lock()
	if sess.recorder != nil {
		mu.Unlock()
		return true
	}
	hostName := sess.title
	if host := d.sshHostByID(sess.hostID); host != nil && strings.TrimSpace(host.name) != "" {
		hostName = host.name
	}
	rawANSI := false
	dir := defaultSSHLogDir()
	if d.app != nil {
		rawANSI = d.app.settings.SSHLogRawANSI
		dir = d.settingsSSHLogDir()
	}
	rec, err := ssh.NewSessionRecorder(ssh.SessionLogOptions{
		Dir:       dir,
		HostName:  hostName,
		SessionID: sess.id,
		RawANSI:   rawANSI,
		Timestamp: !rawANSI,
	})
	if err != nil {
		mu.Unlock()
		d.setToast("无法开始会话录制：" + sshErrText(err))
		return false
	}
	started := time.Now()
	sess.recorder = rec
	sess.recordStarted = started
	sess.recordPath = rec.Path()
	sess.recordBytes = 0
	path := sess.recordPath
	mu.Unlock()

	target, assetID, env := d.sshAuditParts(sess)
	d.sshAuditAppend(audit.Record{
		ID: core.NewID("audit"), Module: audit.ModuleSSH, Action: "ssh-session-record-start",
		RefID:   fmt.Sprintf("ssh-record-start:%d:%d", sess.id, started.UnixNano()),
		AssetID: assetID, Environment: env, Target: target,
		Source: audit.SourceLocal, State: "started", Message: path,
		StartedAt: started, FinishedAt: time.Now(),
	})
	d.sshRecordingTick(sess)
	return true
}

// sshStopRecording 停止会话录制并落盘；幂等。paths 为本次写入的全部文件。
func (d *nativeWindow) sshStopRecording(sess *sshSession) {
	if sess == nil {
		return
	}
	mu := sess.recordLock()
	mu.Lock()
	rec := sess.recorder
	if rec == nil {
		mu.Unlock()
		return
	}
	started := sess.recordStarted
	bytes := sess.recordBytes
	sess.recorder = nil
	sess.recordStarted = time.Time{}
	sess.recordPath = ""
	sess.recordBytes = 0
	flushErr := rec.Flush()
	closeErr := rec.Close()
	paths := rec.Paths()
	mu.Unlock()

	state := "succeeded"
	message := strings.Join(paths, "; ")
	if flushErr != nil || closeErr != nil {
		state = "failed"
		if flushErr != nil {
			message += " (" + sshErrText(flushErr) + ")"
		} else {
			message += " (" + sshErrText(closeErr) + ")"
		}
	}
	finished := time.Now()
	target, assetID, env := d.sshAuditParts(sess)
	d.sshAuditAppend(audit.Record{
		ID: core.NewID("audit"), Module: audit.ModuleSSH, Action: "ssh-session-record-end",
		RefID:   fmt.Sprintf("ssh-record-end:%d:%d", sess.id, finished.UnixNano()),
		AssetID: assetID, Environment: env, Target: target,
		Source: audit.SourceLocal, State: state, Message: message,
		StartedAt: started, FinishedAt: finished, Duration: finished.Sub(started),
		Counts: map[string]int64{"bytes": bytes},
	})
	if d.app != nil {
		d.invalidate()
	}
}

// sshRecordOutput 把原始终端输出写入当前会话记录器（未录制时无操作）。
func (d *nativeWindow) sshRecordOutput(sess *sshSession, data []byte) {
	if sess == nil || len(data) == 0 {
		return
	}
	mu := sess.recordLock()
	mu.Lock()
	rec := sess.recorder
	if rec != nil {
		if err := rec.Write(data); err == nil {
			sess.recordBytes += int64(len(data))
		}
	}
	mu.Unlock()
}

// sshStopAllRecordings 停止全部会话录制（关闭窗口/释放工作台时调用）。
func (d *nativeWindow) sshStopAllRecordings() {
	if d == nil || d.app == nil {
		return
	}
	for _, sess := range d.app.ssh.sessions {
		d.sshStopRecording(sess)
	}
}

// toggleSSHRecording 工具栏「录制」动作：开始/停止当前活动会话录制。
func (d *nativeWindow) toggleSSHRecording() {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected {
		d.setToast("请先连接会话再开始录制")
		return
	}
	if sshRecordingActive(sess) {
		d.sshStopRecording(sess)
		d.setToast("已停止录制会话日志")
	} else if d.sshStartRecording(sess) {
		d.setToast("已开始录制会话日志")
	}
	d.invalidate()
}

// sshAutoStartRecording 在设置开启时为新连接会话自动开始录制。
func (d *nativeWindow) sshAutoStartRecording(sess *sshSession) {
	if d == nil || d.app == nil || !d.app.settings.SSHLogAutoRecord {
		return
	}
	d.sshStartRecording(sess)
}

// sshRecordingStatusText 返回工具栏录制状态文案。
func sshRecordingStatusText(sess *sshSession) (string, bool) {
	if !sshRecordingActive(sess) {
		return "录制", false
	}
	elapsed := sess.sshRecordingElapsed()
	if elapsed < 0 {
		elapsed = 0
	}
	total := int64(elapsed / time.Second)
	return fmt.Sprintf("%02d:%02d", total/60, total%60), true
}
