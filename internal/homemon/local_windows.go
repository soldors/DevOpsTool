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
		if v, free, total, ok := diskUsage(); ok {
			s.Values[2] = v
			s.DiskFreeGB, s.DiskTotalGB = free, total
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
		var m processMemory
		m.Size = uint32(unsafe.Sizeof(m))
		ok, _, _ := memoryInfo.Call(uintptr(p), uintptr(unsafe.Pointer(&m)), uintptr(m.Size))
		windows.CloseHandle(p)
		if ok != 0 {
			rows = append(rows, Program{Name: windows.UTF16ToString(entry.ExeFile[:]), PID: entry.ProcessID, Threads: entry.Threads, Bytes: uint64(m.WorkingSet)})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Bytes > rows[j].Bytes })
	return rows[:min(len(rows), 30)]
}
