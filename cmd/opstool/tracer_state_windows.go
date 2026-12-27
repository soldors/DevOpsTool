package main

// tracer_state_windows.go · 追踪模块状态、会话生命周期与引擎工厂。
//
// 复用：SQL 模块已保存的数据库连接（live.assets）、凭据解析（live.creds）、
// mssql/oracle 适配器、saveFileDialog 与既有 toast/confirm 机制。

import (
	"cmp"
	"context"
	"log"
	"os"
	"slices"
	"strconv"

	"github.com/twgh/xcgui/wapi"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/ocihook"
	"opstool/internal/adapters/tracer/tnsnet"
	"opstool/internal/core"
)

// tracerRunStatus 是追踪标签的运行状态。
type tracerRunStatus int

const (
	tracerIdle tracerRunStatus = iota
	tracerRecording
	tracerPaused
	tracerStopped
	tracerReplay
	tracerFailed
	tracerStarting
)

// label 返回状态胶囊文案。
func (s tracerRunStatus) label() string {
	switch s {
	case tracerStarting:
		return "连接中"
	case tracerRecording:
		return "录制中"
	case tracerPaused:
		return "已暂停"
	case tracerStopped:
		return "已停止"
	case tracerReplay:
		return "离线回放"
	case tracerFailed:
		return "采集失败"
	}
	return "未启动"
}

// tracerSessionEngine 是引擎的可替换接口（测试注入假实现）。
type tracerSessionEngine interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Poll(ctx context.Context) ([]tracer.TraceEvent, error)
	Mode() tracer.Mode
	Notice() string
}

// tracerTemplate 是追踪模板。
type tracerTemplate struct {
	Name    string
	Desc    string
	Filter  tracer.FilterSpec
	Builtin bool
	Engine  tracer.Engine // 空表示两种引擎通用
}

// tracerSession 是一个追踪标签（独立连接/引擎/事件缓冲）。
type tracerSession struct {
	machine   *oracleMachine
	client    ociClient
	apiWindow apiTimeWindow
	id        int
	assetID   string
	connName  string
	engine    tracer.Engine
	mode      tracer.Mode
	status    tracerRunStatus
	host      string
	port      string
	database  string
	filter    tracer.FilterSpec

	pendingSQL          map[string]string
	ring                *tracer.Ring
	alternateOracleRing *tracer.Ring
	impl                tracerSessionEngine
	notice              string
	lastErr             string
	started             time.Time
	rate                float64 // 事件/秒（滑动估计）
	lastTick            time.Time
	lastLen             int64
	replay              []tracer.TraceEvent // 回放事件（status==tracerReplay 时为数据源）
	replayFile          os.FileInfo
	replayPath          string // 回放标签对应的快照文件路径（去重）

	paused        atomic.Bool
	cancel        context.CancelFunc
	runCtx        context.Context
	binds         oracleBindView
	diag          oracleDiagnosticView
	tracePath     string
	sqlCoverage   []string
	oracleHistory map[string][]string
	netCfg        *tnsnet.Config
}

func (s *tracerSession) eventCount() int {
	if s.status == tracerReplay {
		return len(s.replay)
	}
	return s.ring.Len()
}

// ratePerSec 返回最近一批事件的速率估计。
func (s *tracerSession) ratePerSec(now time.Time) float64 {
	total := s.ring.Total()
	if !s.lastTick.IsZero() {
		if dt := now.Sub(s.lastTick).Seconds(); dt > 0.2 {
			delta := float64(total - s.lastLen)
			if delta < 0 {
				delta = 0
			}
			s.rate = delta / dt
			s.lastTick, s.lastLen = now, total
		}
	} else {
		s.lastTick, s.lastLen = now, total
	}
	return s.rate
}

// tracerState 是追踪模块整体状态。
type tracerState struct {
	viewCache *tracerViewCache
	machine   oracleMachine
	oci       ociInventory
	sideW     int32
	enabled   bool // 是否为追踪模块激活过（旧「本地执行记录」视图的兼容开关）

	sessions []*tracerSession
	active   int
	nextID   int

	sidebarTab                           int // 0=目标 1=模板 2=记录
	search                               string
	engineFilter                         string // ""=全部 / "ms" / "or" / "local"
	targetsView                          wapi.RECT
	targetOffset, targetMax, targetWheel int
	dbClosed, localClosed, netClosed     bool
	hostSel                              int

	templates                      []tracerTemplate
	records                        []tracer.SnapshotFile
	recordsLoading, recordsPending bool

	view              tracerViewport
	splitRatio        float64 // 手动拖动后的结果区占比，0 表示自动布局
	splitDrag         bool
	detailTab         int
	selected          int
	sqlPreview        bool // SQL 详情：以带参预览显示绑定占位符
	follow            bool
	sortKey           string
	sortCol           int
	sortDir           int
	topSortKey        string
	topSortDesc       bool
	scroll            int
	lastInvalidate    time.Time
	invalidatePending bool

	filter        tracer.FilterSpec
	advancedOpen  bool
	advancedDraft tracer.FilterSpec

	snapshotDir     string
	thresholdAnchor wapi.RECT // 下拉锚点（paint 时更新）
	noticeToast     string
	capture         *oracleCapture
	// ociConfirmedThisRun 仅本次进程生命周期有效：首次同意 OCI Hook 安全告知后，
	// 后续附加其他本机进程无需重复确认（不持久化，重启恢复首次告知）。
	ociConfirmedThisRun bool
}

func newTracerState() tracerState {
	return tracerState{
		active: -1, follow: true,
		topSortKey: "total", topSortDesc: true,
		templates: builtinTracerTemplates(),
	}
}

// builtinTracerTemplates 返回内置 4 个高频预设模板。
func builtinTracerTemplates() []tracerTemplate {
	return []tracerTemplate{
		{Name: "全量实时 SQL", Desc: "捕获所有语句，适合整体摸底", Builtin: true, Filter: tracer.FilterSpec{}},
		{Name: "慢 SQL 监控 (≥500ms)", Desc: "只看耗时 ≥500ms 的语句", Builtin: true,
			Filter: tracer.FilterSpec{MinDurationMS: 500, SlowOnly: true, SlowMS: 500}},
		{Name: "存储过程与 RPC", Desc: "PL/SQL、过程关联语句及 RPC 批处理", Builtin: true,
			Filter: tracer.FilterSpec{ProceduresOnly: true, SlowMS: 500}},
		{Name: "锁等待与死锁排查", Desc: "只看阻塞、锁等待与死锁", Builtin: true,
			Filter: tracer.FilterSpec{LocksOnly: true}},
	}
}

// tracerTarget 是左侧可选追踪目标（来自已保存的数据库连接）。
type tracerTarget struct {
	assetID  string
	name     string
	engine   tracer.Engine
	host     string
	port     string
	database string
}

// tracerTargets 从已保存资产中筛出 SQL Server / Oracle 连接。
func (d *nativeWindow) tracerTargets() []tracerTarget {
	if d.app == nil {
		return nil
	}
	out := make([]tracerTarget, 0, len(d.app.assets))
	for _, a := range d.app.assets {
		eng, ok := tracerEngineOfDriver(a.driver)
		if !ok {
			continue
		}
		out = append(out, tracerTarget{
			assetID: a.id, name: a.name, engine: eng,
			host: a.host, port: a.port, database: a.db,
		})
	}
	return out
}

// tracerEngineOfDriver 把驱动名映射到追踪引擎。
func tracerEngineOfDriver(driver string) (tracer.Engine, bool) {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sql server", "mssql", "sqlserver":
		return tracer.EngineMSSQL, true
	case "oracle", "ora":
		return tracer.EngineOracle, true
	case "mysql", "mariadb":
		return tracer.EngineMySQL, true
	case "postgres", "postgresql", "pgsql", "pg":
		return tracer.EnginePostgres, true
	}
	return tracer.Engine(""), false
}

// tracerTargetByID 按资产 ID 查目标。
func (d *nativeWindow) tracerTargetByID(assetID string) (tracerTarget, bool) {
	for _, t := range d.tracerTargets() {
		if t.assetID == assetID {
			return t, true
		}
	}
	return tracerTarget{}, false
}

// tracerFilteredTargets 应用搜索与引擎快筛。
func (d *nativeWindow) tracerFilteredTargets() []tracerTarget {
	s := &d.app.tracer
	if s.engineFilter == "local" {
		return nil
	}
	kw := lowerTrim(s.search)
	out := make([]tracerTarget, 0, len(d.app.assets))
	for _, t := range d.tracerTargets() {
		if s.engineFilter == "ms" && t.engine != tracer.EngineMSSQL {
			continue
		}
		if s.engineFilter == "or" && t.engine != tracer.EngineOracle {
			continue
		}
		if s.engineFilter == "my" && t.engine != tracer.EngineMySQL {
			continue
		}
		if s.engineFilter == "pg" && t.engine != tracer.EnginePostgres {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(t.name + " " + t.host + ":" + t.port + " " + t.database + " " + t.engine.Label())
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// activeTracerSession 返回当前激活的追踪标签。
func (s *tracerState) activeSession() *tracerSession {
	if s.active < 0 || s.active >= len(s.sessions) {
		s.viewCache = nil
		return nil
	}
	if s.viewCache != nil && s.viewCache.key.session != s.sessions[s.active] {
		s.viewCache = nil
	}
	return s.sessions[s.active]
}

// tracerSessionsOf 返回某连接的所有追踪标签。
func (s *tracerState) sessionsOf(assetID string) []*tracerSession {
	out := make([]*tracerSession, 0, 2)
	for _, sess := range s.sessions {
		if sess.assetID == assetID {
			out = append(out, sess)
		}
	}
	return out
}

// tracerTabTitle 生成标签标题（同连接多开自动编号）。
func tracerTabTitle(existing []*tracerSession, name string) string {
	used := make(map[string]bool, len(existing))
	for _, sess := range existing {
		used[sess.connName] = true
	}
	title := name
	for n := 2; used[title]; n++ {
		title = name + " #" + itoa(n)
	}
	return title
}

// ---------- 引擎工厂（真实连接）----------

// 追踪模块的本地错误（面向用户的中文文案）。
var (
	errTracerNoLive  = tracerErr("当前为演示模式，未连接真实数据库服务，无法启动追踪。")
	errTracerNoAsset = tracerErr("找不到该数据库连接，请刷新连接列表。")
	errTracerNoCreds = tracerErr("无法读取该连接的凭据，请重新保存密码后重试。")
)

// tracerErr 是带中文文案的简单错误类型。
type tracerErr string

func (e tracerErr) Error() string { return string(e) }

// tracerEngineFor 为标签创建真实采集引擎；无 live 环境时返回错误（由调用方提示）。
func (d *nativeWindow) tracerEngineFor(assetID string, engine tracer.Engine, mode tracer.Mode,
	filter tracer.FilterSpec, recentIdle bool) (tracerSessionEngine, core.Target, core.Secrets, error) {
	if mode == tracer.ModeLocalOCI {
		sess := d.app.tracer.activeSession()
		if sess == nil || sess.mode != tracer.ModeLocalOCI || sess.client.pid == 0 {
			return nil, core.Target{}, core.Secrets{}, tracerErr("找不到本机 OCI 追踪目标，请从本机客户端列表重新选择进程。")
		}
		host := sess.host
		if host == "" {
			host = currentOracleMachine().host
		}
		return ocihook.NewEngine(ocihook.Config{PID: sess.client.pid, AppName: sess.client.name, Host: host}),
			core.Target{}, core.Secrets{}, nil
	}
	if d.live == nil || d.live.assets == nil {
		return nil, core.Target{}, core.Secrets{}, errTracerNoLive
	}
	rec, ok := d.live.assets.Get(core.AssetID(assetID))
	if !ok {
		return nil, core.Target{}, core.Secrets{}, errTracerNoAsset
	}
	target := rec.Target()
	secrets, err := d.live.creds.Resolve(context.Background(), rec.CredentialRef)
	if err != nil {
		return nil, target, core.Secrets{}, errTracerNoCreds
	}
	switch engine {
	case tracer.EngineMSSQL:
		runner := d.live.ms
		if runner == nil {
			return nil, target, secrets, errTracerNoLive
		}
		return tracer.NewMSSQLEngine(runner, target, secrets, tracer.MSSQLConfig{
			Interval: 800 * time.Millisecond,
			Filter:   filter,
			AppName:  "OpsTool",
		}), target, secrets, nil
	case tracer.EngineOracle:
		runner := d.live.ora
		if runner == nil {
			return nil, target, secrets, errTracerNoLive
		}
		oe := tracer.NewOracleEngine(runner, target, secrets, tracer.OracleConfig{IncludeRecentIdle: recentIdle, DeepDiagnostics: !recentIdle,
			Interval: 1000 * time.Millisecond,
			Filter:   filter,
			Marker:   "opstool_tracer",
		})
		oe.SetMode(mode)
		return oe, target, secrets, nil
	case tracer.EngineMySQL:
		runner := d.live.my
		if runner == nil {
			return nil, target, secrets, errTracerNoLive
		}
		return tracer.NewMySQLEngine(runner, target, secrets, tracer.MySQLConfig{
			Interval: time.Second, Filter: filter, AppName: "OpsTool",
		}), target, secrets, nil
	case tracer.EnginePostgres:
		runner := d.live.pg
		if runner == nil {
			return nil, target, secrets, errTracerNoLive
		}
		return tracer.NewPostgresEngine(runner, target, secrets, tracer.PostgresConfig{
			Interval: time.Second, Filter: filter, AppName: "OpsTool",
		}), target, secrets, nil
	}
	return nil, target, secrets, errTracerNoAsset
}

// ---------- 标签生命周期 ----------

// tracerActivateSession switches the active tab and binds its filter state.
func (d *nativeWindow) tracerActivateSession(index int) {
	s := &d.app.tracer
	if index < 0 || index >= len(s.sessions) {
		return
	}
	if s.active != index {
		s.viewCache = nil
		s.view.selectedID = ""
		s.selected, s.scroll = 0, 0
	}
	s.active = index
	if sess := s.sessions[index]; sess != nil {
		s.filter = sess.filter
		s.advancedDraft = sess.filter
	}
}

// tracerSyncActiveFilter mirrors the active tab filter into the global view
// state after tab switches/closes without touching other tabs.
func (d *nativeWindow) tracerSyncActiveFilter() {
	s := &d.app.tracer
	if s.active >= 0 && s.active < len(s.sessions) && s.sessions[s.active] != nil {
		s.filter = s.sessions[s.active].filter
		s.advancedDraft = s.filter
	}
}

// tracerOpenTab 新建追踪标签并立即开始采集。
func (d *nativeWindow) tracerOpenTab(assetID string, filter tracer.FilterSpec, startNow bool) *tracerSession {
	target, ok := d.tracerTargetByID(assetID)
	if !ok {
		return nil
	}
	s := &d.app.tracer
	s.enabled = true
	// 单击/双击前先选中该主机行。
	for i, t := range d.tracerFilteredTargets() {
		if t.assetID == assetID {
			s.hostSel = i
		}
	}
	sess := &tracerSession{
		id: s.nextID, assetID: assetID, connName: target.name, engine: target.engine,
		mode: tracer.Modes(target.engine)[0], status: tracerIdle,
		host: target.host, port: target.port, database: target.database,
		filter: filter, ring: tracer.NewRing(tracer.DefaultRingCapacity),
	}
	s.nextID++
	sess.connName = tracerTabTitle(s.sessions, sess.connName)
	s.sessions = append(s.sessions, sess)
	d.tracerActivateSession(len(s.sessions) - 1)
	if target.engine == tracer.EngineOracle && (filter.ClientIP != "" || filter.ClientHost != "") {
		s.machine = currentOracleMachine()
	}
	if startNow {
		d.tracerStart(sess)
	}
	return sess
}

// tracerStart 启动（或恢复）采集并开启后台轮询。
func (d *nativeWindow) tracerStart(sess *tracerSession) {
	if sess == nil || sess.status == tracerReplay || sess.status == tracerStarting || sess.status == tracerRecording {
		return
	}
	if !d.app.settings.LocalOracle.permitsSession(sess) {
		d.setToast("本机 Oracle 追踪已关闭或程序不在监控范围")
		return
	}
	if sess.mode == tracer.ModeLocalOracle {
		d.startLocalOracle(sess)
		return
	}
	if sess.mode == tracer.ModeLocalOCI {
		d.startLocalOCIClientTrace(sess)
		return
	}
	if isTracerNetMode(sess.mode) {
		d.startTracerNetSession(sess)
		return
	}
	if sess.impl != nil {
		d.tracerStop(sess)
	}
	impl, _, _, err := d.tracerEngineFor(sess.assetID, sess.engine, sess.mode, sess.filter, sess.machine != nil)
	if err != nil {
		sess.status = tracerFailed
		sess.lastErr = err.Error()
		d.invalidate()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if oe, ok := impl.(*tracer.OracleEngine); ok && sess.mode == tracer.ModeSessionV && sess.machine == nil {
		oe.SetRecentHost(oracleMachineName(d.app.tracer.filter.ClientHost))
	}
	if sess.mode == tracer.ModeSQLV {
		sess.sqlCoverage = nil
		sess.oracleHistory = nil
	}
	sess.impl, sess.cancel, sess.runCtx = impl, cancel, ctx
	sess.paused.Store(false)
	sess.started = time.Now()
	sess.notice, sess.lastErr = "", ""
	if st := &d.app.tracer; st.active >= 0 && st.active < len(st.sessions) && st.sessions[st.active] == sess {
		sess.filter = st.filter
	}
	// Start remote engines asynchronously (Oracle and SQL Server alike) so
	// connection/precheck/DDL round-trips never block the UI thread.
	sess.status = tracerStarting
	d.invalidate()
	go func() {
		probe, done := context.WithTimeout(ctx, 15*time.Second)
		err := impl.Start(probe)
		done()
		d.postToUI(func() { d.tracerStarted(sess, ctx, impl, err) })
	}()
}

func (d *nativeWindow) tracerStarted(sess *tracerSession, ctx context.Context, impl tracerSessionEngine, err error) {
	if ctx.Err() != nil || sess.runCtx != ctx {
		return
	}
	if err != nil {
		d.tracerFailure(sess, err)
		return
	}
	sess.notice = impl.Notice()
	if sess.notice != "" && (!isTracerNetMode(sess.mode) || strings.Contains(sess.notice, "检测到加密连接")) {
		d.setToast(sess.notice)
	}
	sess.mode = impl.Mode()
	if oe, ok := impl.(*tracer.OracleEngine); ok && sess.mode == tracer.ModeSessionV {
		events := oe.TakeInitialSessions()
		for i := range events {
			events[i].ID = itoa64(sess.started.UnixNano()) + "/" + events[i].ID
		}
		sess.appendScopedTraceBatch(events, d.app.settings.LocalOracle)
	}
	sess.status = tracerRecording
	sess.lastTick, sess.lastLen = time.Time{}, sess.ring.Total()
	d.tracerPollLoop(sess, ctx, impl)
	d.invalidate()
}

func (d *nativeWindow) tracerFailure(sess *tracerSession, err error) {
	d.tracerStop(sess)
	sess.status = tracerFailed
	if sess.lastErr != "" && sess.lastErr == sess.notice && sess.lastErr != err.Error() {
		sess.lastErr = err.Error() + " · " + sess.lastErr
	} else {
		sess.lastErr = err.Error()
	}
	d.setToast(sess.connName + " 采集失败：" + sess.lastErr)
	d.invalidate()
}

// Only the UI thread publishes batches. A stopped or replaced run cannot update its successor.
func (d *nativeWindow) tracerPollLoop(sess *tracerSession, ctx context.Context, impl tracerSessionEngine) {
	oracle := sess.engine == tracer.EngineOracle
	mssql := sess.engine == tracer.EngineMSSQL
	interval := tracerMSSQLPollInterval
	if oracle {
		interval = time.Second
	}
	consecutiveErrs := 0
	idleLevel := 0
	go func() {
		previousNotice := impl.Notice()
		ociFinished := func() bool {
			if sess.mode != tracer.ModeLocalOCI {
				return false
			}
			fin, ok := impl.(interface{ Finished() bool })
			return ok && fin.Finished()
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if sess.paused.Load() {
				if ociFinished() {
					notice := impl.Notice()
					d.postToUI(func() {
						if ctx.Err() != nil || sess.runCtx != ctx {
							return
						}
						sess.status = tracerStopped
						if notice != "" {
							sess.notice = notice
							d.setToast(notice)
						}
						d.invalidate()
					})
					return
				}
				continue
			}
			pollCtx := ctx
			var done context.CancelFunc
			if oracle && sess.mode != tracer.ModeLocalOCI && !isTracerNetMode(sess.mode) {
				pollCtx, done = context.WithTimeout(ctx, 15*time.Second)
			}
			pollStart := time.Now()
			events, err := impl.Poll(pollCtx)
			var recovered map[string]string
			if oe, ok := impl.(*tracer.OracleEngine); ok && sess.mode == tracer.ModeSQLV {
				recovered = oe.TakeSQLText()
				// Avoid starting a queued poll immediately after a slow database call.
				if time.Since(pollStart) >= interval/2 {
					ticker.Reset(interval)
				}
			}
			// 目标进程退出/管道 EOF 时 Poll 仍会返回关闭前缓冲的最后一批
			// 事件；必须先把 events 发布再转为已停止，不能提前 return。
			finished := ociFinished()
			if sess.mode != tracer.ModeLocalOCI && !isTracerNetMode(sess.mode) && sess.client.pid != 0 && !sess.client.alive() {
				err = tracerErr("客户端已退出或不可访问，请刷新本机客户端")
			}
			if done != nil {
				done()
			}
			if ctx.Err() != nil {
				return
			}
			notice := impl.Notice()
			mssqlFatal := false
			if mssql {
				if err == nil {
					consecutiveErrs = 0
				} else {
					consecutiveErrs++
					mssqlFatal = consecutiveErrs >= 5 || tracerPollFatalError(err)
					if !mssqlFatal {
						idleLevel = 0
						ticker.Reset(tracerMSSQLBackoff(consecutiveErrs))
					}
				}
				if err == nil {
					if len(events) > 0 {
						idleLevel = 0
						ticker.Reset(interval)
					} else if !finished && len(recovered) == 0 {
						if idleLevel < 2 {
							idleLevel++
						}
						ticker.Reset(time.Duration(idleLevel+1) * interval)
					}
				}
			}
			if err == nil && len(events) == 0 && len(recovered) == 0 && notice == previousNotice && !finished {
				continue
			}
			previousNotice = notice
			d.postToUI(func() {
				if ctx.Err() != nil || sess.runCtx != ctx {
					return
				}
				if err != nil {
					if oracle || mssqlFatal {
						d.tracerFailure(sess, err)
					} else {
						sess.lastErr = err.Error()
						d.invalidate()
					}
					return
				}
				if notice != "" && notice != sess.notice {
					sess.notice = notice
					if !isTracerNetMode(sess.mode) || strings.Contains(notice, "检测到加密连接") {
						d.setToast(notice)
					}
					d.invalidate()
				}
				if len(recovered) > 0 {
					d.app.tracer.viewCache = nil
					sess.ring.FillOracleText(itoa64(sess.started.UnixNano())+"/", recovered)
					d.invalidate()
				}
				if len(events) > 0 && sess.status == tracerRecording {
					if oracle {
						for i := range events {
							if backID := events[i].Raw["ociBackfillID"]; backID != "" {
								id := itoa64(sess.started.UnixNano()) + "/" + backID
								rows, _ := strconv.ParseInt(events[i].Raw["ociBackfillRows"], 10, 64)
								fetchUS, _ := strconv.ParseUint(events[i].Raw["ociBackfillDurationUS"], 10, 64)
								d.app.tracer.viewCache = nil
								sess.ring.UpdateByID(id, func(ev *tracer.TraceEvent) {
									ev.RowCount = rows
									ev.DurationMS += float64(fetchUS) / 1000.0
									if ev.DurationMS >= 500 {
										ev.Slow = true
									}
								})
								events[i].ID = ""
								continue
							}
							events[i].ID = itoa64(sess.started.UnixNano()) + "/" + events[i].ID
						}
						kept := events[:0]
						for _, ev := range events {
							if ev.ID != "" {
								kept = append(kept, ev)
							}
						}
						events = kept
					}
					sess.appendScopedTraceBatch(events, d.app.settings.LocalOracle)
					if d.app.tracer.activeSession() == sess && d.app.tracer.selected < 0 && sess.ring.Len() > 0 {
						d.app.tracer.selected = 0
					}
					d.tracerRequestInvalidate(false)
				}
				if finished {
					sess.status = tracerStopped
					if notice != "" {
						sess.notice = notice
						d.setToast(notice)
					}
					d.invalidate()
				}
			})
			if finished || (oracle && err != nil) || (mssql && mssqlFatal) {
				return
			}
		}
	}()
}

func tracerMSSQLBackoff(consecutive int) time.Duration {
	switch {
	case consecutive <= 1:
		return tracerPollBackoffUnit
	case consecutive == 2:
		return 2 * tracerPollBackoffUnit
	case consecutive == 3:
		return 4 * tracerPollBackoffUnit
	default:
		return 8 * tracerPollBackoffUnit
	}
}

var (
	tracerMSSQLPollInterval = 800 * time.Millisecond
	tracerPollBackoffUnit   = time.Second
)

func tracerPollFatalError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"permission", "denied", "not have permission", "权限", "拒绝",
		"login failed", "登录失败", "authentication failed", "认证失败",
		"not exist", "does not exist", "不存在", "no such",
		"18456", "4060", "229", "15247",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

var tracerUIFlushInterval = 200 * time.Millisecond

// tracerRequestInvalidate 合并高频非终态刷屏：200ms 内只排一次尾部刷新，绝不滞留最后一批。
func (d *nativeWindow) tracerRequestInvalidate(force bool) {
	s := &d.app.tracer
	now := time.Now()
	if force || s.lastInvalidate.IsZero() || now.Sub(s.lastInvalidate) >= tracerUIFlushInterval {
		s.lastInvalidate = now
		s.invalidatePending = false
		d.invalidate()
		return
	}
	if s.invalidatePending {
		return
	}
	s.invalidatePending = true
	delay := tracerUIFlushInterval - now.Sub(s.lastInvalidate)
	if delay < 0 {
		delay = 0
	}
	time.AfterFunc(delay, func() {
		d.postToUI(func() {
			s.invalidatePending = false
			s.lastInvalidate = time.Now()
			d.invalidate()
		})
	})
}

// tracerPause 暂停采集（保留连接与服务端会话）。
func (d *nativeWindow) tracerPause(sess *tracerSession) {
	if sess == nil || sess.status != tracerRecording {
		return
	}
	if c := d.app.tracer.capture; c != nil && c.owner == sess {
		c.cancel()
	}
	sess.pendingSQL = nil
	sess.paused.Store(true)
	if pr, ok := sess.impl.(interface{ Pause() }); ok {
		pr.Pause()
	}
	sess.status = tracerPaused
	d.invalidate()
}

// tracerResume 恢复采集。
func (d *nativeWindow) tracerResume(sess *tracerSession) {
	if sess == nil {
		return
	}
	if sess.status == tracerStarting {
		return
	}
	if sess.impl == nil {
		d.tracerStart(sess)
		return
	}
	sess.paused.Store(false)
	if pr, ok := sess.impl.(interface{ Resume() }); ok {
		pr.Resume()
	}
	sess.status = tracerRecording
	sess.lastTick = time.Time{}
	d.invalidate()
}

// tracerStop 停止采集并清理服务端会话（XEvents 必须 DROP）。
func (d *nativeWindow) tracerStop(sess *tracerSession) {
	if sess == nil {
		return
	}
	if c := d.app.tracer.capture; c != nil && c.owner == sess {
		c.cancel()
		d.app.tracer.capture = nil
	}
	sess.diag = oracleDiagnosticView{}
	sess.pendingSQL = nil
	sess.oracleHistory = nil
	sess.sqlCoverage = nil
	sess.binds = oracleBindView{}
	impl := sess.impl
	cancel := sess.cancel
	sess.impl = nil
	sess.cancel = nil
	sess.runCtx = nil
	if cancel != nil {
		cancel()
	}
	if impl != nil {
		ctx, done := context.WithTimeout(context.Background(), 8*time.Second)
		if err := impl.Stop(ctx); err != nil {
			sess.lastErr = err.Error()
			sess.notice = sess.lastErr
			log.Printf("追踪清理未确认: %v", err)
			d.setToast(sess.lastErr)
		}
		done()
	}
	if (sess.mode == tracer.ModeLocalOCI || isTracerNetMode(sess.mode)) && sess.status != tracerReplay {
		prev := strings.TrimSpace(sess.notice)
		if prev != "" && !strings.HasPrefix(prev, "已停止 · ") {
			sess.notice = "已停止 · " + prev
		} else if prev == "" {
			sess.notice = "已停止"
		}
	}
	if sess.status != tracerReplay {
		sess.status = tracerStopped
	}
	d.invalidate()
}

func tracerReleaseSession(sess *tracerSession) {
	if sess == nil {
		return
	}
	if sess.ring != nil {
		sess.ring.Clear()
	}
	if sess.alternateOracleRing != nil {
		sess.alternateOracleRing.Clear()
	}
	sess.replay = nil
	sess.replayPath = ""
	sess.replayFile = nil
	sess.pendingSQL = nil
	sess.oracleHistory = nil
	sess.sqlCoverage = nil
	sess.diag = oracleDiagnosticView{}
	sess.binds = oracleBindView{}
}

// tracerCloseTab 关闭标签：运行中先安全停止再移除。
func (d *nativeWindow) tracerCloseTab(index int) {
	s := &d.app.tracer
	if index < 0 || index >= len(s.sessions) {
		return
	}
	sess := s.sessions[index]
	dropped := traceDropSize(sess)
	d.tracerStop(sess)
	tracerReleaseSession(sess)
	s.viewCache = nil
	s.sessions = slices.Delete(s.sessions, index, index+1)
	switch {
	case len(s.sessions) == 0:
		s.active = -1
	case index < s.active:
		s.active--
	case s.active >= len(s.sessions):
		s.active = len(s.sessions) - 1
	}
	d.tracerSyncActiveFilter()
	s.selected = 0
	d.memoryDropped(dropped, true)
	d.invalidate()
}

// tracerCloseOthers 关闭除 index 外的全部标签。
func (d *nativeWindow) tracerCloseOthers(index int) {
	s := &d.app.tracer
	if index < 0 || index >= len(s.sessions) {
		return
	}
	keep := s.sessions[index]
	var totalDropped uint64
	closed := 0
	for i, sess := range s.sessions {
		if i == index {
			continue
		}
		totalDropped += traceDropSize(sess)
		d.tracerStop(sess)
		tracerReleaseSession(sess)
		closed++
	}
	s.viewCache = nil
	s.sessions = []*tracerSession{keep}
	s.active, s.selected = 0, 0
	d.tracerSyncActiveFilter()
	if closed > 0 {
		d.memoryDropped(totalDropped, true)
	}
	d.invalidate()
}

// tracerCloseAll 关闭全部追踪标签（含服务端清理）。
func (d *nativeWindow) tracerCloseAll() {
	s := &d.app.tracer
	if len(s.sessions) == 0 {
		return
	}
	var totalDropped uint64
	for _, sess := range s.sessions {
		totalDropped += traceDropSize(sess)
		d.tracerStop(sess)
		tracerReleaseSession(sess)
	}
	s.viewCache = nil
	s.sessions = nil
	s.active, s.selected = -1, 0
	d.memoryDropped(totalDropped, true)
	d.invalidate()
}

// tracerStopAllOnExit 程序退出时清理所有服务端会话，杜绝孤儿 XEvent 会话。
func (d *nativeWindow) tracerStopAllOnExit() {
	if d.app == nil {
		return
	}
	if c := d.app.tracer.capture; c != nil {
		c.cancel()
		select {
		case <-c.done:
		case <-time.After(20 * time.Second):
			log.Printf("SQL Trace 退出清理超时，请核对 %s", c.target)
		}
	}
	for _, sess := range d.app.tracer.sessions {
		d.tracerStop(sess)
	}
}

// ---------- 事件视图（过滤 + 排序）----------

type tracerViewKey struct {
	session                        *tracerSession
	ring                           *tracer.Ring
	cursor                         tracer.RingCursor
	replay                         bool
	data                           *tracer.TraceEvent
	count                          int
	first, last, firstSQL, lastSQL string
	window                         apiTimeWindow
	host                           string
	sortKey                        string
	sortCol, sortDir               int
}

type tracerViewCache struct {
	key                 tracerViewKey
	filter              tracer.FilterSpec
	ips                 []string
	events              []tracer.TraceEvent
	top                 []tracer.TopSQL
	total, slow, errors int
}

func sameTracerFilter(a, b tracer.FilterSpec) bool {
	return a.ProceduresOnly == b.ProceduresOnly && a.LocksOnly == b.LocksOnly &&
		a.Schema == b.Schema && a.AppName == b.AppName && a.ClientHost == b.ClientHost &&
		a.ClientIP == b.ClientIP && a.Login == b.Login && a.SQLID == b.SQLID &&
		a.Fingerprint == b.Fingerprint && a.MinDurationMS == b.MinDurationMS && a.Keyword == b.Keyword &&
		a.ExcludeSystem == b.ExcludeSystem && a.SlowOnly == b.SlowOnly &&
		a.ErrorOnly == b.ErrorOnly && a.HideNoise == b.HideNoise && a.SlowMS == b.SlowMS &&
		slices.Equal(a.Databases, b.Databases) && slices.Equal(a.ExcludeDBs, b.ExcludeDBs)
}

// Only the active tab owns a view. The UI publishes a fresh snapshot on a miss,
// so an export holding an older slice can finish without racing a repaint.
func (d *nativeWindow) tracerView() *tracerViewCache {
	s := &d.app.tracer
	sess := s.activeSession()
	if sess == nil {
		s.viewCache = nil
		return nil
	}
	k := tracerViewKey{session: sess, ring: sess.ring, cursor: sess.ring.Cursor(),
		replay: sess.status == tracerReplay, window: sess.apiWindow, host: s.machine.host,
		sortKey: tracerActiveSortKey(s), sortCol: s.sortCol, sortDir: s.sortDir}
	if k.replay && len(sess.replay) > 0 {
		k.data, k.count = unsafe.SliceData(sess.replay), len(sess.replay)
		first, last := &sess.replay[0], &sess.replay[k.count-1]
		k.first, k.last, k.firstSQL, k.lastSQL = first.ID, last.ID, first.SQL, last.SQL
	}
	if c := s.viewCache; c != nil && c.key == k && sameTracerFilter(c.filter, s.filter) && slices.Equal(c.ips, s.machine.ips) {
		return c
	}
	// 实时采集且仍是时间序时，只追回 Ring 的增量尾部；Top SQL 延后到真正查看时再聚合。
	activeSort := tracerActiveSortKey(s)
	if c := s.viewCache; c != nil && !k.replay && !c.key.replay && (activeSort == "" || activeSort == "time") && s.sortCol == 0 &&
		tracerViewBaseKeyEqual(c.key, k) && sameTracerFilter(c.filter, s.filter) && slices.Equal(c.ips, s.machine.ips) {
		if tail, cursor, reset := sess.ring.AppendSinceCursor(c.key.cursor, nil); !reset && cursor == k.cursor {
			newSize := cursor.Size
			drop := c.total + len(tail) - newSize
			fastOK := drop == 0 || (drop > 0 && s.sortDir >= 0 && drop <= len(c.events) && c.total == len(c.events))
			if fastOK {
				if drop > 0 {
					// Only reachable when no filter is active (c.events is the full
					// ordered window), so the evicted prefix is directly visible.
					c.slow -= tracer.CountSlow(c.events[:drop], s.filter.SlowThreshold())
					c.errors -= tracer.CountErrors(c.events[:drop])
					c.events = c.events[drop:]
				}
				c.total = newSize
				if len(tail) > 0 {
					c.slow += tracer.CountSlow(tail, s.filter.SlowThreshold())
					c.errors += tracer.CountErrors(tail)
					f := s.filter
					if f.SlowMS <= 0 {
						f.SlowMS = 500
					}
					compiled := compileTracerFilter(f)
					kept := make([]tracer.TraceEvent, 0, len(tail))
					for _, ev := range tail {
						if sess.apiWindow.matches(ev.At) && s.machine.matchesCompiled(compiled, ev) {
							kept = append(kept, ev)
						}
					}
					if s.sortDir < 0 {
						rev := make([]tracer.TraceEvent, 0, len(kept))
						for i := len(kept) - 1; i >= 0; i-- {
							rev = append(rev, kept[i])
						}
						c.events = append(rev, c.events...)
					} else {
						c.events = append(c.events, kept...)
					}

					c.top = nil
				}
				c.key = k
				return c
			}
		}
	}
	c := &tracerViewCache{key: k, filter: s.filter, ips: slices.Clone(s.machine.ips)}
	c.filter.Databases = slices.Clone(s.filter.Databases)
	c.filter.ExcludeDBs = slices.Clone(s.filter.ExcludeDBs)
	var events []tracer.TraceEvent
	if k.count > 0 {
		events = slices.Clone(sess.replay)
	} else {
		events, c.key.cursor = sess.ring.AppendSnapshotWithCursor(nil)
	}
	// Status counts cover the unfiltered source, including when no rows match.
	if !k.replay || k.count > 0 {
		c.total = len(events)
		c.slow = tracer.CountSlow(events, s.filter.SlowThreshold())
		c.errors = tracer.CountErrors(events)
	}
	f := s.filter
	if f.SlowMS <= 0 {
		f.SlowMS = 500
	}
	compiled := compileTracerFilter(f)

	out := events[:0]
	for _, ev := range events {
		if sess.apiWindow.matches(ev.At) && s.machine.matchesCompiled(compiled, ev) {
			out = append(out, ev)
		}
	}
	clear(events[len(out):])
	switch tracerActiveSortKey(s) {
	case "", "time": // 时间
		if s.sortDir < 0 {
			reverseEvents(out)
		}
	case "dur", "cpu", "reads", "gets", "exec", "avg", "rows", "spid", "clientpid", "sid":
		slices.SortStableFunc(out, func(a, b tracer.TraceEvent) int {
			order := tracerCompareEvents(tracerActiveSortKey(s), a, b)
			if s.sortDir < 0 {
				return -order
			}
			return order
		})
	}
	c.events = out
	s.viewCache = c
	return c
}

func tracerViewBaseKeyEqual(a, b tracerViewKey) bool {
	// 只忽略同一代内追加产生的计数变化，清屏后必须重建。
	a.cursor.Total, a.cursor.Size = 0, 0
	b.cursor.Total, b.cursor.Size = 0, 0
	return a == b
}

// tracerSortableKey 是事件表可排序列的统一白名单。
func tracerSortableKey(key string) bool {
	switch key {
	case "time", "dur", "cpu", "reads", "gets", "exec", "avg", "rows", "spid", "clientpid", "sid":
		return true
	}
	return false
}

func tracerSortColForKey(key string) int {
	switch key {
	case "time":
		return 0
	case "dur":
		return 1
	default:
		return 2
	}
}

// tracerActiveSortKey 读取新 sortKey；兼容旧测试/旧状态里只设置 sortCol 的路径。
func tracerActiveSortKey(s *tracerState) string {
	if s == nil {
		return ""
	}
	if s.sortKey != "" {
		return s.sortKey
	}
	switch s.sortCol {
	case 1:
		return "dur"
	case 0:
		if s.sortDir != 0 {
			return "time"
		}
	}
	return ""
}

func tracerCompareEvents(key string, a, b tracer.TraceEvent) int {
	switch key {
	case "dur":
		return cmp.Compare(a.DurationMS, b.DurationMS)
	case "cpu":
		return cmp.Compare(a.CPUMS, b.CPUMS)
	case "reads":
		if a.Engine == tracer.EngineOracle || b.Engine == tracer.EngineOracle {
			return cmp.Compare(a.DiskReads, b.DiskReads)
		}
		return cmp.Compare(a.LogicalReads, b.LogicalReads)
	case "gets":
		return cmp.Compare(a.BufferGets, b.BufferGets)
	case "exec":
		return cmp.Compare(a.Executions, b.Executions)
	case "avg":
		return cmp.Compare(a.ComparisonMS(), b.ComparisonMS())
	case "rows":
		return cmp.Compare(a.RowCount, b.RowCount)
	case "spid":
		return cmp.Compare(a.SPID, b.SPID)
	case "clientpid":
		return cmp.Compare(a.ClientPID, b.ClientPID)
	case "sid":
		if a.SPID != 0 || b.SPID != 0 {
			return cmp.Compare(a.SPID, b.SPID)
		}
		if a.SessionID < b.SessionID {
			return -1
		}
		if a.SessionID > b.SessionID {
			return 1
		}
		return 0
	}
	return 0
}

// A nil destination borrows the capped read-only cache. Explicit buffers own their copy.
func (d *nativeWindow) tracerEventsInto(dst []tracer.TraceEvent) []tracer.TraceEvent {
	c := d.tracerView()
	if c == nil {
		return nil
	}
	if dst == nil {
		return c.events[:len(c.events):len(c.events)]
	}
	return append(dst, c.events...)
}
func (d *nativeWindow) tracerVisibleEvents() []tracer.TraceEvent { return d.tracerEventsInto(nil) }

func reverseEvents(ev []tracer.TraceEvent) {
	for i, j := 0, len(ev)-1; i < j; i, j = i+1, j-1 {
		ev[i], ev[j] = ev[j], ev[i]
	}
}

type compiledTracerFilter struct {
	tracer.FilterSpec
	numericID int64
	host      string
}

func compileTracerFilter(f tracer.FilterSpec) compiledTracerFilter {
	f.AppName = lowerTrim(f.AppName)
	f.Login = lowerTrim(f.Login)
	f.Keyword = lowerTrim(f.Keyword)
	c := compiledTracerFilter{FilterSpec: f, host: lowerTrim(f.ClientHost)}
	// Session and SQL IDs are exact (EqualFold), including surrounding whitespace.
	if f.SQLID != "" {
		if id, err := strconv.ParseInt(f.SQLID, 10, 64); err == nil && strconv.FormatInt(id, 10) == f.SQLID {
			c.numericID = id
		}
	}
	return c
}

func tracerViewMatches(f tracer.FilterSpec, ev tracer.TraceEvent) bool {
	return compileTracerFilter(f).matches(ev)
}

func (c compiledTracerFilter) matches(ev tracer.TraceEvent) bool {
	f := c.FilterSpec
	eqDB := func(name string) bool { return strings.EqualFold(name, ev.Database) }
	if len(f.Databases) > 0 && !slices.ContainsFunc(f.Databases, eqDB) || slices.ContainsFunc(f.ExcludeDBs, eqDB) {
		return false
	}
	if f.Schema != "" && !strings.EqualFold(f.Schema, ev.Schema) ||
		f.AppName != "" && !tracer.ContainsFoldASCII(strings.TrimSpace(ev.AppName), f.AppName) &&
			(ev.Engine != tracer.EngineOracle || !tracer.ContainsFoldASCII(strings.TrimSpace(ev.Module), f.AppName)) ||
		f.ClientHost != "" && !tracer.ContainsFoldASCII(strings.TrimSpace(ev.ClientHost), c.host) ||
		f.Login != "" && !tracer.ContainsFoldASCII(strings.TrimSpace(ev.Login), f.Login) {
		return false
	}
	if ev.ClientPID > 0 && c.numericID == int64(ev.ClientPID) {
		f.SQLID = ""
	}
	if f.SQLID != "" && (strings.EqualFold(f.SQLID, ev.SessionID) || ev.SPID != 0 && ev.SPID == c.numericID) {
		f.SQLID = ""
	}
	if ev.Engine != tracer.EngineOracle && f.SlowOnly && f.SlowMS > 0 {
		ev.Slow = ev.DurationMS >= f.SlowMS
	}
	return f.Match(ev)
}

// tracerSelectedEvent 返回当前选中事件。
func (d *nativeWindow) tracerSelectedEvent(events []tracer.TraceEvent) (tracer.TraceEvent, bool) {
	i := d.app.tracer.selected
	if i < 0 || i >= len(events) {
		return tracer.TraceEvent{}, false
	}
	return events[i], true
}

// tracerTopSQL 返回当前标签的 Top SQL 聚合。
func (d *nativeWindow) tracerTopSQL() []tracer.TopSQL {
	c := d.tracerView()
	if c == nil {
		return tracer.AggregateTopSQL(nil)
	}
	if c.top == nil {
		top := tracer.AggregateTopSQL(c.events)
		c.top = top[:len(top):len(top)]
	}
	return c.top
}

func tracerTopSortableKey(key string) bool {
	switch key {
	case "calls", "total", "avg", "max", "logical", "errors":
		return true
	}
	return false
}

func tracerTopSortState(s *tracerState) (string, bool) {
	key, desc := s.topSortKey, s.topSortDesc
	if key == "" {
		return "total", true
	}
	return key, desc
}

func tracerTopSortValue(t tracer.TopSQL, key string) float64 {
	switch key {
	case "calls":
		return float64(t.Calls)
	case "avg":
		return t.AvgMS()
	case "max":
		return t.MaxMS
	case "logical":
		return float64(t.TotalLogical)
	case "errors":
		return float64(t.Errors)
	}
	return t.TotalMS
}

// tracerTopSQLSorted 返回不修改 c.top 缓存的排序副本。
func (d *nativeWindow) tracerTopSQLSorted() []tracer.TopSQL {
	top := append([]tracer.TopSQL(nil), d.tracerTopSQL()...)
	key, desc := tracerTopSortState(&d.app.tracer)
	slices.SortStableFunc(top, func(a, b tracer.TopSQL) int {
		x, y := tracerTopSortValue(a, key), tracerTopSortValue(b, key)
		order := 0
		if x < y {
			order = -1
		} else if x > y {
			order = 1
		}
		if desc {
			return -order
		}
		return order
	})
	return top
}

// tracerEventByIndex 按可见下标取事件。
func (d *nativeWindow) tracerEventByIndex(i int) (tracer.TraceEvent, bool) {
	events := d.tracerVisibleEvents()
	if i < 0 || i >= len(events) {
		return tracer.TraceEvent{}, false
	}
	return events[i], true
}

// tracerStats 汇总状态栏需要的计数。
func (d *nativeWindow) tracerStats() (total int, slow int, errors int, rate float64) {
	c := d.tracerView()
	if c == nil {
		return 0, 0, 0, 0
	}
	return c.total, c.slow, c.errors, c.key.session.ratePerSec(time.Now())
}

// tracerSnapshotDirOrDefault 返回快照目录（复用 OpsTool 数据目录）。
func (d *nativeWindow) tracerSnapshotDirOrDefault() string {
	if d.app.tracer.snapshotDir != "" {
		return d.app.tracer.snapshotDir
	}
	if d.liveDataDir != "" {
		return d.liveDataDir + "\\tracer"
	}
	return "tracer"
}

func (d *nativeWindow) enterTracer() {
	if !d.app.tracer.enabled {
		d.app.tracer.enabled = true
		d.app.tracer.hostSel = 0
	}
	d.tracerReloadRecords()
	if d.app.tracer.sidebarTab == 0 {
		d.refreshOCIClients()
	}
}

// tracerReloadRecords 重新扫描快照目录。
func (d *nativeWindow) tracerReloadRecords() {
	s := &d.app.tracer
	dir := d.tracerSnapshotDirOrDefault()
	if d.hwnd == 0 {
		s.records = tracer.ListSnapshots(dir)
		return
	}
	d.queueSnapshotScan(dir)
}

func (d *nativeWindow) queueSnapshotScan(dir string) {
	s := &d.app.tracer
	if s.recordsLoading {
		s.recordsPending = true
		return
	}
	s.recordsLoading = true
	go func() {
		rows := tracer.ListSnapshots(dir)
		d.postToUI(func() {
			s.recordsLoading = false
			if d.app == nil || s != &d.app.tracer {
				return
			}
			if s.recordsPending || dir != d.tracerSnapshotDirOrDefault() {
				s.recordsPending = false
				d.queueSnapshotScan(d.tracerSnapshotDirOrDefault())
				return
			}
			if rows == nil {
				rows = []tracer.SnapshotFile{}
			}
			s.records = rows
			d.invalidate()
		})
	}()
}
