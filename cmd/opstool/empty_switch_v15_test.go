package main

// v15 空态↔编辑器切换不得重置左侧对象树。

import (
	"strings"
	"testing"

	"opstool/internal/core/browse"
)

func v15TreeState() (*nativeWindow, *explorerSession) {
	d, _ := v4TestSession()
	d.painter.release()
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	d.app.sessions = nil
	d.app.active = -1
	e := &session{id: -1, view: defaultView()}
	rootID := explorerRootID("pg1")
	root := &explorerNode{id: rootID, asset: "pg1", label: "1", open: true, loaded: true,
		request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
	db := &explorerNode{id: rootID + "/db", asset: "pg1", parent: rootID, label: "IcsHis6", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "IcsHis6"}}
	root.children = []string{db.id}
	e.explorer.nodes = map[string]*explorerNode{rootID: root, db.id: db}
	e.explorer.selected = db.id
	e.explorer.status = map[string]explorerHealth{"pg1": {ok: true, ms: 16}}
	d.emptyExplorer = e
	d.explorerSelectedNode = tabContext{ConnID: "pg1", Database: "IcsHis6"}
	return d, &e.explorer
}

func TestV15CreateFirstTabKeepsTree(t *testing.T) {
	d, before := v15TreeState()
	defer p17ReleaseWindowGDI(d, d.painter)
	rootID := explorerRootID("pg1")
	d.newQueryTab()
	s := d.app.currentSession()
	if s == nil || len(d.app.sessions) != 1 {
		t.Fatal("未创建首个标签")
	}
	if s.queryDatabase != "IcsHis6" || s.assetID != "pg1" {
		t.Fatalf("新标签绑定错误: %q / %q", s.assetID, s.queryDatabase)
	}
	if !s.explorer.nodes[rootID].open {
		t.Fatal("连接 1 被折叠")
	}
	if !s.explorer.nodes[rootID+"/db"].open {
		t.Fatal("IcsHis6 被折叠")
	}
	if s.explorer.selected != rootID+"/db" {
		t.Fatalf("选中节点丢失: %q", s.explorer.selected)
	}
	if h := s.explorer.status["pg1"]; !h.ok || h.ms != 16 {
		t.Fatalf("在线绿点/延迟丢失: %+v", h)
	}
	if &s.explorer == before {
		return
	}
}

func TestV15CloseFirstTabRestoresEmptyWithTree(t *testing.T) {
	d, _ := v15TreeState()
	defer p17ReleaseWindowGDI(d, d.painter)
	rootID := explorerRootID("pg1")
	d.newQueryTab()
	d.removeQuerySession(0)
	if len(d.app.sessions) != 0 {
		t.Fatal("未回到空态")
	}
	e := d.emptyExplorer
	if e == nil || !e.explorer.nodes[rootID].open || !e.explorer.nodes[rootID+"/db"].open {
		t.Fatal("回到空态后左侧展开态被重置")
	}
	if h := e.explorer.status["pg1"]; !h.ok || h.ms != 16 {
		t.Fatalf("回到空态后在线/延迟丢失: %+v", h)
	}
	if d.explorerSelectedNode.ConnID != "pg1" || d.explorerSelectedNode.Database != "IcsHis6" {
		t.Fatalf("空态胶囊上下文丢失: %+v", d.explorerSelectedNode)
	}
	if caption := d.emptyTargetText(); !strings.Contains(caption, "IcsHis6") || !strings.Contains(caption, "当前目标") {
		t.Fatalf("空态目标文案异常: %q", caption)
	}
}
