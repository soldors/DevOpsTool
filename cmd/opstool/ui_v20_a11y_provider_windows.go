package main

// ui_v20_a11y_provider_windows.go · day-v20 D2: event-provider cache with explicit ref lifecycle.
//
// When raising an event we need a live IRawElementProviderSimple for the item. Caching it per item id
// avoids churn, but the cache itself must hold a reference and release it when the element is evicted
// or the window closes — otherwise the global pinned object map grows across repeated open/close
// (day-v19 leak). u20EventProvider acquires an extra ref once and caches; u20ReleaseEventProviders
// drops those refs on window close so the pinned-object baseline returns to start.

// u20EventProvider returns the cached provider for item id, creating+ref-holding it once.
// Runs on the UI thread. The returned provider holds one extra ref owned by the cache.
func (window *uiaWindow) u20EventProvider(id int32) *uiaWindowProvider {
	if window == nil || id <= 0 {
		return nil
	}
	if window.eventProviders == nil {
		window.eventProviders = map[int32]*uiaWindowProvider{}
	}
	if p, ok := window.eventProviders[id]; ok {
		return p
	}
	p := newUIAObject(window, id)
	// newUIAObject stores refs=1 pinned; that single ref IS the cache's ownership. External\r
	// clients AddRef/Release around it; on window close we release this ref (→0 frees/unpins).\r
	window.eventProviders[id] = p
	return p
}

// u20ReleaseEventProviders drops the cache-held refs and clears the map (call on window close).
func (window *uiaWindow) u20ReleaseEventProviders() {
	if window == nil {
		return
	}
	for id, p := range window.eventProviders {
		uiaRelease(&p.simple) // drop cache ref (refs 2→1 or 1→0)
		delete(window.eventProviders, id)
	}
}

// u20EventProviderCount returns the number of cached event providers (for tests).
func (window *uiaWindow) u20EventProviderCount() int {
	if window == nil {
		return 0
	}
	return len(window.eventProviders)
}

// u20PinnedCount returns how many provider objects remain in the global pin map (leak baseline).
func u20PinnedCount() int {
	n := 0
	uiaPins.Range(func(_, _ any) bool { n++; return true })
	return n
}

func (window *uiaWindow) u20DropRemovedEventProviders(view *uiaView) {
	for id, provider := range window.eventProviders {
		if !u20ViewContains(view, id) {
			delete(window.eventProviders, id)
			uiaRelease(&provider.simple)
		}
	}
}
