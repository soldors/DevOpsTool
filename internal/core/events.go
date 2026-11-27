package core

import (
	"sync"
	"time"
)

// EventKind 标识事件类别，State 字段使用对应类别的状态值
// （RunState、BrowseState、TestState 等，见 contracts.go 各服务说明）。
type EventKind string

const (
	EventRun         EventKind = "run"          // SQL 执行
	EventBrowse      EventKind = "browse"       // 对象树加载
	EventConnectTest EventKind = "connect-test" // 连接测试
	EventExport      EventKind = "export"       // CSV 导出
	EventHTTPRequest EventKind = "http-request" // API 请求
	EventSSH         EventKind = "ssh"          // SSH 会话
	EventSFTP        EventKind = "sftp"         // SFTP 传输
	EventAudit       EventKind = "audit"        // 审计写入结果
)

// Event 是服务发布给 UI 的统一事件。
//
//   - ID 是归属任务的 ID（RunID/TestID/BrowseID/TransferID/RequestID/SSHID）。
//   - SessionID 为归属查询会话；非 SQL 事件为空。
//   - Generation 回显发起请求时的会话/浏览代次；UI 收到后与当前代次
//     比较，不一致即丢弃（会话换代、窗口销毁后的事件作废）。
//   - Seq 在同一 ID 内单调递增，从 1 开始；终态事件之后不再有同 ID 事件。
//   - At 为事件产生时间；State 为新状态；Err 仅在失败类事件非空。
//   - CorrID/Attempt 是终态事件的最小审计关联（G80）：逻辑身份与链内
//     尝试序号；失败/取消等无载荷终态同样携带，供审计映射按 CorrID
//     对账整条重试链。
type Event struct {
	Kind       EventKind `json:"kind"`
	ID         string    `json:"id"`
	SessionID  SessionID `json:"sessionId,omitempty"`
	Generation uint64    `json:"generation,omitempty"`
	Seq        uint64    `json:"seq"`
	At         time.Time `json:"at"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	Target     *Target   `json:"target,omitempty"`
	State      string    `json:"state"`
	Err        *Error    `json:"err,omitempty"`
	Payload    any       `json:"payload,omitempty"`
	CorrID     string    `json:"corrId,omitempty"`
	Attempt    int       `json:"attempt,omitempty"`
}

// Publisher 是服务发布事件的入口；UI 通过 Subscribe 接收。
type Publisher interface {
	Publish(Event)
}

// Dispatcher 把事件同步分发给全部订阅者。Publish 可在任意 goroutine
// 调用；订阅回调在发布 goroutine 上执行，不得阻塞（UI 应自行投递到
// 主线程，如现有 XC_CallUT / SendMessage 回调路径）。
type Dispatcher struct {
	mu   sync.Mutex
	subs map[int]func(Event)
	seq  map[string]uint64 // 每个 ID 的事件序号
	next int
}

func NewDispatcher() *Dispatcher {
	return &Dispatcher{subs: make(map[int]func(Event)), seq: make(map[string]uint64)}
}

// Subscribe 注册回调，返回的 cancel 注销它；重复取消安全。
func (d *Dispatcher) Subscribe(fn func(Event)) (cancel func()) {
	d.mu.Lock()
	id := d.next
	d.next++
	d.subs[id] = fn
	d.mu.Unlock()
	return func() {
		d.mu.Lock()
		delete(d.subs, id)
		d.mu.Unlock()
	}
}

// Publish 填充序号与时间后分发给所有订阅者。
// 终态事件发送后清理该 ID 的序号，避免长会话下的 map 增长。
func (d *Dispatcher) Publish(ev Event) {
	d.mu.Lock()
	if ev.At.IsZero() {
		ev.At = time.Now()
	}
	d.seq[ev.ID]++
	ev.Seq = d.seq[ev.ID]
	if isTerminalEvent(ev.Kind, ev.State) {
		delete(d.seq, ev.ID)
	}
	subs := make([]func(Event), 0, len(d.subs))
	for _, fn := range d.subs {
		subs = append(subs, fn)
	}
	d.mu.Unlock()
	for _, fn := range subs {
		fn(ev)
	}
}

// Reset 丢弃全部订阅与序号状态；用于窗口销毁后的换代。
func (d *Dispatcher) Reset() {
	d.mu.Lock()
	d.subs = make(map[int]func(Event))
	d.seq = make(map[string]uint64)
	d.mu.Unlock()
}

func isTerminalEvent(kind EventKind, state string) bool {
	switch kind {
	case EventRun:
		return RunState(state).Terminal()
	case EventBrowse:
		return BrowseState(state).Terminal()
	case EventConnectTest:
		return TestState(state).Terminal()
	case EventExport, EventHTTPRequest, EventSFTP:
		// 字符串状态：succeeded/failed/canceled 为终态。
		return state == "succeeded" || state == "failed" || state == "canceled"
	case EventSSH:
		return state == "closed"
	}
	return false
}

// Generation helpers：请求携带代次，事件回显。
// UI 的使用方式见 events_test.go 的示例。
