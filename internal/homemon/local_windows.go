package homemon

import (
	"context"
	"golang.org/x/sys/windows"
	"sort"
	"time"
	"unsafe"
)

type counters struct {
	at                         time.Time
	idle, kernel, user, rx, tx uint64
	cpu, network               bool
}

func readCounters() (v counters) {
	v.at = time.Now()
	v.idle, v.kernel, v.user, v.cpu = systemTimes()
	v.rx, v.tx, v.network = networkBytes()
	return
}
func rates(a, b counters, s *Snapshot) {
	if a.cpu && b.cpu && b.kernel >= a.kernel && b.user >= a.user && b.idle >= a.idle {
		total := b.kernel - a.kernel + b.user - a.user
		idle := b.idle - a.idle
		if total > 0 && total >= idle {
			s.Values[0] = 100 * float64(total-idle) / float64(total)
		}
	}
	if sec := b.at.Sub(a.at).Seconds(); a.network && b.network && sec > 0 && b.tx >= a.tx && b.rx >= a.rx {
		s.Values[3] = float64(b.tx-a.tx) / sec / 1e6
		s.Values[4] = float64(b.rx-a.rx) / sec / 1e6
	}
}
func Local() Source { return localSource(true) }
func WithLocalCharts(db Source) Source {
	local := localSource(false)
	return func(ctx context.Context) Snapshot {
		sample := local(ctx)
		if ctx.Err() != nil {
			return sample
		}
		s := db(ctx)
		copy(s.Database[:], s.Values[:4])
		s.Values = sample.Values
		s.MemoryUsedGB, s.MemoryTotalGB = sample.MemoryUsedGB, sample.MemoryTotalGB
		s.DiskFreeGB, s.DiskTotalGB, s.DiskDrive = sample.DiskFreeGB, sample.DiskTotalGB, sample.DiskDrive
		return s
	}
}
func localSource(list bool) Source {
	var prev counters
	return func(ctx context.Context) Snapshot {
		s := Empty()
		if prev.at.IsZero() {
			prev = readCounters()
			select {
			case <-ctx.Done():
				return s
			case <-time.After(350 * time.Millisecond):
			}
		}
		next := readCounters()
		rates(prev, next, &s)
		prev = next
		if v, used, total, ok := memoryUsage(); ok {
			s.Values[1] = v
			s.MemoryUsedGB, s.MemoryTotalGB = used, total
		}
		if v, free, total, drive, ok := diskUsage(); ok {
			s.Values[2] = v
			s.DiskFreeGB, s.DiskTotalGB, s.DiskDrive = free, total, drive
		}
		if list {
			s.Programs = processes(ctx)
		}
		return s
	}
}

var memoryInfo = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

type processMemory struct {
	Size, Faults     uint32
	Peak, WorkingSet uintptr
	Quotas           [6]uintptr
}

// processMemoryCountersEx2 mirrors PROCESS_MEMORY_COUNTERS_EX2.
// Size is 96 bytes on amd64 and 56 bytes on 386:
// 8 bytes (2 DWORDs) + 9 SIZE_T fields = 80 / 44 bytes through EX, then
// SIZE_T PrivateWorkingSetSize (88 / 48) + ULONG64 SharedCommitUsage (96 / 56).
type processMemoryCountersEx2 struct {
	size, faults                                                                           uint32
	peak, workingSet, qPeakPaged, qPaged, qPeakNonPaged, qNonPaged, pagefile, peakPagefile uintptr
	privateUsage, privateWorkingSet                                                        uintptr
	sharedCommitUsage                                                                      uint64
}

// processPrivateWorkingSetBytes prefers PrivateWorkingSetSize from EX2 and
// falls back to WorkingSet on systems without EX2 support.
func processPrivateWorkingSetBytes(h uintptr) uint64 {
	if h == 0 {
		return 0
	}
	return processBytesFromReaders(h, readEx2PrivateWS, readBasicWS)
}

func readEx2PrivateWS(h uintptr) (uint64, bool) {
	if err := procK32GetProcessMemoryInfo.Find(); err != nil {
		return 0, false
	}
	var m processMemoryCountersEx2
	m.size = uint32(unsafe.Sizeof(m))
	ok, _, _ := procK32GetProcessMemoryInfo.Call(h, uintptr(unsafe.Pointer(&m)), uintptr(m.size))
	return uint64(m.privateWorkingSet), ok != 0
}

func readBasicWS(h uintptr) (uint64, bool) {
	if err := memoryInfo.Find(); err != nil {
		return 0, false
	}
	var m processMemory
	m.Size = uint32(unsafe.Sizeof(m))
	ok, _, _ := memoryInfo.Call(h, uintptr(unsafe.Pointer(&m)), uintptr(m.Size))
	return uint64(m.WorkingSet), ok != 0
}

func processBytesFromReaders(h uintptr, ex2 func(uintptr) (uint64, bool), basic func(uintptr) (uint64, bool)) uint64 {
	if ex2 != nil {
		if n, ok := ex2(h); ok && n > 0 {
			return n
		}
	}
	if basic != nil {
		if n, ok := basic(h); ok {
			return n
		}
	}
	return 0
}

func processes(ctx context.Context) []Program {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(h)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var rows []Program
	for err = windows.Process32First(h, &entry); err == nil && ctx.Err() == nil; err = windows.Process32Next(h, &entry) {
		p, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if e != nil {
			continue
		}
		bytes := processPrivateWorkingSetBytes(uintptr(p))
		windows.CloseHandle(p)
		if bytes > 0 {
			rows = append(rows, Program{Name: windows.UTF16ToString(entry.ExeFile[:]), PID: entry.ProcessID, Threads: entry.Threads, Bytes: bytes})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Bytes > rows[j].Bytes })
	return rows[:min(len(rows), 30)]
}
