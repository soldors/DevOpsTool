package main

const (
	u20StructureChildAdded          = 0
	u20StructureChildRemoved        = 1
	u20StructureChildrenInvalidated = 2
)

type u20StructurePlan struct {
	changeType int32
	id         int32
}

func u20PlanStructure(old, view *uiaView) []u20StructurePlan {
	if view == nil {
		return nil
	}
	var plans []u20StructurePlan
	for _, item := range view.items {
		if !u20ViewContains(old, item.id) {
			plans = append(plans, u20StructurePlan{changeType: u20StructureChildAdded, id: item.id})
		}
	}
	if old != nil {
		for _, item := range old.items {
			if !u20ViewContains(view, item.id) {
				plans = append(plans, u20StructurePlan{changeType: u20StructureChildRemoved, id: item.id})
			}
		}
	}
	return plans
}

func u20ViewContains(view *uiaView, id int32) bool {
	if view != nil {
		for _, item := range view.items {
			if item.id == id {
				return true
			}
		}
	}
	return false
}

// A child raises its own addition. The root reports a removal with the removed child's runtime ID.
func (window *uiaWindow) u20StructureSource(plan u20StructurePlan) (*uiaWindowProvider, []int32) {
	if plan.changeType == u20StructureChildAdded {
		return window.u20EventProvider(plan.id), nil
	}
	return window.root, []int32{uiaAppendRuntimeID, plan.id}
}
