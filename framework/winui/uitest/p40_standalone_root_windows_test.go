package uitest

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestP40StandaloneRoot verifies both independent Git module roots and nested
// framework/winui layouts through the production layout audit and package-winui
// Build/Verify parameter sets, without touching any shared repository.
func TestP40StandaloneRoot(t *testing.T) {
	root := p40Root(t)
	candidateScript := filepath.Join(root, "scripts", "p31-candidate.ps1")
	packageScript := filepath.Join(root, "scripts", "package-winui.ps1")
	goExe := filepath.Join(runtime.GOROOT(), "bin", "go.exe")
	for _, standalone := range []bool{true, false} {
		layout := "nested-module"
		if standalone {
			layout = "standalone-root"
		}
		t.Run(layout, func(t *testing.T) {
			repo, module := p40SourceFixture(t, standalone, false)
			// Install the production package-winui.ps1 into the fixture module so
			// its real sibling-layout resolution and offline test gate are exercised.
			if err := os.WriteFile(filepath.Join(module, "scripts", "package-winui.ps1"),
				mustRead(t, packageScript), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(module, "scripts", "test-winui.ps1"),
				[]byte("param([string]$GoExe = 'go', [switch]$Win7)\n# offline packaged gate fixture\nexit 0\n"), 0600); err != nil {
				t.Fatal(err)
			}
			p40Git(t, repo, "add", "--all")
			p40Git(t, repo, "commit", "--quiet", "-m", "package layout fixture")
			commit := p40Git(t, repo, "rev-parse", "HEAD")
			expectedTree := p40Git(t, repo, "rev-parse", commit+"^{tree}")
			if !standalone {
				expectedTree = p40Git(t, repo, "rev-parse", commit+":framework/winui")
			}

			// 1. Layout audit in a fresh output directory.
			auditOut := filepath.Join(t.TempDir(), "audit-out")
			auditReport := filepath.Join(t.TempDir(), "layout.json")
			text, code := p40Run(t, candidateScript, "-Mode", "Audit", "-Audit", "Layout",
				"-Version", p40RC2, "-ModuleDir", module, "-OutDir", auditOut, "-ReportPath", auditReport)
			if code != 0 {
				t.Fatalf("layout audit failed (exit %d): %s", code, text)
			}
			audit := p40JSON(t, auditReport)
			if audit["status"] != "pass" || audit["module_layout"] != layout ||
				audit["source_commit"] != commit || audit["module_tree"] != expectedTree ||
				audit["archive_source_matches"] != true || audit["source_sha256"] != p31SHA(t, audit["archive"].(string)) {
				t.Fatalf("unexpected layout audit: %v", audit)
			}
			if !standalone && audit["module_prefix"] != "framework/winui" {
				t.Fatalf("wrong nested module prefix: %v", audit["module_prefix"])
			}
			checkArchiveContents(t, audit["archive"].(string), standalone)

			// 2. package-winui.ps1 Build in a second fresh output directory.
			buildOut := filepath.Join(t.TempDir(), "package-out")
			buildText, buildCode := p40Run(t, filepath.Join(module, "scripts", "package-winui.ps1"),
				"-OutDir", buildOut, "-Win7GoExe", goExe)
			if buildCode != 0 {
				t.Fatalf("package-winui Build failed (exit %d): %s", buildCode, buildText)
			}
			if !strings.Contains(buildText, "REVISION="+commit) ||
				!strings.Contains(buildText, "VERIFIED_TREE=") {
				t.Fatalf("missing package-winui build output constants: %s", buildText)
			}
			var archivePath, archiveSHA string
			for _, line := range strings.Split(buildText, "\n") {
				line = strings.TrimSpace(line)
				if after, ok := strings.CutPrefix(line, "SOURCE="); ok {
					archivePath = strings.TrimSpace(after)
				}
				if after, ok := strings.CutPrefix(line, "SHA256="); ok {
					archiveSHA = strings.TrimSpace(after)
				}
			}
			if archivePath == "" || archiveSHA != p31SHA(t, archivePath) {
				t.Fatalf("package-winui build did not publish a matching archive: %q %q", archivePath, archiveSHA)
			}
			checkArchiveContents(t, archivePath, standalone)

			// 3. package-winui.ps1 Verify parameter set accepts the exact digest and
			// rejects a different digest without rewriting the existing archive.
			verifyText, verifyCode := p40Run(t, filepath.Join(module, "scripts", "package-winui.ps1"),
				"-Archive", archivePath, "-ExpectedSHA256", archiveSHA)
			if verifyCode != 0 || strings.TrimSpace(verifyText) != "SHA256 MATCH" {
				t.Fatalf("package-winui Verify failed: exit %d %s", verifyCode, verifyText)
			}
			before := p31SHA(t, archivePath)
			_, badCode := p40Run(t, filepath.Join(module, "scripts", "package-winui.ps1"),
				"-Archive", archivePath, "-ExpectedSHA256", strings.Repeat("A", 64))
			if badCode == 0 || p31SHA(t, archivePath) != before {
				t.Fatalf("wrong digest was accepted or modified the archive")
			}
		})
	}
}

func checkArchiveContents(t *testing.T, zipPath string, standalone bool) {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	want := map[string]bool{
		"winui/go.mod":                    true,
		"winui/docs/REFERENCE.md":         true,
		"winui/scripts/package-winui.ps1": true,
		"winui/scripts/test-winui.ps1":    true,
		"winui/data/nested/synthetic.txt": true,
	}
	found := map[string]bool{}
	for _, entry := range zr.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(entry.Name, "/")
		if !strings.HasPrefix(name, "winui/") {
			t.Fatalf("archive entry outside winui/ root: %s", entry.Name)
		}
		found[name] = true
	}
	for name := range want {
		if !found[name] {
			t.Fatalf("archive missing %s (got %v)", name, keysOf(found))
		}
	}
	if len(found) != len(want) {
		t.Fatalf("archive has unexpected entries: %v", keysOf(found))
	}
	if !standalone {
		// Root-only files from the parent repository must never be archived.
		_ = filepath.Join(filepath.Dir(zipPath), "outside.txt")
	}
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
