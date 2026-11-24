package main

// ui_v20_a11y_publish_windows_test.go · day-v20 D4: property/focus plan correctness + publish gating.
// (Real external-client reception is exercised by checks/D4-reception-*.ps1; this covers the pure plan
// and confirms the raise path is a no-op without a listening client / non-experimental.)

import "testing"

func TestD20PlanPropertyFocus(t *testing.T) {
	a := &uiaView{items: []uiaItem{{id: 1, name: "旧", enabled: false, focused: false}, {id: 2, name: "b", enabled: true, focused: false}}}
	b := &uiaView{items: []uiaItem{{id: 1, name: "新", enabled: true, focused: true}, {id: 2, name: "b", enabled: true, focused: false}}}
	plans := u20PlanProperty(a, b)
	kinds := map[string]int{}
	for _, p := range plans {
		kinds[p.kind]++
	}
	if kinds["name"] != 1 || kinds["enabled"] != 1 || kinds["focus"] != 1 {
		t.Fatalf("want name/enabled/focus=1 each, got %v", kinds)
	}
	// identical → 0
	if p := u20PlanProperty(a, a); len(p) != 0 {
		t.Fatalf("identical property plan must be 0, got %v", p)
	}
}

func TestD20RaiseOnPublishNoClientNoop(t *testing.T) {
	// No listening client in test env (or unavailable) → must not panic / not affect anything.
	window := &uiaWindow{}
	window.hwnd.Store(1)
	root := newUIAObject(window, 0)
	window.root = root
	a := &uiaView{items: []uiaItem{{id: 1, name: "x", enabled: false}}}
	b := &uiaView{items: []uiaItem{{id: 1, name: "y", enabled: true}}}
	u20RaiseOnPublish(window, a, b) // must be safe no-op without client
	window.u20ReleaseEventProviders()
	uiaRelease(&root.simple)
}
