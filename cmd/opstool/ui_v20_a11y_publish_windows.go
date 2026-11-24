package main

// ui_v20_a11y_publish_windows.go · day-v20 D4: hook view publish → raise corrected UIA events.
//
// On each view publication, diff old→view and raise, via the CORRECTED APIs (D1 by-value property,
// D2 ref-managed providers, D3 dedicated structure). Gated by UiaClientsAreListening(); fully
// recover-protected so any failure never affects GDI painting; experimental UIA stays default-off
// (providerShouldActivate gate remains upstream). Providers obtained from the ref-managed cache and
// released on window close.

import "unsafe"

// u20PropertyPlan is a planned property/focus event for one item.
type u20PropertyPlan struct {
	kind       string // "name" / "enabled" / "focus"
	id         int32
	oldName    string
	newName    string
	oldEnabled bool
	newEnabled bool
}

// u20PlanProperty computes property/focus events from old→view (pure, testable).
func u20PlanProperty(old, view *uiaView) []u20PropertyPlan {
	if view == nil || old == nil {
		return nil
	}
	prev := map[int32]uiaItem{}
	for _, it := range old.items {
		prev[it.id] = it
	}
	var out []u20PropertyPlan
	for _, it := range view.items {
		last, ok := prev[it.id]
		if !ok {
			continue // new node → structure handled separately
		}
		if last.name != it.name {
			out = append(out, u20PropertyPlan{kind: "name", id: it.id, oldName: last.name, newName: it.name})
		}
		if last.enabled != it.enabled {
			out = append(out, u20PropertyPlan{kind: "enabled", id: it.id, oldEnabled: last.enabled, newEnabled: it.enabled})
		}
		if !last.focused && it.focused {
			out = append(out, u20PropertyPlan{kind: "focus", id: it.id})
		}
	}
	return out
}

// u20RaiseOnPublish raises property/focus/structure events for the old→view diff.
func u20RaiseOnPublish(window *uiaWindow, old, view *uiaView) {
	if window == nil || view == nil || !u20ClientsListening() {
		return
	}
	defer func() { _ = recover() }()
	rootProv := uintptr(0)
	if window.root != nil && window.hwnd.Load() != 0 {
		rootProv = uintptr(unsafe.Pointer(&window.root.simple))
	}
	// property/focus on child providers
	for _, p := range u20PlanProperty(old, view) {
		prov := window.u20EventProvider(p.id)
		if prov == nil || window.hwnd.Load() == 0 {
			continue
		}
		ps := uintptr(unsafe.Pointer(&prov.simple))
		switch p.kind {
		case "name":
			u20RaisePropertyName(ps, p.oldName, p.newName)
		case "enabled":
			u20RaisePropertyBool(ps, u20IsEnabledPropertyId, p.oldEnabled, p.newEnabled)
		case "focus":
			u20RaiseFocus(ps)
		}
	}
	// structure from ROOT provider
	if rootProv != 0 {
		for _, sp := range u20PlanStructure(old, view) {
			u20RaiseStructure(rootProv, sp.changeType, sp.runtimeID)
		}
	}
}


