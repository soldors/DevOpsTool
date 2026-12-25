package main

// proc_debug_windows.go · 「执行存储过程」可视化调试弹窗（托管于 ModalDialogFrame）。
//
// 严格对齐 conn_dialog_modal_windows.go 范式：ModalDialogFrame 底座（无 TOPMOST）、
// 无边框 EDIT + 聚焦环、按钮 WM_LBUTTONDOWN 捕获 / WM_LBUTTONUP 提交、
// 原生 EDIT 严格裁剪到 bodyViewport（越界隐藏防穿透）、关闭成对释放全部资源。

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// procDebugState 保存一次调试会话的全部状态。
type procDebugState struct {
	connID      string
	connName    string
	database    string
	schema      string
	dialect     string // core.Driver 字符串
	assetID     string
	openingNode *explorerNode
	execTarget  core.Target

	procs          []browse.ProcSummary
	procSource     *browse.ProcSummary
	procSearchKeys []string
	procOrder      []int
	listRequest    uint64
	loadTimeout    time.Duration
	filtered       []int // 下标指向 procs
	filter         string
	listOpen       bool
	listSel        int // 高亮项在 filtered 中的下标
	listStart      int
	listLoading    bool
	listErr        string
	listCancel     context.CancelFunc

	selected     browse.ProcSummary
	paramRequest uint64
	paramCancel  context.CancelFunc
	paramsReady  bool
	paramsErr    string
	searchIME    bool

	params     []browse.ProcParam
	values     map[string]string // 参数名 -> 用户填值
	nulls      map[string]bool   // 参数名 -> 勾选 NULL
	preview    string
	previewErr string
	execErr    string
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
	if s != nil && s.assetID != n.asset {
		s = nil
	}
	st.policy = d.ResolveEffectiveReadOnly(s, rec)
	node := *n
	node.entry.Database = st.database
	st.openingNode = &node
	// 预选该过程；Oracle 包内过程的包名记在 Parent，精确回填为 ProcSummary.Package。
	preselected := procSummaryFromNode(scope, rec.Driver)
	d.openProcDebugModal(st)
	d.procDebugSelectProc(&preselected)
}

// procSummaryFromNode 从 explorer 节点快照还原过程摘要；Oracle 包内过程 Parent 即包名。
func procSummaryFromNode(scope browse.ExplorerEntry, driverLabel string) browse.ProcSummary {
	ps := browse.ProcSummary{Schema: scope.Schema, Name: scope.Name}
	driver := driverFromLabel(driverLabel)
	if driver == core.DriverOracle && scope.Parent != "" && !strings.EqualFold(scope.Parent, scope.Schema) {
		ps.Package = scope.Parent
	}
	if driver == core.DriverPostgres {
		ps.OID, ps.Signature = scope.OID, scope.Signature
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
	d.ensureMainWindowVisibleForModal()
	st.execTarget, _ = d.procedureExecutionTarget(st)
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
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, height)
	cardLocal = box(x-origin.X, y-origin.Y, width, height)
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "", 0x80000000,
		origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		disableWindowTransitions(backdrop)
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch, false)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", modalWindowStyle(),
		x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
		}
		return
	}
	disableWindowTransitions(hwnd)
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
	procEnableWindow.Call(d.hwnd, 0)
	d.showModalPairFirstFrame(hwnd, backdrop, x, y, d.modal.width, d.modal.height, true, func(dc uintptr) {
		d.paintModal(dc)
	})
	wapi.SetForegroundWindow(hwnd)
	if d.modal.edit != 0 {
		wapi.SetFocus(d.modal.edit)
	}
	// 异步拉取清单。
	d.procDebugLoadProcs(st)
}

func (st *procDebugState) metadataTimeout() time.Duration {
	if st.loadTimeout > 0 {
		return st.loadTimeout
	}
	return 8 * time.Second
}

// A driver may block waiting for a cancellation acknowledgement. Only this
// monitor publishes to the UI. A late worker has one buffered slot to exit.
func awaitProcMetadata[T any](ctx context.Context, read func() (T, error)) (T, error) {
	type result struct {
		data T
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		data, err := read()
		ch <- result{data, err}
	}()
	select {
	case r := <-ch:
		if ctx.Err() == nil {
			return r.data, r.err
		}
	case <-ctx.Done():
	}
	var zero T
	return zero, ctx.Err()
}

func procReadTimedOut(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || core.IsKind(err, core.ErrTimeout)
}

// procDebugLoadProcs 在后台解析凭据并读取清单，关闭弹窗时取消。
func (d *nativeWindow) procDebugLoadProcs(st *procDebugState) {
	live := d.live
	if live == nil || st == nil || st.listLoading {
		return
	}
	st.listLoading = true
	st.listErr = ""
	invalidatePopup(d.modal.hwnd, nil)
	assetID := st.assetID
	req := browse.ProcRequest{Database: st.database, Schema: st.schema}
	ctx, cancel := context.WithTimeout(live.ctx, st.metadataTimeout())
	st.listCancel = cancel
	st.listRequest++
	request := st.listRequest
	go func() {
		defer cancel()
		procs, err := awaitProcMetadata(ctx, func() ([]browse.ProcSummary, error) {
			target, secrets, err := live.procDebugTarget(ctx, assetID, req.Database, req.Schema)
			if err != nil {
				return nil, err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return live.ListProcedures(ctx, target, secrets, req)
		})
		d.postToUI(func() {
			if d.modal.kind != modalProcDebug || d.modal.proc != st || st.listRequest != request {
				return
			}
			st.listCancel = nil
			st.listLoading = false
			if err != nil {
				st.listErr = err.Error()
				if procReadTimedOut(err) {
					st.listErr = "读取过程清单超时，请点击「刷新」重试或检查数据库锁和连接状态"
				}
			} else {
				st.procs = procs
				st.procSource = nil
				d.procDebugApplyFilter()
			}
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

// procDebugApplyFilter 依据 filter 计算 filtered 下标。
func (d *nativeWindow) procDebugApplyFilter() {
	st := d.modal.proc
	if st == nil {
		return
	}
	var source *browse.ProcSummary
	if len(st.procs) > 0 {
		source = &st.procs[0]
	}
	if st.procSource != source || len(st.procOrder) != len(st.procs) {
		st.procSource = source
		st.procOrder = make([]int, len(st.procs))
		st.procSearchKeys = make([]string, len(st.procs))
		names := make([]string, len(st.procs))
		for i, p := range st.procs {
			st.procOrder[i] = i
			names[i] = strings.ToLower(p.Display())
			st.procSearchKeys[i] = strings.ToLower(p.Schema) + "." + names[i]
		}
		sort.SliceStable(st.procOrder, func(i, j int) bool { return names[st.procOrder[i]] < names[st.procOrder[j]] })
		st.filtered = make([]int, 0, len(st.procs))
	}
	needle := []rune(strings.ToLower(strings.TrimSpace(st.filter)))
	idx := st.filtered[:0]
	for _, i := range st.procOrder {
		if matchProcKey(needle, st.procSearchKeys[i]) {
			idx = append(idx, i)
		}
	}
	st.filtered = idx
	st.listStart = 0
	st.listSel = -1
	if len(idx) > 0 {
		st.listSel = 0
	}
}

// fuzzyMatchProc 简单的子序列模糊匹配（支持 1000+ 流畅过滤）。
func fuzzyMatchProc(needle, hay string) bool {
	return matchProcKey([]rune(strings.ToLower(needle)), strings.ToLower(hay))
}

func matchProcKey(needle []rune, hay string) bool {
	if len(needle) == 0 {
		return true
	}
	for _, r := range hay {
		if r == needle[0] {
			needle = needle[1:]
			if len(needle) == 0 {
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
