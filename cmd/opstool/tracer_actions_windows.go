package main

// tracer_actions_windows.go · 追踪模块全部交互动作（真实打通，无占位）。
//
// 覆盖：目标选择/双击开跑、标签切换与关闭、侧栏三页签、引擎快筛、采集控制、
// 模式切换、清屏/滚底、保存快照/导出 CSV、快速筛选、行选择与排序、
// 四个详情子页签、复制/格式化/在 SQL 编辑器打开/执行计划、分栏拖拽。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

// tracerDispatch 处理追踪模块的动作；返回是否已处理。
func (d *nativeWindow) tracerDispatch(a action) bool {
	if d.tracerToolbarAction(a) {
		return true
	}
	s := &d.app.tracer
	switch a.kind {
	case "tracer-net-entry":
		d.openTracerNetConfig(a.a, "")
		return true
	case "tracer-net-copy":
		d.copyTracerNetListenAddr()
		return true
	case "tracer-net-copy-tns":
		d.copyTracerNetTNSNames()
		return true
	case "tracer-oracle-machine":
		d.openOracleMachine()
		return true
	case "tracer-group":
		switch a.a {
		case "db":
			s.dbClosed = !s.dbClosed
		case "net":
			s.netClosed = !s.netClosed
		default:
			s.localClosed = !s.localClosed
		}
		d.invalidate()
		return true
	case "tracer-client":
		s.oci.clearSelection()
		if a.a == "self" {
			s.oci.self = true
		} else if a.n >= 0 && a.n < len(s.oci.rows) && s.oci.rows[a.n].label() == a.a {
			s.oci.selected = s.oci.rows[a.n]
		}
		d.invalidate()
		return true
	case "tracer-oci":
		d.refreshOCIClients()
		return true
	case "tracer-oracle-menu":
		d.oracleDiagnosticMenu()
		return true
	case "tracer-oracle-stop":
		if c := s.capture; c != nil {
			c.cancel()
		}
		return true
	case "tracer-oci-fallback":
		if sess := s.activeSession(); sess != nil && sess.mode == tracer.ModeLocalOCI && sess.client.pid != 0 {
			d.openOCIClient(sess.client)
		}
		return true
	case "tracer-api-clear":
		if sess := s.activeSession(); sess != nil {
			sess.apiWindow = apiTimeWindow{}
			s.selected = 0
			s.scroll = 0
			s.view.selectedID = ""
		}
		d.invalidate()
		return true
	case "tracer-sidebar-tab":
		s.resetTargetSelection()
		s.sidebarTab = a.n
		s.search = ""
		if a.n == 0 {
			d.refreshOCIClients()
		}
		if a.n == 2 {
			d.tracerReloadRecords()
		}
		d.invalidate()
		return true
	case "tracer-engine-filter":
		if a.a == "local" && d.app.settings.LocalOracle.Disabled {
			return true
		}
		s.engineFilter = a.a
		s.resetTargetSelection()
		if a.a == "local" {
			s.localClosed = false
			s.netClosed = false
			d.refreshOCIClients()
		} else if a.a != "" {
			s.dbClosed = false
		}
		d.invalidate()
		return true
	case "tracer-refresh":
		if d.live != nil {
			d.reloadLiveAssets()
		}
		d.app.tracer.hostSel = 0
		d.setToast("连接列表已刷新")
		d.invalidate()
		return true
	case "tracer-new-target":
		// 新建自定义追踪模板：直接进入模板页签并提示双击应用。
		s.sidebarTab = 1
		d.setToast("在模板页签双击已内置模板即可启动；自定义模板可在高级过滤中「另存为模板」")
		d.invalidate()
		return true
	case "tracer-new-connection":
		d.dispatch(act("ssh-host-new-empty", "", 0))
		d.openSSHHostForm()
		return true
	case "tracer-target":
		s.oci.clearSelection()
		s.hostSel = a.n
		d.invalidate()
		return true
	case "tracer-target-open":
		d.tracerSelectTarget(a.a, a.n)
		d.tracerOpenTab(a.a, s.filter, true)
		return true
	case "tracer-target-menu":
		d.openTracerTargetMenu(a, d.windowHover.x, d.windowHover.y)
		return true
	case "tracer-connect":
		d.tracerSelectTarget(a.a, a.n)
		d.tracerOpenTab(a.a, s.filter, true)
		return true
	case "tracer-parallel":
		d.tracerOpenTab(a.a, s.filter, true)
		d.setToast("已新建并行追踪标签")
		return true
	case "tracer-config-start":
		d.tracerSelectTarget(a.a, a.n)
		s.advancedOpen = true
		s.advancedDraft = s.filter
		d.openTracerAdvancedMenu()
		return true
	case "tracer-pause-target", "tracer-stop-target":
		for _, sess := range s.sessionsOf(a.a) {
			if a.kind == "tracer-pause-target" {
				d.tracerPause(sess)
			} else {
				d.tracerStop(sess)
			}
		}
		d.invalidate()
		return true
	case "tracer-edit-asset":
		if d.live != nil && d.live.assets != nil {
			if _, ok := d.live.assets.Get(core.AssetID(a.a)); !ok {
				d.setToast("未找到对应数据库连接")
				return true
			}
			d.editLiveConnection(a.a)
			return true
		}
		ast := d.app.assetFor(a.a)
		if ast == nil {
			d.setToast("未找到对应数据库连接")
			return true
		}
		d.openConnEditor(ast)
		return true
	case "tracer-goto-explorer":
		d.switchModule(moduleSQL)
		if a.a != "" {
			if s := d.visibleExplorerSession(); s != nil {
				if root := s.explorer.nodes[explorerRootID(a.a)]; root != nil {
					s.explorer.tab = v4TabObjects
					d.selectExplorerNode(s, root)
					d.rememberNodeContext(s, root)
				}
			}
		}
		d.setToast("已切换到 SQL 对象浏览器")
		return true
	case "tracer-tabs-all":
		items := make([]explorerMenuEntry, 0, len(s.sessions))
		for i, sess := range s.sessions {
			items = append(items, explorerMenuEntry{label: sess.engine.Badge() + " · " + sess.connName, kind: itoa(sess.id), checked: i == s.active})
		}
		x, y := d.tracerToolbarAnchor(a.kind)
		d.openTitledContextMenu("全部追踪标签", items, x, y, func(key string) {
			for i, sess := range s.sessions {
				if itoa(sess.id) == key {
					d.tracerDispatch(act("tracer-tab", "", i))
					return
				}
			}
		})
		return true
	case "tracer-tab-step":
		return d.tracerDispatch(act("tracer-tab", "", s.active+a.n))
	case "tracer-tab":
		if a.n < 0 || a.n >= len(s.sessions) {
			return true
		}
		s.viewCache = nil
		d.tracerActivateSession(a.n)
		s.selected = 0
		d.invalidate()
		return true
	case "tracer-tab-close":
		d.tracerCloseTab(a.n)
		return true
	case "tracer-tab-stop":
		if sess := s.activeSession(); sess != nil {
			d.tracerStop(sess)
		}
		return true
	case "tracer-tab-close-others":
		d.tracerCloseOthers(s.active)
		return true
	case "tracer-tab-close-all":
		d.tracerCloseAll()
		return true
	case "tracer-start":
		if sess := s.activeSession(); sess != nil {
			if sess.status == tracerPaused {
				d.tracerResume(sess)
			} else if sess.status != tracerRecording {
				d.tracerStart(sess)
			}
			return true
		}
		if s.oci.self {
			d.requestLocalOracle()
			return true
		}
		if s.oci.selected.pid != 0 {
			d.refreshOCIClients()
			return true
		}
		// 无标签：用当前选中目标直接开跑。
		if targets := d.tracerFilteredTargets(); len(targets) > 0 {
			d.tracerOpenTab(targets[min(s.hostSel, len(targets)-1)].assetID, s.filter, true)
			return true
		}
		d.setToast("没有可追踪的 SQL Server / Oracle 连接")
		return true
	case "tracer-start-filtered":
		s.advancedOpen = true
		s.advancedDraft = s.filter
		d.openTracerAdvancedMenu()
		return true
	case "tracer-pause":
		if sess := s.activeSession(); sess != nil {
			d.tracerPause(sess)
		}
		return true
	case "tracer-resume":
		if sess := s.activeSession(); sess != nil {
			d.tracerResume(sess)
		}
		return true
	case "tracer-stop":
		if sess := s.activeSession(); sess != nil {
			d.tracerStop(sess)
			d.setToast("已停止追踪")
		}
		return true
	case "tracer-clear":
		if sess := s.activeSession(); sess != nil {
			d.memoryDropped(sess.ring.SQLBytes(), false)
			d.app.tracer.viewCache = nil
			sess.ring.Clear()
			clear(sess.pendingSQL)
			sess.replay = nil
			sess.diag = oracleDiagnosticView{}
			sess.binds = oracleBindView{}
			s.selected = 0
			d.invalidate()
		}
		return true
	case "tracer-follow":
		s.follow = true
		d.invalidate()
		return true
	case "tracer-mode":
		d.openTracerModeMenu()
		return true
	case "tracer-mode-set":
		if sess := s.activeSession(); sess != nil {
			if sess.status == tracerReplay || sess.machine != nil || sess.mode == tracer.ModeLocalOracle || sess.mode == tracer.ModeLocalOCI {
				return true
			}
			if sess.status == tracerRecording || sess.status == tracerStarting {
				d.setToast("录制中不可切换采集模式，请先停止")
				return true
			}
			if sess.impl != nil {
				d.tracerStop(sess)
			}
			next := tracer.Mode(a.a)
			if sess.engine == tracer.EngineOracle && next != sess.mode && (next == tracer.ModeSessionV || next == tracer.ModeSQLV) {
				if sess.alternateOracleRing == nil {
					sess.alternateOracleRing = tracer.NewRing(tracer.DefaultRingCapacity)
				}
				sess.ring, sess.alternateOracleRing = sess.alternateOracleRing, sess.ring
				sess.diag = oracleDiagnosticView{}
				sess.binds = oracleBindView{}
				sess.notice, sess.lastErr = "", ""
				d.tracerFilterChanged()
			}
			sess.mode = next
			sess.status = tracerStopped
			d.invalidate()
		}
		return true
	case "tracer-snapshot":
		d.tracerSaveSnapshot()
		return true
	case "tracer-export":
		d.tracerExportCSV()
		return true
	case "tracer-snapshot-redacted":
		d.tracerSaveSnapshotWithOptions(tracer.ExportOptions{RedactSQL: true})
		return true
	case "tracer-export-redacted":
		d.tracerExportCSVWithOptions(tracer.ExportOptions{RedactSQL: true})
		return true
	case "tracer-advanced":
		if !s.advancedOpen {
			s.advancedDraft = s.filter
		}
		s.advancedOpen = true
		d.openTracerAdvancedMenu()
		return true
	case "tracer-advanced-apply":
		// 只更新前端过滤并立即重绘，不重启采集、不改写已捕获事件。
		d.tracerApplyAdvancedDraft()
		return true
	case "tracer-advanced-cancel":
		s.advancedOpen = false
		d.invalidate()
		return true
	case "tracer-advanced-save":
		d.tracerApplyAdvancedDraft()
		s.templates = append(s.templates, tracerTemplate{
			Name: "自定义模板 " + itoa(len(s.templates)+1), Desc: tracerFilterDesc(s.filter),
			Filter: s.filter,
		})
		d.setToast("已另存为模板")
		d.invalidate()
		return true
	case "tracer-slow-toggle":
		d.openTracerSlowMenu()
		return true
	case "tracer-slow-all":
		d.tracerSetSlowFilter(tracerAdvSlowAll)
		return true
	case "tracer-slow-only":
		d.tracerSetSlowFilter(tracerAdvSlowOnly)
		return true
	case "tracer-slow-error":
		d.tracerSetSlowFilter(tracerAdvSlowErr)
		return true
	case "tracer-slow-noise":
		d.tracerSetHideNoise(!s.filter.HideNoise)
		return true
	case "tracer-adv-noise":
		s.advancedDraft.HideNoise = !s.advancedDraft.HideNoise
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-edit-db", "tracer-adv-edit-exdb", "tracer-adv-edit-schema",
		"tracer-adv-edit-app", "tracer-adv-edit-client", "tracer-adv-edit-ip", "tracer-adv-edit-login",
		"tracer-adv-edit-sqlid", "tracer-adv-edit-slowms":
		d.tracerEditAdvancedField(strings.TrimPrefix(a.kind, "tracer-adv-edit-"))
		return true
	case "tracer-adv-procedures":
		s.advancedDraft.ProceduresOnly = !s.advancedDraft.ProceduresOnly
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-locks":
		s.advancedDraft.LocksOnly = !s.advancedDraft.LocksOnly
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-toggle-system":
		s.advancedDraft.ExcludeSystem = !s.advancedDraft.ExcludeSystem
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-dur-0":
		d.tracerSetAdvancedDuration(0)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-dur-100":
		d.tracerSetAdvancedDuration(100)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-dur-500":
		d.tracerSetAdvancedDuration(500)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-dur-1000":
		d.tracerSetAdvancedDuration(1000)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-dur-5000":
		d.tracerSetAdvancedDuration(5000)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-dur-custom":
		d.tracerEditAdvancedField(tracerAdvMinMS)
		return true
	case "tracer-adv-slow-all":
		d.tracerSetAdvancedSlow(tracerAdvSlowAll)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-slow-only":
		d.tracerSetAdvancedSlow(tracerAdvSlowOnly)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-slow-error":
		d.tracerSetAdvancedSlow(tracerAdvSlowErr)
		d.reopenTracerAdvanced()
		return true
	case "tracer-adv-clear":
		d.tracerClearAdvancedDraft()
		d.reopenTracerAdvanced()
		return true
	case "tracer-threshold2":
		d.openTracerThresholdMenu()
		return true
	case "tracer-threshold-set":
		d.tracerSetMinDuration(float64(a.n))
		return true
	case "tracer-sort":
		d.tracerSortBy(a.a)
		return true
	case "tracer-row":
		if sess := s.activeSession(); sess != nil {
			sess.diag = oracleDiagnosticView{}
		}
		s.view.sql.Pos = 0
		s.view.selectedID = ""
		s.selected = a.n
		s.follow = false
		d.autoOracleBindings()
		d.invalidate()
		return true
	case "tracer-top-row":
		// 单击 Top SQL 行：切到 SQL 详情并在当前可见事件中选中该指纹的最新一条。
		if top := d.tracerTopSQLSorted(); a.n >= 0 && a.n < len(top) {
			d.tracerSelectTopSQLRow(top[a.n])
		}
		return true
	case "tracer-top-sort":
		d.tracerTopSortBy(a.a)
		return true
	case "tracer-oracle-binds":
		d.readOracleBindings()
		return true
	case "tracer-oracle-fetch-sql":
		d.tracerOracleFetchSQLNow(a.a)
		return true
	case "tracer-detail-tab":
		if sess := s.activeSession(); sess != nil {
			sess.diag = oracleDiagnosticView{}
		}
		s.view.sql.Pos = 0
		s.detailTab = a.n
		d.autoOracleBindings()
		d.invalidate()
		return true
	case "tracer-copy-sql":
		d.tracerCopySQL()
		return true
	case "tracer-copy-sql-params":
		d.tracerCopySQLWithParams()
		return true
	case "tracer-sql-preview-toggle":
		d.tracerToggleSQLPreview()
		return true
	case "tracer-format":
		d.tracerFormatSQL()
		return true
	case "tracer-open-sql":
		d.tracerOpenInSQLEditor()
		return true
	case "tracer-explain":
		d.tracerOpenExplain()
		return true
	case "tracer-template":
		d.tracerApplyTemplate(a.n)
		return true
	case "tracer-record":
		d.tracerOpenReplay(a.a)
		return true
	}
	return false
}

// tracerSelectTarget 选中目标行。
func (d *nativeWindow) tracerSelectTarget(assetID string, index int) {
	s := &d.app.tracer
	s.oci.clearSelection()
	s.hostSel = index
	d.invalidate()
}

// tracerSaveSnapshot 保存当前事件为 JSON 快照。
func (d *nativeWindow) tracerSaveSnapshot() {
	d.tracerSaveSnapshotWithOptions(tracer.ExportOptions{})
}

func (d *nativeWindow) tracerSaveSnapshotWithOptions(opts tracer.ExportOptions) {
	sess := d.app.tracer.activeSession()
	if sess == nil {
		return
	}
	events := sess.ring.Snapshot()
	if sess.status == tracerReplay {
		events = sess.replay
	}
	if len(events) == 0 {
		d.setToast("当前没有可保存的事件")
		return
	}
	meta := tracer.SnapshotMeta{
		Name: sess.connName, Engine: sess.engine, Mode: sess.mode,
		Host: sess.host + ":" + sess.port, Database: sess.database,
		Filter: d.app.tracer.filter,
	}
	path, err := tracer.SaveSnapshotWithOptions(d.tracerSnapshotDirOrDefault(), meta, events, opts)
	if err != nil {
		d.setToast("保存快照失败：" + err.Error())
		return
	}
	d.tracerReloadRecords()
	if opts.RedactSQL {
		d.setToast("已脱敏导出快照：" + path)
	} else {
		d.setToast("已保存快照：" + path)
	}
	d.invalidate()
}

// tracerExportCSV 导出当前（含筛选后）事件为 UTF-8 BOM CSV。
func (d *nativeWindow) tracerExportCSV() {
	d.tracerExportCSVWithOptions(tracer.ExportOptions{})
}

func (d *nativeWindow) tracerExportCSVWithOptions(opts tracer.ExportOptions) {
	sess := d.app.tracer.activeSession()
	if sess == nil {
		return
	}
	events := d.tracerVisibleEvents()
	if len(events) == 0 {
		d.setToast("没有可导出的事件")
		return
	}
	title, name := "导出追踪事件", sess.connName+"-trace.csv"
	if opts.RedactSQL {
		title, name = "导出脱敏追踪事件", sess.connName+"-trace-redacted.csv"
	}
	path := d.saveFileDialog(title, name)
	if path == "" {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		d.setToast("无法创建文件：" + err.Error())
		return
	}
	defer f.Close()
	if err := tracer.WriteCSVWithOptions(f, events, opts); err != nil {
		d.setToast("导出失败：" + err.Error())
		return
	}
	if opts.RedactSQL {
		d.setToast("已脱敏导出 " + itoa(len(events)) + " 条事件到 " + path)
	} else {
		d.setToast("已导出 " + itoa(len(events)) + " 条事件到 " + path)
	}
}

// tracerCopySQL 复制选中事件的 SQL 到剪贴板。
func (d *nativeWindow) tracerCopySQL() {
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok {
		d.setToast("请先选择一条事件")
		return
	}
	if clipboardWriter(d.hwnd, ev.SQL) {
		d.setToast("已复制 SQL")
	}
}

// tracerCopySQLWithParams 复制把绑定占位符展开为 Oracle 字面量后的 SQL。
func (d *nativeWindow) tracerCopySQLWithParams() {
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok {
		d.setToast("请先选择一条事件")
		return
	}
	sql := ev.SQL
	toast := "该事件没有绑定参数，已复制 SQL"
	if len(ev.Params) > 0 {
		sql = tracerFormatSQLWithParams(ev)
		toast = "已复制带参 SQL"
	}
	if clipboardWriter(d.hwnd, sql) {
		d.setToast(toast)
	}
}

func tracerFormatSQLWithParams(ev tracer.TraceEvent) string {
	if ev.Engine == tracer.EngineMSSQL {
		return tracer.FormatMSSQLWithParams(ev.SQL, ev.Params)
	}
	return tracer.FormatSQLWithParams(ev.SQL, ev.Params)
}

// tracerToggleSQLPreview 在 SQL 详情中切换原始 SQL 与带参预览。
func (d *nativeWindow) tracerToggleSQLPreview() {
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok {
		d.setToast("请先选择一条事件")
		return
	}
	if len(ev.Params) == 0 {
		d.setToast("该事件没有绑定参数")
		return
	}
	s := &d.app.tracer
	s.sqlPreview = !s.sqlPreview
	s.view.sql.Pos = 0
	d.invalidate()
}

// tracerOracleFetchSQLNow 手动立即补取截断/缺失的 Oracle SQL 正文。
func (d *nativeWindow) tracerOracleFetchSQLNow(sqlID string) {
	s := &d.app.tracer
	sess := s.activeSession()
	if sess == nil || sess.engine != tracer.EngineOracle || strings.TrimSpace(sqlID) == "" {
		return
	}
	eng, ok := sess.impl.(*tracer.OracleEngine)
	if !ok || eng == nil {
		d.setToast("当前没有可用的 Oracle 追踪引擎")
		return
	}
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok || ev.SQLID != sqlID {
		ev = tracer.TraceEvent{SQLID: sqlID}
		for _, e := range d.tracerVisibleEvents() {
			if e.SQLID == sqlID {
				ev = e
				break
			}
		}
	}
	run := sess.runCtx
	if run == nil || run.Err() != nil || d.app.tracer.activeSession() != sess {
		return
	}
	ctx := run
	prefix := itoa64(sess.started.UnixNano()) + "/"
	if i := strings.LastIndex(ev.ID, "/"); i >= 0 {
		prefix = ev.ID[:i+1]
	}
	child, inst := ev.ChildNumber, ev.InstanceID
	go func() {
		text, err := eng.FetchSQLTextNow(ctx, sqlID, child, inst)
		d.postToUI(func() {
			if sess.runCtx != run || sess.impl != eng || ctx.Err() != nil || d.app.tracer.activeSession() != sess {
				return
			}
			if err != nil || text == "" {
				d.setToast("补取失败：该游标可能已老化出共享池或权限不足")
				d.invalidate()
				return
			}
			sess.ring.FillOracleText(prefix, map[string]string{sqlID: text})
			d.app.tracer.viewCache = nil
			d.setToast("已补取完整 SQL")
			d.invalidate()
		})
	}()
}

// tracerFormatSQL 复用 SQL 模块的格式化函数美化 SQL。
func (d *nativeWindow) tracerFormatSQL() {
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if !ok {
		d.setToast("请先选择一条事件")
		return
	}
	dialect := sqltext.FormatOracle
	if ev.Engine == tracer.EngineMSSQL {
		dialect = sqltext.FormatSQLServer
	}
	formatted, ferr := sqltext.FormatSQLRange(ev.SQL, 0, len([]rune(ev.SQL)), dialect)
	if ferr != nil {
		formatted = ev.SQL
	}
	if formatted == ev.SQL || strings.TrimSpace(formatted) == "" {
		d.setToast("SQL 已足够整洁，无需格式化")
		return
	}
	// 直接回写到事件（保持表格摘要不变，详情页展示格式化结果）。
	events := d.tracerVisibleEvents()
	if d.app.tracer.selected >= 0 && d.app.tracer.selected < len(events) {
		sess := d.app.tracer.activeSession()
		if sess != nil {
			if sess.status == tracerReplay {
				for i := range sess.replay {
					if sess.replay[i].ID == ev.ID {
						d.app.tracer.viewCache = nil
						sess.replay[i].SQL = formatted
						break
					}
				}
				d.setToast("已格式化")
				d.invalidate()
				return
			}
			snap := sess.ring.Snapshot()
			for i := range snap {
				if snap[i].ID == ev.ID {
					snap[i].SQL = formatted
				}
			}
			d.app.tracer.viewCache = nil
			sess.ring.Clear()
			sess.ring.Append(snap...)
		}
	}
	d.setToast("已格式化")
	d.invalidate()
}

// tracerOpenInSQLEditor 一键切到 SQL 模块并新建查询标签，绑定连接并填入 SQL。
func (d *nativeWindow) tracerOpenInSQLEditor() {
	sess := d.app.tracer.activeSession()
	ev, ok := d.tracerSelectedEvent(d.tracerVisibleEvents())
	if sess == nil || !ok {
		d.setToast("请先选择一条事件")
		return
	}
	// 带参数事件优先直接带入展开后的可执行 SQL，而不是把绑定值只放在注释里。
	body := ev.SQL
	if len(ev.Params) > 0 {
		body = tracerFormatSQLWithParams(ev)
	}
	d.switchModule(moduleSQL)
	// 绑定连接上下文：新建查询标签并写入 SQL。
	if d.app.assets != nil {
		for i := range d.app.assets {
			if d.app.assets[i].id == sess.assetID {
				d.app.assets[i].kind = moduleSQL
			}
		}
	}
	d.newQueryTab()
	if s := d.app.currentSession(); s != nil {
		s.assetID = sess.assetID
		if sess.database != "" {
			s.queryDatabase = sess.database
		}
		s.text = body
		s.cursor = len([]rune(body))
	}
	d.setToast("已在 SQL 编辑器中打开该语句")
	d.invalidate()
}

// tracerOpenExplain 切至 SQL 模块并对该语句查看执行计划。
func (d *nativeWindow) tracerOpenExplain() {
	if sess := d.app.tracer.activeSession(); sess != nil && sess.engine == tracer.EngineOracle {
		if isTracerNetMode(sess.mode) {
			d.setToast("网络追踪模式不支持服务端执行计划，请改用本机 OCI 或数据库会话模式")
			return
		}
		d.oracleReadDiagnostic(sess, false)
		return
	}
	d.tracerOpenInSQLEditor()
	d.setToast("已在 SQL 编辑器打开；按 Ctrl+E 或点击「执行计划」查看计划")
}

// tracerMaxConcurrentPerTarget caps parallel active traces for one target.
const tracerMaxConcurrentPerTarget = 2

// tracerApplyTemplate 双击模板：复用空闲标签（优先）或新建标签并启动追踪，
// 同一目标最多保留 tracerMaxConcurrentPerTarget 个并发活跃标签。
func (d *nativeWindow) tracerApplyTemplate(index int) {
	s := &d.app.tracer
	if index < 0 || index >= len(s.templates) {
		return
	}
	tpl := s.templates[index]
	targets := d.tracerFilteredTargets()
	if len(targets) == 0 {
		d.setToast("没有可追踪的连接，请先在 SQL 模块新建 SQL Server / Oracle 连接")
		return
	}
	target := targets[max(0, min(s.hostSel, len(targets)-1))]
	reuseIdx, activeIdx, activeCount := -1, -1, 0
	for i, sess := range s.sessions {
		if sess == nil || sess.assetID != target.assetID || sess.status == tracerReplay {
			continue
		}
		switch sess.status {
		case tracerIdle, tracerStopped, tracerFailed:
			// Keep scoped tabs and previously captured events available for inspection.
			if reuseIdx < 0 && sess.machine == nil && sess.client.pid == 0 && sess.netCfg == nil &&
				sess.apiWindow == (apiTimeWindow{}) && sess.engine == target.engine && sess.eventCount() == 0 &&
				(sess.alternateOracleRing == nil || sess.alternateOracleRing.Len() == 0) {
				reuseIdx = i
			}
		case tracerRecording, tracerStarting, tracerPaused:
			activeCount++
			if activeIdx < 0 {
				activeIdx = i
			}
		}
	}
	if activeCount >= tracerMaxConcurrentPerTarget {
		if activeIdx >= 0 {
			d.tracerActivateSession(activeIdx)
			s.selected = 0
		}
		d.setToast("该目标已有 " + itoa(tracerMaxConcurrentPerTarget) + " 个并行追踪标签，已切换到现有标签")
		d.invalidate()
		return
	}
	var tab *tracerSession
	if reuseIdx >= 0 {
		d.tracerActivateSession(reuseIdx)
		tab = s.sessions[reuseIdx]
		tracerReleaseSession(tab)
		tab.alternateOracleRing = nil
		tab.rate, tab.lastLen, tab.lastTick = 0, 0, time.Time{}
		tab.lastErr, tab.notice, tab.tracePath = "", "", ""
		s.viewCache = nil
		tab.mode = tracer.Modes(tab.engine)[0]
	} else {
		tab = d.tracerOpenTab(target.assetID, tpl.Filter, false)
	}
	if tab == nil {
		return
	}
	s.view.selectedID = ""
	s.selected, s.scroll = -1, 0
	s.follow = true
	if target.engine == tracer.EngineOracle && (tpl.Filter.ClientIP != "" || tpl.Filter.ClientHost != "") {
		s.machine = currentOracleMachine()
	}
	tab.filter = tpl.Filter
	s.filter = tpl.Filter
	s.advancedDraft = tpl.Filter
	if tab.engine == tracer.EngineOracle && tpl.Filter.LocksOnly {
		tab.mode = tracer.ModeSessionV
	}
	d.tracerStart(tab)
	d.setToast("已按模板「" + tpl.Name + "」启动追踪")
}

// tracerOpenReplay 打开历史快照进行离线回放（不建立真实连接）；同一路径复用已有回放标签。
func (d *nativeWindow) tracerOpenReplay(path string) {
	s := &d.app.tracer
	cleanPath := filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil {
		d.setToast("无法打开快照：" + err.Error())
		return
	}
	replace := -1
	for i, sess := range s.sessions {
		if sess != nil && sess.status == tracerReplay && sess.replayPath != "" && filepath.Clean(sess.replayPath) == cleanPath {
			old := sess.replayFile
			if old == nil || !os.SameFile(info, old) || info.Size() != old.Size() || !info.ModTime().Equal(old.ModTime()) {
				replace = i
				break
			}
			s.enabled = true
			d.tracerActivateSession(i)
			s.viewCache = nil
			s.selected, s.follow = 0, true
			d.setToast("已切换到回放标签")
			d.invalidate()
			return
		}
	}
	snap, err := tracer.LoadSnapshot(path)
	if err != nil {
		d.setToast("无法打开快照：" + err.Error())
		return
	}
	s.enabled = true
	sess := &tracerSession{
		id: s.nextID, assetID: "", connName: snap.Meta.Name, engine: snap.Meta.Engine,
		mode: snap.Meta.Mode, status: tracerReplay, host: snap.Meta.Host,
		database: snap.Meta.Database, filter: snap.Meta.Filter,
		ring: nil, replay: snap.Events, replayPath: cleanPath, replayFile: info,
	}
	if sess.connName == "" {
		sess.connName = "回放"
	}
	sess.connName = "回放 · " + sess.connName
	s.nextID++
	if replace >= 0 {
		tracerReleaseSession(s.sessions[replace])
		s.sessions[replace] = sess
	} else {
		replace = len(s.sessions)
		s.sessions = append(s.sessions, sess)
	}
	d.tracerActivateSession(replace)
	s.viewCache = nil
	s.selected, s.follow = 0, true
	d.setToast("已载入快照，共 " + itoa(len(snap.Events)) + " 条事件")
	d.invalidate()
}

// tracerDeleteRecord 弹出确认框后删除快照并关闭对应回放标签。
func (d *nativeWindow) tracerDeleteRecord(path string) {
	name := "该快照"
	for _, rec := range d.app.tracer.records {
		if rec.Path == path && rec.Name != "" {
			name = rec.Name
			break
		}
	}
	d.showConfirmWith("删除快照", "确认删除快照「"+name+"」？删除后不可恢复。", "删除", func() {
		d.tracerDeleteRecordConfirmed(path)
	})
}

func (d *nativeWindow) tracerDeleteRecordConfirmed(path string) {
	if err := tracer.DeleteSnapshot(path); err != nil {
		d.setToast("删除快照失败：" + err.Error())
		return
	}
	s := &d.app.tracer
	clean := filepath.Clean(path)
	var oldActive *tracerSession
	if s.active >= 0 && s.active < len(s.sessions) {
		oldActive = s.sessions[s.active]
	}
	kept := s.sessions[:0]
	var totalDropped uint64
	closed := 0
	for _, sess := range s.sessions {
		if sess != nil && sess.status == tracerReplay && sess.replayPath != "" && filepath.Clean(sess.replayPath) == clean {
			totalDropped += traceDropSize(sess)
			closed++
			tracerReleaseSession(sess)
			continue
		}
		kept = append(kept, sess)
	}
	clear(s.sessions[len(kept):])
	s.sessions = kept
	s.viewCache = nil
	s.active = -1
	if oldActive != nil {
		for i, sess := range s.sessions {
			if sess == oldActive {
				s.active = i
				break
			}
		}
	}
	if s.active < 0 && len(s.sessions) > 0 {
		s.active = min(s.activeIndexOr(len(s.sessions)-1), len(s.sessions)-1)
	}
	if len(s.sessions) == 0 {
		s.active = -1
	}
	d.tracerSyncActiveFilter()
	s.selected = 0
	if closed > 0 {
		d.memoryDropped(totalDropped, true)
	}
	d.tracerReloadRecords()
	d.setToast("已删除快照")
	d.invalidate()
}

func (s *tracerState) activeIndexOr(fallback int) int {
	if s.active >= 0 && s.active < len(s.sessions) {
		return s.active
	}
	return fallback
}

// tracerSortBy 点击表头排序。
func (d *nativeWindow) tracerSortBy(key string) {
	s := &d.app.tracer
	if !tracerSortableKey(key) {
		return
	}
	switch key {
	case "time":
		if s.sortCol == 0 {
			if s.sortDir == 0 {
				s.sortDir = 1
			}
			s.sortDir = -s.sortDir
		} else {
			s.sortCol, s.sortDir = 0, 1
		}
		s.sortKey = "time"
	case "dur":
		if s.sortCol == 1 {
			s.sortDir = -s.sortDir
		} else {
			s.sortCol, s.sortDir = 1, -1
		}
		s.sortKey = "dur"
	default:
		if s.sortKey == key && s.sortCol == tracerSortColForKey(key) {
			s.sortDir = -s.sortDir
		} else {
			s.sortKey, s.sortCol, s.sortDir = key, tracerSortColForKey(key), -1
		}
	}
	s.follow = false
	d.tracerFilterChanged()
}

func (d *nativeWindow) tracerTopSortBy(key string) {
	if !tracerTopSortableKey(key) {
		return
	}
	s := &d.app.tracer
	cur, _ := tracerTopSortState(s)
	if cur == key {
		s.topSortDesc = !s.topSortDesc
	} else {
		s.topSortKey, s.topSortDesc = key, true
	}
	s.view.topBar.Pos = 0
	d.invalidate()
}

// openTracerContextMenu 使用右键事件坐标，键盘和行末入口共享菜单。
func (d *nativeWindow) openTracerContextMenu(x, y int32) bool {
	if d.app.module != moduleTrace || !d.app.tracer.enabled || d.modal.open || d.confirm.open {
		return false
	}
	if d.app.tracer.sidebarTab == 2 {
		h, ok := d.hits.at(x, y)
		if !ok || h.action.kind != "tracer-record" || h.action.a == "" {
			return false
		}
		path := h.action.a
		items := []explorerMenuEntry{
			{label: "打开回放", kind: "open"},
			{label: "删除快照", kind: "delete", danger: true},
		}
		pt := wapi.POINT{X: x, Y: y}
		if d.hwnd != 0 {
			wapi.ClientToScreen(d.hwnd, &pt)
		}
		d.openTitledContextMenu("快照", items, pt.X, pt.Y, func(kind string) {
			switch kind {
			case "open":
				d.tracerOpenReplay(path)
			case "delete":
				d.tracerDeleteRecord(path)
			}
		})
		return true
	}
	if d.app.tracer.sidebarTab != 0 {
		return false
	}
	h, ok := d.hits.at(x, y)
	if !ok {
		return false
	}
	if h.action.kind == "tracer-top-row" {
		top := d.tracerTopSQLSorted()
		if h.action.n < 0 || h.action.n >= len(top) {
			return false
		}
		d.openTracerTopSQLMenu(top[h.action.n], x, y)
		return true
	}
	if h.action.kind == "tracer-client" {
		st := &d.app.tracer
		if h.action.a == "self" || h.action.n < 0 || h.action.n >= len(st.oci.rows) ||
			st.oci.rows[h.action.n].label() != h.action.a {
			return false
		}
		st.oci.selected = st.oci.rows[h.action.n]
		st.oci.self = false
		d.invalidate()
		d.openTracerClientMenu(st.oci.selected, x, y)
		return true
	}
	if h.action.kind == "tracer-net-entry" {
		d.openTracerNetContextMenu(h.action, x, y)
		return true
	}
	if h.action.kind != "tracer-target" && h.action.kind != "tracer-target-menu" {
		return false
	}
	d.openTracerTargetMenu(h.action, x, y)
	return true
}

func (d *nativeWindow) openTracerTopSQLMenu(row tracer.TopSQL, x, y int32) {
	items := []explorerMenuEntry{
		{label: "在 SQL 编辑器中打开", kind: "open-sql"},
		{label: "复制示例 SQL", kind: "copy-sql"},
		{label: "按此指纹筛选", kind: "filter-fp"},
	}
	pt := wapi.POINT{X: x, Y: y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openTitledContextMenu("Top SQL", items, pt.X, pt.Y, func(choice string) {
		switch choice {
		case "open-sql":
			d.tracerSelectTopSQLRow(row)
			d.tracerDispatch(act("tracer-open-sql", "", 0))
		case "copy-sql":
			if clipboardWriter(d.hwnd, row.Sample) {
				d.setToast("已复制示例 SQL")
			}
		case "filter-fp":
			s := &d.app.tracer
			s.filter.Fingerprint = row.Fingerprint
			s.filter.SQLID = ""
			s.viewCache = nil
			s.follow = false
			d.setToast("已按此指纹筛选")
			d.invalidate()
		}
	})
}

func (d *nativeWindow) openTracerTargetMenu(a action, x, y int32) {
	assetID := a.a
	target, ok := d.tracerTargetByID(assetID)
	if !ok {
		return
	}
	s := &d.app.tracer
	d.tracerSelectTarget(assetID, a.n)
	running := len(s.sessionsOf(assetID)) > 0
	items := []explorerMenuEntry{
		sshMenuSection("追踪"),
		{label: "▶ 立即开始追踪", kind: "connect", shortcut: "Enter", icon: menuIconPlay},
		{label: "▶ 新建并行追踪标签", kind: "parallel", icon: menuIconPlus},
		{label: "⚙ 配置过滤后启动…", kind: "config", icon: menuIconEdit},
	}
	if running {
		items = append(items,
			explorerMenuEntry{label: "⏸ 暂停 / ■ 停止当前追踪", kind: "stop", icon: menuIconRefresh})
	} else {
		items = append(items, explorerMenuEntry{label: "⏸ 暂停 / ■ 停止当前追踪", kind: "stop",
			icon: menuIconRefresh, disabled: true})
	}
	if target.engine == tracer.EngineOracle {
		items = append(items, explorerMenuEntry{label: "▶ 启动 TNS 代理追踪…", kind: "tnsproxy", icon: menuIconPlay})
	}
	items = append(items,
		explorerMenuEntry{sep: true},
		sshMenuSection("联动"),
		explorerMenuEntry{label: "✎ 编辑数据库连接…", kind: "edit", icon: menuIconEdit},
		explorerMenuEntry{label: "↗ 跳转至 SQL 对象浏览器", kind: "explorer", icon: menuIconFolder},
	)
	header := target.name + " · " + target.engine.Label()
	pt := wapi.POINT{X: x, Y: y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openTitledContextMenu(header, items, pt.X, pt.Y, func(choice string) {
		switch choice {
		case "connect":
			d.tracerOpenTab(assetID, s.filter, true)
		case "parallel":
			d.tracerOpenTab(assetID, s.filter, true)
			d.setToast("已新建并行追踪标签")
		case "config":
			d.tracerDispatch(act("tracer-config-start", assetID, a.n))
		case "stop":
			for _, sess := range s.sessionsOf(assetID) {
				d.tracerStop(sess)
			}
		case "tnsproxy":
			d.openTracerNetConfig("proxy", assetID)
		case "edit":
			d.dispatch(act("tracer-edit-asset", assetID, 0))
		case "explorer":
			d.dispatch(act("tracer-goto-explorer", assetID, 0))
		}
	})
}

// tracerMenuAnchor 返回右键菜单的屏幕锚点。
func (d *nativeWindow) tracerMenuAnchor() (int32, int32) {
	pt := wapi.POINT{X: d.windowHover.x, Y: d.windowHover.y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	return pt.X, pt.Y
}

// openTracerModeMenu 打开采集模式下拉。
func (d *nativeWindow) openTracerModeMenu() {
	sess := d.app.tracer.activeSession()
	if sess == nil || sess.status == tracerReplay || sess.machine != nil || sess.mode == tracer.ModeLocalOracle || sess.mode == tracer.ModeLocalOCI {
		return
	}
	if isTracerNetMode(sess.mode) {
		return
	}
	if sess.status == tracerRecording || sess.status == tracerStarting {
		d.setToast("录制中不可切换采集模式，请先停止")
		return
	}
	items := make([]toolPopupItem, 0, 2)
	for _, m := range tracer.Modes(sess.engine) {
		items = append(items, toolPopupItem{title: tracer.ModeLabel(sess.engine, m), value: string(m)})
	}
	d.openTracerPopup("tracer-mode", items)
}

// tracerFilterDesc 生成过滤条件的中文摘要（模板描述用）。
func tracerFilterDesc(f tracer.FilterSpec) string {
	parts := make([]string, 0, 4)
	if f.ClientHost != "" {
		parts = append(parts, "主机 "+f.ClientHost)
	}
	if f.ClientIP != "" {
		parts = append(parts, "IP "+f.ClientIP)
	}
	if f.MinDurationMS > 0 {
		parts = append(parts, "≥"+itoa64(int64(f.MinDurationMS))+"ms")
	}
	if f.SlowOnly {
		parts = append(parts, "仅慢查询")
	}
	if f.ErrorOnly {
		parts = append(parts, "仅异常")
	}
	if f.Keyword != "" {
		parts = append(parts, "关键字 "+f.Keyword)
	}
	if len(parts) == 0 {
		return "捕获全部事件"
	}
	return strings.Join(parts, " · ")
}

// tracerPollOnceForTest 同步跑一次轮询（测试用，不启动后台协程）。
func (d *nativeWindow) tracerPollOnceForTest(sess *tracerSession) int {
	if sess == nil || sess.impl == nil {
		return 0
	}
	events, err := sess.impl.Poll(context.Background())
	if err != nil {
		sess.lastErr = err.Error()
		return 0
	}
	sess.ring.Append(events...)
	return len(events)
}

// tracerSessionForTest 创建不连真实数据库的测试会话（注入假引擎）。
func (d *nativeWindow) tracerSessionForTest(engine tracer.Engine, impl tracerSessionEngine) *tracerSession {
	s := &d.app.tracer
	s.enabled = true
	sess := &tracerSession{
		id: s.nextID, connName: string(engine) + "-test", engine: engine,
		mode: tracer.Modes(engine)[0], status: tracerRecording,
		ring: tracer.NewRing(4096), impl: impl, started: time.Now(),
	}
	s.nextID++
	s.sessions = append(s.sessions, sess)
	s.active = len(s.sessions) - 1
	return sess
}

// openTracerPopup 用既有右键菜单底座弹出「下拉」，复用分组菜单的绘制与命中。
func (d *nativeWindow) openTracerPopup(kind string, items []toolPopupItem) {
	r := d.app.tracer.thresholdAnchor
	if r.Right <= r.Left {
		x, y := d.tracerMenuAnchor()
		d.openTitledContextMenu("", tracerPopupEntries(items), x, y, func(choice string) {
			d.tracerPopupChoose(kind, choice)
		})
		return
	}
	pt := wapi.POINT{X: r.Left, Y: r.Bottom}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openTitledContextMenu("", tracerPopupEntries(items), pt.X, pt.Y, func(choice string) {
		d.tracerPopupChoose(kind, choice)
	})
}

// tracerPopupEntries 把 toolPopupItem 转成菜单项。
func tracerPopupEntries(items []toolPopupItem) []explorerMenuEntry {
	out := make([]explorerMenuEntry, 0, len(items))
	for _, it := range items {
		out = append(out, explorerMenuEntry{label: it.title, kind: it.value})
	}
	return out
}

// tracerPopupChoose 处理下拉选择。
func (d *nativeWindow) tracerPopupChoose(kind, value string) {
	switch kind {
	case "tracer-mode":
		d.tracerDispatch(act("tracer-mode-set", value, 0))
	case "tracer-threshold":
		d.tracerSetMinDuration(float64(atoiSafe(value)))
	}
}

// tracerShortcut 处理追踪模块快捷键；返回是否已消费。
func (d *nativeWindow) tracerShortcut(vk uintptr, ctrl, shift bool) bool {
	if shift || d.modal.open || d.confirm.open {
		return false
	}
	switch {
	case vk == 0x74: // F5
		sess := d.app.tracer.activeSession()
		if sess == nil {
			return d.tracerDispatch(act("tracer-start", "", 0))
		}
		if sess.status == tracerRecording {
			return d.tracerDispatch(act("tracer-pause", "", 0))
		}
		if sess.status == tracerPaused {
			return d.tracerDispatch(act("tracer-resume", "", 0))
		}
		return d.tracerDispatch(act("tracer-start", "", 0))
	case ctrl && (vk == 'L'):
		return d.tracerDispatch(act("tracer-clear", "", 0))
	case ctrl && (vk == 'E'):
		return d.tracerDispatch(act("tracer-open-sql", "", 0))
	case ctrl && (vk == 'B'):
		d.toggleSSHSidebar()
		return true
	}
	return false
}

func (s *tracerState) resetTargetSelection() {
	s.oci.clearSelection()
	s.hostSel, s.targetOffset, s.targetWheel = 0, 0, 0
}

// tracerSelectTopSQLRow 在当前可见事件中定位匹配该指纹的最新事件，同步
// 选中并滚动主事件表使其可见（看 Top SQL → 立即看明细和绑定参数）。
func (d *nativeWindow) tracerSelectTopSQLRow(row tracer.TopSQL) {
	s := &d.app.tracer
	s.detailTab = 0
	events := d.tracerVisibleEvents()
	pick := -1
	for i := range events {
		if tracer.Fingerprint(events[i]) != row.Fingerprint {
			continue
		}
		if pick < 0 || !events[i].At.Before(events[pick].At) {
			pick = i
		}
	}
	if pick < 0 && row.Sample != "" {
		for i := range events {
			if events[i].SQL == row.Sample {
				pick = i
				break
			}
		}
	}
	if pick >= 0 {
		s.selected = pick
		s.follow = false
		s.view.selectedID = ""
		s.view.sql.Pos = 0
		visible := int(s.view.vbar.Viewport)
		if visible > 0 {
			if pick < s.scroll {
				s.scroll = pick
			} else if pick >= s.scroll+visible {
				s.scroll = pick - visible + 1
			}
		} else if pick < s.scroll || pick > s.scroll+8 {
			s.scroll = max(0, pick-3)
		}
		d.autoOracleBindings()
	} else {
		d.setToast("未在当前可见事件中找到该 SQL 的明细")
	}
	d.invalidate()
}
