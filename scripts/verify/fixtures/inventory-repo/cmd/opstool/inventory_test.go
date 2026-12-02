package main

import "testing"

// Present on both sides and matched by the quick profile's Native filter.
func TestNativeCommon(t *testing.T) {}

// Discovered but deliberately not matched by the quick profile. It must be
// reported as "not_selected", not silently dropped.
func TestInventoryNotSelected(t *testing.T) {}
