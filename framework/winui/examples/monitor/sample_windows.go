package main

import (
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel       = syscall.NewLazyDLL("kernel32.dll")
	systemTimes  = kernel.NewProc("GetSystemTimes")
	memoryStatus = kernel.NewProc("GlobalMemoryStatusEx")
	freeSpace    = kernel.NewProc("GetDiskFreeSpaceExW")
	systemDir    = sync.OnceValue(func() string {
		var buf [syscall.MAX_PATH]uint16
		n, _, _ := kernel.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 || n >= uintptr(len(buf)) {
			return ""
		}
		return syscall.UTF16ToString(buf[:n])
	})
	networkAPI = sync.OnceValues(func() (*syscall.LazyProc, *syscall.LazyProc) {
		if systemDir() == "" {
			return nil, nil
		}
		lib := syscall.NewLazyDLL(filepath.Join(systemDir(), "iphlpapi.dll"))
		read, free := lib.NewProc("GetIfTable2"), lib.NewProc("FreeMibTable")
		if read.Find() != nil || free.Find() != nil {
			return nil, nil
		}
		return read, free
	})
)

type counters struct {
	when                             time.Time
	idle, kernel, user               uint64
	physical, available, total, free uint64
	adapters                         map[uint64]traffic
}

type traffic struct{ rx, tx uint64 }

func measure() counters {
	var c counters
	c.when = time.Now()
	if ok, _, _ := systemTimes.Call(uintptr(unsafe.Pointer(&c.idle)), uintptr(unsafe.Pointer(&c.kernel)), uintptr(unsafe.Pointer(&c.user))); ok == 0 {
		c.kernel, c.user, c.idle = 0, 0, 0
	}
	var m struct {
		length, load     uint32
		total, available uint64
		_                [5]uint64
	}
	m.length = uint32(unsafe.Sizeof(m))
	if ok, _, _ := memoryStatus.Call(uintptr(unsafe.Pointer(&m))); ok != 0 {
		c.physical, c.available = m.total, m.available
	}
	if dir := systemDir(); dir != "" {
		path, _ := syscall.UTF16PtrFromString(dir)
		if ok, _, _ := freeSpace.Call(uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&c.total)), uintptr(unsafe.Pointer(&c.free))); ok == 0 {
			c.total, c.free = 0, 0
		}
	}
	c.adapters = network()
	return c
}

// MIB_IF_ROW2 has identical offsets on Windows x86 and x64. Explicit padding
// keeps the 64-bit link counters aligned even with 386's Go ABI.
type interfaceRow struct {
	luid                                                  uint64
	index                                                 uint32
	guid                                                  [16]byte
	alias, description                                    [257]uint16
	addressLength                                         uint32
	address, permanent                                    [32]byte
	mtu, kind, tunnel, media, physical, access, direction uint32
	flags                                                 [4]byte
	oper, admin, connected                                uint32
	networkGUID                                           [16]byte
	connection                                            uint32
	_                                                     uint32
	txSpeed, rxSpeed                                      uint64
	rx                                                    uint64
	_                                                     [8]uint64
	tx                                                    uint64
	_                                                     [8]uint64
}

func network() map[uint64]traffic {
	read, free := networkAPI()
	if read == nil {
		return nil
	}
	var table *struct {
		count, pad uint32
		first      interfaceRow
	}
	if code, _, _ := read.Call(uintptr(unsafe.Pointer(&table))); code != 0 || table == nil {
		return nil
	}
	defer free.Call(uintptr(unsafe.Pointer(table)))
	active := make(map[uint64]traffic)
	for _, r := range unsafe.Slice(&table.first, table.count) {
		if r.oper == 1 && r.kind != 24 && r.kind != 131 && r.tunnel == 0 {
			active[r.luid] = traffic{r.rx, r.tx}
		}
	}
	return active
}

const (
	cpu = iota
	memory
	disk
	down
	up
	series
)

type sample struct {
	interval              time.Duration
	disconnected          bool
	when                  time.Time
	values                [series]float64
	valid                 [series]bool
	totalMemory, freeDisk uint64
}

func differenceAt(prev, c counters, interval time.Duration) sample {
	s := sample{when: c.when, totalMemory: c.physical, freeDisk: c.free, interval: interval, disconnected: prev.when.IsZero()}
	if c.physical > 0 && c.available <= c.physical {
		s.values[memory] = 100 * float64(c.physical-c.available) / float64(c.physical)
		s.valid[memory] = true
	}
	if c.total > 0 && c.free <= c.total {
		s.values[disk] = 100 * float64(c.total-c.free) / float64(c.total)
		s.valid[disk] = true
	}
	seconds := c.when.Sub(prev.when).Seconds()
	if prev.when.IsZero() || seconds <= 0 || seconds > 3*interval.Seconds() {
		return s
	}
	if prev.kernel > 0 && c.kernel >= prev.kernel && c.user >= prev.user && c.idle >= prev.idle {
		total := c.kernel - prev.kernel + (c.user - prev.user)
		idle := c.idle - prev.idle
		if total > 0 && total >= idle {
			s.values[cpu] = 100 * float64(total-idle) / float64(total)
			s.valid[cpu] = true
		}
	}
	// Difference each live adapter independently. A device joining, leaving
	// or resetting its counters must not produce a spurious traffic spike.
	for id, now := range c.adapters {
		if old, ok := prev.adapters[id]; ok && now.rx >= old.rx && now.tx >= old.tx {
			s.values[down] += float64(now.rx-old.rx) / 1e6 / seconds
			s.values[up] += float64(now.tx-old.tx) / 1e6 / seconds
			s.valid[down], s.valid[up] = true, true
		}
	}
	return s
}
