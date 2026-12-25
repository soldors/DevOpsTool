package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/schemacmp"
	"opstool/internal/core/sqlident"
)

const schemaCompareFilterCount = 5

const (
	schemaCompareFilterAll = iota
	schemaCompareFilterAdded
	schemaCompareFilterRemoved
	schemaCompareFilterModified
	schemaCompareFilterIndeterminate
)

var schemaCompareFilterLabels = [schemaCompareFilterCount]string{
	"全部", "仅源有(新增)", "仅目标有(缺失)", "有差异", "不确定",
}

type schemaComparePrefill struct {
	sourceAssetID string
	sourceDB      string
	sourceSchema  string
	targetAssetID string
	targetDB      string
	targetSchema  string
}

type schemaCompareModalState struct {
	sourceAssetID string
	targetAssetID string
	sourceDB      string
	sourceSchema  string
	targetDB      string
	targetSchema  string

	edits      [5]uintptr
	editShells [5]wapi.RECT
	filterMode int
	searchText string

	filterRects [schemaCompareFilterCount]wapi.RECT
	rowRects    []wapi.RECT
	rowIndexes  []int
	leftScroll  int32
	leftMax     int32
	rightScroll int32
	rightMax    int32
	leftBar     SlimScrollBarCore
	rightBar    SlimScrollBarCore

	sourceConnR wapi.RECT
	targetConnR wapi.RECT
	swapR       wapi.RECT
	runR        wapi.RECT
	copyR       wapi.RECT
	ddlR        wapi.RECT
	closeR      wapi.RECT

	diff      *schemacmp.Diff
	leftSnap  *schemacmp.Snapshot
	rightSnap *schemacmp.Snapshot
	selected  int
	running   bool
	cancel    context.CancelFunc
	note      string
	elapsed   time.Duration
}

type schemaCompareLayout struct {
	width, height int32
	swapR, runR   wapi.RECT
	sourceTitle   wapi.RECT
	targetTitle   wapi.RECT
	sourceConnR   wapi.RECT
	targetConnR   wapi.RECT
	sourceDB      wapi.RECT
	sourceSchema  wapi.RECT
	targetDB      wapi.RECT
	targetSchema  wapi.RECT
	leftPane      wapi.RECT
	rightPane     wapi.RECT
	footerTop     int32
	copyR         wapi.RECT
	ddlR          wapi.RECT
	closeR        wapi.RECT
	searchR       wapi.RECT
}

func (d *nativeWindow) schemaCompareAssetByID(id string) (asset, bool) {
	for _, a := range d.app.assets {
		if a.id == id {
			return a, true
		}
	}
	return asset{}, false
}

func schemaCompareDriver(a asset) string { return sqlident.Normalize(a.driver) }

func schemaCompareSupportedDriver(driver string) bool {
	switch sqlident.Normalize(driver) {
	case sqlident.MSSQL, sqlident.Postgres:
		return true
	}
	return false
}

func schemaCompareDriverLabel(driver string) string {
	switch sqlident.Normalize(driver) {
	case sqlident.MSSQL:
		return "SQL Server"
	case sqlident.Postgres:
		return "PostgreSQL"
	case sqlident.MySQL:
		return "MySQL"
	case sqlident.Oracle:
		return "Oracle"
	}
	return driver
}

func schemaCompareDefaultSchema(driver string) string {
	switch sqlident.Normalize(driver) {
	case sqlident.MSSQL:
		return "dbo"
	case sqlident.Postgres:
		return "public"
	}
	return ""
}

func schemaCompareAssetName(d *nativeWindow, id string) string {
	if a, ok := d.schemaCompareAssetByID(id); ok && strings.TrimSpace(a.name) != "" {
		return a.name
	}
	if strings.TrimSpace(id) == "" {
		return "选择连接"
	}
	return id
}

func (d *nativeWindow) schemaCompareSourceOptions() []asset {
	var out []asset
	for _, a := range d.app.assets {
		if schemaCompareSupportedDriver(a.driver) {
			out = append(out, a)
		}
	}
	return out
}

func (d *nativeWindow) schemaCompareTargetOptions(sourceAssetID string) []asset {
	src, ok := d.schemaCompareAssetByID(sourceAssetID)
	if !ok {
		return nil
	}
	driver := schemaCompareDriver(src)
	var out []asset
	for _, a := range d.app.assets {
		if schemaCompareDriver(a) == driver && schemaCompareSupportedDriver(a.driver) {
			out = append(out, a)
		}
	}
	return out
}

func (d *nativeWindow) schemaComparePrefillForNode(n *explorerNode) schemaComparePrefill {
	p := schemaComparePrefill{}
	if n == nil {
		return p
	}
	p.sourceAssetID = n.asset
	scope := n.entry
	if scope.Kind == "" {
		scope = n.request.Parent
	}
	db := firstNonEmpty(scope.Database, n.request.Parent.Database)
	if db == "" && (n.entry.Kind == browse.ExplorerDatabase || n.request.Kind == browse.ExplorerDatabase) {
		db = firstNonEmpty(n.entry.Name, n.label)
	}
	p.sourceDB = db
	schema := ""
	if n.entry.Kind == browse.ExplorerSchema || n.request.Kind == browse.ExplorerSchema {
		schema = firstNonEmpty(n.entry.Schema, n.entry.Name, n.label)
	} else if n.entry.Kind == "" {
		schema = n.request.Parent.Schema
	}
	if a, ok := d.schemaCompareAssetByID(n.asset); ok {
		if p.sourceDB == "" {
			p.sourceDB = a.db
		}
		if schema == "" {
			schema = schemaCompareDefaultSchema(a.driver)
		}
		if len(p.sourceDB) > 0 || schemaCompareSupportedDriver(a.driver) {
			for _, other := range d.app.assets {
				if other.id == n.asset || schemaCompareDriver(other) != schemaCompareDriver(a) ||
					!schemaCompareSupportedDriver(other.driver) {
					continue
				}
				p.targetAssetID = other.id
				p.targetDB = firstNonEmpty(other.db, p.sourceDB)
				p.targetSchema = schemaCompareDefaultSchema(a.driver)
				break
			}
		}
	}
	if schema == "" {
		schema = "dbo"
	}
	p.sourceSchema = schema
	if p.targetAssetID == "" {
		p.targetAssetID = p.sourceAssetID
		p.targetDB = p.sourceDB
		p.targetSchema = p.sourceSchema
	}
	return p
}

func (d *nativeWindow) schemaComparePrefillFromToolbar() schemaComparePrefill {
	p := schemaComparePrefill{}
	s := d.app.currentSession()
	ctx := d.tabContextOf(s)
	p.sourceAssetID = firstNonEmpty(ctx.ConnID, sAssetID(s))
	if a, ok := d.schemaCompareAssetByID(p.sourceAssetID); ok {
		p.sourceDB = firstNonEmpty(ctx.Database, a.db)
		if ctx.Schema != "" {
			p.sourceSchema = ctx.Schema
		} else {
			p.sourceSchema = schemaCompareDefaultSchema(a.driver)
		}
	} else {
		p.sourceDB = ctx.Database
		p.sourceSchema = firstNonEmpty(ctx.Schema, "dbo")
	}
	if len(d.schemaCompareSourceOptions()) > 0 && p.sourceAssetID == "" {
		for _, a := range d.schemaCompareSourceOptions() {
			if schemaCompareSupportedDriver(a.driver) {
				p.sourceAssetID = a.id
				p.sourceDB = firstNonEmpty(p.sourceDB, a.db)
				if p.sourceSchema == "" {
					p.sourceSchema = schemaCompareDefaultSchema(a.driver)
				}
				break
			}
		}
	}
	for _, other := range d.app.assets {
		if other.id == p.sourceAssetID || !schemaCompareSupportedDriver(other.driver) {
			continue
		}
		if src, ok := d.schemaCompareAssetByID(p.sourceAssetID); ok && schemaCompareDriver(other) != schemaCompareDriver(src) {
			continue
		}
		p.targetAssetID = other.id
		p.targetDB = firstNonEmpty(other.db, p.sourceDB)
		p.targetSchema = p.sourceSchema
		break
	}
	if p.targetAssetID == "" {
		p.targetAssetID = p.sourceAssetID
		p.targetDB = p.sourceDB
		p.targetSchema = p.sourceSchema
	}
	return p
}

func sAssetID(s *session) string {
	if s == nil {
		return ""
	}
	return s.assetID
}

func (d *nativeWindow) schemaCompareLayout() schemaCompareLayout {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(820), d.px(600)
	}
	px := d.px
	l := schemaCompareLayout{width: w, height: h}
	l.runR = box(w-px(24)-px(112), px(14), px(112), px(30))
	l.swapR = box(l.runR.Left-px(8)-px(78), px(15), px(78), px(28))
	l.sourceTitle = box(px(24), px(52), px(160), px(18))
	l.targetTitle = box(w/2+px(6), px(52), px(160), px(18))
	colGap := px(12)
	colW := (w - px(48) - colGap) / 2
	leftX := px(24)
	rightX := leftX + colW + colGap
	l.sourceConnR = box(leftX, px(72), colW, px(30))
	l.targetConnR = box(rightX, px(72), colW, px(30))
	dbW := (colW - px(8)) * 58 / 100
	l.sourceDB = box(leftX, px(120), dbW, px(30))
	l.sourceSchema = box(leftX+dbW+px(8), px(120), colW-dbW-px(8), px(30))
	l.targetDB = box(rightX, px(120), dbW, px(30))
	l.targetSchema = box(rightX+dbW+px(8), px(120), colW-dbW-px(8), px(30))
	l.footerTop = h - px(50)
	paneTop := px(202)
	paneBottom := l.footerTop - px(8)
	l.leftPane = box(px(24), paneTop, px(260), max(px(80), paneBottom-paneTop))
	l.rightPane = box(l.leftPane.Right+px(10), paneTop, max(px(200), w-px(24)-(l.leftPane.Right+px(10))), max(px(80), paneBottom-paneTop))
	l.closeR = box(w-px(24)-px(70), l.footerTop+px(10), px(70), px(30))
	l.ddlR = box(l.closeR.Left-px(8)-px(150), l.footerTop+px(10), px(150), px(30))
	l.copyR = box(l.ddlR.Left-px(8)-px(150), l.footerTop+px(10), px(150), px(30))
	l.searchR = box(w-px(24)-px(180), px(168), px(180), px(28))
	return l
}

func (d *nativeWindow) schemaCompareCreateEdits() {
	st := d.modal.schemaCompare
	if st == nil || d.modal.hwnd == 0 {
		return
	}
	l := d.schemaCompareLayout()
	shells := [5]wapi.RECT{l.sourceDB, l.sourceSchema, l.targetDB, l.targetSchema, l.searchR}
	cues := [5]string{"源数据库", "源架构", "目标数据库", "目标架构", "筛选表名…"}
	values := [5]string{st.sourceDB, st.sourceSchema, st.targetDB, st.targetSchema, st.searchText}
	for i := 0; i < 5; i++ {
		if st.edits[i] != 0 {
			continue
		}
		e := d.createFlatEdit(d.modal.hwnd, editAutoHScroll, flatEditUI)
		if e == 0 {
			continue
		}
		st.edits[i] = e
		st.editShells[i] = shells[i]
		setEditCue(e, cues[i])
		editSubclass.Call(e, syscall.NewCallback(modalEditProc), 1, d.modal.hwnd)
		d.setEditText(e, values[i])
		d.layoutFlatSingleLineEdit(e, shells[i], flatEditUI, 0)
	}
}

func (d *nativeWindow) schemaCompareDestroyEdits() {
	st := d.modal.schemaCompare
	if st == nil {
		return
	}
	for i := range st.edits {
		if st.edits[i] != 0 {
			procDestroyWindow.Call(st.edits[i])
			st.edits[i] = 0
		}
	}
}

func (d *nativeWindow) schemaCompareEditValue(i int) string {
	st := d.modal.schemaCompare
	if st == nil || i < 0 || i >= len(st.edits) || st.edits[i] == 0 {
		return ""
	}
	return strings.TrimSpace(nativeEditText(st.edits[i]))
}

func (d *nativeWindow) schemaCompareSyncValues() {
	st := d.modal.schemaCompare
	if st == nil {
		return
	}
	st.sourceDB = d.schemaCompareEditValue(0)
	st.sourceSchema = d.schemaCompareEditValue(1)
	st.targetDB = d.schemaCompareEditValue(2)
	st.targetSchema = d.schemaCompareEditValue(3)
	st.searchText = d.schemaCompareEditValue(4)
}

func (d *nativeWindow) schemaCompareSetValues() {
	st := d.modal.schemaCompare
	if st == nil {
		return
	}
	values := [5]string{st.sourceDB, st.sourceSchema, st.targetDB, st.targetSchema, st.searchText}
	for i, v := range values {
		if st.edits[i] != 0 {
			d.setEditText(st.edits[i], v)
		}
	}
}

func (d *nativeWindow) schemaCompareCycleFocus(shift bool) {
	st := d.modal.schemaCompare
	if st == nil {
		return
	}
	var fields []uintptr
	for _, h := range st.edits {
		if h != 0 {
			fields = append(fields, h)
		}
	}
	if len(fields) == 0 {
		return
	}
	cur := -1
	for i, h := range fields {
		if h == d.currentFocusHwndForSchemaCompare() {
			cur = i
			break
		}
	}
	next := 0
	if cur >= 0 {
		if shift {
			next = (cur - 1 + len(fields)) % len(fields)
		} else {
			next = (cur + 1) % len(fields)
		}
	}
	wapi.SetFocus(fields[next])
}

func (d *nativeWindow) currentFocusHwndForSchemaCompare() uintptr {
	if d.modal.schemaCompare == nil {
		return 0
	}
	// GetFocus 返回调用线程当前焦点；native EDIT 的焦点在模态窗口线程。
	focus, _, _ := settingsGetFocus.Call()
	return focus
}

func (d *nativeWindow) schemaCompareCycleConnection(st *schemaCompareModalState, sourceSide bool) bool {
	if st == nil {
		return false
	}
	var opts []asset
	if sourceSide {
		opts = d.schemaCompareSourceOptions()
	} else {
		opts = d.schemaCompareTargetOptions(st.sourceAssetID)
	}
	if len(opts) == 0 {
		return false
	}
	curID := st.targetAssetID
	if sourceSide {
		curID = st.sourceAssetID
	}
	cur := -1
	for i, a := range opts {
		if a.id == curID {
			cur = i
			break
		}
	}
	next := 0
	if cur >= 0 {
		next = (cur + 1) % len(opts)
	}
	a := opts[next]
	if sourceSide {
		st.sourceAssetID = a.id
		if st.sourceDB == "" {
			st.sourceDB = a.db
		}
		if st.sourceSchema == "" {
			st.sourceSchema = schemaCompareDefaultSchema(a.driver)
		}
		targets := d.schemaCompareTargetOptions(st.sourceAssetID)
		valid := false
		for i := range targets {
			if targets[i].id == st.targetAssetID {
				valid = true
				break
			}
		}
		if !valid {
			if len(targets) > 0 {
				st.targetAssetID = targets[0].id
				st.targetDB = firstNonEmpty(targets[0].db, st.sourceDB)
				st.targetSchema = schemaCompareDefaultSchema(targets[0].driver)
			} else {
				st.targetAssetID = st.sourceAssetID
			}
		}
	} else {
		st.targetAssetID = a.id
	}
	st.diff, st.leftSnap, st.rightSnap = nil, nil, nil
	st.selected = -1
	st.note = ""
	d.schemaCompareSetValues()
	return true
}

func (d *nativeWindow) schemaCompareSwap(st *schemaCompareModalState) {
	if st == nil {
		return
	}
	st.sourceAssetID, st.targetAssetID = st.targetAssetID, st.sourceAssetID
	st.sourceDB, st.targetDB = st.targetDB, st.sourceDB
	st.sourceSchema, st.targetSchema = st.targetSchema, st.sourceSchema
	st.diff, st.leftSnap, st.rightSnap = nil, nil, nil
	st.selected = -1
	st.note = ""
	d.schemaCompareSetValues()
}

func schemaCompareFilteredIndexes(diff *schemacmp.Diff, mode int, query string) []int {
	if diff == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]int, 0, len(diff.Relations))
	for i, rd := range diff.Relations {
		ok := true
		switch mode {
		case schemaCompareFilterAdded:
			ok = rd.Kind == schemacmp.ChangeRemoved
		case schemaCompareFilterRemoved:
			ok = rd.Kind == schemacmp.ChangeAdded
		case schemaCompareFilterModified:
			ok = rd.Kind == schemacmp.ChangeModified
		case schemaCompareFilterIndeterminate:
			ok = rd.Kind == schemacmp.ChangeIndeterminate
		}
		if ok && q != "" {
			name := rd.Name + " " + rd.LeftName + " " + rd.RightName
			ok = strings.Contains(strings.ToLower(name), q)
		}
		if ok {
			out = append(out, i)
		}
	}
	return out
}

func schemaCompareFilterTotal(diff *schemacmp.Diff, mode int) int {
	if diff == nil {
		return 0
	}
	switch mode {
	case schemaCompareFilterAdded:
		return diff.Summary.Removed
	case schemaCompareFilterRemoved:
		return diff.Summary.Added
	case schemaCompareFilterModified:
		return diff.Summary.Modified
	case schemaCompareFilterIndeterminate:
		return diff.Summary.Indeterminate
	}
	return len(diff.Relations)
}

func schemaCompareIndexOf(list []int, v int) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

func (d *nativeWindow) schemaCompareEnsureSelection(st *schemaCompareModalState) []int {
	if st == nil {
		return nil
	}
	vis := schemaCompareFilteredIndexes(st.diff, st.filterMode, st.searchText)
	if st.selected >= 0 && schemaCompareIndexOf(vis, st.selected) >= 0 {
		return vis
	}
	if len(vis) > 0 {
		st.selected = vis[0]
	} else {
		st.selected = -1
	}
	return vis
}

func (d *nativeWindow) schemaCompareSelectFilter(st *schemaCompareModalState, mode int) {
	if st == nil || mode < 0 || mode >= schemaCompareFilterCount {
		return
	}
	st.filterMode = mode
	st.leftScroll, st.rightScroll = 0, 0
	vis := schemaCompareFilteredIndexes(st.diff, st.filterMode, st.searchText)
	if schemaCompareIndexOf(vis, st.selected) < 0 {
		if len(vis) > 0 {
			st.selected = vis[0]
		} else {
			st.selected = -1
		}
	}
}

func (d *nativeWindow) schemaCompareSelectRow(st *schemaCompareModalState, idx int) {
	if st == nil || st.diff == nil || idx < 0 || idx >= len(st.diff.Relations) {
		return
	}
	st.selected = idx
	st.rightScroll = 0
}

func (d *nativeWindow) schemaCompareWheel(delta int32) {
	st := d.modal.schemaCompare
	if st == nil {
		return
	}
	step := int32(d.px(50))
	if delta > 0 {
		step = -step
	}
	changed := false
	if st.leftMax > 0 {
		next := min(st.leftMax, max(0, st.leftScroll+step))
		if next != st.leftScroll {
			st.leftScroll = next
			changed = true
		}
	}
	if st.rightMax > 0 {
		next := min(st.rightMax, max(0, st.rightScroll+step))
		if next != st.rightScroll {
			st.rightScroll = next
			changed = true
		}
	}
	if changed {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) schemaCompareClick(x, y int32) bool {
	st := d.modal.schemaCompare
	if st == nil {
		return false
	}
	if inside(st.closeR, x, y) {
		d.closeModal()
		return true
	}
	if inside(st.copyR, x, y) {
		if st.diff != nil {
			d.copyWithToast(renderSchemaCompareMarkdown(st.diff), "已复制 Markdown 差异报告")
		}
		return true
	}
	if inside(st.ddlR, x, y) {
		if st.diff != nil {
			d.schemaCompareOpenDDLDraft(st)
		}
		return true
	}
	if inside(st.runR, x, y) {
		if st.running {
			if st.cancel != nil {
				st.cancel()
			}
			st.note = "正在取消比对…"
		} else {
			d.schemaCompareStart(st)
		}
		return true
	}
	if inside(st.swapR, x, y) {
		if !st.running {
			d.schemaCompareSwap(st)
		}
		return true
	}
	if inside(st.sourceConnR, x, y) {
		if !st.running {
			d.schemaCompareCycleConnection(st, true)
		}
		return true
	}
	if inside(st.targetConnR, x, y) {
		if !st.running {
			d.schemaCompareCycleConnection(st, false)
		}
		return true
	}
	for i := 0; i < schemaCompareFilterCount; i++ {
		if inside(st.filterRects[i], x, y) {
			d.schemaCompareSelectFilter(st, i)
			return true
		}
	}
	for i, r := range st.rowRects {
		if i < len(st.rowIndexes) && inside(r, x, y) {
			d.schemaCompareSelectRow(st, st.rowIndexes[i])
			return true
		}
	}
	return false
}

func (d *nativeWindow) schemaCompareOpenDDLDraft(st *schemaCompareModalState) {
	if st == nil || st.diff == nil {
		return
	}
	dialect := "mssql"
	if st.leftSnap != nil && st.leftSnap.Source.Driver != "" {
		dialect = string(st.leftSnap.Source.Driver)
	} else if st.rightSnap != nil && st.rightSnap.Source.Driver != "" {
		dialect = string(st.rightSnap.Source.Driver)
	}
	draft := renderSchemaSyncDDLDraft(dialect, st.leftSnap, st.rightSnap, st.diff)
	sourceAssetID, sourceDB, sourceSchema := st.sourceAssetID, st.sourceDB, st.sourceSchema
	d.closeModal()
	d.newQueryTab()
	if s := d.app.currentSession(); s != nil {
		s.assetID = sourceAssetID
		s.queryDatabase = sourceDB
		s.ctxSchema = sourceSchema
		s.text = draft
		s.cursor = len([]rune(draft))
		s.dirty = true
	}
	d.setToast("已在新 SQL 标签生成只读同步 DDL 草稿（未执行）")
	d.invalidate()
}

func (d *nativeWindow) schemaCompareStart(st *schemaCompareModalState) {
	if st == nil || st.running {
		return
	}
	d.schemaCompareSyncValues()
	if d.live == nil || d.live.assets == nil || d.live.creds == nil {
		st.note = "当前为演示模式，无法读取结构快照"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	srcRecord, ok := d.live.assets.Get(core.AssetID(st.sourceAssetID))
	if !ok {
		st.note = "请选择源连接"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	tgtRecord, ok := d.live.assets.Get(core.AssetID(st.targetAssetID))
	if !ok {
		st.note = "请选择目标连接"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	srcDriver := sqlident.Normalize(string(srcRecord.Driver))
	tgtDriver := sqlident.Normalize(string(tgtRecord.Driver))
	if !schemaCompareSupportedDriver(srcDriver) || !schemaCompareSupportedDriver(tgtDriver) {
		st.note = "MySQL / Oracle 结构比对即将支持"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	if srcDriver != tgtDriver {
		st.note = "仅支持同引擎结构比对（SQL Server ↔ SQL Server、PostgreSQL ↔ PostgreSQL）"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	if strings.TrimSpace(st.sourceDB) == "" || strings.TrimSpace(st.targetDB) == "" ||
		strings.TrimSpace(st.sourceSchema) == "" || strings.TrimSpace(st.targetSchema) == "" {
		st.note = "请填写数据库与架构"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	srcTarget := srcRecord.Target()
	srcTarget.Database, srcTarget.Schema, srcTarget.ReadOnly = st.sourceDB, st.sourceSchema, true
	tgtTarget := tgtRecord.Target()
	tgtTarget.Database, tgtTarget.Schema, tgtTarget.ReadOnly = st.targetDB, st.targetSchema, true
	ctx, cancel := context.WithCancel(context.Background())
	st.running, st.cancel, st.note = true, cancel, "正在并行读取两端只读目录快照…"
	invalidatePopup(d.modal.hwnd, nil)
	started := time.Now()
	go func() {
		var leftSnap, rightSnap *schemacmp.Snapshot
		var leftErr, rightErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			secrets, err := d.live.creds.Resolve(ctx, srcTarget.CredentialRef)
			if err != nil {
				leftErr = err
				return
			}
			_, leftSnap, leftErr = mssqlOrPostgresCapture(ctx, srcDriver, srcTarget, secrets, st.sourceSchema)
		}()
		go func() {
			defer wg.Done()
			secrets, err := d.live.creds.Resolve(ctx, tgtTarget.CredentialRef)
			if err != nil {
				rightErr = err
				return
			}
			_, rightSnap, rightErr = mssqlOrPostgresCapture(ctx, tgtDriver, tgtTarget, secrets, st.targetSchema)
		}()
		wg.Wait()
		var diff *schemacmp.Diff
		var err error
		if leftErr == nil && rightErr == nil {
			diff, err = schemacmp.Compare(leftSnap, rightSnap)
		}
		elapsed := time.Since(started)
		d.postToUI(func() {
			if d.modal.kind != modalSchemaCompare || d.modal.schemaCompare != st {
				return
			}
			st.running, st.cancel = false, nil
			st.elapsed = elapsed
			if errors.Is(ctx.Err(), context.Canceled) {
				st.note = "已取消比对"
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			if leftErr != nil {
				st.note = "读取源结构失败：" + leftErr.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			if rightErr != nil {
				st.note = "读取目标结构失败：" + rightErr.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			if err != nil {
				st.note = "结构比对失败：" + err.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			st.leftSnap, st.rightSnap, st.diff = leftSnap, rightSnap, diff
			st.selected = -1
			st.leftScroll, st.rightScroll = 0, 0
			st.note = ""
			schemaCompareEnsureSelectionForWindow(d, st)
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

func schemaCompareEnsureSelectionForWindow(d *nativeWindow, st *schemaCompareModalState) {
	d.schemaCompareEnsureSelection(st)
}

func mssqlOrPostgresCapture(ctx context.Context, driver string, target core.Target, secrets core.Secrets, schema string) (string, *schemacmp.Snapshot, error) {
	req := schemacmp.CaptureRequest{Target: target, Secrets: secrets, Schema: schema}
	if driver == sqlident.MSSQL {
		snap, err := mssql.New().CaptureSchemaSnapshot(ctx, req)
		return driver, snap, err
	}
	snap, err := postgres.New().CaptureSchemaSnapshot(ctx, req)
	return driver, snap, err
}

func (d *nativeWindow) openSchemaCompareModal(p schemaComparePrefill) bool {
	if d.hwnd == 0 {
		return false
	}
	st := &schemaCompareModalState{
		sourceAssetID: p.sourceAssetID, targetAssetID: p.targetAssetID,
		sourceDB: p.sourceDB, sourceSchema: p.sourceSchema,
		targetDB: p.targetDB, targetSchema: p.targetSchema,
		selected: -1, leftBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi},
		rightBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi},
	}
	w, h := d.px(820), d.px(600)
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	if client.Right > 0 && w > client.Right-d.px(24) {
		w = max(d.px(360), client.Right-d.px(24))
	}
	ok := d.openModalFrame(modalSchemaCompare, "结构比对", w, h, func() {
		d.modal.schemaCompare = st
		d.schemaCompareCreateEdits()
	})
	if !ok {
		return false
	}
	if st.edits[0] != 0 {
		wapi.SetFocus(st.edits[0])
	}
	return true
}

func (d *nativeWindow) openSchemaCompareFromNode(n *explorerNode) bool {
	if n == nil {
		return false
	}
	return d.openSchemaCompareModal(d.schemaComparePrefillForNode(n))
}

func (d *nativeWindow) openSchemaCompareForNode(n *explorerNode) bool {
	return d.openSchemaCompareFromNode(n)
}

func (d *nativeWindow) openSchemaCompareFromToolbar() bool {
	return d.openSchemaCompareModal(d.schemaComparePrefillFromToolbar())
}

func (d *nativeWindow) openSchemaCompare() bool { return d.openSchemaCompareFromToolbar() }

type schemaCompareDetailLine struct {
	text  string
	title bool
	warn  bool
}

func schemaCompareSelectedRelation(st *schemaCompareModalState) *schemacmp.RelationDiff {
	if st == nil || st.diff == nil || st.selected < 0 || st.selected >= len(st.diff.Relations) {
		return nil
	}
	return &st.diff.Relations[st.selected]
}

func schemaCompareDetailLines(st *schemaCompareModalState) []schemaCompareDetailLine {
	rd := schemaCompareSelectedRelation(st)
	if rd == nil {
		return []schemaCompareDetailLine{{text: "请选择左侧的表查看差异", warn: false}}
	}
	diff := st.diff
	lines := []schemaCompareDetailLine{{text: fmt.Sprintf("[%s] %s", schemaCompareKindLabel(rd.Kind), schemaCompareRelationName(diff, *rd)), title: true}}
	if rd.Kind == schemacmp.ChangeIndeterminate {
		lines = append(lines, schemaCompareDetailLine{text: "不确定：无法判定，不代表没有差异", warn: true})
	}
	for _, reason := range rd.Reasons {
		lines = append(lines, schemaCompareDetailLine{text: "原因：" + reason, warn: true})
	}
	for _, ev := range rd.Evidence {
		lines = append(lines, schemaCompareDetailLine{text: "证据：" + schemaCompareEvidenceLine(ev), warn: true})
	}
	for _, aspect := range schemaCompareAspectOrder {
		any := false
		for _, ch := range rd.Changes {
			if ch.Aspect == aspect {
				any = true
				break
			}
		}
		if !any {
			continue
		}
		lines = append(lines, schemaCompareDetailLine{text: fmt.Sprintf("%s（%s）", schemaCompareAspectLabel(aspect), aspect), title: true})
		for _, ch := range rd.Changes {
			if ch.Aspect != aspect {
				continue
			}
			left, right := ch.Left, ch.Right
			if left == "" {
				left = "—"
			}
			if right == "" {
				right = "—"
			}
			text := fmt.Sprintf("  %s · %s    源 %s  →  目标 %s", ch.Target, ch.Field, left, right)
			if !ch.Proven {
				text += "（未证实）"
			}
			if ch.Note != "" {
				text += "  · " + ch.Note
			}
			lines = append(lines, schemaCompareDetailLine{text: text})
		}
	}
	handled := map[string]bool{}
	for _, a := range schemaCompareAspectOrder {
		handled[a] = true
	}
	for _, ch := range rd.Changes {
		if handled[ch.Aspect] {
			continue
		}
		lines = append(lines, schemaCompareDetailLine{text: fmt.Sprintf("%s · %s · %s：源 %s → 目标 %s", schemaCompareAspectLabel(ch.Aspect), ch.Target, ch.Field, ch.Left, ch.Right)})
	}
	if len(rd.Changes) == 0 && len(rd.Reasons) == 0 {
		lines = append(lines, schemaCompareDetailLine{text: "无可显示的字段差异"})
	}
	return lines
}

func schemaCompareShortKindLabel(kind schemacmp.ChangeKind) string {
	switch kind {
	case schemacmp.ChangeAdded:
		return "缺失"
	case schemacmp.ChangeRemoved:
		return "新增"
	case schemacmp.ChangeModified:
		return "差异"
	case schemacmp.ChangeIndeterminate:
		return "不确定"
	}
	return string(kind)
}

func schemaCompareKindInk(kind schemacmp.ChangeKind, c colorToken) uint32 {
	switch kind {
	case schemacmp.ChangeRemoved:
		return c.Success
	case schemacmp.ChangeAdded:
		return c.Danger
	case schemacmp.ChangeModified:
		return c.Warning
	default:
		return c.Muted
	}
}

func schemaCompareDetailLineH(px func(int32) int32, line schemaCompareDetailLine) int32 {
	if line.title {
		return px(24)
	}
	return px(20)
}

func (d *nativeWindow) paintSchemaCompareModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	st := d.modal.schemaCompare
	if st == nil {
		return
	}
	st.leftBar.SetDPI(d.dpi)
	st.rightBar.SetDPI(d.dpi)
	l := d.schemaCompareLayout()
	st.swapR, st.runR = l.swapR, l.runR
	st.sourceConnR, st.targetConnR = l.sourceConnR, l.targetConnR
	st.copyR, st.ddlR, st.closeR = l.copyR, l.ddlR, l.closeR
	st.editShells = [5]wapi.RECT{l.sourceDB, l.sourceSchema, l.targetDB, l.targetSchema, l.searchR}
	if st.edits[4] != 0 {
		st.searchText = strings.TrimSpace(nativeEditText(st.edits[4]))
	}

	p.textLeft(dc, box(px(24), px(14), max(0, l.swapR.Left-px(24)-px(8)), px(30)), p.panelTitle, pal.Text, "结构比对")
	drawTopButton := func(rect wapi.RECT, label string, primary, enabled bool) {
		if primary {
			bg, ink := c.Primary, c.PrimaryText
			if d.hoverIn(rect) && enabled {
				bg = c.AccentHover
			}
			if !enabled {
				bg, ink = c.DisabledBg, c.DisabledText
			}
			aaFillRoundRect(dc, p, rect, px(5), bg)
			p.textCenter(dc, rect, p.bodyStrong, ink, label)
		} else {
			if d.hoverIn(rect) && enabled {
				aaFillRoundRect(dc, p, rect, px(5), c.Hover)
			}
			ink := pal.Text2
			if !enabled {
				ink = pal.Disabled
			}
			p.textCenter(dc, rect, p.status, ink, label)
		}
	}
	runLabel := "开始比对"
	if st.running {
		runLabel = "取消"
	}
	drawTopButton(l.swapR, "交换左右", false, !st.running)
	drawTopButton(l.runR, runLabel, !st.running, true)
	if !st.running {
		d.hits.addFocus(l.swapR, act("schema-compare-swap", "", 0), "交换左右")
	}
	d.hits.addFocus(l.runR, act("schema-compare-run", "", 0), runLabel)

	p.textLeft(dc, l.sourceTitle, p.bodyStrong, pal.Text, "源（基准）")
	p.textLeft(dc, l.targetTitle, p.bodyStrong, pal.Text, "目标（待对齐）")
	drawConn := func(rect wapi.RECT, id string, source bool) {
		name := schemaCompareAssetName(d, id)
		driver := ""
		if a, ok := d.schemaCompareAssetByID(id); ok {
			driver = schemaCompareDriverLabel(a.driver)
			if !schemaCompareSupportedDriver(a.driver) {
				driver += " · 即将支持"
			}
		}
		text := name
		if driver != "" {
			text += "  ·  " + driver
		}
		text += "  ▾"
		bg := pal.Surface2
		bd := pal.BorderStrong
		ink := pal.Text
		if st.running {
			ink = pal.Disabled
		}
		aaFillRoundRect(dc, p, rect, px(6), bg)
		aaStrokeRoundRect(dc, p, rect, px(6), bd, 1)
		d.v4TextLeft(dc, box(rect.Left+px(10), rect.Top, rect.Right-rect.Left-px(20), rect.Bottom-rect.Top), p.table, ink, truncateStr(text, 52))
		kind := "schema-compare-target-conn"
		label := "选择目标连接"
		if source {
			kind = "schema-compare-source-conn"
			label = "选择源连接"
		}
		d.hits.addFocus(rect, act(kind, "", 0), label)
	}
	drawConn(l.sourceConnR, st.sourceAssetID, true)
	drawConn(l.targetConnR, st.targetAssetID, false)
	p.textLeft(dc, box(l.sourceDB.Left, px(103), l.sourceDB.Right-l.sourceDB.Left, px(16)), p.status, pal.Text3, "数据库")
	p.textLeft(dc, box(l.sourceSchema.Left, px(103), l.sourceSchema.Right-l.sourceSchema.Left, px(16)), p.status, pal.Text3, "架构")
	p.textLeft(dc, box(l.targetDB.Left, px(103), l.targetDB.Right-l.targetDB.Left, px(16)), p.status, pal.Text3, "数据库")
	p.textLeft(dc, box(l.targetSchema.Left, px(103), l.targetSchema.Right-l.targetSchema.Left, px(16)), p.status, pal.Text3, "架构")
	for _, sr := range []wapi.RECT{l.sourceDB, l.sourceSchema, l.targetDB, l.targetSchema, l.searchR} {
		d.paintModalFieldShell(dc, sr, false, px)
	}
	p.textLeft(dc, box(l.searchR.Left-px(58), l.searchR.Top, px(56), l.searchR.Bottom-l.searchR.Top), p.status, pal.Text3, "筛选")

	// 五个紧凑计数胶囊。
	x := px(24)
	filterTop := px(168)
	for i := 0; i < schemaCompareFilterCount; i++ {
		text := fmt.Sprintf("%s %d", schemaCompareFilterLabels[i], schemaCompareFilterTotal(st.diff, i))
		w := textWidth(dc, p.status, text) + px(18)
		rect := box(x, filterTop+px(2), w, px(24))
		st.filterRects[i] = rect
		active := st.filterMode == i
		if active {
			aaFillRoundRect(dc, p, rect, px(12), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, rect, px(12), pal.Accent, 1)
		} else if d.hoverIn(rect) {
			aaFillRoundRect(dc, p, rect, px(12), pal.Surface3)
		}
		ink := pal.Text2
		if active {
			ink = pal.Accent
		}
		p.textCenter(dc, rect, p.status, ink, text)
		d.hits.addFocus(rect, act("schema-compare-filter", "", i), "筛选："+schemaCompareFilterLabels[i])
		x = rect.Right + px(6)
	}

	// 左列表。
	left := l.leftPane
	right := l.rightPane
	p.fillRect(dc, left, pal.Surface)
	p.fillRect(dc, right, pal.Surface)
	aaStrokeRoundRect(dc, p, left, px(6), c.SoftBorder, 1)
	aaStrokeRoundRect(dc, p, right, px(6), c.SoftBorder, 1)
	vis := d.schemaCompareEnsureSelection(st)
	st.rowRects, st.rowIndexes = nil, nil
	rowH := px(28)
	leftContent := int32(len(vis)) * rowH
	if st.diff != nil && len(vis) == 0 {
		leftContent = px(28)
	}
	viewH := left.Bottom - left.Top
	st.leftMax = max(0, leftContent-viewH)
	st.leftScroll = min(st.leftScroll, st.leftMax)
	st.leftBar.SetMetrics(int64(viewH), int64(max(leftContent, viewH)), int64(st.leftScroll))
	st.leftBar.SetTrack(box(left.Right-px(10), left.Top+px(2), px(8), max(0, viewH-px(4))))
	st.leftBar.Draw(p, dc, pal.Surface, d.app.theme.dark)
	if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(left.Left), uintptr(left.Top), uintptr(left.Right-px(12)), uintptr(left.Bottom))
		y := left.Top - st.leftScroll
		if st.diff == nil {
			msg := "选择源与目标后点击「开始比对」"
			if st.running {
				msg = "正在读取两端目录快照…"
			}
			p.textLeft(dc, box(left.Left+px(10), y+px(10), left.Right-left.Left-px(20), px(22)), p.status, c.Muted, msg)
		} else if len(vis) == 0 {
			p.textLeft(dc, box(left.Left+px(10), y+px(10), left.Right-left.Left-px(20), px(22)), p.status, c.Muted, "没有匹配的表")
		} else {
			for _, fi := range vis {
				rd := st.diff.Relations[fi]
				row := box(left.Left+px(2), y, left.Right-left.Left-px(16), px(26))
				if st.selected == fi {
					aaFillRoundRect(dc, p, row, px(5), pal.AccentSoft)
				} else if d.hoverIn(row) {
					aaFillRoundRect(dc, p, row, px(5), c.Hover)
				}
				name := rd.Name
				if rd.LeftName != "" && rd.RightName != "" && rd.LeftName != rd.RightName {
					name = rd.LeftName + " → " + rd.RightName
				} else if name == "" {
					name = firstNonEmpty(rd.LeftName, rd.RightName)
				}
				ink := schemaCompareKindInk(rd.Kind, c)
				badge := schemaCompareShortKindLabel(rd.Kind)
				badgeW := textWidth(dc, p.status, badge) + px(10)
				count := fmt.Sprintf("%d 条", len(rd.Changes))
				countW := textWidth(dc, p.status, count) + px(8)
				nameW := max(0, row.Right-row.Left-badgeW-countW-px(14))
				p.textLeft(dc, box(row.Left+px(8), row.Top, nameW, row.Bottom-row.Top), p.body, pal.Text, truncateStr(name, 30))
				badgeR := box(row.Right-countW-badgeW-px(4), row.Top+px(4), badgeW, px(18))
				aaFillRoundRect(dc, p, badgeR, px(9), pal.Surface2)
				p.textCenter(dc, badgeR, p.status, ink, badge)
				p.textRight(dc, box(row.Left, row.Top, row.Right-row.Left-px(6), row.Bottom-row.Top), p.status, pal.Text3, count)
				st.rowRects = append(st.rowRects, row)
				st.rowIndexes = append(st.rowIndexes, fi)
				d.hits.addFocus(row, act("schema-compare-row", "", fi), fmt.Sprintf("%s · %s", name, badge))
				y += rowH
			}
		}
		gdiRestoreDC.Call(dc, saved)
	}

	// 右明细。
	lines := schemaCompareDetailLines(st)
	contentH := int32(0)
	for _, line := range lines {
		contentH += schemaCompareDetailLineH(px, line)
	}
	contentH += px(10)
	rviewH := right.Bottom - right.Top
	st.rightMax = max(0, contentH-rviewH)
	st.rightScroll = min(st.rightScroll, st.rightMax)
	st.rightBar.SetMetrics(int64(rviewH), int64(max(contentH, rviewH)), int64(st.rightScroll))
	st.rightBar.SetTrack(box(right.Right-px(10), right.Top+px(2), px(8), max(0, rviewH-px(4))))
	st.rightBar.Draw(p, dc, pal.Surface, d.app.theme.dark)
	if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(right.Left), uintptr(right.Top), uintptr(right.Right-px(14)), uintptr(right.Bottom))
		y := right.Top + px(4) - st.rightScroll
		for _, line := range lines {
			h := schemaCompareDetailLineH(px, line)
			if y > right.Bottom {
				break
			}
			font := p.table
			ink := pal.Text
			if line.title {
				font = p.bodyStrong
				ink = pal.Accent
			} else if line.warn {
				font = p.status
				ink = c.Warning
			}
			p.textLeft(dc, box(right.Left+px(10), y, right.Right-right.Left-px(24), h), font, ink, truncateStr(line.text, 160))
			y += h
		}
		gdiRestoreDC.Call(dc, saved)
	}

	// Footer。
	p.hLine(dc, px(24), l.footerTop, r.Right-px(48), c.SoftBorder)
	summary := "选择源与目标后点击「开始比对」"
	if st.running {
		summary = "正在比对…"
	} else if st.note != "" {
		summary = st.note
	} else if st.diff != nil {
		summary = fmt.Sprintf("对比 %d 张表 · 新增 %d · 缺失 %d · 差异 %d · 不确定 %d · %d ms",
			st.diff.Summary.LeftRelations, st.diff.Summary.Removed, st.diff.Summary.Added,
			st.diff.Summary.Modified, st.diff.Summary.Indeterminate, st.elapsed.Milliseconds())
	}
	if st.note != "" && st.diff != nil && !st.running {
		summary = fmt.Sprintf("对比 %d 张表 · 新增 %d · 缺失 %d · 差异 %d · 不确定 %d · %d ms  ·  %s",
			st.diff.Summary.LeftRelations, st.diff.Summary.Removed, st.diff.Summary.Added,
			st.diff.Summary.Modified, st.diff.Summary.Indeterminate, st.elapsed.Milliseconds(), st.note)
	}
	p.textLeft(dc, box(px(24), l.footerTop+px(15), max(0, l.copyR.Left-px(24)-px(8)), px(24)), p.status, pal.Text3, truncateStr(summary, 80))
	drawFooter := func(rect wapi.RECT, label string, enabled, primary bool) {
		if primary {
			bg, ink := c.Primary, c.PrimaryText
			if d.hoverIn(rect) && enabled {
				bg = c.AccentHover
			}
			if !enabled {
				bg, ink = c.DisabledBg, c.DisabledText
			}
			aaFillRoundRect(dc, p, rect, px(5), bg)
			p.textCenter(dc, rect, p.bodyStrong, ink, label)
		} else {
			if d.hoverIn(rect) && enabled {
				aaFillRoundRect(dc, p, rect, px(5), c.Hover)
			}
			ink := pal.Text2
			if !enabled {
				ink = pal.Disabled
			}
			p.textCenter(dc, rect, p.status, ink, label)
		}
	}
	canAct := st.diff != nil && !st.running
	drawFooter(l.copyR, "复制 Markdown 报告", canAct, false)
	drawFooter(l.ddlR, "生成同步 DDL 草稿", canAct, false)
	drawFooter(l.closeR, "关闭", true, true)
	d.hits.addFocus(l.copyR, act("schema-compare-copy", "", 0), "复制 Markdown 差异报告")
	d.hits.addFocus(l.ddlR, act("schema-compare-ddl", "", 0), "生成同步 DDL 草稿（新 SQL 标签，未执行）")
	d.hits.addFocus(l.closeR, act("schema-compare-close", "", 0), "关闭")
}
