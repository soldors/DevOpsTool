package main

import "testing"

func TestSSHIntegrationImportChangedEndpointDropsCredentials(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	d.app.ssh.hosts = []sshHost{{
		name: "node", id: "node", user: "ops", host: "old.test", port: "22",
		authKind: sshAuthPassword, credRef: "cred://old", env: envProd}}
	d.app.ssh.configImport = sshConfigImportState{env: envTest, overwrite: true,
		rows: []sshConfigImportRow{{
			name: "node", user: "ops", hostName: "other.test", port: "22",
			authKind: sshAuthPassword, include: true, conflict: "name"}}}
	h := d.sshConfigPlan().hosts[0]
	if h.host == "other.test" && h.credRef != "" {
		t.Fatalf("changed endpoint kept old credential reference, production=%v", h.env == envProd)
	}
}

func TestSSHIntegrationProductionMultilineSnippetNeedsConfirmation(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s := sshP2Session(t, d, "hprod")
	old := sshTestWriteSessionHook
	defer func() { sshTestWriteSessionHook = old }()
	sshTestWriteSessionHook = func(id int, b []byte) bool { t.Errorf("unconfirmed write %q to %d", b, id); return true }
	d.sshSnippetSend(s, "echo first\necho next", false)
}

func TestSSHIntegrationLiveBroadcastSkipsProduction(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	a := sshP2Session(t, d, "h1")
	b := sshP2Session(t, d, "hprod")
	s := &d.app.ssh
	s.broadcastOn = true
	s.broadcastLiveKeys = true
	s.broadcastTargets = map[int]bool{a.id: true, b.id: true}
	prev, old := sshBroadcastConfirmHook, sshTestWriteSessionHook
	defer func() { sshBroadcastConfirmHook = prev; sshTestWriteSessionHook = old }()
	sshTestWriteSessionHook = func(id int, data []byte) bool { t.Errorf("live payload %q sent to session %d", data, id); return true }
	sshBroadcastConfirmHook = func(_ *nativeWindow, _, msg, _ string, _ func()) bool {
		t.Errorf("live keys should skip production, got prompt %q", msg)
		return false
	}
	d.sshBroadcastMirrorKeys(a, []byte("echo test"))
	d.sshBroadcastMirrorKeys(a, []byte("\r"))
}

func TestSSHIntegrationTemplateNeverRedirectsToActiveSession(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	b := sshP2Session(t, d, "h1")
	d.app.ssh.active = 0
	old := sshTestWriteSessionHook
	defer func() { sshTestWriteSessionHook = old }()
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		t.Errorf("target gone, redirected to %d (current=%d)", id, b.id)
		return true
	}
	d.modal.snippetVars = &sshSnippetVarsState{sessionID: 9999, snippet: sshSnippet{Command: "echo first"}}
	d.sshSnippetVarsAction(true)
}

func TestSSHIntegrationBroadcastReconnectedTarget(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	b := sshP2Session(t, d, "hprod")
	s := &d.app.ssh
	s.broadcastOn = true
	s.broadcastTargets = map[int]bool{b.id: true}
	s.broadcastDraft = "echo test"
	prev, old := sshBroadcastConfirmHook, sshTestWriteSessionHook
	defer func() { sshBroadcastConfirmHook = prev; sshTestWriteSessionHook = old }()
	sshTestWriteSessionHook = func(int, []byte) bool { t.Fatal("wrote to new generation"); return true }
	called := false
	sshBroadcastConfirmHook = func(_ *nativeWindow, _, _, _ string, ok func()) bool { called = true; b.gen++; ok(); return true }
	d.sshBroadcastSend(true)
	if !called {
		t.Fatal("missing confirmation")
	}
}
