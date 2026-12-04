package main

// proc_debug_windows.go · 「执行存储过程」可视化调试弹窗（托管于 ModalDialogFrame）。
//
// 严格对齐 conn_dialog_modal_windows.go 范式：ModalDialogFrame 底座（无 TOPMOST）、
// 无边框 EDIT + 聚焦环、按钮 WM_LBUTTONDOWN 捕获 / WM_LBUTTONUP 提交、
// 原生 EDIT 严格裁剪到 bodyViewport（越界隐藏防穿透）、关闭成对释放全部资源。

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// procDebugState 保存一次调试会话的全部状态。
type procDebugState struct {
	connID   string
	connName string
	database string
	schema   string
	dialect  string // core.Driver 字符串
	assetID  string

	procs       []browse.ProcSummary
	filtered    []int // 下标指向 procs
	filter      string
	listOpen    bool
	listSel     int // 高亮项在 filtered 中的下标
	listStart   int
	listLoading bool
	listErr     string

	selected     browse.ProcSummary
	paramRequest uint64
	paramsReady  bool
	paramsErr    string
	searchIME    bool

	params     []browse.ProcParam
	values     map[string]string // 参数名 -> 用户填值
	nulls      map[string]bool   // 参数名 -> 勾选 NULL
	preview    string
	previewErr string
	status     string

	policy EffectiveReadOnlyPolicy
	curKey string

	// 会话内参数记忆：键 = conn|db|schema|pkg|proc，值 = 该过程上次填值。
	remembered map[string]map[string]string
}

// procDebugTarget 冻结的执行上下文（对象树右键绝不篡改当前激活标签绑定库）。
// procDebugOpenToolbar 是 SQL 编辑器工具栏入口。
func (d *nativeWindow) procDebugOpenToolbar() {
	s := d.app.currentSession()
	if s == nil || !d.hasSQLExplorer() || d.live == nil {
		d.setToast("请先绑定在线数据库连接后再调试存储过程")
		return
	}
	ctx := d.tabContextOf(s)
	if ctx.ConnID == "" {
		d.setToast("请先绑定在线数据库连接后再调试存储过程")
		return
	}
	rec, ok := d.connections().Get(ctx.ConnID)
	if !ok || !rec.Online {
		d.setToast("当前标签连接未在线，请先连接数据库")
		return
	}
	st := &procDebugState{
		connID: ctx.ConnID, connName: rec.Name, database: ctx.Database, schema: ctx.Schema,
		dialect: string(driverFromLabel(rec.Driver)), assetID: ctx.ConnID,
		values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
		listSel: -1,
	}
	st.policy = d.ResolveEffectiveReadOnly(s, rec)
	d.openProcDebugModal(st)
}

// procDebugOpenNode 是对象浏览器右键入口，锁定该过程所属上下文并立即拉参数。
func (d *nativeWindow) procDebugOpenNode(s *session, n *explorerNode) {
	if n == nil || n.entry.Kind != browse.ExplorerProcedure {
		return
	}
	scope := n.entry
	rec, ok := d.connections().Get(n.asset)
	if !ok {
		d.setToast("无法确认该过程所属连接")
		return
	}
	st := &procDebugState{
		connID: n.asset, connName: rec.Name, database: firstNonEmpty(scope.Database, rec.Database),
		schema: scope.Schema, dialect: string(driverFromLabel(rec.Driver)), assetID: n.asset,
		values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
		listSel: -1,
	}
	st.policy = d.ResolveEffectiveReadOnly(s, rec)
	// 预选该过程；Oracle 包内过程的包名记在 Parent，精确回填为 ProcSummary.Package。
	preselected := procSummaryFromNode(scope, rec.Driver)
	d.openProcDebugModal(st)
	d.procDebugSelectProc(&preselected)
}

// procSummaryFromNode 从 explorer 节点快照还原过程摘要；Oracle 包内过程 Parent 即包名。
func procSummaryFromNode(scope browse.ExplorerEntry, driverLabel string) browse.ProcSummary {
	ps := browse.ProcSummary{Schema: scope.Schema, Name: scope.Name}
	if driverFromLabel(driverLabel) == core.DriverOracle && scope.Parent != "" && !strings.EqualFold(scope.Parent, scope.Schema) {
		ps.Package = scope.Parent
	}
	return ps
}

// driverFromLabel 将连接驱动标签归一为 core.Driver。
func driverFromLabel(label string) core.Driver {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "mssql", "sql server":
		return core.DriverMSSQL
	case "mysql", "mariadb":
		return core.DriverMySQL
	case "oracle", "ora":
		return core.DriverOracle
	default:
		return core.DriverPostgres
	}
}

// openProcDebugModal 创建 ModalDialogFrame（modalProcDebug 种类）。
func (d *nativeWindow) openProcDebugModal(st *procDebugState) {
	if d == nil || d.hwnd == 0 || st == nil || !ensureModalClass(d.instance) {
		return
	}
	d.closeModal()
	d.clearToast()
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	cw, ch := client.Right, client.Bottom
	if cw <= 0 || ch <= 0 {
		return
	}
	width := d.px(680)
	desired := d.px(620)
	maxH := int32(float64(ch) * 0.85)
	height := desired
	if height > maxH && maxH > 0 {
		height = maxH
	}
	cardLocal := box((cw-width)/2, (ch-height)/2, width, height)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "", 0x80000000,
		origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", modalWindowStyle(),
		x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			destroyWindowW.Call(backdrop)
		}
		return
	}
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalProcDebug, title: "执行存储过程", pressed: -1, hover: -1, proc: st,
	}
	modalOwners.Store(hwnd, d)
	d.procBuildSearch()
	d.procBuildEdits()
	d.procDebugApplyFilter()
	d.procLayoutEdits()
	applyPopupRegion(hwnd, width, height, d.px(10))
	enableWindow.Call(d.hwnd, 0)
	if backdrop != 0 {
		showWindowNative.Call(backdrop, 4)
	}
	d.showModalFirstFrame(hwnd, x, y, d.modal.width, d.modal.height, func(dc uintptr) {
		d.paintModal(dc)
	})
	wapi.SetForegroundWindow(hwnd)
	if d.modal.edit != 0 {
		wapi.SetFocus(d.modal.edit)
	}
	// 异步拉取清单。
	d.procDebugLoadProcs(st)
}

// procDebugLoadProcs 在后台拉取过程清单（5s 超时由 workbench 服务保证）。
func (d *nativeWindow) procDebugLoadProcs(st *procDebugState) {
	if d.live == nil || st == nil || st.listLoading {
		return
	}
	target, secrets, err := d.procDebugTargetSecrets(st)
	if err != nil {
		st.listErr = err.Error()
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	st.listLoading = true
	st.listErr = ""
	invalidatePopup(d.modal.hwnd, nil)
	req := browse.ProcRequest{Database: st.database, Schema: st.schema}
	live := d.live
	go func() {
		procs, lerr := live.ListProcedures(context.Background(), target, secrets, req)
		d.postToUI(func() {
			if d.modal.kind != modalProcDebug || d.modal.proc != st {
				return
			}
			st.listLoading = false
			if lerr != nil {
				st.listErr = lerr.Error()
			} else {
				st.procs = procs
				d.procDebugApplyFilter()
			}
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

func (d *nativeWindow) procDebugTargetSecrets(st *procDebugState) (core.Target, core.Secrets, error) {
	if d.live == nil || d.live.assets == nil || d.live.creds == nil {
		return core.Target{}, nil, core.NewError(core.ErrState, "proc.target", "连接服务未就绪", nil)
	}
	rec, ok := d.live.assets.Get(core.AssetID(st.assetID))
	if !ok {
		return core.Target{}, nil, core.NewError(core.ErrNotFound, "proc.target", "连接不存在", nil)
	}
	target := rec.Target()
	target.Database = firstNonEmpty(st.database, target.Database)
	target.Schema = st.schema
	secrets, err := d.live.creds.Resolve(context.Background(), target.CredentialRef)
	if err != nil {
		return core.Target{}, nil, err
	}
	return target, secrets, nil
}

// procDebugApplyFilter 依据 filter 计算 filtered 下标。
func (d *nativeWindow) procDebugApplyFilter() {
	st := d.modal.proc
	if st == nil {
		return
	}
	needle := strings.ToLower(strings.TrimSpace(st.filter))
	idx := make([]int, 0, len(st.procs))
	for i := range st.procs {
		name := strings.ToLower(st.procs[i].Schema + "." + st.procs[i].Display())
		if needle == "" || fuzzyMatchProc(needle, name) {
			idx = append(idx, i)
		}
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return strings.ToLower(st.procs[idx[a]].Display()) < strings.ToLower(st.procs[idx[b]].Display())
	})
	st.filtered = idx
	st.listStart = 0
	st.listSel = -1
	if len(idx) > 0 {
		st.listSel = 0
	}
}

// fuzzyMatchProc 简单的子序列模糊匹配（支持 1000+ 流畅过滤）。
func fuzzyMatchProc(needle, hay string) bool {
	if needle == "" {
		return true
	}
	ni := 0
	nr := []rune(needle)
	for _, r := range hay {
		if ni < len(nr) && unicode.ToLower(r) == nr[ni] {
			ni++
			if ni == len(nr) {
				return true
			}
		}
	}
	return false
}

// procDebugCurrent 返回当前选中过程。
func (d *nativeWindow) procDebugCurrent(st *procDebugState) (browse.ProcSummary, bool) {
	if st == nil || st.selected.Name == "" {
		return browse.ProcSummary{}, false
	}
	return st.selected, true
}
