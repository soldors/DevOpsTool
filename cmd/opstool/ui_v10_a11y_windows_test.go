package main

// V1007 · UIA provider activation gate + WM_GETOBJECT decision regression.

import "testing"

func TestV1007ProviderGate(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// Default: experimental off -> provider not active (GDI).
	if d.providerShouldActivate() {
		t.Fatal("provider should be inactive by default")
	}
	// Turn on: gate depends on DLL availability (probe). On this host probe=true.
	d.setUIAExperimental(true)
	got := d.providerShouldActivate()
	if got != probeUIAutomationCore() {
		t.Fatalf("gate=%v want == probe(%v)", got, probeUIAutomationCore())
	}
	d.setUIAExperimental(false)
}

func TestV1007HandleGetObject(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	const uiaRoot = uintptr(0xFFFFFFE7)
	const objClient = uintptr(0xFFFFFFFC)
	// Off -> never route.
	if d.handleGetObject(0, uiaRoot) {
		t.Fatal("off should not route WM_GETOBJECT")
	}
	d.setUIAExperimental(true)
	if probeUIAutomationCore() {
		if !d.handleGetObject(0, uiaRoot) {
			t.Fatal("on+DLL should route UiaRootObjectId")
		}
		if !d.handleGetObject(0, objClient) {
			t.Fatal("on+DLL should route OBJID_CLIENT")
		}
		if d.handleGetObject(0, 12345) {
			t.Fatal("other object id should not route")
		}
	}
	d.setUIAExperimental(false)
}

func TestV1007NilSafe(t *testing.T) {
	var d *nativeWindow
	if d.handleGetObject(0, uintptr(0xFFFFFFE7)) {
		t.Fatal("nil window must not route")
	}
}

func TestV1007SupportedClients(t *testing.T) {
	list := providerSupportedClients()
	if len(list) == 0 {
		t.Fatal("supported clients list empty")
	}
}
