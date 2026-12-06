package main

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	const inheritedProfile = "OPSTOOL_INHERIT_DESKTOP_TEST_PROFILE"
	// Tests that relaunch their own executable must retain the parent's
	// temporary profile so they can verify settings and workspace reopen.
	if os.Getenv(inheritedProfile) == "1" {
		os.Exit(m.Run())
	}
	cleanup, err := useTemporaryUserProfile()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.Setenv(inheritedProfile, "1"); err != nil {
		cleanup()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	cleanup()
	os.Exit(code)
}

func TestToolbarThemePersistsOnReopen(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	initial := defaultSettings()
	initial.TimeoutSec = 120
	initial.AllowMultipleInstances = true
	if err := saveSettingsFile(settingsPath(), initial); err != nil {
		t.Fatal(err)
	}
	d.loadSettings(initial)
	d.dispatch(act("theme", "", 0))
	saved := loadSettingsFile(settingsPath())
	if !d.app.theme.dark || saved.Theme != "dark" || saved.TimeoutSec != 120 || !saved.AllowMultipleInstances {
		t.Fatalf("toolbar theme did not persist without clobbering other preferences: %+v", saved)
	}
	reopened := &nativeWindow{app: newWorkbenchState()}
	reopened.loadSettings(saved)
	if !reopened.app.theme.dark {
		t.Fatal("reopened workbench did not read the saved theme")
	}
}
