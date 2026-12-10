package ssh

// close_reason.go · 会话关闭原因分类（阶段二修复：区分正常退出/本地断开/意外中断）。
//
// 输出流 EOF 既可能来自远端正常退出，也可能来自网络中断，单凭 EOF 无法判断。
// 这里在适配器内部确知来源：
//   - 本地调用 Session.Close()：本地主动断开 → CloseLocal；
//   - 输出泵读到 EOF 且未由本地关闭标记：远端 shell 正常退出 → CloseRemoteExit；
//   - 输出泵读到非 EOF 错误或连接写入失败：意外传输中断 → CloseInterrupt。
// UI 依据该分类决定是否自动重连（仅 CloseInterrupt 才考虑）。

import (
	"errors"
	"io"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
)

// CloseKind 是会话关闭原因。
type CloseKind string

const (
	CloseRemoteExit CloseKind = "remote-exit" // 远端 shell 正常退出
	CloseLocal      CloseKind = "local"       // 本地主动关闭
	CloseInterrupt  CloseKind = "interrupt"   // 意外网络/传输中断
)

// 关闭原因哨兵错误（携带分类；可被 errors.Is 识别）。
var (
	ErrRemoteExit = core.NewError(core.ErrState, "ssh.remote-exit", "远端会话已正常退出", nil)
	ErrLocalClose = core.NewError(core.ErrCanceled, "ssh.local-close", "会话由本地关闭", nil)
)

// closeCause 把输出泵错误包装为带分类的错误。
// localClosed 表示 Close() 已先行标记关闭（本地断开）。
func closeCause(readErr error, localClosed bool) error {
	if localClosed {
		return ErrLocalClose
	}
	if readErr == nil || errors.Is(readErr, io.EOF) {
		return ErrRemoteExit
	}
	return core.NewError(core.ErrAddress, "ssh.interrupt", "连接意外中断", readErr)
}

// ClassifyClose 依据关闭错误返回分类。nil 视为远端正常退出。
func ClassifyClose(err error) CloseKind {
	if err == nil {
		return CloseRemoteExit
	}
	if errors.Is(err, ErrLocalClose) {
		return CloseLocal
	}
	if errors.Is(err, ErrRemoteExit) {
		return CloseRemoteExit
	}
	return CloseInterrupt
}

// IsUnexpected 报告该关闭是否属于「意外中断」（唯一允许自动重连的情形）。
func IsUnexpected(err error) bool { return ClassifyClose(err) == CloseInterrupt }

// isCleanRemoteExit 判断会话结束是否为远端干净退出：
//   - readErr 不是 EOF（传输错误）→ 不是干净退出；
//   - sess.Wait() 返回 nil 或 *ssh.ExitError（命令退出码）→ 远端 shell 正常结束；
//   - Wait 返回连接类错误（断开）→ 不是干净退出（意外中断）。
func isCleanRemoteExit(readErr, waitErr error) bool {
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return false
	}
	if waitErr == nil {
		return true
	}
	var exitErr *gossh.ExitError
	if errors.As(waitErr, &exitErr) {
		return true
	}
	// ExitMissingError：无 exit-status 的突然断开 → 视为意外中断（非干净退出）。
	return false
}
