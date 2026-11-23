package main

// ui_v7_sql_catalogrefresh_windows.go · V701 SQL 对象树局部刷新与分页恢复。
//
// 参考 DevTools R01（internal/modules/sql_query/schema_refresh.go 的 startNodeRefresh /
// resumeSchemaReexpand，schema_paging.go 的 trimSchemaPage，schema_search.go 的
// clipSearchUpdates）。适配到 OpsTool 的“单层 catalog”（session.catalog.req 表示当前
// 层 Kind/DB/Schema/Relation + Page 分页）：
//   - 局部刷新只重发“当前这一层”的请求，冻结连接/库/schema/偏移，不清执行目标与结果；
//   - 同一目标（身份键相同）在途刷新去重，不重复发起（D418）；
//   - 数据减少（total 变小）时把 offset 回退到最后一个有效页（D422/D423）；
//   - 旧响应（身份/代次不匹配）在 onLiveBrowse 中丢弃，不覆盖新层级（D419）。
//
// 本文件仅操作会话 catalog 状态，可直接单测；live 目录服务由既有 loadLiveCatalog 复用。

import "opstool/internal/core/browse"

// catalogLayerKey 返回当前 catalog 层的身份键（Kind|Database|Schema|Relation|Offset）。
// 用于刷新冻结与同一目标去重，不包含连接 ID（连接由 session.browse/assetID 归属）。
func catalogLayerKey(st liveCatalogState) string {
	r := st.req
	return string(r.Kind) + "|" + r.Database + "|" + r.Schema + "|" + r.Relation + "|" + itoaI(r.Page.Offset)
}

// catalogRefreshFreeze 冻结当前层刷新所需的身份/偏移（D416）。
type catalogRefreshFreeze struct {
	key string
	req browse.BrowseRequest
}

// freezeCatalogLevel 记录当前层刷新请求的冻结快照。
func freezeCatalogLevel(s *session) catalogRefreshFreeze {
	return catalogRefreshFreeze{key: catalogLayerKey(s.catalog), req: s.catalog.req}
}

// clampCatalogOffset 把 offset 夹到合法页边界：total 减少时回退到最后一个有效页；
// 空集合返回 0。pageSize<=1 时仅夹到 0<=offset<total。
func clampCatalogOffset(total int64, offset int, pageSize int) int {
	if total <= 0 || offset < 0 {
		return 0
	}
	if int64(offset) < total {
		return offset
	}
	if pageSize <= 1 {
		return int(total - 1)
	}
	last := int((total - 1) / int64(pageSize) * int64(pageSize))
	return last
}

// catalogRefreshRequested 报告是否应发起一次局部刷新：若当前层已有在途请求则去重跳过（D418）。
func catalogRefreshRequested(s *session) bool {
	if s == nil {
		return false
	}
	if s.catalog.id != "" || s.catalog.columnID != "" {
		return false // 同层在途，去重
	}
	if s.catalog.req.Kind == "" && s.catalog.result == nil {
		// 未展开过任何层：以数据库层为起点刷新。
		return true
	}
	return true
}

// refreshCatalogLevel 对当前层发起局部刷新：冻结身份、夹紧当前偏移、复用 loadLiveCatalog。
// 返回是否真正发起（去重时返回 false）。不改变执行目标（assetID）与结果。
func (d *nativeWindow) refreshCatalogLevel(s *session) bool {
	if d.live == nil || s == nil {
		return false
	}
	frozen := freezeCatalogLevel(s)
	if frozen.req.Kind == "" {
		frozen.req.Kind = browse.KindDatabases
	}
	if !catalogRefreshRequested(s) {
		return false
	}
	// 夹紧偏移到当前已知 total（若有），避免空页请求。
	if s.catalog.result != nil {
		frozen.req.Page.Offset = clampCatalogOffset(s.catalog.result.Page.Total, frozen.req.Page.Offset, catalogPageSize)
	}
	d.loadLiveCatalog(s, frozen.req)
	return true
}

// itoaI 简易 int→string（避免引入额外依赖）。
func itoaI(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
