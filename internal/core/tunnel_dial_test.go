package core

import (
	"context"
	"fmt"
	"net"
	"testing"
)

type dialFakeResolver struct {
	port     int
	ensures  int
	releases int
}

func (f *dialFakeResolver) EnsureEphemeralLocal(context.Context, string, string, int) (int, error) {
	f.ensures++
	return f.port, nil
}

func (f *dialFakeResolver) ReleaseEphemeralLocal(string, string, int) { f.releases++ }

func TestTunnelDialReleasesRefOnConnClose(t *testing.T) {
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
	port := ln.Addr().(*net.TCPAddr).Port
	fake := &dialFakeResolver{port: port}
	RegisterSSHTunnelResolver(fake)
	defer UnregisterSSHTunnelResolver(fake)

	target := Target{Host: "db.example.com", Port: 5432, SSHTunnelHostID: "ssh-1"}
	conn, err := SSHTunnelDialContext(target)(context.Background(), "tcp", "db.example.com:5432")
	if err != nil {
		t.Fatal(err)
	}
	if fake.ensures != 1 || fake.releases != 0 {
		t.Fatalf("ensures=%d releases=%d after dial", fake.ensures, fake.releases)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	if fake.releases != 1 {
		t.Fatalf("releases=%d after close, want 1", fake.releases)
	}
	_ = fmt.Sprint(port)
}
