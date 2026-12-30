package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/mssql"
	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/credentials"
)

func TestLiveGridUpdateSQLServer(t *testing.T) {
	if os.Getenv("OPSTOOL_UI_GRID_EDIT_LIVE") != "1" {
		t.Skip("isolated LocalDB test is opt-in")
	}
	tool, err := exec.LookPath("sqllocaldb")
	if err != nil {
		t.Skip("LocalDB not available")
	}
	sqlcmd, err := exec.LookPath("sqlcmd")
	if err != nil {
		t.Skip("sqlcmd not available")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	name := fmt.Sprintf("opstool_grid_%d", time.Now().UnixNano())
	control := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("LocalDB %v: %v %s", args, err, out)
		}
		return string(out)
	}
	control("create", name)
	t.Cleanup(func() {
		stopCtx, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_ = exec.CommandContext(stopCtx, tool, "stop", name).Run()
		if out, err := exec.CommandContext(stopCtx, tool, "delete", name).CombinedOutput(); err != nil {
			t.Errorf("fixture cleanup: %v %s", err, out)
		}
	})
	control("start", name)
	pipe := ""
	for _, line := range strings.Split(control("info", name), "\n") {
		if i := strings.Index(strings.ToLower(line), "pipe name:"); i >= 0 {
			pipe = strings.TrimSpace(line[i+len("pipe name:"):])
		}
	}
	if !strings.HasPrefix(pipe, `np:\\.\pipe\`) {
		t.Fatal("missing isolated LocalDB pipe")
	}
	const user, password = "opstool_grid_test", "GridTest!98231"
	bootstrap := "CREATE LOGIN " + user + " WITH PASSWORD='" + password + "', CHECK_POLICY=OFF; ALTER SERVER ROLE sysadmin ADD MEMBER " + user
	if out, err := exec.CommandContext(ctx, sqlcmd, "-S", pipe, "-E", "-C", "-b", "-Q", bootstrap).CombinedOutput(); err != nil {
		t.Fatalf("bootstrap isolated fixture: %v %s", err, out)
	}
	rec := assets.Record{ID: "edit", Name: "LocalDB test", Environment: core.EnvTesting, Driver: core.DriverMSSQL,
		Host: pipe, Port: 1433, Database: "tempdb", CredentialRef: "edit", TLSMode: core.TLSDisable}
	secret := core.Secrets{"username": user, "password": password}
	dsn, err := mssql.ConnString(rec.Target(), secret)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlserver", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	execute := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	execute("CREATE TABLE dbo.grid_fixture (tenant int NOT NULL, id int NOT NULL, label nvarchar(40) NULL, seq int IDENTITY, PRIMARY KEY (tenant,id))")
	execute("INSERT dbo.grid_fixture (tenant,id,label) VALUES (1,1,N'first'),(1,2,N'second'),(2,1,N'other')")
	execute("CREATE TABLE dbo.grid_trace (attempts int); INSERT dbo.grid_trace VALUES (0)")
	execute("CREATE TRIGGER dbo.grid_trigger ON dbo.grid_fixture AFTER UPDATE AS UPDATE dbo.grid_trace SET attempts=attempts+1")

	parent := v22CreateParent(t)
	d := &nativeWindow{hwnd: parent, instance: wapi.GetModuleHandleW(""), dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &d.windowHover
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	wb, err := openLiveWorkbench(t.TempDir(), func(evt core.Event) { d.postToUI(func() { d.onLiveEvent(evt) }) })
	if err != nil {
		t.Fatal(err)
	}
	d.live = wb
	t.Cleanup(wb.close)
	if err := wb.assets.Save(rec); err != nil {
		t.Fatal(err)
	}
	if err := wb.creds.Put(rec.CredentialRef, credentials.KindUserPass, secret); err != nil {
		t.Fatal(err)
	}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID, s.queryDatabase = string(rec.ID), rec.Database
	s.text = "SELECT tenant, id, label, seq FROM dbo.grid_fixture WHERE tenant=1 ORDER BY id FOR UPDATE OF label"
	d.runCurrent()
	wait := func(label string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !done() && time.Now().Before(deadline) {
			d.drainPending()
			time.Sleep(5 * time.Millisecond)
		}
		if !done() {
			t.Fatalf("%s: status=%v edit=%+v toast=%s", label, s.status, s.gridEdit, d.app.toast)
		}
	}
	wait("editable result", func() bool { return s.gridEdit != nil && len(s.gridEdit.allowed) == 1 })
	res := s.result
	buf := popupBackBuffer(0, 560, 320)
	if buf == nil {
		t.Fatal("unable to paint the results")
	}
	t.Cleanup(func() { releasePopupBuffer(0) })
	paint := func() {
		d.hits.reset()
		d.paintResults(buf.mem, layout{results: box(0, 0, 560, 320)})
	}
	paint()
	var hit hitRegion
	for _, candidate := range d.hits.regions {
		if candidate.action.kind == "cell" && candidate.action.a == "2" && candidate.action.resultRow.sourceIndex == 0 {
			hit = candidate
			break
		}
	}
	if !d.startGridCellInput(hit) || d.gridInput == nil {
		t.Fatal("no inline editor created")
	}
	wapi.SendMessageW(d.gridInput.hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("新数据"))))
	wapi.SendMessageW(d.gridInput.hwnd, 0x0100, vkReturn, 0)
	current := func(tenant, id int) string {
		t.Helper()
		var text string
		if err := db.QueryRowContext(ctx, "SELECT label FROM dbo.grid_fixture WHERE tenant=@p1 AND id=@p2", tenant, id).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	if len(s.gridEdit.changes) != 1 || current(1, 1) != "first" {
		t.Fatal("inline input did not stay local before commit")
	}
	paint()
	if !slices.ContainsFunc(d.hits.regions, func(hit hitRegion) bool { return hit.action.kind == "grid-update-submit" }) {
		t.Fatal("no commit action for the draft")
	}
	approve := func(string) bool { return true }
	d.app.settings.ReadOnlyPolicy = ReadOnlyForceLocked
	d.commitGridEditConfirmed(s, func(string) bool { t.Fatal("locked result prompted for commit"); return false })
	if current(1, 1) != "first" {
		t.Fatal("read-only policy allowed a write")
	}
	d.app.settings.ReadOnlyPolicy = ReadOnlyProtectionOff
	d.commitGridEditConfirmed(s, approve)
	wait("successful commit and refresh", func() bool { return s.gridEdit != nil && s.result != res && len(s.gridEdit.allowed) == 1 })
	if current(1, 1) != "新数据" || current(2, 1) != "other" {
		t.Fatal("wrong row or a damaged Unicode value")
	}
	edit := s.gridEdit
	d.stageGridCell(s, edit, gridEditCell{0, 2}, gridEditValue{text: "should roll back"})
	d.stageGridCell(s, edit, gridEditCell{1, 2}, gridEditValue{text: "stale new text"})
	execute("UPDATE dbo.grid_fixture SET label=N'Second' WHERE tenant=1 AND id=2")
	d.commitGridEditConfirmed(s, approve)
	wait("conflict", func() bool { return edit.notice != "" && !edit.committing })
	if current(1, 1) != "新数据" || current(1, 2) != "Second" {
		t.Fatal("conflicting batch did not roll back as a whole")
	}
	var attempts int
	if err := db.QueryRowContext(ctx, "SELECT attempts FROM dbo.grid_trace").Scan(&attempts); err != nil || attempts != 2 {
		t.Fatalf("trigger effects also need to roll back: writes=%d error=%v", attempts, err)
	}
}
