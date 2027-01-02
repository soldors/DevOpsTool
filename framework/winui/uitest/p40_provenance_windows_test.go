package uitest

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func p40Git(t *testing.T, repo string, args ...string) string {
	t.Helper()
	all := append([]string{"-C", repo, "-c", "user.name=P40 fixture", "-c", "user.email=p40@example.invalid", "-c", "core.autocrlf=false"}, args...)
	cmd := exec.CommandContext(t.Context(), "git", all...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func p40GitBytes(t *testing.T, repo string, args ...string) ([]byte, error) {
	t.Helper()
	repo = filepath.Clean(repo)
	all := append([]string{"-C", repo, "-c", "user.name=P40 fixture", "-c", "user.email=p40@example.invalid", "-c", "core.autocrlf=false"}, args...)
	cmd := exec.CommandContext(t.Context(), "git", all...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("git fixture failed: %w: %s", err, out)
	}
	return out, nil
}

func p40SourceFixture(t *testing.T, standalone bool, scripts bool) (repo, module string) {
	t.Helper()
	root := t.TempDir()
	repo = filepath.Join(root, "fixture-repo")
	module = filepath.Join(repo, "framework", "winui")
	if standalone {
		module = repo
	}
	files := map[string]string{
		"go.mod":                    "module github.com/soldors/winui\n\ngo 1.26.0\n",
		"docs/REFERENCE.md":         "# API fixture\n",
		"scripts/test-winui.ps1":    "# Fixture gate for package layout tests.\n",
		"data/nested/synthetic.txt": "fixture\n",
	}
	for relative, body := range files {
		path := filepath.Join(module, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if scripts {
		rootModule := p40Root(t)
		if err := os.WriteFile(filepath.Join(module, "scripts", "p31-candidate.ps1"), mustRead(t, filepath.Join(rootModule, "scripts", "p31-candidate.ps1")), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(module, "scripts", "package-winui.ps1"), mustRead(t, filepath.Join(rootModule, "scripts", "package-winui.ps1")), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !standalone {
		for name, body := range map[string]string{"outside.txt": "root-only must not be archived", "examples/wrong-module/go.mod": "module other.invalid/not-winui\n"} {
			path := filepath.Join(repo, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p40Git(t, repo, "init", "--quiet")
	p40Git(t, repo, "add", "--all")
	p40Git(t, repo, "commit", "--quiet", "-m", "offline fixture")
	return repo, module
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func p40SnapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		found[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func p40Zip(t *testing.T, repo, module, destination, prefix string) string {
	t.Helper()
	f, err := os.Create(destination)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zw := zip.NewWriter(f)
	commit := p40Git(t, repo, "rev-parse", "HEAD")
	rootDir := filepath.Clean(repo)
	moduleDir := filepath.Clean(module)
	scope := commit + ":framework/winui/"
	prefixScope := ""
	if strings.EqualFold(moduleDir, rootDir) {
		scope = commit + "^{tree}"
	}
	files := map[string][]byte{}
	treeResult, err := p40GitBytes(t, repo, "ls-tree", "-r", scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimRight(string(treeResult), "\r\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		before, path, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("malformed ls-tree fixture: %q", line)
		}
		fields := strings.Fields(before)
		if len(fields) != 3 || fields[1] != "blob" {
			t.Fatalf("unexpected tree entry: %q", line)
		}
		if prefixScope != "" {
			if !strings.HasPrefix(path, prefixScope) {
				continue
			}
			path = strings.TrimPrefix(path, prefixScope)
		}
		content, err := os.ReadFile(filepath.Join(moduleDir, filepath.FromSlash(path)))
		if err != nil {
			t.Fatalf("fixture file %q: %v", path, err)
		}
		files[path] = content
	}
	if len(files) == 0 {
		t.Fatal("fixture repository exported no module files")
	}
	for path, content := range files {
		w, err := zw.Create(prefix + path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p31SHA(t, destination)
}
func p40ProvenanceFixture(t *testing.T, standalone bool, baseline string) (repo, module, candidate, reportPath, zipPath string) {
	t.Helper()
	repo, module = p40SourceFixture(t, standalone, true)
	commit := p40Git(t, repo, "rev-parse", "HEAD")
	tree := p40Git(t, repo, "rev-parse", commit+"^{tree}")
	if !standalone {
		tree = p40Git(t, repo, "rev-parse", commit+":framework/winui")
	}
	candidate = filepath.Join(t.TempDir(), "candidate-delivery")
	if err := os.MkdirAll(candidate, 0700); err != nil {
		t.Fatal(err)
	}
	name := "winui-source-" + commit[:12] + ".zip"
	zipPath = filepath.Join(candidate, name)
	sum := p40Zip(t, repo, module, zipPath, "winui/")
	if err := os.WriteFile(zipPath+".sha256", []byte(sum+"  "+name+"\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	report := p40CandidateReport(t, p40RC2)
	report["task"] = "P31"
	report["source_commit"], report["module_tree"] = commit, tree
	report["source_sha256"], report["source_zip"] = sum, zipPath
	report["module_dir"], report["api_baseline"] = module, baseline
	report["api_baseline_sha256"], report["baseline_sha256_expected"] = p31SHA(t, baseline), p31SHA(t, baseline)
	report["api_current_sha256"] = p31SHA(t, filepath.Join(module, "docs", "REFERENCE.md"))
	report["archive_entries"], report["archive_source_matches"] = float64(6), true
	report["module_layout"] = "standalone-root"
	if !standalone {
		report["module_layout"] = "nested-module"
	}
	reportPath = filepath.Join(candidate, "p31-candidate.json")
	p40WriteJSON(t, reportPath, report)
	return
}

func p40ReadMap(t *testing.T, path string) map[string]any {
	t.Helper()
	return p40JSON(t, path)
}

func p40Reify(t *testing.T, value any, path string) {
	t.Helper()
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(body, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestP40CandidateProvenance(t *testing.T) {
	script := filepath.Join(p40Root(t), "scripts", "p31-candidate.ps1")
	baseline := p31FindBaseline(t)
	frozenSHA := strings.ToUpper(p31SHA(t, baseline))
	_, module, candidateDir, _, _ := p40ProvenanceFixture(t, false, baseline)
	auditReport := filepath.Join(t.TempDir(), "provenance.json")
	result, code := p40Run(t, script, p40AuditArgs(script, "Provenance", module, candidateDir, p40RC2, auditReport,
		"-Baseline", baseline, "-BaselineSHA256", frozenSHA)...)
	if code != 0 {
		t.Fatalf("authentic source candidate rejected (exit %d): %s", code, result)
	}
	provenance := p40JSON(t, auditReport)
	if provenance["status"] != "pass" || provenance["archive_source_matches"] != true || provenance["formal_release"] != false {
		t.Fatalf("unexpected authentic provenance: %v", provenance)
	}
	commit := p40Git(t, module, "rev-parse", "HEAD")
	if provenance["source_commit"] != commit {
		t.Fatalf("wrong source commit in provenance audit: %v", provenance["source_commit"])
	}
	injections := []string{"flip", " ", "X", "\t"}
	fields := []string{"source_commit", "module_tree", "source_sha256", "api_current_sha256", "api_baseline_sha256", "formal_release"}
	for _, field := range fields {
		for _, injection := range injections {
			t.Run("replace "+field+"/"+string([]byte(injection))+"", func(t *testing.T) {
				_, module, candidateDir, reportPath, zipPath := p40ProvenanceFixture(t, false, baseline)
				report := p40ReadMap(t, reportPath)
				switch field {
				case "formal_release":
					report[field] = true
				case "api_current_sha256":
					report[field] = report["api_baseline_sha256"]
				default:
					original, _ := report[field].(string)
					if injection == "flip" {
						prefix := "0"
						if strings.HasPrefix(original, "0") || strings.HasPrefix(original, "a") {
							prefix = "f"
						}
						report[field] = prefix + original[1:]
					} else {
						report[field] = original + injection
					}
				}
				p40Reify(t, report, reportPath)
				beforeArchive, beforeReport := p31SHA(t, zipPath), p31SHA(t, reportPath)
				rp := filepath.Join(t.TempDir(), "tampered.json")
				_, actualCode := p40Run(t, script, p40AuditArgs(script, "Provenance", module, candidateDir, p40RC2, rp,
					"-Baseline", baseline, "-BaselineSHA256", frozenSHA)...)
				if actualCode == 0 {
					t.Fatalf("tampered field %q accepted", field)
				}
				_ = p40Failure(t, p40ReadMap(t, rp), "tampered provenance")
				if p31SHA(t, zipPath) != beforeArchive || p31SHA(t, reportPath) != beforeReport {
					t.Fatalf("failed provenance check rewrote the supplied candidate/report")
				}
			})
		}
	}
	t.Run("archive content differs without report digest change", func(t *testing.T) {
		_, _, candidateDir, _, zipPath := p40ProvenanceFixture(t, true, baseline)
		localZip := filepath.Join(t.TempDir(), "bad.zip")
		truncated, err := os.ReadFile(zipPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(localZip, truncated[:len(truncated)-8], 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(zipPath, []byte("broken archive"), 0600); err != nil {
			t.Fatal(err)
		}
		rp := filepath.Join(t.TempDir(), "corrupt.json")
		otherModule, _ := p40SourceFixture(t, true, true)
		if _, code = p40Run(t, script, p40AuditArgs(script, "Provenance", otherModule, candidateDir, p40RC2, rp,
			"-Baseline", baseline, "-BaselineSHA256", frozenSHA)...); code == 0 {
			t.Fatal("corrupt archive accepted for different source module")
		}
		_ = p40Failure(t, p40JSON(t, rp), "corrupt archive")
	})
	t.Run("repository mismatch with matching report is rejected", func(t *testing.T) {
		_, _, candidateDir, _, _ := p40ProvenanceFixture(t, true, baseline)
		otherRepo, otherModule := p40SourceFixture(t, true, true)
		_ = otherRepo
		rp := filepath.Join(t.TempDir(), "other-source.json")
		_, code = p40Run(t, script, p40AuditArgs(script, "Provenance", otherModule, candidateDir, p40RC2, rp,
			"-Baseline", baseline, "-BaselineSHA256", frozenSHA)...)
		if code == 0 {
			t.Fatal("archive from a different committed module accepted")
		}
		_ = p40Failure(t, p40JSON(t, rp), "different source repository")
	})
	for kind, replacement := range map[string]string{"changed": "# substituted content\n", "truncated": ""} {
		t.Run("altered archive with a re-digested report is rejected/"+kind, func(t *testing.T) {
			repo, module, candidateDir, reportPath, zipPath := p40ProvenanceFixture(t, true, baseline)
			altered := filepath.Join(t.TempDir(), "altered.zip")
			zr, err := zip.OpenReader(zipPath)
			if err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(altered)
			if err != nil {
				zr.Close()
				t.Fatal(err)
			}
			zw := zip.NewWriter(f)
			for _, member := range zr.File {
				body, err := member.Open()
				if err != nil {
					t.Fatal(err)
				}
				content, err := io.ReadAll(body)
				body.Close()
				if err != nil {
					t.Fatal(err)
				}
				if member.Name == "winui/docs/REFERENCE.md" {
					content = []byte(replacement)
				}
				writer, err := zw.Create(member.Name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = writer.Write(content); err != nil {
					t.Fatal(err)
				}
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			zr.Close()
			digest := p31SHA(t, altered)
			if err := os.WriteFile(zipPath, mustRead(t, altered), 0600); err != nil {
				t.Fatal(err)
			}
			report := p40ReadMap(t, reportPath)
			report["source_sha256"] = digest
			p40Reify(t, report, reportPath)
			if err := os.WriteFile(zipPath+".sha256", []byte(digest+"  "+filepath.Base(zipPath)+"\r\n"), 0600); err != nil {
				t.Fatal(err)
			}
			rp := filepath.Join(t.TempDir(), "resigned-bad-archive.json")
			result, code = p40Run(t, script, p40AuditArgs(script, "Provenance", module, candidateDir, p40RC2, rp,
				"-Baseline", baseline, "-BaselineSHA256", frozenSHA)...)
			if code == 0 {
				t.Fatal("re-digested tampered archive accepted")
			}
			if message := p40Failure(t, p40JSON(t, rp), "re-digested tampered archive"); !strings.Contains(message, "Archive differs from committed source") {
				t.Fatalf("wrong failure when archive content was swapped: %s; %s", message, result)
			}
			_ = repo
		})
	}
}
