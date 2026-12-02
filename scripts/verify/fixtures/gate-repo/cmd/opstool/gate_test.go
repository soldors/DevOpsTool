package main

import (
	"os"
	"strings"
	"testing"
)

func TestGateFixture(t *testing.T) {
	if marker := os.Getenv("HY4_GATE_TEST_MARKER"); marker != "" {
		_ = os.WriteFile(marker, []byte("called"), 0644)
	}
}

func TestMain(m *testing.M) {
	status := m.Run()
	listing := false
	for _, a := range os.Args {
		if strings.HasPrefix(a, "-test.list") { listing = true }
	}
	if !listing && os.Getenv("HY4_GATE_FORCE_EXIT") == "7" {
		os.Exit(7)
	}
	os.Exit(status)
}
