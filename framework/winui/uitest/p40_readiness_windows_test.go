package uitest

import (
	"path/filepath"
	"strings"
	"testing"
)

func p40EvidenceFixture(report map[string]any, complete bool, toolchainImpostor string) map[string]any {
	sha, _ := report["source_sha256"].(string)
	version, _ := report["version"].(string)
	items := []any{}
	for _, id := range []string{
		"win7-sp1-real-machine", "modern-windows-real-machine", "windows-32bit-real-machine", "windows-64bit-real-machine",
		"dpi-cross-monitor", "light-dark-theme", "high-contrast", "screen-reader", "chinese-ime", "rdp-session",
		"file-dialogs", "clipboard", "long-run-handles",
	} {
		method := "real-machine"
		environment := "dedicated physical Windows desktop with interactive user session"
		if toolchainImpostor != "" && id == "win7-sp1-real-machine" {
			method = toolchainImpostor
			environment = "win7-patched-sdk isolated CI runner"
		}
		item := map[string]any{
			"id": id, "status": "pass", "method": method, "real_machine": true,
			"environment": environment, "evidence": "signed checklist and dated screenshot record",
			"reviewer": "independent QA owner", "date": "2027-01-02",
		}
		if complete {
			items = append(items, item)
		} else if id != "chinese-ime" {
			items = append(items, item)
		}
	}
	return map[string]any{
		"candidate_version":       version,
		"candidate_source_sha256": sha,
		"items":                   items,
		"owner_approvals": map[string]any{
			"license": true, "third_party_notices": true, "version_policy": true,
			"release_repository": true, "signing": true, "rollback": true,
		},
	}
}

func TestP40Readiness(t *testing.T) {
	script := filepath.Join(p40Root(t), "scripts", "p31-candidate.ps1")
	baseline := p31FindBaseline(t)
	frozenSHA := strings.ToUpper(p31SHA(t, baseline))

	run := func(t *testing.T, report map[string]any, evidence map[string]any, evidencePath string) map[string]any {
		t.Helper()
		report["api_baseline_sha256"] = frozenSHA
		report["baseline_sha256_expected"] = frozenSHA
		report["api_baseline"] = baseline
		report["api_current_sha256"] = p31SHA(t, filepath.Join(p40Root(t), "docs", "REFERENCE.md"))
		dir, _ := p40CandidateDir(t, report)
		out := filepath.Join(t.TempDir(), "readiness.json")
		args := []string{"-Mode", "Audit", "-Audit", "Readiness", "-Version", p40RC2,
			"-ModuleDir", p40Root(t), "-CandidateDir", dir, "-ReportPath", out,
			"-Baseline", baseline, "-BaselineSHA256", frozenSHA}
		if evidencePath != "" {
			args = append(args, "-EvidencePath", evidencePath)
		}
		text, code := p40Run(t, script, args...)
		if evidence != nil {
			if code != 0 {
				t.Fatalf("readiness audit rejected valid evidence object (exit %d): %s", code, text)
			}
		}
		result := p40JSON(t, out)
		if result["status"] != "pass" && evidence == nil {
			t.Fatalf("readiness audit should stay exit 0 with incomplete evidence: %s", text)
		}
		return result
	}
	writeEvidence := func(t *testing.T, value map[string]any) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "evidence.json")
		p40WriteJSON(t, path, value)
		return path
	}
	assertTriple := func(t *testing.T, got map[string]any, local, real, public bool) {
		t.Helper()
		if got["local_candidate_automatic_checks_passed"] != local ||
			got["real_machine_evidence_collected"] != real ||
			got["public_release_allowed"] != public {
			t.Fatalf("wrong readiness triple (want %v/%v/%v): local=%v real=%v public=%v",
				local, real, public, got["local_candidate_automatic_checks_passed"],
				got["real_machine_evidence_collected"], got["public_release_allowed"])
		}
	}

	t.Run("integrated generator requires both Workbench architectures", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		tpl := p40Map(base["template"], "template")
		wb := p40Map(tpl["workbench"], "workbench")
		delete(p40Map(wb["runs"], "runs"), "386")
		assertTriple(t, run(t, base, nil, ""), false, false, false)
		tpl["workbench"] = map[string]any{"status": "not_supported_by_baseline_generator", "supported": false}
		assertTriple(t, run(t, base, nil, ""), false, false, false)
	})

	t.Run("no evidence", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		got := run(t, base, nil, "")
		assertTriple(t, got, true, false, false)
		ev := p40Map(got["real_machine_evidence"], "evidence")
		if ev["state"] != "missing" || len(ev["missing"].([]any)) != 13 {
			t.Fatalf("expected 13 missing evidence items: %v", ev)
		}
	})

	t.Run("complete real machine evidence still forbids public release", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		evidence := p40EvidenceFixture(base, true, "")
		got := run(t, base, evidence, writeEvidence(t, evidence))
		assertTriple(t, got, true, true, false)
		if got["owner_decisions_complete"] != true {
			t.Fatalf("owner decisions should be observed: %v", got["owner_decisions_complete"])
		}
	})

	t.Run("missing evidence value and binding mismatch", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		incomplete := p40EvidenceFixture(base, false, "")
		got := run(t, base, incomplete, writeEvidence(t, incomplete))
		assertTriple(t, got, true, false, false)
		ev := p40Map(got["real_machine_evidence"], "evidence")
		if ev["state"] != "incomplete" || len(ev["missing"].([]any)) != 1 {
			t.Fatalf("missing evidence not reported: %v", ev)
		}
		wrongHash := p40EvidenceFixture(base, true, "")
		wrongHash["candidate_source_sha256"] = strings.Repeat("f", 64)
		got = run(t, base, wrongHash, writeEvidence(t, wrongHash))
		assertTriple(t, got, true, false, false)
		ev = p40Map(got["real_machine_evidence"], "evidence")
		if ev["state"] != "invalid" || len(ev["invalid"].([]any)) == 0 {
			t.Fatalf("wrong candidate binding not rejected: %v", ev)
		}
	})

	t.Run("toolchain test masquerading as real machine", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		impostor := p40EvidenceFixture(base, true, "win7-patched-sdk")
		got := run(t, base, impostor, writeEvidence(t, impostor))
		assertTriple(t, got, true, false, false)
		ev := p40Map(got["real_machine_evidence"], "evidence")
		if ev["state"] != "invalid" {
			t.Fatalf("simulated SDK evidence accepted as real-machine: %v", ev)
		}
	})

	t.Run("missing candidate values make local automatic checks fail", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		delete(base, "source_sha256")
		delete(p40Map(base["toolchains"], "toolchains"), "win7")
		got := run(t, base, nil, "")
		assertTriple(t, got, false, false, false)
	})

	t.Run("forged formal release marker is rejected", func(t *testing.T) {
		base := p40CandidateReport(t, p40RC2)
		base["formal_release"] = true
		dir, _ := p40CandidateDir(t, base)
		out := filepath.Join(t.TempDir(), "forged.json")
		text, code := p40Run(t, script, "-Mode", "Audit", "-Audit", "Readiness", "-Version", p40RC2,
			"-ModuleDir", p40Root(t), "-CandidateDir", dir, "-ReportPath", out,
			"-Baseline", baseline, "-BaselineSHA256", frozenSHA)
		if code == 0 {
			t.Fatalf("forged formal_release=true accepted: %s", text)
		}
		failed := p40JSON(t, out)
		if failed["status"] != "failed" || failed["formal_release_claim_valid"] != false || failed["public_release_allowed"] != false {
			t.Fatalf("forged release did not preserve denial evidence: %v\n%s", failed, text)
		}
	})
}
