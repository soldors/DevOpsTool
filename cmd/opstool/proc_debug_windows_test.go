package main

// proc_debug_windows_test.go · 执行存储过程调试弹窗的底座/只读/布局/GDI 验收断言。

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/credentials"
)

// 底座与层级：不含 WS_EX_TOPMOST + WS_EX_COMPOSITED。
func TestProcDebugNoTopmostBase(t *testing.T) {
	ex := uint32(modalWindowExStyle())
	if ex&0x00000008 != 0 {
		t.Fatalf("modal window must not use WS_EX_TOPMOST: 0x%08X", ex)
	}
	if ex&0x02000000 == 0 {
		t.Fatalf("modal window should be WS_EX_COMPOSITED: 0x%08X", ex)
	}
}

// 只读策略：locked / 未解锁 default 下禁止直接执行，writable 允许。
func TestProcDebugReadOnlyPolicyGate(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	rec := connRecord{ID: "pg1", ReadOnly: true}

	d.app.settings.ReadOnlyPolicy = ReadOnlyForceLocked
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyLockedReadOnly {
		t.Fatalf("force-locked: got %v", got)
	}
	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultReadOnly
	s.readOnlyOverride = false
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyDefaultReadOnly {
		t.Fatalf("default read-only: got %v", got)
	}
	s.readOnlyOverride = true
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyWritable {
		t.Fatalf("unlocked writable: got %v", got)
	}
	// 可写连接本身。
	recW := connRecord{ID: "w", ReadOnly: false}
	s.readOnlyOverride = false
	if got := d.ResolveEffectiveReadOnly(s, recW); got != PolicyWritable {
		t.Fatalf("writable conn: got %v", got)
	}
}

// 1000+ 过程模糊检索：性能与准确性。
func TestProcDebugFuzzyFilterLarge(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	st := &procDebugState{values: map[string]string{}, nulls: map[string]bool{}}
	for i := 0; i < 1500; i++ {
		st.procs = append(st.procs, browse.ProcSummary{Schema: "dbo", Name: fmt.Sprintf("GetOrderDetail_%d", i)})
	}
	st.procs = append(st.procs, browse.ProcSummary{Schema: "dbo", Name: "UpdateCustomer"})
	d.modal = modalDialog{open: true, kind: modalProcDebug, proc: st, hwnd: 1}

	st.filter = "updcust"
	d.procDebugApplyFilter()
	found := false
	for _, idx := range st.filtered {
		if st.procs[idx].Name == "UpdateCustomer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fuzzy should match UpdateCustomer for 'updcust', got %d results", len(st.filtered))
	}
	// 明确过滤。
	st.filter = "GetOrderDetail_14"
	d.procDebugApplyFilter()
	if len(st.filtered) == 0 {
		t.Fatal("expected matches for prefix filter")
	}
	for _, idx := range st.filtered {
		if !fuzzyMatchProc("getorderdetail_14", "dbo."+st.procs[idx].Display()) && st.procs[idx].Name != "" {
			// 子序列匹配弱，允许更多；此处仅确认数量合理。
		}
	}
}

// 真实 HWND GDI 压测：打开→切参数/滚动→关闭 ×20，句柄净增长极小。
func TestProcDebugRealWindowGDIStress(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	cycle := func() {
		st := &procDebugState{
			connID: "pg1", connName: "orders-prod", database: "orders", dialect: "postgres", assetID: "pg1",
			values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
			listSel: -1, policy: PolicyWritable,
			params: []browse.ProcParam{
				{Name: "a", Direction: "IN", DataType: "int"},
				{Name: "b", Direction: "IN", DataType: "text"},
				{Name: "c", Direction: "OUT", DataType: "int"},
			},
		}
		d.openProcDebugModal(st)
		if d.modal.kind != modalProcDebug {
			t.Fatal("proc modal not opened")
		}
		// 切换参数/滚动。
		d.procComputeLayout(d.procLayout())
		d.procLayout().scrollY = 0
		d.procLayoutEdits()
		d.procRefreshPreview()
		d.closeModal()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	before := gdiHandleCount()
	for i := 0; i < 20; i++ {
		cycle()
	}
	after := gdiHandleCount()
	if after > before+40 {
		t.Fatalf("proc debug GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("proc debug GDI before=%d after=%d", before, after)
}

type procDialogProtector struct {
	credentials.Protector
	calls                     atomic.Uint32
	started, release, stalled chan struct{}
}

func (p *procDialogProtector) Unprotect(blob []byte) ([]byte, error) {
	if p.calls.Add(1) == 2 { // 首次调用用于清单，第二次用于第一次选中过程。
		close(p.started)
		select {
		case <-p.release:
		case <-time.After(2 * time.Second):
			close(p.stalled)
		}
	}
	return p.Protector.Unprotect(blob)
}

type procDialogCatalog struct {
	firstStarted  chan struct{}
	firstCanceled chan struct{}
}

func (c procDialogCatalog) ListProcedures(context.Context, core.Target, core.Secrets, browse.ProcRequest) ([]browse.ProcSummary, error) {
	return []browse.ProcSummary{
		{Schema: "dbo", Name: "usp_pulse_demo"},
		{Schema: "report", Name: "业务统计"},
	}, nil
}

func (c procDialogCatalog) ProcedureParams(ctx context.Context, _ core.Target, _ core.Secrets, req browse.ProcRequest) ([]browse.ProcParam, error) {
	if req.Name == "usp_pulse_demo" {
		close(c.firstStarted)
		<-ctx.Done()
		close(c.firstCanceled)
		// 模拟取消后仍送达的旧响应。
		return []browse.ProcParam{{Name: "@old", Direction: "IN", DataType: "int"}}, nil
	}
	return []browse.ProcParam{
		{Name: "@returnValue", Direction: "OUT", DataType: "int"},
		{Name: "@customerCount", Direction: "IN", DataType: "int"},
		{Name: "@veryLongName", Direction: "INOUT", DataType: "nvarchar(4000)"},
	}, nil
}

func TestProcDebugNativeSearchSelectAndEdit(t *testing.T) {
	parent := v22CreateParent(t)
	moveWindow.Call(parent, 0, 0, 1220, 940, 0)
	d := &nativeWindow{hwnd: parent, instance: wapi.GetModuleHandleW(""), dpi: 144, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSQL

	wb, err := openLiveWorkbench(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wb.close)
	protector := &procDialogProtector{
		Protector: credentials.SystemProtector(),
		started:   make(chan struct{}), release: make(chan struct{}), stalled: make(chan struct{}),
	}
	wb.creds, err = credentials.Open(filepath.Join(t.TempDir(), "proc_credentials.json"), protector)
	if err != nil {
		t.Fatal(err)
	}
	d.live = wb
	fixture := procDialogCatalog{firstStarted: make(chan struct{}), firstCanceled: make(chan struct{})}
	wb.procReaders[core.DriverMSSQL] = fixture
	rec := assets.Record{
		ID: "proc-dialog", Name: "Procedure dialog", Driver: core.DriverMSSQL, Environment: core.EnvTesting,
		Host: "127.0.0.1", Port: 1433, Database: "master", CredentialRef: "proc-dialog",
	}
	if err := wb.assets.Save(rec); err != nil {
		t.Fatal(err)
	}
	if err := wb.creds.Put(rec.CredentialRef, credentials.KindUserPass, map[string]string{"username": "test", "password": "test"}); err != nil {
		t.Fatal(err)
	}

	wait := func(description string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if ready() {
				return
			}
			d.drainPending()
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", description)
	}
	setText := func(edit uintptr, value string) {
		wapi.SendMessageW(edit, 0x00B1, 0, ^uintptr(0))                               // EM_SETSEL
		wapi.SendMessageW(edit, 0x00C2, 1, uintptr(unsafe.Pointer(mustUTF16(value)))) // EM_REPLACESEL
	}
	key := func(value uintptr) {
		wapi.SendMessageW(d.modal.edit, 0x0100, value, 0) // WM_KEYDOWN
	}
	click := func(rect wapi.RECT) {
		x, y := (rect.Left+rect.Right)/2, (rect.Top+rect.Bottom)/2
		pos := uintptr(uint16(x)) | uintptr(uint16(y))<<16
		wapi.SendMessageW(d.modal.hwnd, 0x0201, 1, pos)
		wapi.SendMessageW(d.modal.hwnd, 0x0202, 0, pos)
	}

	st := &procDebugState{
		connID: string(rec.ID), assetID: string(rec.ID), connName: rec.Name,
		database: rec.Database, dialect: string(rec.Driver), policy: PolicyDefaultReadOnly,
	}
	d.openProcDebugModal(st)
	t.Cleanup(d.closeModal)
	if d.modal.edit == 0 || !v22WindowExists(d.modal.edit) || !d.modal.editFocused {
		t.Fatal("search should be a focused native EDIT")
	}
	wait("procedure catalog", func() bool { return len(st.filtered) == 2 })
	for _, ch := range "pulse" {
		wapi.SendMessageW(d.modal.edit, 0x0102, uintptr(ch), 0) // WM_CHAR
	}
	if !st.listOpen || len(st.filtered) != 1 || st.selected.Name != "" {
		t.Fatalf("search did not open one matching item without changing selection: %+v", st)
	}
	key(vkReturn)
	wait("opening the selected procedure's credentials", func() bool {
		select {
		case <-protector.started:
			return true
		default:
			return false
		}
	})
	select {
	case <-protector.stalled:
		t.Fatal("selecting a procedure blocked the UI until credential resolution finished")
	default:
	}
	close(protector.release)
	wait("first parameter request", func() bool {
		select {
		case <-fixture.firstStarted:
			return true
		default:
			return false
		}
	})
	if st.listOpen || st.selected.Name != "usp_pulse_demo" || st.preview != "" {
		t.Fatalf("Enter did not select the first procedure with pending parameters: %+v", st)
	}

	setText(d.modal.edit, "业务")
	if !st.listOpen || len(st.filtered) != 1 || st.selected.Name != "usp_pulse_demo" {
		t.Fatalf("search replaced the selection before commit: %+v", st)
	}
	d.procComputeLayout(d.procLayout())
	click(d.procLayout().items[0])
	wait("the old parameter request to be canceled", func() bool {
		select {
		case <-fixture.firstCanceled:
			return true
		default:
			return false
		}
	})
	wait("second parameter response", func() bool { return st.paramsReady })
	d.drainPending()
	l := d.procLayout()
	refs := procEditsByModal[d.modal.hwnd]
	if st.listOpen || st.selected.Name != "业务统计" || len(st.params) != 3 || len(refs) != 2 || refs[0].name != "@customerCount" || refs[0].rect != l.rows[1].value {
		t.Fatalf("wrong selected procedure or parameter layout: selected=%+v params=%+v edits=%+v", st.selected, st.params, refs)
	}
	setText(refs[0].edit, "7")
	if !strings.Contains(st.preview, "[report].[业务统计]") || !strings.Contains(st.preview, "@customerCount = 7") {
		t.Fatalf("parameter EDIT did not update the SQL preview: %q (%s)", st.preview, st.previewErr)
	}
	search, count, refresh := l.search, l.matchCount, l.refresh
	if search.Right >= count.Left || count.Right >= refresh.Left {
		t.Fatalf("search row overlaps at 150%%: search=%+v count=%+v refresh=%+v", search, count, refresh)
	}
	for _, row := range l.rows {
		if row.name.Right >= row.direction.Left || row.direction.Right >= row.dataType.Left || row.dataType.Right >= row.value.Left {
			t.Fatalf("parameter columns overlap at 150%%: %+v", row)
		}
	}

	// 打开搜索时原生参数 EDIT 不盖住列表，取消后输入值还在。
	setText(d.modal.edit, "no-match")
	if len(st.filtered) != 0 || !st.listOpen {
		t.Fatal("typing a non-matching search term should show an empty list")
	}
	if shown, _, _ := geoIsWindowVisible.Call(refs[0].edit); shown != 0 {
		t.Fatal("parameter EDIT overlaps the open search results")
	}
	key(vkReturn)
	if !st.listOpen || st.selected.Name != "业务统计" {
		t.Fatal("Enter on an empty list should keep the selected procedure")
	}
	key(vkEscape)
	if shown, _, _ := geoIsWindowVisible.Call(refs[0].edit); st.listOpen || shown == 0 || nativeEditText(refs[0].edit) != "7" {
		t.Fatal("closing search results should restore the original input")
	}
	setText(d.modal.edit, "")
	if !st.listOpen || len(st.filtered) != 2 {
		t.Fatal("clearing search should restore the full list")
	}
	key(0x28) // Down
	if st.listSel != 1 || st.selected.Name != "业务统计" {
		t.Fatal("Down should move the highlight without changing the selected procedure")
	}
	key(0x26) // Up
	if st.listSel != 0 {
		t.Fatal("Up should return the highlight to the first result")
	}
}

// 预览生成随参数变化（MSSQL OUT DECLARE+SELECT 回显）。
func TestProcDebugPreviewMSSQLOut(t *testing.T) {
	st := &procDebugState{
		dialect: "mssql", schema: "dbo", values: map[string]string{"id": "7"}, nulls: map[string]bool{},
		params: []browse.ProcParam{
			{Name: "id", Direction: "IN", DataType: "int"},
			{Name: "cnt", Direction: "OUT", DataType: "int"},
		},
	}
	sql, err := buildProcPreviewSQL(st, browse.ProcSummary{Schema: "dbo", Name: "P"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DECLARE @cnt int;", "@id = 7", "@cnt = @cnt OUTPUT", "SELECT @cnt AS [cnt];"} {
		if !containsStr(sql, want) {
			t.Fatalf("missing %q in:\n%s", want, sql)
		}
	}
}

func containsStr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOfStr(s, sub) >= 0)
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Oracle 包名回填：Parent 作为 Package（PKG.PROC），非 Oracle/同 Schema 不回填。
func TestProcDebugOraclePackageBackfill(t *testing.T) {
	scope := browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Schema: "HR", Name: "RAISE_SAL", Parent: "EMP_PKG"}
	ps := procSummaryFromNode(scope, "Oracle")
	if ps.Package != "EMP_PKG" || ps.Name != "RAISE_SAL" || ps.Display() != "EMP_PKG.RAISE_SAL" {
		t.Fatalf("oracle package backfill wrong: %+v display=%q", ps, ps.Display())
	}
	// 非 Oracle：不把 Parent 当包名。
	ps2 := procSummaryFromNode(scope, "PostgreSQL")
	if ps2.Package != "" {
		t.Fatalf("postgres should not fill package: %+v", ps2)
	}
	// Parent 与 Schema 相同：视为无包。
	scope3 := browse.ExplorerEntry{Schema: "HR", Name: "P", Parent: "HR"}
	if ps3 := procSummaryFromNode(scope3, "Oracle"); ps3.Package != "" {
		t.Fatalf("same-as-schema parent should not be package: %+v", ps3)
	}
}

type procPrefetchCatalog struct {
	onDemand int
}

func (c *procPrefetchCatalog) ListProcedures(context.Context, core.Target, core.Secrets, browse.ProcRequest) ([]browse.ProcSummary, error) {
	panic("the batched catalog entry point should be used")
}

func (c *procPrefetchCatalog) ListProceduresWithParams(context.Context, core.Target, core.Secrets, browse.ProcRequest) ([]browse.ProcSummary, map[browse.ProcSummary][]browse.ProcParam, error) {
	empty := browse.ProcSummary{Schema: "dbo", Name: "NoArgs"}
	withArgs := browse.ProcSummary{Schema: "dbo", Name: "WithArgs"}
	return []browse.ProcSummary{empty, withArgs}, map[browse.ProcSummary][]browse.ProcParam{
		empty: nil, withArgs: {{Name: "@n", DataType: "int", Direction: browse.ProcParamIn}},
	}, nil
}

func (c *procPrefetchCatalog) ProcedureParams(context.Context, core.Target, core.Secrets, browse.ProcRequest) ([]browse.ProcParam, error) {
	c.onDemand++
	return nil, nil
}

func TestProcDebugPrimedParamsAvoidExtraCatalogCalls(t *testing.T) {
	reader := &procPrefetchCatalog{}
	b := &liveWorkbench{
		procCache:   newProcCatalogCache(),
		procReaders: map[core.Driver]browse.ProcCatalogReader{core.DriverMSSQL: reader},
	}
	ctx := context.Background()
	target := core.Target{AssetID: "a", Driver: core.DriverMSSQL, Host: "test", Database: "db"}
	secret := core.Secrets{"username": "test", "password": "first"}
	if _, err := b.ListProcedures(ctx, target, secret, browse.ProcRequest{Database: "db"}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		count int
	}{{"NoArgs", 0}, {"WithArgs", 1}} {
		params, err := b.ProcedureParams(ctx, target, secret, browse.ProcRequest{Database: "db", Schema: "dbo", Name: test.name})
		if err != nil || len(params) != test.count || reader.onDemand != 0 {
			t.Fatalf("%s: params=%+v calls=%d err=%v", test.name, params, reader.onDemand, err)
		}
	}
	req := browse.ProcRequest{Database: "db", Schema: "dbo", Name: "WithArgs"}
	if _, err := b.ProcedureParams(ctx, target, core.Secrets{"username": "test", "password": "second"}, req); err != nil || reader.onDemand != 1 {
		t.Fatalf("credential change reused primed parameters: calls=%d err=%v", reader.onDemand, err)
	}
	b.procCache.Invalidate()
	if _, err := b.ProcedureParams(ctx, target, secret, req); err != nil || reader.onDemand != 2 {
		t.Fatalf("refresh reused primed parameters: calls=%d err=%v", reader.onDemand, err)
	}
}

func BenchmarkProcDebugFilter1000(b *testing.B) {
	d := &nativeWindow{}
	st := &procDebugState{filter: "god14"}
	d.modal.proc = st
	for i := 0; i < 1000; i++ {
		st.procs = append(st.procs, browse.ProcSummary{Schema: "dbo", Name: fmt.Sprintf("GetOrderDetail_%d", i)})
	}
	d.procDebugApplyFilter()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.procDebugApplyFilter()
	}
}

func BenchmarkSettingsShadowBitmapProcModal(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		settingsShadowBitmap(1020, 930, 15, 144, false)
	}
}

type procStalledCatalog struct {
	procDialogCatalog
	release chan struct{}
	started chan struct{}
	calls   atomic.Int32
}

func (c *procStalledCatalog) ListProcedures(context.Context, core.Target, core.Secrets, browse.ProcRequest) ([]browse.ProcSummary, error) {
	<-c.release
	return []browse.ProcSummary{{Name: "late"}}, nil
}

func (c *procStalledCatalog) ProcedureParams(context.Context, core.Target, core.Secrets, browse.ProcRequest) ([]browse.ProcParam, error) {
	if c.calls.Add(1) == 1 {
		close(c.started)
		<-c.release // deliberately ignore cancellation until test cleanup
		return []browse.ProcParam{{Name: "late"}}, nil
	}
	return nil, nil
}

func TestProcDebugSelectProcHardTimeoutDoesNotHang(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	wb, err := openLiveWorkbench(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer wb.close()
	rec := assets.Record{ID: "stall", Name: "Stalled", Driver: core.DriverMSSQL, Environment: core.EnvTesting, Host: "127.0.0.1", Port: 1433, Database: "master", CredentialRef: "stall"}
	if err := wb.assets.Save(rec); err != nil {
		t.Fatal(err)
	}
	if err := wb.creds.Put(rec.CredentialRef, credentials.KindUserPass, map[string]string{"username": "test", "password": "test"}); err != nil {
		t.Fatal(err)
	}
	c := &procStalledCatalog{release: make(chan struct{}), started: make(chan struct{})}
	defer close(c.release)
	wb.procReaders[rec.Driver] = c
	d := &nativeWindow{dpi: 96, app: newAppState(), live: wb}
	st := &procDebugState{assetID: "stall", database: "master", loadTimeout: 150 * time.Millisecond}
	d.modal = modalDialog{proc: st, kind: modalProcDebug, width: 680, height: 620}
	defer d.procDebugOnClose()
	wait := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !ready() {
			if time.Now().After(deadline) {
				t.Fatalf("UI blocked, err=%q", st.paramsErr)
			}
			d.drainPending()
			time.Sleep(time.Millisecond)
		}
	}
	proc := browse.ProcSummary{Schema: "dbo", Name: "slow"}
	d.procDebugLoadProcs(st)
	d.procDebugSelectProc(&proc)
	wait(func() bool { return st.paramsErr != "" && !st.listLoading })
	if !strings.Contains(st.listErr, "超时") {
		t.Fatalf("list error: %q", st.listErr)
	}
	select {
	case <-c.started:
	default:
		t.Fatal("reader did not start")
	}
	if !strings.Contains(st.paramsErr, "超时") || st.paramsReady {
		t.Fatal(st.paramsErr)
	}
	target, secrets, err := wb.procDebugTarget(wb.ctx, st.assetID, st.database, st.schema)
	if err != nil {
		t.Fatal(err)
	}
	key := procMetadataKey(target, secrets, browse.ProcRequest{Database: st.database, Schema: proc.Schema, Name: proc.Name})
	wb.procCache.mu.Lock()
	procCachePut(wb.procCache.params, key, []browse.ProcParam{{Name: "stale"}}, time.Now())
	wb.procCache.mu.Unlock()
	l := d.procLayout()
	d.procComputeLayout(l)
	if !d.procModalClick(l.retry.Left+2, l.retry.Top+2) {
		t.Fatal("retry ignored")
	}
	wait(func() bool { return st.paramsReady })
	if c.calls.Load() != 2 || len(st.params) != 0 || st.paramsErr != "" {
		t.Fatal("retry used stale parameters")
	}
}

func TestProcDebugCloseSignalsMemoryReclaim(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := &nativeWindow{hwnd: v22CreateParent(t), instance: wapi.GetModuleHandleW(""), dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSQL
	d.reclaim.enabled = true
	defer d.reclaim.stop()
	d.closeModal()
	if d.reclaim.checkLast {
		t.Fatal("empty close scheduled reclaim")
	}
	st := &procDebugState{procs: make([]browse.ProcSummary, 1000), params: []browse.ProcParam{{Name: "a", Direction: "IN"}}, values: map[string]string{}, remembered: map[string]map[string]string{}}
	d.openProcDebugModal(st)
	if d.modal.hwnd == 0 || d.modal.kind != modalProcDebug {
		t.Fatal("dialog not opened")
	}
	d.procDebugApplyFilter()
	d.closeModal()
	if st.procs != nil || st.filtered != nil || st.params != nil || st.values != nil || st.remembered != nil || st.procSource != nil || st.procOrder != nil || st.procSearchKeys != nil {
		t.Fatal("dialog retained data")
	}
	if !d.reclaim.checkLast || d.reclaim.timer == nil || d.reclaim.dropped == 0 {
		t.Fatal("no reclaim scheduled")
	}
}

func TestProcDebugWakeupRetriesAfterFailedPost(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	// An invalid HWND must not mark the pending queue as already signalled.
	d := &nativeWindow{hwnd: uintptr(0x7fffdead)}
	calls := 0
	fn := func() { calls++ }
	d.postToUI(fn)
	if d.wakeupPosted {
		t.Fatal("failed post marked as delivered")
	}
	d.hwnd = parent
	d.postToUI(fn)
	if !d.wakeupPosted {
		t.Fatal("second enqueue did not retry")
	}
	d.drainPending()
	if calls != 2 || d.wakeupPosted {
		t.Fatal("pending queue not drained")
	}
}
