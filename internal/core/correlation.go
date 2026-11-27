package core

// G79 · 归属链契约：逻辑身份（CorrID）与尝试序号（Attempt）。
//
//   - 事件 ID 是运行身份（RequestID/TransferID，每次尝试独立）；
//   - CorrID 是逻辑身份（HTTP→冻结请求 ID；SFTP→任务 TaskID），
//     重试链的全部尝试共享同一 CorrID，供审计对账；
//   - 终态载荷可实现 Correlated 声明归属链；载荷只有 ID，无秘密值。

// AttemptInfo 是终态事件载荷声明的归属链信息。
type AttemptInfo struct {
	CorrID  string // 逻辑身份（重试链共享）
	Attempt int    // 链内尝试序号（1 起；0 = 未知）
}

// Correlated 由终态事件载荷实现，声明归属链（审计侧按接口解耦）。
type Correlated interface {
	AuditCorrelation() AttemptInfo
}
