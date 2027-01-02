package uitest

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestP40CandidateFailures uses small offline Git fixtures and the production
// scripts. No process failure, corrupt archive, dirty module or occupied output
// directory may overwrite an existing valid candidate artifact.
func TestP40CandidateFailures(t *testing.T) {
	root := p40Root(t)
	script := filepath.Join(root, "scripts", "p31-candidate.ps1")
	baseline := p31FindBaseline(t)
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go.exe")

	t.Run("process failure preserves diagnostics and does not publish archive", func(t *testing.T) {
		repo, module := p40SourceFixture(t, false, true)
		// Add the frozen baseline and a failing package-winui.ps1 gate so the
		// Full flow reaches verify_digest and fails at a real child process.
		baselineCopy := filepath.Join(module, "uitest", "testdata", "REFERENCE-ffb7e66c.md")
		if err := os.MkdirAll(filepath.Dir(baselineCopy), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(baselineCopy, mustRead(t, baseline), 0600); err != nil {
			t.Fatal(err)
		}
		apiStub := "# Fixture API baseline check, keeps the offline process-failure test focused on verify_digest.\n" +
			"Write-Output '637 -> 796 declarations, 159 changes'\n" +
			"for ($i = 0; $i -lt 159; $i++) { Write-Output 'ADDED fixture.Symbol' }\n" +
			"exit 0\n"
		if err := os.WriteFile(filepath.Join(module, "scripts", "check-winui-api.ps1"), []byte(apiStub), 0600); err != nil {
			t.Fatal(err)
		}
		badVerify := filepath.Join(module, "scripts", "package-winui.ps1")
		if err := os.WriteFile(badVerify, []byte("param([string]$Archive,[string]$ExpectedSHA256)\nWrite-Output 'injected verify failure'\nexit 7\n"), 0600); err != nil {
			t.Fatal(err)
		}
		p40Git(t, repo, "add", "--all")
		p40Git(t, repo, "commit", "--quiet", "-m", "fixture with failing verifier")
		before := p40Git(t, repo, "rev-parse", "HEAD")
		outDir := filepath.Join(t.TempDir(), "失败 输出")
		reportPath := filepath.Join(t.TempDir(), "failed-process.json")
		out, code := p40Run(t, script,
			"-Mode", "Full", "-Version", p40RC2, "-Baseline", baseline,
			"-OutDir", outDir, "-GoExe", goExe, "-Win7GoExe", goExe,
			"-ModuleDir", module, "-ReportPath", reportPath)
		if code == 0 {
			t.Fatalf("injected verifier failure was accepted: %s", out)
		}
		failure := p40JSON(t, reportPath)
		_ = p40Failure(t, failure, "injected verifier failure")
		if failure["failed_step"] != "verify_digest" {
			t.Fatalf("wrong failed step: %v\n%s", failure["failed_step"], out)
		}
		for _, rel := range []string{"p31-failure.json", "p31-steps.log"} {
			if _, err := os.Stat(filepath.Join(outDir, rel)); err != nil {
				t.Fatalf("missing failure diagnostic %s: %v", rel, err)
			}
		}
		if _, err := os.Stat(filepath.Join(outDir, "p31-candidate.json")); !os.IsNotExist(err) {
			t.Fatalf("success marker written for a failed run")
		}
		if zips, _ := filepath.Glob(filepath.Join(outDir, "*.zip")); len(zips) != 0 {
			t.Fatalf("archive published for a failed run: %v", zips)
		}
		if p40Git(t, repo, "rev-parse", "HEAD") != before {
			t.Fatal("failed run changed the fixture commit")
		}
		if dirty := p40Git(t, repo, "status", "--porcelain"); dirty != "" {
			t.Fatalf("failed run modified the fixture module: %s", dirty)
		}
	})

	t.Run("existing candidate is never overwritten", func(t *testing.T) {
		_, module := p40SourceFixture(t, true, true)
		occupied := filepath.Join(t.TempDir(), "已有 候选")
		if err := os.MkdirAll(occupied, 0700); err != nil {
			t.Fatal(err)
		}
		oldZip := filepath.Join(occupied, "winui-source-existing.zip")
		oldBytes := []byte("previous trusted candidate payload")
		if err := os.WriteFile(oldZip, oldBytes, 0600); err != nil {
			t.Fatal(err)
		}
		sentinel := filepath.Join(occupied, "p31-candidate.json")
		sentinelBytes := []byte(`{"status":"pass","version":"v0.1.0-rc.2"}`)
		if err := os.WriteFile(sentinel, sentinelBytes, 0600); err != nil {
			t.Fatal(err)
		}
		reportPath := filepath.Join(t.TempDir(), "occupied.json")
		out, code := p40Run(t, script,
			"-Mode", "Full", "-Version", p40RC2, "-Baseline", baseline,
			"-OutDir", occupied, "-GoExe", goExe, "-Win7GoExe", goExe,
			"-ModuleDir", module, "-ReportPath", reportPath)
		if code == 0 {
			t.Fatalf("occupied output directory was accepted: %s", out)
		}
		_ = p40Failure(t, p40JSON(t, reportPath), "occupied output")
		if string(mustRead(t, oldZip)) != string(oldBytes) || string(mustRead(t, sentinel)) != string(sentinelBytes) {
			t.Fatal("existing candidate artifacts were altered")
		}
		if _, err := os.Stat(filepath.Join(occupied, "p31-failure.json")); !os.IsNotExist(err) {
			t.Fatal("failure diagnostics were written into a trusted occupied directory")
		}
		entries, err := os.ReadDir(occupied)
		if err != nil || len(entries) != 2 {
			t.Fatalf("occupied directory changed: %v %v", entries, err)
		}
	})

	t.Run("corrupt and forbidden archives are rejected in Validate", func(t *testing.T) {
		tmp := t.TempDir()
		broken := filepath.Join(tmp, "broken.zip")
		if err := os.WriteFile(broken, []byte("this is not a zip archive"), 0600); err != nil {
			t.Fatal(err)
		}
		forbidden := filepath.Join(tmp, "forbidden.zip")
		p31WriteZip(t, forbidden, map[string]string{
			"winui/go.mod":      "module github.com/soldors/winui\n\ngo 1.26.0\n",
			"winui/.git/config": "[core]\n",
			"winui/secret.txt":  "must not be published\n",
		})
		for _, zipPath := range []string{broken, forbidden} {
			digest := p31SHA(t, zipPath)
			reportPath := filepath.Join(tmp, "report-"+filepath.Base(zipPath)+".json")
			out, code := p40Run(t, script, "-Mode", "Validate", "-Version", p40RC2,
				"-Baseline", baseline, "-Archive", zipPath, "-ExpectedSHA256", digest,
				"-ReportPath", reportPath)
			if code == 0 {
				t.Fatalf("unsafe archive %s accepted: %s", filepath.Base(zipPath), out)
			}
			cause := p40Failure(t, p40JSON(t, reportPath), filepath.Base(zipPath))
			if !strings.Contains(cause, "archive unusable") && !strings.Contains(cause, "forbidden entry") {
				t.Fatalf("wrong diagnostic for %s: %s", filepath.Base(zipPath), cause)
			}
		}
	})
}
