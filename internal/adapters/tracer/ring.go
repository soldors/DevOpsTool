package tracer

import "sync"

// DefaultRingCapacity 是默认环形缓冲上限（约 1 万条，长跑不 OOM）。
const DefaultRingCapacity = 10000

// Ring 是线程安全的固定容量事件环，超限淘汰最旧记录。
type Ring struct {
	mu    sync.RWMutex
	items []TraceEvent
	cap   int
	total int64 // 累计写入数（含已淘汰），用于状态栏「已捕获 N 条」
}

// NewRing 创建容量为 capacity 的环形缓冲（<=0 时使用默认值）。
func NewRing(capacity int) *Ring {
	if capacity <= 0 {
		capacity = DefaultRingCapacity
	}
	return &Ring{cap: capacity, items: make([]TraceEvent, 0, min(capacity, 1024))}
}

// Append 追加事件，超出容量时淘汰最旧记录。
func (r *Ring) Append(events ...TraceEvent) {
	if r == nil || len(events) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = append(r.items, events...)
	r.total += int64(len(events))
	if over := len(r.items) - r.cap; over > 0 {
		// 复制到新底层数组，避免切片反复 append 造成的旧数组驻留。
		kept := make([]TraceEvent, r.cap)
		copy(kept, r.items[over:])
		r.items = kept
	}
}

// Snapshot 返回当前事件的浅拷贝（调用方不得修改元素内部 map/slice）。
func (r *Ring) Snapshot() []TraceEvent {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]TraceEvent, len(r.items))
	copy(out, r.items)
	return out
}

// Len 返回当前保留条数。
func (r *Ring) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.items)
}

// Total 返回累计写入条数。
func (r *Ring) Total() int64 {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.total
}

// Clear 清空缓冲（累计计数一并归零）。
func (r *Ring) Clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.items = r.items[:0]
	r.total = 0
}

// Capacity 返回容量上限。
func (r *Ring) Capacity() int {
	if r == nil {
		return 0
	}
	return r.cap
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
