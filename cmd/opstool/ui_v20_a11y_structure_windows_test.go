package main

// ui_v20_a11y_structure_windows_test.go · day-v20 D3: structure events + duplicate handling.
//
// Verifies u20PlanStructure for add/remove/shrink and identical-snapshot dedup, that plans carry the
// child RuntimeID {uiaAppendRuntimeID,id}, and that raising from a real root provider returns S_OK
// (dedicated 4-arg API). Delivery is D4.

import (
	"runtime"
	"testing"
)

func d3it(id int32) uiaItem { return uiaItem{id: id, name: "n", enabled: true} }

func d3v(ids ...int32) *uiaView {
	v := &uiaView{}
	for _, id := range ids {
		v.items = append(v.items, d3it(id))
	}
	return v
}

func TestD20StructureAddRemoveShrink(t *testing.T) {
	// add: {1,2} -> {1,2,3}
	p := u20PlanStructure(d3v(1, 2), d3v(1, 2, 3))
	if len(p) != 1 || p[0].changeType != u20StructureChildAdded || p[0].runtimeID[1] != 3 {
		t.Fatalf("add plan wrong: %+v", p)
	}
	// remove: {1,2,3} -> {1,2}
	p = u20PlanStructure(d3v(1, 2, 3), d3v(1, 2))
	if len(p) != 1 || p[0].changeType != u20StructureChildRemoved || p[0].runtimeID[1] != 3 {
		t.Fatalf("remove plan wrong: %+v", p)
	}
	// shrink subtree (all removed): {1,2,3} -> {}
	p = u20PlanStructure(d3v(1, 2, 3), d3v())
	if len(p) != 3 {
		t.Fatalf("shrink should plan 3 removes, got %d", len(p))
	}
}

func TestD20StructureIdenticalZeroDup(t *testing.T) {
	if p := u20PlanStructure(d3v(1, 2, 3), d3v(1, 2, 3)); len(p) != 0 {
		t.Fatalf("identical snapshot must be 0 structure events, got %+v", p)
	}
}

func TestD20StructureRuntimeIDOwner(t *testing.T) {
	p := u20PlanStructure(d3v(1), d3v(1, 7))
	if len(p) != 1 {
		t.Fatalf("want 1 plan")
	}
	rid := p[0].runtimeID
	if len(rid) != 2 || rid[0] != uiaAppendRuntimeID || rid[1] != 7 {
		t.Fatalf("runtimeID ownership wrong: %v (want [%d,7])", rid, uiaAppendRuntimeID)
	}
}

func TestD20RaiseStructureFromRootSOK(t *testing.T) {
	hwnd, prov := u20TestHostProvider(t)
	defer pDestroyWindow.Call(hwnd)
	plans := u20PlanStructure(d3v(1, 2), d3v(1, 2, 3))
	hrs := u20RaiseStructurePlans(prov, plans)
	if len(hrs) != 1 || int32(hrs[0]) != 0 {
		t.Fatalf("structure raise from root hr=%v want [S_OK]", hrs)
	}
	t.Logf("arch=%s structure raise-from-root ok hr=0x%x", runtime.GOARCH, hrs[0])
}

