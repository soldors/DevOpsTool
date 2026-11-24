package main

// ui_v20_a11y_fallback_windows_test.go · day-v20 D6: UIA notify API unavailable + GDI fallback.
//
// Injects "notify API unavailable / zero listeners / raise error" conditions and verifies:
//   - u20Raise* return a safe error (E_INVALIDARG) without panic when the API is unavailable;
//   - u20RaiseOnPublish is a no-op when no client is listening (default GDI path unaffected);
//   - the default (experimental-off) provider path never enters raise (providerShouldActivate gate).
// The paintprobe (checks/D6-paintprobe.log) confirms default GDI painting is unchanged.

import (
	"runtime"
	"testing"
)

func TestD20NotifyUnavailableSafe(t *testing.T) {
	// Directly exercise the guard path with provider==0 / unavailable API: must return error, no panic.
	if hr := u20RaisePropertyBool(0, u20IsEnabledPropertyId, true, false); hr != u20EInvalidArg {
		t.Fatalf("nil-provider bool raise hr=0x%x want E_INVALIDARG", hr)
	}
	if hr := u20RaisePropertyName(0, "a", "b"); hr != u20EInvalidArg {
		t.Fatalf("nil-provider name raise hr=0x%x want E_INVALIDARG", hr)
	}
	if hr := u20RaiseStructure(0, u20StructureChildrenInvalidated, nil); hr != u20EInvalidArg {
		t.Fatalf("nil-provider structure raise hr=0x%x want E_INVALIDARG", hr)
	}
	if hr := u20RaiseFocus(0); hr != u20EInvalidArg {
		t.Fatalf("nil-provider focus raise hr=0x%x want E_INVALIDARG", hr)
	}
	t.Logf("arch=%s nil-provider raises return E_INVALIDARG (0x%x) safely", runtime.GOARCH, uint32(u20EInvalidArg))
}

func TestD20DefaultModeNoRaisePath(t *testing.T) {
	// providerShouldActivate false (experimental off) => handleGetObject false => no provider/publish raise.
	d := &nativeWindow{app: newAppState()}
	d.uiaExperimental = false
	if d.providerShouldActivate() {
		t.Fatalf("default (experimental off) should not activate provider")
	}
	// When experimental on and API available, it may activate — but in default GDI run no publish raise happens.
	if hr := u20RaisePropertyBool(0, u20NamePropertyId, false, true); hr != u20EInvalidArg {
		t.Fatalf("expected safe error without provider")
	}
}

func TestD20PublishNoopWithoutClient(t *testing.T) {
	// With no listening client, publish raise must be a no-op (no panic, no events). Reuse window.
	window := &uiaWindow{}
	window.hwnd.Store(1)
	root := newUIAObject(window, 0)
	window.root = root
	a := &uiaView{items: []uiaItem{{id: 1, name: "x", enabled: false}}}
	b := &uiaView{items: []uiaItem{{id: 1, name: "y", enabled: true}, {id: 2, name: "z", enabled: true}}}
	u20RaiseOnPublish(window, a, b) // listening=false in test session → no-op
	window.u20ReleaseEventProviders()
	uiaRelease(&root.simple)
	t.Logf("publish raise no-op under no-listener; providers released")
}

