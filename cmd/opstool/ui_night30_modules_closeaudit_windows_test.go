package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/credentials"
)

func TestNight30G59CloseAuditsLiveTransfers(t *testing.T) {
	const (
		user       = "ops"
		password   = "fixture-password"
		credential = "cred://ssh/night30"
		remoteName = "in-flight.log"
		remoteSize = 2 * 1024 * 1024
		original   = "previous complete download"
	)

	srv := fxtest.NewSSHServer(t, user, password)
	remoteDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(remoteDir, remoteName), make([]byte, remoteSize), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.SetSFTPRoot(remoteDir)
	releaseSFTP := make(chan struct{})
	srv.GateSFTPOutput(256*1024, releaseSFTP)
	defer func() {
		if releaseSFTP != nil {
			close(releaseSFTP)
		}
	}()

	httpStarted, httpCanceled, stopHTTP := make(chan struct{}), make(chan struct{}), make(chan struct{})
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(httpStarted)
		select {
		case <-r.Context().Done():
			close(httpCanceled)
		case <-stopHTTP:
		}
	}))
	defer httpServer.Close()
	defer close(stopHTTP)

	dataDir := t.TempDir()
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if err := d.initLive(dataDir); err != nil {
		t.Fatal(err)
	}
	closeWorkbench := func() {
		d.eventMu.Lock()
		d.closed = true
		d.pending = nil
		d.eventMu.Unlock()
		d.cancelWindowWork()
		if d.sshLive != nil {
			d.sshLive.close()
		}
		d.closeLiveBoth()
	}
	defer func() {
		if !d.closed {
			closeWorkbench()
		}
	}()
	if d.live.api == nil || d.sshLive == nil {
		t.Fatal("expected live API and SSH bridges")
	}
	if err := d.live.creds.Put(credential, credentials.KindUserPass, map[string]string{"username": user, "password": password}); err != nil {
		t.Fatal(err)
	}
	hostName, port := srv.HostPort()
	if err := d.sshLive.trust.Confirm(hostName, port, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	host := sshHost{id: "night30", name: "night30", host: hostName, port: itoa(port), user: user, credRef: credential, env: envTest, live: true}
	session := &sshSession{id: 1, gen: 1, hostID: host.id, status: sshConnecting, sftpTrans: &sftpTransfer{pending: true}}
	d.app.ssh.hosts = []sshHost{host}
	d.app.ssh.sessions = []*sshSession{session}
	d.sshLive.startSession(session, &host)
	if !drainUntil(t, d, func() bool {
		d.sshLive.mu.Lock()
		defer d.sshLive.mu.Unlock()
		return d.sshLive.uiToSSH[session.id] != "" && srv.ActiveSessions() == 1
	}, 5*time.Second) {
		t.Fatal("SSH session did not reach connected state")
	}

	requestURL := httpServer.URL + "/wait-for-close"
	d.sendLiveAPI(1, apiSendSnapshot{method: "GET", url: requestURL, auth: "none"})
	select {
	case <-httpStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("API request never reached loopback")
	}
	destinationDir := t.TempDir()
	destination := filepath.Join(destinationDir, remoteName)
	if err := os.WriteFile(destination, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	transferID, err := d.sshLive.download(session, &host, remoteName, destination, true)
	if err != nil {
		t.Fatal(err)
	}
	tempPattern := filepath.Join(destinationDir, ".sftpdl-*")
	var partialBytes int64
	if !drainUntil(t, d, func() bool {
		files, _ := filepath.Glob(tempPattern)
		if len(files) != 1 {
			return false
		}
		info, err := os.Stat(files[0])
		if err != nil {
			return false
		}
		partialBytes = info.Size()
		return partialBytes > 0 && partialBytes < remoteSize && srv.ActiveSessions() >= 2
	}, 5*time.Second) {
		t.Fatalf("SFTP not in flight: bytes=%d, sessions=%d", partialBytes, srv.ActiveSessions())
	}

	// Exercise the same backend close sequence as WM_DESTROY and message-loop teardown.
	closeWorkbench()
	select {
	case <-httpCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("loopback API did not receive request cancellation")
	}
	// Unblock the test server's writer after the application tears down its transfer.
	close(releaseSFTP)
	releaseSFTP = nil
	if !drainUntil(t, d, func() bool { return srv.ActiveSessions() == 0 }, 5*time.Second) {
		t.Fatalf("SSH sessions still active: %d", srv.ActiveSessions())
	}
	content, err := os.ReadFile(destination)
	if err != nil || string(content) != original {
		t.Fatalf("target after cancellation = %q, err = %v", content, err)
	}
	if files, _ := filepath.Glob(tempPattern); len(files) != 0 {
		t.Fatalf("temporary files after cancellation: %v", files)
	}

	reopened, err := audit.Open(filepath.Join(dataDir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	records, corrupt, err := reopened.ReadAll()
	if err != nil || corrupt != 0 {
		t.Fatalf("reopen audit: corrupt=%d, err=%v", corrupt, err)
	}
	var transferCount, requestCount int
	for _, record := range records {
		switch record.Action {
		case "sftp-download":
			transferCount++
			if record.RefID != string(transferID) || record.AssetID != core.AssetID(host.id) || record.State != "canceled" {
				t.Fatalf("unexpected download audit: %+v", record)
			}
		case "http-request":
			requestCount++
			if record.RefID == "" || record.Target != "GET "+httpServer.URL || record.State != "canceled" {
				t.Fatalf("unexpected request audit: %+v", record)
			}
		}
	}
	if transferCount != 1 || requestCount != 1 {
		t.Fatalf("want one terminal audit per operation, got SFTP=%d HTTP=%d", transferCount, requestCount)
	}
	t.Logf("canceled in-flight SFTP after %d bytes, preserved existing file, and reopened both terminal audit records", partialBytes)
}
