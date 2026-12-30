package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/credentials"
)

func TestNV21SFTPDownloadEnterAfterCancel(t *testing.T) {
	d := makeAnchorWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "host", name: "fixture", env: envTest}}
	session := &sshSession{
		id: 1, hostID: "host", status: sshConnected, sftpOpen: true,
		sftpEntries: []sftpEntry{{name: "report.log", size: 1}},
	}
	d.app.ssh.sessions = []*sshSession{session}
	d.paintSSH(0, v5WorkArea(1000, 720))
	d.focusIndex = -1
	for i := 0; i < d.hits.focusCount(); i++ {
		hit, _ := d.hits.focusRect(i)
		if hit.action == act2("sftp-download", "report.log", "") {
			d.focusIndex = i
			break
		}
	}
	if d.focusIndex < 0 {
		t.Fatal("rendered download button is missing from the focus chain")
	}

	calls := 0
	d.downloadDialogTarget = func(_, name string) string {
		calls++
		if name != "report.log" {
			t.Fatalf("wrong download selected: %q", name)
		}
		return ""
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if !d.onKeyDown(vkReturn) || calls != attempt {
			t.Fatalf("Enter did not open the selected download: attempt=%d calls=%d", attempt, calls)
		}
		if d.downloadDialogOpen || session.sftpTrans != nil {
			t.Fatal("cancel left a running dialog or transfer")
		}
	}
	d.app.ssh.prompt.open = true
	d.onKeyDown(vkReturn)
	d.app.ssh.prompt.open = false
	session.sftpOpen = false
	d.onKeyDown(vkReturn)
	session.sftpOpen = true
	d.app.module = moduleAPI
	d.onKeyDown(vkReturn)
	if calls != 2 {
		t.Fatal("stale download focus opened a dialog outside the active drawer")
	}
}

func TestNV21G3LockedSFTPTargetPreserved(t *testing.T) {
	server := fxtest.NewSSHServer(t, "ops", "secret")
	defer server.Close()
	root := t.TempDir()
	server.SetSFTPRoot(root)
	const name = "report.log"
	const replacement = "replacement"
	const original = "local original"
	if err := os.WriteFile(filepath.Join(root, name), []byte(replacement), 0o600); err != nil {
		t.Fatal(err)
	}
	d, bridge, _ := newSSHLiveWindow(t, server)
	defer bridge.close()
	host, port := server.HostPort()
	if err := bridge.trust.Confirm(host, port, server.KeyAlgorithm(), server.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "fixture", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	session := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}
	d.app.ssh.sessions = []*sshSession{session}
	d.connectSSH(session)
	if !drainUntil(t, d, func() bool { return session.status == sshConnected }, 5*time.Second) {
		t.Fatal("loopback connection did not open")
	}
	session.sftpPath = "."

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	utf16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	d.downloadDialogTarget = func(_, _ string) string { return path }
	d.downloadConfirmOverwrite = func() bool { return true }
	waitForTerminal := func() {
		t.Helper()
		if !drainUntil(t, d, func() bool { return session.sftpTrans != nil && !session.sftpTrans.pending }, 5*time.Second) {
			t.Fatal("transfer did not settle")
		}
	}
	func() {
		lock, err := windows.CreateFile(utf16, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(lock)
		d.startDownload(name)
		waitForTerminal()
		if !strings.Contains(session.sftpTrans.err, "原文件未改动") {
			t.Fatalf("locked target produced an unexpected error: %q", session.sftpTrans.err)
		}
	}()

	failedID := session.sftpTrans.id
	if got, err := os.ReadFile(path); err != nil || string(got) != original || len(dirFiles(t, filepath.Dir(path))) != 1 {
		t.Fatalf("failed replacement affected the target directory: %q err=%v", got, err)
	}
	d.startDownload(name)
	waitForTerminal()
	if session.sftpTrans.err != "" || session.sftpTrans.id == failedID {
		t.Fatalf("retry did not succeed with a new transfer: %+v", session.sftpTrans)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != replacement || len(dirFiles(t, filepath.Dir(path))) != 1 {
		t.Fatalf("successful retry left unexpected content: %q err=%v", got, err)
	}
}

func TestNV21G6BrokenSSHHealthyModules(t *testing.T) {
	dir := t.TempDir()
	sh := fxtest.NewSSHServer(t, "ops", "secret")
	defer sh.Close()
	host, port := sh.HostPort()
	hosts := fmt.Sprintf(`[{"id":"g6-host","name":"fixture","host":%q,"port":%q,"user":"ops","credRef":"cred://ssh/g6","env":"test"}]`, host, itoa(port))
	if err := os.WriteFile(filepath.Join(dir, "ssh_hosts.json"), []byte(hosts), 0o600); err != nil {
		t.Fatal(err)
	}
	trust := filepath.Join(dir, "ssh_trust.json")
	if err := os.WriteFile(trust, []byte("{corrupted"), 0o600); err != nil {
		t.Fatal(err)
	}
	assetStore, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := assetStore.Save(assets.Record{
		ID: "g6-asset", Name: "fixture", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "g6db",
		TLSMode: core.TLSDisable, ReadOnly: true, CredentialRef: "cred://g6",
	}); err != nil {
		t.Fatal(err)
	}
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.URL.Path)
	}))
	defer echo.Close()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	const collection = "g6-collection"
	if err := store.SaveCollection(apicfg.Collection{ID: collection, Name: "fixture"}); err != nil {
		t.Fatal(err)
	}
	requests := []string{"g6-request-a", "g6-request-b"}
	for _, id := range requests {
		if err := store.SaveRequest(apicfg.Request{ID: id, CollectionID: collection, Name: id, Method: apicfg.MethodGet, URL: echo.URL + "/" + id}); err != nil {
			t.Fatal(err)
		}
	}
	open := func() *nativeWindow {
		t.Helper()
		d := makeAnchorWindow()
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		d.paintHover = &hoverState{}
		d.hwnd = 1 // Queue callbacks; drainPending is the fixture's UI pump.
		if err := d.initLive(dir); err != nil {
			t.Fatal(err)
		}
		return d
	}
	func() {
		d := open()
		defer d.closeLiveBoth()
		if d.sshLive != nil {
			defer d.sshLive.close()
			t.Fatal("corrupt trust unexpectedly opened the SSH bridge")
		}
		if asset := d.app.assetFor("g6-asset"); asset == nil || !asset.readOnly {
			t.Fatalf("healthy asset was not loaded: %+v", asset)
		}
		if d.live.api == nil {
			t.Fatal("healthy API bridge did not open")
		}
		for _, id := range requests {
			path := "/" + id
			d.selectAPIRequest(collection, id)
			if spec := d.app.api.activeRequestSpec(); spec == nil || spec.id != id {
				t.Fatalf("request %q was not loaded", id)
			}
			d.sendAPI()
			d.live.api.wg.Wait()
			d.drainPending()
			if response := d.app.api.response; response == nil || response.code != http.StatusOK || response.body != path {
				t.Fatalf("request %q did not return its loopback response: %+v", id, response)
			}
		}
	}()

	if err := os.WriteFile(trust, []byte(`{"version":1,"records":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reopened := open()
	defer reopened.closeLiveBoth()
	if reopened.sshLive == nil {
		t.Fatal("SSH bridge did not recover")
	}
	defer reopened.sshLive.close()
	if err := reopened.sshLive.trust.Confirm(host, port, sh.KeyAlgorithm(), sh.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	if err := reopened.live.creds.Put("cred://ssh/g6", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	reopened.newSSHSession("g6-host")
	session := reopened.app.ssh.activeSession()
	if session == nil {
		t.Fatal("saved SSH host was not available after restart")
	}
	reopened.connectSSH(session)
	if !drainUntil(t, reopened, func() bool { return session.status == sshConnected }, 5*time.Second) {
		t.Fatalf("reopened window did not connect: %v", session.status)
	}
}
