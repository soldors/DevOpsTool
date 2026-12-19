package main

// connection_status_windows.go · 左下角连接状态栏的唯一派生入口。
//
// 数据流（单一数据源）：
//   - SQL 执行上下文永远来自 activeSQLTab().Context()（session.assetID/queryDatabase/ctxSchema）；
//   - 对象浏览器只维护 explorerSelectedNode 私有浏览态，不参与本文件任何派生；
//   - 连接实时信息（名称/地址/库/只读/在线）统一经 connStore.Get 解析；
//   - 状态栏、SQL 工具栏与右上角连接胶囊全部读取 resolveStatusBarConnState 的结果。
//
// 只有标签生命周期、工具栏显式切换和绑定连接的状态变化可以调用
// refreshConnectionStatusBar 标脏缓存，对象树选中/右键/详情不得调用。

import (
	"reflect"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
)

// connRecord 是某条已保存连接在 UI 侧所需的只读快照。
type connRecord struct {
	ID       string
	Name     string
	Host     string
	Port     string
	Database string
	Driver   string
	ReadOnly bool
	Locked   bool
	Online   bool
}

// HostPort 返回连接状态栏使用的地址文案；主机为空时返回空串。
func (r connRecord) HostPort() string {
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	port := strings.TrimSpace(r.Port)
	if port == "" {
		return host
	}
	return host + ":" + port
}

// connStore 是连接记录的只读视图。Get 不缓存，始终按当前资产列表与连接健康实时解析，
// 因此改名、改地址、删除连接后无需额外重建存储。
type connStore struct {
	assets   []asset
	health   map[string]explorerHealth
	identity map[string]string
}

// Get 按连接 ID 解析当前记录；连接不存在时返回 false。
func (s connStore) Get(id string) (connRecord, bool) {
	if id == "" {
		return connRecord{}, false
	}
	for i := range s.assets {
		a := s.assets[i]
		if a.id != id {
			continue
		}
		rec := connRecord{
			ID: a.id, Name: a.name, Host: a.host, Port: a.port, Database: a.db,
			Driver: a.driver, ReadOnly: a.readOnly, Locked: a.policy == ReadOnlyForceLocked,
		}
		if h, ok := s.health[id]; ok {
			// 健康条目必须属于当前连接身份；身份已变化时旧健康立即失效。
			// identity 为空表示旧版/测试夹具条目，按既有规则兼容。
			current := s.identity[id]
			if h.identity == "" || current == "" || h.identity == current {
				// 只认最近一次已确认的结果：成功=在线，失败/已断开=离线。
				rec.Online = h.ok && !h.bad
			}
		}
		return rec, true
	}
	return connRecord{}, false
}

// connIdentityParts 生成连接身份指纹：只包含会改变实际连接落点的字段。
func connIdentityParts(driver, host, port, database, tlsMode, credential, user string) string {
	return strings.Join([]string{
		strings.TrimSpace(driver), strings.TrimSpace(host), strings.TrimSpace(port),
		strings.TrimSpace(database), strings.TrimSpace(tlsMode),
		strings.TrimSpace(credential), strings.TrimSpace(user),
	}, "\x1f")
}

// targetIdentity 返回请求冻结目标的连接身份指纹。
func targetIdentity(t core.Target) string {
	return connIdentityParts(string(t.Driver), t.Host, strconv.Itoa(t.Port), t.Database,
		t.TLSMode, string(t.CredentialRef), t.ConnectUser) + "\x1f" +
		strings.TrimSpace(t.OracleConnectMode) + "\x1f" + strings.TrimSpace(t.OracleRole) + "\x1f" + t.SSHTunnelHostID
}

// assetIdentity 在无真实资产库时退回 UI 资产字段（无凭据/TLS 信息）。
func assetIdentity(a asset) string {
	return connIdentityParts(a.driver, a.host, a.port, a.db, "", "", "")
}

// connectionIdentity 返回某连接在当前时刻的实际身份。
// 真实模式下以资产库记录为准，保证地址/驱动/凭据修改后身份随之变化。
func (d *nativeWindow) connectionIdentity(assetID string) string {
	if d == nil || assetID == "" {
		return ""
	}
	if d.live != nil && d.live.assets != nil {
		if rec, ok := d.live.assets.Get(core.AssetID(assetID)); ok {
			return targetIdentity(rec.Target())
		}
	}
	if a := d.app.assetFor(assetID); a != nil {
		return assetIdentity(*a)
	}
	return ""
}

// connections 汇总当前 UI 线程可见的连接存储。
func (d *nativeWindow) connections() connStore {
	if d == nil || d.app == nil {
		return connStore{}
	}
	health := d.sharedHealth()
	identities := make(map[string]string, len(d.app.assets))
	for i := range d.app.assets {
		id := d.app.assets[i].id
		identities[id] = d.connectionIdentity(id)
	}
	return connStore{assets: d.app.assets, health: health, identity: identities}
}

// invalidateStaleConnectionHealth 在连接资产重载后清除身份已变化的健康条目。
// 只删除带身份指纹的条目，旧版/夹具条目保持兼容。
func (d *nativeWindow) invalidateStaleConnectionHealth() {
	if d == nil || d.app == nil {
		return
	}
	health := d.sharedHealth()
	for id, h := range health {
		if h.identity == "" {
			continue
		}
		if current := d.connectionIdentity(id); current == "" || current != h.identity {
			delete(health, id)
		}
	}
}

// applyExplorerHealth 把一次对象浏览终态写入连接健康。
//
// 语义：
//   - 用户取消或被新请求替代（ErrCanceled）不改变最近一次已确认的健康状态；
//   - 超时按交付约定视为当前目标的有效连接失败并转为离线，
//     即使 browse.Service 把 ErrTimeout 也映射成 BrowseCanceled 状态；
//   - 失败携带的冻结目标身份必须与当前连接身份一致，迟到的旧目标事件不得
//     改变新目标健康；
//   - 只有有效成功/失败才更新健康。
func (d *nativeWindow) applyExplorerHealth(s *session, assetID string, ev core.Event, started time.Time, hadStart bool) {
	if d == nil || s == nil || assetID == "" {
		return
	}
	state := core.BrowseState(ev.State)
	if ev.Err != nil && ev.Err.Kind == core.ErrCanceled {
		// 用户取消/请求被替代不是连接结论：保留最近一次已确认的在线或离线状态。
		return
	}
	if state == core.BrowseCanceled && ev.Err == nil {
		// 无错误且状态为 canceled 的上报同样按取消处理。
		return
	}
	if ev.Err == nil && state != core.BrowseReady {
		return
	}
	current := d.connectionIdentity(assetID)
	if current == "" {
		// 连接已删除：不再写入健康。
		return
	}
	if ev.Target != nil {
		if id := string(ev.Target.AssetID); id != "" && id != assetID {
			return
		}
		if frozen := targetIdentity(*ev.Target); frozen != "" && frozen != current {
			// 迟到事件来自旧地址/驱动/凭据，不能污染新目标的健康。
			return
		}
	}
	health := explorerHealth{ok: ev.Err == nil, bad: ev.Err != nil, identity: current}
	if hadStart {
		health.ms = time.Since(started).Milliseconds()
	}
	if until := d.disconnectedAt[assetID]; !until.IsZero() && hadStart && !started.After(until) {
		return
	}
	s.explorer.status = d.sharedHealth()
	s.explorer.status[assetID] = health
	// 连接完成/掉线的实时反馈：仅当该连接是激活标签的执行目标时刷新状态栏。
	d.refreshConnectionStatusFor(assetID)
}

// activeSQLTab 返回当前激活的 SQL 标签；0 标签空态返回 nil。
func (d *nativeWindow) activeSQLTab() *session {
	if d == nil || d.app == nil {
		return nil
	}
	return d.app.currentSession()
}

// Context 返回该标签的 SQL 执行上下文，是连接/库/Schema 的唯一数据源。
// 写入只允许来自标签生命周期和工具栏显式切换；对象树浏览不得写入。
func (s *session) Context() tabContext {
	if s == nil {
		return tabContext{}
	}
	return tabContext{ConnID: s.assetID, Database: s.queryDatabase, Schema: s.ctxSchema}
}

// tabContextOf 在标签上下文基础上补齐连接默认库，供三处 UI 同源读取。
func (d *nativeWindow) tabContextOf(s *session) tabContext {
	if s == nil {
		return tabContext{}
	}
	ctx := s.Context()
	if ctx.ConnID == "" || ctx.Database != "" {
		return ctx
	}
	if rec, ok := d.connections().Get(ctx.ConnID); ok {
		ctx.Database = rec.Database
	}
	return ctx
}

// statusBarConnState 是状态栏/工具栏/连接胶囊共同消费的派生结果。
type statusBarConnState struct {
	TabOpen  bool   // 是否存在激活的 SQL 标签
	Bound    bool   // 标签是否绑定到仍然存在的连接
	ConnID   string // 执行上下文连接 ID
	ConnName string // 连接名称（实时解析）
	Host     string
	Port     string
	Database string
	Driver   string
	ReadOnly bool
	Locked   bool
	Online   bool
	Text     string // 左下角状态栏完整文案
}

// resolveStatusBarConnState 是连接状态栏的唯一派生函数。
//
//	激活标签 + 连接存在：<ConnName> (<Host:Port>) · <Database>（无库省略）
//	激活标签 + 未绑定/连接已删除：未绑定连接
//	0 标签空态：未打开查询（绝不回退读取对象树选中节点）
func (d *nativeWindow) resolveStatusBarConnState() statusBarConnState {
	tab := d.activeSQLTab()
	if tab == nil {
		return statusBarConnState{Text: "未打开查询"}
	}
	ctx := d.tabContextOf(tab)
	if ctx.ConnID == "" {
		return statusBarConnState{TabOpen: true, Text: "未绑定连接"}
	}
	rec, ok := d.connections().Get(ctx.ConnID)
	if !ok {
		return statusBarConnState{TabOpen: true, ConnID: ctx.ConnID, Text: "未绑定连接"}
	}
	st := statusBarConnState{
		TabOpen: true, Bound: true, ConnID: rec.ID, ConnName: rec.Name,
		Host: rec.Host, Port: rec.Port, Driver: rec.Driver,
		Database: firstNonEmpty(ctx.Database, rec.Database),
		ReadOnly: rec.ReadOnly, Online: rec.Online,
	}
	var b strings.Builder
	name := rec.Name
	if name == "" {
		name = rec.ID
	}
	b.WriteString(name)
	if hp := rec.HostPort(); hp != "" {
		b.WriteString(" (")
		b.WriteString(hp)
		b.WriteString(")")
	}
	if st.Database != "" {
		b.WriteString(" · ")
		b.WriteString(st.Database)
	}
	if strings.EqualFold(st.Driver, string(core.DriverOracle)) && ctx.Schema != "" &&
		!strings.EqualFold(ctx.Schema, st.Database) {
		b.WriteString(" · ")
		b.WriteString(ctx.Schema)
	}
	st.Text = b.String()
	return st
}

// statusBarConnCache 缓存派生结果，避免每次重绘都重建状态。
type statusBarConnCache struct {
	valid bool
	state statusBarConnState
}

// statusBarConnState 读取缓存（未标脏时重新派生）。
func (d *nativeWindow) statusBarConnState() statusBarConnState {
	if d == nil {
		return statusBarConnState{Text: "未打开查询"}
	}
	if !d.connStatus.valid {
		d.connStatus.state = d.resolveStatusBarConnState()
		d.connStatus.valid = true
	}
	return d.connStatus.state
}

// refreshConnectionStatusBar 是状态栏标脏重绘的唯一入口。
// 调用白名单：标签切换/新建/关闭、工具栏显式切换连接或库、绑定连接状态变化。
func (d *nativeWindow) refreshConnectionStatusBar() {
	if d == nil {
		return
	}
	d.connStatus = statusBarConnCache{}
	d.statusBarDirty = true
	if d.hwnd != 0 {
		invalidateRegion(d.hwnd, &d.layout.statusBar)
	}
}

// refreshConnectionStatusFor 仅在指定连接是当前激活标签的执行目标时刷新状态栏。
// 用于连接完成、断开、掉线等被动事件，避免无关连接触发状态栏重绘。
func (d *nativeWindow) refreshConnectionStatusFor(connID string) {
	if d == nil || connID == "" {
		return
	}
	tab := d.activeSQLTab()
	if tab == nil || tab.Context().ConnID != connID {
		return
	}
	d.refreshConnectionStatusBar()
}

// Explorer nodes can be private to a tab, but health belongs to the saved target.
func (d *nativeWindow) sharedHealth() map[string]explorerHealth {
	if d.connectionHealth == nil {
		d.connectionHealth = make(map[string]explorerHealth)
	}
	bind := func(s *session) {
		if s == nil {
			return
		}
		// A restored tree may bring its own map. Merge it once, never walk the shared map on every paint.
		if len(s.explorer.status) > 0 && reflect.ValueOf(s.explorer.status).Pointer() != reflect.ValueOf(d.connectionHealth).Pointer() {
			for id, h := range s.explorer.status {
				if _, ok := d.connectionHealth[id]; !ok && d.disconnectedAt[id].IsZero() {
					d.connectionHealth[id] = h
				}
			}
		}
		s.explorer.status = d.connectionHealth
	}
	bind(d.app.currentSession())
	bind(d.emptyExplorer)
	for _, s := range d.app.sessions {
		bind(s)
	}
	return d.connectionHealth
}

func (d *nativeWindow) disconnectAssetHealth(id string) {
	delete(d.sharedHealth(), id)
	if d.disconnectedAt == nil {
		d.disconnectedAt = map[string]time.Time{}
	}
	d.disconnectedAt[id] = time.Now()
	delete(d.app.inventory.tests, id)
	d.refreshConnectionStatusFor(id)
}

func (d *nativeWindow) markAssetHealth(id, identity string, ok bool) {
	if identity == "" || identity != d.connectionIdentity(id) {
		return
	}
	d.sharedHealth()[id] = explorerHealth{ok: ok, bad: !ok, identity: identity}
	d.refreshConnectionStatusFor(id)
	d.invalidate()
}
