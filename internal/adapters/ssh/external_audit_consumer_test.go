package ssh_test

// G-SFTP-FIX · 外部消费包验证：审计回调类型从外部包可调用（使用导出
// 名称 ssh.TaskAuditRequest / ssh.TaskAuditWriteFunc）。
// overlay (external.go) 使用小写 ssh.taskAuditRequest——Go 导出规则要
// 求首字母大写，联审方需更正为 ssh.TaskAuditRequest。

import (
	"testing"

	"opstool/internal/adapters/ssh"
)

func TestExternalAuditConsumerCompiles(t *testing.T) {
	// 外部包可引用导出的回调类型和请求类型。
	var writeFn ssh.TaskAuditWriteFunc = func(req ssh.TaskAuditRequest) (bool, error) {
		_ = req.TransferID
		_ = req.TaskID
		_ = req.Attempt
		return true, nil
	}
	mgr := ssh.NewTransferManager(nil, nil)
	mgr.AttachAudit(writeFn)
	mgr.Close()
}
