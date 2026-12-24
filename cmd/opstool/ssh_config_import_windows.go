package main

// ssh_config_import_windows.go · 纯 Go 导入 ~/.ssh/config（只解析配置，不读取私钥内容）。
//
// 流程：默认路径 %USERPROFILE%\.ssh\config → sshcfg.ParseFile 解析 → 预览表
// （Host / HostName / User / Port / 认证 / IdentityFile / ProxyJump / 状态）→
// 与现有主机按名称或 user@host:port 去重并标记「已存在」→ 批量分组/环境 →
// 用户确认后一次性原子写回 ssh_hosts.json。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/sshcfg"
)

const (
	sshConfigHeader   = 56
	sshConfigFooter   = 60
	sshConfigRowH     = 32
	sshConfigMaxRows  = 8
	sshConfigFieldPad = 20
)

type sshConfigImportRow struct {
	entry      sshcfg.Entry
	name       string
	hostName   string
	port       string
	user       string
	authKind   string
	keyPath    string
	proxyJump  string
	jumpHostID string
	conflict   string // "" | "name" | "endpoint" | "duplicate"
	include    bool
}

type sshConfigImportState struct {
	open       bool
	path       string
	rows       []sshConfigImportRow
	warnings   []string
	skipped    []string
	err        string
	overwrite  bool
	group      string
	env        environment
	envSet     bool
	scroll     int
	parsed     bool
	parsedPath string
}

// sshConfigDefaultPath 返回 %USERPROFILE%\.ssh\config。
func sshConfigDefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".ssh", "config")
	}
	return filepath.Join(home, ".ssh", "config")
}

// sshEndpointKey 归一化 user@host:port，用于冲突检测。
func sshEndpointKey(user, host, port string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	port = strings.TrimSpace(port)
	if port == "" {
		port = "22"
	}
	return strings.ToLower(strings.TrimSpace(user)) + "@" + host + ":" + port
}

func sshConfigExistingNameIndex(hosts []sshHost, name string) int {
	for i, h := range hosts {
		if h.id == name || h.name == name {
			return i
		}
	}
	return -1
}

func sshConfigExistingEndpointIndex(hosts []sshHost, user, host, port string) int {
	key := sshEndpointKey(user, host, port)
	for i, h := range hosts {
		if sshEndpointKey(h.user, h.host, h.port) == key {
			return i
		}
	}
	return -1
}

// sshConfigJumpAlias 从 ProxyJump 值中提取主机别名（支持 user@alias:port 写法）。
func sshConfigJumpAlias(proxyJump string) string {
	s := strings.TrimSpace(proxyJump)
	if s == "" {
		return ""
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if strings.HasPrefix(s, "[") {
		if end := strings.Index(s, "]"); end > 0 {
			return s[1:end]
		}
	}
	if i := strings.LastIndex(s, ":"); i > 0 && !strings.Contains(s[i+1:], ":") {
		s = s[:i]
	}
	return s
}

func sshConfigLookupHostID(hosts []sshHost, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	for _, h := range hosts {
		if h.id == name || h.name == name {
			return h.id, true
		}
	}
	return "", false
}

// sshConfigResolveJump 把 ProxyJump 别名解析为最终主机 id（优先本次导入别名映射）。
func sshConfigResolveJump(proxyJump string, hosts []sshHost, alias map[string]string) string {
	pj := strings.TrimSpace(proxyJump)
	if pj == "" || strings.EqualFold(pj, "none") {
		return ""
	}
	lookup := func(name string) string {
		if name == "" {
			return ""
		}
		if alias != nil {
			if id, ok := alias[name]; ok {
				if _, exists := sshConfigLookupHostID(hosts, id); exists {
					return id
				}
			}
		}
		if id, ok := sshConfigLookupHostID(hosts, name); ok {
			return id
		}
		return ""
	}
	if id := lookup(pj); id != "" {
		return id
	}
	if aliasName := sshConfigJumpAlias(pj); aliasName != pj {
		return lookup(aliasName)
	}
	return ""
}

// sshConfigBuildRows 把解析结果转成预览行，并标记与现有主机/批内重复的冲突。
func (d *nativeWindow) sshConfigBuildRows(res sshcfg.ImportResult) []sshConfigImportRow {
	rows := make([]sshConfigImportRow, 0, len(res.Entries))
	seenName := map[string]bool{}
	seenEndpoint := map[string]bool{}
	for _, e := range res.Entries {
		row := sshConfigImportRow{
			entry: e, name: strings.TrimSpace(e.Host),
			hostName: strings.TrimSpace(e.HostName), port: strings.TrimSpace(e.Port),
			user: strings.TrimSpace(e.User), authKind: sshAuthPassword,
			proxyJump: strings.TrimSpace(e.ProxyJump), include: true,
		}
		if row.hostName == "" {
			row.hostName = row.name
		}
		if row.port == "" {
			row.port = "22"
		}
		if id := strings.TrimSpace(e.IdentityFile); id != "" {
			row.authKind, row.keyPath = sshAuthKey, id
		}
		endpoint := sshEndpointKey(row.user, row.hostName, row.port)
		switch {
		case seenName[row.name] || seenEndpoint[endpoint]:
			row.conflict = "duplicate"
		case sshConfigExistingNameIndex(d.app.ssh.hosts, row.name) >= 0:
			row.conflict = "name"
		case sshConfigExistingEndpointIndex(d.app.ssh.hosts, row.user, row.hostName, row.port) >= 0:
			row.conflict = "endpoint"
		}
		seenName[row.name] = true
		seenEndpoint[endpoint] = true
		rows = append(rows, row)
	}
	return rows
}

// sshConfigLoadPreview 解析配置文件并生成预览状态（不修改主机清单）。
func (d *nativeWindow) sshConfigLoadPreview(path string) bool {
	st := &d.app.ssh.configImport
	st.path = strings.TrimSpace(path)
	st.err = ""
	st.parsed = false
	st.parsedPath = ""
	st.rows = nil
	st.warnings = nil
	st.skipped = nil
	st.scroll = 0
	if st.path == "" {
		st.err = "请选择 SSH Config 文件"
		return false
	}
	res, err := sshcfg.ParseFile(st.path)
	if err != nil {
		st.err = "无法读取配置文件：" + err.Error()
		return false
	}
	st.warnings = res.Warnings
	st.skipped = res.Skipped
	st.rows = d.sshConfigBuildRows(res)
	st.parsed = true
	st.parsedPath = st.path
	if len(st.rows) == 0 {
		st.err = "配置文件中没有可导入的 Host"
	}
	d.sshConfigRefreshJumps()
	return true
}

// sshConfigPlanResult 是一次导入的完整计划（不落盘）。
type sshConfigPlanResult struct {
	hosts    []sshHost
	alias    map[string]string
	rowHost  map[int]int
	imported int
	skipped  int
}

// sshConfigPlan 计算导入后的最终主机清单（冲突跳过/覆盖、批内去重、跳板解析）。
func (d *nativeWindow) sshConfigPlan() sshConfigPlanResult {
	st := &d.app.ssh.configImport
	res := sshConfigPlanResult{
		hosts: append([]sshHost(nil), d.app.ssh.hosts...),
		alias: map[string]string{}, rowHost: map[int]int{},
	}
	group := strings.TrimSpace(st.group)
	for i := range st.rows {
		row := &st.rows[i]
		if !row.include {
			res.skipped++
			continue
		}
		if row.conflict == "duplicate" {
			res.skipped++
			continue
		}
		if row.conflict != "" && !st.overwrite {
			res.skipped++
			continue
		}
		target := -1
		switch row.conflict {
		case "name":
			target = sshConfigExistingNameIndex(res.hosts, row.name)
		case "endpoint":
			target = sshConfigExistingEndpointIndex(res.hosts, row.user, row.hostName, row.port)
		}
		if target >= 0 {
			old := res.hosts[target]
			next := sshHost{
				id: old.id, name: old.name, host: row.hostName, port: row.port, user: row.user,
				authKind: row.authKind, keyPath: row.keyPath, env: st.env, Group: group,
				JumpHostID: "", live: old.live,
			}
			if row.conflict == "name" {
				next.name = row.name
			}
			if old.user == row.user && sshEndpointKey(old.user, old.host, old.port) == sshEndpointKey(row.user, row.hostName, row.port) && old.authKind == row.authKind && old.keyPath == row.keyPath {
				next.credRef = old.credRef
			}
			res.hosts[target] = next
			res.alias[row.name] = old.id
			res.rowHost[i] = target
		} else {
			if sshConfigExistingNameIndex(res.hosts, row.name) >= 0 {
				res.skipped++
				continue
			}
			res.hosts = append(res.hosts, sshHost{
				id: row.name, name: row.name, host: row.hostName, port: row.port, user: row.user,
				authKind: row.authKind, keyPath: row.keyPath, env: st.env, Group: group,
				live: d.sshLive != nil || d.liveDataDir != "",
			})
			res.alias[row.name] = row.name
			res.rowHost[i] = len(res.hosts) - 1
		}
		res.imported++
	}
	for i, hi := range res.rowHost {
		if hi < 0 || hi >= len(res.hosts) {
			continue
		}
		res.hosts[hi].JumpHostID = sshConfigResolveJump(st.rows[i].proxyJump, res.hosts, res.alias)
	}
	return res
}

// sshConfigRefreshJumps 刷新预览中的 ProxyJump → JumpHostID 关联。
func (d *nativeWindow) sshConfigRefreshJumps() {
	st := &d.app.ssh.configImport
	plan := d.sshConfigPlan()
	for i := range st.rows {
		if _, ok := plan.rowHost[i]; !ok {
			st.rows[i].jumpHostID = ""
			continue
		}
		st.rows[i].jumpHostID = sshConfigResolveJump(st.rows[i].proxyJump, plan.hosts, plan.alias)
	}
}

// ---------- 打开 / 关闭 ----------

// openSSHConfigImport 打开「导入 SSH Config」预览弹窗。
func (d *nativeWindow) openSSHConfigImport() {
	d.closeModal()
	st := &d.app.ssh.configImport
	*st = sshConfigImportState{
		open: true, path: sshConfigDefaultPath(), env: envTest, envSet: true,
	}
	if info, err := os.Stat(st.path); err == nil && !info.IsDir() {
		d.sshConfigLoadPreview(st.path)
	} else {
		st.err = "未找到 SSH Config 文件，请选择路径后解析"
	}
	if d.hwnd == 0 || !ensureModalClass(d.instance) {
		d.invalidate()
		return
	}
	width, height := d.px(840), d.px(580)
	if !d.openModalFrame(modalSSHConfigImport, "导入 SSH Config", width, height, func() {
		d.sshConfigModalLayout()
		d.sshConfigBuildEdits()
		d.sshConfigRelayoutEdits()
	}) {
		return
	}
	d.sshConfigRelayoutEdits()
	if len(d.modal.configEdits) > 0 && d.modal.configEdits[0] != 0 {
		wapi.SetFocus(d.modal.configEdits[0])
	}
	wapi.SetForegroundWindow(d.modal.hwnd)
	d.invalidate()
}

// ---------- 原生 EDIT ----------

func (d *nativeWindow) sshConfigBuildEdits() {
	m := &d.modal
	st := &d.app.ssh.configImport
	if m.configHits == nil {
		m.configHits = map[string]wapi.RECT{}
	}
	for _, key := range []string{"path", "group"} {
		value := st.path
		if key == "group" {
			value = st.group
		}
		edit := d.createFlatEdit(m.hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			continue
		}
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value))))
		editSubclass.Call(edit, syscall.NewCallback(sshConfigEditSubclass), 79, m.hwnd)
		m.configEdits = append(m.configEdits, edit)
		m.configFieldKeys = append(m.configFieldKeys, key)
		m.configEditRects = append(m.configEditRects, wapi.RECT{})
		switch key {
		case "path":
			setEditCue(edit, "SSH Config 文件路径")
		case "group":
			setEditCue(edit, "未分组（可输入新分组）")
		}
	}
}

func (d *nativeWindow) sshConfigFieldShell(key string) wapi.RECT {
	l := d.sshConfigModalLayout()
	switch key {
	case "path":
		return l.pathShell
	case "group":
		return l.groupShell
	}
	return wapi.RECT{}
}

func (d *nativeWindow) sshConfigRelayoutEdits() {
	if d.modal.kind != modalSSHConfigImport {
		return
	}
	m := &d.modal
	view := m.sshBodyRect
	places := make([]editPlacement, 0, len(m.configEdits))
	for i, e := range m.configEdits {
		if e == 0 || i >= len(m.configFieldKeys) {
			continue
		}
		inner := d.flatSingleLineRect(d.sshConfigFieldShell(m.configFieldKeys[i]), flatEditUI, 0)
		visible := inner.Right > inner.Left && inner.Bottom > inner.Top &&
			intersectRect(inner, view) != (wapi.RECT{})
		places = append(places, editPlacement{hwnd: e, rect: inner, visible: visible})
	}
	d.deferRelayoutEdits(view, places, m.hwnd)
}

func (d *nativeWindow) sshConfigDestroyEdits() {
	for _, e := range d.modal.configEdits {
		if e != 0 {
			procDestroyWindow.Call(e)
		}
	}
	d.modal.configEdits = nil
	d.modal.configFieldKeys = nil
	d.modal.configEditRects = nil
	d.modal.configFocusedKey = ""
	d.modal.configRows = nil
	d.modal.configHits = nil
}

func (d *nativeWindow) sshConfigCommitEdits() bool {
	if d.modal.kind != modalSSHConfigImport {
		return false
	}
	st := &d.app.ssh.configImport
	for i, e := range d.modal.configEdits {
		if i >= len(d.modal.configFieldKeys) {
			break
		}
		switch d.modal.configFieldKeys[i] {
		case "path":
			st.path = strings.TrimSpace(nativeEditText(e))
		case "group":
			st.group = strings.TrimSpace(nativeEditText(e))
		}
	}
	return true
}

func (d *nativeWindow) sshConfigFocusEdit(edit uintptr) {
	for i, e := range d.modal.configEdits {
		if e == edit && i < len(d.modal.configFieldKeys) {
			d.modal.configFocusedKey = d.modal.configFieldKeys[i]
			return
		}
	}
}

func (d *nativeWindow) sshConfigCycleFocus(back bool) {
	n := len(d.modal.configEdits)
	if n == 0 {
		return
	}
	idx := -1
	for i, e := range d.modal.configEdits {
		if e == d.sshConfigFocusedEdit() {
			idx = i
			break
		}
	}
	switch {
	case idx < 0:
		idx = 0
	case back:
		idx = (idx - 1 + n) % n
	default:
		idx = (idx + 1) % n
	}
	if idx >= 0 && idx < n && d.modal.configEdits[idx] != 0 {
		wapi.SetFocus(d.modal.configEdits[idx])
	}
}

func (d *nativeWindow) sshConfigFocusedEdit() uintptr {
	for i, key := range d.modal.configFieldKeys {
		if key == d.modal.configFocusedKey && i < len(d.modal.configEdits) {
			return d.modal.configEdits[i]
		}
	}
	return 0
}

func sshConfigEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0007: // WM_SETFOCUS
		if d != nil && d.modal.kind == modalSSHConfigImport {
			d.sshConfigFocusEdit(hwnd)
			invalidatePopup(d.modal.hwnd, nil)
		}
	case 0x0008: // WM_KILLFOCUS
		if d != nil && d.modal.kind == modalSSHConfigImport {
			d.sshConfigCommitEdits()
			invalidatePopup(d.modal.hwnd, nil)
		}
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.modal.kind == modalSSHConfigImport {
			switch wParam {
			case 0x0D: // Enter：路径框回车重新解析；其它框只提交
				if d.modal.configFocusedKey == "path" {
					d.sshConfigParseFromEdits()
				} else {
					d.sshConfigCommitEdits()
					invalidatePopup(d.modal.hwnd, nil)
				}
				return 0
			case 0x1B: // Esc → 关闭
				d.closeModal()
				return 0
			case 0x09: // Tab
				d.sshConfigCommitEdits()
				d.sshConfigCycleFocus(shiftDown())
				return 0
			}
		}
	case 0x0300: // WM_CHAR
		if d != nil && d.modal.kind == modalSSHConfigImport {
			ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
			d.sshConfigCommitEdits()
			invalidatePopup(d.modal.hwnd, nil)
			return ret
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// ---------- 布局 ----------

type sshConfigModalLayout struct {
	headerH, footerH int32
	body             wapi.RECT
	pathShell        wapi.RECT
	browse           wapi.RECT
	parse            wapi.RECT
	groupShell       wapi.RECT
	envLabel         wapi.RECT
	envSeg           wapi.RECT
	overwriteBox     wapi.RECT
	summary          wapi.RECT
	legend           wapi.RECT
	tableHeader      wapi.RECT
	tableBody        wapi.RECT
	cancel           wapi.RECT
	importBtn        wapi.RECT
	error            wapi.RECT
}

func (d *nativeWindow) sshConfigModalLayout() sshConfigModalLayout {
	m := &d.modal
	px := d.px
	w, h := m.width, m.height
	l := sshConfigModalLayout{headerH: px(sshConfigHeader), footerH: px(sshConfigFooter)}
	bodyTop := l.headerH
	bodyBottom := max(bodyTop, h-l.footerH)
	l.body = box(0, bodyTop, w, bodyBottom-bodyTop)
	left, right := px(sshConfigFieldPad), w-px(sshConfigFieldPad)
	labelW := px(76)
	top := l.body.Top + px(10)
	l.browse = box(right-px(76), top, px(76), px(30))
	l.pathShell = box(left+labelW, top, max(0, l.browse.Left-px(6)-(left+labelW)), px(30))
	row2 := top + px(42)
	l.groupShell = box(left+labelW, row2, px(200), px(30))
	envX := l.groupShell.Right + px(14)
	l.envLabel = box(envX, row2, px(44), px(30))
	l.envSeg = box(envX+px(44), row2, px(260), px(30))
	l.parse = box(right-px(84), row2, px(84), px(30))
	row3 := row2 + px(40)
	l.overwriteBox = box(left, row3, px(160), px(24))
	l.summary = box(left+px(172), row3, px(260), px(24))
	l.legend = box(right-px(230), row3, px(230), px(24))
	l.tableHeader = box(left, row3+px(30), right-left, px(24))
	footerTop := h - l.footerH
	tableTop := l.tableHeader.Bottom + px(2)
	l.tableBody = box(left, tableTop, right-left, max(0, footerTop-px(8)-tableTop))
	l.importBtn = box(right-px(110), footerTop+(l.footerH-px(32))/2, px(110), px(32))
	l.cancel = box(l.importBtn.Left-px(8)-px(80), l.importBtn.Top, px(80), px(32))
	l.error = box(left, footerTop, max(0, l.cancel.Left-px(12)-left), l.footerH)
	return l
}

// sshConfigColumns 返回表格列宽（Host / HostName / User / Port / 认证 / IdentityFile / ProxyJump / 状态）。
func (d *nativeWindow) sshConfigColumns(total int32) []int32 {
	px := d.px
	cols := []int32{px(118), px(140), px(64), px(44), px(48), px(160), px(88)}
	sum := int32(0)
	for _, w := range cols {
		sum += w
	}
	return append(cols, max(px(90), total-sum))
}

// sshConfigVisibleRows 返回表格当前可完整展示的行数。
func (d *nativeWindow) sshConfigVisibleRows() int {
	l := d.sshConfigModalLayout()
	rowH := d.px(sshConfigRowH)
	if rowH <= 0 || l.tableBody.Bottom <= l.tableBody.Top {
		return 0
	}
	return int((l.tableBody.Bottom - l.tableBody.Top) / rowH)
}

func (d *nativeWindow) sshConfigClampScroll() {
	st := &d.app.ssh.configImport
	visible := d.sshConfigVisibleRows()
	maxScroll := max(0, len(st.rows)-visible)
	st.scroll = max(0, min(st.scroll, maxScroll))
}

func (d *nativeWindow) sshConfigModalWheel(delta int32) {
	st := &d.app.ssh.configImport
	step := 3
	if delta > 0 {
		step = -3
	}
	st.scroll += step
	d.sshConfigClampScroll()
	d.invalidateSSHConfigModal()
}

// ---------- 绘制 ----------

func (d *nativeWindow) paintSSHConfigImportModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	m := &d.modal
	st := &d.app.ssh.configImport
	l := d.sshConfigModalLayout()
	if m.configHits == nil {
		m.configHits = map[string]wapi.RECT{}
	}
	p.textLeft(dc, box(px(20), px(18), r.Right-px(72), px(30)), p.panelTitle, pal.Text, m.title)
	drawCrispHLine(p, dc, px(18), l.headerH, r.Right-px(18), pal.Border)

	// 路径行
	p.textLeft(dc, box(px(20), l.pathShell.Top, px(76)-px(10), px(30)), p.table, pal.Text2, "配置文件")
	d.paintModalFieldShell(dc, l.pathShell, m.configFocusedKey == "path", px)
	d.paintConnOutlineBtn(dc, l.browse, "浏览…", pal)
	m.configHits["browse"] = l.browse

	// 分组 / 环境 / 解析
	p.textLeft(dc, box(px(20), l.groupShell.Top, px(76)-px(10), px(30)), p.table, pal.Text2, "导入分组")
	d.paintModalFieldShell(dc, l.groupShell, m.configFocusedKey == "group", px)
	p.textLeft(dc, l.envLabel, p.table, pal.Text2, "环境")
	d.paintConnSegmented(dc, "sshConfigEnv", l.envSeg, []string{"生产", "测试", "开发", "自定义"},
		envSegmentIndex(st.env), pal)
	d.paintConnOutlineBtn(dc, l.parse, "解析预览", pal)
	m.configHits["parse"] = l.parse

	// 覆盖开关 + 摘要 + 图例
	check := box(l.overwriteBox.Left, l.overwriteBox.Top+px(4), px(15), px(15))
	aaFillRoundRect(dc, p, check, px(4), condU32(st.overwrite, pal.Accent, pal.Surface))
	aaStrokeRoundRect(dc, p, check, px(4), condU32(st.overwrite, pal.Accent, pal.BorderStrong), 1)
	if st.overwrite {
		aaLine(dc, check.Left+px(3), check.Top+px(7), check.Left+px(6), check.Bottom-px(4), themeWhite, 1.4)
		aaLine(dc, check.Left+px(6), check.Bottom-px(4), check.Right-px(3), check.Top+px(4), themeWhite, 1.4)
	}
	p.textLeft(dc, box(check.Right+px(8), l.overwriteBox.Top, l.overwriteBox.Right-check.Right-px(8), px(24)),
		p.table, pal.Text, "覆盖已存在主机")
	m.configHits["overwrite"] = l.overwriteBox
	plan := d.sshConfigPlan()
	summary := fmt.Sprintf("解析 %d 项 · 将导入 %d 台", len(st.rows), plan.imported)
	p.textLeft(dc, l.summary, p.status, pal.Text2, summary)
	d.paintSSHEnvLegend(dc, l.legend)

	// 表头
	cols := d.sshConfigColumns(l.tableHeader.Right - l.tableHeader.Left)
	headers := []string{"Host", "HostName", "User", "Port", "认证", "IdentityFile", "ProxyJump", "状态"}
	p.fillRect(dc, l.tableHeader, pal.Surface2)
	x := l.tableHeader.Left
	for i, head := range headers {
		w := cols[i]
		p.textLeft(dc, box(x+px(4), l.tableHeader.Top, w-px(8), l.tableHeader.Bottom-l.tableHeader.Top),
			p.status, pal.Text3, head)
		x += w
	}

	// 行
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(l.tableBody.Left), uintptr(l.tableBody.Top),
			uintptr(l.tableBody.Right), uintptr(l.tableBody.Bottom))
		defer gdiRestoreDC.Call(dc, saved)
	}
	d.sshConfigClampScroll()
	m.configRows = m.configRows[:0]
	rowH := px(sshConfigRowH)
	for i := st.scroll; i < len(st.rows); i++ {
		y := l.tableBody.Top + int32(i-st.scroll)*rowH
		if y+rowH > l.tableBody.Bottom {
			break
		}
		row := st.rows[i]
		rect := box(l.tableBody.Left, y, l.tableBody.Right-l.tableBody.Left, rowH)
		m.configRows = append(m.configRows, rect)
		if i%2 == 1 {
			p.fillRect(dc, rect, pal.Surface2)
		}
		boxRect := box(rect.Left+px(4), rect.Top+(rowH-px(14))/2, px(14), px(14))
		aaFillRoundRect(dc, p, boxRect, px(3), condU32(row.include, pal.Accent, pal.Surface))
		aaStrokeRoundRect(dc, p, boxRect, px(3), condU32(row.include, pal.Accent, pal.BorderStrong), 1)
		if row.include {
			aaLine(dc, boxRect.Left+px(3), boxRect.Top+px(6), boxRect.Left+px(6), boxRect.Bottom-px(3), themeWhite, 1.3)
			aaLine(dc, boxRect.Left+px(6), boxRect.Bottom-px(3), boxRect.Right-px(3), boxRect.Top+px(3), themeWhite, 1.3)
		}
		auth := "密码"
		if row.authKind == sshAuthKey {
			auth = "私钥"
		}
		status, statusInk := "将导入", pal.Text2
		if !row.include {
			status, statusInk = "跳过", pal.Text3
		} else if row.conflict != "" {
			status, statusInk = "已存在", c.Warning
			if st.overwrite && row.conflict == "name" {
				if idx := sshConfigExistingNameIndex(d.app.ssh.hosts, row.name); idx >= 0 {
					old := d.app.ssh.hosts[idx]
					var changes []string
					if old.host != row.hostName {
						changes = append(changes, "地址")
					}
					if old.user != row.user {
						changes = append(changes, "用户")
					}
					if old.port != row.port {
						changes = append(changes, "端口")
					}
					if old.env != st.env {
						changes = append(changes, "环境")
					}
					if len(changes) > 0 {
						status = "改" + strings.Join(changes, "/")
					}
				}
			}
		}
		values := []string{row.name, row.hostName, row.user, row.port, auth, row.keyPath, row.proxyJump, status}
		cx := rect.Left
		for ci, value := range values {
			w := cols[ci]
			textX, textW := cx+px(4), max(0, w-px(8))
			if ci == 0 {
				textX, textW = cx+px(22), max(0, w-px(26))
			}
			ink := pal.Text
			if ci == 7 {
				ink = statusInk
			}
			p.textLeft(dc, box(textX, rect.Top, textW, rowH),
				p.status, ink, ellipsize(dc, p.status, value, textW))
			cx += cols[ci]
		}
	}

	// 底部：错误/摘要 + 取消/导入
	footerTop := m.height - l.footerH
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	if st.err != "" {
		p.textLeft(dc, l.error, p.status, pal.RedHard, ellipsize(dc, p.status, st.err, l.error.Right-l.error.Left))
	} else {
		note := ""
		if len(st.skipped) > 0 {
			note += fmt.Sprintf("通配符跳过 %d 项", len(st.skipped))
		}
		if len(st.warnings) > 0 {
			if note != "" {
				note += " · "
			}
			note += fmt.Sprintf("警告 %d 条", len(st.warnings))
		}
		if plan.skipped > 0 {
			if note != "" {
				note += " · "
			}
			note += fmt.Sprintf("跳过 %d 项", plan.skipped)
		}
		if note != "" {
			p.textLeft(dc, l.error, p.status, pal.Text3, ellipsize(dc, p.status, note, l.error.Right-l.error.Left))
		}
	}
	d.paintConnOutlineBtn(dc, l.cancel, "取消", pal)
	m.configHits["cancel"] = l.cancel
	label := "导入"
	if plan.imported > 0 {
		label = fmt.Sprintf("导入 %d 台", plan.imported)
	}
	importFill := pal.Accent
	importInk := themeWhite
	if plan.imported == 0 {
		importFill = pal.Border
		importInk = pal.Text3
	}
	aaFillRoundRect(dc, p, l.importBtn, px(7), importFill)
	p.textCenter(dc, l.importBtn, p.bodyStrong, importInk, label)
	m.configHits["import"] = l.importBtn
	m.sshBodyRect = l.body
}

// ---------- 命中与交互 ----------

func (d *nativeWindow) invalidateSSHConfigModal() {
	if d.modal.kind == modalSSHConfigImport && d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) sshConfigModalClick(x, y int32) bool {
	m := &d.modal
	st := &d.app.ssh.configImport
	if hit, ok := m.configHits["cancel"]; ok && inside(hit, x, y) {
		d.closeModal()
		return true
	}
	if hit, ok := m.configHits["import"]; ok && inside(hit, x, y) {
		d.sshConfigConfirmImport()
		return true
	}
	if hit, ok := m.configHits["browse"]; ok && inside(hit, x, y) {
		d.sshConfigBrowse()
		return true
	}
	if hit, ok := m.configHits["parse"]; ok && inside(hit, x, y) {
		d.sshConfigParseFromEdits()
		return true
	}
	if hit, ok := m.configHits["overwrite"]; ok && inside(hit, x, y) {
		d.sshConfigCommitEdits()
		st.overwrite = !st.overwrite
		d.sshConfigRefreshJumps()
		d.invalidateSSHConfigModal()
		return true
	}
	if rects, ok := m.connSegRects["sshConfigEnv"]; ok {
		for i, r := range rects {
			if inside(r, x, y) {
				d.sshConfigCommitEdits()
				st.env = envSegmentValue(i)
				st.envSet = true
				d.invalidateSSHConfigModal()
				return true
			}
		}
	}
	l := d.sshConfigModalLayout()
	if inside(l.tableBody, x, y) {
		rowH := d.px(sshConfigRowH)
		if rowH > 0 {
			idx := st.scroll + int((y-l.tableBody.Top)/rowH)
			if idx >= 0 && idx < len(st.rows) {
				d.sshConfigCommitEdits()
				st.rows[idx].include = !st.rows[idx].include
				d.sshConfigRefreshJumps()
				d.invalidateSSHConfigModal()
				return true
			}
		}
	}
	return false
}

// sshConfigParseFromEdits 提交路径/分组编辑框并重新解析预览。
func (d *nativeWindow) sshConfigParseFromEdits() {
	d.sshConfigCommitEdits()
	st := &d.app.ssh.configImport
	d.sshConfigLoadPreview(st.path)
	d.invalidateSSHConfigModal()
}

// sshConfigBrowse 通过系统文件选择框更换配置文件。
func (d *nativeWindow) sshConfigBrowse() {
	st := &d.app.ssh.configImport
	dir := ""
	if st.path != "" {
		dir = filepath.Dir(st.path)
	} else {
		dir = sshKeyInitialDir()
	}
	path, ok := pickSSHConfigFile(d.fileDialogOwner(), dir)
	if !ok || path == "" {
		return
	}
	st.path = path
	for i, key := range d.modal.configFieldKeys {
		if key == "path" && i < len(d.modal.configEdits) && d.modal.configEdits[i] != 0 {
			wapi.SendMessageW(d.modal.configEdits[i], 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(path))))
			d.modal.configFocusedKey = "path"
		}
	}
	d.sshConfigLoadPreview(path)
	d.invalidateSSHConfigModal()
}

// sshConfigConfirmImport 确认导入：一次性原子写回 ssh_hosts.json，失败保留原文件。
func (d *nativeWindow) sshConfigConfirmImport() bool { return d.sshConfigApply(d.confirmAction) }
func (d *nativeWindow) sshConfigApply(confirm func(string, string, string) bool) bool {
	st := &d.app.ssh.configImport
	if !st.open {
		return false
	}
	d.sshConfigCommitEdits()
	st.err = ""
	if !st.parsed || st.parsedPath != st.path {
		if !d.sshConfigLoadPreview(st.path) {
			d.invalidateSSHConfigModal()
			return false
		}
	}
	plan := d.sshConfigPlan()
	if plan.imported == 0 {
		st.err = "没有可导入的主机（已存在项已跳过）"
		d.invalidateSSHConfigModal()
		return false
	}
	var prod []string
	for i, idx := range plan.rowHost {
		next := plan.hosts[idx]
		pj := strings.TrimSpace(st.rows[i].proxyJump)
		if pj != "" && !strings.EqualFold(pj, "none") {
			if next.JumpHostID == "" || strings.Contains(pj, ",") {
				st.err = "无法解析跳板机：" + pj
				d.invalidateSSHConfigModal()
				return false
			}
			for _, hop := range plan.hosts {
				if hop.id != next.JumpHostID {
					continue
				}
				alias := sshConfigJumpAlias(pj)
				if pj != alias && pj != hop.user+"@"+alias && pj != alias+":"+hop.port && pj != hop.user+"@"+alias+":"+hop.port {
					st.err = "跳板机用户或端口不匹配：" + pj
					d.invalidateSSHConfigModal()
					return false
				}
			}
		}
		if err := sshJumpChainValid(plan.hosts, next.id, next.JumpHostID); err != nil {
			st.err = err.Error()
			d.invalidateSSHConfigModal()
			return false
		}
		if idx < len(d.app.ssh.hosts) {
			old := d.app.ssh.hosts[idx]
			if old.env == envProd {
				prod = append(prod, old.name+" · "+sshDisplayAddress(old)+" → "+sshDisplayAddress(next)+" · "+next.env.riskLabel())
			}
		}
	}
	if len(prod) > 0 && !confirm("覆盖生产主机", "以下生产资产将被修改，地址或用户改变后需重新配置凭据。\n"+strings.Join(prod, "\n"), "确认覆盖") {
		return false
	}
	if err := d.saveSSHHostList(plan.hosts); err != nil {
		st.err = "无法保存 SSH 主机，原有配置已保留"
		d.invalidateSSHConfigModal()
		return false
	}
	d.app.ssh.hosts = plan.hosts
	if d.sshLive != nil {
		d.sshLive.refreshHosts()
	}
	if d.app.ssh.hostSel < 0 && len(plan.hosts) > 0 {
		d.app.ssh.hostSel = 0
	}
	imported, skipped := plan.imported, plan.skipped
	if d.modal.kind == modalSSHConfigImport && d.modal.hwnd != 0 {
		d.closeModal()
	} else {
		d.app.ssh.configImport = sshConfigImportState{}
	}
	msg := fmt.Sprintf("已导入 %d 台主机", imported)
	if skipped > 0 {
		msg += fmt.Sprintf("，跳过 %d 项", skipped)
	}
	d.setToast(msg)
	d.invalidate()
	return true
}
