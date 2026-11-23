package main

import (
	"fmt"
	"strconv"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const catalogPageSize = 6

type liveCatalogState struct {
	req           browse.BrowseRequest
	id            core.BrowseID
	result        *browse.BrowseResult
	message       string
	columnID      core.BrowseID
	columns       []core.ColumnInfo
	columnMessage string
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
	asset, ok := d.live.assets.Get(core.AssetID(s.browse))
	if !ok {
		return
	}
	if req.Kind == browse.KindColumns {
		if s.catalog.columnID != "" {
			d.live.catalog.Cancel(s.catalog.columnID)
		}
		s.catalog.columns, s.catalog.columnMessage = nil, "正在读取字段…"
	} else {
		d.cancelLiveBrowse(s)
		s.object, s.objectAsset = "", ""
		req.Page.Limit = catalogPageSize
		s.catalog.req, s.catalog.message = req, "正在读取对象…"
	}
	target := asset.Target()
	target.ReadOnly = true
	id, err := d.live.catalog.Start(d.live.ctx, target, core.SessionID(strconv.Itoa(s.id)), 0, req)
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
	if !core.BrowseState(ev.State).Terminal() {
		return
	}
	id, err := strconv.Atoi(string(ev.SessionID))
	if err != nil {
		return
	}
	result, _ := ev.Payload.(*browse.BrowseResult)
	for _, s := range d.app.sessions {
		if s.id != id {
			continue
		}
		switch core.BrowseID(ev.ID) {
		case s.catalog.id:
			s.catalog.id, s.catalog.result = "", result
			s.catalog.message = ""
			if ev.Err != nil {
				s.catalog.message = ev.Err.Message
			} else if result != nil {
				// V701：数据减少时把偏移回退到最后一个有效页（D422/D423）。
				if clamped := clampCatalogOffset(result.Page.Total, s.catalog.req.Page.Offset, catalogPageSize); clamped != s.catalog.req.Page.Offset {
					s.catalog.req.Page.Offset = clamped
				}
			}
		case s.catalog.columnID:
			s.catalog.columnID, s.catalog.columnMessage = "", ""
			if result != nil {
				s.catalog.columns = result.Columns
			} else if ev.Err != nil {
				s.catalog.columnMessage = ev.Err.Message
			}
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
		names := catalogNames(s.catalog.result)
		if a.n < 0 || a.n >= len(names) {
			return
		}
		name := names[a.n]
		switch req.Kind {
		case browse.KindDatabases:
			req = browse.BrowseRequest{Kind: browse.KindSchemas, Database: name}
		case browse.KindSchemas:
			req = browse.BrowseRequest{Kind: browse.KindRelations, Database: req.Database, Schema: name}
		case browse.KindRelations:
			s.object, s.objectAsset = name, s.browse
			d.app.inspector = true
			d.relayout()
			req = browse.BrowseRequest{Kind: browse.KindColumns, Database: req.Database, Schema: req.Schema, Relation: name}
		}
	case "catalog-up":
		if req.Kind == browse.KindRelations {
			req = browse.BrowseRequest{Kind: browse.KindSchemas, Database: req.Database}
		} else {
			req = browse.BrowseRequest{Kind: browse.KindDatabases}
		}
	case "catalog-page":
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
				d.hits.addFocus(br, act(event, "", arg), label)
			}
		}
		y = br.Bottom
	}
	req, result := s.catalog.req, s.catalog.result
	// V701：当前层局部刷新入口（不影响执行目标与结果；busy 时显示忙态）。
	if s.catalog.id != "" {
		row("刷新本层…（读取中）", "", 0)
	} else {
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
	names := catalogNames(result)
	if len(names) == 0 {
		row("没有可显示的对象", "", 0)
	}
	matched := 0
	for i, name := range names {
		if sqlObjObjectMatches(name, d.app.sidebarFilter) {
			row(name, "catalog-item", i)
			matched++
		}
	}
	if len(names) > 0 && matched == 0 {
		row("本页无匹配对象", "", 0)
	}
	if req.Page.Offset > 0 {
		row("‹ 上一页", "catalog-page", -1)
	}
	if int64(req.Page.Offset+len(names)) < result.Page.Total {
		row(fmt.Sprintf("下一页 ›  共 %d 个", result.Page.Total), "catalog-page", 1)
	}
	return y
}
