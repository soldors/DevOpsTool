//go:build windows

package tnsnet

import (
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"opstool/internal/adapters/tracer"
)

// sioRcvall is SIO_RCVALL (ReceiveAll), the same IOCTL SQLTracker uses.
const sioRcvall = 0x98000001

var procWSAIoctl = windows.NewLazySystemDLL("ws2_32.dll").NewProc("WSAIoctl")

// lookupProcessFn is injectable for tests; production resolves the real table.
var lookupProcessFn = lookupProcess

const (
	attributionMaxMisses   = 2
	attributionMinRetryGap = time.Second
)

type sniffStats struct {
	sockets, serverPort               int64
	ipPkts, tcpSegments, portSegments int64
	reasmBytes, captured              int64
}

type sniffer struct {
	cfg       Config
	mu        sync.Mutex
	wg        sync.WaitGroup
	sockets   []windows.Handle
	parsers   map[tcpStreamKey]*parser
	closed    atomic.Bool
	reasm     *tcpReassembler
	sweepStop chan struct{}
	emit      func(ev tracer.TraceEvent)
	onEncrypt func()

	ipPkts       atomic.Int64
	tcpSegments  atomic.Int64
	portSegments atomic.Int64
	reasmBytes   atomic.Int64
	captured     atomic.Int64
}

func startSniffer(cfg Config, emit func(ev tracer.TraceEvent), onEncrypt func()) (*sniffer, error) {
	if emit == nil {
		return nil, fmt.Errorf("嗅探事件回调为空")
	}
	if cfg.ServerPort <= 0 {
		cfg.ServerPort = 1521
	}
	addresses := cfg.Addresses
	if len(addresses) == 0 {
		addresses = LocalIPv4Addresses()
		if len(addresses) == 0 {
			return nil, fmt.Errorf("未找到本机非回环 IPv4 地址，无法启动网络嗅探：请以管理员身份运行 OpsTool，或改用免管理员的「TNS 代理」/「本机 OCI」模式")
		}
	}
	s := &sniffer{cfg: cfg, parsers: make(map[tcpStreamKey]*parser), emit: emit, onEncrypt: onEncrypt}
	s.reasm = newTCPReassembler(s.flowBytes, s.flowClosed)
	started := 0
	var lastErr error
	for _, addr := range addresses {
		h, err := openRcvallSocket(addr)
		if err != nil {
			lastErr = err
			continue
		}
		s.mu.Lock()
		s.sockets = append(s.sockets, h)
		s.mu.Unlock()
		s.wg.Add(1)
		go func(h windows.Handle) {
			defer s.wg.Done()
			s.rxLoop(h)
		}(h)
		started++
	}
	if started == 0 {
		detail := ""
		if lastErr != nil {
			detail = "（" + lastErr.Error() + "）"
		}
		return nil, fmt.Errorf("打开网络嗅探失败：需要管理员权限（Win32 Raw Socket SIO_RCVALL）。请以管理员身份运行 OpsTool，或改用免管理员的「TNS 代理」/「本机 OCI」模式。%s", detail)
	}
	s.sweepStop = make(chan struct{})
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-s.sweepStop:
				return
			case <-ticker.C:
				s.reasm.sweep(time.Now())
			}
		}
	}()
	return s, nil
}

func openRcvallSocket(addr string) (windows.Handle, error) {
	h, err := windows.Socket(windows.AF_INET, windows.SOCK_RAW, windows.IPPROTO_IP)
	if err != nil {
		return 0, err
	}
	var sin windows.SockaddrInet4
	if ip := net.ParseIP(addr).To4(); ip != nil {
		copy(sin.Addr[:], ip)
	}
	if err := windows.Bind(h, &sin); err != nil {
		windows.Closesocket(h)
		return 0, err
	}
	var in, out uint32
	on := uint32(1)
	r1, _, callErr := procWSAIoctl.Call(
		uintptr(h), sioRcvall,
		uintptr(unsafe.Pointer(&on)), 4,
		uintptr(unsafe.Pointer(&out)), 4,
		uintptr(unsafe.Pointer(&in)), 0, 0)
	if r1 != 0 {
		windows.Closesocket(h)
		return 0, fmt.Errorf("WSAIoctl(SIO_RCVALL) 失败（需要管理员权限）: %v", callErr)
	}
	return h, nil
}

func (s *sniffer) stop() {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return
	}
	if s.sweepStop != nil {
		close(s.sweepStop)
	}
	s.mu.Lock()
	for _, h := range s.sockets {
		windows.Closesocket(h)
	}
	s.sockets = nil
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	s.mu.Lock()
	s.parsers = make(map[tcpStreamKey]*parser)
	s.mu.Unlock()
}

func (s *sniffer) snapshot() sniffStats {
	s.mu.Lock()
	sockets := int64(len(s.sockets))
	s.mu.Unlock()
	return sniffStats{
		sockets: sockets, serverPort: int64(s.cfg.ServerPort),
		ipPkts: s.ipPkts.Load(), tcpSegments: s.tcpSegments.Load(),
		portSegments: s.portSegments.Load(), reasmBytes: s.reasmBytes.Load(),
		captured: s.captured.Load(),
	}
}

func (s *sniffer) rxLoop(h windows.Handle) {
	buf := make([]byte, 65536)
	for {
		n, _, err := windows.Recvfrom(h, buf, 0)
		if err != nil {
			if s.closed.Load() {
				return
			}
			return
		}
		if s.closed.Load() {
			return
		}
		if n > 0 {
			s.processPacket(buf[:n])
		}
	}
}

func (s *sniffer) processPacket(packet []byte) {
	if len(packet) < 20 || packet[0]>>4 != 4 {
		return
	}
	total := int(binary.BigEndian.Uint16(packet[2:4]))
	if total >= 20 && total < len(packet) {
		packet = packet[:total]
	}
	ihl := int(packet[0]&0x0F) * 4
	if ihl < 20 || len(packet) < ihl+20 || packet[9] != 6 {
		return
	}
	s.ipPkts.Add(1)
	srcIP, dstIP := net.IPv4(packet[12], packet[13], packet[14], packet[15]), net.IPv4(packet[16], packet[17], packet[18], packet[19])
	tcp := packet[ihl:]
	srcPort := int(binary.BigEndian.Uint16(tcp[0:2]))
	dstPort := int(binary.BigEndian.Uint16(tcp[2:4]))
	seq := binary.BigEndian.Uint32(tcp[4:8])
	thl := int(tcp[12]>>4) * 4
	if thl < 20 || len(tcp) < thl {
		return
	}
	flags := tcp[13]
	payload := tcp[thl:]
	s.tcpSegments.Add(1)
	if dstPort == s.cfg.ServerPort || srcPort == s.cfg.ServerPort {
		s.portSegments.Add(1)
		key := tcpStreamKey{src: srcIP.String(), sport: uint16(srcPort), dst: dstIP.String(), dport: uint16(dstPort)}
		s.reasm.feed(key, seq, payload, flags, time.Now())
	}
}

func (s *sniffer) flowBytes(key tcpStreamKey, payload []byte) {
	s.reasmBytes.Add(int64(len(payload)))
	if int(key.dport) != s.cfg.ServerPort {
		if int(key.sport) == s.cfg.ServerPort {
			s.flowResponse(key.reverse())
		}
		return
	}
	s.flowParse(key, payload)
}

func (s *sniffer) flowParse(key tcpStreamKey, payload []byte) {
	s.mu.Lock()
	p, ok := s.parsers[key]
	if !ok {
		if len(s.parsers) >= 4096 {
			s.evictOldestParserLocked()
		}
		p = newParser(func(sql string, params []tracer.Param, durationMS float64, now time.Time) {
			s.emitSQL(key, p, p.serviceOf(), sql, params, durationMS, now)
		})
		p.onEncrypt = s.onEncrypt
		p.setTarget(net.JoinHostPort(key.dst, strconv.Itoa(int(key.dport))))
		s.parsers[key] = p
	}
	s.mu.Unlock()
	p.feed(payload)
}

func (s *sniffer) evictOldestParserLocked() {
	var oldestKey tcpStreamKey
	var oldest time.Time
	first := true
	for k, p := range s.parsers {
		t := p.lastActivity()
		if first || t.Before(oldest) {
			oldestKey, oldest, first = k, t, false
		}
	}
	if !first {
		delete(s.parsers, oldestKey)
	}
}

func (s *sniffer) flowResponse(key tcpStreamKey) {
	s.mu.Lock()
	p := s.parsers[key]
	s.mu.Unlock()
	if p != nil {
		p.response(time.Now())
	}
}

func (s *sniffer) flowClosed(key tcpStreamKey) {
	s.mu.Lock()
	delete(s.parsers, key)
	delete(s.parsers, key.reverse())
	s.mu.Unlock()
}

// flowProcess caches process attribution per TCP flow/parser. A resolved hit is
// reused for the lifetime of the flow; misses retry at most once after >=1s.
func (s *sniffer) flowProcess(p *parser, key tcpStreamKey) (uint32, string) {
	lookup := lookupProcessFn
	if lookup == nil {
		lookup = lookupProcess
	}
	if p == nil {
		return lookup(key.src, key.sport, key.dst, intPort(key.dport))
	}
	p.attrMu.Lock()
	if p.attrResolved {
		pid, app := p.attrPID, p.attrApp
		p.attrMu.Unlock()
		return pid, app
	}
	now := time.Now()
	if p.attrMisses > 0 && (p.attrMisses >= attributionMaxMisses || now.Sub(p.attrLastTry) < attributionMinRetryGap) {
		pid, app := p.attrPID, p.attrApp
		p.attrMu.Unlock()
		return pid, app
	}
	p.attrLastTry = now
	p.attrMu.Unlock()

	pid, app := lookup(key.src, key.sport, key.dst, intPort(key.dport))
	p.attrMu.Lock()
	if pid != 0 {
		p.attrPID, p.attrApp, p.attrResolved = pid, app, true
	} else {
		p.attrMisses++
	}
	pid, app = p.attrPID, p.attrApp
	p.attrMu.Unlock()
	return pid, app
}

func (s *sniffer) emitSQL(key tcpStreamKey, p *parser, service, sql string, params []tracer.Param, durationMS float64, now time.Time) {
	if s.closed.Load() {
		return
	}
	pid, app := s.flowProcess(p, key)
	route := net.JoinHostPort(key.src, strconv.Itoa(int(key.sport))) + " → " + net.JoinHostPort(key.dst, strconv.Itoa(int(key.dport)))
	ev := buildNetworkEvent(tracer.ModeOracleSniff, sql, params, durationMS, now, key.src, pid, app, service, route)
	s.captured.Add(1)
	s.emit(ev)
}

func intPort(port uint16) uint16 { return port }
