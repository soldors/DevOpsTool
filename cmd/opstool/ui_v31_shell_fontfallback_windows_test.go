package main

import "testing"

func TestV31EmptyFontStackUsesDefaultFace(t *testing.T) {
	if got := pickAvailable(nil); got != "Segoe UI" {
		t.Fatalf("empty font stack selected %q, want Segoe UI", got)
	}
}
