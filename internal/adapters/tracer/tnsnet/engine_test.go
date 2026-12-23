package tnsnet

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"opstool/internal/adapters/tracer"
)

func startResponder(t *testing.T, delay time.Duration) (string, <-chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	recv := make(chan []byte, 64)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 64*1024)
				for {
					n, err := c.Read(buf)
					if n > 0 {
						data := append([]byte(nil), buf[:n]...)
						select {
						case recv <- data:
						default:
						}
						if delay > 0 {
							time.Sleep(delay)
						}
						_, _ = c.Write([]byte{0, 10, 6, 0, 0, 0, 0, 0, 0, 0})
					}
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return ln.Addr().String(), recv
}

func newTestProxy(t *testing.T, targetAddr string) *ProxyEngine {
	t.Helper()
	host, portText, err := net.SplitHostPort(targetAddr)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portText)
	eng := NewProxyEngine(Config{ListenPort: 0, TargetHost: host, TargetPort: port, Service: "ORCL"})
	// A short start context is deliberately cancelled immediately: no
	// background pump may retain or depend on it.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	if err := eng.Start(ctx); err != nil {
		cancel()
		t.Fatalf("start proxy: %v", err)
	}
	cancel()
	return eng
}

func writeReadSQL(t *testing.T, conn net.Conn, sql string) time.Time {
	t.Helper()
	start := time.Now()
	if _, err := conn.Write(tnsDataPacket(sql)); err != nil {
		t.Fatalf("client write: %v", err)
	}
	resp := make([]byte, 10)
	if _, err := io.ReadFull(conn, resp); err != nil {
		t.Fatalf("client read response: %v", err)
	}
	return start
}

func waitEvents(t *testing.T, eng *ProxyEngine, want int, timeout time.Duration) []tracer.TraceEvent {
	t.Helper()
	var out []tracer.TraceEvent
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) && len(out) < want {
		evs, err := eng.Poll(context.Background())
		if err != nil {
			t.Fatalf("Poll error: %v", err)
		}
		out = append(out, evs...)
		if len(out) < want {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if len(out) < want {
		t.Fatalf("got %d events, want %d", len(out), want)
	}
	return out
}

func TestProxyEngineEndToEndAndPauseKeepsForwarding(t *testing.T) {
	target, recv := startResponder(t, 60*time.Millisecond)
	eng := newTestProxy(t, target)
	defer eng.Stop(context.Background())
	addr := eng.ListenAddr()
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("ListenAddr = %q", addr)
	}

	// Strictly non-blocking Poll must return (nil,nil) with an already expired
	// context and while the connection is idle.
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	for i := 0; i < 3; i++ {
		start := time.Now()
		evs, err := eng.Poll(expired)
		if err != nil || len(evs) != 0 {
			t.Fatalf("idle Poll = %v, %v", evs, err)
		}
		if time.Since(start) > 100*time.Millisecond {
			t.Fatalf("Poll blocked for %v", time.Since(start))
		}
	}

	client, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	defer client.Close()
	sql1 := "SELECT * FROM HIS_PATIENT WHERE ID = :p_id"
	writeReadSQL(t, client, sql1)
	select {
	case seen := <-recv:
		if string(seen) != string(tnsDataPacket(sql1)) {
			t.Fatalf("forwarded bytes changed: %q", seen)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not receive forwarded packet")
	}
	events := waitEvents(t, eng, 1, 3*time.Second)
	ev := events[0]
	if ev.Engine != tracer.EngineOracle || ev.OracleSample != "TNS 代理" || ev.Kind != tracer.KindSQL {
		t.Fatalf("event metadata = %+v", ev)
	}
	if !strings.Contains(ev.SQL, "HIS_PATIENT") || ev.Executions != 1 || ev.Fingerprint == "" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.DurationMS < 30 || ev.DurationMS > 3000 {
		t.Fatalf("RTT = %.2f ms, want ~60 ms", ev.DurationMS)
	}
	if ev.ClientPID != os.Getpid() || ev.AppName == "" {
		t.Fatalf("client attribution = pid %d app %q, want pid %d", ev.ClientPID, ev.AppName, os.Getpid())
	}
	if ev.Database != "ORCL" || !strings.Contains(ev.Raw["route"], target) {
		t.Fatalf("service/route = %q %q", ev.Database, ev.Raw["route"])
	}
	if !strings.Contains(eng.Notice(), "127.0.0.1:") || !strings.Contains(eng.Notice(), "ORCL") && !strings.Contains(eng.Notice(), ":") {
		t.Fatalf("notice = %q", eng.Notice())
	}

	// Pause: forwarding must continue, but new SQL must not enter events.
	eng.Pause()
	sql2 := "SELECT 2222 FROM pause_keep_alive"
	writeReadSQL(t, client, sql2)
	select {
	case seen := <-recv:
		if string(seen) != string(tnsDataPacket(sql2)) {
			t.Fatal("paused forwarding altered bytes")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("paused connection stopped forwarding")
	}
	time.Sleep(150 * time.Millisecond)
	if evs, err := eng.Poll(expired); err != nil || len(evs) != 0 {
		t.Fatalf("paused Poll = %v, %v", evs, err)
	}
	if !strings.Contains(eng.Notice(), "TNS 代理") {
		t.Fatalf("notice changed while paused: %q", eng.Notice())
	}
	eng.Resume()
	sql3 := "SELECT 3333 FROM after_resume_capture"
	writeReadSQL(t, client, sql3)
	select {
	case seen := <-recv:
		if string(seen) != string(tnsDataPacket(sql3)) {
			t.Fatal("resumed forwarding altered bytes")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("resumed connection stopped forwarding")
	}
	events = waitEvents(t, eng, 1, 3*time.Second)
	if !strings.Contains(events[0].SQL, "after_resume_capture") {
		t.Fatalf("post-resume event = %q", events[0].SQL)
	}

	// Stop is idempotent and immediately releases the listening port.
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	var again net.Listener
	deadline := time.Now().Add(2 * time.Second)
	for {
		again, err = net.Listen("tcp", addr)
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("port %s was not released after Stop: %v", addr, err)
	}
	again.Close()

	t.Run("redirect", func(t *testing.T) {
		makePkt := func(typ byte, text string) []byte {
			pkt := make([]byte, tnsHeaderLen+len(text))
			binary.BigEndian.PutUint16(pkt[0:2], uint16(len(pkt)))
			pkt[4] = typ
			copy(pkt[tnsHeaderLen:], text)
			return pkt
		}
		readPkt := func(c net.Conn) ([]byte, error) {
			hdr := make([]byte, tnsHeaderLen)
			if _, err := io.ReadFull(c, hdr); err != nil {
				return nil, err
			}
			n := int(hdr[0])<<8 | int(hdr[1])
			if n < tnsHeaderLen || n > 1<<20 {
				return nil, io.ErrUnexpectedEOF
			}
			pkt := make([]byte, n)
			copy(pkt, hdr)
			if _, err := io.ReadFull(c, pkt[tnsHeaderLen:]); err != nil {
				return nil, err
			}
			return pkt, nil
		}
		nextLn, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer nextLn.Close()
		nextAddr := nextLn.Addr().String()
		nextHost, nextPort, _ := net.SplitHostPort(nextAddr)
		acceptPkt := makePkt(0x02, "(DESCRIPTION=(CONNECT_DATA=(SERVICE_NAME=ORCL)))")
		nextRecv := make(chan []byte, 8)
		nextConnect := make(chan []byte, 1)
		go func() {
			conn, err := nextLn.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			pkt, err := readPkt(conn)
			if err != nil {
				return
			}
			nextConnect <- pkt
			if _, err := conn.Write(acceptPkt); err != nil {
				return
			}
			for {
				pkt, err := readPkt(conn)
				if err != nil {
					return
				}
				if len(pkt) > tnsHeaderLen && pkt[4] == tnsTypeData {
					select {
					case nextRecv <- pkt:
					default:
					}
					_, _ = conn.Write([]byte{0, 10, 6, 0, 0, 0, 0, 0, 0, 0})
				}
			}
		}()

		redirectText := "(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=" + nextHost + ")(PORT=" + nextPort + ")))"
		redirectPkt := makePkt(tnsTypeRedirect, redirectText)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		firstConnect := make(chan []byte, 1)
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			pkt, err := readPkt(conn)
			if err != nil {
				return
			}
			firstConnect <- pkt
			_, _ = conn.Write(redirectPkt)
			buf := make([]byte, 1024)
			for {
				if _, err := conn.Read(buf); err != nil {
					return
				}
			}
		}()
		eng2 := newTestProxy(t, ln.Addr().String())
		defer eng2.Stop(context.Background())
		client2, err := net.Dial("tcp", eng2.ListenAddr())
		if err != nil {
			t.Fatal(err)
		}
		defer client2.Close()
		connectPkt := makePkt(tnsTypeConnect,
			"(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT="+nextPort+"))(CONNECT_DATA=(SERVICE_NAME=ORCL)))")
		if _, err := client2.Write(connectPkt); err != nil {
			t.Fatal(err)
		}
		// The client must never receive the real-target REDIRECT packet; the
		// proxy swallows it, replays CONNECT upstream, and surfaces ACCEPT.
		_ = client2.SetReadDeadline(time.Now().Add(3 * time.Second))
		gotAccept := make([]byte, len(acceptPkt))
		if _, err := io.ReadFull(client2, gotAccept); err != nil {
			t.Fatalf("read ACCEPT: %v", err)
		}
		if string(gotAccept) != string(acceptPkt) {
			t.Fatalf("client received unexpected packet instead of ACCEPT: typ=%#x bytes=%q", gotAccept[4], gotAccept)
		}
		if gotAccept[4] == tnsTypeRedirect || strings.Contains(string(gotAccept), nextHost) || strings.Contains(string(gotAccept), nextPort) {
			t.Fatal("REDIRECT was leaked to the client")
		}
		_ = client2.SetReadDeadline(time.Time{})
		select {
		case seen := <-firstConnect:
			if string(seen) != string(connectPkt) {
				t.Fatalf("first target got altered CONNECT: %q", seen)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("first target did not receive CONNECT")
		}
		select {
		case seen := <-nextConnect:
			if string(seen) != string(connectPkt) {
				t.Fatalf("redirected target got altered CONNECT replay: %q", seen)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("proxy did not replay CONNECT to redirected target")
		}
		sql := "SELECT 4444 FROM redirected_target"
		writeReadSQL(t, client2, sql)
		select {
		case seen := <-nextRecv:
			if string(seen) != string(tnsDataPacket(sql)) {
				t.Fatalf("redirected target got %q", seen)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("proxy did not forward SQL to second target after redirect")
		}
		evs := waitEvents(t, eng2, 1, 3*time.Second)
		if !strings.Contains(evs[0].SQL, "redirected_target") || !strings.Contains(evs[0].Raw["route"], nextAddr) {
			t.Fatalf("redirected event = %+v", evs[0])
		}
		client2.Close()
		eng2.Stop(context.Background())
		ln.Close()
		wg.Wait()
	})
}

func TestProxyEngineRestartAfterStop(t *testing.T) {
	target, _ := startResponder(t, 0)
	eng := newTestProxy(t, target)
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("restart proxy: %v", err)
	}
	addr := eng.ListenAddr()
	if addr == "" {
		t.Fatal("restarted proxy has no listen address")
	}
	client, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial restarted proxy: %v", err)
	}
	client.Close()
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSnifferEngineRestartAfterStop(t *testing.T) {
	eng := NewSnifferEngine(Config{ServerPort: 1521, Addresses: []string{"127.0.0.1"}})
	if err := eng.Start(context.Background()); err != nil {
		t.Skipf("sniffer unavailable in this environment: %v", err)
	}
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := eng.Start(context.Background()); err != nil {
		t.Fatalf("restart sniffer: %v", err)
	}
	if err := eng.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestProxyLateUpstreamAfterClose(t *testing.T) {
	client, peer := net.Pipe()
	defer peer.Close()
	pc := &proxyConn{client: client}
	pc.closeBoth()
	upstream, remote := net.Pipe()
	defer upstream.Close()
	defer remote.Close()
	pc.registerServer(upstream, false)
	remote.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := remote.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("late upstream was not closed: %v", err)
	}
}

func TestProxyNewRecordingIsClean(t *testing.T) {
	target, _ := startResponder(t, 0)
	e := newTestProxy(t, target)
	ctx := context.Background()
	defer e.Stop(ctx)
	prev := e.current()
	prev.enqueue(tracer.TraceEvent{SQL: "old"})
	e.Pause()
	e.Stop(ctx)
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	prev.paused.Store(false)
	prev.enqueue(tracer.TraceEvent{SQL: "late"})
	prev.markEncrypted()
	events, _ := e.Poll(ctx)
	if len(events) != 0 || !strings.Contains(e.Notice(), "捕获 SQL 0") {
		t.Fatal("previous recording carried over")
	}
	e.current().enqueue(tracer.TraceEvent{SQL: "new"})
	events, _ = e.Poll(ctx)
	if len(events) != 1 || events[0].SQL != "new" {
		t.Fatal("restart still paused")
	}
}

func TestListenerReplyBoundaries(t *testing.T) {
	packet := []byte{0, 11, 0, 0, tnsTypeRedirect, 0, 0, 0, 1, 2, 3}
	other := []byte{0, 8, 0, 0, 2, 0, 0, 0}
	for _, split := range []bool{true, false} {
		var r io.Reader = bytes.NewReader(append(bytes.Clone(packet), other...))
		if split {
			r = iotest.OneByteReader(r)
		}
		for _, want := range [][]byte{packet, other} {
			got, err := readListenerReply(r)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("split=%t got %v err %v", split, got, err)
			}
		}
	}
	for _, bad := range [][]byte{packet[:6], packet[:9], {0, 7, 0, 0, tnsTypeRedirect, 0, 0, 0}} {
		if got, err := readListenerReply(bytes.NewReader(bad)); err == nil || got != nil {
			t.Fatalf("accepted incomplete packet %v", got)
		}
	}
}
