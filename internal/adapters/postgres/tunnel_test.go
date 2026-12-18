package postgres

import (
	"context"
	"strings"
	"testing"

	"opstool/internal/core"
)

type fakeTunnelResolver struct {
	port       int
	ensures    int
	releases   int
	lastHostID string
	lastHost   string
	lastPort   int
}

func (f *fakeTunnelResolver) EnsureEphemeralLocal(_ context.Context, sshHostID, host string, port int) (int, error) {
	f.ensures++
	f.lastHostID = sshHostID
	f.lastHost = host
	f.lastPort = port
	return f.port, nil
}

func (f *fakeTunnelResolver) ReleaseEphemeralLocal(_, _ string, _ int) {
	f.releases++
}

func TestTunnelConnConfigKeepsOriginalTLSServerName(t *testing.T) {
	fake := &fakeTunnelResolver{port: 15432}
	core.RegisterSSHTunnelResolver(fake)
	defer core.UnregisterSSHTunnelResolver(fake)

	target := core.Target{
		Host: "db.example.com", Port: 5432, TLSMode: core.TLSVerifyFull,
		ConnectUser: "ops", SSHTunnelHostID: "ssh-1",
	}
	cfg, release, err := buildTunneledConfig(context.Background(), target, core.Secrets{"password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "127.0.0.1" || int(cfg.Port) != 15432 {
		t.Fatalf("tunnel endpoint=%s:%d, want 127.0.0.1:15432", cfg.Host, cfg.Port)
	}
	if cfg.TLSConfig == nil || cfg.TLSConfig.ServerName != "db.example.com" {
		t.Fatalf("TLS server name=%+v, want db.example.com", cfg.TLSConfig)
	}
	for _, fb := range cfg.Fallbacks {
		if fb != nil && fb.TLSConfig != nil && fb.TLSConfig.ServerName != "db.example.com" {
			t.Fatalf("fallback TLS server name=%q", fb.TLSConfig.ServerName)
		}
	}
	dsn, err := BuildConnURL(core.Target{Host: cfg.Host, Port: int(cfg.Port), Database: "postgres", ConnectUser: "ops", TLSMode: core.TLSVerifyFull}, core.Secrets{"password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "127.0.0.1") || strings.Contains(dsn, "db.example.com") {
		t.Fatalf("resolved DSN host mismatch: %s", dsn)
	}
	if fake.ensures != 1 || fake.lastHostID != "ssh-1" || fake.lastHost != "db.example.com" || fake.lastPort != 5432 {
		t.Fatalf("resolver calls=%d host=%q %q:%d", fake.ensures, fake.lastHostID, fake.lastHost, fake.lastPort)
	}
	if release == nil {
		t.Fatal("expected release for tunneled config")
	}
	release()
	if fake.releases != 1 {
		t.Fatalf("release calls=%d", fake.releases)
	}
}
