package ssh

// Opt-in real-dependency smoke tests. All are skipped unless OPSTOOL_SSH_LIVE=1
// (and OPSTOOL_SFTP_LIVE=1 for SFTP) plus an explicitly supplied endpoint.
// Use only throwaway hosts/accounts; cleanup is registered with t.Cleanup.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

type smokeSSHEndpoint struct {
	host, user, password string
	port                 int
}

func smokeSSHEndpointFromEnv(t *testing.T, prefix string) smokeSSHEndpoint {
	t.Helper()
	host := strings.TrimSpace(os.Getenv(prefix + "HOST"))
	user := strings.TrimSpace(os.Getenv(prefix + "USER"))
	if host == "" || user == "" {
		t.Skipf("set %sHOST/USER (and %sPASSWORD) to run this smoke test", prefix, prefix)
	}
	port := 22
	if raw := strings.TrimSpace(os.Getenv(prefix + "PORT")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 65535 {
			t.Fatalf("%sPORT is not a valid TCP port: %q", prefix, raw)
		}
		port = n
	}
	return smokeSSHEndpoint{host: host, port: port, user: user, password: os.Getenv(prefix + "PASSWORD")}
}

func smokeSSHStore(t *testing.T) *sshcfg.Store {
	t.Helper()
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatalf("open smoke trust store: %v", err)
	}
	return store
}

func smokeSSHTarget(e smokeSSHEndpoint) (core.Target, core.Secrets) {
	return core.Target{AssetID: core.NewAssetID(), Driver: core.DriverSSH, Host: e.host, Port: e.port, ConnectUser: e.user, ReadOnly: true},
		core.Secrets{"username": e.user, "password": e.password}
}

// smokeSSHConfirm records the observed host key in the throwaway trust store.
// If OPSTOOL_SSH_FINGERPRINT_SHA256 is set it must match exactly.
func smokeSSHConfirm(t *testing.T, ctx context.Context, c *Client, store *sshcfg.Store, e smokeSSHEndpoint) {
	t.Helper()
	info, _, err := c.InspectHostKey(ctx, e.host, e.port)
	if err != nil && !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("inspect host key %s:%d: %v", e.host, e.port, err)
	}
	if info.Fingerprint == "" || info.Algorithm == "" {
		t.Fatalf("host key information empty for %s:%d: %+v", e.host, e.port, info)
	}
	if want := strings.TrimSpace(os.Getenv("OPSTOOL_SSH_FINGERPRINT_SHA256")); want != "" && want != info.Fingerprint {
		t.Fatalf("host fingerprint mismatch: got %s want %s", info.Fingerprint, want)
	}
	if err := store.Confirm(e.host, e.port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatalf("confirm throwaway host key %s:%d: %v", e.host, e.port, err)
	}
}

func TestSmokeSSHDirectAndKeepalive(t *testing.T) {
	if os.Getenv("OPSTOOL_SSH_LIVE") != "1" {
		t.Skip("set OPSTOOL_SSH_LIVE=1 and OPSTOOL_SSH_HOST/PORT/USER/PASSWORD for an explicit real SSH smoke")
	}
	e := smokeSSHEndpointFromEnv(t, "OPSTOOL_SSH_")
	store := smokeSSHStore(t)
	c := New(store)
	target, secrets := smokeSSHTarget(e)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	smokeSSHConfirm(t, ctx, c, store, e)
	if _, err := c.Ping(ctx, target, secrets); err != nil {
		t.Fatalf("direct ssh ping: %v", err)
	}
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()
	_, sess, err := m.Start(ctx, target, secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatalf("start smoke session: %v", err)
	}
	defer sess.Close()
	broken := make(chan struct{}, 1)
	sess.StartKeepalive(250*time.Millisecond, func() {
		select {
		case broken <- struct{}{}:
		default:
		}
	})
	select {
	case <-broken:
		t.Fatal("keepalive reported a broken transport on healthy smoke host")
	case <-time.After(900 * time.Millisecond):
	}
	if _, err := sess.Write([]byte("echo OPSTOOL_SMOKE_OK\n")); err != nil {
		t.Fatalf("write during keepalive smoke: %v", err)
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("close smoke session: %v", err)
	}
	m.Close()
	if m.Count() != 0 {
		t.Fatalf("sessions remained after smoke close: %d", m.Count())
	}
	t.Log("SSH direct + keepalive smoke passed")
}

func TestSmokeSSHJumpHost(t *testing.T) {
	if os.Getenv("OPSTOOL_SSH_LIVE") != "1" {
		t.Skip("set OPSTOOL_SSH_LIVE=1 and OPSTOOL_SSH_HOST/USER/PASSWORD plus OPSTOOL_SSH_JUMP_* for the jump smoke")
	}
	targetEP := smokeSSHEndpointFromEnv(t, "OPSTOOL_SSH_")
	jumpEP := smokeSSHEndpointFromEnv(t, "OPSTOOL_SSH_JUMP_")
	store := smokeSSHStore(t)
	c := New(store)
	target, secrets := smokeSSHTarget(targetEP)
	opts := DialOptions{JumpHosts: []JumpHost{{
		ID: "smoke-jump", Name: "smoke-jump", Host: jumpEP.host, Port: jumpEP.port, User: jumpEP.user,
		Secrets: core.Secrets{"username": jumpEP.user, "password": jumpEP.password},
	}}}
	ctx, cancel := context.WithTimeout(WithDialOptions(context.Background(), opts), 45*time.Second)
	defer cancel()
	// Each unknown hop returns HostKeyPromptError with its own fingerprint.
	for attempt := 0; attempt < 5; attempt++ {
		_, err := c.Ping(ctx, target, secrets)
		if err == nil {
			t.Log("SSH jump-host smoke passed")
			return
		}
		var prompt *HostKeyPromptError
		if !errors.As(err, &prompt) {
			t.Fatalf("jump smoke ping: %v", err)
		}
		if prompt.Fingerprint == "" || prompt.Algorithm == "" {
			t.Fatalf("empty host key prompt for %s:%d", prompt.Host, prompt.Port)
		}
		if err := store.Confirm(prompt.Host, prompt.Port, prompt.Algorithm, prompt.Fingerprint); err != nil {
			t.Fatalf("confirm jump host prompt %s:%d: %v", prompt.Host, prompt.Port, err)
		}
	}
	t.Fatal("jump smoke exhausted host-key confirmation attempts")
}

func TestSmokeSSHLegacyCrypto(t *testing.T) {
	if os.Getenv("OPSTOOL_SSH_LIVE") != "1" || os.Getenv("OPSTOOL_SSH_LEGACY_CRYPTO") != "1" {
		t.Skip("set OPSTOOL_SSH_LIVE=1, OPSTOOL_SSH_LEGACY_CRYPTO=1 and OPSTOOL_SSH_HOST/USER/PASSWORD for the legacy algorithm smoke")
	}
	e := smokeSSHEndpointFromEnv(t, "OPSTOOL_SSH_")
	store := smokeSSHStore(t)
	c := New(store)
	target, secrets := smokeSSHTarget(e)
	ctx, cancel := context.WithTimeout(WithDialOptions(context.Background(), DialOptions{LegacyCrypto: true}), 30*time.Second)
	defer cancel()
	smokeSSHConfirm(t, ctx, c, store, e)
	if _, err := c.Ping(ctx, target, secrets); err != nil {
		t.Fatalf("legacy-crypto SSH smoke: %v", err)
	}
	t.Log("SSH legacy-crypto smoke passed")
}

func TestSmokeSFTPTransferAndDirectoryRefresh(t *testing.T) {
	if os.Getenv("OPSTOOL_SFTP_LIVE") != "1" {
		t.Skip("set OPSTOOL_SFTP_LIVE=1 plus OPSTOOL_SSH_HOST/PORT/USER/PASSWORD and OPSTOOL_SFTP_DIR for the SFTP smoke")
	}
	e := smokeSSHEndpointFromEnv(t, "OPSTOOL_SSH_")
	store := smokeSSHStore(t)
	c := New(store)
	target, secrets := smokeSSHTarget(e)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	smokeSSHConfirm(t, ctx, c, store, e)
	sc, err := c.OpenSFTP(ctx, target, secrets)
	if err != nil {
		t.Fatalf("open SFTP smoke: %v", err)
	}
	defer sc.Close()
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("OPSTOOL_SFTP_DIR")), "/")
	if base == "" {
		t.Skip("OPSTOOL_SFTP_DIR is required; use a dedicated throwaway directory on the test account")
	}
	dir := path.Join(base, fmt.Sprintf("opstool-smoke-%d-%d", os.Getpid(), time.Now().UnixNano()))
	if err := sc.Mkdir(ctx, dir); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	defer func() {
		cleanCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		if err := sc.Remove(cleanCtx, dir, true); err != nil {
			t.Errorf("cleanup SFTP smoke dir %s: %v", dir, err)
		}
	}()
	local := filepath.Join(t.TempDir(), "payload.txt")
	payload := []byte("opstool sftp smoke 中文 payload\n")
	if err := os.WriteFile(local, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	remote := path.Join(dir, "payload.txt")
	if n, err := sc.Upload(ctx, local, remote, UploadOpts{Overwrite: true}, nil); err != nil || n != int64(len(payload)) {
		t.Fatalf("SFTP upload: n=%d err=%v", n, err)
	}
	entries, err := sc.ListDir(dir)
	if err != nil {
		t.Fatalf("ListDir after upload: %v", err)
	}
	if !smokeSFTPHasFile(entries, "payload.txt", int64(len(payload))) {
		t.Fatalf("ListDir did not refresh uploaded file: %+v", entries)
	}
	got, _, _, err := sc.ReadSmallFile(ctx, remote, 1<<20)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("read back SFTP smoke payload: len=%d err=%v", len(got), err)
	}
	t.Logf("SFTP upload/list refresh/readback smoke passed: %s", dir)
}

func smokeSFTPHasFile(entries []FileEntry, name string, size int64) bool {
	for _, e := range entries {
		if e.Name == name && !e.IsDir && e.Size == size {
			return true
		}
	}
	return false
}
