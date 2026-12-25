package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

const gridUpdateLimit = 100

type gridEditCell struct{ row, column int }

type gridEditValue struct {
	text string
	null bool
}

type gridEditState struct {
	selectSQL           sqltext.EditSelect
	target              core.Target
	runID               string
	result              *resultSnapshot
	object              browse.ObjectRef
	expectedOID         uint32
	credentials         [sha256.Size]byte
	revision            uint64
	columns             []browse.ColumnDetail
	keys                []int
	allowed             map[int]bool
	changes             map[gridEditCell]gridEditValue
	loading, committing bool
	notice              string
}

type gridUpdateBackend interface {
	CommitGridUpdates(context.Context, core.Target, core.Secrets, []core.CheckedUpdate) error
}

// openEditableObjectRows reuses the checked result-grid commit flow for a
// table selected from the catalog.
func (d *nativeWindow) openEditableObjectRows(n *explorerNode) {
	target, ok := d.nodeReadTarget(n)
	if !ok {
		d.setToast("连接不可用")
		return
	}
	if _, ok := d.live.adapterFor(target.Driver).(gridUpdateBackend); !ok {
		d.setToast("当前驱动不支持此表的结果编辑")
		return
	}
	query := sqlident.PreviewSQL(string(target.Driver), n.entry.Schema, n.entry.Name, gridUpdateLimit)
	owner := d.app.currentSession()
	s := d.newExplorerQuerySchema(n.asset, target.Database, n.entry.Schema, "[编辑] "+n.entry.Name, query)
	if owner != nil && owner.assetID == s.assetID && owner.queryDatabase == s.queryDatabase {
		s.readOnlyOverride = owner.readOnlyOverride
	}
	liveTarget, ok := d.liveSQLTarget(s)
	if !ok || liveTarget.ReadOnly {
		d.setToast(policyDeniedMessage(d.readOnlyPolicyForSession(s)))
		return
	}
	d.beginSQLHistory(s, query)
	d.submitLiveQuery(s, query)
	if s.runID == "" {
		s.runSQL, s.runStartedAt = "", time.Time{}
		return
	}
	s.view.resultTab = resultTabResults
	s.gridEdit = &gridEditState{
		selectSQL: sqltext.EditSelect{Query: query, Schema: n.entry.Schema, Table: n.entry.Name},
		target:    liveTarget, runID: s.runID, expectedOID: n.entry.OID, changes: make(map[gridEditCell]gridEditValue),
	}
}

// beginGridEditQuery intercepts the explicit edit suffix before SQL execution.
func (d *nativeWindow) beginGridEditQuery(s *session, script string) bool {
	var dialect sqltext.FormatDialect
	switch d.executionDialect(s) {
	case "mssql":
		dialect = sqltext.FormatSQLServer
	case "oracle":
		dialect = sqltext.FormatOracle
	default:
		return false
	}
	request, handled, err := sqltext.ParseEditSelect(script, dialect)
	if !handled {
		return false
	}
	if err != nil {
		d.setToast(err.Error())
		return true
	}
	target, ok := d.liveSQLTarget(s)
	if !ok || target.Database == "" {
		d.setToast("请先绑定数据库，然后使用包含 Schema.表名的查询")
		return true
	}
	if target.ReadOnly {
		d.setToast(policyDeniedMessage(d.readOnlyPolicyForSession(s)))
		return true
	}
	if risky, _ := sqltext.ClassifySQLWriteRisk(request.Query, string(target.Driver)); risky {
		d.setToast("结果编辑只允许查询，不执行其他 SQL")
		return true
	}
	if _, ok := d.live.adapterFor(target.Driver).(gridUpdateBackend); !ok {
		d.setToast("当前连接不支持结果编辑")
		return true
	}
	// 复用查询服务、运行记录与执行目标。SELECT 阶段不打开持写事务。
	d.beginSQLHistory(s, request.Query)
	d.submitLiveQuery(s, request.Query)
	if s.runID != "" {
		s.view.resultTab = resultTabResults
		s.gridEdit = &gridEditState{selectSQL: request, target: target, runID: s.runID, changes: make(map[gridEditCell]gridEditValue)}
	} else {
		s.runSQL, s.runStartedAt = "", time.Time{}
	}
	return true
}

func (d *nativeWindow) setupGridEditResult(s *session, event runEvent) {
	edit := s.gridEdit
	if edit == nil || edit.runID != event.runID {
		return
	}
	edit.runID = ""
	if s.result == nil || s.result.active().raw == nil || event.status != statusDone {
		s.gridEdit = nil
		return
	}
	edit.result = s.result
	raw := s.result.active().raw
	if raw.Target != edit.target || raw.Truncated || s.result.active().truncated {
		edit.notice = "当前快照不可编辑，请缩小查询范围并确认连接可写"
		return
	}
	edit.loading = true
	live, target, query := d.live, edit.target, edit.selectSQL
	go func() {
		ctx, cancel := context.WithTimeout(live.ctx, 10*time.Second)
		defer cancel()
		secrets, err := live.creds.Resolve(ctx, target.CredentialRef)
		var columns []browse.ColumnDetail
		if err == nil {
			columns, err = live.safeUpdateColumns(ctx, target, secrets, query.Schema, query.Table)
		}
		d.postToUI(func() {
			if s.gridEdit != edit || s.result != edit.result {
				return
			}
			edit.loading = false
			if err != nil {
				edit.notice = "无法读取源表主键与字段元数据"
			} else if err := edit.bindColumns(columns); err != nil {
				edit.notice = err.Error()
			} else {
				edit.credentials = gridCredentialDigest(secrets)
			}
			d.invalidate()
		})
	}()
}

func (edit *gridEditState) bindColumns(columns []browse.ColumnDetail) error {
	if len(columns) == 0 || columns[0].Object.Kind != browse.ObjectTable || columns[0].Object.OID == 0 {
		return fmt.Errorf("只支持能确认身份的基础表")
	}
	if edit.expectedOID != 0 && columns[0].Object.OID != edit.expectedOID {
		return fmt.Errorf("表的目录身份已变化，请刷新后重新打开编辑")
	}
	meta := make(map[string]browse.ColumnDetail, len(columns))
	for _, col := range columns {
		if col.Object != columns[0].Object {
			return fmt.Errorf("无法确认结果来自同一张表")
		}
		meta[col.Name] = col
	}
	colNames := edit.result.raw.Columns
	if len(edit.selectSQL.Columns) != 0 && len(colNames) != len(edit.selectSQL.Columns) {
		return fmt.Errorf("查询字段与结果不一致")
	}
	seen := make(map[string]int, len(colNames))
	edit.columns = make([]browse.ColumnDetail, len(colNames))
	for i, col := range colNames {
		def, ok := meta[col.Name]
		if !ok {
			return fmt.Errorf("无法确认结果字段 %s 的来源", col.Name)
		}
		if _, duplicate := seen[col.Name]; duplicate {
			return fmt.Errorf("结果中有重复字段 %s", col.Name)
		}
		if len(edit.selectSQL.Columns) > 0 {
			expr := edit.selectSQL.Columns[i]
			if expr != col.Name && (edit.target.Driver != core.DriverMSSQL || !strings.EqualFold(expr, col.Name)) {
				return fmt.Errorf("查询字段 %s 与结果不一致", expr)
			}
		}
		seen[col.Name] = i
		edit.columns[i] = def
	}
	for _, col := range columns {
		if col.PrimaryKey {
			i, ok := seen[col.Name]
			if !ok || !gridCanBindColumn(col, edit.target.Driver) {
				return fmt.Errorf("请在 SELECT 中包含可定位行的主键字段 %s", col.Name)
			}
			edit.keys = append(edit.keys, i)
		}
	}
	if len(edit.keys) == 0 {
		return fmt.Errorf("未找到主键，无法安全定位要更新的行")
	}
	allowed := make(map[int]bool)
	canEdit := func(i int) bool {
		col := edit.columns[i]
		return !col.Generated && !col.PrimaryKey && gridCanBindColumn(col, edit.target.Driver)
	}
	if len(edit.selectSQL.Editable) == 0 {
		for i := range edit.columns {
			if canEdit(i) {
				allowed[i] = true
			}
		}
	}
	for _, requested := range edit.selectSQL.Editable {
		index, found := seen[requested]
		if !found && edit.target.Driver == core.DriverMSSQL {
			for name, i := range seen {
				if !strings.EqualFold(name, requested) {
					continue
				}
				if found {
					return fmt.Errorf("字段 %s 存在大小写歧义", requested)
				}
				index, found = i, true
			}
		}
		if !found || !canEdit(index) {
			return fmt.Errorf("字段 %s 未出现在结果中，或其类型、主键/生成列属性不允许编辑", requested)
		}
		allowed[index] = true
	}
	if len(allowed) == 0 {
		return fmt.Errorf("结果中没有可编辑的普通字段")
	}
	edit.object, edit.allowed = columns[0].Object, allowed
	return nil
}

func gridCredentialDigest(secrets core.Secrets) [sha256.Size]byte {
	encoded, _ := json.Marshal(secrets)
	return sha256.Sum256(encoded)
}

func gridCanBindColumn(col browse.ColumnDetail, driver core.Driver) bool {
	// Oracle 的国家字符集列需要独立的绑定与原值比较，暂不开放。
	kind := strings.ToLower(col.TypeName)
	return gridEditType(kind) != "" && (driver != core.DriverOracle || kind != "nchar" && kind != "nvarchar2")
}

func gridEditType(typ string) string {
	typ, _, _ = strings.Cut(strings.ToLower(typ), "(")
	switch strings.TrimSpace(typ) {
	case "int", "bigint", "smallint", "tinyint", "number", "integer":
		return "int"
	case "varchar", "nvarchar", "char", "nchar", "varchar2", "nvarchar2", "text", "character varying":
		return "text"
	default:
		return ""
	}
}

func gridBindValue(col browse.ColumnDetail, val gridEditValue, oracle bool) (any, error) {
	if val.null {
		if col.Nullable {
			return nil, nil
		}
		return nil, fmt.Errorf("字段 %s 不允许 NULL", col.Name)
	}
	switch gridEditType(col.TypeName) {
	case "int":
		n, err := strconv.ParseInt(strings.TrimSpace(val.text), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("字段 %s 需要 64 位整数", col.Name)
		}
		return n, nil
	case "text":
		if oracle && val.text == "" {
			return nil, fmt.Errorf("Oracle 会将空字符串视为 NULL，请明确选择「设为 NULL」")
		}
		if len(val.text) > 1000 || strings.ContainsAny(val.text, "\x00\r\n") {
			return nil, fmt.Errorf("字段 %s 的内容超过可直接编辑范围", col.Name)
		}
		return val.text, nil
	}
	return nil, fmt.Errorf("字段 %s 的类型不支持直接编辑", col.Name)
}

func gridOldValue(cell core.Cell) (gridEditValue, bool) {
	switch value := cell.Value.(type) {
	case nil:
		return gridEditValue{null: true}, true
	case string:
		return gridEditValue{text: value}, value == cell.Text
	case int64, int32, int16, int, uint8, uint64:
		return gridEditValue{text: cell.Text}, true
	case float64:
		if math.Abs(value) < (1<<53) && math.Trunc(value) == value {
			return gridEditValue{text: strconv.FormatFloat(value, 'f', 0, 64)}, true
		}
	}
	return gridEditValue{}, false
}

func (edit *gridEditState) statements() ([]core.CheckedUpdate, error) {
	rows := make(map[int][]int)
	for cell := range edit.changes {
		if cell.row < 0 || cell.row >= len(edit.result.raw.Rows) || !edit.allowed[cell.column] {
			return nil, fmt.Errorf("该单元格已无法编辑，请重新查询")
		}
		rows[cell.row] = append(rows[cell.row], cell.column)
	}
	if len(rows) > gridUpdateLimit {
		return nil, fmt.Errorf("一次最多提交 %d 行修改", gridUpdateLimit)
	}
	ordered := make([]int, 0, len(rows))
	for row := range rows {
		ordered = append(ordered, row)
	}
	sort.Ints(ordered)
	oracle := edit.target.Driver == core.DriverOracle
	postgres := edit.target.Driver == core.DriverPostgres
	dialect := string(edit.target.Driver)
	table := sqlident.QuoteQualified(dialect, edit.object.Schema, edit.object.Relation)
	updates := make([]core.CheckedUpdate, 0, len(rows))
	for _, row := range ordered {
		sort.Ints(rows[row])
		original := edit.result.raw.Rows[row]
		var stmt core.CheckedUpdate
		bind := func(value any) string {
			n := strconv.Itoa(len(stmt.Args) + 1)
			if oracle {
				stmt.Args = append(stmt.Args, value)
				return ":" + n
			}
			if postgres {
				stmt.Args = append(stmt.Args, value)
				return "$" + n
			}
			stmt.Args = append(stmt.Args, sql.Named("p"+n, value))
			return "@p" + n
		}
		var setters, guards []string
		guard := func(index int) error {
			col := edit.columns[index]
			orig, ok := gridOldValue(original[index])
			if !ok {
				return fmt.Errorf("无法可靠核对字段 %s 的原值", col.Name)
			}
			val, err := gridBindValue(col, orig, oracle)
			if err != nil {
				return err
			}
			name := sqlident.QuoteIdent(dialect, col.Name)
			switch {
			case val == nil:
				guards = append(guards, name+" IS NULL")
			case gridEditType(col.TypeName) == "text" && oracle:
				guards = append(guards, "UTL_RAW.CAST_TO_RAW("+name+") = UTL_RAW.CAST_TO_RAW("+bind(val)+")")
			case gridEditType(col.TypeName) == "text" && postgres:
				guards = append(guards, "pg_catalog.convert_to("+name+"::text,'UTF8') = pg_catalog.convert_to("+bind(val)+"::text,'UTF8')")
			case gridEditType(col.TypeName) == "text":
				arg := bind(val)
				left, right := "CONVERT(nvarchar(max), "+name+")", "CONVERT(nvarchar(max), "+arg+")"
				guards = append(guards, "CONVERT(varbinary(max), "+left+") = CONVERT(varbinary(max), "+right+")",
					"DATALENGTH("+left+") = DATALENGTH("+right+")")
			default:
				guards = append(guards, name+" = "+bind(val))
			}
			return nil
		}
		for _, i := range rows[row] {
			col := edit.columns[i]
			val, err := gridBindValue(col, edit.changes[gridEditCell{row, i}], oracle)
			if err != nil {
				return nil, err
			}
			setters = append(setters, sqlident.QuoteIdent(dialect, col.Name)+" = "+bind(val))
		}
		for _, i := range edit.keys {
			if err := guard(i); err != nil {
				return nil, err
			}
		}
		for _, i := range rows[row] {
			if err := guard(i); err != nil {
				return nil, err
			}
		}
		if oracle {
			guards = append(guards, "EXISTS (SELECT 1 FROM ALL_OBJECTS WHERE OWNER = "+bind(edit.object.Schema)+" AND OBJECT_NAME = "+bind(edit.object.Relation)+" AND OBJECT_TYPE = 'TABLE' AND OBJECT_ID = "+bind(int64(edit.object.OID))+")")
		} else if postgres {
			guards = append(guards, "pg_catalog.to_regclass("+bind(table)+") = "+bind(edit.object.OID)+"::oid")
		} else {
			guards = append(guards, "OBJECT_ID("+bind(table)+", 'U') = "+bind(int64(edit.object.OID)))
		}
		stmt.SQL = "UPDATE " + table + " SET " + strings.Join(setters, ", ")
		if !oracle && !postgres {
			stmt.SQL += " OUTPUT 1 INTO @ops_grid_rows"
		}
		stmt.SQL += " WHERE " + strings.Join(guards, " AND ")
		if !oracle && !postgres {
			stmt.SQL = "DECLARE @ops_grid_rows TABLE (matched bit); " + stmt.SQL +
				"; SELECT COUNT_BIG(*) AS OpsToolCheckedRows FROM @ops_grid_rows;"
		}
		updates = append(updates, stmt)
	}
	return updates, nil
}

func (d *nativeWindow) commitGridEdit(s *session) {
	d.commitGridEditConfirmed(s, func(message string) bool {
		return d.confirmAction("提交结果修改", message, "提交")
	})
}

func (d *nativeWindow) commitGridEditConfirmed(s *session, confirm func(string) bool) {
	d.finishGridCellInput(true)
	if s == nil || s.gridEdit == nil {
		return
	}
	edit := s.gridEdit
	if s.result != edit.result || s.running || edit.committing || len(edit.changes) == 0 || len(edit.allowed) == 0 {
		return
	}
	target, ok := d.liveSQLTarget(s)
	if !ok || target.ReadOnly || target != edit.target {
		d.setToast("执行目标或写权限已改变，请重新查询")
		return
	}
	updates, err := edit.statements()
	if err != nil {
		d.setToast(err.Error())
		return
	}
	revision := edit.revision
	if !confirm(fmt.Sprintf("目标：%s / %s.%s\n提交 %d 行修改？", target.Database, edit.object.Schema, edit.object.Relation, len(updates))) {
		return
	}
	current, currentOK := d.liveSQLTarget(s)
	if d.closed || d.app.currentSession() != s || s.result != edit.result || s.gridEdit != edit || !currentOK || target != current || edit.committing || s.running || edit.revision != revision {
		return
	}
	live := d.live
	backend, ok := live.adapterFor(target.Driver).(gridUpdateBackend)
	if !ok {
		return
	}
	edit.committing = true
	identity := edit.credentials
	d.invalidate()
	go func() {
		start := time.Now()
		ctx, cancel := context.WithTimeout(live.ctx, 20*time.Second)
		defer cancel()
		secrets, err := live.creds.Resolve(ctx, target.CredentialRef)
		if err == nil && gridCredentialDigest(secrets) != identity {
			err = core.NewError(core.ErrPermission, "sql.grid-update", "连接凭据已变更，请重新查询", nil)
		}
		if err == nil {
			err = backend.CommitGridUpdates(ctx, target, secrets, updates)
		}
		state, msg := core.RunSucceeded, "结果修改已提交"
		if err != nil {
			state, msg = core.RunFailed, "结果修改未确认成功，请重新查询核对"
		}
		var auditErr error
		if live.records != nil {
			_, auditErr = live.records.RecordOnce(audit.Record{Module: audit.ModuleSQL, Action: "grid-update", RefID: fmt.Sprintf("grid-%d-%d", s.id, start.UnixNano()),
				SessionID: core.SessionID(strconv.Itoa(s.id)), AssetID: target.AssetID, Environment: target.Environment,
				State: string(state), Message: msg, Counts: map[string]int64{"plannedRows": int64(len(updates))},
				Target: audit.DescribeTarget("", target.Host, target.Port, target.Database), Source: audit.SourceLocal, StartedAt: start, FinishedAt: time.Now(), Duration: time.Since(start)})
		}
		d.postToUI(func() {
			if s.gridEdit != edit || s.result != edit.result {
				return
			}
			edit.committing = false
			if err != nil {
				// 事务提交错误可能已经落盘，禁用再次提交，要求重新查询核对。
				edit.allowed = nil
				edit.notice = msg
				if core.IsKind(err, core.ErrPermission) {
					edit.notice = "当前连接没有更新权限，或凭据已变更，请重新查询"
				} else if core.IsKind(err, core.ErrTimeout) || ctx.Err() == context.DeadlineExceeded {
					edit.notice = "提交等待超时，请重新查询核对结果"
				}
				if typed, ok := err.(*core.Error); ok && typed.Op == "sql.grid-update" {
					edit.notice = typed.Message
				}
				d.setToast(edit.notice)
			} else {
				s.gridEdit = nil
				d.memoryDropped(sqlDropSize(s.result), false)
				releaseResultSetRefs(s.result)
				s.result = nil
				if current, ok := d.liveSQLTarget(s); ok && current == target && slices.Contains(d.app.sessions, s) {
					d.beginSQLHistory(s, edit.selectSQL.Query)
					d.submitLiveQuery(s, edit.selectSQL.Query)
					if s.runID != "" {
						s.gridEdit = &gridEditState{selectSQL: edit.selectSQL, target: target, runID: s.runID, expectedOID: edit.object.OID, changes: make(map[gridEditCell]gridEditValue)}
					}
				}
				d.setToast(fmt.Sprintf("已提交 %d 行修改", len(updates)))
			}
			if auditErr != nil {
				d.setToast(msg + "，本地审计记录失败")
			}
			d.invalidate()
		})
	}()
}
