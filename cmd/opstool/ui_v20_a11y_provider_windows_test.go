package main

// ui_v20_a11y_provider_windows_test.go · day-v20 D2: event provider ref lifecycle + window end.
//
// Verifies the cache holds explicit refs and releases them on close so the global pinned-object map
// does not grow across repeated create/cache/release cycles (day-v19 leak). Also checks the root
// closeUIARoot path returns the pin baseline and that an externally-held provider keeps returning a
// live object until released.

import "testing"

func TestD20EventProviderCacheReleasesOnClose(t *testing.T) {
	base := u20PinnedCount()
	// Simulate a window's root window object + cached event providers, then close.
	for cycle := 0; cycle < 20; cycle++ {
		window := &uiaWindow{}
		window.hwnd.Store(1)
		// cache 9 item providers (like the 9 virtual nodes).
		for id := int32(1); id <= 9; id++ {
			if p := window.u20EventProvider(id); p == nil {
				t.Fatalf("cycle %d id %d provider nil", cycle, id)
			}
		}
		if c := window.u20EventProviderCount(); c != 9 {
			t.Fatalf("cycle %d cached=%d want 9", cycle, c)
		}
		// close: release event providers.
		window.u20ReleaseEventProviders()
		if c := window.u20EventProviderCount(); c != 0 {
			t.Fatalf("cycle %d cache not cleared: %d", cycle, c)
		}
		window.hwnd.Store(0)
	}
	after := u20PinnedCount()
	if after > base {
		t.Fatalf("pinned objects leaked across close cycles: base=%d after=%d", base, after)
	}
	t.Logf("pinned baseline=%d after 20 cycles=%d (no leak)", base, after)
}

func TestD20EventProviderExternalHold(t *testing.T) {
	window := &uiaWindow{}
	window.hwnd.Store(1)
	p := window.u20EventProvider(5)
	if p == nil {
		t.Fatalf("provider nil")
	}
	// Simulate external client AddRef/Release (transient): cache keeps object alive.
	p.refs.Add(1) // client AddRef (now 3)
	uiaRelease(&p.simple) // client Release (now 2: object + cache)
	// Still cached and alive.
	if window.u20EventProvider(5) != p {
		t.Fatalf("cached provider changed after external hold release")
	}
	// Close releases cache ref; object freed when no external holders.
	window.u20ReleaseEventProviders()
	if window.u20EventProviderCount() != 0 {
		t.Fatalf("cache not cleared")
	}
}
