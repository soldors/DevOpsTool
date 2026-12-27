package tracer

import "sync"

// DefaultRingCapacity 是默认环形缓冲上限（约 1 万条，长跑不 OOM）。
const DefaultRingCapacity = 10000

// DefaultRingMaxBytes 是保留 SQL 文本的默认软字节上限（64 MiB）。
const DefaultRingMaxBytes uint64 = 64 << 20

// Ring 是线程安全的固定容量事件环，超限淘汰最旧记录。
//
// items 是底层槽位（len(items) 是当前物理槽数，按需倍增至 cap），
// start 是最旧有效槽位的下标，count 是有效事件数（0..count-1 为逻辑顺序）。
// 逻辑第 i 条事件位于 items[(start+i)%len(items)]。
type Ring struct {
	mu             sync.RWMutex
	start          int // 最旧有效事件在 items 中的下标
	count          int // 有效事件数（0..len(items)）
	items          []TraceEvent
	cap            int
	generation     uint64 // 每次 Clear 递增，防止新旧累计数相同导致误命中
	total          int64  // 累计写入数（含已淘汰），用于状态栏「已捕获 N 条」
	maxBytes       uint64
	sqlBytes       uint64
	evictedByBytes int64
}

// RingCursor 记录同一个 Ring 的读取位置。累计数和保留条数均属于同一代。
type RingCursor struct {
	generation uint64
	Total      int64
	Size       int
}

func (r *Ring) cursorLocked() RingCursor {
	return RingCursor{generation: r.generation, Total: r.total, Size: r.count}
}

// Cursor 在同一把读锁下取得视图缓存键，无需复制事件。
func (r *Ring) Cursor() RingCursor {
	if r == nil {
		return RingCursor{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cursorLocked()
}

// NewRing 创建容量为 capacity 的环形缓冲（<=0 时使用默认值）。
func NewRing(capacity int) *Ring {
	return NewRingWithLimits(capacity, DefaultRingMaxBytes)
}

// NewRingWithLimits 创建同时受条数 capacity 与 SQL 文本软字节 maxBytes 限制的环。
func NewRingWithLimits(capacity int, maxBytes uint64) *Ring {
	if capacity <= 0 {
		capacity = DefaultRingCapacity
	}
	if maxBytes == 0 {
		maxBytes = DefaultRingMaxBytes
	}
	return &Ring{cap: capacity, maxBytes: maxBytes, items: make([]TraceEvent, min(capacity, 1024))}
}

// growLocked 在 count==len(items)<cap 时把槽位翻倍（最后不超过 cap），
// 并把旧槽位按逻辑顺序线性化复制到新切片、start 归零。
func (r *Ring) growLocked() {
	oldLen := len(r.items)
	if oldLen >= r.cap || r.count != oldLen {
		return
	}
	newLen := oldLen * 2
	if newLen > r.cap {
		newLen = r.cap
	}
	if newLen <= oldLen {
		return
	}
	next := make([]TraceEvent, newLen)
	for i := 0; i < r.count; i++ {
		next[i] = r.items[(r.start+i)%oldLen]
	}
	r.items = next
	r.start = 0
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
		// 大批追加只需保留最后 cap 条。用连续槽位覆盖（不保留旧槽的引用），
		// 这是低频分支；稳态单条 Append 不会进入这里。
		tail := events[len(events)-r.cap:]
		if len(r.items) < r.cap {
			r.items = make([]TraceEvent, r.cap)
		}
		var n uint64
		for i := range tail {
			r.items[i] = tail[i]
			n += uint64(len(tail[i].SQL))
		}
		r.start = 0
		r.count = r.cap
		r.sqlBytes = n
		r.enforceSQLByteLimitLocked()
		return
	}
	for _, ev := range events {
		if r.count == r.cap {
			// 容量满：覆盖最旧槽位，start 前移；count 保持不变。
			old := uint64(len(r.items[r.start].SQL))
			if r.sqlBytes >= old {
				r.sqlBytes -= old
			} else {
				r.sqlBytes = 0
			}
			r.items[r.start] = ev
			r.sqlBytes += uint64(len(ev.SQL))
			r.start = (r.start + 1) % len(r.items)
			continue
		}
		if r.count == len(r.items) {
			r.growLocked()
		}
		idx := (r.start + r.count) % len(r.items)
		r.items[idx] = ev
		r.count++
		r.sqlBytes += uint64(len(ev.SQL))
	}
	r.enforceSQLByteLimitLocked()
}

// enforceSQLByteLimitLocked 按最旧优先原地弹出，至少保留最新 1 条。
// 每次弹出只推进 start/count 并清零槽位，不重建切片：稳态 O(1) 且零分配。
func (r *Ring) enforceSQLByteLimitLocked() {
	for r.maxBytes > 0 && r.sqlBytes > r.maxBytes && r.count > 1 {
		old := uint64(len(r.items[r.start].SQL))
		if r.sqlBytes >= old {
			r.sqlBytes -= old
		} else {
			r.sqlBytes = 0
		}
		r.items[r.start] = TraceEvent{}
		r.start = (r.start + 1) % len(r.items)
		r.count--
		r.evictedByBytes++
	}
}

// EvictedByBytes 返回因 SQL 文本软字节上限被淘汰的累计条数。
func (r *Ring) EvictedByBytes() int64 {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.evictedByBytes
}

// Snapshot 按时间顺序返回独立切片。
func (r *Ring) Snapshot() []TraceEvent { return r.AppendSnapshot(nil) }

// AppendSnapshot 允许绘制线程复用自己的切片，不暴露写入端的数组。
func (r *Ring) AppendSnapshot(dst []TraceEvent) []TraceEvent {
	out, _ := r.AppendSnapshotWithCursor(dst)
	return out
}

// AppendSnapshotWithCursor 同时返回快照和对应的游标，避免两次读取间发生写入或清空。
func (r *Ring) AppendSnapshotWithCursor(dst []TraceEvent) ([]TraceEvent, RingCursor) {
	if r == nil {
		return dst, RingCursor{}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	first := min(r.count, len(r.items)-r.start)
	dst = append(dst, r.items[r.start:r.start+first]...)
	return append(dst, r.items[:r.count-first]...), r.cursorLocked()
}

// AppendSince 兼容仅保存累计数的调用方。首次 Clear 后仅凭条数无法辨别代次，
// 保守返回 reset=true。跨清屏持续增量读取应使用 AppendSinceCursor。
func (r *Ring) AppendSince(seenTotal int64, dst []TraceEvent) (out []TraceEvent, newTotal int64, reset bool) {
	out, cursor, reset := r.AppendSinceCursor(RingCursor{Total: seenTotal}, dst)
	return out, cursor.Total, reset
}

// AppendSinceCursor 仅追加同代未读事件。跨代或未读事件已淘汰时保留 dst，
// 返回 reset=true，调用方需用 AppendSnapshotWithCursor 重建视图。
func (r *Ring) AppendSinceCursor(seen RingCursor, dst []TraceEvent) ([]TraceEvent, RingCursor, bool) {
	if r == nil {
		return dst, RingCursor{}, true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.cursorLocked()
	if seen.generation != now.generation || seen.Total <= 0 || seen.Total > now.Total || now.Total-seen.Total > int64(now.Size) {
		return dst, now, true
	}
	from := r.count - int(now.Total-seen.Total)
	for i := from; i < r.count; i++ {
		dst = append(dst, r.items[(r.start+i)%len(r.items)])
	}
	return dst, now, false
}

// SQLBytes estimates retained SQL text without allocating an event snapshot.
func (r *Ring) SQLBytes() uint64 {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.sqlBytes
}

func (r *Ring) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.count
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

// Clear 清空缓冲（累计计数一并归零）。底层槽位容量保留，便于复用。
func (r *Ring) Clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.items)
	r.generation++
	r.start = 0
	r.count = 0
	r.total = 0
	r.sqlBytes = 0
	r.evictedByBytes = 0
}

// UpdateByID mutates the retained event with the given ID, if present. The
// callback runs while the ring write lock is held and must not re-enter Ring.
func (r *Ring) UpdateByID(id string, fn func(*TraceEvent)) bool {
	if r == nil || id == "" || fn == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := 0; i < r.count; i++ {
		idx := (r.start + i) % len(r.items)
		ev := &r.items[idx]
		if ev.ID != id {
			continue
		}
		before := uint64(len(ev.SQL))
		fn(ev)
		after := uint64(len(ev.SQL))
		if after >= before {
			r.sqlBytes += after - before
		} else if r.sqlBytes >= before-after {
			r.sqlBytes -= before - after
		} else {
			r.sqlBytes = 0
		}
		r.enforceSQLByteLimitLocked()
		return true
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
