package main

// D07–D19 · 业务操作：运行/停止查询、CSV 导出、API 发送、SSH 会话、SFTP 下载、
// 连接弹窗，以及各类模拟控件循环（方法/筛选/门槛）。运行事件按 sessionID+runID
// 归属，忽略过期或无主的迟到事件。

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"
	"golang.org/x/sys/windows"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/export"

	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

var (
	// GetKeyState reads the UI thread's message-queue keyboard state. 使用
	// GetAsyncKeyState 会把真实桌面残留的 Ctrl/Shift 带入合成消息测试，导致
	// Enter 被误判为 Ctrl+Enter。GetKeyState 与窗口消息同源，行为更稳定。
	getKeyState  = windows.NewLazySystemDLL("user32.dll").NewProc("GetKeyState")
	vkControlKey = 0x11
	vkShiftKey   = 0x10
)

func keyDownAsync(vk uintptr) bool {
	state, _, _ := getKeyState.Call(vk)
	return state&0x8000 != 0
}

// 测试注入：非空时覆盖实际按键状态（生产环境为 nil）。
var ctrlDownOverride, shiftDownOverride *bool

func ctrlDown() bool {
	if ctrlDownOverride != nil {
		return *ctrlDownOverride
	}
	return keyDownAsync(uintptr(vkControlKey))
}

func shiftDown() bool {
	if shiftDownOverride != nil {
		return *shiftDownOverride
	}
	return keyDownAsync(uintptr(vkShiftKey))
}

func (d *nativeWindow) executionDialect(s *session) string {
	if s == nil {
		return string(core.DriverPostgres)
	}
	switch d.explorerDriver(s.assetID) {
	case core.DriverMSSQL:
		return string(core.DriverMSSQL)
	case core.DriverMySQL:
		return string(core.DriverMySQL)
	case core.DriverOracle:
		return string(core.DriverOracle)
	}
	return string(core.DriverPostgres)
}

// runCurrent 运行当前会话的选中/整段 SQL。
func (d *nativeWindow) runCurrent() {
	d.dismissSQLCompletion()
	s := d.app.currentSession()
	if s == nil {
		return
	}
	d.finishGridCellInput(true)
	if edit := s.gridEdit; edit != nil && (edit.committing || len(edit.changes) > 0) {
		d.setToast("请先提交或放弃表格修改，再执行新的查询")
		return
	}
	if s.definitionReadOnly {
		d.setToast("定义为只读查看，可另开草稿编辑")
		return
	}
	// 每标签独立运行态：同一标签最多一条查询，其它标签可并行只读查询。
	if s.running || s.status == statusRunning || s.status == statusConnecting || s.status == statusCanceling {
		d.setToast("当前标签已有查询在运行，请先等待或停止。")
		d.invalidate()
		return
	}
	if s.assetID == "" {
		d.setToast("请先选择执行目标连接。")
		d.invalidate()
		return
	}
	if d.connPicker.open {
		d.connPickerClose()
	}
	sqlText := s.text
	start, end := s.cursor, s.cursor
	var pane *editor.Pane
	if p, ok := d.panes[s.id]; ok && p != nil {
		pane = p
		s.text = pane.GetText()
		sqlText = s.text
		start, end = pane.Selection()
		// A find match provides a cursor position without consuming the temporary highlight.
		if d.findHighlightPane() == pane {
			start = end
		}
	}
	if s.objectSource != nil {
		d.applyObjectSource(s, sqlText)
		return
	}
	if s.procedureSource != nil {
		d.applyProcedureSource(s, sqlText)
		return
	}
	hadFullSelection := pane != nil && start == 0 && end == len(sqlText)
	dialect := d.executionDialect(s)
	var statement sqltext.Statement
	var ok bool
	if start >= 0 && start < end && end <= len(sqlText) {
		statements := sqltext.SplitSQLStatements(sqlText[start:end], dialect)
		switch len(statements) {
		case 0:
		case 1:
			// The selection is an independent script. Keep its byte offsets
			// relative to the document for the execution highlight.
			statement, ok = statements[0], true
			statement.Start += start
			statement.End += start
		default:
			if dialect == "mssql" || dialect == "oracle" {
				formatDialect := sqltext.FormatSQLServer
				if dialect == "oracle" {
					formatDialect = sqltext.FormatOracle
				}
				for _, st := range statements {
					if _, isEdit, _ := sqltext.ParseEditSelect(st.Text, formatDialect); isEdit {
						d.setToast("请单独执行含 FOR UPDATE 的编辑查询")
						return
					}
				}
			}
			if pane != nil {
				pane.SetSelection(start, end)
			}
			d.beginScriptBatchStrict(s, sqltext.StatementTexts(statements), sqlText, true, "多语句")
			return
		}
	} else {
		statement, ok = sqltext.LocateSQLStatement(sqlText, start, dialect)
	}
	if !ok {
		d.setToast("SQL 为空，无法运行。")
		d.invalidate()
		return
	}
	sqlText = statement.Text
	if d.beginGridEditQuery(s, sqlText) {
		return
	}
	if !d.allowWriteSQL(s, sqlText, dialect) {
		return
	}
	if pane != nil {
		if hadFullSelection {
			// 全选执行后立即收拢选区，避免整篇代码被强调色块覆盖。
			pane.SetSelection(statement.End, statement.End)
			s.cursor = statement.End
		}
		pane.SetExecutionRange(statement.Start, statement.End)
	}
	d.beginSQLHistory(s, sqlText)
	if d.live != nil {
		if !d.submitLiveQuery(s, sqlText) {
			s.runSQL, s.runStartedAt = "", time.Time{}
		}
		return
	}
	mode := runSuccess
	if containsFold(sqlText, "empty") {
		mode = runEmpty
	} else if containsFold(sqlText, "fail") {
		mode = runFail
	} else if containsFold(sqlText, "slow") {
		mode = runSlow
	} else if containsFold(sqlText, "timeout") {
		mode = runTimeout
	}
	sessionID := s.id
	s.status = statusConnecting
	s.running = true
	d.app.runningSession = sessionID
	req := runRequest{sessionID: sessionID, assetID: s.assetID, sql: sqlText, mode: mode}
	svc := d.runService()
	if svc == nil {
		s.running = false
		s.status = statusIdle
		d.setToast("执行服务未就绪")
		return
	}
	runID := svc.Submit(context.Background(), req, func(e runEvent) {
		d.onRunEvent(e)
	})
	s.runID = runID
	s.view.resultTab = resultTabResults
	d.revealResultPane(s)
	d.invalidate()
}

func containsFold(s, sub string) bool {
	return len(sub) == 0 || indexFold(s, sub) >= 0
}
func indexFold(s, sub string) int {
	ls, lsub := len(s), len(sub)
	for i := 0; i+ls >= lsub && i <= ls-lsub; i++ {
		if equalFoldAt(s, i, sub) {
			return i
		}
	}
	return -1
}
func equalFoldAt(s string, at int, sub string) bool {
	for j := 0; j < len(sub); j++ {
		a, b := s[at+j], sub[j]
		if a >= 'A' && a <= 'Z' {
			a += 32
		}
		if b >= 'A' && b <= 'Z' {
			b += 32
		}
		if a != b {
			return false
		}
	}
	return true
}

// onRunEvent 在 UI 线程消费执行事件，按 sessionID+runID 归属。
func (d *nativeWindow) clearExecutionRange(s *session) {
	if s == nil {
		return
	}
	if pane := d.panes[s.id]; pane != nil {
		pane.ClearExecutionRange()
	}
}

func (d *nativeWindow) onRunEvent(e runEvent) {
	var s *session
	index := -1
	for i, sess := range d.app.sessions {
		if sess.id == e.sessionID {
			s = sess
			index = i
			break
		}
	}
	if s == nil {
		return // 会话已关闭
	}
	if !lateEventBelongsTo(e.sessionID, e.runID, s.id, s.runID) {
		return // 迟到的旧事件
	}
	if e.kind == evtResult {
		d.finishSQLHistory(s, e)
	}
	switch e.kind {
	case evtStatus:
		if s.status == statusCanceling {
			return
		}
		s.status = e.status
		s.diagnostic = e.diagnostic
		switch e.status {
		case statusDone, statusFailed, statusCanceled, statusTimeout:
			d.clearExecutionRange(s)
		}
	case evtResult:
		d.clearExecutionRange(s)
		if d.gridDragBar != nil && d.gridDragSessionID == s.id {
			d.endGridDrag()
			d.gridScrollbarLeaveHover()
		}
		// 结果快照被替换：该会话上发起中的框选手势立即结束。
		d.cancelGridSelectionForSession(s.id)
		if d.app.currentSession() == s {
			d.closeContextMenu()
		}
		isPlan := s.planRunID != "" && s.planRunID == e.runID
		if isPlan {
			s.planRunID = ""
		}
		s.runID = ""
		s.status = e.status
		s.diagnostic = e.diagnostic
		if d.gridInput != nil && d.gridInput.session == s {
			d.finishGridCellInput(false)
		}
		if e.result != nil {
			e.result.diagnostic = e.diagnostic
			s.result = e.result
		} else if s.result == nil || e.status != statusDone {
			// 失败/取消/超时：保留旧结果但记录终态到一个空快照，便于消息展示。
			s.result = &resultSnapshot{runID: e.runID, status: e.status, message: e.message, source: s.assetID, assetID: s.assetID, columns: nil, rows: nil}
			s.result.diagnostic = e.diagnostic
		}
		d.setupGridEditResult(s, e)
		if s.editTable != nil {
			d.editTableAfterResult(s)
		}
		if s.result != nil && e.message != "" {
			s.result.message = e.message
		}
		d.clearResultSelection(s)
		s.view.page = 1
		s.view.gridScrollX, s.view.gridScrollY = 0, 0
		if s.view.gridVBar != nil {
			s.view.gridVBar.Pos = 0
		}
		if s.view.gridHBar != nil {
			s.view.gridHBar.Pos = 0
		}
		switch {
		case e.status == statusDone && s.result != nil && s.result.truncated:
			if s.result.message != "" {
				d.setToast(s.result.message)
			} else {
				d.setToast(fmt.Sprintf("结果已截断，保留 %d 行", s.result.eivedRows))
			}
		case e.status == statusDone && s.result != nil:
			d.setToast(fmt.Sprintf("查询完成 · %d 行 · %d ms", s.result.eivedRows, s.result.elapsed.Milliseconds()))
		case e.status == statusCanceled:
			if s.result != nil {
				s.result.message = "查询已手动取消"
			}
			d.setToast("查询已手动取消")
		case s.result != nil && s.result.message != "":
			d.setToast(s.result.message)
		}
		s.running = false
		if d.app.runningSession == s.id {
			d.app.runningSession = -1
		}
		// 记录耗时趋势；执行计划查询则把结果转入「执行计划」视图。
		if s.result != nil && e.status == statusDone {
			recordQueryDuration(s, s.result.elapsed.Milliseconds())
			if isPlan {
				s.planText = formatPlanSnapshot(s.result.raw)
				if strings.TrimSpace(s.planText) == "" {
					var b strings.Builder
					for row := 0; row < s.result.rowCount(); row++ {
						for _, col := range s.result.columns {
							if v := s.result.displayText(row, col.key); strings.TrimSpace(v) != "" {
								b.WriteString(v)
								b.WriteByte(10)
							}
						}
					}
					s.planText = b.String()
				}

				s.view.resultTab = 2
			}
		}
		// 记入历史
		d.addHistoryFor(s, e)
		d.finishMaintenance(s, e)
		if s.closeAfterRun {
			d.removeQuerySession(index)
			return
		}
		d.advanceScriptBatch(e.sessionID, e.status, e.message)
	}
	if d.app.module == moduleSQL {
		d.syncResultPaneLayout(s)
		d.invalidate()
	}
}

func (d *nativeWindow) addHistoryFor(s *session, e runEvent) {
	h := historyEntry{
		time:    time.Now().Format("15:04:05"),
		title:   s.name,
		target:  s.assetID,
		module:  "SQL",
		status:  e.status,
		elapsed: 0,
	}
	if e.result != nil {
		h.elapsed = e.result.elapsed
		h.rows = e.result.eivedRows
	}
	if d.live != nil && d.live.records != nil {
		// Live runs arrive as a sanitized EventAudit only after RecordOnce succeeds.
		return
	}
	d.app.history = append([]historyEntry{h}, d.app.history...)
}

func (d *nativeWindow) stopCurrent() {
	s := d.app.currentSession()
	if s != nil {
		d.cancelRun(s)
	}
}

func (d *nativeWindow) cancelRun(s *session) {
	if s.status != statusRunning && s.status != statusConnecting {
		return
	}
	d.stopScriptBatch(s, "用户停止")
	s.status = statusCanceling
	if d.live != nil {
		d.live.queries.Cancel(core.RunID(s.runID))
	} else if svc := d.runService(); svc != nil {
		svc.Cancel(s.runID)
	}
	d.invalidate()
}

// stopScriptBatch 停止批次链，避免“停止”只取消当前批后继续执行后续批。
func (d *nativeWindow) stopScriptBatch(s *session, reason string) {
	if s == nil || s.batchRun == nil {
		return
	}
	s.batchRun = nil
	s.batchLog = append(s.batchLog, "[中止] "+reason+"，后续批次未执行")
	d.invalidate()
}

// exportCSV 用当前结果快照 + 筛选/排序顺序导出。
func (d *nativeWindow) exportCSV() {
	if d.exportUI.busy() {
		d.cancelExport()
		return
	}
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.status != statusDone || s.view.resultTab != 0 {
		return
	}
	result := s.result
	snap := *result
	view := buildExportSnapshot(result, s.view)
	d.exportUI = exportProgress{phase: exportChoosing}
	d.invalidate()
	path := d.saveFileDialog("导出 CSV", "查询结果.csv")
	if d.closed {
		return
	}
	// The picker pumps paint messages while the export button is disabled.
	if d.app.module == moduleSQL && d.popup == 0 && d.app.currentSession() == s &&
		s.result == result && s.view.resultTab == 0 {
		d.focusAfterPaint = act("export", "", 0)
	}
	if path == "" {
		d.exportUI.phase = exportCanceled
		d.setToast(exportProgressLabel(d.exportUI))
		d.invalidate()
		return
	}
	if d.live != nil && snap.raw != nil {
		if kind, prepErr := export.ClassifyTarget(path); prepErr != nil && kind != export.TargetOK {
			d.exportUI.phase = exportFailed
			d.setToast("导出目标不可用：" + prepErr.Error())
			d.invalidate()
			return
		}
		prep, prepErr := export.Prepare(export.Request{TargetPath: path, Snapshot: snap.raw, Order: view.Order, IncludeHeader: true})
		if prepErr != nil {
			d.exportUI.phase = exportFailed
			d.setToast("导出准备失败：" + prepErr.Error())
			d.invalidate()
			return
		}
		service := d.live.exports
		id, err := service.Start(d.live.ctx, export.Request{
			TargetPath: path, Snapshot: snap.raw, Order: view.Order, IncludeHeader: true,
		})
		if err != nil {
			d.exportUI.phase = exportFailed
			d.setToast("导出失败：" + err.Error())
			d.invalidate()
			return
		}
		d.exportUI = exportProgress{id: id, phase: exportRunning, rowsTotal: int64(prep.Rows),
			cancel: func() { service.Cancel(id) }}
		d.invalidate()
		return
	}
	d.startDemoExport(snap, view.Rows, path)
}

func (d *nativeWindow) startDemoExport(snap resultSnapshot, rows []cellRow, path string) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	id := core.NewTransferID()
	d.exportUI = exportProgress{id: id, phase: exportRunning, rowsTotal: -1, cancel: cancel, done: done}
	d.invalidate()
	service := d.mock
	go func() {
		defer close(done)
		defer cancel()
		_, err := service.Export(ctx, snap, rows, path)
		ev := core.Event{ID: string(id), State: "succeeded",
			Payload: &export.Outcome{RowsWritten: int64(len(rows))}}
		switch {
		case errors.Is(err, context.Canceled):
			ev.State = "canceled"
		case err != nil:
			ev.State = "failed"
			ev.Err = core.NewError(core.ErrStorage, "export.demo", "无法写入目标文件", err)
		}
		d.postToUI(func() { d.onExportEvent(ev) })
	}()
}

// writeCSV 以 UTF-8 BOM + 引号转义写 CSV，防公式注入。
func writeCSV(ctx context.Context, path string, cols []column, rows []cellRow) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".opstool-*.csv")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	out := bufio.NewWriter(f)
	if _, err := out.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return err
	}
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = c.label
	}
	if _, err := out.WriteString(csvLine(header)); err != nil {
		return err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = row[c.key]
		}
		if _, err := out.WriteString(csvLine(vals)); err != nil {
			return err
		}
	}
	if err := out.Flush(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := windows.UTF16PtrFromString(f.Name())
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(tmp, target, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func csvLine(vals []string) string {
	line := ""
	for i, v := range vals {
		if i > 0 {
			line += ","
		}
		line += csvEscape(v)
	}
	return line + "\r\n"
}

func csvEscape(v string) string {
	// 防公式注入：以 = + - @ 开头时前置单引号。
	if len(v) > 0 {
		switch v[0] {
		case '=', '+', '-', '@':
			v = "'" + v
		}
	}
	needQuote := false
	for _, ch := range v {
		if ch == ',' || ch == '"' || ch == '\n' || ch == '\r' {
			needQuote = true
			break
		}
	}
	if needQuote {
		esc := ""
		for _, ch := range v {
			if ch == '"' {
				esc += "\"\""
			} else {
				esc += string(ch)
			}
		}
		return "\"" + esc + "\""
	}
	return v
}

// saveFileDialog 调 Win32 另存为对话框；失败返回空串（视为取消）。
func (d *nativeWindow) saveFileDialog(title, defaultName string) string {
	d.clearLoadingToast()
	if d.exportDialogTarget != nil {
		return d.exportDialogTarget(title, defaultName)
	}
	return wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner:   d.hwnd,
		Title:       title,
		DefFileName: defaultName,
		DefExt:      "csv",
		Filters:     []string{"CSV 文件 (*.csv)", "*.csv"},
		Flags:       wapi.OFN_OVERWRITEPROMPT | wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
}

// saveAnyFileDialog 通用另存为（任意扩展名），用于 SFTP 下载。
func (d *nativeWindow) saveAnyFileDialog(title, defaultName string) string {
	if d.downloadDialogTarget != nil {
		return d.downloadDialogTarget(title, defaultName)
	}
	return wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner:   d.hwnd,
		Title:       title,
		DefDir:      d.settingsDownloadDir(),
		DefFileName: defaultName,
		DefExt:      "*",
		Filters:     []string{"所有文件 (*.*)", "*.*"},
		Flags:       wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
}

func (d *nativeWindow) confirmDownloadOverwrite() bool {
	if d.downloadConfirmOverwrite != nil {
		return d.downloadConfirmOverwrite()
	}
	return d.confirmAction("覆盖文件", "目标文件已存在，是否覆盖？", "覆盖")
}

// ---------- SSH / SFTP（会话操作见 ssh_ops_windows.go） ----------

// reviewBeforeFingerprint 由测试注入的时点探针（生产恒为 nil）：在指纹
// 读取前插入确定性动作（如移除目标），用于复现"检查存在后、读取指纹前
// 目标消失"的竞争。
var reviewBeforeFingerprint func(string)

// fingerprintWithReviewProbe 与 ssh.FingerprintTarget 相同，先执行测试
// 注入的时点探针。
func fingerprintWithReviewProbe(path string) (string, error) {
	if reviewBeforeFingerprint != nil {
		reviewBeforeFingerprint(path)
	}
	return ssh.FingerprintTarget(path)
}

func (d *nativeWindow) startDownload(name string) {
	sess := d.app.ssh.activeSession()
	if d.downloadDialogOpen || sess == nil || (sess.sftpTrans != nil && sess.sftpTrans.pending) {
		return
	}
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\:") {
		d.setToast("文件名不能用作本地下载名称")
		d.invalidate()
		return
	}
	d.downloadDialogOpen = true
	defer func() { d.downloadDialogOpen = false }()
	gen, directoryGen, directory := sess.gen, sess.sftpGen, sess.sftpPath
	stillCurrent := func() bool {
		return !d.closed && d.sshSessionByID(sess.id) == sess &&
			sess.gen == gen && sess.sftpGen == directoryGen && sess.sftpPath == directory
	}
	if d.sshLive != nil {
		host := d.sshHostByID(sess.hostID)
		if host == nil || sess.status != sshConnected {
			d.setToast("请先连接主机再下载")
			d.invalidate()
			return
		}
		// G-TC-M1：持久任务存储不可用（初始化失败/单写者冲突）→ 明确
		// 提示并阻止本次传输；SSH 终端与目录浏览保持独立可用。
		if d.sshLive.taskCenterErr != nil {
			d.setToast("下载任务存储不可用，已阻止下载：" + sshErrText(d.sshLive.taskCenterErr))
			d.invalidate()
			return
		}
		remote := strings.TrimRight(directory, "/") + "/" + name
		// D70：用户先经原生另存为选择目标并确认；取消不发起下载。
		localPath := d.saveAnyFileDialog("下载文件 "+name, name)
		if localPath == "" {
			d.setToast("已取消下载")
			d.invalidate()
			return
		}
		if !stillCurrent() {
			return
		}
		overwrite := false
		var confirmedFingerprintAtConfirm string
		_, statErr := os.Lstat(localPath)
		switch {
		case statErr == nil:
			// G-TC-FIX2/联审三轮：覆盖已存在文件按三种情况区分——
			//   1) 成功取得指纹：确认后携带指纹提交，内核提交前复核一致
			//      才放行（确认期间变化 → 冲突拒绝）；
			//   2) 无法核验（独占占用等）：仍展示确认弹框，用户批准后
			//      阻止本次覆盖提交——不把无指纹的覆盖请求交给内核自动
			//      补绑；界面保留 pending=false 的失败状态，提示原文件
			//      未改动，目标可读后需重新确认；
			//   3) 目标不存在：走无覆盖原子路径（出现即冲突拒绝）。
			confirmedFingerprint, fpErr := fingerprintWithReviewProbe(localPath)
			if !d.confirmDownloadOverwrite() {
				return
			}
			// 联审四轮：读取报错与空指纹（检查后、读取前目标消失）统一
			// 视为本次无法核验——用户批准后拦截提交，不登记下载尝试，
			// 不把无指纹的覆盖请求交给内核自动补绑。
			if fpErr != nil || confirmedFingerprint == "" {
				sess.sftpTrans = &sftpTransfer{name: name, localPath: localPath,
					err: "无法核验目标文件状态，已阻止下载，原文件未改动（目标可读后请重新确认覆盖）"}
				d.setToast(sess.sftpTrans.err)
				d.invalidate()
				return
			}
			overwrite = true
			confirmedFingerprintAtConfirm = confirmedFingerprint
		case !errors.Is(statErr, os.ErrNotExist):
			d.setToast("无法检查本地目标文件")
			d.invalidate()
			return
		}
		if !stillCurrent() || sess.status != sshConnected {
			return
		}
		// G-TC-M1：归属复核通过后登记持久任务并启动（TaskID/TransferID
		// 关联界面事件；持久化失败明确显示并阻止）。G-TC-FIX2：覆盖授权
		// 携带确认时读取的指纹，内核提交前复核。
		sess.sftpTrans = &sftpTransfer{name: name, pending: true, localPath: localPath}
		id, taskID, err := d.sshLive.downloadTaskWithFingerprint(sess, host, remote, localPath,
			overwrite, confirmedFingerprintAtConfirm)
		if err != nil {
			sess.sftpTrans.pending = false
			sess.sftpTrans.err = sshErrText(err)
			d.setToast("无法开始下载：" + sshErrText(err))
			d.invalidate()
			return
		}
		sess.sftpTrans.id = id
		sess.sftpTrans.taskID = taskID
		d.setToast("开始下载 " + name)
		d.invalidate()
		return
	}
	// D46：用户明确选择本地路径（另存为）；取消则不开始。
	localPath := d.saveAnyFileDialog("下载文件 "+name, name)
	if localPath == "" {
		d.setToast("已取消下载")
		d.invalidate()
		return
	}
	if !stillCurrent() {
		return
	}
	transfer := &sftpTransfer{name: name, pending: true, localPath: localPath}
	sess.sftpTrans = transfer
	sessionID := sess.id
	go func() {
		for i := 1; i <= 10; i++ {
			time.Sleep(80 * time.Millisecond)
			done := i == 10
			d.postToUI(func() {
				cur := d.sshSessionByID(sessionID)
				if cur == nil || cur.sftpTrans != transfer || !transfer.pending {
					return
				}
				transfer.progress = float64(i) / 10
				if done {
					transfer.pending = false
					d.setToast("模拟下载完成，未写入文件")
				}
				d.invalidate()
			})
		}
	}()
	d.invalidate()
}

// 模拟控件循环。
func (d *nativeWindow) cycleTraceThreshold() {
	vals := []int{0, 100, 500, 1000}
	cur := 0
	for i, v := range vals {
		if v == d.app.trace.threshold {
			cur = i
		}
	}
	d.app.trace.threshold = vals[(cur+1)%len(vals)]
	d.app.trace.page = 0
	d.invalidate()
}

func (d *nativeWindow) cycleAuditModule() {
	vals := []string{"全部", "SQL", "API", "SSH", "SFTP"}
	cur := 0
	for i, v := range vals {
		if v == d.app.audit.moduleFilter {
			cur = i
		}
	}
	d.app.audit.moduleFilter = vals[(cur+1)%len(vals)]
	d.app.audit.page = 0
	d.invalidate()
}

func (d *nativeWindow) cycleInvKind() {
	vals := []string{"all", "sql", "api", "ssh"}
	cur := 0
	for i, v := range vals {
		if v == d.app.inventory.kind {
			cur = i
		}
	}
	d.app.inventory.kind = vals[(cur+1)%len(vals)]
	d.invalidate()
}

func (d *nativeWindow) cycleInvEnv() {
	vals := []string{"all", "prod", "test"}
	cur := 0
	for i, v := range vals {
		if v == d.app.inventory.env {
			cur = i
		}
	}
	d.app.inventory.env = vals[(cur+1)%len(vals)]
	d.invalidate()
}

// openConnectionDialog 弹出连接弹窗（D12）。
func (d *nativeWindow) openConnectionDialog() {
	d.openConnDialog()
}

// D26 回归：为当前会话填充 10,000 行 × 12 列的宽结果，验证滚动/筛选/排序/分页/导出。
func (d *nativeWindow) seedBigResult() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	cols := []column{
		{"c0", "订单号", colText}, {"c1", "客户", colText}, {"c2", "状态", colBadge},
		{"c3", "金额", colNumber}, {"c4", "数量", colNumber}, {"c5", "仓区", colText},
		{"c6", "渠道", colText}, {"c7", "备注", colText}, {"c8", "编号", colText},
		{"c9", "折扣", colNumber}, {"c10", "创建人", colText}, {"c11", "更新时间", colText},
	}
	regions := []string{"华北", "华东", "华南", "西南"}
	channels := []string{"线上", "线下", "分销"}
	rows := make([]cellRow, 10000)
	nulls := make([]map[string]bool, 10000)
	for i := 0; i < 10000; i++ {
		rows[i] = cellRow{
			"c0":  fmt.Sprintf("ORD-%06d", 100000+i),
			"c1":  sampleNames[i%len(sampleNames)],
			"c2":  []string{"已支付", "已发货", "待支付", "已完成", "已退款"}[i%5],
			"c3":  fmt.Sprintf("%.2f", float64((i*37)%50000)/100.0),
			"c4":  fmt.Sprintf("%d", i%97),
			"c5":  regions[i%4],
			"c6":  channels[i%3],
			"c7":  fmt.Sprintf("批量导入批次 %d", i/1000),
			"c8":  fmt.Sprintf("SN%08d", i),
			"c9":  fmt.Sprintf("%.2f", float64(i%30)/10.0),
			"c10": sampleNames[(i*3)%len(sampleNames)],
			"c11": fmt.Sprintf("2026-11-%02d %02d:%02d:00", 1+i%28, i%24, i%60),
		}
		// D56：每 7 行 c7（备注）为 NULL；每 11 行为空串，用于区分 NULL 与空串。
		nl := map[string]bool{}
		if i%7 == 3 {
			nl["c7"] = true
			rows[i]["c7"] = "" // 存储层留空，由 nulls 决定语义
		} else if i%11 == 5 {
			rows[i]["c7"] = "" // 空串（非 NULL）
		}
		nulls[i] = nl
	}
	s.result = &resultSnapshot{
		runID: "run-big", source: s.assetID, assetID: s.assetID,
		columns: cols, rows: rows, nulls: nulls, eivedRows: len(rows),
		elapsed: 812 * time.Millisecond, completedAt: time.Now(), status: statusDone,
	}
	s.name = "宽表 10000 行.sql"
	s.status = statusDone
	s.view = defaultView()
	d.syncResultPaneLayout(s)
	d.invalidate()
}
