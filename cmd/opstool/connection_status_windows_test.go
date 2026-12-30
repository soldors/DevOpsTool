package main

// connection_status_windows_test.go · 连接状态栏单一数据源回归。
//
// 覆盖：
//   - resolveStatusBarConnState 的 5 种状态（在线/离线/未绑定/连接已删除/0 标签空态）；
//   - 对象树左键、右键命中与右侧详情栏不修改 activeTab.Context，也不刷新状态栏；
//   - 多标签切换与连接断开/重连对状态栏的精准同步。

import (
	"path/filepath"
	"testing"

	"opstool/internal/core"
	assetstore "opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

func connBarAssets() (asset, asset) {
	conn1 := asset{
		id: "conn1", name: "1", env: envProd, driver: "SQL Server",
		host: "127.0.0.1", port: "1433", db: "IcsHis6", kind: moduleSQL, readOnly: true,
	}
	conn2 := asset{
		id: "conn2", name: "2", env: envTest, driver: "PostgreSQL",
		host: "127.0.0.1", port: "5432", db: "DBTEST", kind: moduleSQL, readOnly: true,
	}
	return conn1, conn2
}

// newConnBarWindow 构造一个绑定 conn1/IcsHis6 的 SQL 标签窗口。
func newConnBarWindow(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	conn1, conn2 := connBarAssets()
	app := newWorkbenchState()
	app.theme = newTheme(false)
	app.module = moduleSQL
	app.assets = []asset{conn1, conn2}
	app.sessions = []*session{{
		id: 1, name: "查询 1.sql", assetID: "conn1", queryDatabase: "IcsHis6", view: defaultView(),
	}}
	app.active = 0
	app.nextID = 2
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &d.windowHover
	s := app.sessions[0]
	s.explorer.status = map[string]explorerHealth{"conn1": {ok: true, ms: 12}}
	return d, s
}

func TestResolveStatusBarConnStateMatrix(t *testing.T) {
	t.Run("online", func(t *testing.T) {
		d, _ := newConnBarWindow(t)
		st := d.resolveStatusBarConnState()
		if !st.TabOpen || !st.Bound || !st.Online {
			t.Fatalf("expected open/bound/online, got %+v", st)
		}
		if want := "1 (127.0.0.1:1433) · IcsHis6"; st.Text != want {
			t.Fatalf("text=%q want %q", st.Text, want)
		}
		if !st.ReadOnly || st.ConnName != "1" || st.Database != "IcsHis6" {
			t.Fatalf("state fields=%+v", st)
		}
	})

	t.Run("offline", func(t *testing.T) {
		d, s := newConnBarWindow(t)
		s.explorer.status["conn1"] = explorerHealth{bad: true, ok: false}
		st := d.resolveStatusBarConnState()
		if !st.Bound || st.Online {
			t.Fatalf("expected bound/offline, got %+v", st)
		}
		if want := "1 (127.0.0.1:1433) · IcsHis6"; st.Text != want {
			t.Fatalf("offline text must keep target identity: %q", st.Text)
		}
	})

	t.Run("unbound", func(t *testing.T) {
		d, s := newConnBarWindow(t)
		s.assetID, s.queryDatabase = "", ""
		st := d.resolveStatusBarConnState()
		if !st.TabOpen || st.Bound {
			t.Fatalf("expected open/unbound, got %+v", st)
		}
		if st.Text != "未绑定连接" {
			t.Fatalf("text=%q", st.Text)
		}
	})

	t.Run("deleted-connection", func(t *testing.T) {
		d, s := newConnBarWindow(t)
		s.assetID = "deleted"
		st := d.resolveStatusBarConnState()
		if st.Bound {
			t.Fatalf("deleted connection must not be bound: %+v", st)
		}
		if st.Text != "未绑定连接" || st.ConnID != "deleted" {
			t.Fatalf("state=%+v", st)
		}
	})

	t.Run("no-tabs", func(t *testing.T) {
		d, _ := newConnBarWindow(t)
		d.app.sessions = nil
		d.app.active = -1
		st := d.resolveStatusBarConnState()
		if st.TabOpen || st.Bound {
			t.Fatalf("0 tabs must be empty state: %+v", st)
		}
		if st.Text != "未打开查询" {
			t.Fatalf("text=%q", st.Text)
		}
	})

	t.Run("no-default-database", func(t *testing.T) {
		d, s := newConnBarWindow(t)
		for i := range d.app.assets {
			if d.app.assets[i].id == "conn1" {
				d.app.assets[i].db = ""
			}
		}
		s.queryDatabase = ""
		st := d.resolveStatusBarConnState()
		if want := "1 (127.0.0.1:1433)"; st.Text != want {
			t.Fatalf("text=%q want %q", st.Text, want)
		}
	})
}

func addConn2ExplorerNodes(t *testing.T, d *nativeWindow, s *session) (dbNode, tableNode *explorerNode) {
	t.Helper()
	root := &explorerNode{id: explorerRootID("conn2"), asset: "conn2", label: "2",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase}, open: true, loaded: true}
	db := &explorerNode{id: root.id + "/db:DBTEST", asset: "conn2", parent: root.id, label: "DBTEST",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "DBTEST", Name: "DBTEST"},
		open:  true, loaded: true}
	table := &explorerNode{id: db.id + "/t:orders", asset: "conn2", parent: db.id, label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "DBTEST", Schema: "public", Name: "orders"}}
	root.children = []string{db.id}
	db.children = []string{table.id}
	for _, n := range []*explorerNode{root, db, table} {
		s.explorer.nodes[n.id] = n
	}
	return db, table
}

// 对象树左键/右键/详情栏全程不得改写状态栏与 activeTab.Context。
func TestExplorerBrowsingDoesNotMutateActiveTabContext(t *testing.T) {
	d, s := newConnBarWindow(t)
	s.explorer.nodes = map[string]*explorerNode{}
	db, table := addConn2ExplorerNodes(t, d, s)
	// 先让状态栏缓存生效，随后任何浏览动作都不应标脏它。
	_ = d.statusBarConnState()
	d.statusBarDirty = false
	before := d.resolveStatusBarConnState()

	// 左键单击 conn2 下的数据库节点。
	d.v4SelectNode(s, db.id)
	// 右键命中 conn2 下的表节点（与 showExplorerMenu 的前置选择一致）。
	d.noteExplorerNodeSelected(s, table)
	// 右侧详情栏查看 conn2 的表结构。
	d.openExplorerNodeDetails(s, table)

	if ctx := s.Context(); ctx.ConnID != "conn1" || ctx.Database != "IcsHis6" {
		t.Fatalf("explorer browsing mutated active context: %+v", ctx)
	}
	after := d.resolveStatusBarConnState()
	if after.Text != before.Text || after.Online != before.Online || after.Bound != before.Bound {
		t.Fatalf("status bar drifted after explorer browsing: before=%+v after=%+v", before, after)
	}
	if want := "1 (127.0.0.1:1433) · IcsHis6"; after.Text != want {
		t.Fatalf("status text=%q want %q", after.Text, want)
	}
	if d.statusBarDirty {
		t.Fatal("explorer browsing must not mark connection status bar dirty")
	}
	// 浏览选中态只落在私有字段，不参与状态栏派生。
	if d.explorerSelectedNode.ConnID != "conn2" {
		t.Fatalf("explorerSelectedNode=%+v", d.explorerSelectedNode)
	}
}

// 直接走对象树「展开/连接另一条连接」的真实入口，确认只写浏览态。
func TestExplorerAssetSelectionKeepsExecutionContext(t *testing.T) {
	d, s := newConnBarWindow(t)
	store, err := assetstore.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatalf("open asset store: %v", err)
	}
	if err := store.Save(assetstore.Record{
		ID: core.AssetID("conn2"), Name: "2", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "DBTEST",
		CredentialRef: core.CredentialRef("conn2"),
	}); err != nil {
		t.Fatalf("save asset: %v", err)
	}
	d.live = &liveWorkbench{assets: store}
	s.explorerState()
	rootID := explorerRootID("conn2")
	s.explorer.nodes[rootID] = &explorerNode{
		id: rootID, asset: "conn2", label: "2", loaded: true,
		request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase},
	}
	_ = d.statusBarConnState()
	d.statusBarDirty = false

	d.explorerAsset(s, "conn2")

	if ctx := s.Context(); ctx.ConnID != "conn1" || ctx.Database != "IcsHis6" {
		t.Fatalf("explorerAsset mutated execution context: %+v", ctx)
	}
	if got := d.statusBarConnState().Text; got != "1 (127.0.0.1:1433) · IcsHis6" {
		t.Fatalf("status text=%q", got)
	}
	if d.statusBarDirty {
		t.Fatal("explorerAsset must not mark connection status bar dirty")
	}
	if d.explorerSelectedNode.ConnID != "conn2" {
		t.Fatalf("explorerSelectedNode=%+v", d.explorerSelectedNode)
	}
}

// publishConnHealthEvent 投递一次对象浏览终态（与 onExplorerBrowse 的真实入口一致）。
func publishConnHealthEvent(t *testing.T, d *nativeWindow, s *session, target *core.Target, state core.BrowseState, e *core.Error) {
	t.Helper()
	assetID := s.assetID
	if target != nil {
		assetID = string(target.AssetID)
	}
	nodeID := "conn-health-node"
	s.explorerState()
	s.explorer.nodes[nodeID] = &explorerNode{id: nodeID, asset: assetID}
	id := core.BrowseID("conn-health-" + string(state))
	s.explorer.pending = map[core.BrowseID]explorerLoad{id: {node: nodeID, cancel: func() {}}}
	ev := core.Event{Kind: core.EventBrowse, ID: string(id), State: string(state), Target: target, Err: e}
	if e == nil {
		ev.Payload = &browse.BrowseResult{}
	}
	if !d.onExplorerBrowse(s, ev) {
		t.Fatal("explorer event was not handled")
	}
}

// 连接身份变化后旧健康失效，迟到旧目标事件不得让新目标在线。
func TestConnStatusIdentityChangeInvalidatesHealth(t *testing.T) {
	d, s := newConnBarWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	s.explorer.status = map[string]explorerHealth{}
	store, err := assetstore.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	old := assetstore.Record{
		ID: core.AssetID("conn1"), Name: "1", Environment: core.EnvTesting,
		Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433, Database: "IcsHis6",
		CredentialRef: "cred1",
	}
	if err := store.Save(old); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	d.reloadLiveAssets()

	publishConnHealthEvent(t, d, s, ptrTarget(old.Target()), core.BrowseReady, nil)
	if !d.statusBarConnState().Online {
		t.Fatal("old target must be online")
	}

	// 改地址：旧健康立即失效，迟到的旧目标成功事件不得生效。
	updated := old
	updated.Host = "127.0.0.2"
	if err := store.Save(updated); err != nil {
		t.Fatal(err)
	}
	d.reloadLiveAssets()
	afterEdit := d.statusBarConnState()
	if afterEdit.Host != updated.Host || afterEdit.Online {
		t.Fatalf("new address inherited old health: %+v", afterEdit)
	}
	publishConnHealthEvent(t, d, s, ptrTarget(old.Target()), core.BrowseReady, nil)
	if afterLate := d.statusBarConnState(); afterLate.Online {
		t.Fatalf("late old-target event revived new target: %+v", afterLate)
	}
	publishConnHealthEvent(t, d, s, ptrTarget(updated.Target()), core.BrowseReady, nil)
	if !d.statusBarConnState().Online {
		t.Fatal("new target success did not enable online")
	}

	// 改凭据：同样使旧健康失效。
	cred := updated
	cred.CredentialRef = "cred2"
	if err := store.Save(cred); err != nil {
		t.Fatal(err)
	}
	d.reloadLiveAssets()
	if d.statusBarConnState().Online {
		t.Fatal("credential change kept stale health")
	}
	publishConnHealthEvent(t, d, s, ptrTarget(updated.Target()), core.BrowseReady, nil)
	if d.statusBarConnState().Online {
		t.Fatal("late old-credential event revived health")
	}
	publishConnHealthEvent(t, d, s, ptrTarget(cred.Target()), core.BrowseReady, nil)
	if !d.statusBarConnState().Online {
		t.Fatal("new credential target success did not enable online")
	}
}

func ptrTarget(t core.Target) *core.Target { return &t }

// 用户取消或被替代保留最近一次已确认状态；明确失败仍更新。
func TestConnStatusCancelPreservesConfirmedHealth(t *testing.T) {
	d, s := newConnBarWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	if !d.statusBarConnState().Online {
		t.Fatal("fixture target must be online")
	}
	canceled := core.NewError(core.ErrCanceled, "browse.run", "browse canceled", nil)
	// 用户取消。
	publishConnHealthEvent(t, d, s, nil, core.BrowseCanceled, canceled)
	if st := d.statusBarConnState(); !st.Online {
		t.Fatalf("user cancel changed confirmed health: %+v", st)
	}
	// 请求被新请求替代（服务同样发布 canceled）。
	publishConnHealthEvent(t, d, s, nil, core.BrowseCanceled, canceled)
	if st := d.statusBarConnState(); !st.Online {
		t.Fatalf("superseded request changed confirmed health: %+v", st)
	}
	// 明确连接失败仍按既有规则更新为离线。
	publishConnHealthEvent(t, d, s, nil, core.BrowseFailed,
		core.NewError(core.ErrAddress, "browse.run", "connect failed", nil))
	if st := d.statusBarConnState(); st.Online {
		t.Fatalf("valid failure did not mark offline: %+v", st)
	}
	// 失败之后收到取消：保留已确认的离线状态。
	publishConnHealthEvent(t, d, s, nil, core.BrowseCanceled, canceled)
	if st := d.statusBarConnState(); st.Online {
		t.Fatalf("cancel after confirmed failure changed health: %+v", st)
	}
	// 有效成功恢复在线。
	publishConnHealthEvent(t, d, s, nil, core.BrowseReady, nil)
	if st := d.statusBarConnState(); !st.Online {
		t.Fatalf("valid success did not restore online: %+v", st)
	}
}

// 超时按有效失败处理：即使状态是 BrowseCanceled，当前目标也转离线；
// 旧连接身份的迟到超时不得影响新目标。
func TestConnStatusTimeoutMarksCurrentTargetOffline(t *testing.T) {
	d, s := newConnBarWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	s.explorer.status = map[string]explorerHealth{}
	store, err := assetstore.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	old := assetstore.Record{
		ID: core.AssetID("conn1"), Name: "1", Environment: core.EnvTesting,
		Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433, Database: "IcsHis6",
		CredentialRef: "cred1",
	}
	if err := store.Save(old); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	d.reloadLiveAssets()
	publishConnHealthEvent(t, d, s, ptrTarget(old.Target()), core.BrowseReady, nil)
	if !d.statusBarConnState().Online {
		t.Fatal("fixture must start online")
	}

	// browse.Service.finish 把 ErrTimeout 也映射为 BrowseCanceled 状态。
	publishConnHealthEvent(t, d, s, ptrTarget(old.Target()), core.BrowseCanceled,
		core.NewError(core.ErrTimeout, "browse.run", "connection probe timed out", nil))
	if st := d.statusBarConnState(); st.Online {
		t.Fatalf("current-target timeout left connection green: %+v", st)
	}

	// 取消仍保留已确认的离线状态。
	publishConnHealthEvent(t, d, s, ptrTarget(old.Target()), core.BrowseCanceled,
		core.NewError(core.ErrCanceled, "browse.run", "user canceled", nil))
	if st := d.statusBarConnState(); st.Online {
		t.Fatalf("cancel after timeout changed confirmed offline: %+v", st)
	}

	// 新目标成功恢复在线后，旧身份的迟到超时必须被忽略。
	updated := old
	updated.Host = "127.0.0.2"
	if err := store.Save(updated); err != nil {
		t.Fatal(err)
	}
	d.reloadLiveAssets()
	publishConnHealthEvent(t, d, s, ptrTarget(updated.Target()), core.BrowseReady, nil)
	if !d.statusBarConnState().Online {
		t.Fatal("new target success did not enable online")
	}
	publishConnHealthEvent(t, d, s, ptrTarget(old.Target()), core.BrowseCanceled,
		core.NewError(core.ErrTimeout, "browse.run", "late old target timed out", nil))
	if st := d.statusBarConnState(); !st.Online {
		t.Fatalf("late old-target timeout changed new target health: %+v", st)
	}
	// 新目标自己的超时仍然转离线。
	publishConnHealthEvent(t, d, s, ptrTarget(updated.Target()), core.BrowseCanceled,
		core.NewError(core.ErrTimeout, "browse.run", "new target timed out", nil))
	if st := d.statusBarConnState(); st.Online {
		t.Fatalf("new-target timeout left connection green: %+v", st)
	}
}

func TestStatusBarFollowsActiveTab(t *testing.T) {
	d, s := newConnBarWindow(t)
	conn1Text := "1 (127.0.0.1:1433) · IcsHis6"
	if got := d.statusBarConnState().Text; got != conn1Text {
		t.Fatalf("initial=%q", got)
	}

	d.newExplorerQuery("conn2", "DBTEST", "查询 2", "")
	tab2 := d.activeSQLTab()
	if tab2 == nil || tab2.Context().ConnID != "conn2" || tab2.Context().Database != "DBTEST" {
		t.Fatalf("new tab context=%+v", tab2)
	}
	if got := d.statusBarConnState().Text; got != "2 (127.0.0.1:5432) · DBTEST" {
		t.Fatalf("tab2 text=%q", got)
	}
	if s.Context().ConnID != "conn1" || s.Context().Database != "IcsHis6" {
		t.Fatalf("creating a new tab must not mutate tab1: %+v", s.Context())
	}

	// 切回查询 1。
	d.activateSession(0)
	if got := d.statusBarConnState().Text; got != conn1Text {
		t.Fatalf("switch back text=%q", got)
	}

	// 关闭全部标签进入 0 标签空态。
	for len(d.app.sessions) > 0 {
		d.removeQuerySession(len(d.app.sessions) - 1)
	}
	if got := d.statusBarConnState().Text; got != "未打开查询" {
		t.Fatalf("0 tabs text=%q", got)
	}
	// 0 标签空态下点对象树：浏览上下文变化，但状态栏绝不回退读取它。
	d.explorerSelectedNode = tabContext{ConnID: "conn2", Database: "DBTEST", Schema: "public"}
	if got := d.resolveStatusBarConnState().Text; got != "未打开查询" {
		t.Fatalf("0 tabs must ignore explorer selection, got %q", got)
	}
}

func TestToolbarPopupSharesActiveTabContext(t *testing.T) {
	d, _ := newConnBarWindow(t)
	checkedConn := func() string {
		for _, it := range d.toolPopupItems("conn") {
			if it.checked {
				return it.value
			}
		}
		return ""
	}
	if got := checkedConn(); got != "conn1" {
		t.Fatalf("toolbar checked conn=%q want conn1", got)
	}
	d.newExplorerQuery("conn2", "DBTEST", "查询 2", "")
	if got := checkedConn(); got != "conn2" {
		t.Fatalf("toolbar checked conn=%q want conn2", got)
	}
	// 对象树浏览不得改变工具栏勾选。
	d.noteExplorerNodeSelected(d.activeSQLTab(), &explorerNode{
		id: explorerRootID("conn1"), asset: "conn1", label: "1",
	})
	if got := checkedConn(); got != "conn2" {
		t.Fatalf("explorer browsing changed toolbar checked conn=%q", got)
	}
}

func TestStatusBarDisconnectAndReconnect(t *testing.T) {
	d, s := newConnBarWindow(t)
	_ = d.statusBarConnState()
	d.statusBarDirty = false

	// 断开 conn2（非当前执行目标）：状态栏不应变化。
	delete(s.explorer.status, "conn2")
	d.refreshConnectionStatusFor("conn2")
	if d.statusBarDirty {
		t.Fatal("unrelated connection change must not mark status bar dirty")
	}

	// 断开 conn1：绿点立即变灰，但连接身份文案保持稳定。
	delete(s.explorer.status, "conn1")
	d.refreshConnectionStatusFor("conn1")
	st := d.statusBarConnState()
	if st.Online || !st.Bound {
		t.Fatalf("after disconnect=%+v", st)
	}
	if want := "1 (127.0.0.1:1433) · IcsHis6"; st.Text != want {
		t.Fatalf("text=%q want %q", st.Text, want)
	}

	// 重新连接 conn1：恢复在线。
	s.explorer.status["conn1"] = explorerHealth{ok: true, ms: 9}
	d.refreshConnectionStatusFor("conn1")
	if st := d.statusBarConnState(); !st.Online {
		t.Fatalf("after reconnect=%+v", st)
	}
}
