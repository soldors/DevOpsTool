package uitest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Keep this test independent of Git, network access and the parent's workspace.
func TestP24NewProject(t *testing.T) {
	dir := t.TempDir()
	src, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	sdk := filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	script := filepath.Join(src, "scripts", "new-winui-project.ps1")
	create := func(dest, module string, offlineEmpty, wantOK bool) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-ProjectDir", dest, "-Module", module, "-WinUI", src, "-GoExe", sdk)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOPROXY=off", "GOWORK=off", "GOARCH="+runtime.GOARCH)
		if offlineEmpty {
			cmd.Env = append(cmd.Env, "GOMODCACHE="+filepath.Join(dir, "empty mod cache"))
		}
		out, e := cmd.CombinedOutput()
		if (e == nil) != wantOK || (offlineEmpty && !bytes.Contains(out, []byte("module cache"))) {
			t.Fatalf("generate %s: %v\n%s", dest, e, out)
		}
	}
	const mod = "example.org/team/demo"
	const target = "工具 项目"
	project := filepath.Join(dir, target)
	if err = os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	create(target, mod, false, true)
	read := func(name string) []byte {
		b, e := os.ReadFile(filepath.Join(project, name))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	if errs := inspectSource("examples/template/main_windows.go", read("main_windows.go")); len(errs) != 0 {
		t.Fatal(errs)
	}
	runExample(t, project, "-smoke")
	if err = os.WriteFile(filepath.Join(project, "main_windows.go"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	create(target, mod, false, false)
	if string(read("main_windows.go")) != "keep" {
		t.Fatal("existing project overwritten")
	}
	create("invalid", "../invalid", false, false)
	create("missing", mod, true, false)
	for _, name := range []string{"invalid", "missing"} {
		if _, err = os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("published failed generation", name, err)
		}
	}
}
