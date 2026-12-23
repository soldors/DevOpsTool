package tnsnet

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestTCPReassemblerOutOfOrderAndSeqWraparound(t *testing.T) {
	key := tcpStreamKey{src: "192.0.2.10", sport: 49152, dst: "192.0.2.20", dport: 1521}
	var mu sync.Mutex
	var out []byte
	r := newTCPReassembler(func(k tcpStreamKey, payload []byte) {
		if k != key {
			t.Errorf("unexpected key %+v", k)
		}
		mu.Lock()
		out = append(out, payload...)
		mu.Unlock()
	}, nil)

	want := []byte("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ!@#$")
	base := uint32(0xFFFFFFF0) // crosses zero after 16 bytes
	// Start with the crossing head, then feed future fragments out-of-order,
	// an overlapping retransmission, and finally the missing middle gap.
	r.feed(key, base, append([]byte(nil), want[:16]...), 0, time.Unix(1, 0))
	r.feed(key, base+24, append([]byte(nil), want[24:40]...), 0, time.Unix(1, 0))
	r.feed(key, base+40, append([]byte(nil), want[40:]...), 0, time.Unix(1, 0))
	r.feed(key, base+24, append([]byte(nil), want[24:34]...), 0, time.Unix(1, 0))
	r.feed(key, base+16, append([]byte(nil), want[16:30]...), 0, time.Unix(1, 0))
	r.feed(key, base+16, append([]byte(nil), want[16:24]...), 0, time.Unix(1, 0))

	mu.Lock()
	got := append([]byte(nil), out...)
	mu.Unlock()
	if !bytes.Equal(got, want) {
		t.Fatalf("reassembled %q, want %q", got, want)
	}
}

func BenchmarkTCPReassemblerFeedInOrder(b *testing.B) {
	const streamCount = 2000
	r := newTCPReassembler(func(tcpStreamKey, []byte) {}, nil)
	payload := []byte("SELECT 1 FROM dual")
	keys := make([]tcpStreamKey, streamCount)
	seqs := make([]uint32, streamCount)
	now := time.Unix(1000, 0)
	for i := 0; i < streamCount; i++ {
		keys[i] = tcpStreamKey{
			src: fmt.Sprintf("10.0.%d.%d", i/254, i%254+1), sport: uint16(10000 + i%50000),
			dst: "10.10.0.1", dport: 1521,
		}
		r.feed(keys[i], 0, payload, 0, now)
		seqs[i] = uint32(len(payload))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		idx := i % streamCount
		r.feed(keys[idx], seqs[idx], payload, 0, now)
		seqs[idx] += uint32(len(payload))
	}
}

func TestTCPReassemblerEvictsClosedAndIdleStreams(t *testing.T) {
	closed := make(map[tcpStreamKey]int)
	var mu sync.Mutex
	r := newTCPReassembler(func(tcpStreamKey, []byte) {}, func(k tcpStreamKey) {
		mu.Lock()
		closed[k]++
		mu.Unlock()
	})
	r.idleTimeout = 30 * time.Millisecond
	now := time.Unix(100, 0)

	finKey := tcpStreamKey{src: "192.0.2.1", sport: 50001, dst: "192.0.2.2", dport: 1521}
	r.feed(finKey, 100, []byte("SELECT 1\n"), 0, now)
	r.feed(finKey, 109, nil, tcpFlagFIN, now)
	if r.streamCount() != 0 {
		t.Fatalf("FIN stream not reclaimed: %d left", r.streamCount())
	}
	rstKey := tcpStreamKey{src: "192.0.2.1", sport: 50002, dst: "192.0.2.2", dport: 1521}
	r.feed(rstKey, 1, []byte("SELECT 2\n"), 0, now)
	r.feed(rstKey, 10, nil, tcpFlagRST, now)
	if r.streamCount() != 0 {
		t.Fatalf("RST stream not reclaimed: %d left", r.streamCount())
	}

	idleKey := tcpStreamKey{src: "192.0.2.3", sport: 50003, dst: "192.0.2.2", dport: 1521}
	r.feed(idleKey, 50, []byte("SELECT 3\n"), 0, now)
	r.sweep(now.Add(31 * time.Millisecond))
	if r.streamCount() != 0 {
		t.Fatalf("idle stream not reclaimed: %d left", r.streamCount())
	}
	mu.Lock()
	defer mu.Unlock()
	if closed[finKey] != 1 || closed[rstKey] != 1 || closed[idleKey] != 1 {
		t.Fatalf("close callbacks = %#v", closed)
	}
}
