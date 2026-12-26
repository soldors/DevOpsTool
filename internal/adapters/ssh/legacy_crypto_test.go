package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	gossh "golang.org/x/crypto/ssh"
	"net"
	"opstool/internal/core"
	"slices"
	"testing"
	"time"
)

func TestLegacyCryptoAlgorithms(t *testing.T) {
	var def gossh.ClientConfig
	def.SetDefaults()
	if (DialOptions{}).LegacyCrypto || (JumpHost{}).LegacyCrypto || slices.Contains(def.KeyExchanges, gossh.InsecureKeyExchangeDH1SHA1) || slices.Contains(def.HostKeyAlgorithms, gossh.KeyAlgoRSA) || slices.Contains(def.Ciphers, gossh.InsecureCipherAES128CBC) {
		t.Fatal("legacy must be opt-in")
	}
	var cfg gossh.ClientConfig
	applyLegacySSHAlgorithms(&cfg)
	cfg.SetDefaults()
	for _, tc := range []struct{ got, base, extra []string }{
		{cfg.KeyExchanges, def.KeyExchanges, []string{"diffie-hellman-group-exchange-sha256", "diffie-hellman-group-exchange-sha1", "diffie-hellman-group1-sha1", "diffie-hellman-group14-sha1"}},
		{cfg.Ciphers, def.Ciphers, []string{"aes128-cbc", "3des-cbc"}},
		{cfg.HostKeyAlgorithms, gossh.SupportedAlgorithms().HostKeys, []string{"ssh-rsa"}},
		{cfg.MACs, def.MACs, []string{"hmac-sha1"}},
	} {
		if len(tc.got) < len(tc.base) || !slices.Equal(tc.got[:len(tc.base)], tc.base) {
			t.Errorf("priority changed: %v", tc.got)
		}
		for _, a := range tc.extra {
			if !slices.Contains(tc.got, a) {
				t.Errorf("missing %s in %v", a, tc.got)
			}
		}
	}
}

func TestLegacyCryptoLoopback(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &gossh.ServerConfig{NoClientAuth: true}
	cfg.KeyExchanges = []string{gossh.InsecureKeyExchangeDH1SHA1}
	cfg.Ciphers = []string{gossh.InsecureCipherAES128CBC}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			raw, e := ln.Accept()
			if e != nil {
				return
			}
			raw.SetDeadline(time.Now().Add(5 * time.Second))
			conn, _, _, e := gossh.NewServerConn(raw, cfg)
			if e == nil {
				conn.Close()
			}
			raw.Close()
		}
	}()
	host, port := splitAddr(ln.Addr().String())
	store := trustFixture(t)
	client := New(store)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	legacy := WithDialOptions(ctx, DialOptions{LegacyCrypto: true})
	info, _, err := client.InspectHostKey(legacy, host, port)
	if !core.IsKind(err, core.ErrHostKey) || info.Fingerprint == "" {
		t.Fatalf("trust prompt: %v", err)
	}
	if err = store.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "test"}
	if _, err = client.Ping(legacy, target(host, port), secrets); err != nil {
		t.Fatal(err)
	}
	if _, err = client.Ping(ctx, target(host, port), secrets); err == nil {
		t.Fatal("opt-in leaked into default connection")
	}
	hop := JumpHost{User: "ops", Host: host, Port: port, Secrets: secrets}
	if c, e := client.dialHop(legacy, hop, DialOptions{LegacyCrypto: true}, nil); e == nil {
		c.Close()
		t.Fatal("target opt-in leaked into jump")
	}
	hop.LegacyCrypto = true
	c, e := client.dialHop(ctx, hop, DialOptions{}, nil)
	if e != nil {
		t.Fatal(e)
	}
	c.Close()
}
