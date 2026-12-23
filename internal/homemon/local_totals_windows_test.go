package homemon

import (
	"context"
	"testing"
)

func TestHomeLocalMonitorPopulatesMemoryAndDiskTotals(t *testing.T) {
	s := Local()(context.Background())
	if s.MemoryTotalGB <= 0 || s.MemoryUsedGB <= 0 || s.MemoryUsedGB > s.MemoryTotalGB {
		t.Fatalf("invalid memory totals: used=%.2f total=%.2f", s.MemoryUsedGB, s.MemoryTotalGB)
	}
	if s.DiskTotalGB <= 0 || s.DiskFreeGB < 0 || s.DiskFreeGB > s.DiskTotalGB {
		t.Fatalf("invalid disk totals: free=%.2f total=%.2f", s.DiskFreeGB, s.DiskTotalGB)
	}
	if s.Values[1] < 0 || s.Values[1] > 100 {
		t.Fatalf("invalid memory percent %.2f", s.Values[1])
	}
	if s.Values[2] < 0 || s.Values[2] > 100 {
		t.Fatalf("invalid disk percent %.2f", s.Values[2])
	}
}
