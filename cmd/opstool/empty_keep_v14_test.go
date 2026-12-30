package main

import "testing"

func TestV14ClosingLastTabKeepsExplorerState(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	root := s.explorer.nodes[explorerRootID("pg1")]
	root.open = true
	s.explorer.selected = root.id
	s.explorer.status = map[string]explorerHealth{"pg1": {ok: true, ms: 42}}
	d.app.sessions = []*session{s}
	d.app.active = 0
	d.removeQuerySession(0)
	if len(d.app.sessions) != 0 {
		t.Fatal("未删除最后一个标签")
	}
	if d.emptyExplorer == nil {
		t.Fatal("空态未接管对象树状态")
	}
	if !d.emptyExplorer.explorer.nodes[explorerRootID("pg1")].open {
		t.Fatal("关闭末标签后左侧展开态被重置")
	}
	if h := d.emptyExplorer.explorer.status["pg1"]; !h.ok || h.ms != 42 {
		t.Fatalf("在线绿点/延迟丢失: %+v", h)
	}
	if d.emptyExplorer.explorer.selected != explorerRootID("pg1") {
		t.Fatal("选中节点丢失")
	}
}
