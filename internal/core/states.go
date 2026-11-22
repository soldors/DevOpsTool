package core

// RunState 是一次执行任务的生命周期状态。
// 事件与状态语义见开发文档「SQL 状态与操作语义」：
// 连接中/运行中锁定目标，请求取消后进入终态前不再接受新操作。
type RunState string

const (
	RunConnecting      RunState = "connecting"       // 建立连接中
	RunRunning         RunState = "running"          // 语句执行中
	RunCancelRequested RunState = "cancel-requested" // 已请求取消，等待驱动返回
	RunSucceeded       RunState = "succeeded"        // 成功终态（含截断）
	RunFailed          RunState = "failed"           // 失败终态
	RunCanceled        RunState = "canceled"         // 用户取消终态
	RunTimedOut        RunState = "timed-out"        // 超时终态
)

// Terminal 报告状态是否已到达终态；终态之后不再变化。
func (s RunState) Terminal() bool {
	switch s {
	case RunSucceeded, RunFailed, RunCanceled, RunTimedOut:
		return true
	}
	return false
}

// runTransitions 冻结合法状态迁移表；服务必须按此表驱动状态机。
var runTransitions = map[RunState][]RunState{
	RunConnecting:      {RunRunning, RunCancelRequested, RunSucceeded, RunFailed, RunCanceled, RunTimedOut},
	RunRunning:         {RunCancelRequested, RunSucceeded, RunFailed, RunCanceled, RunTimedOut},
	RunCancelRequested: {RunFailed, RunCanceled, RunTimedOut, RunSucceeded},
}

// RunCanTransition 报告从 from 到 to 的迁移是否合法。
func RunCanTransition(from, to RunState) bool {
	if from == to {
		return false
	}
	for _, next := range runTransitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

// BrowseState 是一次对象树加载的状态。
type BrowseState string

const (
	BrowseLoading  BrowseState = "loading"
	BrowseReady    BrowseState = "ready"
	BrowseFailed   BrowseState = "failed"
	BrowseCanceled BrowseState = "canceled"
)

func (s BrowseState) Terminal() bool {
	return s == BrowseReady || s == BrowseFailed || s == BrowseCanceled
}

// TestState 是一次连接测试的状态。
type TestState string

const (
	TestConnecting TestState = "connecting"
	TestSucceeded  TestState = "succeeded"
	TestFailed     TestState = "failed"
	TestCanceled   TestState = "canceled"
	TestTimedOut   TestState = "timed-out"
)

func (s TestState) Terminal() bool {
	return s == TestSucceeded || s == TestFailed || s == TestCanceled || s == TestTimedOut
}

// PermissionState 表示会话真实生效的权限，来自服务端确认而非资产声明。
type PermissionState string

const (
	PermissionReadOnly  PermissionState = "read-only"  // 会话确认只读
	PermissionReadWrite PermissionState = "read-write" // 会话确认可写
	PermissionUnknown   PermissionState = "unknown"    // 尚未确认
	PermissionDenied    PermissionState = "denied"     // 无可用权限
)
