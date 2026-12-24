package main

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// PROCESS_MEMORY_COUNTERS uses DWORD for the first two fields and SIZE_T thereafter.
type workingSetCounters struct {
	size, faults           uint32
	peak, current          uintptr
	quotas                 [4]uintptr
	pagefile, peakPagefile uintptr
}

// K32GetProcessMemoryInfo is exported by kernel32 starting with Windows 7.
var readProcessCounters = syscall.NewLazyDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func currentWorkingSet() (uint64, bool) {
	if readProcessCounters.Find() != nil {
		return 0, false
	}
	var counters workingSetCounters
	counters.size = uint32(unsafe.Sizeof(counters))
	ok, _, _ := readProcessCounters.Call(^uintptr(0), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	return uint64(counters.current), ok != 0
}

// PROCESS_MEMORY_COUNTERS_EX appends one SIZE_T to the original layout.
type processMemoryCountersEx struct {
	workingSetCounters
	privateUsage uintptr
}

func currentPrivateMemory() (uint64, bool) {
	if readProcessCounters.Find() != nil {
		return 0, false
	}
	var counters processMemoryCountersEx
	counters.size = uint32(unsafe.Sizeof(counters))
	ok, _, _ := readProcessCounters.Call(^uintptr(0), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	if ok == 0 {
		return 0, false
	}
	if counters.privateUsage == 0 {
		return uint64(counters.current), counters.current != 0
	}
	return uint64(counters.privateUsage), true
}

func currentPrivateMemoryMB() (uint64, bool) {
	n, ok := currentPrivateMemory()
	return n >> 20, ok
}

type workingSetSample struct {
	mu    sync.Mutex
	next  time.Time
	bytes uint64
	valid bool
}

func (c *workingSetSample) sample(now time.Time, read func() (uint64, bool)) (uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !now.Before(c.next) {
		c.next = now.Add(time.Second)
		if n, ok := read(); ok {
			c.bytes, c.valid = n, true
		}
	}
	return c.bytes >> 20, c.valid
}

func (c *workingSetSample) invalidate() {
	c.mu.Lock()
	c.next = time.Time{}
	c.mu.Unlock()
}

var statusWorkingSet workingSetSample

func resetProcessMemorySample() { statusWorkingSet.invalidate() }

func processMemoryMB() (uint64, bool) {
	return statusWorkingSet.sample(time.Now(), currentPrivateMemory)
}
