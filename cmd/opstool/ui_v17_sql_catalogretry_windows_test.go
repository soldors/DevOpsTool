package main

// ui_v17_sql_catalogretry_windows_test.go · night-v17 D1: 对象树权限失败与原地重试。
//
// 参考 DevTools R01。驱动既有入口 onLiveBrowse（不改共享）：区分 加载中(id!="")/错误(result==nil
// 且 message 非空、可重试)/空集合(result 非空 names==0)/已加载(names>0) 四态；列元数据拒绝与连接
// 不可用分别以 Err.Permission/ErrNetwork 呈现为可重试错误；浏览失败不改变执行目标(assetID)/浏览上下文
// (browse)/当前层 req（重试从同一层重发）。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func catalogRetrySession() *session {
	s := &session{id: 3, assetID: "orders-prod", browse: "orders-prod"}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "live_schema", Page: core.Paging{Offset: 0, Limit: catalogPageSize}}
	return s
}

func d1Event(id string, st core.BrowseState, payload *browse.BrowseResult, err *core.Error) core.Event {
	e := core.Event{ID: id, SessionID: core.SessionID("3"), State: string(st), Payload: payload, Err: err}
	return e
}

// 四态区分：加载中 / 错误(可重试) / 空集合 / 已加载。
func TestD1CatalogStatesDistinct(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := catalogRetrySession()
	d.app.sessions = []*session{s}

	// 加载中：id 非空。
	s.catalog.id = "live-1"
	s.catalog.message = "正在读取对象…"
	if s.catalog.id == "" || s.catalog.result != nil {
		t.Fatal("loading state wrong")
	}

	// 错误：终态 ev.Err → id 清空、message=错误文本、result 仍 nil → 可重试（catalog-retry 条件）。
	d.onLiveBrowse(d1Event("live-1", core.BrowseFailed, nil,
		core.NewError(core.ErrPermission, "catalog.relations", "permission denied for schema secret_schema", nil)))
	if s.catalog.id != "" || s.catalog.result != nil || s.catalog.message == "" {
		t.Fatalf("error state wrong: id=%q result=%v msg=%q", s.catalog.id, s.catalog.result, s.catalog.message)
	}

	// 空集合：终态成功但 relations 空（须 id 匹配）。
	s.catalog.id = "live-2"
	d.onLiveBrowse(d1Event("live-2", core.BrowseReady, &browse.BrowseResult{Kind: browse.KindRelations, Relations: nil, Page: core.Paging{Total: 0}}, nil))
	if s.catalog.result == nil || len(catalogNames(s.catalog.result)) != 0 {
		t.Fatalf("empty state not represented")
	}

	// 已加载：非空 relations（须 id 匹配）。
	s.catalog.id = "live-3"
	d.onLiveBrowse(d1Event("live-3", core.BrowseReady, &browse.BrowseResult{Kind: browse.KindRelations, Relations: []core.RelationInfo{{Name: "servers"}, {Name: "orders"}}, Page: core.Paging{Total: 2}}, nil))
	if len(catalogNames(s.catalog.result)) != 2 {
		t.Fatalf("loaded state wrong: %v", catalogNames(s.catalog.result))
	}
}

// 浏览器（关系层）失败不改变执行目标/浏览上下文/当前层 req（重试从同一层），且可重试。
func TestD1BrowseFailureKeepsExecTargetAndLayer(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := catalogRetrySession()
	d.app.sessions = []*session{s}
	assetBefore, browseBefore, reqBefore := s.assetID, s.browse, s.catalog.req
	s.catalog.id = "rel-1"
	d.onLiveBrowse(d1Event("rel-1", core.BrowseFailed, nil,
		core.NewError(core.ErrAddress, "catalog.relations", "connection temporarily unavailable", nil)))
	if s.catalog.id != "" || s.catalog.message == "" {
		t.Fatalf("network error not surfaced as retryable")
	}
	if s.assetID != assetBefore || s.browse != browseBefore {
		t.Fatalf("browse failure changed exec target/browse")
	}
	if s.catalog.req != reqBefore {
		t.Fatalf("browse failure changed current layer req (retry would leave layer)")
	}
}
