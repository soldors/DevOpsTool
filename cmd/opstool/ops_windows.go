package main

// D07–D19 · 业务操作：运行/停止查询、CSV 导出、API 发送、SSH 会话、SFTP 下载、
// 连接弹窗，以及各类模拟控件循环（方法/筛选/门槛）。运行事件按 sessionID+runID
// 归属，忽略过期或无主的迟到事件。

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"
	"golang.org/x/sys/windows"

	"opstool/internal/core"
	"opstool/internal/core/export"
	"opstool/internal/core/sqltext"
)

var (
	getAsyncKeyState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")
	vkControlKey     = 0x11
	vkShiftKey       = 0x10
)

func keyDownAsync(vk uintptr) bool {
	state, _, _ := getAsyncKeyState.Call(vk)
	return state&0x8000 != 0
}
func ctrlDown() bool  { return keyDownAsync(uintptr(vkControlKey)) }
func shiftDown() bool { return keyDownAsync(uintptr(vkShiftKey)) }

// triggerAutorun 供回归自动触发一次运行（配置模拟终态）。
func (d *nativeWindow) triggerAutorun() {
	s := d.app.currentSession()
	if s == nil || d.app.runningSession != -1 {
		return
	}
	mode := runSuccess
	switch d.autorunMode {
	case "empty":
		mode = runEmpty
	case "fail":
		mode = runFail
	case "slow":
		mode = runSlow
	case "timeout":
		mode = runTimeout
	}
	// 直接以指定 mode 提交。
	s.status = statusConnecting
	d.app.runningSession = s.id
	req := runRequest{sessionID: s.id, assetID: s.assetID, sql: s.text, mode: mode}
	runID := d.mock.Submit(context.Background(), req, func(e runEvent) { d.onRunEvent(e) })
	s.runID = runID
	if d.autorunMode == "slow" {
		go func() {
			time.Sleep(400 * time.Millisecond)
			d.postToUI(func() {
				if s.runID == runID {
					d.cancelRun(s)
				}
			})
		}()
	}
	d.invalidate()
}

// runCurrent 运行当前会话的选中/整段 SQL。
func (d *nativeWindow) runCurrent() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	if d.app.runningSession != -1 {
		d.setToast("已有查询在运行，请先等待或停止。")
		d.invalidate()
		return
	}
	if s.assetID == "" {
		d.setToast("请先选择执行目标连接。")
		d.invalidate()
		return
	}
	sqlText := s.text
	start, end := s.cursor, s.cursor
	if pane, ok := d.panes[s.id]; ok {
		s.text = pane.GetText()
		sqlText = s.text
		start, end = pane.Selection()
	}
	if start >= 0 && start < end && end <= len(sqlText) && len(sqltext.SplitAll(sqlText[start:end])) != 1 {
		d.setToast("请选择一条 SQL 语句后再运行")
		return
	}
	statement, ok := sqltext.Locate(sqlText, start, end)
	if !ok {
		d.setToast("SQL 为空，无法运行。")
		d.invalidate()
		return
	}
	sqlText = statement.Text
	if d.live != nil {
		d.submitLiveQuery(s, sqlText)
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
	d.app.runningSession = sessionID
	req := runRequest{sessionID: sessionID, assetID: s.assetID, sql: sqlText, mode: mode}
	runID := d.mock.Submit(context.Background(), req, func(e runEvent) {
		d.onRunEvent(e)
	})
	s.runID = runID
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
	if s.runID == "" || s.runID != e.runID {
		return // 迟到的旧事件
	}
	switch e.kind {
	case evtStatus:
		if s.status == statusCanceling {
			return
		}
		s.status = e.status
	case evtResult:
		s.runID = ""
		s.status = e.status
		if e.result != nil {
			s.result = e.result
		} else if s.result == nil || e.status != statusDone {
			// 失败/取消/超时：保留旧结果但记录终态到一个空快照，便于消息展示。
			s.result = &resultSnapshot{runID: e.runID, status: e.status, message: e.message, source: s.assetID, assetID: s.assetID, columns: nil, rows: nil}
		}
		if s.result != nil && e.message != "" {
			s.result.message = e.message
		}
		s.view.selected = -1
		s.view.page = 1
		if d.app.runningSession == s.id {
			d.app.runningSession = -1
		}
		// 记入历史
		d.addHistoryFor(s, e)
		if s.closeAfterRun {
			d.removeQuerySession(index)
			return
		}
	}
	if d.app.module == moduleSQL {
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
	if d.live != nil {
		if ast := d.app.assetFor(s.assetID); ast != nil {
			h.target = ast.name
		}
		h.detail = e.message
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
	s.status = statusCanceling
	if d.live != nil {
		d.live.queries.Cancel(core.RunID(s.runID))
	} else {
		d.mock.Cancel(s.runID)
	}
	d.invalidate()
}

// exportCSV 用当前结果快照 + 筛选/排序顺序导出。
func (d *nativeWindow) exportCSV() {
	if d.live != nil && d.liveExport != "" {
		d.live.exports.Cancel(d.liveExport)
		d.setToast("正在取消导出")
		return
	}
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.status != statusDone {
		return
	}
	snap := *s.result
	assetName := snap.assetID
	order := visibleRowOrder(s.result, s.view)
	path := d.saveFileDialog("导出 CSV", "查询结果.csv")
	if path == "" {
		d.setToast("已取消导出")
		d.invalidate()
		return
	}
	if d.live != nil && snap.raw != nil {
		id, err := d.live.exports.Start(d.live.ctx, export.Request{
			TargetPath: path, Snapshot: snap.raw, Order: order, IncludeHeader: true,
		})
		if err != nil {
			d.setToast(err.Error())
			return
		}
		d.liveExport = id
		d.setToast(fmt.Sprintf("正在导出 %d 行…", len(order)))
		d.invalidate()
		return
	}
	displayRows := make([]cellRow, len(order))
	for i, row := range order {
		displayRows[i] = snap.rows[row]
	}
	runID := snap.runID
	d.setToast(fmt.Sprintf("正在导出 %d 行…", len(displayRows)))
	d.invalidate()
	go func() {
		_, err := d.mock.Export(context.Background(), snap, displayRows, path)
		d.postToUI(func() {
			if err != nil {
				d.setToast("导出失败：" + err.Error())
			} else {
				d.setToast(fmt.Sprintf("已导出 %d 行（目标 %s，执行 %s）", len(displayRows), assetName, runID))
			}
			d.invalidate()
		})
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
	return wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner:   d.hwnd,
		Title:       title,
		DefFileName: defaultName,
		DefExt:      "csv",
		Filters:     []string{"CSV 文件 (*.csv)", "*.csv"},
		Flags:       wapi.OFN_OVERWRITEPROMPT | wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
}

// ---------- API ----------

func (d *nativeWindow) sendAPI() {
	api := &d.app.api
	if api.pending {
		return
	}
	api.pending = true
	api.reqID++
	reqID := api.reqID
	mode := apiOK
	if containsFold(api.url, "timeout") {
		mode = apiTimeout
	} else if containsFold(api.url, "error") {
		mode = apiError
	}
	api.sent = false
	req := apiRequest{reqID: reqID, method: api.method, url: api.url, mode: mode}
	d.mock.Send(context.Background(), req, func(e apiEvent) {
		d.onAPIEvent(e, reqID)
	})
	d.invalidate()
}

func (d *nativeWindow) onAPIEvent(e apiEvent, reqID int) {
	api := &d.app.api
	if api.reqID != reqID {
		return // 旧请求响应只归属原请求
	}
	switch e.kind {
	case apiEvtPending:
		api.pending = true
	case apiEvtDone:
		api.pending = false
		api.sent = true
		api.response = e.resp
	}
	if d.app.module == moduleAPI {
		d.invalidate()
	}
}

func (d *nativeWindow) cycleAPIMethod() {
	if d.app.api.pending {
		return
	}
	methods := []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"}
	cur := 0
	for i, m := range methods {
		if m == d.app.api.method {
			cur = i
		}
	}
	d.app.api.method = methods[(cur+1)%len(methods)]
	d.invalidate()
}

// ---------- SSH / SFTP ----------

func (d *nativeWindow) toggleSSH() {
	s := &d.app.ssh
	if s.online {
		s.online = false
		s.lines = append(s.lines, sshLine{"会话已断开。", "danger"})
	} else {
		s.online = true
		s.lines = append(s.lines, sshLine{"已重新连接 worker-staging-01。", "good"})
	}
	d.invalidate()
}

func (d *nativeWindow) startDownload(name string) {
	s := &d.app.ssh
	s.sftpTrans = &sftpTransfer{name: name, progress: 0, pending: true}
	name0 := name
	go func() {
		for i := 1; i <= 10; i++ {
			time.Sleep(80 * time.Millisecond)
			d.postToUI(func() {
				if t := d.app.ssh.sftpTrans; t != nil && t.name == name0 && t.pending {
					t.progress = float64(i) / 10
					if i == 10 {
						t.pending = false
					}
					d.invalidate()
				}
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
	d.invalidate()
}

func (d *nativeWindow) cycleAuditModule() {
	vals := []string{"全部", "SQL", "API", "SSH"}
	cur := 0
	for i, v := range vals {
		if v == d.app.audit.moduleFilter {
			cur = i
		}
	}
	d.app.audit.moduleFilter = vals[(cur+1)%len(vals)]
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
	}
	s.result = &resultSnapshot{
		runID: "run-big", source: s.assetID, assetID: s.assetID,
		columns: cols, rows: rows, eivedRows: len(rows),
		elapsed: 812 * time.Millisecond, completedAt: time.Now(), status: statusDone,
	}
	s.name = "宽表 10000 行.sql"
	s.status = statusDone
	s.view = defaultView()
	d.invalidate()
}
