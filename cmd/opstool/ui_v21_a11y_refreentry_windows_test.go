package main

import "testing"

func TestD21EventProviderChurn(t *testing.T) {
	base := u20PinnedCount()
	window := &uiaWindow{}
	t.Cleanup(window.u20ReleaseEventProviders)

	for round := 0; round < 10; round++ {
		view := &uiaView{}
		for index := 0; index < 9; index++ {
			view.items = append(view.items, uiaItem{key: uiaItemKey{action: act("test-control", "", index)}})
		}
		window.publish(view)
		for _, item := range view.items {
			window.u20EventProvider(item.id)
		}
		if cached, pinned := window.u20EventProviderCount(), u20PinnedCount(); cached != 9 || pinned != base+9 {
			t.Fatalf("round %d before removal: cache=%d pinned=%d, baseline=%d", round, cached, pinned, base)
		}
		window.publish(&uiaView{})
		if cached, pinned := window.u20EventProviderCount(), u20PinnedCount(); cached != 0 || pinned != base {
			t.Fatalf("round %d after removal: cache=%d pinned=%d, baseline=%d", round, cached, pinned, base)
		}
	}
}
