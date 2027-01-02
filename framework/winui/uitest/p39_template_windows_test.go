package uitest

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func p39SourceRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func p39Toolchain() string {
	return filepath.Join(runtime.GOROOT(), "bin", "go.exe")
}

func p39Env(extra map[string]string) []string {
	managed := map[string]bool{
		"GOWORK": true, "GOOS": true, "GOARCH": true, "GOTOOLCHAIN": true,
		"GOPROXY": true, "CGO_ENABLED": true, "GO111MODULE": true,
	}
	env := make([]string, 0, len(os.Environ())+16)
	for _, entry := range os.Environ() {
		name, _, ok := strings.Cut(entry, "=")
		if ok && managed[strings.ToUpper(name)] {
			continue
		}
		env = append(env, entry)
	}
	values := map[string]string{
		"GOWORK": "off", "GOOS": "windows", "GOARCH": runtime.GOARCH,
		"GOTOOLCHAIN": "local", "GOPROXY": "off", "CGO_ENABLED": "0",
	}
	for k, v := range extra {
		values[k] = v
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+values[k])
	}
	return env
}

func p39Run(t *testing.T, dir, name string, extra map[string]string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = p39Env(extra)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func p39Go(t *testing.T, dir, arch string, extra map[string]string, args ...string) (string, error) {
	t.Helper()
	env := map[string]string{"GOARCH": arch}
	for k, v := range extra {
		env[k] = v
	}
	return p39Run(t, dir, p39Toolchain(), env, args...)
}

// p39SameDriveTemp keeps generated projects and their relative replace on the
// same volume as the framework, without touching the user's TEMP settings.
func p39SameDriveTemp(t *testing.T) string {
	t.Helper()
	src := p39SourceRoot(t)
	base := filepath.Dir(filepath.Dir(filepath.Dir(src)))
	if info, err := os.Stat(base); err == nil && info.IsDir() {
		dir, err := os.MkdirTemp(base, ".p39-cases-*")
		if err == nil {
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			return dir
		}
	}
	return t.TempDir()
}

func p39Generate(t *testing.T, script, winui, project, module, template string, wantOK bool, extra map[string]string) string {
	t.Helper()
	args := []string{
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-File", script,
		"-ProjectDir", project,
		"-Module", module,
		"-WinUI", winui,
		"-GoExe", p39Toolchain(),
	}
	if template != "" {
		args = append(args, "-Template", template)
	}
	out, err := p39Run(t, os.TempDir(), "powershell.exe", extra, args...)
	if wantOK && err != nil {
		t.Fatalf("generate %s template=%q failed: %v\n%s", module, template, err, out)
	}
	if !wantOK && err == nil {
		t.Fatalf("generate %s template=%q unexpectedly succeeded\n%s", module, template, out)
	}
	return out
}

func p39ListFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func p39StageDirs(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".winui-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func p39InspectGenerated(t *testing.T, project, kind string) {
	t.Helper()
	err := filepath.WalkDir(project, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(project, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		logical := "examples/" + kind + "/" + filepath.ToSlash(rel)
		if problems := inspectSource(logical, data); len(problems) != 0 {
			t.Errorf("generated %s: %v", rel, problems)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func p39ReplaceTarget(t *testing.T, project string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(project, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "replace github.com/soldors/winui =>"
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		target := strings.TrimSpace(strings.TrimPrefix(line, prefix))
		if strings.HasPrefix(target, "\"") {
			if unquoted, err := strconv.Unquote(target); err == nil {
				target = unquoted
			}
		}
		return target
	}
	t.Fatalf("go.mod has no WinUI replace line:\n%s", data)
	return ""
}

func p39SamePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(absA); err == nil {
		absA = resolved
	}
	if resolved, err := filepath.EvalSymlinks(absB); err == nil {
		absB = resolved
	}
	return strings.EqualFold(filepath.Clean(absA), filepath.Clean(absB))
}

func p39ResolveReplace(t *testing.T, project string) string {
	t.Helper()
	target := p39ReplaceTarget(t, project)
	if !filepath.IsAbs(target) && filepath.VolumeName(target) == "" {
		target = filepath.Join(project, filepath.FromSlash(target))
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func p39ModuleDir(t *testing.T, project, arch string) string {
	t.Helper()
	out, err := p39Go(t, project, arch, nil, "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", "github.com/soldors/winui")
	if err != nil {
		t.Fatalf("go list module dir failed: %v\n%s", err, out)
	}
	return strings.TrimSpace(out)
}

func p39CheckDeps(t *testing.T, project, arch, module string) []string {
	t.Helper()
	out, err := p39Go(t, project, arch, nil, "list", "-mod=readonly", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".")
	if err != nil {
		t.Fatalf("go list deps (%s) failed: %v\n%s", arch, err, out)
	}
	seen := map[string]bool{}
	core := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		dep := strings.TrimSpace(line)
		if dep == "" {
			continue
		}
		seen[dep] = true
		allowed := dep == module || strings.HasPrefix(dep, module+"/") ||
			strings.HasPrefix(dep, "github.com/soldors/winui/") ||
			dep == "golang.org/x/sys/windows" || strings.HasPrefix(dep, "golang.org/x/sys/windows/")
		if !allowed {
			t.Errorf("generated %s dependency outside public/offline closure: %s", arch, dep)
		}
		if strings.Contains(dep, "uitest") || strings.Contains(dep, "opstool") {
			t.Errorf("generated %s depends on test or business package: %s", arch, dep)
		}
		switch dep {
		case "github.com/soldors/winui/gfx", "github.com/soldors/winui/host", "github.com/soldors/winui/widget":
			core[dep] = true
		}
	}
	for _, need := range []string{"github.com/soldors/winui/gfx", "github.com/soldors/winui/host", "github.com/soldors/winui/widget"} {
		if !core[need] {
			t.Errorf("generated %s dependency closure missing %s; got %v", arch, need, seen)
		}
	}
	return keysOf(seen)
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func p39BuildExe(t *testing.T, project, name, arch string) string {
	t.Helper()
	out, err := p39Go(t, project, arch, nil, "build", "-mod=readonly", "-o", name, ".")
	if err != nil {
		t.Fatalf("build %s (%s): %v\n%s", name, arch, err, out)
	}
	return filepath.Join(project, name)
}

func p39SmokeExe(t *testing.T, exe string) string {
	t.Helper()
	out, err := p39Run(t, filepath.Dir(exe), exe, nil, "-smoke")
	if err != nil {
		t.Fatalf("smoke %s: %v\n%s", filepath.Base(exe), err, out)
	}
	return out
}

func TestP39TemplateDefault(t *testing.T) {
	src := p39SourceRoot(t)
	script := filepath.Join(src, "scripts", "new-winui-project.ps1")
	base := p39SameDriveTemp(t)
	oldProject := filepath.Join(base, "旧命令 项目")
	explicitProject := filepath.Join(base, "显式 Minimal 项目")
	if err := os.Mkdir(explicitProject, 0o700); err != nil {
		t.Fatal(err)
	}
	const module = "example.org/p39/default"
	p39Generate(t, script, src, oldProject, module, "", true, nil)
	p39Generate(t, script, src, explicitProject, module, "Minimal", true, nil)
	want := []string{"go.mod", "go.sum", "main_windows.go"}
	for name, project := range map[string]string{"old": oldProject, "explicit": explicitProject} {
		files := p39ListFiles(t, project)
		if strings.Join(files, ",") != strings.Join(want, ",") {
			t.Fatalf("%s Minimal file contract mismatch: got %v want %v", name, files, want)
		}
	}
	for _, file := range want {
		a, err := os.ReadFile(filepath.Join(oldProject, file))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(explicitProject, file))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("old command and explicit Minimal differ in %s", file)
		}
	}
	tmpl, err := os.ReadFile(filepath.Join(src, "templates", "main_windows.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	mainSrc, err := os.ReadFile(filepath.Join(oldProject, "main_windows.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mainSrc, tmpl) {
		t.Error("Minimal template output no longer matches templates/main_windows.go.tmpl")
	}
	p39InspectGenerated(t, oldProject, "template")
	replace := p39ReplaceTarget(t, oldProject)
	if filepath.IsAbs(replace) || filepath.VolumeName(replace) != "" || strings.HasPrefix(replace, "/") {
		t.Errorf("same-drive Minimal replace is not portable relative path: %q", replace)
	}
	if !p39SamePath(p39ResolveReplace(t, oldProject), src) {
		t.Errorf("Minimal replace %q does not resolve to framework", replace)
	}
	if resolved := p39ModuleDir(t, oldProject, runtime.GOARCH); !p39SamePath(resolved, src) {
		t.Errorf("go list resolved %q instead of %q", resolved, src)
	}
	if dirs := p39StageDirs(t, base); len(dirs) != 0 {
		t.Errorf("temporary staging directories left behind: %v", dirs)
	}
	exe := p39BuildExe(t, oldProject, "minimal-"+runtime.GOARCH+".exe", runtime.GOARCH)
	_ = p39SmokeExe(t, exe)
}

func TestP39TemplateWorkbench(t *testing.T) {
	src := p39SourceRoot(t)
	script := filepath.Join(src, "scripts", "new-winui-project.ps1")
	base := p39SameDriveTemp(t)
	project := filepath.Join(base, "工作台 项目 中文")
	const module = "example.org/p39/workbench"
	p39Generate(t, script, src, project, module, "Workbench", true, nil)
	want := []string{"go.mod", "go.sum", "items.go", "main_windows.go", "workbench.go"}
	files := p39ListFiles(t, project)
	if strings.Join(files, ",") != strings.Join(want, ",") {
		t.Fatalf("Workbench file contract mismatch: got %v want %v", files, want)
	}
	p39InspectGenerated(t, project, "workbench")
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(project, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	mainSrc := read("main_windows.go")
	viewSrc := read("workbench.go")
	dataSrc := read("items.go")
	for _, token := range []string{"host.RunChecks", "WORKBENCH_SMOKE_PASS", "flag.Bool(\"smoke\""} {
		if !strings.Contains(mainSrc, token) {
			t.Errorf("generated main_windows.go missing %q", token)
		}
	}
	for _, token := range []string{
		"widget.Arranger", ".Column(", ".Row(", ".SplitPane(", "widget.Split",
		"host.ShortcutBinding", "host.ShortcutLetter", "host.ShortcutCombo",
		"host.KeyEvent", "w.MoveFocus", "w.DispatchShortcut",
		"widget.TextField", "widget.Table", "widget.StatusBar", "widget.Feedback", "widget.EmptyState",
		"func (v *workbenchView) Draw", "func (v *workbenchView) Activate", "func (v *workbenchView) Key",
		"func (v *workbenchView) Drag", "func (v *workbenchView) CanClose", "smokeCheck",
	} {
		if !strings.Contains(viewSrc, token) {
			t.Errorf("generated workbench.go missing %q", token)
		}
	}
	for _, token := range []string{"RowKey(", "CellText(", "syntheticWorkItems", "filterWorkItems", "TableRows"} {
		if !strings.Contains(dataSrc, token) && !strings.Contains(viewSrc, token) {
			t.Errorf("generated Workbench sources missing %q", token)
		}
	}
	replace := p39ReplaceTarget(t, project)
	if filepath.IsAbs(replace) || filepath.VolumeName(replace) != "" {
		t.Errorf("Workbench same-drive replace is not relative: %q", replace)
	}
	if resolved := p39ModuleDir(t, project, runtime.GOARCH); !p39SamePath(resolved, src) {
		t.Errorf("Workbench resolves WinUI to %q instead of %q", resolved, src)
	}
	exe := p39BuildExe(t, project, "workbench-"+runtime.GOARCH+".exe", runtime.GOARCH)
	smokeOut := p39SmokeExe(t, exe)
	if !strings.Contains(smokeOut, "WORKBENCH_SMOKE_PASS") {
		t.Errorf("Workbench -smoke success missing marker: %q", smokeOut)
	}
	if !strings.Contains(smokeOut, "WORKBENCH_SMOKE_PASS") {
		t.Fatal("workbench smoke marker absent")
	}

	// Drive the generated view in a temporary isolated probe window at two
	// sizes, resize it with the real Win32 window, and verify filter, selection,
	// theme, focus shortcut, reset and close guard from outside the template.
	probe := p39WorkbenchProbeSource
	if err := os.WriteFile(filepath.Join(project, "workbench_probe_test.go"), []byte(probe), 0o600); err != nil {
		t.Fatal(err)
	}
	probeOut, err := p39Go(t, project, runtime.GOARCH, nil, "test", "-mod=readonly", "-count=1", "-run", "^TestP39WorkbenchProbe$", "-v", ".")
	if err != nil {
		t.Fatalf("Workbench probe failed: %v\n%s", err, probeOut)
	}
	if !strings.Contains(probeOut, "--- PASS: TestP39WorkbenchProbe ") {
		t.Fatalf("Workbench probe did not report PASS:\n%s", probeOut)
	}
	if dirs := p39StageDirs(t, base); len(dirs) != 0 {
		t.Errorf("temporary staging directories left behind: %v", dirs)
	}
}

func TestP39TemplateSafety(t *testing.T) {
	src := p39SourceRoot(t)
	script := filepath.Join(src, "scripts", "new-winui-project.ps1")
	base := p39SameDriveTemp(t)
	goModPath := filepath.Join(src, "go.mod")
	goModBefore, err := os.ReadFile(goModPath)
	if err != nil {
		t.Fatal(err)
	}

	// Successful generation under Chinese/space paths including missing parents.
	successProject := filepath.Join(base, "中文 父目录", "子 项目")
	p39Generate(t, script, src, successProject, "example.org/p39/safetyok", "Minimal", true, nil)
	if files := p39ListFiles(t, successProject); strings.Join(files, ",") != "go.mod,go.sum,main_windows.go" {
		t.Errorf("Chinese/space project file contract mismatch: %v", files)
	}
	if dirs := p39StageDirs(t, filepath.Dir(successProject)); len(dirs) != 0 {
		t.Errorf("staging leftovers after success: %v", dirs)
	}

	// Invalid module names never publish or leave staging behind.
	for i, module := range []string{"../invalid", "github.com/soldors/winui", "example.org/bad module", "example.org/工具", "-bad"} {
		target := filepath.Join(base, fmt.Sprintf("invalid-%d", i))
		p39Generate(t, script, src, target, module, "", false, nil)
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("invalid module %q published target (err=%v)", module, err)
		}
	}
	if dirs := p39StageDirs(t, base); len(dirs) != 0 {
		t.Errorf("staging leftovers after invalid modules: %v", dirs)
	}

	// Non-empty directory and sentinel file remain byte-for-byte untouched.
	nonEmpty := filepath.Join(base, "已有 目录")
	if err := os.Mkdir(nonEmpty, 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(nonEmpty, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("sentinel-keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	p39Generate(t, script, src, nonEmpty, "example.org/p39/nonempty", "", false, nil)
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "sentinel-keep" {
		t.Errorf("non-empty target sentinel changed: %q err=%v", data, err)
	}
	if entries, err := os.ReadDir(nonEmpty); err != nil || len(entries) != 1 || entries[0].Name() != "keep.txt" {
		t.Errorf("non-empty target gained entries: %v err=%v", entries, err)
	}
	existingFile := filepath.Join(base, "目标文件")
	if err := os.WriteFile(existingFile, []byte("file-keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	p39Generate(t, script, src, existingFile, "example.org/p39/file", "", false, nil)
	if data, err := os.ReadFile(existingFile); err != nil || string(data) != "file-keep" {
		t.Errorf("existing file target changed: %q err=%v", data, err)
	}

	// Source itself, a source child, and the source parent are rejected.
	p39Generate(t, script, src, src, "example.org/p39/source", "", false, nil)
	sourceChild := filepath.Join(src, "p39-should-not-exist")
	t.Cleanup(func() { _ = os.RemoveAll(sourceChild) })
	p39Generate(t, script, src, sourceChild, "example.org/p39/child", "", false, nil)
	if _, err := os.Lstat(sourceChild); !os.IsNotExist(err) {
		t.Errorf("generator created a project inside WinUI: %v", err)
	}
	p39Generate(t, script, src, filepath.Dir(src), "example.org/p39/parent", "", false, nil)

	// A junction resolving back into WinUI must be rejected without writing there.
	linkParent := t.TempDir()
	link := filepath.Join(linkParent, "绕回 源")
	quotedLink := "'" + strings.ReplaceAll(link, "'", "''") + "'"
	quotedSrc := "'" + strings.ReplaceAll(src, "'", "''") + "'"
	mklink := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		"New-Item -ItemType Junction -Path "+quotedLink+" -Target "+quotedSrc+" | Out-Null")
	if out, err := mklink.CombinedOutput(); err != nil {
		t.Fatalf("cannot create junction for safety test: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"Remove-Item -LiteralPath "+quotedLink+" -Force -ErrorAction SilentlyContinue").Run()
	})
	linkedTarget := filepath.Join(link, "p39-linked-out")
	p39Generate(t, script, src, linkedTarget, "example.org/p39/link", "", false, nil)
	if _, err := os.Lstat(filepath.Join(src, "p39-linked-out")); !os.IsNotExist(err) {
		t.Errorf("junction traversal created a project inside WinUI: %v", err)
	}
	if _, err := os.Lstat(linkedTarget); !os.IsNotExist(err) {
		t.Errorf("junction target unexpectedly exists: %v", err)
	}

	// A target that appears late is never overwritten and staging is removed.
	lateTarget := filepath.Join(base, "late-项目")
	p39Generate(t, script, src, lateTarget, "example.org/p39/late", "", false, map[string]string{"WINUI_NEW_PROJECT_TEST_LATE_TARGET": "1"})
	if data, err := os.ReadFile(filepath.Join(lateTarget, "late-target.txt")); err != nil || string(data) != "late target sentinel" {
		t.Errorf("late target sentinel missing/changed: %q err=%v", data, err)
	}
	if entries, err := os.ReadDir(lateTarget); err != nil || len(entries) != 1 || entries[0].Name() != "late-target.txt" {
		t.Errorf("late target gained entries: %v err=%v", entries, err)
	}

	// Mid-stage failure removes only the objects created for this attempt.
	nestedParent := filepath.Join(base, "新父目录", "新子目录")
	stageFailTarget := filepath.Join(nestedParent, "项目")
	p39Generate(t, script, src, stageFailTarget, "example.org/p39/stagefail", "", false, map[string]string{"WINUI_NEW_PROJECT_TEST_FAIL_STAGE": "1"})
	if _, err := os.Stat(stageFailTarget); !os.IsNotExist(err) {
		t.Errorf("failed staging published a target: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "新父目录")); !os.IsNotExist(err) {
		t.Errorf("created parent directory left behind after early failure: %v", err)
	}
	if dirs := p39StageDirs(t, base); len(dirs) != 0 {
		t.Errorf("staging leftovers after mid-stage failure: %v", dirs)
	}

	// Mid-publish failure into a pre-existing empty directory deletes only the
	// files moved by this generator and preserves the user's directory.
	rollbackTarget := filepath.Join(base, "空目标 回滚")
	if err := os.Mkdir(rollbackTarget, 0o700); err != nil {
		t.Fatal(err)
	}
	p39Generate(t, script, src, rollbackTarget, "example.org/p39/rollback", "", false, map[string]string{"WINUI_NEW_PROJECT_TEST_FAIL_AFTER_FILES": "1"})
	if info, err := os.Stat(rollbackTarget); err != nil || !info.IsDir() {
		t.Errorf("pre-existing empty target directory was removed: %v err=%v", info, err)
	}
	if entries, err := os.ReadDir(rollbackTarget); err != nil || len(entries) != 0 {
		t.Errorf("rollback target is not empty after failure: %v err=%v", entries, err)
	}
	if dirs := p39StageDirs(t, base); len(dirs) != 0 {
		t.Errorf("staging leftovers after publish failure: %v", dirs)
	}

	goModAfter, err := os.ReadFile(goModPath)
	if err != nil || !bytes.Equal(goModAfter, goModBefore) {
		t.Errorf("framework go.mod changed during safety tests: %v", err)
	}
}

func TestP39TemplateOffline(t *testing.T) {
	src := p39SourceRoot(t)
	root := t.TempDir()
	copied := filepath.Join(root, "WinUI 副本 中文")
	if err := os.CopyFS(copied, os.DirFS(src)); err != nil {
		t.Fatalf("copy framework: %v", err)
	}
	copiedScript := filepath.Join(copied, "scripts", "new-winui-project.ps1")
	if _, err := os.Stat(filepath.Join(copied, "go.mod")); err != nil {
		t.Fatalf("framework copy missing go.mod: %v", err)
	}
	sdk := p39Toolchain()
	goRootOut, err := p39Run(t, root, sdk, nil, "env", "GOROOT")
	if err != nil {
		t.Fatalf("go env GOROOT: %v\n%s", err, goRootOut)
	}
	if !p39SamePath(strings.TrimSpace(goRootOut), runtime.GOROOT()) {
		t.Errorf("root GOROOT=%q does not match test toolchain %q", strings.TrimSpace(goRootOut), runtime.GOROOT())
	}
	verOut, err := p39Run(t, root, sdk, nil, "version")
	if err != nil || !strings.Contains(verOut, runtime.Version()) {
		t.Errorf("go version mismatch: %q err=%v want %s", verOut, err, runtime.Version())
	}
	for _, tc := range []struct {
		name, module, template, marker string
	}{
		{"Minimal", "example.org/p39/offline/minimal", "", ""},
		{"Workbench", "example.org/p39/offline/workbench", "Workbench", "WORKBENCH_SMOKE_PASS"},
	} {
		project := filepath.Join(root, "项目 "+tc.name+" 中文")
		p39Generate(t, copiedScript, copied, project, tc.module, tc.template, true, nil)
		p39InspectGenerated(t, project, strings.ToLower(tc.name))
		replace := p39ReplaceTarget(t, project)
		if filepath.IsAbs(replace) || filepath.VolumeName(replace) != "" {
			t.Errorf("%s replace should be relative inside same-drive copy: %q", tc.name, replace)
		}
		if !p39SamePath(p39ResolveReplace(t, project), copied) {
			t.Errorf("%s replace %q does not resolve to framework copy", tc.name, replace)
		}
		goModData, err := os.ReadFile(filepath.Join(project, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(filepath.ToSlash(string(goModData)), filepath.ToSlash(src)) {
			t.Errorf("%s go.mod references original framework path instead of copy", tc.name)
		}
		for _, arch := range []string{"amd64", "386"} {
			if resolved := p39ModuleDir(t, project, arch); !p39SamePath(resolved, copied) {
				t.Errorf("%s/%s resolves WinUI to %q instead of copied %q", tc.name, arch, resolved, copied)
			}
			_ = p39CheckDeps(t, project, arch, tc.module)
			exe := p39BuildExe(t, project, tc.name+"-"+arch+".exe", arch)
			out := p39SmokeExe(t, exe)
			if tc.marker != "" && !strings.Contains(out, tc.marker) {
				t.Errorf("%s/%s smoke missing %s: %q", tc.name, arch, tc.marker, out)
			}
		}
	}

	// Different-volume targets fall back to the existing absolute replace
	// compatibility path; same-drive targets above remain relative.
	targetTemp := t.TempDir()
	if filepath.VolumeName(targetTemp) != "" && !strings.EqualFold(filepath.VolumeName(targetTemp), filepath.VolumeName(src)) {
		cross := filepath.Join(targetTemp, "跨盘 项目")
		p39Generate(t, filepath.Join(src, "scripts", "new-winui-project.ps1"), src, cross, "example.org/p39/crossdrive", "Minimal", true, nil)
		replace := p39ReplaceTarget(t, cross)
		if !filepath.IsAbs(replace) && filepath.VolumeName(replace) == "" {
			t.Errorf("cross-volume replace should use compatible absolute path: %q", replace)
		}
		if resolved := p39ModuleDir(t, cross, runtime.GOARCH); !p39SamePath(resolved, src) {
			t.Errorf("cross-volume project resolves %q instead of %q", resolved, src)
		}
	}
}

const p39WorkbenchProbeSource = `package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }

func TestP39WorkbenchProbe(t *testing.T) {
	const title = "P39 Workbench Probe Window"
	v := newWorkbenchView()
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{
			Title: title, Width: 460, Height: 360, MinWidth: 420, MinHeight: 320,
			Theme: gfx.DefaultTheme(false),
		}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		v.win = w
		for _, b := range shortcutBindings() {
			if err := w.RegisterShortcut(b); err != nil {
				return err
			}
		}
		if w.Snapshot() == nil {
			return errors.New("initial snapshot missing")
		}
		narrowLeft := v.leftBox.Right - v.leftBox.Left
		narrowRight := v.rightBox.Right - v.rightBox.Left
		narrowMain := v.mainBox.Right - v.mainBox.Left
		if narrowLeft <= 0 || narrowRight <= 0 || v.leftBox.Right > v.rightBox.Left {
			return fmt.Errorf("narrow split invalid: left=%d right=%d boxes=%v/%v", narrowLeft, narrowRight, v.leftBox, v.rightBox)
		}
		if v.tableR.Right <= v.tableR.Left || v.detailR.Right <= v.detailR.Left {
			return errors.New("narrow table/detail rectangles invalid")
		}
		v.query.Value = "付款"
		v.Activate(w, 0, cmdSearch)
		if len(v.visible) != 2 {
			return fmt.Errorf("filter expected 2 rows, got %d", len(v.visible))
		}
		first := v.selectedID
		if !v.Key(w, host.KeyEvent{Key: 0x28}) || v.selectedID == first {
			return errors.New("keyboard down did not change selection")
		}
		user32 := syscall.NewLazyDLL("user32.dll")
		find := user32.NewProc("FindWindowW")
		move := user32.NewProc("MoveWindow")
		titlePtr, _ := syscall.UTF16PtrFromString(title)
		hwnd, _, _ := find.Call(0, uintptr(unsafe.Pointer(titlePtr)))
		if hwnd == 0 {
			classPtr, _ := syscall.UTF16PtrFromString("Soldors.WinUI.Host.1")
			hwnd, _, _ = find.Call(uintptr(unsafe.Pointer(classPtr)), 0)
		}
		if hwnd == 0 {
			return errors.New("probe HWND not found")
		}
		if r, _, _ := move.Call(hwnd, 0, 0, 960, 600, 1); r == 0 {
			return errors.New("MoveWindow failed")
		}
		w.Invalidate()
		if w.Snapshot() == nil {
			return errors.New("resized snapshot missing")
		}
		wideMain := v.mainBox.Right - v.mainBox.Left
		if wideMain <= narrowMain {
			return fmt.Errorf("layout did not expand after resize: narrow=%d wide=%d", narrowMain, wideMain)
		}
		if v.leftBox.Right > v.rightBox.Left || v.tableR.Right <= v.tableR.Left || v.detailR.Right <= v.detailR.Left {
			return errors.New("wide layout invalid after resize")
		}
		if _, ok := v.selectedItem(); !ok {
			return errors.New("selected detail lost after resize")
		}
		if !w.DispatchShortcut(host.ShortcutCombo{Key: host.ShortcutLetter('t'), Ctrl: true}) || !v.dark {
			return errors.New("theme shortcut did not toggle")
		}
		if w.Snapshot() == nil {
			return errors.New("dark snapshot missing")
		}
		if !w.DispatchShortcut(host.ShortcutCombo{Key: host.ShortcutLetter('f'), Ctrl: true}) {
			return errors.New("focus shortcut did not dispatch")
		}
		w.Invalidate()
		_ = w.Snapshot()
		w.Invalidate()
		if w.Snapshot() == nil || v.searchFieldID == 0 || v.focusedEdit != v.searchFieldID {
			return errors.New("search edit did not receive focus")
		}
		if !w.MoveFocus(host.FocusNext) {
			return errors.New("MoveFocus failed")
		}
		if !w.DispatchShortcut(host.ShortcutCombo{Key: host.ShortcutLetter('r'), Ctrl: true}) {
			return errors.New("reset shortcut did not dispatch")
		}
		w.Invalidate()
		if w.Snapshot() == nil {
			return errors.New("reset snapshot missing")
		}
		if v.query.Value != "" || len(v.visible) != len(syntheticWorkItems()) {
			return errors.New("reset did not restore all rows")
		}
		if !v.CanClose(w) || !v.closed {
			return errors.New("CanClose did not acknowledge close")
		}
		w.Close()
		return nil
	})
	if err != nil {
		t.Fatalf("probe window failed: %v", err)
	}
}
`
