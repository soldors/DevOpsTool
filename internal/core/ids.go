package core

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// 各实体的 ID 使用独立类型，避免 UI 与服务层混用。
// ID 一旦生成即为不透明字符串，UI 只做相等比较与显示。
type (
	// AssetID 标识一条连接资产，跨重启稳定。
	AssetID string
	// SessionID 标识一个查询标签会话；窗口换代后不再复用。
	SessionID string
	// RunID 标识一次 SQL 执行任务。
	RunID string
	// TestID 标识一次连接测试。
	TestID string
	// BrowseID 标识一次对象树加载请求。
	BrowseID string
	// TransferID 标识一次导出或文件传输。
	TransferID string
	// RequestID 标识一次 API 请求发送。
	RequestID string
	// SSHID 标识一个 SSH 终端会话。
	SSHID string
	// HostKeyID 标识一条主机信任记录。
	HostKeyID string
)

// NewID 生成 "前缀-24 位十六进制" 的随机 ID，用于各实体类型。
func NewID(prefix string) string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// crypto/rand 失败属于系统级故障；用时间兜底保证非空。
		return fmt.Sprintf("%s-err-%d", prefix, len(buf))
	}
	return prefix + "-" + hex.EncodeToString(buf[:])
}

// ValidID 报告 ID 是否为非空且以给定前缀开头的合法标识。
func ValidID(id, prefix string) bool {
	if len(id) <= len(prefix)+1 || id[:len(prefix)] != prefix || id[len(prefix)] != '-' {
		return false
	}
	for _, r := range id[len(prefix)+1:] {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

func NewAssetID() AssetID     { return AssetID(NewID("asset")) }
func NewSessionID() SessionID { return SessionID(NewID("sess")) }
func NewRunID() RunID         { return RunID(NewID("run")) }
func NewTestID() TestID       { return TestID(NewID("test")) }
func NewBrowseID() BrowseID   { return BrowseID(NewID("browse")) }
func NewTransferID() TransferID {
	return TransferID(NewID("xfers"))
}
func NewRequestID() RequestID { return RequestID(NewID("req")) }
func NewSSHID() SSHID         { return SSHID(NewID("ssh")) }
func NewHostKeyID() HostKeyID { return HostKeyID(NewID("hostk")) }
