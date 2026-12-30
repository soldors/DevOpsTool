package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func TestWorkspaceInstancePolicy(t *testing.T) {
	const workspaceEnv = "OPSTOOL_TEST_INSTANCE_WORKSPACE"
	const toggleEnv = "OPSTOOL_TEST_INSTANCE_TOGGLE"
	if dir := os.Getenv(workspaceEnv); dir != "" {
		if os.Getenv(toggleEnv) == "1" {
			toggleWorkspaceSetting(t)
			fmt.Println("workspace:toggled")
			return
		}
		d := &nativeWindow{}
		lease, err := d.initStartupWorkspace(dir, loadSettingsFile(settingsPath()).AllowMultipleInstances)
		var occupied *workspaceInUseError
		if errors.As(err, &occupied) {
			fmt.Println("workspace:busy")
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Close()
		defer d.closeLiveBoth()
		if d.workspaceInstance > 1 {
			if got := d.workspaceConfigPath("sql_history.jsonl"); filepath.Dir(got) != d.liveDataDir {
				t.Fatalf("isolated SQL history path %q, workbench %q", got, d.liveDataDir)
			}
		}
		records, _, err := d.live.history.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if err := d.live.history.Append(audit.Record{
			Module: audit.ModuleSQL, Action: "run-query", RefID: fmt.Sprint(d.workspaceInstance),
			State: "succeeded", FinishedAt: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		fmt.Printf("workspace:%d records:%d\n", d.workspaceInstance, len(records))
		_, _ = io.Copy(io.Discard, os.Stdin)
		return
	}

	t.Setenv("AppData", t.TempDir())
	t.Setenv(workspaceEnv, filepath.Join(t.TempDir(), "new-workbench"))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launch := func(want string, toggle bool) func() {
		t.Helper()
		cmd := exec.Command(exe, "-test.run=^TestWorkspaceInstancePolicy$")
		if toggle {
			cmd.Env = append(os.Environ(), toggleEnv+"=1")
		}
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		result := make(chan string, 1)
		go func() {
			var lines []string
			s := bufio.NewScanner(stdout)
			for s.Scan() {
				line := s.Text()
				lines = append(lines, line)
				if strings.HasPrefix(line, "workspace:") {
					result <- line
					lines = nil
					break
				}
			}
			if len(lines) != 0 {
				result <- strings.Join(lines, "\n")
			}
			_, _ = io.Copy(io.Discard, stdout)
			done <- cmd.Wait()
		}()
		closed := false
		t.Cleanup(func() {
			if !closed {
				_ = cmd.Process.Kill()
				<-done
			}
		})
		select {
		case got := <-result:
			if got != want {
				t.Fatalf("startup outcome %q, want %q", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("child did not report %q", want)
		}
		return func() {
			t.Helper()
			_ = stdin.Close()
			select {
			case err := <-done:
				closed = true
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("child did not exit")
			}
		}
	}
	start := func(want string) func() {
		t.Helper()
		return launch(want, false)
	}
	primary := start("workspace:1 records:0")
	start("workspace:busy")()

	// Use a fresh GDI process for the settings click, as in a real launch.
	launch("workspace:toggled", true)()
	secondary := start("workspace:2 records:0")
	third := start("workspace:3 records:0")
	third()
	reopened := start("workspace:3 records:1")
	reopened()
	launch("workspace:toggled", true)()
	primary()
	start("workspace:busy")()
	secondary()
	start("workspace:1 records:1")()
}

func toggleWorkspaceSetting(t *testing.T) {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = loadSettingsFile(settingsPath())
	d.settingsDlg = settingsModalState{open: true, page: 4, working: d.app.settings}
	buffer := popupBackBuffer(0, 900, 700)
	if buffer == nil {
		t.Fatal("cannot allocate settings backbuffer")
	}
	defer releasePopupBuffer(0)
	d.settingsModalPaint(buffer.mem, 900, 700)
	for _, hit := range d.settingsDlg.hits {
		if hit.id == "toggle:multiinstance" {
			d.settingsModalClick((hit.rect.Left+hit.rect.Right)/2, (hit.rect.Top+hit.rect.Bottom)/2)
			return
		}
	}
	t.Fatal("missing multi-instance toggle")
}

func TestWorkspaceStartupReportsStorageErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "history.jsonl.writer"), 0o700); err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{}
	_, err := d.initStartupWorkspace(dir, true)
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("startup error = %v, want storage error", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "instances")); !os.IsNotExist(err) {
		t.Fatalf("unexpected fallback workspace: %v", err)
	}
}

func TestSettingsSavingFromOlderWindowPreservesMultiInstanceToggle(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	before := defaultSettings()
	enabled, themed := before, before
	enabled.AllowMultipleInstances = true
	themed.Theme = "dark"
	if err := saveSettingsChanges(before, enabled); err != nil {
		t.Fatal(err)
	}
	if err := saveSettingsChanges(before, themed); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFile(settingsPath())
	if !got.AllowMultipleInstances || got.Theme != "dark" {
		t.Fatalf("settings from the two windows were not combined: %+v", got)
	}
}
