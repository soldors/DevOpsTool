package oracle

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"opstool/internal/core"
)

// 只在本机读取第一个握手包后关闭，不接收认证数据。
func TestOracleListenerHandshake(t *testing.T) {
	for _, mode := range []string{core.TLSPrefer, core.TLSRequire, core.TLSVerifyFull, core.TLSDisable} {
		t.Run(mode, func(t *testing.T) {
			ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			deadline := time.Now().Add(5 * time.Second)
			ln.SetDeadline(deadline)
			packet := make(chan []byte, 1)
			go func() {
				defer close(packet)
				c, err := ln.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				c.SetDeadline(deadline)
				b := make([]byte, 8192)
				n, err := io.ReadFull(c, b[:5])
				if err == nil {
					size := int(binary.BigEndian.Uint16(b[:2]))
					if b[0] == 22 {
						size = 5 + int(binary.BigEndian.Uint16(b[3:5]))
					}
					if size > 5 && size <= len(b) {
						_, _ = io.ReadFull(c, b[5:size])
					}
				}
				packet <- b[:n]
			}()
			ctx, cancel := context.WithDeadline(context.Background(), deadline)
			defer cancel()
			a := New()
			defer a.CloseAll()
			_, err = a.Ping(ctx, core.Target{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Database: "TEST", TLSMode: mode}, core.Secrets{"username": "testuser", "password": "fakepassword"})
			b := <-packet
			if len(b) < 5 {
				t.Fatalf("missing handshake: %v", err)
			}
			t.Logf("header=% x err=%v", b[:5], err)
			if mode == core.TLSDisable {
				if b[4] != 1 {
					t.Fatal("expected TNS CONNECT")
				}
			} else if b[0] != 22 || b[1] != 3 {
				t.Fatal("expected TLS ClientHello")
			}
			var ce *core.Error
			if !errors.As(err, &ce) || ce.Kind != core.ErrAddress {
				t.Fatalf("unexpected disconnect: %v", err)
			}
		})
	}
}

func TestOracleHandshakeEOF(t *testing.T) {
	for _, err := range []error{io.EOF, io.ErrUnexpectedEOF} {
		var ce *core.Error
		if !errors.As(classify(err, "oracle.ping", nil), &ce) || ce.Kind != core.ErrAddress {
			t.Fatal(ce)
		}
	}
}
