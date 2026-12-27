package main

// D02–D05 · 应用侧模型与模拟适配器。
//
// 本文件定义 UI 拥有的状态（模块、资产、会话标签、结果视图、主题等），以及供界面
// 消费的模拟服务适配器（MockAdapter）。真实业务由 GLM 的后端实现，通过 UI 侧接口
// 接线；此处用本地模拟数据覆盖成功、空、进行中、失败、取消等状态，便于先行验收。

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	coreexec "opstool/internal/core/exec"
)

// module 表示顶部导航的模块。
type module int

const (
	moduleSQL module = iota
	moduleAPI
	moduleSSH
	moduleTrace
	moduleAudit
	moduleAssets
	moduleHome
)

var moduleOrder = [...]module{moduleHome, moduleSQL, moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets}

func (m module) label() string {
	switch m {
	case moduleHome:
		return "首页"
	case moduleSQL:
		return "SQL 工作台"
	case moduleAPI:
		return "API 调试"
	case moduleSSH:
		return "SSH 终端"
	case moduleTrace:
		return "SQL 追踪"
	case moduleAudit:
		return "审计记录"
	case moduleAssets:
		return "资产"
	}
	return "?"
}

// environment 表示资产环境。
type environment int

const (
	envProd environment = iota
	envTest
	envDev
	envCustom
)

func (e environment) label() string {
	switch e {
	case envProd:
		return "生产环境"
	case envTest:
		return "测试环境"
	case envDev:
		return "开发环境"
	case envCustom:
		return "自定义环境"
	}
	return "测试环境"
}

// moduleFromKey 把命令行 -module 键转成模块。
func moduleFromKey(key string) (module, bool) {
	switch key {
	case "home":
		return moduleHome, true
	case "sql":
		return moduleSQL, true
	case "api":
		return moduleAPI, true
	case "ssh":
		return moduleSSH, true
	case "trace":
		return moduleTrace, true
	case "audit":
		return moduleAudit, true
	case "assets":
		return moduleAssets, true
	}
	return moduleSQL, false
}

// asset 是连接资产（模拟数据）。
type asset struct {
	user, tlsMode, baseURL, methods, jump string
	policy                                ReadOnlyPolicy
	id                                    string
	name                                  string
	env                                   environment
	driver                                string
	host                                  string
	port                                  string
	db                                    string
	kind                                  module // 使用 kind 决定资产落在哪个工作区
	readOnly                              bool
	oracleMode                            string
	oracleRole                            string
}

// status 是会话运行状态。
type status int

const (
	statusIdle status = iota
	statusConnecting
	statusRunning
	statusCanceling
	statusDone
	statusFailed
	statusCanceled
	statusTimeout
)

func (s status) label() string {
	switch s {
	case statusConnecting:
		return "连接中"
	case statusRunning:
		return "运行中"
	case statusCanceling:
		return "正在取消"
	case statusDone:
		return "成功"
	case statusFailed:
		return "失败"
	case statusCanceled:
		return "已取消"
	case statusTimeout:
		return "超时"
	}
	return "未运行"
}

// columnType 结果列类型（用于对齐与格式）。
type columnType int

const (
	colText columnType = iota
	colNumber
	colBadge // 状态徽标
)

// column 描述结果列。
type column struct {
	key   string
	label string
	typ   columnType
}

// cellRow 是结果行（按列 key 取值）。
type cellRow map[string]string

// resultSnapshot 是不可变结果快照。UI 拥有筛选/排序视图状态。
type resultSnapshot struct {
	// UI thread only. Bump revision on in-place edits. Staged edits live outside this snapshot.
	revision      uint64
	orderCache    resultOrderCache
	colWidthCache resultWidthCache

	raw         *core.ResultSnapshot
	diagnostic  *coreexec.Diagnostic
	runID       string
	source      string // 执行目标名称
	assetID     string
	columns     []column
	rows        []cellRow
	nulls       []map[string]bool // D56：与 rows 平行，标记单元格是否为 NULL
	eivedRows   int               // 已读取行数
	elapsed     time.Duration
	truncated   bool // 预览截断
	completedAt time.Time
	status      status
	message     string
	errorPage   int
	table       string // 当结果集明确归属单张源表时的表名（供安全更新）
	tableSchema string
	tableDB     string
	// 多结果集：sets[0] 是主集本身，sets[1:] 为其余子集。单结果集时为空。
	sets           []*resultSnapshot
	activeSet      int
	serverMessages []string
}

// active 返回当前选中的结果集快照；单结果集直接返回 r（行为完全不变）。
func (r *resultSnapshot) active() *resultSnapshot {
	if r == nil {
		return nil
	}
	if len(r.sets) == 0 {
		return r
	}
	if r.activeSet < 0 || r.activeSet >= len(r.sets) {
		return r
	}
	return r.sets[r.activeSet]
}

func (r *resultSnapshot) allSets() []*resultSnapshot {
	if r == nil {
		return nil
	}
	if len(r.sets) > 0 {
		return r.sets
	}
	return []*resultSnapshot{r}
}

func releaseResultSetRefs(r *resultSnapshot) {
	if r == nil {
		return
	}
	if len(r.sets) > 0 {
		for _, set := range r.sets {
			if set == nil {
				continue
			}
			set.sets = nil
			set.raw = nil
			set.columns = nil
			set.rows = nil
			set.nulls = nil
			set.orderCache = resultOrderCache{}
			set.colWidthCache = resultWidthCache{}
		}
		r.sets = nil
		r.activeSet = 0
	}
}

// 结果区子标签索引：与 paintResults 的页签顺序（结果/消息/执行计划/耗时趋势/执行历史）一致。
const (
	resultTabResults = iota
	resultTabMessages
	resultTabPlan
	resultTabDuration
	resultTabHistory
)

// viewState 是每个结果标签独立的视图状态（筛选/排序/分页/选中）。
type viewState struct {
	resultTab                    int // 0 结果, 1 消息, 2 执行计划, 3 耗时趋势, 4 执行历史
	resultPaneCollapsed          bool
	filter                       string
	sortKey                      string
	sortAsc                      bool
	page                         int
	selected                     int
	gridPageSize                 int
	gridScrollX, gridScrollLimit int32
	gridScrollY                  int32
	gridScrollYLimit             int32
	selMode                      uint8 // 0 无, 1 单元格, 2 整行, 3 矩形
	selRow, selCol               int
	selAnchorRow, selAnchorCol   int
	// selSnapshot 是选区所属的结果快照。结果被替换后选区立即失效，
	// 不能在旧命中/旧下标上改选或复制新结果。
	selSnapshot            *resultSnapshot
	gridDrag               int // 1 纵向滑块, 2 横向滑块
	gridVTrack, gridVThumb wapi.RECT
	colWidths              map[string]int32
	gridHTrack, gridHThumb wapi.RECT
	gridVBar, gridHBar     *SlimScrollBarCore
	dragStart, dragBase    int32
}

func defaultView() viewState { return viewState{page: 1, selected: -1} }

// session 是一个查询会话标签。
type session struct {
	durations     []int64
	planText      string
	planRunID     string
	planSequence  uint64
	ctxSchema     string
	savedHash     [32]byte
	savedEmpty    bool
	dirty         bool
	sourceKind    uint8
	sourcePath    string
	autoCommit    bool
	batchLog      []string
	batchRun      *scriptBatchState
	id            int
	name          string
	text          string
	docPtr        uintptr
	docSynced     bool
	docTextHash   [32]byte
	cursor        int
	anchor        int
	viewSaved     bool
	scrollTop     int
	assetID       string // 绑定的执行目标
	queryDatabase string // 对象浏览器创建的查询页绑定的数据库
	browse        string // 浏览上下文（对象树当前展开的连接）；与执行目标分离
	object        string // 当前选中的对象
	objectAsset   string // 选中对象所属连接
	objectKind    browse.ObjectKind
	diagnostic    *coreexec.Diagnostic
	status        status
	runID         string
	// running 是本标签的运行态（同一标签最多一条查询）；跨标签并行由执行层按
	// SessionID+RunID 归属，迟到事件不会写回本标签。
	running bool

	maintenance        *maintenanceRun
	definitionReadOnly bool
	routine            *routineDraft
	procedureSource    *procedureSourceState
	objectSource       *objectSourceState
	// editTable 非空表示本标签是「编辑数据」页（不可变绑定 + 只读降级状态）。
	editTable *editTableState
	// ct 非空表示本标签是「新建表设计器」页（独立草稿，关闭时按未保存处理）。
	ct            *ctDraft
	runRoutineKey string

	// 本次执行待落盘的历史快照：只在终态事件写入，避免把“已提交”误记为成功。
	runSQL           string
	runStartedAt     time.Time
	catalog          liveCatalogState
	explorer         explorerSession
	closeAfterRun    bool
	readOnlyOverride bool
	result           *resultSnapshot
	gridEdit         *gridEditState
	view             viewState
	objectTab        int // 对象详情的选中
	streamExport     *streamExportState
	executedSQL      string // 产生当前结果集的 SQL（供流式导出重查）
	runAssetIdentity string // Saved connection identity before applying the query database override.
	executedDB       string // 执行时的数据库上下文
	executedSchema   string // 执行时的 Schema 上下文
	safeTable        string // 当前结果集的主源表（供安全更新当前行）
	safeTableSchema  string
	safeTableDB      string
}

// historyEntry 是执行历史/审计记录。
type historyEntry struct {
	id, refID, corrID, assetID, source, sqlPreview, countsSummary, rawState, countsJSON string
	auditVersion                                                                        int
	fromAudit                                                                           bool
	env                                                                                 core.Environment
	errorKind                                                                           core.ErrorKind
	startedAt, finishedAt                                                               time.Time
	time                                                                                string
	title                                                                               string
	target                                                                              string
	module                                                                              string
	status                                                                              status
	elapsed                                                                             time.Duration
	rows                                                                                int
	detail                                                                              string
}

// appState 是 UI 线程拥有的全部状态。
type appState struct {
	settings  AppSettings
	theme     themeState
	module    module
	assets    []asset
	sessions  []*session
	active    int
	nextID    int
	history   []historyEntry
	statusMsg string
	// 对象树/收藏/历史各自独立搜索词
	filterObjects, filterFavorites, filterHistory string
	// 全局只允许一条运行任务。
	runningSession int
	// 详情抽屉
	inspector bool
	// 分栏比例（结果区高度占比，0 表示用默认）。
	resultsHeightRatio float64
	// 各模块视图状态
	api        apiState
	ssh        sshState
	audit      auditState
	trace      traceState
	tracer     tracerState // 追踪工作台（SQL Server / Oracle 实时追踪）
	inventory  inventoryState
	toast      string
	toastAt    time.Time
	toastTTL   time.Duration
	toastHover bool
	// 当前对象树/资产列表的选中行等
	assetSelection string
	sqlTimeoutSec  int
	drawerWidth    int32
	sidebarFilter  string
	sidebarBottomY int32
	sidebarScroll  int32
	// 结果网格横向滚动偏移（物理像素）
	gridScrollY int32
}

func newWorkbenchState() *appState {
	settings := defaultSettings()
	return &appState{
		settings:       settings,
		theme:          newThemeAccent(false, settings.Accent),
		module:         moduleSQL,
		runningSession: -1,
		sqlTimeoutSec:  settings.TimeoutSec,
		audit:          auditState{moduleFilter: "全部"},
		inventory:      inventoryState{kind: "all", env: "all"},
		tracer:         newTracerState(),
		sessions:       nil,
		nextID:         1,
		ssh:            sshState{active: -1, nextID: 1, downloadsSel: -1},
	}
}

// newAppState constructs the isolated fixtures used by verification probes and tests.
func newAppState() *appState {
	a := newWorkbenchState()
	a.assets = mockAssets()
	a.history = mockHistory()
	a.api = newAPIState()
	a.ssh = newSSHState()
	a.sessions = mockSessions()
	a.nextID = len(a.sessions) + 1
	return a
}

func (a *appState) currentSession() *session {
	if a.active < 0 || a.active >= len(a.sessions) {
		return nil
	}
	return a.sessions[a.active]
}

func (a *appState) assetFor(id string) *asset {
	for i := range a.assets {
		if a.assets[i].id == id {
			return &a.assets[i]
		}
	}
	return nil
}

// setToast 记录短暂提示（状态栏 / 浮层）。
func toastTTLFor(msg string) time.Duration {
	if toastLooksError(msg) {
		return toastWarnTTL
	}
	return toastInfoTTL
}

func (a *appState) setToast(msg string) {
	a.toast = msg
	a.toastAt = time.Now()
	a.toastTTL = toastTTLFor(msg)
}

func (a *appState) clearToast() {
	a.toast = ""
	a.toastAt = time.Time{}
	a.toastTTL = 0
	a.toastHover = false
}

func (a *appState) toastVisible(now time.Time) bool {
	if a.toast == "" || a.toastAt.IsZero() {
		return false
	}
	if a.toastHover {
		return true
	}
	ttl := a.toastTTL
	if ttl <= 0 {
		ttl = toastInfoTTL
	}
	return now.Sub(a.toastAt) < ttl
}

const (
	toastInfoTTL = 2 * time.Second
	toastWarnTTL = 3200 * time.Millisecond
)

func toastLooksError(msg string) bool {
	for _, word := range []string{"失败", "错误", "超时", "无法", "异常", "不可用", "拒绝", "请先"} {
		if strings.Contains(msg, word) {
			return true
		}
	}
	return false
}

// ---- 模拟数据 ----

func mockAssets() []asset {
	return []asset{
		{id: "orders-prod", name: "orders-prod", env: envProd, driver: "PostgreSQL", host: "orders.db.example", port: "5432", db: "orders", kind: moduleSQL, readOnly: true},
		{id: "analytics-prod", name: "analytics-prod", env: envProd, driver: "SQL Server", host: "analytics.db.example", port: "1433", db: "analytics", kind: moduleSQL, readOnly: true},
		{id: "inventory-staging", name: "inventory-staging", env: envTest, driver: "PostgreSQL", host: "inventory.db.example", port: "5432", db: "inventory", kind: moduleSQL, readOnly: true},
		{id: "gateway-test", name: "订单服务", env: envTest, driver: "REST API", host: "gateway.example", port: "443", db: "API 集合", kind: moduleAPI},
		{id: "ops-node", name: "worker-staging-01", env: envTest, driver: "SSH", host: "worker.example", port: "22", db: "ops", kind: moduleSSH},
	}
}

const orderQuery = "-- 核验近 7 天订单状态\nSELECT\n    order_id, customer_name, status, total_amount, updated_at\nFROM sales.orders\nWHERE updated_at >= CURRENT_DATE - INTERVAL '7 days'\nORDER BY updated_at DESC\nLIMIT 500;"
const inventoryQuery = "-- 抽查测试环境库存\nSELECT sku, item_name, region, available, updated_at\nFROM inventory.stock\nORDER BY available ASC\nLIMIT 100;"

var sampleNames = []string{"北辰商贸", "禾木零售", "南星供应链", "青山科技", "云帆商业", "海棠生活", "汇川物流", "远航制造", "星源文创"}

func orderColumns() []column {
	return []column{
		{"order_id", "订单编号", colText},
		{"customer_name", "客户", colText},
		{"status", "状态", colBadge},
		{"total_amount", "金额 (CNY)", colNumber},
		{"updated_at", "更新时间", colText},
	}
}

func inventoryColumns() []column {
	return []column{
		{"sku", "SKU", colText},
		{"item_name", "商品", colText},
		{"region", "仓区", colText},
		{"available", "可用库存", colNumber},
		{"updated_at", "更新时间", colText},
	}
}

func orderRows() []cellRow {
	statuses := []string{"已支付", "已发货", "待支付", "已完成", "已发货", "已退款", "已支付"}
	amounts := []float64{1280, 549, 4096, 268, 756.5, 179.9, 2064, 378, 932}
	rows := make([]cellRow, 126)
	for i := 0; i < 126; i++ {
		rows[i] = cellRow{
			"order_id":      fmt.Sprintf("ORD-261121-%05d", 9068-i),
			"customer_name": sampleNames[i%len(sampleNames)],
			"status":        statuses[i%7],
			"total_amount":  fmt.Sprintf("%.2f", amounts[i%9]+float64(i/9)*12.5),
			"updated_at":    fmt.Sprintf("2026-11-21 %02d:%02d:%02d", 14-i/60, 59-i%60, (i*7+41)%60),
		}
	}
	return rows
}

func inventoryRows() []cellRow {
	items := []string{"便携采集器", "工业网关", "读卡模块", "安装支架", "通讯线缆"}
	regions := []string{"华北", "华东", "华南"}
	rows := make([]cellRow, 33)
	for i := 0; i < 33; i++ {
		rows[i] = cellRow{
			"sku":        fmt.Sprintf("SKU-%d", 4020+i),
			"item_name":  items[i%5],
			"region":     regions[i%3],
			"available":  fmt.Sprintf("%d", i*3+2),
			"updated_at": fmt.Sprintf("2026-11-21 10:%02d:00", 59-i),
		}
	}
	return rows
}

func mockSessions() []*session {
	s1 := &session{
		id: 1, name: "订单状态核验.sql", text: orderQuery, assetID: "orders-prod", browse: "orders-prod",
		view: defaultView(), status: statusDone,
		result: &resultSnapshot{
			runID: "run-1001", source: "orders-prod", assetID: "orders-prod",
			columns: orderColumns(), rows: orderRows(), eivedRows: 126,
			elapsed: 48 * time.Millisecond, completedAt: time.Now(), status: statusDone,
		},
	}
	s2 := &session{
		id: 2, name: "库存抽查.sql", text: inventoryQuery, assetID: "inventory-staging", browse: "inventory-staging",
		view: defaultView(), status: statusDone,
		result: &resultSnapshot{
			runID: "run-1002", source: "inventory-staging", assetID: "inventory-staging",
			columns: inventoryColumns(), rows: inventoryRows(), eivedRows: 33,
			elapsed: 31 * time.Millisecond, completedAt: time.Now(), status: statusDone,
		},
	}
	return []*session{s1, s2}
}

func mockHistory() []historyEntry {
	return []historyEntry{
		{time: "14:59:42", target: "orders-prod", status: statusDone, elapsed: 48 * time.Millisecond, rows: 126, title: "订单状态核验.sql", module: "SQL"},
		{time: "14:42:09", target: "inventory-staging", status: statusDone, elapsed: 31 * time.Millisecond, rows: 33, title: "库存抽查.sql", module: "SQL"},
		{time: "14:31:18", target: "orders-prod", status: statusCanceled, elapsed: 1900 * time.Millisecond, rows: 0, title: "订单明细.sql", module: "SQL"},
		{time: "14:27:30", target: "gateway-test", status: statusDone, elapsed: 124 * time.Millisecond, rows: 1, title: "GET /v1/orders/health", module: "API"},
		{time: "14:16:08", target: "worker-staging-01", status: statusDone, elapsed: 75 * time.Millisecond, rows: 1, title: "打开终端会话", module: "SSH"},
	}
}

// ---- API / SSH / audit / trace / inventory 模块状态（后续轮次填充细节） ----

type apiState struct {
	sidebarCollID       string // 浏览集合不改变编辑器所属请求
	lastReport          apiRunReport
	diagPage            int
	diagWindow          apiTimeWindow
	sendWindow          apiTimeWindow
	sendHost, sendRoute string
	fileScopes          map[string]apiSessionKey
	flowPage            int

	flow           apiFlow
	sessions       map[apiSessionKey]*apiSession
	flowRun        *apiFlowRun
	fileDrafts     map[string][]apiFile
	downloadNext   string
	transferStatus string

	respTravel   int32
	bodyEditor   apiBodyEditor
	pausedParams []apiPausedParam
	envFirst     int

	method           string
	url              string
	tab              int // 0 参数, 1 请求头, 2 请求体
	body             string
	region           string
	token            string
	sent             bool
	pending          bool
	response         *apiResponse
	lastResponse     apiResponseSummary
	lastResponseBody string // 上一份未截断文本响应正文（仅 512 KiB，供正文对比）
	responseBodyDiff apiResponseBodyDiff
	sendScope        string
	compareLine      string
	reqID            int
	draft            string

	// D27+ 集合/环境/请求结构（原型三分栏）
	collections                       []apiCollection
	sidebarSearch                     string
	sidebarSearchRect                 wapi.RECT // 侧栏筛选框外壳矩形（原生 EDIT 定位）
	expandedCollections               map[string]bool
	sidebarScroll, sidebarScrollLimit int32
	detailsOpen                       bool
	environments                      []apiEnvironment
	activeColl                        int // collections 索引
	activeReq                         int // 当前集合内 requests 索引
	activeEnv                         int // environments 索引
	headers                           []apiHeader
	editField                         string // 当前编辑字段：url/body/header-key-N/header-val-N
	editHeader                        int
	requestRowFirst                   [2]int
	liveMode                          bool   // -live：接 apicfg/httpsvc
	activeSendID                      int    // 本地发送标识（与后端 RequestID 映射）
	viewID                            uint64 // 切换草稿时使当前发送的响应失效
	sendViewID                        uint64
	unavailable                       string
	selectedHeader                    int
	// V602/G263：无选中请求时的未挂靠草稿（最小共享字段 diff，
	// 归属见 reports/glm/v6/V602/INTEGRATION.md）。
	orphanDraft *apiRequestSpec
	// V702/G413：按请求 ID 的内存工作稿（R02 tab identity：ID 为唯一键，
	// 切换互不串行；显式保存才落到 spec/store；失败保留重试）。
	draftsByID map[string]*apiWorkingDraft
	// V802/G563：URL 光标（rune 下标）与可见窗口起始（rune）——当前请求的
	// 定位编辑状态；每请求恢复经工作稿（V802/G569）。
	urlCaret int32
	urlView  int32
	// 集合树右键目标（阶段二：改名/移动/删除）。
	apiCtxColl string
	apiCtxReq  string
	// 响应分页/滚动
	respScroll         int
	respScrollLimit    int
	respOverflowAnchor wapi.RECT
	respTab            int // 0 正文 1 响应头
	sshRoute           string
	authStyle          string // none/bearer/basic/apikey
	credRef            string

	// 响应正文内搜索：命中文本来自 resp.body，高亮随显示行绘制。
	// matches 为原文 UTF-8 字节区间；reveal 表示下次绘制需把当前命中滚入视口。
	respFindOpen    bool
	respFindQuery   string
	respFindCase    bool
	respFindMatches [][]int
	respFindCurrent int
	respFindDoc     string
	respFindReveal  bool
	respFindAnchor  wapi.RECT

	// V41：请求标签、请求/响应分栏、侧栏页签与横向滚动。
	activeHistory       *apiRequestSpec
	openTabs            []apiRequestTab
	activeTabIndex      int
	apiTabScroll        int // 标签溢出时的首个可见标签索引
	apiMaxTabScroll     int // 右滚上限（末尾标签完整可见时的首个可见索引）
	apiTabsAllAnchor    wapi.RECT
	curlAnchor          wapi.RECT
	apiSplitRatio       float64
	apiSplitDrag        bool
	apiSplitCapture     bool
	sidebarWidth        int32
	sidebarTab          int
	sidebarScrollX      int32
	sidebarScrollXLimit int32
	apiHoverName        string
	apiHoverRect        wapi.RECT
	methodAnchor        wapi.RECT
	envAnchor           wapi.RECT
	authAnchor          wapi.RECT
	newAnchor           wapi.RECT
	timeoutAnchor       wapi.RECT
	networkAnchor       wapi.RECT
	apiScrollDrag       int
	apiScrollStart      int32
	apiScrollBase       int32
	apiScrollTravel     int32
	apiScrollPressed    bool
	runID               uint64
	sendRunID           uint64
	respWrap            bool
	respLineNo          bool
	respMode            string
	respModeAnchor      wapi.RECT
	respHidden          []toolPopupItem
	respRawBody         string
	bodyWrap            bool
	bodyLineNo          bool

	// D57–D58：认证凭据引用与遮蔽录入
	authModal         bool          // 认证设置弹窗是否打开
	authRefs          []authRefInfo // 可供选择的凭据引用元数据（不含秘密）
	authDraftRef      string        // 录入中拟使用的引用
	authOriginalStyle string
	authDraftStyle    string // 弹窗内草稿认证方式（保存前不落盘）
	authDraftUser     string
	authDraftKey      string // 录入中的秘密（遮蔽显示，不读回控件）
	authField         int    // 0 引用名/1 秘密值/2 用户名
	authErr           string // 上次录入失败原因（保留可恢复草稿）

	// D59：环境变量与旧数据迁移状态
	envMigrationPending int      // 待迁移的旧版明文秘密条数
	envMigrationErr     string   // 迁移失败原因（可重试）
	envMissing          []string // 当前解析缺失的变量名

	// 会话内请求历史（脱敏摘要）与历史页签滚动。
	history            []apiHistoryEntry
	historySeq         uint64
	historyScroll      int32
	historyScrollLimit int32
	historySel         int // 选中历史下标（-1 未选）
	bodyType           apiBodyKind
	bodyTypeAnchor     wapi.RECT
	soapTemplateAnchor wapi.RECT
	insecureTLS        bool   // 请求级跳过 TLS 证书校验（仅单次克隆，绝不污染共享 Transport）
	proxyURL           string // 请求级 HTTP/HTTPS/SOCKS5 代理，可含 {{变量}}
	noFollowRedirects  bool   // 单请求：停在 3xx，不自动跟随
	clientCertPath     string
	clientKeyPath      string
	clientKeyPassRef   string
	sendAsserts        []apiAssert // 发送时冻结的断言快照
	inputEdit          apiInputEdit
	batch              apiBatchState // 集合顺序执行（可选）
}

// authRefInfo 是一条凭据引用的可展示元数据。
type authRefInfo struct {
	ref       string
	kind      string
	updatedAt string
}

type apiCollection struct {
	id       string
	name     string
	parentID string // 空=顶层集合；非空=子文件夹（阶段二·2）
	reqs     []apiRequestSpec
}

type apiRequestSpec struct {
	flow              apiFlow
	id                string
	name              string
	method            string
	url               string
	headers           []apiHeader
	body              string
	auth              string
	credRef           string
	sshRoute          string
	timeoutSec        int
	bodyType          apiBodyKind
	insecureTLS       bool
	proxyURL          string
	noFollowRedirects bool
	clientCertPath    string
	clientKeyPath     string
	clientKeyPassRef  string
	asserts           []apiAssert
}

type apiHeader struct {
	key      string
	value    string
	secret   bool
	disabled bool
}

type apiEnvironment struct {
	id   string
	name string
	vars []apiVar
}

type apiVar struct {
	key     string
	value   string
	secret  bool
	credRef string // D59：受保护变量绑定的凭据引用
}

type apiResponse struct {
	window            apiTimeWindow
	host, route       string
	timing            []apiTiming
	reused            bool
	hops              int
	tree              []apiJSONNode
	lineIndex         apiLineIndex
	status            string
	code              int
	body              string
	charset           string
	isBinary          bool
	contentType       string
	suggestedFilename string
	raw               []byte
	size              int
	elapsed           time.Duration
	phases            []phase
	reqID             int
	truncate          bool
	err               string
	errKind           string
	headers           []apiHeader
	total             int64
	tls               string
	tlsInsecure       bool
	// 断言评估结果（发送后回填）。
	assertResults []apiAssertResult
}

type phase struct {
	label string
	ms    int
}

func newAPIState() apiState {
	a := apiState{
		historySel: -1,
		method:     "GET", url: "{{base_url}}/v1/orders/health", tab: 0,
		body: "{\n  \"service\": \"orders\"\n}", region: "cn-east-1", token: "{{read_token}}",
		sent: true, reqID: 1, activeColl: 0, activeReq: 0, activeEnv: 0,
		authStyle: "none",
		headers:   []apiHeader{{key: "Accept", value: "application/json"}},
		response: &apiResponse{
			status: "200 OK", code: 200, size: 218, elapsed: 124 * time.Millisecond, reqID: 1,
			body:   "{\n  \"service\": \"orders\",\n  \"status\": \"healthy\",\n  \"region\": \"cn-east-1\",\n  \"dependencies\": {\n    \"database\": \"up\",\n    \"queue\": \"up\"\n  },\n  \"checked_at\": \"2026-11-21T06:59:42Z\"\n}",
			phases: []phase{{"DNS", 12}, {"TCP", 16}, {"TLS", 25}, {"首字节", 54}, {"响应传输", 17}},
		},
	}
	a.collections = []apiCollection{
		{id: "coll-orders", name: "订单服务", reqs: []apiRequestSpec{
			{id: "req-health", name: "健康检查", method: "GET", url: "{{base_url}}/v1/orders/health", body: a.body, headers: []apiHeader{{key: "Accept", value: "application/json"}}},
			{id: "req-list", name: "订单列表", method: "GET", url: "{{base_url}}/v1/orders?limit=20", body: "", headers: []apiHeader{}},
		}},
	}
	apiURLCaretEnd(&a)
	a.environments = []apiEnvironment{
		{id: "env-test", name: "测试", vars: []apiVar{{key: "base_url", value: "https://gateway.example"}, {key: "read_token", value: "***", secret: true}}},
		{id: "env-prod", name: "生产", vars: []apiVar{{key: "base_url", value: "https://gateway.prod.example"}, {key: "read_token", value: "***", secret: true}}},
	}
	a.apiSplitRatio = 0.52
	if len(a.collections) > 0 && len(a.collections[0].reqs) > 0 {
		a.openTabs = []apiRequestTab{{collID: a.collections[0].id, reqID: a.collections[0].reqs[0].id}}
		a.activeTabIndex = 0
	}
	return a
}

// apiRequestTab 是一个打开中的请求标签（只保存稳定身份，不复制草稿）。
type apiRequestTab struct {
	history        *apiRequestSpec // 独立历史标签的只读基线
	historyEntryID uint64          // 来源历史条目 ID（已删请求草稿去重）
	collID         string
	reqID          string
}

// activeRequestSpec 返回当前选中集合/请求的规格（无选中时返回 nil）。
func (a *apiState) activeRequestSpec() *apiRequestSpec {
	if a.activeColl < 0 || a.activeColl >= len(a.collections) {
		return nil
	}
	c := a.collections[a.activeColl]
	if a.activeReq < 0 || a.activeReq >= len(c.reqs) {
		return nil
	}
	return &c.reqs[a.activeReq]
}

func (a *apiState) activeRequestID() string {
	if spec := a.activeRequestSpec(); spec != nil {
		return spec.id
	}
	return ""
}

// activeCollectionID 返回当前集合的稳定 ID（无选中集合时为空）。
func (a *apiState) activeCollectionID() string {
	if a.activeColl < 0 || a.activeColl >= len(a.collections) {
		return ""
	}
	return a.collections[a.activeColl].id
}

func (a *apiState) activeEnvironmentID() string {
	if env := a.activeEnvironment(); env != nil {
		return env.id
	}
	return ""
}

// activeEnvironment 返回当前环境（可能为 nil）。
func (a *apiState) activeEnvironment() *apiEnvironment {
	if a.activeEnv < 0 || a.activeEnv >= len(a.environments) {
		return nil
	}
	return &a.environments[a.activeEnv]
}

type sshLine struct {
	value string
	tone  string // "", "quiet", "muted", "good", "danger"
}

// sshHost 是主机清单项（D39/D40）。
type sshHost struct {
	id           string
	name         string
	host         string
	port         string
	user         string
	credRef      string
	authKind     string // sshAuthPassword / sshAuthKey
	keyPath      string // 私钥认证的本地路径（非秘密；口令在凭据存储）
	env          environment
	Group        string `json:"group,omitempty"` // 主机分组（空 = 未分组）
	LegacyCrypto bool   `json:"legacyCrypto,omitempty"`
	JumpHostID   string `json:"jumpHostId,omitempty"` // 跳板主机 id（空 = 直连）
	KeepaliveSec int    `json:"keepaliveSec,omitempty"`
	ForwardAgent bool   `json:"forwardAgent,omitempty"`
	live         bool   // -live 真实主机（需信任/门禁）
}

// sshSession 是一个独立终端会话（D39/D42）。
type sshSession struct {
	lastDblClickAt  time.Time
	lastDblClickRow int
	connectedHost   sshHost
	id              int
	hostID          string
	title           string
	status          sshSessionStatus
	lines           []sshLine
	input           string
	scroll          int
	gen             int    // 重连代次
	sshID           string // 后端 SSHID（-live）
	cols, rows      int
	// SFTP 抽屉（每会话独立）
	sftpOpen        bool
	sftpPath        string
	sftpEntries     []sftpEntry
	sftpTrans       *sftpTransfer
	sftpGen         int
	sftpCancel      context.CancelFunc
	connectCancel   context.CancelFunc
	terminalTail    []byte
	termParser      sshTermParser // ANSI/CSI/OSC 状态机的跨包状态
	termCWD         string        // OSC 7 报告的远端当前目录
	sftpFollow      bool          // SFTP 跟随终端目录（默认开启）
	sftpShowHidden  bool          // SFTP 抽屉显示隐藏文件
	bracketedPaste  bool          // 正在编辑路径（改名/新建/权限弹窗）时暂停跟随
	sftpManual      bool          // 手动浏览后暂停跟随，直到终端再次报告目录变化
	sftpFollowSeq   int           // 跟随防抖代次：旧计时器回调据此丢弃
	sftpFollowTimer *time.Timer   // 跟随终端目录的防抖计时器
	curRow, curCol  int           // 终端光标（行/列，网格镜像）
	sftpScroll      int           // 列表首行下标（滚轮/翻页/夹紧）
	sftpPathEditing bool          // 路径栏处于原生 EDIT 编辑态
	sftpPrevPath    string
	sftpPrevEntries []sftpEntry
	sftpHasPrev     bool // 等待路径跳转结果（失败时恢复上一目录）

	sftpLoading       bool // 目录请求在途：列表显示加载态并忽略行双击
	sftpFilter        string
	sftpFiltering     bool
	sftpSortField     int
	sftpSortDesc      bool
	sftpSelectedSet   map[string]bool
	sftpLastSelectIdx int
	sftpSelected      string // 列表当前选中条目名（".." 为上级目录行；切目录/刷新后清空）
	sftpShownFrom     string // 当前列表对应的请求路径（真实路径回填前的写法，供在途动作比对目录）

	// 2D 网格与真终端能力（见 ssh_term_grid_windows.go / ssh_term_vt2_windows.go）。
	grid           *termGrid // 活动网格（主屏或备用屏）
	mainGrid       *termGrid // 主屏网格（备用屏期间保存快照）
	altGrid        *termGrid // 备用屏网格（非 nil 表示处于备用屏）
	sgr            termSGR   // 当前 SGR 状态
	historyStart   int
	scrollback     []termHistoryLine // 主屏滚动历史（保留 ANSI 单元格样式）
	scrollbackMax  int               // 环形缓冲上限（0=默认）
	scrollBack     int               // 历史回看偏移
	cursorVisible  bool              // ?25h/l（远端 ESC[?25h/l）
	cursorOn       bool              // 自绘光标闪烁相位（本地）
	mouseClick     bool              // ?1000h/l
	mouseDrag      bool              // ?1002h/l
	mouseSGR       bool              // ?1006h/l
	mouseReporting bool              // 正在向远端上报鼠标（拖动中）
	historyWrap    []int
	// 自动重连（SSHAutoReconnect）状态：仅意外断开时使用。
	autoReconnectTries  int
	autoReconnectCancel context.CancelFunc
	userDisconnected    bool // 用户主动断开/关闭：不自动重连
	// P2-2 远程主机资源监控（每会话独立；仅当前活动且已连接的会话运行）。
	monitor sshRemoteMonitorState

	// P2-4 · 会话日志录制（按会话独立；UI 线程启动/停止，输出路径加锁写入）。
	recordMu      *sync.Mutex
	recorder      *ssh.SessionRecorder
	recordStarted time.Time
	recordPath    string
	recordBytes   int64
	// P2-4 · ZMODEM 桥（见 ssh_zmodem_ui_windows.go）。
	zmodem         *sshZmodemSession
	zmodemRawWrite func([]byte) (int, error) // 可选：按会话注入协议字节写入（测试/替代通道）
}

type sshSessionStatus int

const (
	sshIdle sshSessionStatus = iota
	sshConnecting
	sshAwaitTrust // 等待主机密钥确认
	sshConnected
	sshDisconnected
	sshFailed
)

func (s sshSessionStatus) label() string {
	switch s {
	case sshConnecting:
		return "连接中"
	case sshAwaitTrust:
		return "等待确认"
	case sshConnected:
		return "已连接"
	case sshDisconnected:
		return "已断开"
	case sshFailed:
		return "连接失败"
	}
	return "未连接"
}

// hostKeyPrompt 是首次指纹确认/变更阻断对话框状态（D41）。
type hostKeyPrompt struct {
	open        bool
	hostID      string
	session     int
	host        string
	port        string
	algorithm   string
	fingerprint string
	changed     bool // 变更指纹：只阻断，不提供就地接受
}

type sshState struct {
	cursorOn bool // 自绘光标闪烁相位（本地）
	// 终端查找条（Ctrl+Shift+F）：仅当前活动会话实时计算，切换模块安全隐藏。
	find sshTermFindState
	// 终端鼠标上报（拖动中标记；模式位在会话上）。
	mouseReporting bool
	hosts          []sshHost
	sessions       []*sshSession
	active         int
	nextID         int
	hostForm       sshHostForm          // 新建/编辑主机表单
	configImport   sshConfigImportState // 「导入 SSH Config」预览/确认状态
	prompt         hostKeyPrompt
	liveMode       bool
	// 阶段二·2：主机侧栏与 SFTP 面板宽度（0=默认；拖动/DPI 记忆）。
	sideW int32
	sftpW int32
	// SFTP 路径栏原生 EDIT 句柄（切换会话/收起面板/切模块/弹窗时销毁）。
	sftpPathHwnd uintptr
	// 阶段三：主机列表过滤/滚动/键盘选择/测试连接结果。
	sidebar       sshSidebarState
	hostFilter    string
	filterRect    wapi.RECT // 「筛选主机名 / 地址 / 端口」外壳矩形
	termFocus     int       // 终端直连焦点（会话 id；0 = 未聚焦）
	tabScroll     int       // 会话标签溢出翻页起点
	tabActiveID   int
	tabWidth      int32
	tabAllAnchor  wapi.RECT        // 标签溢出「▾」锚点
	termCaret     wapi.RECT        // 终端光标客户区矩形（绘制时写入）
	termView      wapi.RECT        // 终端正文视口（点击聚焦命中）
	termMetrics   sshTermMetrics   // 像素↔行列映射（绘制时写入）
	termSel       sshTermSelection // 终端选区
	selDragging   bool
	hoverURLRow   int
	hoverURLStart int
	hoverURLEnd   int
	hoverURL      string
	hostScroll    int
	hostSel       int    // 选中主机索引（-1 无）
	probeText     string // 最近一次测试连接结果（显示在主机行/提示）
	probing       bool

	// G-TC-M2 · 下载任务中心（只读，零拨号——列表与详情读内核内存登记）。
	downloadsOpen         bool
	downloadsSel          int            // 选中任务（paintedRows 下标；-1 无）
	downloadsRows         []ssh.TaskView // 本帧列表快照（点击身份）
	downloadsScroll       int            // 列表滚动偏移（行）
	downloadsDetailScroll int32          // 详情滚动偏移（逻辑 px）
	downloadsDetailLimit  int32          // 详情可滚动上限（绘制时回填）

	// P2-1 · 会话分屏（最多 4 窗格）与多会话命令广播（轻量状态）。
	splitMode              string       // "" 单窗 | "right" 左右 | "down" 上下（3/4 窗格按网格布局）
	splitPanes             []int        // 窗格会话 ID（顺序即布局顺序，最多 4，不重复）
	splitFocus             int          // 焦点窗格下标
	splitRatio             float64      // 纵向分割线比例（x 轴，0=0.5）
	splitRatioY            float64      // 横向分割线比例（y 轴，0=0.5）
	splitPaneRects         [4]wapi.RECT // 本帧窗格矩形（物理像素）
	splitMetrics           [4]sshTermMetrics
	splitViews             [4]wapi.RECT // 本帧各窗格终端正文视口
	paintPaneTag           int          // 绘制期窗格标记：0=单窗，>0=窗格下标+1
	broadcastOn            bool
	broadcastDraft         string
	broadcastTargets       map[int]bool
	broadcastLiveKeys      bool
	broadcastEdit          uintptr
	broadcastEditRect      wapi.RECT
	broadcastComposeRect   wapi.RECT
	broadcastTargetsAnchor wapi.RECT
}

// sshHostForm 是主机表单（D40）。
type sshHostForm struct {
	open          bool
	authMode      string // "password"（默认）| "key" | "agent"
	name          string
	host          string
	port          string
	user          string
	password      string
	keyPath       string
	keyPass       string
	editingHostID string      // 非空：编辑已有主机（而非新建）
	origAuthMode  string      // 打开编辑窗时的认证方式（判定是否沿用已存凭据）
	origKeyPath   string      // 打开编辑窗时的私钥路径（换了则不沿用旧口令）
	credRef       string      // 由密码/私钥字段派生，不再让用户手填
	envProd       bool        // 仅兼容旧配置持久化，UI 不再展示
	group         string      // 主机分组（空 = 未分组）
	env           environment // 分段选择的环境（生产/测试/开发/自定义）
	envSet        bool        // 是否显式选择过环境（未选择时沿用旧 envProd 语义）
	editing       string      // 兼容旧输入路由
	legacyCrypto  bool
	jumpHostID    string
	keepaliveSec  int
	forwardAgent  bool
	err           string
	tested        string // 弹窗内「测试连接」反馈
}

// backward-compat accessors used by legacy paint paths.

type sftpEntry struct {
	name      string
	isDir     bool
	isSymlink bool // 条目本身是符号链接（指向目录的软链同时 isDir=true）
	isParent  bool // 虚拟上级目录行「..」：固定首行，不参与排序与隐藏过滤
	size      int64
	mode      uint32 // 权限位（0644 等）
	modTime   time.Time
}

type sftpTransfer struct {
	batchCancel context.CancelFunc
	batchStatus string
	uploadHost  sshHost
	uploadGen   int
	remaining   []string // 仅本次拖入的文件，目录取 remotePath 的父目录
	id          core.TransferID
	name        string
	progress    float64
	upload      bool // true = 上传方向
	overwrite   bool // 本次上传已获得覆盖授权
	remotePath  string
	pending     bool
	canceling   bool
	canceled    bool
	err         string
	localPath   string
	taskID      string // G-TC-M1：持久任务身份（空 = 模拟/legacy 下载）
}

// activeSession 返回当前 SSH 会话。
func (s *sshState) activeSession() *sshSession {
	if s.active < 0 || s.active >= len(s.sessions) {
		return nil
	}
	return s.sessions[s.active]
}

func newSSHState() sshState {
	st := sshState{active: 0, nextID: 2, downloadsSel: -1}
	st.hosts = []sshHost{
		{id: "worker-staging-01", name: "worker-staging-01", host: "worker.example", port: "22", user: "ops", credRef: "cred://ssh/worker", env: envTest},
		{id: "bastion-staging", name: "bastion-staging", host: "bastion.example", port: "22", user: "ops", credRef: "cred://ssh/bastion", env: envTest},
	}
	st.sessions = []*sshSession{newMockSSHSession(1, "worker-staging-01")}
	return st
}

func newMockSSHSession(id int, hostID string) *sshSession {
	return &sshSession{
		id: id, hostID: hostID, title: hostID, status: sshConnected, gen: 1,
		cols: 80, rows: 24,
		lines: []sshLine{
			{"OpsTool · 模拟 SSH 会话", "quiet"},
			{"已通过 bastion-staging 连接 worker-staging-01。", "muted"},
			{"输入 help 查看可用命令。", "muted"},
		},
		sftpPath: "/home/ops", sftpFollow: true,
		sftpEntries: []sftpEntry{
			{name: "logs", isDir: true},
			{name: "deploy", isDir: true},
			{name: "health.txt", size: 286},
			{name: "deploy-notes.md", size: 1229},
		},
	}
}

type auditState struct {
	disk                                                         *auditDiskWindow
	rowsCache                                                    *auditRowsCache
	refreshCancel, exportCancel                                  context.CancelFunc
	view, statusFilter, period, targetFilter, corrFilter, sortBy string
	minDuration                                                  time.Duration
	ascending, exporting, refreshing                             bool
	sideW, detailH, sideScroll, sideMax, detailScroll, detailMax int32
	detailRect, sideRect                                         wapi.RECT
	detailTab                                                    int
	chainRows                                                    []historyEntry
	anchors                                                      [4]wapi.RECT // 0/1：时间与耗时下拉；2：窄窗顶栏导出；3：侧栏底部导出
	search                                                       string
	moduleFilter                                                 string
	selected                                                     int
	page                                                         int    // V606/G336 分页（首屏外记录可达）
	lastCap                                                      int    // 最近一次可视行容量（分页计算用，paint 时更新）
	filterKey                                                    string // V706/G486：筛选指纹变更时页码归零
	detailOpen                                                   bool
	detail                                                       historyEntry
	paintedRows                                                  []historyEntry
	restoreFocus                                                 bool
}

type traceState struct {
	search    string
	threshold int
	selected  int
	// V606/G326-G339：追踪只读详情（元数据投影快照）与分页（最小共享字段 diff，
	// 语义与 ui_followup_audit 的审计详情一致：paintedRows 帧快照 + 结构相等身份）。
	detailOpen   bool
	detail       historyEntry
	paintedRows  []historyEntry
	restoreFocus bool
	page         int
	lastCap      int    // 最近一次可视行容量（分页计算用，paint 时更新）
	filterKey    string // V706/G486：筛选指纹变更时页码归零
}

type inventoryState struct {
	status, menuAsset, filterKey           string
	scroll, scrollMax, sideScroll, sideMax int32
	viewport, side                         wapi.RECT
	tests                                  map[string]assetProbe
	sshOK                                  map[string]sshHost
	selID                                  string // 当前选中的资产条目 id（kind:id 拆除后的 id）
	width                                  int    // 侧栏宽度（逻辑像素，0=默认 268 / 紧凑 208）
	search                                 string
	kind                                   string
	env                                    string
	cardRow                                int
	detailsOpen                            bool
	addBtnRect                             wapi.RECT // 左下角「+ 新建资产」按钮本地矩形（菜单锚点）
}

// setLoadingToast 记录一条"异步加载中"提示，并登记为可被完成回调清理的 token。
func (d *nativeWindow) setLoadingToast(msg string) {
	if d == nil || d.app == nil {
		return
	}
	d.loadingToast = msg
	d.setToast(msg)
}

// finishLoadingToast 在异步任务完成（成功/失败/取消）时立即清理加载中提示。
// 仅当当前 Toast 仍是该加载提示时才动它，避免覆盖更新的结果提示。
// replace 非空时用短 TTL 结果文案替换，否则直接清空。
func (d *nativeWindow) finishLoadingToast(replace string) {
	if d == nil || d.app == nil {
		return
	}
	pending := d.loadingToast
	d.loadingToast = ""
	if pending == "" || d.app.toast != pending {
		return
	}
	if replace != "" {
		d.setToast(replace)
		return
	}
	d.clearToast()
}

// clearLoadingToast 在弹模态窗/系统文件框前同步清理残留加载提示。
func (d *nativeWindow) clearLoadingToast() {
	if d == nil {
		return
	}
	if d.loadingToast != "" && d.app != nil && d.app.toast == d.loadingToast {
		d.clearToast()
	}
	d.loadingToast = ""
}
