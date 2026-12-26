package tracer

import "sync"

// DefaultRingCapacity 是默认环形缓冲上限（约 1 万条，长跑不 OOM）。
const DefaultRingCapacity = 10000

// Ring 是线程安全的固定容量事件环，超限淘汰最旧记录。
type Ring struct {
	mu    sync.RWMutex
	start int // 最旧事件的下标，未填满时为 0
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
	r.total += int64(len(events))
	if len(events) >= r.cap {
		r.items = append(r.items[:0], events[len(events)-r.cap:]...)
		r.start = 0
		return
	}
	n := min(len(events), r.cap-len(r.items))
	r.items = append(r.items, events[:n]...)
	for _, ev := range events[n:] {
		r.items[r.start] = ev
		r.start = (r.start + 1) % r.cap
	}
}

// Snapshot 按时间顺序返回独立切片。
func (r *Ring) Snapshot() []TraceEvent { return r.AppendSnapshot(nil) }

// AppendSnapshot 允许绘制线程复用自己的切片，不暴露写入端的数组。
func (r *Ring) AppendSnapshot(dst []TraceEvent) []TraceEvent {
	if r == nil {
		return dst
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	dst = append(dst, r.items[r.start:]...)
	return append(dst, r.items[:r.start]...)
}

// AppendSince 仅拷贝累计写入数 seenTotal 之后的新尾部事件。若期间发生环满覆盖
// （或计数回退/Clear），返回 reset=true 由调用方走全量 Snapshot 重建。
func (r *Ring) AppendSince(seenTotal int64, dst []TraceEvent) (out []TraceEvent, newTotal int64, reset bool) {
	if r == nil {
		return dst, 0, true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	total := r.total
	if seenTotal <= 0 || seenTotal > total || total-seenTotal > int64(r.cap) {
		return dst, total, true
	}
	delta := int(total - seenTotal)
	if delta <= 0 {
		return dst, total, false
	}
	n := len(r.items)
	if delta > n {
		return dst, total, true
	}
	for i := n - delta; i < n; i++ {
		dst = append(dst, r.items[(r.start+i)%n])
	}
	return dst, total, false
}

// SQLBytes estimates retained SQL text without allocating an event snapshot.
func (r *Ring) SQLBytes() uint64 {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var n uint64
	for i := range r.items {
		n += uint64(len(r.items[i].SQL))
	}
	return n
}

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
	clear(r.items)
	r.items = r.items[:0]
	r.start = 0
	r.total = 0
}

// UpdateByID mutates the retained event with the given ID, if present. The
// callback runs while the ring write lock is held and must not re-enter Ring.
func (r *Ring) UpdateByID(id string, fn func(*TraceEvent)) bool {
	if r == nil || id == "" || fn == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.items {
		if r.items[i].ID == id {
			fn(&r.items[i])
			return true
		}
	}
	return false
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
