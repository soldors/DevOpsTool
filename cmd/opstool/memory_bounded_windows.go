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

// PROCESS_MEMORY_COUNTERS_EX2 appends SIZE_T PrivateWorkingSetSize and
// ULONG64 SharedCommitUsage to PROCESS_MEMORY_COUNTERS_EX.
// Exact layout size: 56 bytes on 386, 96 bytes on amd64.
type processMemoryCountersEx2 struct {
	processMemoryCountersEx
	privateWorkingSet uintptr
	sharedCommitUsage uint64
}

// readPrivateWorkingSetEX2 是唯一读取 EX2 的系统调用入口，测试可替换它而
// 不必触发真实进程查询。返回值 (privateWorkingSet, 调用是否成功)。
var readPrivateWorkingSetEX2 = func() (uint64, bool) {
	var counters processMemoryCountersEx2
	counters.size = uint32(unsafe.Sizeof(counters))
	ok, _, _ := readProcessCounters.Call(^uintptr(0), uintptr(unsafe.Pointer(&counters)), uintptr(counters.size))
	if ok == 0 {
		return 0, false
	}
	return uint64(counters.privateWorkingSet), true
}

// readWorkingSetForPrivateMemory 是 EX2 不可用时的回退入口。回退到常驻物理
// 工作集 WorkingSetSize；绝不回退到 PrivateUsage（虚拟提交大小）。
var readWorkingSetForPrivateMemory = currentWorkingSet

func currentPrivateMemory() (uint64, bool) {
	if readProcessCounters.Find() != nil {
		return 0, false
	}
	if n, ok := readPrivateWorkingSetEX2(); ok && n > 0 {
		return n, true
	}
	return readWorkingSetForPrivateMemory()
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
