package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/workspace"
)

func writeWorkspaceBackupFixture(t *testing.T, dir string) {
	t.Helper()
	assetStore, err := assets.Open(filepath.Join(dir, workspace.AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := assetStore.Save(assets.Record{
		ID: "asset-backup-1", Name: "备份连接", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "db.backup.example", Port: 5432,
		Database: "orders", CredentialRef: "cred://backup/admin", ReadOnly: true,
	}); err != nil {
		t.Fatal(err)
	}
	apiStore, err := apicfg.Open(filepath.Join(dir, workspace.APIFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveCollection(apicfg.Collection{ID: "coll-backup-1", Name: "备份集合"}); err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveEnvironment(apicfg.Environment{ID: "env-backup-1", Name: "备份环境", Variables: []apicfg.Variable{
		{Key: "base", Value: "https://api.backup.example"},
		{Key: "token", Secret: true, CredentialRef: "cred://api/token"},
		{Key: "plain", Value: "plain-env-secret-value"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := apiStore.SaveRequest(apicfg.Request{
		ID: "req-backup-1", CollectionID: "coll-backup-1", Name: "备份请求", Method: apicfg.MethodGet,
		URL: "https://api.backup.example/v1/items", Body: "super-secret-body-marker", BodyType: "json",
		Headers:   []apicfg.Header{{Key: "Authorization", Value: "Bearer sk-live-secret-value", Secret: true}},
		AuthStyle: apicfg.AuthBearer, CredentialRef: "cred://api/token", TimeoutSec: 30,
	}); err != nil {
		t.Fatal(err)
	}
	trust, err := json.Marshal(map[string]any{
		"version": 1,
		"records": []map[string]any{{
			"host": "ssh.backup.example:22", "algorithm": "ssh-ed25519",
			"fingerprint": "SHA256:workspace-backup-fixture", "addedAt": time.Now().UTC().Format(time.RFC3339),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workspace.TrustFile), trust, 0o600); err != nil {
		t.Fatal(err)
	}
}

func conflictWorkspaceBackupTarget(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeWorkspaceBackupFixture(t, dir)
	raw, err := os.ReadFile(filepath.Join(dir, workspace.AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte("备份连接"), []byte("冲突连接"), 1)
	if err := os.WriteFile(filepath.Join(dir, workspace.AssetsFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestWorkspaceExportSnapshotAndPlanImportEndToEnd(t *testing.T) {
	src := t.TempDir()
	writeWorkspaceBackupFixture(t, src)
	pkg, err := workspace.Snapshot(src)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Manifest.Counts["assets"] != 1 || pkg.Manifest.Counts["collections"] != 1 ||
		pkg.Manifest.Counts["environments"] != 1 || pkg.Manifest.Counts["requests"] != 1 || pkg.Manifest.Counts["trustHosts"] != 1 {
		t.Fatalf("unexpected snapshot counts: %+v", pkg.Manifest.Counts)
	}
	dest := filepath.Join(t.TempDir(), workspace.PackageFileName(time.Now()))
	if err := workspace.WritePackage(pkg, dest); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sk-live-secret-value", "super-secret-body-marker", "plain-env-secret-value"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("exported workspace package leaked secret %q", secret)
		}
	}
	loaded, err := workspace.LoadPackage(dest)
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	plan, err := workspace.BuildPlan(loaded, empty, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	added, conflict, same := planCounts(plan)
	if added != 4 || conflict != 0 || same != 0 {
		t.Fatalf("empty target plan: add=%d conflict=%d same=%d", added, conflict, same)
	}
	if len(plan.NeedsCredential) == 0 || len(plan.NeedsTrust) == 0 {
		t.Fatalf("plan must expose needed credentials/trust: cred=%v trust=%v", plan.NeedsCredential, plan.NeedsTrust)
	}

	conflictTarget := conflictWorkspaceBackupTarget(t)
	conflictPlan, err := workspace.BuildPlan(loaded, conflictTarget, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, cConflict, cSame := planCounts(conflictPlan)
	if cConflict != 1 || cSame != 3 {
		t.Fatalf("conflicted target plan: conflict=%d same=%d", cConflict, cSame)
	}

	reports := map[workspace.ConflictRule]*workspace.ApplyReport{}
	targets := map[workspace.ConflictRule]string{}
	for _, rule := range []workspace.ConflictRule{workspace.ConflictSkip, workspace.ConflictReplace, workspace.ConflictKeepCopy} {
		target := conflictWorkspaceBackupTarget(t)
		targets[rule] = target
		p, err := workspace.BuildPlan(loaded, target, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := workspace.Apply(loaded, p, target, workspace.ApplyOptions{Rule: rule})
		if err != nil {
			t.Fatalf("apply %s: %v", rule, err)
		}
		reports[rule] = rep
	}
	if reports[workspace.ConflictSkip].Skipped == 0 {
		t.Fatal("skip rule did not skip the conflict")
	}
	if reports[workspace.ConflictReplace].Replaced == 0 {
		t.Fatal("replace rule did not replace the conflict")
	}
	if reports[workspace.ConflictKeepCopy].Copied == 0 {
		t.Fatal("keep-copy rule did not create a copy")
	}
	t.Logf("apply reports: skip=%+v replace=%+v keep-copy=%+v", reports[workspace.ConflictSkip], reports[workspace.ConflictReplace], reports[workspace.ConflictKeepCopy])

	// Hot reload: reopen the post-replace files and let the UI reload its stores.
	target := targets[workspace.ConflictReplace]
	aStore, err := assets.Open(filepath.Join(target, workspace.AssetsFile))
	if err != nil {
		t.Fatal(err)
	}
	apiStore, err := apicfg.Open(filepath.Join(target, workspace.APIFile))
	if err != nil {
		t.Fatal(err)
	}
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.liveDataDir = target
	d.live = &liveWorkbench{assets: aStore, api: &apiLive{store: apiStore}}
	d.app = newAppState()
	d.reloadWorkspaceAfterImport()
	foundAsset := false
	for _, a := range d.app.assets {
		if a.name == "备份连接" {
			foundAsset = true
		}
	}
	if !foundAsset {
		t.Fatalf("reload did not refresh assets from disk: %+v", d.app.assets)
	}
	foundColl := false
	for _, c := range d.app.api.collections {
		if c.name == "备份集合" {
			foundColl = true
		}
	}
	if !foundColl || len(d.app.api.environments) == 0 {
		t.Fatalf("reload did not refresh API collections/environments: %+v", d.app.api.collections)
	}
	// 导入热重载后聚合资产 d.app.assets 立即包含导入的 API 集合与 SSH 主机。
	if err := saveSSHHosts(filepath.Join(target, "ssh_hosts.json"), []sshHostRecord{{
		ID: "ssh-backup-1", Name: "imported-ssh", Host: "ssh.backup.example", Port: "22", User: "ops", Env: "test",
	}}); err != nil {
		t.Fatal(err)
	}
	d.app.module = moduleHome
	d.reloadWorkspaceAfterImport()
	hasAPICard, hasSSHCard := false, false
	for _, a := range d.app.assets {
		if a.id == "api:coll-backup-1" {
			hasAPICard = true
		}
		if a.id == "ssh:ssh-backup-1" && a.kind == moduleSSH {
			hasSSHCard = true
		}
	}
	if !hasAPICard || !hasSSHCard {
		t.Fatalf("aggregated d.app.assets not refreshed after import: hasAPI=%v hasSSH=%v assets=%d", hasAPICard, hasSSHCard, len(d.app.assets))
	}
}

func TestWorkspaceImportModalLifecycleAndGDINoLeak(t *testing.T) {
	src := t.TempDir()
	writeWorkspaceBackupFixture(t, src)
	pkg, err := workspace.Snapshot(src)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := workspace.BuildPlan(pkg, t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Enough items to make the preview scrollable.
	for len(plan.Items) < 30 {
		plan.Items = append(plan.Items, workspace.PlanItem{Section: "requests", ID: "extra", Name: "额外条目", Action: "add"})
	}
	d, _ := polishModalWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer d.closeModal()
	cycle := func() {
		if !d.openWorkspaceImportModal("workspace.json", pkg, plan, src, nil, nil) {
			t.Fatal("modalWorkspaceImport did not open")
		}
		if !d.modal.open || d.modal.kind != modalWorkspaceImport || d.modal.workspaceImport == nil {
			t.Fatal("modalWorkspaceImport state missing")
		}
		st := d.modal.workspaceImport
		if len(st.ruleRects) != 3 {
			t.Fatalf("rule rects=%d want 3", len(st.ruleRects))
		}
		if st.rule != workspace.ConflictSkip {
			t.Fatalf("default conflict rule=%q", st.rule)
		}
		before := st.scroll
		d.workspaceImportWheel(-120)
		if st.scroll <= before {
			t.Fatal("workspace import wheel did not scroll")
		}
		r := st.ruleRects[1]
		if !d.workspaceImportClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) || st.rule != workspace.ConflictReplace {
			t.Fatalf("rule click did not select replace: %q", st.rule)
		}
		c := st.cancelRect
		if !d.workspaceImportClick((c.Left+c.Right)/2, (c.Top+c.Bottom)/2) || d.modal.open {
			t.Fatal("cancel button did not close workspace import modal")
		}
	}
	cycle() // warm up
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 5; i++ {
		cycle()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("workspace import modal GDI grew: before=%d after=%d", before, after)
	}
	t.Logf("workspace import modal 5 cycles GDI before=%d after=%d", before, after)
}

func TestSettingsGeneralExposesWorkspaceBackupActions(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s := defaultSettings()
	d.app.settings = s
	d.settingsDlg = settingsModalState{open: true, working: s, page: 4, width: 900, height: 700}
	buf := testOffscreenSurface(t, 900)
	d.settingsDlg.scroll = 1 << 20
	d.settingsModalPaint(buf.dc, 900, 700)
	var exportHit, importHit settingsHit
	for _, h := range d.settingsDlg.hits {
		if h.kind != "workspace-backup" {
			continue
		}
		switch h.value {
		case "export":
			exportHit = h
		case "import":
			importHit = h
		}
	}
	if exportHit.id == "" || importHit.id == "" {
		t.Fatalf("workspace backup hits missing: export=%q import=%q", exportHit.id, importHit.id)
	}
	for _, h := range []settingsHit{exportHit, importHit} {
		if h.rect.Right > d.settingsDlg.content.Right || h.rect.Left < d.settingsDlg.content.Left ||
			h.rect.Top < d.settingsDlg.content.Top || h.rect.Bottom > d.settingsDlg.content.Bottom {
			t.Fatalf("%s outside settings content: %+v content=%+v", h.id, h.rect, d.settingsDlg.content)
		}
	}
	overlap := func(a, b settingsHit) bool {
		return a.rect.Left < b.rect.Right && b.rect.Left < a.rect.Right &&
			a.rect.Top < b.rect.Bottom && b.rect.Top < a.rect.Bottom
	}
	if overlap(exportHit, importHit) {
		t.Fatal("workspace export/import buttons overlap")
	}
	for _, h := range d.settingsDlg.hits {
		if h.id == exportHit.id || h.id == importHit.id || h.id == "" {
			continue
		}
		if overlap(h, exportHit) || overlap(h, importHit) {
			t.Fatalf("workspace backup action overlaps %s", h.id)
		}
	}
	if got := d.settingsModalHitAt((exportHit.rect.Left+exportHit.rect.Right)/2, (exportHit.rect.Top+exportHit.rect.Bottom)/2); got.id != exportHit.id {
		t.Fatalf("export center not hit: %+v", got)
	}
	if !strings.Contains(exportHit.id, "export") || !strings.Contains(importHit.id, "import") {
		t.Fatalf("unexpected workspace action ids: %q %q", exportHit.id, importHit.id)
	}
}
