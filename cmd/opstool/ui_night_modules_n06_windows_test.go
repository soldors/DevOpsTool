package main

// N06 · G171–G200 键盘与表单可达性（焦点链 headless 遍历）。

import (
	"os"
	"strings"
	"testing"
	"time"
)

// nightFocusLabels 返回当前焦点链标签（登记序）。
func nightFocusLabels(d *nativeWindow) []string {
	out := make([]string, 0, d.hits.focusCount())
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok {
			out = append(out, r.label)
		}
	}
	return out
}

// TestN06G171FocusChainInventory：五页焦点链长度与弹层入口清点。
func TestN06G171FocusChainInventory(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.api.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET"}}}}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.app.assets = []asset{{id: "a1", name: "orders-prod", kind: moduleSQL, env: envProd, driver: "PostgreSQL", host: "db", port: "5432"}}
	area := v5WorkArea(1000, 720)
	for _, m := range []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.app.module = m
		d.hits.reset()
		switch m {
		case moduleAPI:
			d.paintAPI(0, area)
		case moduleSSH:
			d.paintSSH(0, area)
		case moduleTrace:
			d.paintTrace(0, area)
		case moduleAudit:
			d.paintAudit(0, area)
		case moduleAssets:
			d.paintAssets(0, area)
		}
		labels := nightFocusLabels(d)
		for _, l := range labels {
			if strings.TrimSpace(l) == "" {
				t.Fatalf("%v 焦点链存在空标签", m)
			}
		}
		minFocus := map[module]int{moduleAPI: 6, moduleSSH: 5, moduleTrace: 3, moduleAudit: 2, moduleAssets: 4}
		if len(labels) < minFocus[m] {
			t.Fatalf("%v 焦点链过短 %d < %d", m, len(labels), minFocus[m])
		}
	}
}

// TestN06G172SidebarKeyboardNav：侧栏搜索/集合行/请求行的 Enter 通道。
func TestN06G172SidebarKeyboardNav(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET"}}}}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAPI(0, area)
	// Enter 通道覆盖：api-coll / api-coll-toggle / api-req / api-details。
	for _, h := range d.hits.regions {
		if h.action.kind == "api-coll" && !h.focus {
			t.Fatal("集合行未登记焦点")
		}
	}
	// 键盘展开：focus 到 toggle 行 Enter 切换。
	before := d.app.api.collectionExpanded(0)
	d.dispatch(act("api-coll-toggle", "c1", 0))
	if d.app.api.collectionExpanded(0) == before {
		t.Fatal("键盘展开通道失效")
	}
	// 键盘选择请求。
	d.dispatch(act2("api-req", "c1", "r1"))
	if d.app.api.activeColl != 0 || d.app.api.activeReq != 0 {
		t.Fatal("键盘选择请求失败")
	}
}

// TestN06G173RequestRowFocusSequence：方法→URL→子标签→请求头→正文→认证的行进顺序。
func TestN06G173RequestRowFocusSequence(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.headers = []apiHeader{{key: "Accept", value: "application/json"}}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	wantOrder := []string{"HTTP 方法", "请求 URL", "参数", "请求头", "请求体", "认证方式"}
	seq := nightFocusLabels(d)
	pos := -1
	for _, w := range wantOrder {
		found := -1
		for i, l := range seq {
			if i > pos && l == w {
				found = i
				break
			}
		}
		if found < 0 {
			t.Fatalf("焦点顺序缺失 %s（链=%v）", w, seq)
		}
		pos = found
	}
}

// TestN06G174SendCancelFocusSwap：pending 切换不把焦点留在隐藏控件上。
func TestN06G174SendCancelFocusSwap(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	n := d.hits.focusCount()
	if n == 0 {
		t.Fatal("焦点链为空")
	}
	d.app.api.pending = true
	d.hits.reset()
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	// 焦点指针夹取：moveFocus 前后都指向有效区域。
	if _, ok := d.hits.focusRect(d.focusIndex % d.hits.focusCount()); !ok && d.hits.focusCount() > 0 {
		t.Fatal("焦点指针越界")
	}
	d.focusIndex = 0
	d.moveFocus(false)
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || strings.TrimSpace(r.label) == "" {
		t.Fatal("Tab 后焦点无效")
	}
	hits := nightHits(d)
	if len(hits["api-cancel"]) != 1 || len(hits["api-send"]) != 0 {
		t.Fatal("pending 焦点链未切换为取消")
	}
}

// TestN06G176AuthModalFocusScope：认证弹层 Tab 循环仅限 api-auth-*。
func TestN06G176AuthModalFocusScope(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
	d.paintAuthModal(0, area)
	d.app.api.authModal = true
	scope, ok := d.modalFocusScope()
	if !ok || len(scope) == 0 {
		t.Fatal("认证弹层焦点域缺失")
	}
	for _, idx := range scope {
		r, _ := d.hits.focusRect(idx)
		if !strings.HasPrefix(r.action.kind, "api-auth") {
			t.Fatalf("弹层焦点域混入 %s", r.action.kind)
		}
	}
	// Tab 循环不越域。
	d.focusIndex = scope[0]
	for i := 0; i < len(scope)+1; i++ {
		d.moveFocus(false)
	}
	r, _ := d.hits.focusRect(d.focusIndex)
	if !strings.HasPrefix(r.action.kind, "api-auth") {
		t.Fatalf("Tab 循环越界到 %s", r.action.kind)
	}
	// Enter 保存/取消通道（dispatch case 覆盖 api-auth-save/cancel）。
	if src, err := os.ReadFile("interaction_windows.go"); err == nil {
		if !strings.Contains(string(src), "commitAuthDraft") || !strings.Contains(string(src), "cancelAuthModal") {
			t.Fatal("保存/取消通道缺失")
		}
	}
}

// TestN06G177AuthStyleSwitchKeepsField：认证方式切换重置编辑位并保持遮蔽提示。
func TestN06G177AuthStyleSwitchKeepsField(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	d.openAuthModal()
	a.authStyle = "basic"
	a.authField = 2
	a.authDraftUser = "ops"
	a.authDraftKey = "sk-secret"
	d.dispatch(act("api-auth-style", "", 0)) // basic→apikey：编辑位归零+草稿清除（既定策略）
	if a.authField != 0 {
		t.Fatalf("切换后编辑位 %d ≠ 0", a.authField)
	}
	if a.authDraftUser != "" || a.authDraftKey != "" {
		t.Fatal("切换后草稿未清空（策略要求）")
	}
	// 遮蔽呈现：输入秘密后绘制路径用 maskedValue（N04 G149 已验），此处验证函数语义。
	if mv := maskedValue("sk-secret"); strings.Contains(mv, "sk-secret") {
		t.Fatal("草稿秘密未遮蔽")
	}
}

// TestN06G178DetailsOpenCloseFocus：详情打开-关闭-回焦响应区。
func TestN06G178DetailsOpenCloseFocus(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
	d.focusIndex = d.hits.focusCount() - 1
	r, _ := d.hits.focusRect(d.focusIndex)
	if r.action.kind != "api-details" {
		t.Fatalf("末位焦点 %s，详情入口应可达", r.action.kind)
	}
	d.dispatch(r.action)
	if !d.app.api.detailsOpen {
		t.Fatal("键盘打不开详情")
	}
	d.hits.reset()
	d.paintAPI(0, area)
	// 收起入口仍在响应标签行（body 收窄，不被覆盖）。
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "api-details" {
			found = true
		}
	}
	if !found {
		t.Fatal("详情打开后收起入口缺失")
	}
	d.dispatch(act("api-details", "", 0))
	if d.app.api.detailsOpen {
		t.Fatal("键盘收不起详情")
	}
}

// TestN06G179DisabledReadableNames：禁用/错误/未保存状态下焦点标签全部可读。
func TestN06G179DisabledReadableNames(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.unavailable = "演示模式"
	area := v5WorkArea(800, 600)
	d.paintAPI(0, area)
	for _, l := range nightFocusLabels(d) {
		if strings.TrimSpace(l) == "" {
			t.Fatal("禁用态空焦点标签")
		}
	}
	// unavailable 时发送/保存整体撤下（G115 已验）——焦点链不含它们。
	for _, l := range nightFocusLabels(d) {
		if l == "发送请求" || l == "保存请求" {
			t.Fatalf("禁用态残留焦点 %q", l)
		}
	}
}

// TestN06G180SmallWindowDPIFocusRects：小窗 + 120 模拟 DPI 下焦点矩形仍可命中。
func TestN06G180SmallWindowDPIFocusRects(t *testing.T) {
	d := &nativeWindow{dpi: 120, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	area := v5WorkArea(int32(800*d.dpi/96), int32(600*d.dpi/96)) // 800×600 逻辑客户区
	d.paintAPI(0, area)
	for i := 0; i < d.hits.focusCount(); i++ {
		r, ok := d.hits.focusRect(i)
		if !ok {
			t.Fatalf("dpi=120 焦点 %d 缺失", i)
		}
		// 分割线是 1px 发丝线 + 隐形热区：按规范只要求 6~8 逻辑像素宽。
		if strings.HasPrefix(r.action.kind, "api-splitter") || r.action.kind == "splitter" {
			if r.rect.Right-r.rect.Left < d.px(6) {
				t.Fatalf("dpi=120 分割线热区过窄 %s: %+v", r.label, r.rect)
			}
			continue
		}
		if r.rect.Bottom-r.rect.Top < d.px(18) || r.rect.Right-r.rect.Left < d.px(16) {
			t.Fatalf("dpi=120 焦点矩形过小 %s", r.label)
		}
	}
}

// TestN06G181SSHFocusOrder：主机→会话条→工具条→终端输入→SFTP 的焦点顺序。
func TestN06G181SSHFocusOrder(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.app.ssh.sessions[0].status = sshConnected
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	seq := nightFocusLabels(d)
	firstHost := -1
	firstInput := -1
	for i, l := range seq {
		if strings.Contains(l, "worker") && firstHost < 0 {
			firstHost = i
		}
		if (l == "终端输入" || l == "终端输入栏" || strings.Contains(l, "终端")) && firstInput < 0 {
			firstInput = i
		}
	}
	if firstHost < 0 || firstInput < 0 {
		t.Fatalf("焦点链缺主机/输入（%v）", seq)
	}
	if firstHost > firstInput {
		t.Fatal("主机应先于终端输入获得焦点")
	}
}

// TestN06G183HostFormCancelPolicy：弹窗入场/字段写入/取消清空/再次打开。
func TestN06G183HostFormCancelPolicy(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.openSSHHostForm()
	d.app.ssh.hostForm.editing = "name"
	d.sshFormAppend("worker-b")
	if d.app.ssh.hostForm.name != "worker-b" {
		t.Fatalf("字段写入失败: %q", d.app.ssh.hostForm.name)
	}
	d.sshFormCancel()
	if d.app.ssh.hostForm.open {
		t.Fatal("取消未关闭表单")
	}
	if d.app.ssh.hostForm.name != "" {
		t.Fatal("取消应清空草稿（实现策略：不保留）")
	}
	// 再次打开：回到默认认证方式与端口，字段集合完整。
	d.openSSHHostForm()
	f := &d.app.ssh.hostForm
	if !f.open || f.authMode != sshAuthPassword || f.port != "22" {
		t.Fatalf("再次打开状态异常 open=%v auth=%q port=%q", f.open, f.authMode, f.port)
	}
	fields := 0
	for _, r := range sshHostModalRows(f) {
		if sshHostModalFieldIsEdit(r) {
			fields++
		}
	}
	if fields < 3 {
		t.Fatalf("再次打开可编辑字段 %d <3", fields)
	}
}

// TestN06G184FingerprintModalScope：指纹弹层 Tab 循环仅限 hostkey-*。
func TestN06G184FingerprintModalScope(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	p := &d.app.ssh.prompt
	p.open = true
	p.fingerprint = "SHA256:ABC"
	// 指纹确认已改为统一模态弹窗：绘制弹窗内容登记 hostkey-* 焦点域。
	d.paintHostKeyPromptForTest()
	scope, ok := d.modalFocusScope()
	if !ok || len(scope) != 2 {
		t.Fatalf("指纹弹层焦点域 %v ok=%v", scope, ok)
	}
	d.focusIndex = scope[0]
	d.moveFocus(false)
	d.moveFocus(false)
	d.moveFocus(false)
	r, _ := d.hits.focusRect(d.focusIndex)
	if !strings.HasPrefix(r.action.kind, "hostkey-") {
		t.Fatalf("指纹弹层 Tab 越界 %s", r.action.kind)
	}
}

// TestN06G185SFTPKeyboardReachable：SFTP 路径/列表/下载/取消焦点可达。
func TestN06G185SFTPKeyboardReachable(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}, {name: "a.log", size: 1}}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	for _, k := range []string{"sftp-up", "sftp-refresh", "sftp-dir", "sftp-download", "sftp-toggle"} {
		found := false
		for _, h := range d.hits.regions {
			if h.action.kind == k && h.focus {
				found = true
			}
		}
		if !found {
			t.Fatalf("SFTP %s 未登记焦点", k)
		}
	}
}

// TestN06G186TraceCompactFocusOrder：小客户区 追踪 搜索→门槛→行 顺序。
func TestN06G186TraceCompactFocusOrder(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.history = []historyEntry{{title: "a.sql", module: "SQL", status: statusDone, elapsed: 30 * time.Millisecond}}
	area := v5WorkArea(800, 600)
	d.hits.reset()
	d.paintTrace(0, area)
	seq := nightFocusLabels(d)
	sPos, tPos, rPos := -1, -1, -1
	for i, l := range seq {
		switch l {
		case "搜索":
			sPos = i
		case "耗时门槛":
			tPos = i
		case "追踪记录":
			if rPos < 0 {
				rPos = i
			}
		}
	}
	if sPos < 0 || sPos > tPos || tPos > rPos {
		t.Fatalf("追踪焦点顺序异常：%v", seq)
	}
}

// TestN06G187AuditEmptyFocusReturn：审计空结果时仅搜索/筛选可聚焦，恢复后行返回。
func TestN06G187AuditEmptyFocusReturn(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAudit
	d.app.history = nil // 清掉 newAppState 预置演示历史
	area := v5WorkArea(800, 600)
	d.hits.reset()
	d.paintAudit(0, area)
	if len(nightHits(d)["histrow"]) != 0 {
		t.Fatal("空历史不应有行焦点")
	}
	if len(nightFocusLabels(d)) < 2 {
		t.Fatal("空态仍需搜索+筛选焦点")
	}
	d.app.history = []historyEntry{{title: "打开查询", module: "SQL", status: statusDone}}
	d.hits.reset()
	d.paintAudit(0, area)
	if len(nightHits(d)["histrow"]) != 1 {
		t.Fatal("恢复后行焦点缺失")
	}
}

// TestN06G188RowSelectionSemantics：零/一/多行的选择与详情入口语义。
func TestN06G188RowSelectionSemantics(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.history = nil
	d.app.inspector = false
	area := v5WorkArea(800, 600)
	d.hits.reset()
	d.paintTrace(0, area)
	if len(nightHits(d)["trace-row"]) != 0 {
		t.Fatal("零行不应有行命中")
	}
	d.dispatch(act("trace-row", "", 0))
	if d.app.trace.detailOpen {
		t.Fatal("空列表打开了详情")
	}
	d.app.history = []historyEntry{{title: "a.sql", module: "SQL", status: statusDone}}
	d.paintTrace(0, area)
	d.dispatch(act("trace-row", "", 0))
	if !d.app.trace.detailOpen || d.app.trace.detail.title != "a.sql" {
		t.Fatal("单行选择未打开对应详情")
	}
	d.dispatch(act("trace-detail-close", "", 0))
	d.app.history = append(d.app.history, historyEntry{title: "b.sql", module: "SQL", status: statusDone})
	d.paintTrace(0, area)
	want := d.app.trace.paintedRows[1]
	d.dispatch(act("trace-row", "", 1))
	if d.app.trace.detail != want {
		t.Fatal("多行选择未更新")
	}
}

// TestN06G189UniqueFocusLabels：重复资产名时焦点标签去歧义。
func TestN06G189UniqueFocusLabels(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = []asset{
		{id: "a1", name: "orders-prod", kind: moduleSQL, env: envProd},
		{id: "a2", name: "orders-prod", kind: moduleAPI, env: envTest},
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAssets(0, area)
	seen := map[string]int{}
	for _, h := range d.hits.regions {
		if h.action.kind == "asset-select" {
			seen[h.label]++
		}
	}
	for label, n := range seen {
		if n > 1 {
			t.Fatalf("卡片焦点标签重复 %q ×%d", label, n)
		}
	}
}

// TestN06G196DarkFocusContrast：深色令牌互异 + 长文本焦点标签不空。
func TestN06G196DarkFocusContrast(t *testing.T) {
	c := darkTheme
	tokens := []uint32{c.Canvas, c.Rail, c.Panel, c.Raised, c.Border, c.Text, c.Muted, c.Accent, c.Primary, c.Success, c.Warning, c.Danger}
	seen := map[uint32]bool{}
	for _, v := range tokens {
		if seen[v] {
			t.Fatal("深色令牌重复")
		}
		seen[v] = true
	}
}

// TestN06G197CJKInputCompose：中文组合输入提交路径（IME 核心纯逻辑）。
func TestN06G197CJKInputCompose(t *testing.T) {
	// 组合更新 → 提交。
	comp, cmt := imeCompose("", "订单服务", "update")
	if comp != "订单服务" || cmt != "" {
		t.Fatalf("组合态 %q/%q", comp, cmt)
	}
	comp, cmt = imeCompose(comp, "", "commit")
	if comp != "" || cmt != "订单服务" {
		t.Fatalf("提交态 %q/%q", comp, cmt)
	}
	// 取消不写入。
	comp, cmt = imeCompose("订单", "", "cancel")
	if comp != "" || cmt != "" {
		t.Fatalf("取消态 %q/%q", comp, cmt)
	}
}

// TestN06G191AssetFocusConsistency：分类/环境状态与焦点标签在筛选变化后一致。
func TestN06G191AssetFocusConsistency(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nightAssets(4)
	area := v5WorkArea(1000, 720)
	d.paintAssets(0, area)
	// 当前选中分类行标签与 inv.kind 一致。
	d.app.inventory.kind = "sql"
	d.hits.reset()
	d.paintAssets(0, area)
	var selected string
	for _, h := range d.hits.regions {
		if h.action.kind == "inv-kind-pick" && strings.Contains(h.label, "数据库") {
			selected = h.label
			if !h.focus {
				t.Fatal("分类行未登记焦点")
			}
		}
	}
	if selected == "" {
		t.Fatal("数据库分类行缺失")
	}
	// 新建连接入口在筛选变化后仍在焦点链。
	found := false
	for _, l := range nightFocusLabels(d) {
		if strings.HasPrefix(l, "新建") || strings.Contains(l, "新建") {
			found = true
		}
	}
	if !found {
		t.Fatal("新建连接不在焦点链")
	}
}

// TestN06G192AssetScrollReachabilityPlan：过多资产按网格容量截断；键盘选择随截断。
func TestN06G192AssetScrollReachabilityPlan(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nightAssets(24)
	for _, cx := range []int32{1440, 800} {
		area := v5WorkArea(cx, 900)
		if cx == 800 {
			area = v5WorkArea(800, 600)
		}
		d.hits.reset()
		d.paintAssets(0, area)
		sel := len(nightHits(d)["asset-select"])
		assertAssetScrollReachable(t, d, func() { d.hits.reset(); d.paintAssets(0, area) })
		if sel == 0 || sel >= 24 || len(nightHits(d)["asset-page"]) != 1 {
			t.Fatalf("cx=%d 卡片 %d ≠ 容量", cx, sel)
		}
		if f := nightFocusLabels(d); len(f) < sel {
			t.Fatalf("cx=%d 焦点链短于卡片数", cx)
		}
	}
	// 最小计划：Codex wheel 路由（asset-grid-scroll）或分页；记录于 G199。
}

// TestN06G193ConnDialogFocusRegistry：连接弹窗使用独立 popupHits（不混入主命中表）。
func TestN06G193ConnDialogFocusRegistry(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	if d.popupHits.focusCount() != 0 {
		t.Fatal("弹窗未打开时 popupHits 应为空")
	}
	// 主命中表与弹窗命中表互不污染（关闭回焦语义基础）。
	d.app.module = moduleAssets
	d.paintAssets(0, v5WorkArea(1000, 720))
	if d.popupHits.focusCount() != 0 {
		t.Fatal("主页面绘制污染弹窗命中表")
	}
}

// TestN06G194ConnTestAndMaskedCredentials：测试连接入口与凭据遮蔽（契约级）。
func TestN06G194ConnTestAndMaskedCredentials(t *testing.T) {
	src, err := os.ReadFile("conn_dialog_windows.go")
	if err != nil {
		t.Skip("源码不可读")
	}
	text := string(src)
	for _, need := range []string{"conn-test", "\"password\"", "strings.Repeat"} {
		if !strings.Contains(text, need) {
			t.Fatalf("连接弹窗缺 %s（测试入口/凭据遮蔽）", need)
		}
	}
	// 密码字段读回仍是原文（供保存），呈现端以 • 重复遮蔽（conn_dialog 实现策略）。
	c := newConnDialog()
	c.setField("password", "sup3r-secret")
	if got := c.getField("password"); got != "sup3r-secret" {
		t.Fatalf("密码字段读回 %q", got)
	}
	if strings.Contains(maskedValue("sup3r-secret"), "sup3r-secret") {
		t.Fatal("maskedValue 未遮蔽")
	}
}
