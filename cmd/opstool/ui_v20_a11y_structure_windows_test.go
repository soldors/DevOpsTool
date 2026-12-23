package main

import "testing"

func d3v(ids ...int32) *uiaView {
	view := &uiaView{}
	for _, id := range ids {
		view.items = append(view.items, uiaItem{id: id, name: "n", enabled: true})
	}
	return view
}

func TestD20StructureAddRemoveShrink(t *testing.T) {
	add := u20PlanStructure(d3v(1, 2), d3v(1, 2, 3))
	if len(add) != 1 || add[0] != (u20StructurePlan{changeType: 0, id: 3}) {
		t.Fatalf("add plan = %+v", add)
	}
	remove := u20PlanStructure(d3v(1, 2, 3), d3v(1, 2))
	if len(remove) != 1 || remove[0] != (u20StructurePlan{changeType: 1, id: 3}) {
		t.Fatalf("remove plan = %+v", remove)
	}
	shrink := u20PlanStructure(d3v(1, 2, 3), d3v())
	if len(shrink) != 3 {
		t.Fatalf("shrink should plan 3 removals, got %+v", shrink)
	}
}

func TestD20StructureIdenticalZeroDup(t *testing.T) {
	if plan := u20PlanStructure(d3v(1, 2, 3), d3v(1, 2, 3)); len(plan) != 0 {
		t.Fatalf("identical snapshots produced structure events: %+v", plan)
	}
}

func TestD20StructureRuntimeIDOwner(t *testing.T) {
	window := &uiaWindow{}
	window.root = newUIAObject(window, 0)
	t.Cleanup(func() {
		window.u20ReleaseEventProviders()
		uiaRelease(&window.root.simple)
	})
	source, runtimeID := window.u20StructureSource(u20StructurePlan{changeType: u20StructureChildAdded, id: 7})
	if source == nil || source.id != 7 || len(runtimeID) != 0 {
		t.Fatalf("child addition source = %p, runtime ID = %v", source, runtimeID)
	}
	source, runtimeID = window.u20StructureSource(u20StructurePlan{changeType: u20StructureChildRemoved, id: 7})
	if source != window.root || len(runtimeID) != 2 || runtimeID[0] != uiaAppendRuntimeID || runtimeID[1] != 7 {
		t.Fatalf("child removal source = %p, runtime ID = %v", source, runtimeID)
	}
}

func TestD20RaiseStructureFromRootSOK(t *testing.T) {
	hwnd, provider := u20TestHostProvider(t)
	defer procDestroyWindow.Call(hwnd)
	if hr := u20RaiseStructure(provider, u20StructureChildRemoved, []int32{uiaAppendRuntimeID, 3}); int32(hr) != 0 {
		t.Fatalf("child removal from root returned 0x%x", hr)
	}
}
