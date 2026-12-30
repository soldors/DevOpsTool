package main

import (
	"runtime"
	"testing"

	"github.com/soldors/winui/uitest"
)

// TestP19ThreeModalsAlternatingThirtyRoundsHandles opens and closes all three
// migrated owned modals in rotating order for 30 rounds (90 modal lifetimes)
// after warm-up, and requires both GDI and USER handles to return to baseline.
func TestP19ThreeModalsAlternatingThirtyRoundsHandles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sshP2ResetHooks(t)
	dSSH, sess := sshViewportNativeWindow(t)
	defer dSSH.closeModal()
	dScope, _ := p19ScopeWindow(t)
	defer dScope.closeModal()
	dAPI, aAPI := p19APINetworkWindow(t)
	defer dAPI.closeModal()
	snippet := sshSnippet{Name: "Alternating", Command: "echo {{value:1}}"}

	openCloses := []struct {
		name string
		d    *nativeWindow
		run  func() error
	}{
		{"ssh-vars", dSSH, nil},
		{"scope-filter", dScope, nil},
		{"api-network", dAPI, nil},
	}
	openCloses[0].run = func() error {
		p19ActivateOwner(dSSH.hwnd)
		dSSH.openSSHSnippetVarsModal(snippet, sess)
		if !dSSH.modal.open || dSSH.modal.snippetVars == nil {
			return errP19("ssh-vars did not open")
		}
		snapshotOwnedModal(t, dSSH)
		return nil
	}
	openCloses[1].run = func() error {
		st := p19ScopeState(12)
		p19ActivateOwner(dScope.hwnd)
		dScope.openScopeFilterModal(st)
		if !dScope.modal.open || st.ui == nil {
			return errP19("scope-filter did not open")
		}
		snapshotOwnedModal(t, dScope)
		return nil
	}
	openCloses[2].run = func() error {
		aAPI.proxyURL = "http://127.0.0.1:7890"
		aAPI.clientCertPath, aAPI.clientKeyPath = `C:\alt.crt`, `C:\alt.key`
		p19ActivateOwner(dAPI.hwnd)
		dAPI.openAPINetworkModal()
		if !dAPI.modal.open || dAPI.modal.networkUI == nil {
			return errP19("api-network did not open")
		}
		snapshotOwnedModal(t, dAPI)
		return nil
	}
	round := func(i int) {
		t.Helper()
		for k := 0; k < len(openCloses); k++ {
			m := openCloses[(i+k)%len(openCloses)]
			if err := m.run(); err != nil {
				t.Fatalf("round %d: %v", i, err)
			}
			m.d.closeModal()
			if m.d.modal.open || m.d.modal.winuiWin != nil || !isWindowEnabledTest(m.d.hwnd) {
				t.Fatalf("round %d %s: close/owner restore failed", i, m.name)
			}
		}
	}
	for i := 0; i < 6; i++ {
		round(i)
	}
	flushIconGDI.Call()
	beforeG, beforeU, err := uitest.StableHandleBaseline(func() (int, int) { return gdiHandleCount(), userHandleCount() })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		round(i)
	}
	flushIconGDI.Call()
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("P19 alternating 30 rounds (90 modal lifetimes): GDI %d -> %d, USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if beforeG <= 0 || beforeU <= 0 || afterG > beforeG || afterU > beforeU {
		t.Fatalf("P19 alternating modal handles grew: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	}
	if dSSH.modal.open || dScope.modal.open || dAPI.modal.open {
		t.Fatal("modal remained open after alternating rounds")
	}
}

type errP19 string

func (e errP19) Error() string { return string(e) }
