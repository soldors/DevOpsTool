package main

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const catalogPageSize = 6

type catalogRowScope struct {
	sessionID        int
	kind             browse.BrowseKind
	database, schema string
}

func (scope catalogRowScope) isRelation() bool { return scope.kind == browse.KindRelations }

func (s *session) catalogRowScope() catalogRowScope {
	req := s.catalog.req
	if req.Kind == "" {
		req.Kind = browse.KindDatabases
	}
	return catalogRowScope{s.id, req.Kind, req.Database, req.Schema}
}

type liveCatalogState struct {
	req           browse.BrowseRequest
	id            core.BrowseID
	result        *browse.BrowseResult
	message       string
	columnID      core.BrowseID
	columns       []core.ColumnInfo
	columnDetails []browse.ColumnDetail
	columnTotal   int64
	columnMessage string
	parents       []browse.BrowseRequest
}

func (d *nativeWindow) cancelLiveBrowse(s *session) {
	if d.live == nil {
		return
	}
	if s.catalog.id != "" {
		d.live.catalog.Cancel(s.catalog.id)
	}
	if s.catalog.columnID != "" {
		d.live.catalog.Cancel(s.catalog.columnID)
	}
	s.catalog = liveCatalogState{}
}

func (d *nativeWindow) loadLiveCatalog(s *session, req browse.BrowseRequest) {
	d.requestLiveCatalog(s, req, false)
}

// A refresh preserves the last page while the same layer is being reloaded.
func (d *nativeWindow) requestLiveCatalog(s *session, req browse.BrowseRequest, refresh bool) {
	if d.live == nil {
		return
	}
	asset, ok := d.live.assets.Get(core.AssetID(s.browse))
	if !ok {
		return
	}
	if req.Kind == browse.KindColumns {
		if s.catalog.columnID != "" {
			d.live.catalog.Cancel(s.catalog.columnID)
		}
		s.catalog.columns, s.catalog.columnDetails, s.catalog.columnTotal = nil, nil, 0
		s.catalog.columnMessage = "正在读取字段…"
	} else {
		if !refresh {
			parents := s.catalog.parents
			d.cancelLiveBrowse(s)
			s.catalog.parents = parents
			s.object, s.objectAsset = "", ""
		}
		req.Page.Limit = catalogPageSize
		s.catalog.req, s.catalog.message = req, "正在读取对象…"
	}
	target := asset.Target()
	target.ReadOnly = true
	var id core.BrowseID
	var err error
	if req.Kind == browse.KindColumns {
		kind := s.objectKind
		if kind == "" {
			kind = browse.ObjectTable
		}
		ref := browse.ObjectRef{
			AssetID: target.AssetID, Driver: target.Driver, Database: req.Database,
			Schema: req.Schema, Relation: req.Relation, Kind: kind,
		}
		if n := s.explorer.nodes[s.explorer.inspected]; n != nil {
			ref.OID = n.entry.OID
		}
		id, err = d.live.catalog.StartColumns(d.live.ctx, target, core.SessionID(strconv.Itoa(s.id)), 0, ref, core.Paging{Limit: 1000})
	} else {
		id, err = d.live.catalog.Start(d.live.ctx, target, core.SessionID(strconv.Itoa(s.id)), 0, req)
	}
	if req.Kind == browse.KindColumns {
		s.catalog.columnID = id
		if err != nil {
			s.catalog.columnMessage = err.Error()
		}
	} else {
		s.catalog.id = id
		if err != nil {
			s.catalog.message = err.Error()
		}
	}
	d.invalidate()
}

func (d *nativeWindow) onLiveBrowse(ev core.Event) {
	if d.onSQLCompletionBrowse(ev) {
		return
	}
	if !core.BrowseState(ev.State).Terminal() {
		return
	}
	id, err := strconv.Atoi(string(ev.SessionID))
	if err != nil {
		return
	}
	result, _ := ev.Payload.(*browse.BrowseResult)
	columnPage, _ := ev.Payload.(*browse.ColumnPage)
	// 空态对象浏览器使用独立会话（id=-1），其浏览事件同样需要路由回流。
	if d.emptyExplorer != nil && d.emptyExplorer.id == id && d.onExplorerBrowse(d.emptyExplorer, ev) {
		return
	}
	for _, s := range d.app.sessions {
		if s.id != id {
			continue
		}
		if d.onExplorerBrowse(s, ev) {
			return
		}
		switch core.BrowseID(ev.ID) {
		case s.catalog.id:
			s.catalog.id, s.catalog.message = "", ""
			if ev.Err != nil {
				s.catalog.message = ev.Err.Message
			} else if result != nil {
				req := s.catalog.req
				if offset := clampCatalogOffset(result.Page.Total, req.Page.Offset, catalogPageSize); offset != req.Page.Offset && d.live != nil {
					req.Page.Offset = offset
					d.requestLiveCatalog(s, req, true)
					return
				}
				s.catalog.result = result
				if req.Kind == browse.KindRelations && s.object != "" {
					found := false
					for _, item := range result.Relations {
						found = found || item.Name == s.object
					}
					if !found {
						s.object, s.objectAsset, s.catalog.columns = "", "", nil
					}
				}
			}
		case s.catalog.columnID:
			s.catalog.columnID, s.catalog.columnMessage = "", ""
			if columnPage != nil {
				s.catalog.columnDetails = append([]browse.ColumnDetail(nil), columnPage.Columns...)
				s.catalog.columnTotal = columnPage.Page.Total
				s.catalog.columns = make([]core.ColumnInfo, len(columnPage.Columns))
				for i := range columnPage.Columns {
					s.catalog.columns[i] = columnPage.Columns[i].ColumnInfo
				}
			} else if result != nil {
				s.catalog.columns = result.Columns
			} else if ev.Err != nil {
				s.catalog.columnMessage = ev.Err.Message
			}
			d.finishExplorerPreview(s)
		default:
			return
		}
		d.invalidate()
		return
	}
}

func catalogNames(r *browse.BrowseResult) []string {
	if r == nil {
		return nil
	}
	var names []string
	switch r.Kind {
	case browse.KindDatabases:
		for _, item := range r.Databases {
			names = append(names, item.Name)
		}
	case browse.KindSchemas:
		for _, item := range r.Schemas {
			names = append(names, item.Name)
		}
	case browse.KindRelations:
		for _, item := range r.Relations {
			names = append(names, item.Name)
		}
	}
	return names
}

func (d *nativeWindow) catalogAction(s *session, a action) {
	req := s.catalog.req
	if req.Kind == "" {
		req.Kind = browse.KindDatabases
	}
	switch a.kind {
	case "catalog-item":
		if s.catalog.id != "" || s.catalog.result == nil || s.catalog.result.Kind != req.Kind ||
			a.a != s.browse || a.catalog != s.catalogRowScope() ||
			!sqlObjObjectMatches(a.b, d.app.sidebarFilter) ||
			!slices.Contains(catalogNames(s.catalog.result), a.b) {
			return
		}
		name := a.b
		switch req.Kind {
		case browse.KindDatabases:
			s.catalog.parents = append(s.catalog.parents, req)
			req = browse.BrowseRequest{Kind: browse.KindSchemas, Database: name}
		case browse.KindSchemas:
			s.catalog.parents = append(s.catalog.parents, req)
			req = browse.BrowseRequest{Kind: browse.KindRelations, Database: req.Database, Schema: name}
		case browse.KindRelations:
			s.object, s.objectAsset = name, s.browse
			d.app.inspector = true
			d.relayout()
			s.objectKind = browse.ObjectTable
			for _, relation := range s.catalog.result.Relations {
				if relation.Name != name {
					continue
				}
				if relation.Kind == core.RelationView {
					s.objectKind = browse.ObjectView
				}
				break
			}
			req.Relation = name
			s.catalog.req = req
			req = browse.BrowseRequest{Kind: browse.KindColumns, Database: req.Database, Schema: req.Schema, Relation: name}
		}
	case "catalog-up":
		// 读取中禁止弹层：父层出栈会让在途响应落到错误的层（D3654）。
		if s.catalog.id != "" {
			return
		}
		if i := len(s.catalog.parents) - 1; i >= 0 {
			req, s.catalog.parents = s.catalog.parents[i], s.catalog.parents[:i]
		} else if req.Kind == browse.KindRelations {
			req = browse.BrowseRequest{Kind: browse.KindSchemas, Database: req.Database}
		} else {
			req = browse.BrowseRequest{Kind: browse.KindDatabases}
		}
	case "catalog-page":
		if s.catalog.id != "" {
			return
		}
		req.Page.Offset = max(0, req.Page.Offset+a.n*catalogPageSize)
	case "catalog-refresh":
		// V701：局部刷新当前层，冻结身份/偏移，去重同目标。
		d.refreshCatalogLevel(s)
		return
	}
	d.loadLiveCatalog(s, req)
}

func (d *nativeWindow) paintLiveCatalog(dc uintptr, r wapi.RECT, y int32, s *session) int32 {
	p, c, px := d.painter, d.painter.col(), d.px
	row := func(label, event string, arg int) {
		br := box(r.Left+px(24), y, r.Right-r.Left-px(34), px(25))
		if br.Top >= r.Top && br.Bottom <= r.Bottom {
			p.textLeft(dc, br, p.table, c.Muted, label)
			if event != "" {
				hit := act(event, "", arg)
				if event == "catalog-item" {
					hit.a, hit.b = s.browse, label
					hit.catalog = s.catalogRowScope()
				}
				d.hits.addFocus(br, hit, label)
			}
		}
		y = br.Bottom
	}
	req, result := s.catalog.req, s.catalog.result
	// V701：当前层局部刷新入口（不影响执行目标与结果；busy 时显示忙态）。
	if s.catalog.id != "" {
		row("刷新本层…（读取中）", "", 0)
	} else if s.catalog.columnID == "" {
		row("↻ 刷新本层", "catalog-refresh", 0)
	}
	if req.Kind == browse.KindSchemas || req.Kind == browse.KindRelations {
		row("‹ "+req.Database+" "+req.Schema, "catalog-up", 0)
	}
	if result == nil {
		if s.catalog.id != "" {
			row(s.catalog.message, "", 0)
		} else {
			msg := s.catalog.message
			if msg == "" {
				msg = "读取数据库对象"
			}
			row(msg, "catalog-retry", 0)
		}
		return y
	}
	if s.catalog.id == "" && s.catalog.message != "" {
		row(s.catalog.message, "", 0)
	}
	names := catalogNames(result)
	if len(names) == 0 {
		row("没有可显示的对象", "", 0)
	}
	matched := 0
	for i, name := range names {
		if sqlObjObjectMatches(name, d.app.sidebarFilter) {
			event := "catalog-item"
			if s.catalog.id != "" {
				event = ""
			}
			row(name, event, i)
			matched++
		}
	}
	if len(names) > 0 && matched == 0 {
		row("本页无匹配对象", "", 0)
	}
	if s.catalog.id != "" {
		return y
	}
	if req.Page.Offset > 0 {
		row("‹ 上一页", "catalog-page", -1)
	}
	if int64(req.Page.Offset+len(names)) < result.Page.Total ||
		(result.Page.Total < 0 && len(names) == catalogPageSize) {
		row(fmt.Sprintf("下一页 ›  共 %d 个", result.Page.Total), "catalog-page", 1)
	}
	return y
}
