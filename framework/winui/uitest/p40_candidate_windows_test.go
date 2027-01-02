package uitest

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const p40RC2 = "v0.1.0-rc.2"

var p40Examples = []string{"hello", "monitor", "gallery", "controls", "workspace", "accessibility", "textviewer", "layout"}

func p40Root(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func p40Run(t *testing.T, script string, args ...string) (string, int) {
	t.Helper()
	cmdArgs := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}, args...)
	cmd := exec.CommandContext(t.Context(), "powershell.exe", cmdArgs...)
	for _, entry := range os.Environ() {
		name, _, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(name, "PSModulePath") {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GOOS=windows", "GOARCH="+runtime.GOARCH)
	out, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %s: %v", filepath.Base(script), err)
		}
		code = exit.ExitCode()
	}
	return string(out), code
}

func p40JSON(t *testing.T, path string) map[string]any {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read JSON fixture %s: %v", filepath.Base(path), err)
	}
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatalf("parse JSON %s: %v", filepath.Base(path), err)
	}
	return value
}

func p40WriteJSON(t *testing.T, path string, value any) {
	t.Helper()
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func p40Map(value any, label string) map[string]any {
	m, ok := value.(map[string]any)
	if !ok {
		panic(fmt.Sprintf("fixture %s is %T, want map", label, value))
	}
	return m
}

func p40CandidateReport(t *testing.T, version string) map[string]any {
	t.Helper()
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	steps := []any{}
	registry := map[string]any{}
	modern := map[string]any{}
	win7 := map[string]any{}
	runs := map[string]any{}
	for _, arch := range []string{"amd64", "386"} {
		modern[arch] = p40ExampleRow()
		win7[arch] = p40ExampleRow()
	}
	addStep := func(name, sdk, arch string) {
		steps = append(steps, map[string]any{
			"name": name, "ok": true, "exit_code": 0, "elapsed_ms": 17, "detail": "fixture", "command": "fixture command", "toolchain": sdk, "arch": arch,
		})
	}
	addStep("toolchain_modern", "modern", "amd64,386")
	addStep("toolchain_win7", "win7", "amd64,386")
	addStep("framework_modern", "modern", "amd64")
	addStep("framework_win7", "win7", "386")
	for _, sdk := range []string{"modern", "win7"} {
		for _, arch := range []string{"amd64", "386"} {
			for _, name := range p40Examples {
				kind := "smoke"
				arg := "-smoke"
				if name == "hello" {
					kind, arg = "png", "-dark"
					registry[name] = map[string]any{"kind": kind, "smoke_arg": arg}
				} else {
					registry[name] = map[string]any{"kind": kind, "smoke_arg": arg}
				}
				step := "example_" + name + "_" + arch
				if sdk == "win7" {
					step = "example_win7_" + name + "_" + arch
				}
				addStep(step, sdk, arch)
				run := map[string]any{
					"step": step, "ok": true, "kind": kind, "smoke_arg": arg, "exit_code": 0, "toolchain": sdk, "arch": arch,
				}
				if name == "hello" {
					run["png_ok"], run["png_pixels_verified"] = true, true
					run["png_sha256"] = strings.Repeat("a", 64)
					run["png_size"] = 1024
					run["png"] = map[string]any{"width": 320, "height": 128, "pixels_verified": true}
				}
				runs[sdk+"."+arch+"."+name] = run
			}
		}
	}
	return map[string]any{
		"task": "P31", "kind": "local-release-candidate-drill", "formal_release": false, "version": version, "mode": "Full",
		"status": "pass", "architectures": []any{"amd64", "386"}, "source_commit": strings.Repeat("1", 40),
		"module_tree": strings.Repeat("2", 40), "source_sha256": sha, "module_layout": "nested-module",
		"source_module": "github.com/soldors/winui", "source_zip": "fixture archive",
		"examples_registry": registry, "example_matrix": map[string]any{"amd64": p40ExampleResult(), "386": p40ExampleResult()},
		"example_matrix_by_toolchain": map[string]any{"modern": modern, "win7": win7}, "example_runs": runs, "steps": steps,
		"toolchains": map[string]any{
			"modern": map[string]any{"framework_gate": "PASS", "go_version": "go version fixture windows/amd64", "goroot": "fixture", "patched_sdk": false, "architectures": []any{"amd64", "386"}, "step": "toolchain_modern"},
			"win7":   map[string]any{"framework_gate": "PASS", "go_version": "go version fixture windows/amd64", "goroot": "fixture", "patched_sdk": true, "architectures": []any{"amd64", "386"}, "step": "toolchain_win7"},
		},
		"archive_source_matches": true, "archive_entries": 64,
		"api_diff":            map[string]any{"baseline_declarations": 637, "current_declarations": 796, "added": 159, "changes": 159, "removed": 0, "changed": 0, "struct_changes": 0},
		"api_baseline_sha256": strings.Repeat("3", 64), "api_current_sha256": strings.Repeat("4", 64),
		"template": map[string]any{"matrix": map[string]any{"amd64": "PASS", "386": "PASS"}, "workbench": map[string]any{
			"status": "available", "supported": true, "passed": true,
			"matrix": map[string]any{"amd64": "PASS", "386": "PASS"},
			"runs": map[string]any{
				"amd64": map[string]any{"architecture": "amd64", "smoke": "PASS", "dependencies_closed": true},
				"386":   map[string]any{"architecture": "386", "smoke": "PASS", "dependencies_closed": true},
			},
		}},
	}
}

func p40ExampleRow() map[string]any {
	row := map[string]any{}
	for _, name := range p40Examples {
		row[name] = "PASS"
	}
	return row
}

func p40ExampleResult() map[string]any { return p40ExampleRow() }

func p40CandidateDir(t *testing.T, report map[string]any) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "候选 rc2")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "p31-candidate.json")
	p40WriteJSON(t, path, report)
	return dir, path
}

func p40AuditArgs(script, audit, module, candidate, version, reportPath string, extras ...string) []string {
	args := []string{"-Mode", "Audit", "-Audit", audit, "-Version", version, "-ModuleDir", module, "-CandidateDir", candidate, "-ReportPath", reportPath}
	return append(args, extras...)
}

func p40Failure(t *testing.T, report map[string]any, what string) string {
	t.Helper()
	if report["status"] != "failed" {
		t.Fatalf("%s was accepted as status %v", what, report["status"])
	}
	failure, _ := report["failure"].(string)
	if strings.TrimSpace(failure) == "" {
		t.Fatalf("%s failed without diagnostic", what)
	}
	return failure
}

func TestP40CandidateMatrix(t *testing.T) {
	script := filepath.Join(p40Root(t), "scripts", "p31-candidate.ps1")
	base := p40CandidateReport(t, p40RC2)
	dir, _ := p40CandidateDir(t, base)
	auditReport := filepath.Join(t.TempDir(), "matrix.json")
	output, code := p40Run(t, script, p40AuditArgs(script, "Matrix", p40Root(t), dir, p40RC2, auditReport)...)
	if code != 0 || p40JSON(t, auditReport)["status"] != "pass" {
		t.Fatalf("complete fixture not accepted (exit %d): %s", code, output)
	}
	mutations := []struct {
		name, want string
		edit       func(map[string]any)
	}{
		{"missing layout", "layout", func(r map[string]any) {
			delete(p40Map(r["examples_registry"], "registry"), "layout")
			delete(p40Map(r["example_matrix"], "matrix")["amd64"].(map[string]any), "layout")
			delete(p40Map(r["example_matrix_by_toolchain"], "by-sdk")["modern"].(map[string]any)["386"].(map[string]any), "layout")
			delete(p40Map(r["example_runs"], "runs"), "win7.amd64.layout")
		}},
		{"wrong architecture", "architectures", func(r map[string]any) {
			r["architectures"] = []any{"amd64", "arm64"}
		}},
		{"arch64-only", "386", func(r map[string]any) {
			r["architectures"] = []any{"amd64"}
			delete(p40Map(r["toolchains"], "toolchains")["modern"].(map[string]any), "architectures")
		}},
		{"missing win7 toolchain", "win7", func(r map[string]any) {
			delete(p40Map(r["example_matrix_by_toolchain"], "by-sdk"), "win7")
			delete(p40Map(r["toolchains"], "toolchains"), "win7")
		}},
		{"empty smoke arg", "smoke", func(r map[string]any) {
			p40Map(p40Map(r["example_runs"], "runs")["modern.386.monitor"], "run")["smoke_arg"] = ""
		}},
		{"registry smoke arg changed", "smoke", func(r map[string]any) {
			p40Map(r["examples_registry"], "registry")["gallery"].(map[string]any)["smoke_arg"] = "-dark"
		}},
		{"wrong win7 example result", "control", func(r map[string]any) {
			p40Map(p40Map(r["example_matrix_by_toolchain"], "by-sdk")["win7"].(map[string]any)["amd64"].(map[string]any), "matrix")["controls"] = "FAIL"
		}},
		{"missing matrix result key", "wrong members", func(r map[string]any) {
			delete(p40Map(r["example_matrix"], "matrix")["386"].(map[string]any), "layout")
		}},
		{"missing run", "missing", func(r map[string]any) {
			p40Map(r["example_runs"], "runs")["modern.amd64.layout"] = nil
		}},
		{"reused step from another example", "wrong step", func(r map[string]any) {
			p40Map(p40Map(r["example_runs"], "runs")["modern.amd64.layout"], "layout")["step"] = "example_gallery_amd64"
		}},
		{"fake PNG dimensions", "PNG", func(r map[string]any) {
			p40Map(p40Map(r["example_runs"], "runs")["win7.386.hello"], "run")["png"].(map[string]any)["width"] = 1
		}},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			r := p40CandidateReport(t, p40RC2)
			tc.edit(r)
			d, _ := p40CandidateDir(t, r)
			rp := filepath.Join(t.TempDir(), "failed-matrix.json")
			garbage, actualCode := p40Run(t, script, p40AuditArgs(script, "Matrix", p40Root(t), d, p40RC2, rp)...)
			if actualCode == 0 {
				t.Fatalf("matrix %s accepted: %s", tc.name, garbage)
			}
			cause := p40Failure(t, p40JSON(t, rp), tc.name)
			if !strings.Contains(strings.ToLower(cause), strings.ToLower(tc.want)) {
				t.Fatalf("wrong matrix diagnostic for %s: need %q, got %q; %s", tc.name, tc.want, cause, garbage)
			}
		})
	}
	t.Run("future example must be registered", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/soldors/winui\n\ngo 1.26.0\n"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, name := range p40Examples {
			dir := filepath.Join(root, "examples", name)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			arg := `flag.Bool("smoke", false, "fixture")`
			if name == "hello" {
				arg = `flag.Bool("dark", false, "fixture")`
			}
			if err := os.WriteFile(filepath.Join(dir, "main_windows.go"), []byte("package main\nvar _ = "+arg+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		extra := filepath.Join(root, "examples", "future_extra")
		if err := os.MkdirAll(extra, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(extra, "main_windows.go"), []byte("package main\nfunc main() {}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		rp := filepath.Join(t.TempDir(), "future-example.json")
		candidate := filepath.Join(t.TempDir(), "candidate")
		if err := os.MkdirAll(candidate, 0700); err != nil {
			t.Fatal(err)
		}
		p40WriteJSON(t, filepath.Join(candidate, "p31-candidate.json"), base)
		garbage, actualCode := p40Run(t, script, "-Mode", "Audit", "-Audit", "Matrix", "-Version", p40RC2, "-ModuleDir", root, "-CandidateDir", candidate, "-ReportPath", rp)
		if actualCode == 0 {
			t.Fatalf("unregistered correct-looking fixture was accepted: %s", garbage)
		}
		cause := p40Failure(t, p40JSON(t, rp), "unregistered example")
		if !strings.Contains(strings.ToLower(cause), "unregistered example directory: future_extra") {
			t.Fatalf("unexpected unregistered diagnostic: %s; %s", cause, garbage)
		}
	})
}
