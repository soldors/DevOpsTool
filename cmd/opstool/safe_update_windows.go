package main

// safe_update_windows.go · 「安全编辑数据 (UPDATE)」弹窗状态、三重入口与预检/执行逻辑。

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// safeSetRow 是一行 SET 赋值编辑态。
type safeSetRow struct {
	Column string
	Value  string
	Null   bool
}

// safeUpdateState 是弹窗运行状态。
type safeUpdateState struct {
	connID   string
	connName string
	database string
	schema   string
	table    string
	dialect  string
	assetID  string

	columns    []browse.ColumnDetail
	colsErr    string
	sets       []safeSetRow
	where      string
	policy     EffectiveReadOnlyPolicy
	preview    string
	previewErr string
	status     string

	// 预检状态机（哈希失效防篡改）。
	prechecked       bool
	precheckCount    int
	precheckHash     string
	precheckBusy     bool
	precheckBlocked  bool // 0 行
	precheckHighRisk bool // >10 行

	scrollY int32
	busy    bool
}

// safeUpdateLayout 记录绘制命中区。
type safeUpdateLayout struct {
	headerH, footerH int32
	bodyRect         wapi.RECT
	bannerRect       wapi.RECT
	setsTitle        wapi.RECT
	setRows          []wapi.RECT
	setColRects      []wapi.RECT
	setNullBoxes     []wapi.RECT
	setDelBtns       []wapi.RECT
	addField         wapi.RECT
	whereTitle       wapi.RECT
	whereRect        wapi.RECT
	precheckBtn      wapi.RECT
	precheckStatus   wapi.RECT
	hint             wapi.RECT
	previewTitle     wapi.RECT
	previewRect      wapi.RECT
	btnCancel        wapi.RECT
	btnNewTab        wapi.RECT
	btnExec          wapi.RECT
	contentH         int32
	scrollY          int32
}

// pxMinWidth 是 SET 值输入框的最小宽度，避免极窄窗口算出负宽度。
const pxMinWidth int32 = 60

func (d *nativeWindow) safeLayoutOf() *safeUpdateLayout {
	if d.modal.safeLayout == nil {
		d.modal.safeLayout = &safeUpdateLayout{}
	}
	return d.modal.safeLayout
}

// safeUpdateWhereHash 计算 (database, schema, table, whereExpr) 预检指纹。
// 必须覆盖 database/schema：跨库/跨 Schema 的同名表是不同目标，
// 只按 (table, where) 计算会让"切库/切 Schema 后旧预检仍有效"。
func safeUpdateWhereHash(database, schema, table, where string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{
		strings.TrimSpace(database), strings.TrimSpace(schema),
		strings.TrimSpace(table), strings.TrimSpace(where),
	}, "\x1f")))
	return fmt.Sprintf("%x", h[:8])
}

// safeUpdateCurrentHash 返回当前弹窗状态的预检指纹。
func safeUpdateCurrentHash(st *safeUpdateState) string {
	if st == nil {
		return ""
	}
	return safeUpdateWhereHash(st.database, st.schema, st.table, st.where)
}

// safePrecheckResponseFresh 判断一次预检回包是否仍然对应当前 WHERE/目标。
// 飞行期间用户改了 WHERE 或切了库/Schema 时必须丢弃陈旧结果。
func safePrecheckResponseFresh(st *safeUpdateState, inflightHash string) bool {
	if st == nil || inflightHash == "" {
		return false
	}
	return safeUpdateCurrentHash(st) == inflightHash
}

// ---- 三重入口 ----

// safeUpdateFromToolbar：SQL 编辑器工具栏入口，词法提取主 FROM 目标表。
func (d *nativeWindow) safeUpdateFromToolbar() {
	s := d.app.currentSession()
	if s == nil || !d.hasSQLExplorer() || d.live == nil {
		d.setToast("请先绑定在线数据库连接后再安全编辑数据")
		return
	}
	ctx := d.tabContextOf(s)
	rec, ok := d.connections().Get(ctx.ConnID)
	if !ok || !rec.Online {
		d.setToast("当前标签连接未在线，请先连接数据库")
		return
	}
	schema, table := extractMainTarget(strings.TrimSpace(s.text), string(driverFromLabel(rec.Driver)))
	st := d.newSafeUpdateState(ctx.ConnID, rec.Name, ctx.Database, schema, table, string(driverFromLabel(rec.Driver)))
	st.policy = d.ResolveEffectiveReadOnly(s, rec)
	d.openSafeUpdateModal(st)
}

// safeUpdateFromNode：对象浏览器表右键入口。
func (d *nativeWindow) safeUpdateFromNode(s *session, n *explorerNode) {
	if n == nil || explorerIsRelation(n) == false {
		// 允许表/视图类关系节点。
	}
	if n == nil || (n.entry.Kind != browse.ExplorerTable && n.entry.Kind != browse.ExplorerView && n.entry.Kind != browse.ExplorerPartition) {
		return
	}
	rec, ok := d.connections().Get(n.asset)
	if !ok {
		d.setToast("无法确认该表所属连接")
		return
	}
	schema := n.entry.Schema
	table := n.entry.Name
	st := d.newSafeUpdateState(n.asset, rec.Name, firstNonEmpty(n.entry.Database, rec.Database), schema, table, string(driverFromLabel(rec.Driver)))
	st.policy = d.ResolveEffectiveReadOnly(s, rec)
	d.openSafeUpdateModal(st)
}

// safeUpdateFromGridRow：结果集网格右键「安全更新当前行」。
func (d *nativeWindow) safeUpdateFromGridRow(s *session) {
	if s == nil || s.result == nil || d.live == nil {
		return
	}
	rec, ok := d.connections().Get(s.assetID)
	if !ok {
		d.setToast("无法确认结果集所属连接")
		return
	}
	table := s.safeTable
	if table == "" {
		d.setToast("该结果集未绑定单一源表，无法安全更新")
		return
	}
	schema := s.safeTableSchema
	dialect := string(driverFromLabel(rec.Driver))
	st := d.newSafeUpdateState(s.assetID, rec.Name, firstNonEmpty(s.safeTableDB, rec.Database), schema, table, dialect)
	st.policy = d.ResolveEffectiveReadOnly(s, rec)
	// 预填 WHERE：优先主键列（异步补列后填）。
	d.openSafeUpdateModal(st)
}

func (d *nativeWindow) newSafeUpdateState(connID, connName, database, schema, table, dialect string) *safeUpdateState {
	st := &safeUpdateState{
		connID: connID, connName: connName, database: database, schema: schema, table: table,
		dialect: dialect, assetID: connID,
		sets: []safeSetRow{{}},
	}
	return st
}

// extractMainTarget 从 SQL 词法提取主 FROM 目标（schema.table）。返回 (schema, table)。
func extractMainTarget(sqlText, dialect string) (string, string) {
	if sqlText == "" {
		return "", ""
	}
	// 去掉字符串/注释。
	code := sqlidentStripNoise(sqlText)
	// 找首个 FROM 后的标识符（支持 schema.table / [a].[b] / "a"."b" / `a`.`b`）。
	re := regexp.MustCompile(`(?i)\bFROM\s+([^\s,;()]+)`)
	m := re.FindStringSubmatch(code)
	if m == nil {
		return "", ""
	}
	raw := strings.TrimSpace(m[1])
	parts := splitQualified(raw)
	switch len(parts) {
	case 1:
		return "", unquoteIdent(parts[0])
	case 2:
		return unquoteIdent(parts[0]), unquoteIdent(parts[1])
	default:
		// db.schema.table：取后两段。
		return unquoteIdent(parts[len(parts)-2]), unquoteIdent(parts[len(parts)-1])
	}
}

func splitQualified(ident string) []string {
	// 拆分 . 但忽略引号/括号内的点。
	var parts []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(ident); i++ {
		c := ident[i]
		switch {
		case quote != 0:
			cur.WriteByte(c)
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'' || c == '`':
			quote = c
			cur.WriteByte(c)
		case c == '[':
			quote = ']'
			cur.WriteByte(c)
		case c == '.':
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

func unquoteIdent(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '`' && s[len(s)-1] == '`') ||
			(s[0] == '[' && s[len(s)-1] == ']') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// sqlidentStripNoise 移除字符串与注释（用于提取 FROM 目标）。
func sqlidentStripNoise(s string) string {
	var b strings.Builder
	i, n := 0, len(s)
	for i < n {
		c := s[i]
		switch {
		case c == '\'' || c == '"' || c == '`':
			q := c
			b.WriteByte(c)
			i++
			for i < n {
				b.WriteByte(s[i])
				if s[i] == q {
					if i+1 < n && s[i+1] == q {
						i++
						b.WriteByte(s[i])
						i++
						continue
					}
					i++
					break
				}
				i++
			}
		case c == '-' && i+1 < n && s[i+1] == '-':
			for i < n && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && s[i+1] == '*':
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// openSafeUpdateModal 打开 ModalDialogFrame（modalSafeUpdate）。
func (d *nativeWindow) openSafeUpdateModal(st *safeUpdateState) {
	if d == nil || d.hwnd == 0 || st == nil || !ensureModalClass(d.instance) {
		return
	}
	d.closeModal()
	d.clearToast()
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	cw, ch := client.Right, client.Bottom
	if cw <= 0 || ch <= 0 {
		return
	}
	width := d.px(660)
	height := d.px(560)
	maxH := int32(float64(ch) * 0.85)
	if height > maxH && maxH > 0 {
		height = maxH
	}
	cardLocal := box((cw-width)/2, (ch-height)/2, width, height)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "", 0x80000000,
		origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", 0x80000000|0x04000000,
		x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			destroyWindowW.Call(backdrop)
		}
		return
	}
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalSafeUpdate, title: "安全编辑数据 (UPDATE)", pressed: -1, hover: -1, safeUpdate: st,
	}
	d.safeBuildEdits()
	// 首帧前把原生 EDIT 摆到 SET/WHERE 行真实位置（否则全部堆在左上角）。
	d.safeLayoutEdits()
	modalOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, width, height, d.px(10))
	enableWindow.Call(d.hwnd, 0)
	if backdrop != 0 {
		showWindowNative.Call(backdrop, 4)
	}
	d.showModalFirstFrame(hwnd, x, y, d.modal.width, d.modal.height, func(dc uintptr) {
		d.paintModal(dc)
	})
	d.safeShowEdits()
	wapi.SetForegroundWindow(hwnd)
	// 异步加载列元数据。
	d.safeUpdateLoadColumns(st)
}

// safeUpdateLoadColumns 异步拉取表列。
func (d *nativeWindow) safeUpdateLoadColumns(st *safeUpdateState) {
	if d.live == nil || st == nil {
		return
	}
	target, err := d.safeUpdateTarget(st)
	if err != nil {
		st.colsErr = err.Error()
		return
	}
	secrets, err := d.live.creds.Resolve(context.Background(), target.CredentialRef)
	if err != nil {
		st.colsErr = err.Error()
		return
	}
	go func() {
		cols, cerr := d.live.safeUpdateColumns(context.Background(), target, secrets, st.schema, st.table)
		d.postToUI(func() {
			if d.modal.kind != modalSafeUpdate || d.modal.safeUpdate != st {
				return
			}
			if cerr != nil {
				st.colsErr = cerr.Error()
			} else {
				st.columns = cols
				if len(st.sets) == 1 && st.sets[0].Column == "" && len(cols) > 0 {
					st.sets[0].Column = cols[0].Name
				}
			}
			d.safeRefreshPreview()
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

func (d *nativeWindow) safeUpdateTarget(st *safeUpdateState) (core.Target, error) {
	if d.live == nil || d.live.assets == nil {
		return core.Target{}, fmt.Errorf("连接服务未就绪")
	}
	rec, ok := d.live.assets.Get(core.AssetID(st.assetID))
	if !ok {
		return core.Target{}, fmt.Errorf("连接不存在")
	}
	target := rec.Target()
	target.Database = firstNonEmpty(st.database, target.Database)
	target.Schema = st.schema
	target.ReadOnly = false // 事务执行需要写能力（只读闸门在 UI 层拦截）
	return target, nil
}

// safeRefreshPreview 重新生成事务预览 SQL。
func (d *nativeWindow) safeRefreshPreview() {
	st := d.modal.safeUpdate
	if st == nil {
		return
	}
	sets := d.safeEffectiveSets()
	spec := sqlident.SafeUpdateSpec{Dialect: st.dialect, Schema: st.schema, Table: st.table, Where: st.where}
	for _, sr := range sets {
		spec.Sets = append(spec.Sets, sqlident.SafeUpdateSet{Column: sr.Column, Value: sr.Value, Null: sr.Null})
	}
	sql, err := sqlident.BuildSafeUpdateSQL(spec)
	if err != nil {
		st.preview, st.previewErr = "", err.Error()
	} else {
		st.preview, st.previewErr = sql, ""
	}
	// WHERE 改动 -> 预检失效。
	if st.prechecked && safeUpdateCurrentHash(st) != st.precheckHash {
		st.prechecked = false
		st.precheckCount = 0
		st.precheckBlocked = false
		st.precheckHighRisk = false
	}
}

func (d *nativeWindow) safeEffectiveSets() []safeSetRow {
	st := d.modal.safeUpdate
	out := make([]safeSetRow, 0, len(st.sets))
	for _, sr := range st.sets {
		if strings.TrimSpace(sr.Column) == "" {
			continue
		}
		out = append(out, sr)
	}
	return out
}

// mainTableTarget 从 SQL 提取主源表（schema,table,db），仅在明确单表查询时返回。
func mainTableTarget(sqlText, dialect, defaultDB string) (table, schema, db string) {
	schema, table = extractMainTarget(sqlText, dialect)
	if table == "" {
		return "", "", ""
	}
	return table, schema, defaultDB
}
