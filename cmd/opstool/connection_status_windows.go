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
	"strings"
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
	assets []asset
	health map[string]explorerHealth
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
			Driver: a.driver, ReadOnly: a.readOnly,
		}
		if h, ok := s.health[id]; ok {
			// 只认最近一次对象浏览的结果：成功=在线，失败/已断开=离线。
			rec.Online = h.ok && !h.bad
		}
		return rec, true
	}
	return connRecord{}, false
}

// connections 汇总当前 UI 线程可见的连接存储。
// 在线状态只读取活动标签共享的对象树健康表；不读取任何浏览选中节点。
func (d *nativeWindow) connections() connStore {
	if d == nil || d.app == nil {
		return connStore{}
	}
	health := make(map[string]explorerHealth)
	if s := d.app.currentSession(); s != nil {
		for id, h := range s.explorer.status {
			health[id] = h
		}
	}
	return connStore{assets: d.app.assets, health: health}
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
