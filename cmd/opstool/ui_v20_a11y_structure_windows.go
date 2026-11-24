package main

// ui_v20_a11y_structure_windows.go · day-v20 D3: structure event planning + dedicated raise.
//
// Produces structure-change notifications from the CORRECT parent provider (the window root) using the
// dedicated 4-arg UiaRaiseStructureChangedEvent(provider, type, int* runtimeId, len), with the removed/
// added child's RuntimeID {uiaAppendRuntimeID, id}. Identical snapshots produce zero events (dedup).
// Delivery to an external client needs a live listener (env-limited, see D4); the plan + real raise
// return are verifiable here.

// u20StructurePlan is a planned structure event: change type + affected child runtime id.
type u20StructurePlan struct {
	changeType int32  // StructureChangeType_*
	runtimeID  []int32
}

const (
	u20StructureChildAdded     = 0 // StructureChangeType_ChildAdded
	u20StructureChildRemoved   = 2 // StructureChangeType_ChildRemoved
)

// u20PlanStructure computes structure events from old→new child id set. Emits ChildAdded for new ids
// and ChildRemoved for gone ids; identical id sets → nil (zero duplicate). RuntimeID is {3, id}.
func u20PlanStructure(old, view *uiaView) []u20StructurePlan {
	if view == nil {
		return nil
	}
	prev := map[int32]bool{}
	if old != nil {
		for _, it := range old.items {
			prev[it.id] = true
		}
	}
	cur := map[int32]bool{}
	for _, it := range view.items {
		cur[it.id] = true
	}
	if old != nil && len(prev) == len(cur) {
		same := true
		for id := range cur {
			if !prev[id] {
				same = false
				break
			}
		}
		if same {
			return nil // identical set → zero duplicate
		}
	}
	var plans []u20StructurePlan
	for id := range cur {
		if !prev[id] {
			plans = append(plans, u20StructurePlan{changeType: u20StructureChildAdded, runtimeID: []int32{uiaAppendRuntimeID, id}})
		}
	}
	for id := range prev {
		if !cur[id] {
			plans = append(plans, u20StructurePlan{changeType: u20StructureChildRemoved, runtimeID: []int32{uiaAppendRuntimeID, id}})
		}
	}
	return plans
}

// u20RaiseStructurePlans raises each plan from the given ROOT provider (correct parent attribution).
func u20RaiseStructurePlans(rootProvider uintptr, plans []u20StructurePlan) []uintptr {
	out := make([]uintptr, 0, len(plans))
	for _, p := range plans {
		hr := u20RaiseStructure(rootProvider, p.changeType, p.runtimeID)
		out = append(out, hr)
	}
	return out
}

