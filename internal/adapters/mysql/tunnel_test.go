package mysql

import (
	"context"
	"net"
	"strings"
	"testing"

	"opstool/internal/core"
)

type fakeTunnelResolver struct {
	port     int
	ensures  int
	releases int
}

func (f *fakeTunnelResolver) EnsureEphemeralLocal(context.Context, string, string, int) (int, error) {
	f.ensures++
	return f.port, nil
}

func (f *fakeTunnelResolver) ReleaseEphemeralLocal(string, string, int) { f.releases++ }

func TestTunnelMySQLKeepsOriginalHostAndDialsLocalPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			c.Close()
		}
	}()
	fake := &fakeTunnelResolver{port: ln.Addr().(*net.TCPAddr).Port}
	core.RegisterSSHTunnelResolver(fake)
	defer core.UnregisterSSHTunnelResolver(fake)

	target := core.Target{Host: "db.example.com", Port: 3306, TLSMode: core.TLSVerifyFull,
		ConnectUser: "ops", SSHTunnelHostID: "ssh-1"}
	cfg, err := buildRuntimeConfig(target, core.Secrets{"password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "db.example.com:3306" || cfg.TLSConfig != "true" || cfg.DialFunc == nil {
		t.Fatalf("addr=%q tls=%q dial=%v", cfg.Addr, cfg.TLSConfig, cfg.DialFunc != nil)
	}
	conn, err := cfg.DialFunc(context.Background(), "tcp", cfg.Addr)
	if err != nil {
		t.Fatal(err)
	}
	if fake.ensures != 1 {
		t.Fatalf("ensures=%d", fake.ensures)
	}
	_ = conn.Close()
	if fake.releases != 1 {
		t.Fatalf("releases=%d", fake.releases)
	}
	plain, err := buildRuntimeConfig(core.Target{Host: "db.example.com", Port: 3306, ConnectUser: "ops"}, core.Secrets{"password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if plain.DialFunc != nil || !strings.Contains(plain.Addr, "db.example.com:3306") {
		t.Fatalf("non-tunnel config changed: %+v", plain)
	}
}
