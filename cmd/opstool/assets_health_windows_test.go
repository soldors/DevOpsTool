package main

import (
	"testing"
	"time"

	"opstool/internal/core"
)

func connectedEmptyAsset(t *testing.T) (*nativeWindow, *asset) {
	t.Helper()
	d, tree := v15TreeState()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	a := d.app.assetFor("pg1")
	tree.status = nil
	if d.assetConnected(*a) {
		t.Fatal("连接尚无浏览结果时不应在线")
	}
	d.applyExplorerHealth(d.emptyExplorer, a.id, core.Event{State: string(core.BrowseReady)}, time.Time{}, false)
	if len(d.app.sessions) != 0 || !d.assetConnected(*a) {
		t.Fatal("空态对象树浏览成功后，资产应在没有查询标签时显示在线")
	}
	return d, a
}

func TestAssetHealthAcrossQueryLifecycle(t *testing.T) {
	d, a := connectedEmptyAsset(t)
	rootID := explorerRootID(a.id)
	d.openQueryForAsset(a)
	s := d.app.currentSession()
	if len(d.app.sessions) != 1 || s == nil || s.assetID != a.id {
		t.Fatal("从资产打开查询未创建绑定该连接的首个标签")
	}
	for _, id := range []string{rootID, rootID + "/db"} {
		if n := s.explorer.nodes[id]; n == nil || !n.open {
			t.Errorf("首个查询标签未保留节点 %q 的展开状态", id)
		}
	}
	if h := s.explorer.status[a.id]; !h.ok || h.identity != d.connectionIdentity(a.id) || !d.assetConnected(*a) {
		t.Fatalf("首个查询标签未继承连接健康状态: %+v", h)
	}

	d.removeQuerySession(0)
	if len(d.app.sessions) != 0 || !d.assetConnected(*a) {
		t.Fatal("关闭最后一个查询标签后资产应保持在线")
	}
	d.disconnectAssetHealth(a.id)
	if d.assetConnected(*a) {
		t.Fatal("空态显式断开后资产仍在线")
	}
}

func TestAssetHealthEmptyExplorerIdentityChange(t *testing.T) {
	d, a := connectedEmptyAsset(t)
	oldHost := a.host
	a.host = "new.example.test"
	if d.assetConnected(*a) {
		t.Fatal("修改主机后资产沿用了旧地址的在线状态")
	}
	d.invalidateStaleConnectionHealth()
	a.host = oldHost
	if d.assetConnected(*a) {
		t.Fatal("恢复旧地址后已清理的在线状态被重新使用")
	}
}
