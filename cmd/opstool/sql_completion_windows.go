package main

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

const (
	sqlCompletionLimit         = 24
	sqlCompletionCacheLimit    = 160
	sqlCompletionParallel      = 4
	sqlCompletionAsyncDocument = 128 << 10
	sqlCompletionDelay         = 170 * time.Millisecond
	sqlCompletionTTL           = 90 * time.Second
	sqlCompletionRetry         = 3 * time.Second
)

type sqlCompletionScope struct {
	target core.Target
	req    browse.CompletionRequest
}

type sqlCompletionCacheEntry struct {
	items   []sqltext.CompletionItem
	expires time.Time
}

type sqlCompletionLoad struct {
	scope  sqlCompletionScope
	cancel context.CancelFunc
}

type sqlCompletionView struct {
	session  *session
	pane     *editor.Pane
	revision uint64
	text     string
	ctx      sqltext.CompletionContext
	target   core.Target
	requests []sqlCompletionScope
	items    map[string]sqltext.CompletionItem
	labels   []string
}

type sqlCompletionParse struct {
	view   *sqlCompletionView
	caret  int
	manual bool
}

type sqlCompletionState struct {
	view           *sqlCompletionView
	timer          *time.Timer
	loads          map[core.BrowseID]sqlCompletionLoad
	cache          map[sqlCompletionScope]sqlCompletionCacheEntry
	inputEpoch     uint64
	queued, manual bool
	parse          *sqlCompletionParse
	parsing        bool
}

func (d *nativeWindow) onSQLCompletionInput(s *session, p *editor.Pane, event editor.CompletionEvent, label string) {
	if d.app.currentSession() != s || d.panes[s.id] != p || d.app.module != moduleSQL {
		return
	}
	if event == editor.CompletionTyped && !d.app.settings.AutoComplete {
		return
	}
	state := &d.sqlCompletion
	switch event {
	case editor.CompletionDismiss:
		d.dismissSQLCompletion()
	case editor.CompletionChosen:
		view := state.view
		if view != nil {
			d.postToUI(func() { d.acceptSQLCompletion(view, label) })
		}
	case editor.CompletionTyped, editor.CompletionManual:
		state.manual = state.manual || event == editor.CompletionManual
		if state.queued {
			return
		}
		state.queued = true
		epoch := state.inputEpoch
		d.postToUI(func() {
			if epoch != state.inputEpoch {
				return
			}
			manual := state.manual
			state.queued, state.manual = false, false
			d.updateSQLCompletion(s, p, manual)
		})
	}
}

func (d *nativeWindow) dismissSQLCompletion() {
	d.closeCompletionPopup()
	for _, p := range d.panes {
		if p != nil {
			p.EndCustomCompletion()
		}
	}
	state := &d.sqlCompletion
	state.inputEpoch++
	state.queued, state.manual = false, false
	state.parse = nil
	if state.timer != nil {
		state.timer.Stop()
		state.timer = nil
	}
	if v := state.view; v != nil {
		state.view = nil
		if d.panes[v.session.id] == v.pane && v.pane.CompletionActive() {
			v.pane.HideCompletion()
		}
	}
	d.retainSQLCompletionLoads(nil)
}

func (d *nativeWindow) sqlCompletionAllowed(s *session, p *editor.Pane) bool {
	return !d.closed && d.app.currentSession() == s && d.panes[s.id] == p && d.app.module == moduleSQL &&
		!d.connPicker.open && !d.find.open && !d.queryClosePrompt && d.popup == 0
}

func (d *nativeWindow) updateSQLCompletion(s *session, p *editor.Pane, manual bool) {
	if !d.sqlCompletionAllowed(s, p) {
		d.dismissSQLCompletion()
		return
	}
	caret, singleCaret := p.CompletionCaret()
	if !singleCaret {
		d.dismissSQLCompletion()
		return
	}
	text := p.GetText()
	view := &sqlCompletionView{session: s, pane: p, revision: p.Revision(), text: text}
	state := &d.sqlCompletion
	state.parse = nil
	if len(text) >= sqlCompletionAsyncDocument {
		d.dismissSQLCompletion()
		state.parse = &sqlCompletionParse{view: view, caret: caret, manual: manual}
		d.parseSQLCompletion()
		return
	}
	ctx, ok := detectCompletionContext(view.text, caret, d.completionDialect(s))
	d.showSQLCompletionContext(view, ctx, ok, manual)
}

func (d *nativeWindow) completionDialect(s *session) sqltext.Dialect {
	switch d.explorerDriver(s.assetID) {
	case core.DriverMSSQL:
		return sqltext.DialectTSQL
	case core.DriverMySQL:
		return sqltext.DialectMySQL
	case core.DriverOracle:
		return sqltext.DialectOracle
	}
	return sqltext.DialectPostgres
}

// detectCompletionContext 是 UI 层上下文补全入口；默认按 PostgreSQL，可显式传方言。
func detectCompletionContext(text string, cursorPos int, dialect ...sqltext.Dialect) (sqltext.CompletionContext, bool) {
	d := sqltext.DialectPostgres
	if len(dialect) > 0 {
		d = dialect[0]
	}
	ctx, ok := sqltext.CompletionAtDialect(text, cursorPos, d)
	if !ok {
		return ctx, false
	}
	// 通用解析器把 UPDATE/INTO/TABLE/TRUNCATE 后识别为表达式；这些位置实际需要表/视图。
	// 仅当光标前最后一个词就是这些关键字时切换为对象补全，避免 SET/WHERE 后误报表名。
	if ctx.Mode == sqltext.CompleteExpression || ctx.Mode == sqltext.CompleteStatement {
		switch strings.ToUpper(lastSQLWordBefore(text, ctx.Start)) {
		case "FROM", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "INTO", "UPDATE", "TABLE", "TRUNCATE", "DESC":
			ctx.Mode = sqltext.CompleteRelation
			ctx.Sources = nil
		}
	}
	return ctx, true
}

func lastSQLWordBefore(text string, pos int) string {
	if pos > len(text) {
		pos = len(text)
	}
	i := pos - 1
	for i >= 0 && (text[i] == ' ' || text[i] == '\t' || text[i] == '\r' || text[i] == '\n') {
		i--
	}
	end := i + 1
	for i >= 0 && (isSQLWordByte(text[i]) || text[i] == '@' || text[i] == '#') {
		i--
	}
	if end <= i+1 {
		return ""
	}
	return text[i+1 : end]
}

func (d *nativeWindow) parseSQLCompletion() {
	state := &d.sqlCompletion
	job := state.parse
	if job == nil || state.parsing {
		return
	}
	state.parsing = true
	go func() {
		v := job.view
		ctx, ok := detectCompletionContext(v.text, job.caret, d.completionDialect(v.session))
		d.postToUI(func() {
			state.parsing = false
			if state.parse == job {
				state.parse = nil
				if d.sqlCompletionAllowed(v.session, v.pane) {
					caret, single := v.pane.CompletionCaret()
					if single && caret == job.caret && v.pane.Revision() == v.revision {
						d.showSQLCompletionContext(v, ctx, ok, job.manual)
					}
				}
			}
			d.parseSQLCompletion()
		})
	}()
}

func (d *nativeWindow) showSQLCompletionContext(view *sqlCompletionView, ctx sqltext.CompletionContext, ok, manual bool) {
	if !ok || (!manual && ctx.Prefix == "" && len(ctx.Qualifiers) == 0 &&
		ctx.Mode != sqltext.CompleteRelation && ctx.Mode != sqltext.CompleteProcedure) {
		d.dismissSQLCompletion()
		return
	}

	state := &d.sqlCompletion
	if state.timer != nil {
		state.timer.Stop()
		state.timer = nil
	}
	view.ctx = ctx
	if target, ok := d.liveSQLTarget(view.session); ok {
		view.target = target
		if d.live.catalog != nil {
			view.requests = sqlCompletionRequests(ctx, target, manual)
		}
	}
	previous := state.view
	if !sameSQLCompletionToken(previous, view) {
		d.completionAll = nil
	}
	state.view = view
	d.retainSQLCompletionLoads(view.requests)
	d.paintSQLCompletion(view, false)
	if len(view.requests) == 0 {
		return
	}
	if manual {
		d.fetchSQLCompletion(view)
		return
	}
	state.timer = time.AfterFunc(sqlCompletionDelay, func() {
		d.postToUI(func() {
			if state.view != view {
				return
			}
			state.timer = nil
			d.fetchSQLCompletion(view)
		})
	})
}

// Reuse the filtered list only while editing the same token in the same draft context.
func sameSQLCompletionToken(previous, view *sqlCompletionView) bool {
	if previous == nil || previous.pane != view.pane || previous.target != view.target {
		return false
	}
	old, next := previous.ctx, view.ctx
	return old.Start == next.Start && old.Mode == next.Mode && old.Dialect == next.Dialect && old.Quoted == next.Quoted &&
		previous.text[:old.Start] == view.text[:next.Start] && previous.text[old.End:] == view.text[next.End:]
}

func sqlCompletionRequests(c sqltext.CompletionContext, target core.Target, manual bool) []sqlCompletionScope {
	var out []sqlCompletionScope
	add := func(req browse.CompletionRequest) {
		key := sqlCompletionScope{target: target, req: req}
		if !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	schema := ""
	if len(c.Qualifiers) > 0 {
		schema = c.Qualifiers[len(c.Qualifiers)-1]
	}
	switch c.Mode {
	case sqltext.CompleteRelation:
		add(browse.CompletionRequest{List: browse.CompletionRelations, Schema: schema, Prefix: c.Prefix})
	case sqltext.CompleteProcedure:
		add(browse.CompletionRequest{List: browse.CompletionProcedures, Schema: schema, Prefix: c.Prefix})
	case sqltext.CompleteExpression, sqltext.CompleteMember:
		sources := c.CompletionSources()
		for _, source := range sources {
			if !source.Local && source.Table != "" {
				add(browse.CompletionRequest{List: browse.CompletionColumns, Schema: source.Schema, Table: source.Table})
			}
		}
		if c.Mode == sqltext.CompleteExpression && (manual || c.Prefix != "") {
			add(browse.CompletionRequest{List: browse.CompletionFunctions, Prefix: c.Prefix})
		} else if c.Mode == sqltext.CompleteMember && len(c.Qualifiers) == 1 {
			bound := slices.ContainsFunc(c.Sources, func(source sqltext.CompletionSource) bool {
				return c.Qualifiers[0] == source.Alias
			})
			if !bound {
				add(browse.CompletionRequest{List: browse.CompletionFunctions, Schema: c.Qualifiers[0], Prefix: c.Prefix})
			}
		}
	}
	return out
}

func (d *nativeWindow) retainSQLCompletionLoads(keep []sqlCompletionScope) {
	for id, load := range d.sqlCompletion.loads {
		if slices.Contains(keep, load.scope) {
			continue
		}
		load.cancel()
		d.live.catalog.Cancel(id)
		delete(d.sqlCompletion.loads, id)
	}
}

func (d *nativeWindow) forgetSQLCompletionAsset(assetID string) {
	if view := d.sqlCompletion.view; view != nil && string(view.target.AssetID) == assetID {
		d.dismissSQLCompletion()
	}
	for key := range d.sqlCompletion.cache {
		if string(key.target.AssetID) == assetID {
			delete(d.sqlCompletion.cache, key)
		}
	}
}

func (d *nativeWindow) validSQLCompletion(v *sqlCompletionView) bool {
	if d.sqlCompletion.view != v || !d.sqlCompletionAllowed(v.session, v.pane) || v.pane.Revision() != v.revision {
		return false
	}
	caret, singleCaret := v.pane.CompletionCaret()
	if !singleCaret || caret != v.ctx.Caret {
		return false
	}
	target, _ := d.liveSQLTarget(v.session)
	return target == v.target
}

func (d *nativeWindow) fetchSQLCompletion(v *sqlCompletionView) {
	if !d.validSQLCompletion(v) {
		return
	}
	state := &d.sqlCompletion
	if state.loads == nil {
		state.loads = make(map[core.BrowseID]sqlCompletionLoad)
	}
	for _, key := range v.requests {
		if len(state.loads) >= sqlCompletionParallel {
			return
		}
		if cache, ok := state.cache[key]; ok && time.Now().Before(cache.expires) {
			continue
		}
		pending := false
		for _, load := range state.loads {
			if load.scope == key {
				pending = true
				break
			}
		}
		if pending {
			continue
		}
		req := key.req
		ctx, cancel := context.WithTimeout(d.live.ctx, 5*time.Second)
		id, err := d.live.catalog.Start(ctx, v.target, core.SessionID(fmt.Sprint(v.session.id)), 0,
			browse.BrowseRequest{Kind: browse.KindCompletion, Completion: &req})
		if err != nil {
			cancel()
			d.cacheSQLCompletion(key, nil, sqlCompletionRetry)
			continue
		}
		state.loads[id] = sqlCompletionLoad{scope: key, cancel: cancel}
	}
}

func (d *nativeWindow) cacheSQLCompletion(key sqlCompletionScope, items []sqltext.CompletionItem, ttl time.Duration) {
	state := &d.sqlCompletion
	if state.cache == nil {
		state.cache = make(map[sqlCompletionScope]sqlCompletionCacheEntry)
	}
	now := time.Now()
	oldest := key
	ends := time.Time{}
	for other, entry := range state.cache {
		if !entry.expires.After(now) {
			delete(state.cache, other)
		} else if ends.IsZero() || entry.expires.Before(ends) {
			oldest, ends = other, entry.expires
		}
	}
	if len(state.cache) >= sqlCompletionCacheLimit {
		delete(state.cache, oldest)
	}
	state.cache[key] = sqlCompletionCacheEntry{items: items, expires: now.Add(ttl)}
}

func (d *nativeWindow) onSQLCompletionBrowse(ev core.Event) bool {
	state := &d.sqlCompletion
	id := core.BrowseID(ev.ID)
	load, ok := state.loads[id]
	if !ok {
		return false
	}
	if !core.BrowseState(ev.State).Terminal() {
		return true
	}
	load.cancel()
	delete(state.loads, id)
	result, _ := ev.Payload.(*browse.BrowseResult)
	if ev.Err != nil || result == nil || result.Request.Completion == nil || *result.Request.Completion != load.scope.req {
		d.cacheSQLCompletion(load.scope, nil, sqlCompletionRetry)
	} else {
		d.cacheSQLCompletion(load.scope, result.Suggestions, sqlCompletionTTL)
	}
	if view := state.view; view != nil && d.validSQLCompletion(view) && slices.Contains(view.requests, load.scope) {
		if result != nil && len(result.Suggestions) > 0 {
			d.mergeCompletionSuggestions(view, result.Suggestions)
		}
		d.paintSQLCompletion(view, true)
		if state.timer == nil {
			d.fetchSQLCompletion(view)
		}
	}
	return true
}

func (d *nativeWindow) paintSQLCompletion(v *sqlCompletionView, keepSelection bool) {
	var items []sqltext.CompletionItem
	ctx := v.ctx
	// 原地增量过滤：已显示弹窗且前缀继续延伸时，直接过滤本地候选，不闪灭。
	if d.completionPopup.open && len(d.completionAll) > 0 && len(ctx.Prefix) >= len(d.completionPrefix) &&
		strings.HasPrefix(strings.ToLower(ctx.Prefix), strings.ToLower(d.completionPrefix)) {
		lower := strings.ToLower(ctx.Prefix)
		filtered := make([]sqltext.CompletionItem, 0, len(d.completionAll))
		for _, it := range d.completionAll {
			if strings.Contains(strings.ToLower(it.Name), lower) {
				filtered = append(filtered, it)
			}
		}
		if len(filtered) > 0 && d.applyCompletionItems(v, ctx, filtered) {
			return
		}
	}
	now := time.Now()
	for _, key := range v.requests {
		if key.req.List == browse.CompletionColumns {
			continue
		}
		if cache, ok := d.sqlCompletion.cache[key]; ok && now.Before(cache.expires) {
			items = append(items, cache.items...)
		}
	}
	if d.live == nil {
		items = append(items, demoSQLCompletion(v.session.assetID, ctx)...)
	}
	// 对象树已加载的表/视图/列先作为本地候选，网络补全随后无缝合并。
	items = append(items, completionExplorerItems(v.session, ctx)...)
	// SQL 片段触发词：按当前方言聚合，优先于普通候选展示。
	items = append(items, snippetCompletionItems(d.shortcutStore, string(v.target.Driver), ctx.Prefix)...)
	sources := ctx.CompletionSources()
	for _, source := range sources {
		if source.Local {
			continue
		}
		key := sqlCompletionScope{target: v.target, req: browse.CompletionRequest{
			List: browse.CompletionColumns, Schema: source.Schema, Table: source.Table,
		}}
		if cache, ok := d.sqlCompletion.cache[key]; ok && now.Before(cache.expires) {
			for _, item := range cache.items {
				if ctx.Mode == sqltext.CompleteExpression && len(sources) > 1 {
					item.Qualifier = source.Alias
				}
				items = append(items, item)
			}
		}
	}
	// 全量本地候选：仅展示阶段限制，避免前缀延伸时本地过滤丢项。
	limitAll := sqlCompletionLimit
	if len(items)+512 > limitAll {
		limitAll = len(items) + 512
	}
	suggestions := ctx.Suggest(items, limitAll)
	clause := completionClause(v.text, ctx.Start)
	d.rankCompletionItemsScored(&ctx, clause, suggestions)
	suggestions = filterCompletionDialect(suggestions, string(v.target.Driver))
	suggestions = d.filterCompletionSuggestions(v, &ctx, clause, items, suggestions)
	// 词边界补入的候选再次参与排序，保证与常规候选同一层级。
	d.rankCompletionItemsScored(&ctx, clause, suggestions)
	d.completionAll = append(d.completionAll[:0], suggestions...)
	d.completionPrefix = ctx.Prefix
	byLabel := make(map[string]sqltext.CompletionItem, len(suggestions))
	labels := make([]string, 0, len(suggestions))
	for _, item := range suggestions {
		edit, cursor, follow := sqlCompletionEdit(ctx, item, v.text)
		if skipEqualCompletionItem(item, edit, v.text[ctx.Start:ctx.End], cursor, ctx.Caret, follow) {
			continue
		}
		label := sqlCompletionLabel(item)
		if _, duplicate := byLabel[label]; !duplicate {
			labels = append(labels, label)
			byLabel[label] = item
		}
	}
	if len(labels) == 0 {
		v.pane.HideCompletion()
		v.pane.EndCustomCompletion()
		d.closeCompletionPopup()
		v.labels, v.items = nil, nil
		return
	}
	v.labels, v.items = labels, byLabel
	d.showCompletionPopup(v)
}

func completionExplorerItems(s *session, ctx sqltext.CompletionContext) []sqltext.CompletionItem {
	if s == nil {
		return nil
	}
	// Oracle 表达式的列来自绑定的 FROM 源，不能混入其他 schema 的同名表和列。
	if ctx.Dialect == sqltext.DialectOracle && (ctx.Mode == sqltext.CompleteExpression || ctx.Mode == sqltext.CompleteMember) && len(ctx.CompletionSources()) > 0 {
		return nil
	}
	prefix := strings.ToLower(ctx.Prefix)
	var out []sqltext.CompletionItem
	qualifier := ""
	if len(ctx.Qualifiers) > 0 {
		qualifier = strings.ToLower(ctx.Qualifiers[len(ctx.Qualifiers)-1])
	}
	for _, n := range s.explorer.nodes {
		if n == nil {
			continue
		}
		switch n.entry.Kind {
		case browse.ExplorerTable, browse.ExplorerView:
			name := n.entry.Name
			if name == "" {
				name = n.label
			}
			if prefix != "" && !strings.HasPrefix(strings.ToLower(name), prefix) &&
				!strings.Contains(strings.ToLower(name), prefix) {
				continue
			}
			if qualifier != "" && !strings.EqualFold(qualifier, n.entry.Schema) &&
				!strings.EqualFold(qualifier, n.entry.Database) {
				continue
			}
			kind := sqltext.CompletionTable
			if n.entry.Kind == browse.ExplorerView {
				kind = sqltext.CompletionTable
			}
			out = append(out, sqltext.CompletionItem{Name: name, Kind: kind, Detail: n.entry.Schema})
		case browse.ExplorerColumn:
			if qualifier == "" || !strings.EqualFold(qualifier, n.entry.Parent) {
				continue
			}
			name := n.entry.Name
			if name == "" {
				name = n.label
			}
			if prefix == "" || strings.HasPrefix(strings.ToLower(name), prefix) || strings.Contains(strings.ToLower(name), prefix) {
				out = append(out, sqltext.CompletionItem{Name: name, Kind: sqltext.CompletionColumn, Detail: n.entry.Detail})
			}
		}
	}
	return out
}

func demoSQLCompletion(assetID string, ctx sqltext.CompletionContext) []sqltext.CompletionItem {
	var out []sqltext.CompletionItem
	switch ctx.Mode {
	case sqltext.CompleteRelation:
		for _, object := range catalogFor(assetID) {
			schema, object, found := strings.Cut(object, ".")
			if !found {
				schema, object = "", schema
			}
			if len(ctx.Qualifiers) == 0 {
				if schema != "" {
					out = append(out, sqltext.CompletionItem{Name: schema, Kind: sqltext.CompletionSchema})
				}
				out = append(out, sqltext.CompletionItem{Name: object, Detail: schema, Kind: sqltext.CompletionTable})
			} else if ctx.Qualifiers[len(ctx.Qualifiers)-1] == schema {
				out = append(out, sqltext.CompletionItem{Name: object, Detail: schema, Kind: sqltext.CompletionTable})
			}
		}
	case sqltext.CompleteMember, sqltext.CompleteExpression:
		sources := ctx.CompletionSources()
		for _, source := range sources {
			if source.Local {
				continue
			}
			for _, object := range catalogFor(assetID) {
				schema, name, found := strings.Cut(object, ".")
				if !found {
					schema, name = "", schema
				}
				if name != source.Table || (source.Schema != "" && schema != source.Schema) {
					continue
				}
				for _, column := range objectColumns(object) {
					item := sqltext.CompletionItem{Name: column.key, Kind: sqltext.CompletionColumn}
					if ctx.Mode == sqltext.CompleteExpression && len(sources) > 1 {
						item.Qualifier = source.Alias
					}
					out = append(out, item)
				}
			}
		}
	}
	return out
}

func sqlCompletionLabel(item sqltext.CompletionItem) string {
	name := item.Name
	if item.Qualifier != "" {
		name = item.Qualifier + "." + name
	}
	if item.Kind == sqltext.CompletionSnippet {
		title := item.Detail
		if title == "" {
			title = "SQL 片段"
		}
		return "[片段] " + name + "  ·  " + title
	}
	kind := ""
	switch item.Kind {
	case sqltext.CompletionKeyword:
		kind = "关键字"
	case sqltext.CompletionFunction:
		kind = "函数"
	case sqltext.CompletionProcedure:
		kind = "过程"
	case sqltext.CompletionSchema:
		kind = "Schema"
	case sqltext.CompletionTable:
		kind = "表 / 视图"
	case sqltext.CompletionColumn:
		kind = "列"
	case sqltext.CompletionAlias:
		kind = "别名"
	}
	label := name + "  ·  " + kind
	if item.Detail != "" {
		label += "  ·  " + item.Detail
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, label)
}

func (d *nativeWindow) acceptSQLCompletion(v *sqlCompletionView, label string) {
	item, ok := v.items[label]
	if !ok || !d.validSQLCompletion(v) {
		return
	}
	edit, cursor, follow := sqlCompletionEdit(v.ctx, item, v.text)
	d.dismissSQLCompletion()
	v.pane.UndoGroup(func() {
		v.pane.ReplaceCompletion(v.ctx.Start, v.ctx.End, edit, cursor)
	})
	if item.Kind == sqltext.CompletionSnippet {
		d.syncEditedSession(v.session, v.pane)
	}
	if follow {
		d.updateSQLCompletion(v.session, v.pane, true)
	}
}

func sqlCompletionEdit(c sqltext.CompletionContext, item sqltext.CompletionItem, text string) (string, int, bool) {
	if item.Kind == sqltext.CompletionSnippet {
		expanded, cursor := expandSnippetSQL(item.Snippet)
		return expanded, c.Start + cursor, false
	}
	insert := item.Name
	if item.Kind != sqltext.CompletionKeyword && !(item.Kind == sqltext.CompletionFunction && item.Detail == "PostgreSQL") {
		insert = c.Identifier(item.Name, c.Quoted)
		if item.Qualifier != "" {
			insert = c.Identifier(item.Qualifier, false) + "." + insert
		}
	}
	suffix := text[c.End:]
	cursor := c.Start + len(insert)
	follow := false
	switch item.Kind {
	case sqltext.CompletionFunction, sqltext.CompletionProcedure:
		if strings.HasPrefix(strings.TrimLeftFunc(suffix, unicode.IsSpace), "(") {
			break
		}
		insert += "()"
		cursor++
	case sqltext.CompletionSchema, sqltext.CompletionAlias:
		if !strings.HasPrefix(suffix, ".") {
			insert += "."
		}
		cursor++
		follow = true
	case sqltext.CompletionKeyword:
		// Separate a completed keyword from an adjacent token.
		if suffix != "" {
			next, _ := utf8.DecodeRuneInString(suffix)
			if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '"' {
				insert += " "
				cursor++
			}
		}
	}
	return insert, cursor, follow
}

// rankCompletionItems 上下文优先排序：已解析目标表时优先列，且前缀命中优先于包含命中。
func (d *nativeWindow) rankCompletionItems(ctx *sqltext.CompletionContext, items []sqltext.CompletionItem) {
	if ctx == nil || len(ctx.Sources) == 0 || len(items) < 2 {
		return
	}
	prefix := strings.ToLower(ctx.Prefix)
	score := func(it sqltext.CompletionItem) int {
		name := strings.ToLower(it.Name)
		switch {
		case strings.HasPrefix(name, prefix):
			return 0
		case prefix != "" && strings.Contains(name, prefix):
			return 1
		}
		return 2
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		aCol := a.Kind == sqltext.CompletionColumn
		bCol := b.Kind == sqltext.CompletionColumn
		if aCol != bCol {
			return aCol
		}
		if sa, sb := score(a), score(b); sa != sb {
			return sa < sb
		}
		// 未显式定义别名的原表名不参与「别名」优先。
		if a.Kind == sqltext.CompletionAlias && a.Qualifier == "" {
			return false
		}
		if b.Kind == sqltext.CompletionAlias && b.Qualifier == "" {
			return true
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

// applyCompletionItems 用候选集原地刷新弹窗（共享去重/编辑跳过逻辑）。
func (d *nativeWindow) applyCompletionItems(v *sqlCompletionView, ctx sqltext.CompletionContext, items []sqltext.CompletionItem) bool {
	byLabel := make(map[string]sqltext.CompletionItem, len(items))
	labels := make([]string, 0, len(items))
	for _, item := range items {
		edit, cursor, follow := sqlCompletionEdit(ctx, item, v.text)
		if skipEqualCompletionItem(item, edit, v.text[ctx.Start:ctx.End], cursor, ctx.Caret, follow) {
			continue
		}
		label := sqlCompletionLabel(item)
		if _, duplicate := byLabel[label]; duplicate {
			continue
		}
		labels = append(labels, label)
		byLabel[label] = item
	}
	if len(labels) == 0 {
		return false
	}
	v.labels, v.items = labels, byLabel
	d.showCompletionPopup(v)
	return true
}

// completionClause 粗略识别光标所在子句，用于候选加权。
func completionClause(text string, pos int) string {
	if pos < 0 || pos > len(text) {
		return ""
	}
	head := strings.ToUpper(text[:pos])
	words := strings.FieldsFunc(head, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z') && r != ' ' && r != '\n' && r != '\t'
	})
	clause := ""
	for i := len(words) - 1; i >= 0; i-- {
		w := strings.TrimSpace(words[i])
		switch w {
		case "WHERE", "ON", "GROUP", "ORDER", "SELECT", "FROM", "JOIN", "HAVING":
			return w
		}
	}
	return clause
}

// filterCompletionDialect 剔除与当前连接方言不符的内置函数/关键字。
func filterCompletionDialect(items []sqltext.CompletionItem, driver string) []sqltext.CompletionItem {
	if driver == "" {
		return items // 未知方言：不做过滤（测试/未绑定标签）
	}
	allowPG := driver == "postgres"
	out := items[:0]
	for _, it := range items {
		switch it.Detail {
		case "PostgreSQL":
			if !allowPG {
				continue
			}
		case "T-SQL", "MSSQL":
			if allowPG {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// rankCompletionItemsScored 子句上下文加权：强匹配关键字 > 匹配度 > 常用度 > 长度/字典序。
func (d *nativeWindow) rankCompletionItemsScored(ctx *sqltext.CompletionContext, clause string, items []sqltext.CompletionItem) {
	if ctx == nil || len(items) < 2 {
		return
	}
	prefix := strings.ToLower(ctx.Prefix)
	strong := map[string]bool{}
	switch clause {
	case "SELECT":
		for _, kw := range []string{"FROM", "AS", "DISTINCT", "CASE"} {
			strong[kw] = true
		}
	case "FROM", "JOIN":
		for _, kw := range []string{"WHERE", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "ON", "GROUP", "ORDER", "HAVING", "UNION", "AS"} {
			strong[kw] = true
		}
	case "WHERE", "ON", "HAVING", "GROUP", "ORDER":
		for _, kw := range []string{"AND", "OR", "IN", "IS", "LIKE", "BETWEEN", "ASC", "DESC"} {
			strong[kw] = true
		}
	}
	exprClause := clause == "WHERE" || clause == "ON" || clause == "SELECT" ||
		clause == "GROUP" || clause == "ORDER" || clause == "HAVING"
	// 大类：1 目标表真实列 > 2 子句关键字 > 3 其他关键字 > 4 函数/过程 > 5 其他。
	class := func(it sqltext.CompletionItem) int {
		name := strings.ToUpper(it.Name)
		switch it.Kind {
		case sqltext.CompletionColumn:
			if len(ctx.Sources) > 0 && exprClause {
				return 0
			}
			return 4
		case sqltext.CompletionKeyword:
			if name == "SET" && ctx.Mode == sqltext.CompleteExpression {
				return -1
			}
			if strong[name] {
				return 1
			}
			return 2
		case sqltext.CompletionFunction, sqltext.CompletionProcedure:
			return 3
		case sqltext.CompletionTable:
			return 2
		case sqltext.CompletionSnippet:
			return -1
		}
		return 5
	}
	type scored struct {
		item  sqltext.CompletionItem
		score int
	}
	ranked := make([]scored, len(items))
	for i, it := range items {
		s := class(it)*1000 + completionMatchTier(it.Name, prefix)*100
		if it.Kind == sqltext.CompletionAlias && it.Qualifier == "" {
			s += 5000
		}
		ranked[i] = scored{item: it, score: s}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score < ranked[j].score
		}
		return strings.ToLower(ranked[i].item.Name) < strings.ToLower(ranked[j].item.Name)
	})
	for i := range items {
		items[i] = ranked[i].item
	}
}

// completionMatchTier 0=前缀 1=下划线词边界 2=子串 3=未命中。
func completionMatchTier(name, prefix string) int {
	if prefix == "" {
		return 0
	}
	lower := strings.ToLower(name)
	if strings.HasPrefix(lower, prefix) {
		return 0
	}
	if len(prefix) >= 2 && strings.Contains("_"+lower, "_"+prefix) {
		return 1
	}
	if strings.Contains(lower, prefix) {
		return 2
	}
	return 3
}

// selectStarContext 判断光标是否处于 `SELECT * ` 之后（未出现逗号）。
func selectStarContext(text string, pos int) bool {
	if pos <= 0 || pos > len(text) {
		return false
	}
	head := strings.TrimSpace(text[:pos])
	if !strings.HasSuffix(head, "*") {
		return false
	}
	idx := strings.LastIndex(strings.ToUpper(head), "SELECT")
	return idx >= 0
}

// filterCompletionSuggestions 子句过滤 + 表位词边界补全。
func (d *nativeWindow) filterCompletionSuggestions(view *sqlCompletionView, ctx *sqltext.CompletionContext, clause string, all []sqltext.CompletionItem, suggestions []sqltext.CompletionItem) []sqltext.CompletionItem {
	if view == nil || ctx == nil {
		return suggestions
	}
	if selectStarContext(view.text, ctx.Start) {
		allowed := map[string]bool{"FROM": true, "INTO": true, "UNION": true, "EXCEPT": true, "INTERSECT": true, "WHERE": true}
		out := suggestions[:0]
		for _, it := range suggestions {
			if it.Kind == sqltext.CompletionSnippet {
				out = append(out, it)
				continue
			}
			if it.Kind == sqltext.CompletionKeyword && allowed[strings.ToUpper(it.Name)] {
				out = append(out, it)
			}
		}
		return out
	}
	// FROM/JOIN 表位：2 字符起支持下划线词边界（vi → biz_visit_info）。
	if len(ctx.Prefix) >= 2 && (ctx.Mode == sqltext.CompleteRelation || clause == "FROM" || clause == "JOIN") {
		prefix := strings.ToLower(ctx.Prefix)
		seen := make(map[string]bool, len(suggestions))
		for _, it := range suggestions {
			seen[strings.ToLower(it.Name)] = true
		}
		for _, it := range all {
			if seen[strings.ToLower(it.Name)] {
				continue
			}
			if strings.Contains("_"+strings.ToLower(it.Name), "_"+prefix) {
				suggestions = append(suggestions, it)
				seen[strings.ToLower(it.Name)] = true
			}
		}
	}
	return suggestions
}
func (d *nativeWindow) mergeCompletionSuggestions(view *sqlCompletionView, items []sqltext.CompletionItem) {
	if view == nil || len(items) == 0 {
		return
	}
	seen := make(map[string]bool, len(d.completionAll)+len(items))
	for _, it := range d.completionAll {
		seen[string(it.Kind)+"|"+it.Name+"|"+it.Detail+"|"+it.Table] = true
	}
	for _, it := range items {
		key := string(it.Kind) + "|" + it.Name + "|" + it.Detail + "|" + it.Table
		if seen[key] {
			continue
		}
		seen[key] = true
		d.completionAll = append(d.completionAll, it)
	}
	if !d.completionPopup.open {
		return
	}
	ctx := view.ctx
	lower := strings.ToLower(ctx.Prefix)
	filtered := make([]sqltext.CompletionItem, 0, len(d.completionAll))
	for _, it := range d.completionAll {
		if lower == "" || strings.Contains(strings.ToLower(it.Name), lower) {
			filtered = append(filtered, it)
		}
	}
	if len(filtered) == 0 {
		return
	}
	clause := completionClause(view.text, ctx.Start)
	d.rankCompletionItemsScored(&ctx, clause, filtered)
	filtered = filterCompletionDialect(filtered, string(view.target.Driver))
	filtered = d.filterCompletionSuggestions(view, &ctx, clause, d.completionAll, filtered)
	if len(filtered) == 0 {
		d.closeCompletionPopup()
		return
	}
	d.applyCompletionItems(view, ctx, filtered)
	d.completionPrefix = ctx.Prefix
}

// skipEqualCompletionItem 判断候选是否因"替换后与原文完全相同且无跟随文本"而无意义。
// 片段必须保留：用户输完触发词后仍要能看到并按 Tab 展开。
func skipEqualCompletionItem(item sqltext.CompletionItem, edit, typed string, cursor, caret int, follow bool) bool {
	if item.Kind == sqltext.CompletionSnippet {
		return false
	}
	return edit == typed && cursor == caret && !follow
}
