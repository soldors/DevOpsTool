package main

// tracer_filters_windows.go · 追踪模块高级过滤与「仅慢/错」下拉。
//
// 设计要点：
//   - 高级过滤复用既有分组右键菜单作为浮层，编辑字段复用既有输入模态；
//     菜单只承载交互，所有写入集中在 tracerSetAdvancedField / tracerApplyAdvancedDraft，
//     保证离屏渲染与真实窗口走同一条路径。
//   - 过滤只改前端 FilterSpec，不停止、不重建采集会话，也不裁剪 ring/replay 源数据；
//     快速搜索关键字 (FilterSpec.Keyword) 由搜索框独立维护，应用高级过滤时原样保留。
import (
	"math"
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
)

// 高级过滤字段标识（只用于动作分发，不进入 FilterSpec JSON）。
const (
	tracerAdvMinMS    = "minms"
	tracerAdvDB       = "db"
	tracerAdvExclude  = "exdb"
	tracerAdvSchema   = "schema"
	tracerAdvApp      = "app"
	tracerAdvClient   = "client"
	tracerAdvIP       = "ip"
	tracerAdvLogin    = "login"
	tracerAdvSQLID    = "sqlid"
	tracerAdvSlowMS   = "slowms"
	tracerAdvSlowAll  = "all"
	tracerAdvSlowOnly = "only"
	tracerAdvSlowErr  = "error"
)

// tracerSlowLabel 返回「仅慢/错」下拉的当前态文案，供工具栏显态。
func (d *nativeWindow) tracerSlowLabel() string {
	if d == nil {
		return "全部"
	}
	f := d.app.tracer.filter
	switch {
	case f.SlowOnly && f.ErrorOnly:
		return "仅慢+错"
	case f.SlowOnly:
		return "仅慢"
	case f.ErrorOnly:
		return "仅错"
	default:
		return "全部"
	}
}

// tracerAdvancedLabel 返回高级过滤按钮文案；存在条件时附带数量。
// 快速搜索关键字由独立搜索框维护，不计入高级条件数。
func (d *nativeWindow) tracerAdvancedLabel() string {
	if d == nil {
		return "高级过滤"
	}
	n := tracerAdvancedCount(d.app.tracer.filter)
	if n == 0 {
		return "高级过滤"
	}
	return "高级过滤 · " + itoa(n)
}

// tracerAdvancedCount 统计当前生效的高级过滤条件数量。
func tracerAdvancedCount(f tracer.FilterSpec) int {
	n := len(f.Databases) + len(f.ExcludeDBs)
	if f.ProceduresOnly {
		n++
	}
	if f.LocksOnly {
		n++
	}
	if f.Schema != "" {
		n++
	}
	if f.AppName != "" {
		n++
	}
	if f.ClientIP != "" {
		n++
	}
	if f.ClientHost != "" {
		n++
	}
	if f.Login != "" {
		n++
	}
	if f.SQLID != "" {
		n++
	}
	if f.MinDurationMS > 0 {
		n++
	}
	if f.ExcludeSystem {
		n++
	}
	if f.SlowOnly {
		n++
	}
	if f.ErrorOnly {
		n++
	}
	if f.HideNoise {
		n++
	}
	return n
}

// tracerSlowFilterText 把慢/错状态压缩成菜单右侧摘要。
func tracerSlowFilterText(f tracer.FilterSpec) string {
	switch {
	case f.SlowOnly && f.ErrorOnly:
		return "仅慢+仅错"
	case f.SlowOnly:
		return "仅慢"
	case f.ErrorOnly:
		return "仅错"
	default:
		return "全部"
	}
}

// tracerSlowThresholdText 返回慢查询阈值摘要。
func tracerSlowThresholdText(f tracer.FilterSpec) string {
	return "≥" + strconv.FormatFloat(f.SlowThreshold(), 'f', -1, 64) + "ms"
}

// tracerFieldSummary 生成菜单右侧的字段值摘要。
func tracerFieldSummary(values []string) string {
	if len(values) == 0 {
		return "未设置"
	}
	return tracerEllipsis(strings.Join(values, "、"), 18)
}

// tracerTextSummary 生成单值字段摘要。
func tracerTextSummary(value string) string {
	if strings.TrimSpace(value) == "" {
		return "未设置"
	}
	return tracerEllipsis(value, 18)
}

// tracerEllipsis 按 rune 截断，避免中文摘要撑破菜单宽度。
func tracerEllipsis(s string, n int) string {
	r := []rune(s)
	if n <= 0 || len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// tracerToolbarAnchor 用本帧登记的工具栏命中矩形定位下拉，
// 修复耗时下拉依赖过期 thresholdAnchor 导致锚点漂移的问题。
func (d *nativeWindow) tracerToolbarAnchor(kind string) (int32, int32) {
	if d == nil {
		return 0, 0
	}
	for i := len(d.hits.regions) - 1; i >= 0; i-- {
		r := d.hits.regions[i]
		if r.action.kind != kind {
			continue
		}
		pt := wapi.POINT{X: r.rect.Left, Y: r.rect.Bottom + d.px(2)}
		if d.hwnd != 0 {
			wapi.ClientToScreen(d.hwnd, &pt)
		}
		return pt.X, pt.Y
	}
	return d.tracerMenuAnchor()
}

// openTracerSlowMenu 打开「全部 / 仅慢 / 仅错」三选一菜单。
func (d *nativeWindow) openTracerSlowMenu() {
	if d == nil {
		return
	}
	s := &d.app.tracer
	items := []explorerMenuEntry{
		sshMenuSection("仅慢 / 仅错"),
		{label: "全部事件", kind: "tracer-slow-all", checked: !s.filter.SlowOnly && !s.filter.ErrorOnly},
		{label: "仅慢查询", kind: "tracer-slow-only", checked: s.filter.SlowOnly,
			shortcut: "≥" + itoa64(int64(s.filter.SlowThreshold())) + "ms"},
		{label: "仅错误 / 异常", kind: "tracer-slow-error", checked: s.filter.ErrorOnly},
		{sep: true},
		{label: "隐藏 COMMIT / 探测语句", kind: "tracer-slow-noise", checked: s.filter.HideNoise},
	}
	x, y := d.tracerToolbarAnchor("tracer-slow-toggle")
	d.openTitledContextMenu("仅慢/错", items, x, y, func(kind string) {
		d.tracerDispatch(act(kind, "", 0))
	})
}

// openTracerThresholdMenu 打开耗时快筛下拉，并标记当前选项。
func (d *nativeWindow) openTracerThresholdMenu() {
	if d == nil {
		return
	}
	cur := d.app.tracer.filter.MinDurationMS
	items := []toolPopupItem{
		{title: "全部耗时", value: "0", checked: cur <= 0},
		{title: "≥100ms", value: "100", checked: tracerNear(cur, 100)},
		{title: "≥500ms", value: "500", checked: tracerNear(cur, 500)},
		{title: "≥1s", value: "1000", checked: tracerNear(cur, 1000)},
		{title: "≥5s", value: "5000", checked: tracerNear(cur, 5000)},
		{title: "自定义…", value: "custom", checked: !tracerThresholdPreset(cur)},
	}
	entries := make([]explorerMenuEntry, 0, len(items))
	for _, it := range items {
		entries = append(entries, explorerMenuEntry{label: it.title, kind: it.value, checked: it.checked})
	}
	x, y := d.tracerToolbarAnchor("tracer-threshold2")
	d.openTitledContextMenu("耗时筛选", entries, x, y, func(choice string) {
		if choice == "custom" {
			d.tracerRequestThreshold()
			return
		}
		d.tracerDispatch(act("tracer-threshold-set", "", atoiSafe(choice)))
	})
}

// tracerNear 判断两个毫秒阈值是否视为同一档。
func tracerNear(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 0.5
}

// tracerThresholdPreset 报告当前值是否命中内置档位。
func tracerThresholdPreset(ms float64) bool {
	for _, v := range []float64{0, 100, 500, 1000, 5000} {
		if tracerNear(ms, v) {
			return true
		}
	}
	return false
}

// tracerRequestThreshold 打开自定义耗时输入模态。
func (d *nativeWindow) tracerRequestThreshold() {
	if d == nil || d.hwnd == 0 {
		return
	}
	value := ""
	if ms := d.app.tracer.filter.MinDurationMS; ms > 0 {
		value = itoa64(int64(ms)) + "ms"
	}
	d.showModal(modalInput, "自定义耗时", "支持 500、500ms、1s；留空或 0 表示不限",
		value, "", false, "", "", "应用", func(text string, _ bool) {
			ms, ok := tracerParseMS(text)
			if !ok {
				d.setToast("请输入有效耗时，例如 500ms 或 2s")
				return
			}
			d.tracerSetMinDuration(ms)
		})
}

// tracerParseMS 解析 "500" / "500ms" / "1s" / "1.5s"。
func tracerParseMS(text string) (float64, bool) {
	s := strings.ToLower(strings.TrimSpace(text))
	if s == "" {
		return 0, true
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "ms"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "ms"))
	case strings.HasSuffix(s, "s"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "s"))
		mult = 1000
	case strings.HasSuffix(s, "毫秒"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "毫秒"))
	case strings.HasSuffix(s, "秒"):
		s = strings.TrimSpace(strings.TrimSuffix(s, "秒"))
		mult = 1000

	}
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v*mult, 0) {
		return 0, false
	}
	return v * mult, true
}

// tracerApplyAdvancedDraft 把草稿提交到当前前端过滤，不重启采集。
func (d *nativeWindow) tracerApplyAdvancedDraft() {
	if d == nil {
		return
	}
	s := &d.app.tracer
	next := s.advancedDraft
	// 快速搜索由搜索框独立维护，高级过滤不得覆盖。
	next.Keyword = s.filter.Keyword
	if next.SlowOnly && next.SlowMS <= 0 {
		next.SlowMS = next.SlowThreshold()
	}
	if sess := s.activeSession(); sess != nil && sess.engine == tracer.EngineOracle && (next.ClientIP != "" || next.ClientHost != "") {
		s.machine = currentOracleMachine()
		if s.machine.isIP(next.ClientIP) {
			d.setToast("Oracle 缺少客户端 IP 时，本机地址按主机名匹配")
		}
	}
	s.filter = next
	s.advancedDraft = next
	s.advancedOpen = false
	d.tracerFilterChanged()
}

// tracerClearAdvancedDraft 清空高级草稿，但保留快速搜索关键字。
// 只有再次「应用过滤」才会影响当前列表，清空后仍可取消。
func (d *nativeWindow) tracerClearAdvancedDraft() {
	if d == nil {
		return
	}
	kw := d.app.tracer.filter.Keyword
	d.app.tracer.advancedDraft = tracer.FilterSpec{Keyword: kw}
}

// tracerSetAdvancedField 写入单个高级过滤字段；返回 false 表示输入非法。
func (d *nativeWindow) tracerSetAdvancedField(field, value string) bool {
	if d == nil {
		return false
	}
	f := &d.app.tracer.advancedDraft
	trimmed := strings.TrimSpace(value)
	switch field {
	case tracerAdvDB:
		f.Databases = tracerParseList(value)
	case tracerAdvExclude:
		f.ExcludeDBs = tracerParseList(value)
	case tracerAdvSchema:
		f.Schema = strings.TrimSpace(value)
	case tracerAdvApp:
		f.AppName = trimmed
	case tracerAdvClient:
		f.ClientHost = trimmed
	case tracerAdvIP:
		if validateTracerIP(trimmed) != "" {
			return false
		}
		f.ClientIP = trimmed
	case tracerAdvLogin:
		f.Login = trimmed
	case tracerAdvSQLID:
		f.SQLID = trimmed
	case tracerAdvMinMS, tracerAdvSlowMS:
		ms, ok := tracerParseMS(value)
		if !ok {
			return false
		}
		if field == tracerAdvMinMS {
			d.tracerSetAdvancedDuration(ms)
		} else if ms <= 0 {
			f.SlowMS = 0
		} else {
			f.SlowMS = ms
		}
	default:
		return false
	}
	return true
}

// tracerParseList 解析逗号/枚举分隔的数据库列表，忽略空项。
func tracerParseList(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case ',', '，', ';', '；', '、', '\n', '\r', '\t':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, f := range fields {
		v := strings.TrimSpace(f)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// tracerSetAdvancedDuration 设置高级草稿的最小耗时。
func (d *nativeWindow) tracerSetAdvancedDuration(ms float64) {
	if d == nil {
		return
	}
	if ms < 0 {
		ms = 0
	}
	d.app.tracer.advancedDraft.MinDurationMS = ms
}

// tracerSetAdvancedSlow 设置高级草稿的慢/错状态（三选一）。
func (d *nativeWindow) tracerSetAdvancedSlow(mode string) {
	if d == nil {
		return
	}
	f := &d.app.tracer.advancedDraft
	switch mode {
	case tracerAdvSlowAll:
		f.SlowOnly, f.ErrorOnly = false, false
	case tracerAdvSlowOnly:
		f.SlowOnly, f.ErrorOnly = true, false
		if f.SlowMS <= 0 {
			f.SlowMS = f.SlowThreshold()
		}
	case tracerAdvSlowErr:
		f.ErrorOnly, f.SlowOnly = true, false
	}
}

// tracerSetSlowFilter 立即切换「全部 / 仅慢 / 仅错」，不重启采集。
func (d *nativeWindow) tracerSetSlowFilter(mode string) {
	if d == nil {
		return
	}
	s := &d.app.tracer
	switch mode {
	case tracerAdvSlowAll:
		s.filter.SlowOnly, s.filter.ErrorOnly = false, false
	case tracerAdvSlowOnly:
		s.filter.SlowOnly, s.filter.ErrorOnly = true, false
		if s.filter.SlowMS <= 0 {
			s.filter.SlowMS = s.filter.SlowThreshold()
		}
	case tracerAdvSlowErr:
		s.filter.ErrorOnly, s.filter.SlowOnly = true, false
	default:
		return
	}
	if s.advancedOpen {
		s.advancedDraft.SlowOnly, s.advancedDraft.ErrorOnly = s.filter.SlowOnly, s.filter.ErrorOnly
		s.advancedDraft.SlowMS = s.filter.SlowMS
	}
	d.tracerFilterChanged()
}

// tracerSetHideNoise 切换「隐藏 COMMIT / 探测语句」并立即生效（不中断录制）。
func (d *nativeWindow) tracerSetHideNoise(on bool) {
	s := &d.app.tracer
	s.filter.HideNoise = on
	s.advancedDraft.HideNoise = on
	d.tracerFilterChanged()
}

// tracerSetMinDuration 立即更新耗时快筛；不联动慢查询阈值。
func (d *nativeWindow) tracerSetMinDuration(ms float64) {
	if d == nil {
		return
	}
	if ms < 0 {
		ms = 0
	}
	f := &d.app.tracer.filter
	f.MinDurationMS = ms
	if d.app.tracer.advancedOpen {
		d.app.tracer.advancedDraft.MinDurationMS = ms
	}
	d.tracerFilterChanged()
}

// tracerEditAdvancedField 打开某个高级字段的输入模态。
func (d *nativeWindow) tracerEditAdvancedField(field string) {
	if d == nil || d.hwnd == 0 {
		return
	}
	f := d.app.tracer.advancedDraft
	kind := modalTraceFilter
	var validate func(string) string
	var title, subtitle, value string
	switch field {
	case tracerAdvDB:
		title, subtitle = "包含数据库", "多个库用逗号分隔；留空表示不限"
		value = strings.Join(f.Databases, ", ")
	case tracerAdvExclude:
		title, subtitle = "排除数据库", "多个库用逗号分隔；留空表示不排除"
		value = strings.Join(f.ExcludeDBs, ", ")
	case tracerAdvSchema:
		title, subtitle, value = "Schema", "只保留该 Schema；留空表示不限", f.Schema
	case tracerAdvApp:
		title, subtitle, value = "应用名", "Oracle 匹配程序名或 Module，留空不限", f.AppName
	case tracerAdvClient:
		kind, title, subtitle, value = modalTraceHost, "客户端主机", "按主机名筛选，点击刷新填入本机名，留空不限", f.ClientHost
	case tracerAdvIP:
		kind, title, subtitle, value = modalTraceIP, "客户端 IP", "点击刷新获取本机 IP。Oracle 缺少 IP 时本机按主机名匹配", f.ClientIP
		validate = validateTracerIP
	case tracerAdvMinMS:
		title, subtitle = "最小耗时", "只保留耗时不低于该值的事件，留空表示不限"
		if f.MinDurationMS > 0 {
			value = strconv.FormatFloat(f.MinDurationMS, 'f', -1, 64) + "ms"
		}
	case tracerAdvLogin:
		title, subtitle, value = "登录名", "按数据库登录名过滤；留空表示不限", f.Login
	case tracerAdvSQLID:
		title, subtitle, value = "SQL ID / 会话 / PID", "本机模式按 PID 匹配；留空表示不限", f.SQLID
	case tracerAdvSlowMS:
		title, subtitle = "慢查询阈值", "支持 500、500ms、1s；默认 500ms"
		value = strconv.FormatFloat(f.SlowThreshold(), 'f', -1, 64) + "ms"
	default:
		return
	}

	if field == tracerAdvSlowMS || field == tracerAdvMinMS {
		validate = func(value string) string {
			if _, ok := tracerParseMS(value); !ok {
				return "请输入有效耗时，例如 500ms 或 2s"
			}
			return ""
		}
	}
	d.showModalValidated(kind, title, subtitle, value, "", false, "", "", "确定", validate, func(text string, _ bool) {
		if d.tracerSetAdvancedField(field, text) {
			d.tracerApplyAdvancedDraft()
		}
	})
}

// openTracerAdvancedMenu 用分组菜单呈现完整 FilterSpec 条件。
func (d *nativeWindow) openTracerAdvancedMenu() {
	if d == nil {
		return
	}
	s := &d.app.tracer
	f := s.advancedDraft
	items := []explorerMenuEntry{
		sshMenuSection("数据库与对象"),
		{label: "包含数据库…", kind: "tracer-adv-edit-db", shortcut: tracerFieldSummary(f.Databases)},
		{label: "排除数据库…", kind: "tracer-adv-edit-exdb", shortcut: tracerFieldSummary(f.ExcludeDBs)},
		{label: "Schema…", kind: "tracer-adv-edit-schema", shortcut: tracerTextSummary(f.Schema)},
		sshMenuSection("应用与会话"),
		{label: "应用名…", kind: "tracer-adv-edit-app", shortcut: tracerTextSummary(f.AppName)},
		{label: "客户端主机…", kind: "tracer-adv-edit-client", shortcut: tracerTextSummary(f.ClientHost)},
		{label: "客户端 IP…", kind: "tracer-adv-edit-ip", shortcut: tracerTextSummary(f.ClientIP)},
		{label: "登录名…", kind: "tracer-adv-edit-login", shortcut: tracerTextSummary(f.Login)},
		{label: "SQL ID / 会话 / PID…", kind: "tracer-adv-edit-sqlid", shortcut: tracerTextSummary(f.SQLID)},
		{label: "排除系统对象", kind: "tracer-adv-toggle-system", checked: f.ExcludeSystem},
		sshMenuSection("耗时与状态"),
		{label: "仅过程 / PL/SQL / RPC", kind: "tracer-adv-procedures", checked: f.ProceduresOnly},
		{label: "仅锁等待与死锁", kind: "tracer-adv-locks", checked: f.LocksOnly},
		{label: "隐藏 COMMIT / 探测语句", kind: "tracer-adv-noise", checked: f.HideNoise},
		{label: "最小耗时", kind: "tracer-adv-duration", shortcut: tracerThresholdText(f.MinDurationMS),
			children: []explorerMenuEntry{
				{label: "不限", kind: "tracer-adv-dur-0", checked: f.MinDurationMS <= 0},
				{label: "≥100ms", kind: "tracer-adv-dur-100", checked: tracerNear(f.MinDurationMS, 100)},
				{label: "≥500ms", kind: "tracer-adv-dur-500", checked: tracerNear(f.MinDurationMS, 500)},
				{label: "≥1s", kind: "tracer-adv-dur-1000", checked: tracerNear(f.MinDurationMS, 1000)},
				{label: "≥5s", kind: "tracer-adv-dur-5000", checked: tracerNear(f.MinDurationMS, 5000)},
				{label: "自定义…", kind: "tracer-adv-dur-custom", checked: !tracerThresholdPreset(f.MinDurationMS)},
			}},
		{label: "慢查询阈值…", kind: "tracer-adv-edit-slowms", shortcut: tracerSlowThresholdText(f)},
		{label: "慢 / 错", kind: "tracer-adv-slow", shortcut: tracerSlowFilterText(f),
			children: []explorerMenuEntry{
				{label: "全部", kind: "tracer-adv-slow-all", checked: !f.SlowOnly && !f.ErrorOnly},
				{label: "仅慢", kind: "tracer-adv-slow-only", checked: f.SlowOnly},
				{label: "仅错", kind: "tracer-adv-slow-error", checked: f.ErrorOnly},
			}},
		{sep: true},
		{label: "应用过滤", kind: "tracer-advanced-apply", icon: menuIconPlay},
		{label: "清空条件", kind: "tracer-adv-clear", icon: menuIconRefresh},
		{label: "另存为模板", kind: "tracer-advanced-save", icon: menuIconBookmark},
		{label: "取消", kind: "tracer-advanced-cancel"},
	}
	if sess := s.activeSession(); sess != nil && sess.engine == tracer.EngineOracle && sess.assetID != "" && sess.status != tracerReplay && sess.machine == nil && !d.app.settings.LocalOracle.Disabled {
		items = append([]explorerMenuEntry{{label: "新开本机会话（使用已应用条件）", kind: "tracer-oracle-machine"}, {sep: true}}, items...)
	}
	header := "高级过滤"
	if n := tracerAdvancedCount(f); n > 0 {
		header += " · " + itoa(n) + " 个条件"
	}
	choose := func(kind string) { d.tracerDispatch(act(kind, "", 0)) }
	for _, kind := range []string{"tracer-advanced", "tracer-toolbar-more", "tracer-start-filtered"} {
		for _, hit := range d.hits.regions {
			if hit.action.kind != kind {
				continue
			}
			r := hit.rect
			pt := wapi.POINT{X: r.Left, Y: r.Top}
			if d.hwnd != 0 {
				wapi.ClientToScreen(d.hwnd, &pt)
			}
			anchor := box(pt.X, pt.Y, r.Right-r.Left, r.Bottom-r.Top)
			d.openTitledContextMenuAt(header, items, anchor.Right-1, anchor.Bottom-1, choose, &anchor)
			return
		}
	}
	x, y := d.tracerMenuAnchor()
	d.openTitledContextMenu(header, items, x, y, choose)
}

// reopenTracerAdvanced 在草稿变化后重新打开菜单，便于连续编辑。
func (d *nativeWindow) reopenTracerAdvanced() {
	if d == nil {
		return
	}
	d.app.tracer.advancedOpen = true
	d.openTracerAdvancedMenu()
	d.invalidate()
}
