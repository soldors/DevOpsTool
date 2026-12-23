//go:build windows

package tnsnet

import (
	"fmt"
	"sync/atomic"
	"testing"

	"opstool/internal/adapters/tracer"
)

func TestSnifferCachesProcessAttributionPerFlow(t *testing.T) {
	prev := lookupProcessFn
	var calls atomic.Int32
	lookupProcessFn = func(string, uint16, string, uint16) (uint32, string) {
		calls.Add(1)
		return 4321, "client.exe"
	}
	t.Cleanup(func() { lookupProcessFn = prev })

	var events []tracer.TraceEvent
	s := &sniffer{
		cfg:     Config{ServerPort: 1521},
		parsers: make(map[tcpStreamKey]*parser),
		emit:    func(ev tracer.TraceEvent) { events = append(events, ev) },
	}
	key := tcpStreamKey{src: "10.0.0.5", sport: 40001, dst: "10.0.0.9", dport: 1521}
	for i := 0; i < 5; i++ {
		s.flowParse(key, tnsDataPacket(fmt.Sprintf("SELECT %d FROM attribution_t", i)))
		s.flowResponse(key)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("process lookup calls for 5 SQL on one flow = %d, want 1", got)
	}
	if len(events) != 5 {
		t.Fatalf("events = %d, want 5", len(events))
	}
	for i, ev := range events {
		if ev.ClientPID != 4321 || ev.AppName != "client.exe" {
			t.Fatalf("event %d attribution pid=%d app=%q", i, ev.ClientPID, ev.AppName)
		}
	}

	s.flowClosed(key)
	if _, still := s.parsers[key]; still {
		t.Fatal("closed flow kept its cached parser/attribution")
	}
	s.flowParse(key, tnsDataPacket("SELECT 99 FROM attribution_t"))
	s.flowResponse(key)
	if got := calls.Load(); got != 2 {
		t.Fatalf("new flow after close lookup calls = %d, want 2", got)
	}
}
