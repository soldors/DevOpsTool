package uitest

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// P31 local candidate drill regressions. Every negative case runs in a
// temporary directory and never modifies the WinUI source module or Git state.
const p31BaselineSHA = "C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B"
const p31CandidateVersion = "v0.1.0-rc.1"

func p31WinUIRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func p31FindBaseline(t *testing.T) string {
	t.Helper()
	return filepath.Join(p31WinUIRoot(t), "uitest", "testdata", "REFERENCE-ffb7e66c.md")
}

func p31SHA(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func p31WriteZip(t *testing.T, path string, files map[string]string) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, e := zw.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(body)); e != nil {
			t.Fatal(e)
		}
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return p31SHA(t, path)
}

func p31SafeFixture(files map[string]string) map[string]string {
	base := map[string]string{
		"winui/go.mod":            "module github.com/soldors/winui\n\ngo 1.26.0\n",
		"winui/docs/REFERENCE.md": "# public API reference\n",
	}
	for k, v := range files {
		base[k] = v
	}
	return base
}

func p31Script(t *testing.T) string {
	t.Helper()
	return filepath.Join(p31WinUIRoot(t), "scripts", "p31-candidate.ps1")
}

func p31Run(t *testing.T, args ...string) (string, map[string]any) {
	t.Helper()
	script := p31Script(t)
	psArgs := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}, args...)
	cmd := exec.CommandContext(t.Context(), "powershell.exe", psArgs...)
	// Let Windows PowerShell initialize its own module path even under pwsh 7.
	for _, entry := range os.Environ() {
		if !strings.EqualFold(strings.SplitN(entry, "=", 2)[0], "PSModulePath") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GOWORK=off", "GOPROXY=off", "CGO_ENABLED=0", "GOARCH="+runtime.GOARCH)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	}
	text := string(out)
	var report map[string]any
	if idx := strings.LastIndex(text, "\n{"); idx >= 0 {
		if json.Unmarshal([]byte(strings.TrimSpace(text[idx+1:])), &report) != nil {
			report = nil
		}
	}
	return text, report
}

func p31ReportFile(t *testing.T, dir string) string {
	t.Helper()
	return filepath.Join(dir, "report.json")
}

func p31ReadReport(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err = json.Unmarshal(data, &report); err != nil {
		t.Fatalf("invalid report %s: %v\n%s", path, err, data)
	}
	return report
}

func p31ScanLeftovers(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".p31-scan-") {
			t.Fatalf("archive extracted before digest verification: %s", e.Name())
		}
	}
}

func TestP31CandidateValidatePass(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	if got := p31SHA(t, baseline); !strings.EqualFold(got, p31BaselineSHA) {
		t.Fatalf("baseline SHA256 = %s, want %s", got, p31BaselineSHA)
	}
	zipPath := filepath.Join(dir, "trusted 候选.zip")
	sha := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	reportPath := p31ReportFile(t, dir)
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "pass" || report["formal_release"] != false || report["version"] != p31CandidateVersion {
		t.Fatalf("unexpected report: %v\n%s", report, out)
	}
	// Verify digest before unpacking the self-generated trusted candidate.
	if got := p31SHA(t, zipPath); got != sha {
		t.Fatalf("digest changed: %s vs %s", got, sha)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	found := map[string]bool{}
	for _, f := range zr.File {
		found[f.Name] = true
	}
	for _, want := range []string{"winui/go.mod", "winui/docs/REFERENCE.md"} {
		if !found[want] {
			t.Fatalf("trusted candidate missing %s", want)
		}
	}
}

func TestP31CandidateVersionInvalid(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	zipPath := filepath.Join(dir, "candidate.zip")
	sha := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	for _, version := range []string{"v0.1.0", "0.1.0-rc.1", "v0.1.0-rc.0", "v01.1.0-rc.1", "v0.1.0-rc.1-dirty", "v0.1.0-RC.1"} {
		reportPath := filepath.Join(dir, "report-"+strings.NewReplacer(".", "_", "-", "_").Replace(version)+".json")
		out, _ := p31Run(t, "-Mode", "Validate", "-Version", version,
			"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha, "-ReportPath", reportPath)
		report := p31ReadReport(t, reportPath)
		if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "version_format") {
			t.Fatalf("accepted invalid version %q: %v\n%s", version, report, out)
		}
	}
	p31ScanLeftovers(t, dir)
}

func TestP31CandidateBaselineMismatch(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	zipPath := filepath.Join(dir, "candidate.zip")
	sha := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	reportPath := p31ReportFile(t, dir)
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-BaselineSHA256", strings.Repeat("0", 64),
		"-Archive", zipPath, "-ExpectedSHA256", sha, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "baseline_sha256") {
		t.Fatalf("baseline digest mismatch not rejected: %v\n%s", report, out)
	}
	p31ScanLeftovers(t, dir)
}

func TestP31CandidateAPISignatureDiff(t *testing.T) {
	dir := t.TempDir()
	original := p31FindBaseline(t)
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	// Add a field to a frozen public struct so the compatibility comparison
	// reports a breaking signature difference instead of auto-accepting it.
	lines := strings.Split(string(data), "\n")
	inBlock := false
	changed := false
	patched := make([]string, 0, len(lines)+1)
	for _, line := range lines {
		patched = append(patched, line)
		switch {
		case !inBlock && line == "~~~go":
			inBlock = true
		case inBlock && line == "~~~":
			inBlock = false
		case inBlock && !changed && strings.HasPrefix(line, "type ") && strings.Contains(line, "struct {"):
			patched = append(patched, "\tP31Tampered int")
			changed = true
		}
	}
	if !changed {
		t.Fatal("no struct found to modify in baseline fixture")
	}
	tampered := filepath.Join(dir, "REFERENCE-changed.md")
	if err = os.WriteFile(tampered, []byte(strings.Join(patched, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
	sha := p31SHA(t, tampered)
	zipPath := filepath.Join(dir, "candidate.zip")
	zipSHA := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	reportPath := p31ReportFile(t, dir)
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", tampered, "-BaselineSHA256", sha,
		"-Archive", zipPath, "-ExpectedSHA256", zipSHA, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" || report["api_baseline"] != tampered {
		t.Fatalf("signature difference not reported: %v\n%s", report, out)
	}
	if !strings.Contains(out, "api_diff") && !strings.Contains(fmt.Sprint(report["failure"]), "api_diff") {
		t.Fatalf("expected api_diff failure: %v\n%s", report, out)
	}
}

func TestP31CandidateDigestMismatch(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	zipPath := filepath.Join(dir, "candidate.zip")
	p31WriteZip(t, zipPath, p31SafeFixture(nil))
	reportPath := p31ReportFile(t, dir)
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", strings.Repeat("A", 64),
		"-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "SHA256 mismatch") {
		t.Fatalf("digest mismatch not rejected: %v\n%s", report, out)
	}
	p31ScanLeftovers(t, dir)
}

func TestP31CandidateCorruptArchive(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	zipPath := filepath.Join(dir, "broken.zip")
	if err := os.WriteFile(zipPath, []byte("this is not a zip archive"), 0600); err != nil {
		t.Fatal(err)
	}
	sha := p31SHA(t, zipPath)
	reportPath := p31ReportFile(t, dir)
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "archive unusable") {
		t.Fatalf("corrupt archive not rejected: %v\n%s", report, out)
	}
}

func TestP31CandidateOutDirConflict(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	zipPath := filepath.Join(dir, "candidate.zip")
	sha := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	reportPath := p31ReportFile(t, dir)
	inside := filepath.Join(p31WinUIRoot(t), "uitest", "P31 out")
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha,
		"-OutDir", inside, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "inside the source module") {
		t.Fatalf("inside-source output not rejected: %v\n%s", report, out)
	}
	fileTarget := filepath.Join(dir, "file-target")
	if err := os.WriteFile(fileTarget, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	reportPath = filepath.Join(dir, "file-conflict.json")
	out, _ = p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha,
		"-OutDir", fileTarget, "-ReportPath", reportPath)
	report = p31ReadReport(t, reportPath)
	if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "output path is a file") {
		t.Fatalf("file output not rejected: %v\n%s", report, out)
	}
	entries, err := os.ReadDir(p31WinUIRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".p31-scan-") {
			t.Fatalf("scratch created in source module: %s", e.Name())
		}
	}
}

func TestP31CandidateFailurePreservesOldCandidate(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	zipPath := filepath.Join(dir, "candidate.zip")
	sha := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	occupied := filepath.Join(dir, "旧 候选 输出")
	if err := os.Mkdir(occupied, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(occupied, "previous-candidate.zip")
	if err := os.WriteFile(old, []byte("previous trusted candidate"), 0600); err != nil {
		t.Fatal(err)
	}
	reportPath := p31ReportFile(t, dir)
	out, _ := p31Run(t, "-Mode", "Validate", "-Version", "bad-version",
		"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha,
		"-OutDir", occupied, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" {
		t.Fatalf("expected failed run: %v\n%s", report, out)
	}
	got, err := os.ReadFile(old)
	if err != nil || string(got) != "previous trusted candidate" {
		t.Fatalf("old candidate overwritten: %q %v", got, err)
	}
	entries, err := os.ReadDir(occupied)
	if err != nil || len(entries) != 1 {
		t.Fatalf("failure wrote into candidate directory: %v %v", entries, err)
	}
	p31ScanLeftovers(t, dir)
}

func TestP31CandidateArchiveSafety(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	cases := []struct {
		name string
		path string
		body string
		want string
	}{
		{"git", "winui/.git/config", "[core]\n", "forbidden entry"},
		{"credentials", "winui/credentials.env", "TOKEN=redacted\n", "forbidden entry"},
		{"secrets", "winui/secrets.json", "{}\n", "forbidden entry"},
		{"log", "winui/logs/run.log", "trace\n", "forbidden entry"},
		{"cache", "winui/.cache/entry", "cache\n", "forbidden entry"},
		{"absolute", "winui/scripts/dev.ps1", "$root = 'D:\\Codes\\DevOpsTool'\n", "absolute development path"},
		{"absolute-doc", "winui/docs/local.md", "D:\\Users\\example\\project\n", "absolute development path"},
		{"main-repo-inside", "winui/cmd/opstool/main.go", "package main\n", "forbidden entry"},
		{"main-repo-outside", "cmd/opstool/main.go", "package main\n", "Archive root"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sub := filepath.Join(dir, tc.name)
			if err := os.Mkdir(sub, 0700); err != nil {
				t.Fatal(err)
			}
			zipPath := filepath.Join(sub, "candidate.zip")
			sha := p31WriteZip(t, zipPath, p31SafeFixture(map[string]string{tc.path: tc.body}))
			reportPath := p31ReportFile(t, sub)
			out, _ := p31Run(t, "-Mode", "Validate", "-Version", p31CandidateVersion,
				"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", sha, "-ReportPath", reportPath)
			report := p31ReadReport(t, reportPath)
			if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), tc.want) {
				t.Fatalf("accepted unsafe entry %q: %v\n%s", tc.path, report, out)
			}
		})
	}
}

func TestP31CandidateDirtyModuleRejected(t *testing.T) {
	dir := t.TempDir()
	baseline := p31FindBaseline(t)
	repo := filepath.Join(dir, "独立 源码 副本")
	mod := filepath.Join(repo, "framework", "winui")
	if err := os.MkdirAll(mod, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module github.com/soldors/winui\n\ngo 1.26.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("-c", "user.name=P31", "-c", "user.email=p31@example.org", "add", ".")
	git("-c", "user.name=P31", "-c", "user.email=p31@example.org", "commit", "-q", "-m", "fixture")
	if err := os.WriteFile(filepath.Join(mod, "untracked.txt"), []byte("must not be archived"), 0600); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "空 输出 目录")
	if err := os.Mkdir(outDir, 0700); err != nil {
		t.Fatal(err)
	}
	reportPath := p31ReportFile(t, dir)
	sdk := filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	out, _ := p31Run(t, "-Mode", "Full", "-Version", p31CandidateVersion,
		"-Baseline", baseline, "-OutDir", outDir, "-Win7GoExe", sdk, "-GoExe", sdk,
		"-ModuleDir", mod, "-ReportPath", reportPath)
	report := p31ReadReport(t, reportPath)
	if report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "dirty") {
		t.Fatalf("dirty module not rejected before packaging: %v\n%s", report, out)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("packaging ran on dirty module: %v %v", entries, err)
	}
}

func TestP31CandidateReportAndDigestGuards(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "candidate.zip")
	sha := p31WriteZip(t, zipPath, p31SafeFixture(nil))
	reportPath := p31ReportFile(t, dir)
	if err := os.WriteFile(reportPath, []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	p31Run(t, "-Mode", "Validate", "-Archive", zipPath, "-ExpectedSHA256", sha, "-ReportPath", reportPath)
	if b, err := os.ReadFile(reportPath); err != nil || string(b) != "prior" {
		t.Error("overwrote prior report")
	}
	reportPath = filepath.Join(dir, "missing.json")
	p31Run(t, "-Mode", "Validate", "-Archive", zipPath, "-ReportPath", reportPath)
	if report := p31ReadReport(t, reportPath); report["status"] != "failed" || !strings.Contains(fmt.Sprint(report["failure"]), "SHA256") {
		t.Error("accepted archive without expected digest")
	}
	p31ScanLeftovers(t, dir)
}
