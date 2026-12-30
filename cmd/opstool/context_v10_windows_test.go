package main

// v10 对象浏览器 → 新建查询上下文联动。

import (
	"testing"

	"opstool/internal/core/browse"
)

func explorerContextFixture(t *testing.T) (*nativeWindow, *session, string, string, string) {
	t.Helper()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	root := s.explorer.nodes[explorerRootID("pg1")]
	dbID := root.children[0]
	db := s.explorer.nodes[dbID]
	schemaID := db.children[0]
	schema := s.explorer.nodes[schemaID]
	if db == nil || schema == nil || db.entry.Kind != browse.ExplorerDatabase || schema.entry.Kind != browse.ExplorerSchema {
		t.Fatalf("fixture 缺少库/Schema 节点: db=%v schema=%v", db, schema)
	}
	return d, s, dbID, schemaID, db.label
}

func TestV10NewQueryBindsExplorerContext(t *testing.T) {
	d, s, dbID, schemaID, dbName := explorerContextFixture(t)
	d.v4SelectNode(s, schemaID)
	ctx := d.explorerSelectedNode
	if ctx.ConnID != "pg1" || ctx.Database != dbName || ctx.Schema == "" {
		t.Fatalf("Schema 节点上下文错误: %+v (db=%s)", ctx, dbName)
	}
	d.newQueryTab()
	ns := d.app.currentSession()
	if ns == nil || ns.assetID != "pg1" || ns.queryDatabase != dbName || ns.ctxSchema != ctx.Schema {
		t.Fatalf("新建查询未绑定上下文: %+v", ns)
	}
	// 切到数据库节点：Schema 清空，库保留（在当前标签上操作）。
	if cur := d.app.currentSession(); cur != nil {
		d.v4SelectNode(cur, dbID)
	}
	d.newQueryTab()
	ns = d.app.currentSession()
	if ns.queryDatabase != dbName || ns.ctxSchema != "" {
		t.Fatalf("数据库节点上下文错误: db=%q schema=%q", ns.queryDatabase, ns.ctxSchema)
	}
}

func TestV10TabContextsStayIndependent(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	dbID := root.children[0]
	dbName := s.explorer.nodes[dbID].label
	schemaID := s.explorer.nodes[dbID].children[0]
	schemaName := s.explorer.nodes[schemaID].label
	first := s.id
	// 标签 1：库级上下文。
	d.v4SelectNode(s, dbID)
	// 浏览归浏览：单击节点只更新共享上下文，不改写活动标签。
	if s.queryDatabase == dbName {
		t.Fatalf("单击对象树不应改写活动标签库: %q", s.queryDatabase)
	}
	if d.explorerSelectedNode.Database != dbName {
		t.Fatalf("对象树上下文未更新: %q", d.explorerSelectedNode.Database)
	}
	// 新建标签 2：继承库级上下文（Schema 为空）。
	d.newQueryTab()
	second := d.app.currentSession()
	if second.id == first {
		t.Fatal("未创建新标签")
	}
	if second.queryDatabase != dbName || second.ctxSchema != "" {
		t.Fatalf("标签 2 初始上下文: db=%q schema=%q", second.queryDatabase, second.ctxSchema)
	}
	// 标签 2 上选择 Schema 节点：只更新共享浏览上下文，不改写标签自身字段。
	d.rememberNodeContext(second, s.explorer.nodes[schemaID])
	if d.explorerSelectedNode.Schema != schemaName {
		t.Fatalf("共享上下文 Schema 未更新: %q want %q", d.explorerSelectedNode.Schema, schemaName)
	}
	// 回标签 1：Schema 保持为空，未被标签 2 污染。
	for i, sess := range d.app.sessions {
		if sess.id == first {
			d.activateSession(i)
			break
		}
	}
	if got := d.app.currentSession().ctxSchema; got != "" {
		t.Fatalf("标签 1 的 Schema 被污染: %q", got)
	}
	// 回标签 2：自身库上下文保持不变（浏览 Schema 不污染标签）。
	for i, sess := range d.app.sessions {
		if sess.id == second.id {
			d.activateSession(i)
			break
		}
	}
	if got := d.app.currentSession().queryDatabase; got != dbName {
		t.Fatalf("标签 2 库上下文被改写: %q", got)
	}
}
