package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }

func refRectForExample() gfx.Rect {
	return gfx.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
}

func p22ExampleWindowState(key string, left, top int32) host.WindowState {
	return host.WindowState{
		Version:     host.WindowStateVersion,
		Key:         key,
		Normal:      host.Placement{Left: left, Top: top, Width: 640, Height: 420, Maximized: false},
		RefWorkArea: refRectForExample(),
		DPI:         96,
		Maximized:   false,
		MonitorID:   `\\.\DISPLAY1`,
	}
}

func validSampleState() workspaceFileState {
	w1 := p22ExampleWindowState(mainWindowKey, 120, 80)
	w2 := p22ExampleWindowState(secondaryWindowKey, 820, 140)
	w2.Normal.Width = 540
	w2.Normal.Height = 360
	return workspaceFileState{Version: workspaceStateVersion, ActivePage: 1, Windows: map[string]host.WindowState{
		mainWindowKey:      w1,
		secondaryWindowKey: w2,
	}}
}

func assertDirHasOnlyStateFile(t *testing.T, dir, wantName string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if e.Name() != wantName {
			t.Fatalf("unexpected leftover temp/foreign file in dir: %q (want only %q)", e.Name(), wantName)
		}
	}
}

func TestP22WorkspaceJSONPersistenceFallbackAndRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace-state.json")
	st := validSampleState()

	if err := saveWorkspaceState(path, st); err != nil {
		t.Fatalf("saveWorkspaceState valid: %v", err)
	}
	assertDirHasOnlyStateFile(t, dir, "workspace-state.json")

	loaded, err := loadWorkspaceState(path)
	if err != nil {
		t.Fatalf("loadWorkspaceState after save: %v", err)
	}
	if loaded.Version != st.Version || loaded.ActivePage != st.ActivePage || len(loaded.Windows) != 2 ||
		loaded.Windows[mainWindowKey] != st.Windows[mainWindowKey] || loaded.Windows[secondaryWindowKey] != st.Windows[secondaryWindowKey] {
		t.Fatalf("roundtrip mismatch: got %+v want %+v", loaded, st)
	}

	// Also pure in-memory marshal/unmarshal check without file system.
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var memSt workspaceFileState
	if err := json.Unmarshal(raw, &memSt); err != nil || validateWorkspaceFileState(memSt) != nil {
		t.Fatalf("memory JSON roundtrip invalid: err=%v", err)
	}

	// Build raw corrupted/invalid variants.
	goodJSON, _ := json.Marshal(st)
	trunc := goodJSON[:len(goodJSON)/2]

	mutateMap := func(mut func(m map[string]any)) []byte {
		var m map[string]any
		_ = json.Unmarshal(goodJSON, &m)
		mut(m)
		b, _ := json.Marshal(m)
		return b
	}
	badWindowField := func(mut func(w map[string]any)) []byte {
		return mutateMap(func(m map[string]any) {
			winMap := m["windows"].(map[string]any)
			entry := winMap[mainWindowKey].(map[string]any)
			mut(entry)
		})
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"corrupt non-JSON", []byte("{corrupt json!!")},
		{"empty file", []byte{}},
		{"truncated JSON", trunc},
		{"trailing garbage", append(append([]byte(nil), goodJSON...), []byte(" garbage")...)},
		{"trailing second JSON", append(append([]byte(nil), goodJSON...), []byte("{}")...)},
		{"unknown envelope version 99", mutateMap(func(m map[string]any) { m["version"] = 99 })},
		{"unknown envelope version 0", mutateMap(func(m map[string]any) { m["version"] = 0 })},
		{"negative envelope version", mutateMap(func(m map[string]any) { m["version"] = -3 })},
		{"active page out of range 2", mutateMap(func(m map[string]any) { m["activePage"] = 2 })},
		{"active page negative", mutateMap(func(m map[string]any) { m["activePage"] = -1 })},
		{"unknown extra field", mutateMap(func(m map[string]any) { m["unexpectedSecret"] = "x" })},
		{"nil windows map", mutateMap(func(m map[string]any) { m["windows"] = nil })},
		{"mismatched map key and state key", mutateMap(func(m map[string]any) {
			winMap := m["windows"].(map[string]any)
			entry := winMap[mainWindowKey].(map[string]any)
			entry["key"] = "different-key"
		})},
		{"window entry width negative", badWindowField(func(w map[string]any) { w["normal"].(map[string]any)["Width"] = -100 })},
		{"window entry width zero", badWindowField(func(w map[string]any) { w["normal"].(map[string]any)["Width"] = 0 })},
		{"window entry height zero", badWindowField(func(w map[string]any) { w["normal"].(map[string]any)["Height"] = 0 })},
		{"window entry DPI zero", badWindowField(func(w map[string]any) { w["dpi"] = 0 })},
		{"window entry DPI negative", badWindowField(func(w map[string]any) { w["dpi"] = -96 })},
		{"window entry version wrong", badWindowField(func(w map[string]any) { w["version"] = 2 })},
		{"window entry ref work area empty", badWindowField(func(w map[string]any) {
			w["refWorkArea"] = map[string]int32{"Left": 0, "Top": 0, "Right": 0, "Bottom": 0}
		})},
		{"oversized file beyond limit", bytes.Repeat([]byte(" "), maxWorkspaceStateBytes+128)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, tc.data, 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := loadWorkspaceState(path); err == nil {
				t.Fatalf("loadWorkspaceState accepted invalid file (%s): %+v", tc.name, got)
			}
			def, ok := loadOrDefaultWorkspaceState(path)
			if ok || def.Version != workspaceStateVersion || def.ActivePage != 0 || len(def.Windows) != 0 {
				t.Fatalf("safe fallback wrong: ok=%v def=%+v", ok, def)
			}
		})
	}

	// Missing file also safely falls back to defaults without creating file.
	missing := filepath.Join(t.TempDir(), "not-yet-created.json")
	if _, ok := loadOrDefaultWorkspaceState(missing); ok {
		t.Fatal("missing file reported loaded=true")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("load must never create missing files")
	}
	if _, err := loadWorkspaceState(""); err == nil {
		t.Fatal("empty path accepted by loadWorkspaceState")
	}
}

func TestP22WorkspaceWriteFailurePreservesOldAndCleansTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace-state.json")
	oldState := validSampleState()
	if err := saveWorkspaceState(path, oldState); err != nil {
		t.Fatal(err)
	}
	oldBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	assertDirHasOnlyStateFile(t, dir, "workspace-state.json")

	newState := oldState
	newState.ActivePage = 0

	// 1. Rename failure after temp write+sync+close: old file preserved, temp cleaned.
	origRename := renameWorkspaceFile
	renameWorkspaceFile = func(_, _ string) error { return errors.New("injected rename failure") }
	err = saveWorkspaceState(path, newState)
	renameWorkspaceFile = origRename
	if err == nil {
		t.Fatal("expected error on injected rename failure")
	}
	afterBytes, _ := os.ReadFile(path)
	if !bytes.Equal(afterBytes, oldBytes) {
		t.Fatal("old file modified on rename failure")
	}
	assertDirHasOnlyStateFile(t, dir, "workspace-state.json")

	// 2. Mid-write failure after partial write to temp: old file preserved, partial temp cleaned.
	origWrite := writeWorkspaceTempFile
	writeWorkspaceTempFile = func(f *os.File, data []byte) error {
		_, _ = f.Write(data[:16])
		return errors.New("injected disk full mid-write")
	}
	err = saveWorkspaceState(path, newState)
	writeWorkspaceTempFile = origWrite
	if err == nil {
		t.Fatal("expected error on injected temp write failure")
	}
	afterBytes, _ = os.ReadFile(path)
	if !bytes.Equal(afterBytes, oldBytes) {
		t.Fatal("old file modified on mid-write failure")
	}
	assertDirHasOnlyStateFile(t, dir, "workspace-state.json")

	// 3. Non-existent parent directory: fails cleanly without creating directories.
	missingDir := filepath.Join(t.TempDir(), "no-such-subdir")
	if err := saveWorkspaceState(filepath.Join(missingDir, "state.json"), oldState); err == nil {
		t.Fatal("save to missing parent dir succeeded")
	}
	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatal("saveWorkspaceState must not create caller directories implicitly")
	}

	// 4. Invalid state rejected before touching target or creating temp.
	bad := oldState
	badWindows := make(map[string]host.WindowState, len(bad.Windows))
	for k, v := range bad.Windows {
		badWindows[k] = v
	}
	badEntry := badWindows[mainWindowKey]
	badEntry.Normal.Width = -10
	badWindows[mainWindowKey] = badEntry
	bad.Windows = badWindows
	if err := saveWorkspaceState(path, bad); err == nil {
		t.Fatal("invalid window size saved")
	}
	afterBytes, _ = os.ReadFile(path)
	if !bytes.Equal(afterBytes, oldBytes) {
		t.Fatal("invalid state overwrote old file")
	}

	// 5. Oversized serialized payload rejected before temp creation (distinct keys, valid key length <= 128).
	huge := defaultWorkspaceState()
	for i := 0; i < 1200; i++ {
		k := fmt.Sprintf("win-key-%04d-%s", i, strings.Repeat("x", 108))
		huge.Windows[k] = p22ExampleWindowState(k, int32(i), int32(i))
	}
	if err := saveWorkspaceState(path, huge); err == nil {
		t.Fatal("oversized serialized state was written")
	}
	afterBytes, _ = os.ReadFile(path)
	if !bytes.Equal(afterBytes, oldBytes) {
		t.Fatal("oversized state modified old file")
	}
	assertDirHasOnlyStateFile(t, dir, "workspace-state.json")

	// 6. Real atomic rename succeeds and replaces old file cleanly with zero temp leftovers.
	if err := saveWorkspaceState(path, newState); err != nil {
		t.Fatalf("subsequent valid save failed: %v", err)
	}
	gotLoaded, err := loadWorkspaceState(path)
	if err != nil || gotLoaded.ActivePage != newState.ActivePage {
		t.Fatalf("replaced state load mismatch: %+v err=%v", gotLoaded, err)
	}
	assertDirHasOnlyStateFile(t, dir, "workspace-state.json")

	// Empty path never writes anything.
	if err := saveWorkspaceState("", oldState); err == nil {
		t.Fatal("empty path save succeeded")
	}
}

func TestP22WorkspaceExampleTwoWindowSaveExitRestoreRecheck(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "workspace-state.json")

	// Phase 1: open default (no file yet), toggle active page via command, save via command, save-exit via command.
	var savedNormal host.Placement
	err := host.Run(func(a *host.App) error {
		wa := &workspaceApp{app: a, path: path, theme: gfx.DefaultTheme(false), state: defaultWorkspaceState()}
		if err := wa.openWindows(a); err != nil {
			return err
		}
		if wa.mainWin == nil || wa.secWin == nil {
			return errors.New("expected two open windows")
		}
		// Change placement by reopening? Capture initial normal rects from public API:
		initialState := wa.captureNow()
		savedNormal = initialState.Windows[mainWindowKey].Normal
		// Move logical placement to a deterministic in-workarea rect by setting saved JSON then reopening;
		// first verify save & ActivePage toggle via view Activate command:
		v := &workspaceView{key: mainWindowKey, isMain: true, app: wa}
		v.Activate(wa.mainWin, wsIDToggle, wsCmdTogglePage)
		if wa.activePage != 1 {
			return errors.New("TogglePage command did not switch activePage to 1")
		}
		v.Activate(wa.mainWin, wsIDSave, wsCmdSave)
		if st, err := loadWorkspaceState(path); err != nil || st.ActivePage != 1 {
			return errors.New("save command did not persist valid state with activePage 1")
		}
		// Manual recheck command on well-placed windows: zero corrections.
		v.Activate(wa.mainWin, wsIDRecheck, wsCmdRecheck)
		if wa.recheckOpen() != 0 {
			return errors.New("well-placed windows moved on manual recheck")
		}
		// Save and exit command closes both windows -> host.Run returns.
		v.Activate(wa.mainWin, wsIDSaveExit, wsCmdSaveExit)
		return nil
	})
	if err != nil {
		t.Fatalf("phase 1 host.Run: %v", err)
	}
	savedDisk, err := loadWorkspaceState(path)
	if err != nil || savedDisk.ActivePage != 1 || len(savedDisk.Windows) != 2 {
		t.Fatalf("disk state after save-exit invalid: %+v err=%v", savedDisk, err)
	}

	// Phase 2: modify persisted placement in file to a known valid rect inside work area, reopen and verify Options.Placement restore.
	pMod := savedDisk.Windows[mainWindowKey]
	waTmp := savedDisk.Windows[mainWindowKey].RefWorkArea
	// Choose rect safely inside captured work area (work area is large on test desktop):
	wLeft, wTop := waTmp.Left+40, waTmp.Top+30
	wWidth, wHeight := pMod.Normal.Width, pMod.Normal.Height
	if wLeft+wWidth > waTmp.Right || wTop+wHeight > waTmp.Bottom {
		wWidth = min(wWidth, (waTmp.Right-wLeft)/2)
		wHeight = min(wHeight, (waTmp.Bottom-wTop)/2)
	}
	pMod.Normal = host.Placement{Left: wLeft, Top: wTop, Width: wWidth, Height: wHeight}
	savedDisk.Windows[mainWindowKey] = pMod
	if err := saveWorkspaceState(path, savedDisk); err != nil {
		t.Fatal(err)
	}

	err = host.Run(func(a *host.App) error {
		wa := &workspaceApp{app: a, path: path, theme: gfx.DefaultTheme(true), state: defaultWorkspaceState()}
		if err := wa.openWindows(a); err != nil {
			return err
		}
		defer wa.closeAll()
		if wa.activePage != 1 {
			return errors.New("reopened app did not restore ActivePage 1")
		}
		gotP := wa.mainWin.Placement()
		wantP := pMod.Normal
		if gotP.Left != wantP.Left || gotP.Top != wantP.Top || gotP.Width != wantP.Width || gotP.Height != wantP.Height {
			return errors.New("reopened main window position/size did not match persisted WindowState")
		}
		t.Logf("layout restore verified: restored Placement=%+v ActivePage=%d (previous default Normal=%+v)", gotP, wa.activePage, savedNormal)

		// Async Post steps on main window pump: close secondary alone -> wait Done -> reopen via openSecondary -> verify -> SaveExit failure then success.
		vMain := &workspaceView{key: mainWindowKey, isMain: true, app: wa}
		steps := []func(next func()){
			func(next func()) {
				vMain.Activate(wa.mainWin, wsIDSave, wsCmdSave) // persist last known secondary placement
				vSec := &workspaceView{key: secondaryWindowKey, isMain: false, app: wa}
				vSec.Activate(wa.secWin, wsIDCloseSec, wsCmdCloseSecond)
				oldSec := wa.secWin
				deadline := time.Now().Add(5 * time.Second)
				var poll func()
				poll = func() {
					select {
					case <-oldSec.Done():
						next()
						return
					default:
					}
					if time.Now().After(deadline) {
						t.Errorf("timeout waiting for secondary window close")
						wa.closeAll()
						return
					}
					time.AfterFunc(10*time.Millisecond, func() { _ = wa.mainWin.Post(poll) })
				}
				poll()
			},
			func(next func()) {
				if err := wa.openSecondary(); err != nil {
					t.Errorf("openSecondary after single-window close failed: %v", err)
					wa.closeAll()
					return
				}
				if _, ok := wa.secWin.CaptureWindowState(secondaryWindowKey); !ok {
					t.Errorf("reopened secondary window not open")
				}
				next()
			},
			func(next func()) {
				realPath := wa.path
				wa.path = filepath.Join(dir, "nonexistent-subdir", "should-fail.json")
				vMain.Activate(wa.mainWin, wsIDSaveExit, wsCmdSaveExit)
				if _, ok := wa.mainWin.CaptureWindowState(mainWindowKey); !ok {
					t.Errorf("failed SaveExit closed main window despite error")
				}
				wa.path = realPath
				next()
			},
			func(next func()) {
				vMain.Activate(wa.mainWin, wsIDSaveExit, wsCmdSaveExit)
				next()
			},
		}
		idx := 0
		var runNext func()
		runNext = func() {
			if idx >= len(steps) {
				return
			}
			s := steps[idx]
			idx++
			s(runNext)
		}
		_ = wa.mainWin.Post(runNext)
		return nil
	})
	if err != nil {
		t.Fatalf("phase 2 host.Run: %v", err)
	}

	// Phase 3: external corruption of file -> safe default fallback, corrupt file not overwritten on load.
	if err := os.WriteFile(path, []byte("corrupted-file-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = host.Run(func(a *host.App) error {
		wa := &workspaceApp{app: a, path: path, theme: gfx.DefaultTheme(false), state: defaultWorkspaceState()}
		if err := wa.openWindows(a); err != nil {
			return err
		}
		defer wa.closeAll()
		if wa.activePage != 0 {
			return errors.New("corrupted state did not fall back to default ActivePage 0")
		}
		rawAfterLoad, _ := os.ReadFile(path)
		if string(rawAfterLoad) != "corrupted-file-content" {
			return errors.New("load overwrote corrupted file without explicit save")
		}
		// Explicit save after fallback writes clean valid state back.
		if err := wa.saveNow(); err != nil {
			return err
		}
		if _, err := loadWorkspaceState(path); err != nil {
			return errors.New("explicit save after fallback did not produce valid JSON")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("phase 3 host.Run: %v", err)
	}

	// Example -smoke helper: in-memory only, opens/closes windows on isolated desktop, writes nothing.
	if err := runWorkspace(true, "", true); err != nil {
		t.Fatalf("in-memory smoke helper failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "workspace-state.json")); err != nil {
		t.Fatalf("smoke deleted/modified unexpected file? err=%v", err)
	}
}
