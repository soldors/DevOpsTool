package tnsnet

import (
	"sync"
	"time"
)

const (
	tcpFlagFIN = 0x01
	tcpFlagRST = 0x04
)

// tcpStreamKey is a directional TCP four-tuple.
type tcpStreamKey struct {
	src   string
	sport uint16
	dst   string
	dport uint16
}

func (k tcpStreamKey) reverse() tcpStreamKey {
	return tcpStreamKey{src: k.dst, sport: k.dport, dst: k.src, dport: k.sport}
}

// tcpReassembler reconstructs ordered client→server byte streams. Sequence
// comparisons use RFC 1982 signed difference so uint32 wraparound works.
type tcpReassembler struct {
	mu          sync.Mutex
	streams     map[tcpStreamKey]*tcpStreamState
	maxStreams  int
	idleTimeout time.Duration
	emit        func(key tcpStreamKey, payload []byte)
	onClose     func(key tcpStreamKey)
}

type tcpStreamState struct {
	expected     uint32
	init         bool
	pending      map[uint32][]byte
	pendingBytes int
	lastSeen     time.Time
	fin          bool
}

func newTCPReassembler(emit func(key tcpStreamKey, payload []byte), onClose func(key tcpStreamKey)) *tcpReassembler {
	return &tcpReassembler{
		streams: make(map[tcpStreamKey]*tcpStreamState), maxStreams: 4096,
		idleTimeout: 2 * time.Minute, emit: emit, onClose: onClose,
	}
}

func (r *tcpReassembler) feed(key tcpStreamKey, seq uint32, payload []byte, flags byte, now time.Time) {
	if now.IsZero() {
		now = time.Now()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	st, ok := r.streams[key]
	if !ok {
		// Hot path is O(1): only sweep when a new flow arrives at capacity.
		if len(r.streams) >= r.maxStreams {
			r.evictIdleLocked(now)
			if len(r.streams) >= r.maxStreams {
				r.evictOldestLocked()
			}
		}
		if len(r.streams) >= r.maxStreams {
			return
		}
		st = &tcpStreamState{pending: make(map[uint32][]byte), lastSeen: now}
		r.streams[key] = st
	}
	st.lastSeen = now
	if !st.init {
		st.expected = seq
		st.init = true
	}

	if len(payload) > 0 {
		diff := int32(seq - st.expected)
		if diff < 0 {
			// Retransmission or overlap: drop bytes already delivered.
			overlap := int32(st.expected - seq)
			if overlap >= int32(len(payload)) {
				payload = nil
			} else {
				payload = payload[overlap:]
				seq = st.expected
				diff = 0
			}
		}
		switch {
		case diff > 0:
			// Out-of-order future segment: buffer it; do not advance expected.
			if !queuePending(st, seq, payload) {
				// Buffer pressure: recover by resetting from this segment.
				st.pending = make(map[uint32][]byte)
				st.pendingBytes = 0
				st.expected = seq + uint32(len(payload))
				r.deliverLocked(key, payload)
			}
		case diff == 0:
			st.expected += uint32(len(payload))
			r.deliverLocked(key, payload)
			r.drainPendingLocked(key, st)
		}
	}

	if flags&(tcpFlagFIN|tcpFlagRST) != 0 {
		st.fin = true
	}
	if st.fin && len(st.pending) == 0 {
		delete(r.streams, key)
		if r.onClose != nil {
			r.onClose(key)
		}
	}
}

func queuePending(st *tcpStreamState, seq uint32, payload []byte) bool {
	if existing, ok := st.pending[seq]; ok {
		if len(existing) >= len(payload) {
			return true
		}
		st.pendingBytes -= len(existing)
	}
	if len(st.pending) >= 256 || st.pendingBytes+len(payload) > 1024*1024 {
		if existing, ok := st.pending[seq]; ok {
			st.pendingBytes += len(existing)
		}
		return false
	}
	cp := append([]byte(nil), payload...)
	st.pending[seq] = cp
	st.pendingBytes += len(cp)
	return true
}

func (r *tcpReassembler) drainPendingLocked(key tcpStreamKey, st *tcpStreamState) {
	for {
		next, ok := st.pending[st.expected]
		if !ok {
			// Skip a queued segment that overlaps the expected position.
			var bestSeq uint32
			var best []byte
			found := false
			for seq, data := range st.pending {
				diff := int32(seq - st.expected)
				if diff <= 0 && int32(-diff) < int32(len(data)) {
					candidate := data[-diff:]
					if !found || int32(seq-bestSeq) < 0 {
						bestSeq, best, found = seq, candidate, true
					}
				}
			}
			if !found {
				return
			}
			removed := st.pending[bestSeq]
			delete(st.pending, bestSeq)
			st.pendingBytes -= len(removed)
			if len(best) == 0 {
				continue
			}
			next = best
		} else {
			delete(st.pending, st.expected)
			st.pendingBytes -= len(next)
		}
		st.expected += uint32(len(next))
		r.deliverLocked(key, next)
	}
}

func (r *tcpReassembler) deliverLocked(key tcpStreamKey, payload []byte) {
	if len(payload) == 0 || r.emit == nil {
		return
	}
	r.emit(key, payload)
}

func (r *tcpReassembler) evictIdleLocked(now time.Time) {
	for key, st := range r.streams {
		if now.Sub(st.lastSeen) > r.idleTimeout {
			delete(r.streams, key)
			if r.onClose != nil {
				r.onClose(key)
			}
		}
	}
}

func (r *tcpReassembler) evictOldestLocked() {
	var oldestKey tcpStreamKey
	var oldest time.Time
	first := true
	for key, st := range r.streams {
		if first || st.lastSeen.Before(oldest) {
			oldestKey, oldest, first = key, st.lastSeen, false
		}
	}
	if !first {
		delete(r.streams, oldestKey)
		if r.onClose != nil {
			r.onClose(oldestKey)
		}
	}
}

// sweep drops idle streams. rx loops call feed periodically; this helper is
// also useful for tests that advance time without new packets.
func (r *tcpReassembler) sweep(now time.Time) {
	r.mu.Lock()
	r.evictIdleLocked(now)
	r.mu.Unlock()
}

func (r *tcpReassembler) streamCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.streams)
}
