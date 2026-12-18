package mssql

import (
	"context"
	"net"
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

func TestTunnelMSSQLDialerAndPoolIdentity(t *testing.T) {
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

	target := core.Target{Host: "db.example.com", Port: 1433, ConnectUser: "sa",
		TLSMode: core.TLSVerifyFull, SSHTunnelHostID: "ssh-1"}
	spec, err := resolveConnectionSpec(target, core.Secrets{"password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.tunnel != "ssh-1" || spec.server != "tcp:db.example.com,1433" {
		t.Fatalf("spec=%+v", spec)
	}
	plainSpec, _ := resolveConnectionSpec(core.Target{Host: "db.example.com", Port: 1433, ConnectUser: "sa"}, core.Secrets{"password": "pw"})
	if identityKey(identityFor(spec)) == identityKey(identityFor(plainSpec)) {
		t.Fatal("pool identity must include tunnel host id")
	}
	conn, err := (tunnelDialer{target: target}).DialContext(context.Background(), "tcp", "db.example.com:1433")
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
}
