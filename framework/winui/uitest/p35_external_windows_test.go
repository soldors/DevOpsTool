package uitest

import "testing"

// Copy examples/layout into a fresh external module and run its isolated
// desktop smoke check. Only stdlib and public gfx/host/widget imports hold.
func TestP35ExternalLayout(t *testing.T) {
	runExternalView(t, "layout")
}
