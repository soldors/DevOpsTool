package main

import (
	"fmt"
	"strings"
	"time"

	"opstool/internal/core/schemacmp"
	"opstool/internal/core/sqlident"
)

var schemaCompareAspectLabels = map[string]string{
	schemacmp.SideScope:       "范围",
	schemacmp.SideRelation:    "关系",
	schemacmp.SideColumns:     "列",
	schemacmp.SidePrimaryKey:  "主键",
	schemacmp.SideUniqueKeys:  "唯一键",
	schemacmp.SideForeignKeys: "外键",
	schemacmp.SideChecks:      "检查约束",
	schemacmp.SideIndexes:     "索引",
}

var schemaCompareAspectOrder = []string{
	schemacmp.SideColumns,
	schemacmp.SidePrimaryKey,
	schemacmp.SideUniqueKeys,
	schemacmp.SideForeignKeys,
	schemacmp.SideChecks,
	schemacmp.SideIndexes,
	schemacmp.SideRelation,
}

func schemaCompareKindLabel(kind schemacmp.ChangeKind) string {
	switch kind {
	case schemacmp.ChangeAdded:
		return "缺失（仅目标有）"
	case schemacmp.ChangeRemoved:
		return "新增（仅源有）"
	case schemacmp.ChangeModified:
		return "有差异"
	case schemacmp.ChangeIndeterminate:
		return "不确定"
	}
	return string(kind)
}

func schemaCompareAspectLabel(aspect string) string {
	if label, ok := schemaCompareAspectLabels[aspect]; ok {
		return label
	}
	return aspect
}

func schemaCompareRelationName(diff *schemacmp.Diff, rd schemacmp.RelationDiff) string {
	name := rd.Name
	if rd.LeftName != "" {
		name = rd.LeftName
	} else if rd.RightName != "" {
		name = rd.RightName
	}
	schema := ""
	if diff != nil {
		schema = diff.Left.Schema
		if schema == "" {
			schema = diff.Right.Schema
		}
	}
	if schema == "" {
		return name
	}
	return schema + "." + name
}

func schemaCompareMDValue(v string) string {
	v = strings.ReplaceAll(v, "|", "\\|")
	v = strings.ReplaceAll(v, "\r\n", "<br>")
	v = strings.ReplaceAll(v, "\n", "<br>")
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

func schemaCompareMDCell(v string) string {
	return strings.ReplaceAll(schemaCompareMDValue(v), "`", "\\`")
}

func schemaCompareEvidenceLine(cv schemacmp.Coverage) string {
	line := cv.Aspect + " · " + string(cv.Status)
	if cv.Reason != "" {
		line += " · " + cv.Reason
	}
	if cv.Total > 0 || cv.Visible > 0 {
		line += fmt.Sprintf("（可见 %d / 共 %d）", cv.Visible, cv.Total)
	}
	return line
}

// renderSchemaCompareMarkdown 生成可直接复制的结构比对 Markdown 报告。
func renderSchemaCompareMarkdown(diff *schemacmp.Diff) string {
	if diff == nil {
		return "# 数据库结构比对报告\n\n（尚无比对结果）\n"
	}
	var b strings.Builder
	b.WriteString("# 数据库结构比对报告\n\n")
	fmt.Fprintf(&b, "- 源（左）：%s / %s · %s · %d 个关系\n", diff.Left.Database, diff.Left.Schema, diff.Left.Driver, diff.Left.Relations)
	fmt.Fprintf(&b, "- 目标（右）：%s / %s · %s · %d 个关系\n", diff.Right.Database, diff.Right.Schema, diff.Right.Driver, diff.Right.Relations)
	fmt.Fprintf(&b, "- 范围可比：%t\n\n", diff.ScopeComparable)
	fmt.Fprintf(&b, "摘要：新增 %d · 缺失 %d · 有差异 %d · 不确定 %d · 相同 %d\n\n",
		diff.Summary.Removed, diff.Summary.Added, diff.Summary.Modified, diff.Summary.Indeterminate, diff.Summary.Unchanged)
	b.WriteString("| 类别 | 数量 |\n|---|---:|\n")
	fmt.Fprintf(&b, "| 新增（仅源有） | %d |\n", diff.Summary.Removed)
	fmt.Fprintf(&b, "| 缺失（仅目标有） | %d |\n", diff.Summary.Added)
	fmt.Fprintf(&b, "| 有差异 | %d |\n", diff.Summary.Modified)
	fmt.Fprintf(&b, "| 不确定 | %d |\n", diff.Summary.Indeterminate)
	fmt.Fprintf(&b, "| 相同 | %d |\n", diff.Summary.Unchanged)
	fmt.Fprintf(&b, "| 可证明差异条目 | %d |\n", diff.Summary.ProvenChanges)
	fmt.Fprintf(&b, "| 未证实条目 | %d |\n\n", diff.Summary.UnprovenItems)

	if len(diff.ScopeChanges) > 0 {
		b.WriteString("## 范围提示\n\n")
		for _, ch := range diff.ScopeChanges {
			fmt.Fprintf(&b, "- `%s · %s`：源 %s → 目标 %s", ch.Aspect, ch.Field, schemaCompareMDCell(ch.Left), schemaCompareMDCell(ch.Right))
			if ch.Note != "" {
				b.WriteString(" — " + ch.Note)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if len(diff.Relations) == 0 {
		b.WriteString("未发现结构差异。\n")
		return b.String()
	}
	b.WriteString("## 差异明细\n\n")
	for idx, rd := range diff.Relations {
		fmt.Fprintf(&b, "### %d. [%s] %s\n\n", idx+1, schemaCompareKindLabel(rd.Kind), schemaCompareMDValue(schemaCompareRelationName(diff, rd)))
		if rd.Kind == schemacmp.ChangeIndeterminate {
			b.WriteString("> **不确定**：此关系无法判定，不代表没有差异。\n")
		}
		for _, reason := range rd.Reasons {
			fmt.Fprintf(&b, "- 原因：%s\n", reason)
		}
		for _, ev := range rd.Evidence {
			fmt.Fprintf(&b, "- 证据：%s\n", schemaCompareEvidenceLine(ev))
		}
		if len(rd.Changes) == 0 {
			b.WriteString("\n")
			continue
		}
		seen := make(map[string]bool)
		aspects := make([]string, 0)
		for _, ch := range rd.Changes {
			if !seen[ch.Aspect] {
				seen[ch.Aspect] = true
				aspects = append(aspects, ch.Aspect)
			}
		}
		ordered := make([]string, 0, len(aspects))
		for _, a := range schemaCompareAspectOrder {
			if seen[a] {
				ordered = append(ordered, a)
				delete(seen, a)
			}
		}
		for _, a := range aspects {
			if seen[a] {
				ordered = append(ordered, a)
			}
		}
		for _, aspect := range ordered {
			fmt.Fprintf(&b, "\n#### %s（%s）\n\n", schemaCompareAspectLabel(aspect), aspect)
			b.WriteString("| 目标 · 字段 | 源（左） | 目标（右） | 说明 |\n|---|---|---|---|\n")
			for _, ch := range rd.Changes {
				if ch.Aspect != aspect {
					continue
				}
				flag := ""
				if !ch.Proven {
					flag = "（未证实）"
				}
				fmt.Fprintf(&b, "| %s · %s%s | %s | %s | %s |\n",
					schemaCompareMDCell(ch.Target), schemaCompareMDCell(ch.Field), flag,
					schemaCompareMDCell(ch.Left), schemaCompareMDCell(ch.Right), schemaCompareMDCell(ch.Note))
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func schemaCompareFindRelation(snap *schemacmp.Snapshot, name string) (schemacmp.Relation, bool) {
	if snap == nil {
		return schemacmp.Relation{}, false
	}
	for _, rel := range snap.Relations {
		if rel.Name == name {
			return rel, true
		}
	}
	for _, rel := range snap.Relations {
		if strings.EqualFold(rel.Name, name) {
			return rel, true
		}
	}
	return schemacmp.Relation{}, false
}

func schemaCompareFindColumn(rel schemacmp.Relation, name string) (schemacmp.Column, bool) {
	for _, col := range rel.Columns {
		if col.Name == name {
			return col, true
		}
	}
	for _, col := range rel.Columns {
		if strings.EqualFold(col.Name, name) {
			return col, true
		}
	}
	return schemacmp.Column{}, false
}

func schemaCompareColumnDef(dialect string, col schemacmp.Column) string {
	quote := func(s string) string { return sqlident.QuoteIdent(dialect, s) }
	line := quote(col.Name)
	if col.Computed != "" {
		line += " AS " + col.Computed
		if strings.EqualFold(col.Generated, "computed persisted") {
			line += " PERSISTED"
		}
		return line
	}
	line += " " + col.DataType
	if dialect == sqlident.Postgres {
		if col.Identity != "" {
			line += " " + col.Identity
		}
	} else if col.Collation != "" {
		line += " COLLATE " + col.Collation
	}
	if col.Identity != "" && dialect != sqlident.Postgres {
		line += " " + col.Identity
	}
	if col.Nullable {
		line += " NULL"
	} else {
		line += " NOT NULL"
	}
	if col.DefaultRaw != "" {
		line += " DEFAULT " + col.DefaultRaw
	}
	return line
}

func renderPostgresCreateTableDraft(rel schemacmp.Relation) string {
	const dialect = sqlident.Postgres
	q := sqlident.QuoteQualified(dialect, rel.Schema, rel.Name)
	if len(rel.Columns) == 0 {
		return fmt.Sprintf("-- [需人工复核] 新增表 %s 的列定义不可见，未生成 CREATE TABLE\n", q)
	}
	defs := make([]string, 0, len(rel.Columns)+2)
	for _, col := range rel.Columns {
		defs = append(defs, schemaCompareColumnDef(dialect, col))
	}
	if rel.PrimaryKey != nil {
		cols := make([]string, 0, len(rel.PrimaryKey.Columns))
		for _, kc := range rel.PrimaryKey.Columns {
			if kc.Name != "" {
				cols = append(cols, sqlident.QuoteIdent(dialect, kc.Name))
			}
		}
		if len(cols) > 0 {
			defs = append(defs, "CONSTRAINT "+sqlident.QuoteIdent(dialect, rel.PrimaryKey.Name)+" PRIMARY KEY ("+strings.Join(cols, ", ")+")")
		}
	}
	return "CREATE TABLE " + q + " (\n    " + strings.Join(defs, ",\n    ") + "\n);"
}

func schemaCompareDDLWarning(dialect string, leftSnap, rightSnap *schemacmp.Snapshot) string {
	var b strings.Builder
	b.WriteString("-- ============================================================\n")
	b.WriteString("-- OpsTool 结构同步 DDL 草稿（未执行）\n")
	b.WriteString("-- 请人工复核后分步执行；DROP/改类型等高风险变更默认以注释形式呈现\n")
	b.WriteString("-- 警告：禁止盲跑。执行前请先备份，并逐条确认。\n")
	if leftSnap != nil {
		fmt.Fprintf(&b, "-- 源（基准）：%s / %s（%s · %s）\n", leftSnap.Source.Database, leftSnap.Scope.Schema, leftSnap.Source.Driver, leftSnap.Source.EngineVersion)
		if !leftSnap.CapturedAt.IsZero() {
			fmt.Fprintf(&b, "-- 源快照时间：%s\n", leftSnap.CapturedAt.UTC().Format(time.RFC3339))
		}
	}
	if rightSnap != nil {
		fmt.Fprintf(&b, "-- 目标（待对齐）：%s / %s（%s · %s）\n", rightSnap.Source.Database, rightSnap.Scope.Schema, rightSnap.Source.Driver, rightSnap.Source.EngineVersion)
		if !rightSnap.CapturedAt.IsZero() {
			fmt.Fprintf(&b, "-- 目标快照时间：%s\n", rightSnap.CapturedAt.UTC().Format(time.RFC3339))
		}
	}
	fmt.Fprintf(&b, "-- 方言：%s\n", dialect)
	b.WriteString("-- ============================================================\n\n")
	return b.String()
}

func schemaCompareCommentChange(dialect, q string, ch schemacmp.Change) string {
	var b strings.Builder
	val := func(v string) string {
		if v == "" {
			return "—"
		}
		return v
	}
	switch {
	case ch.Aspect == schemacmp.SideColumns && ch.Field == "type":
		fmt.Fprintf(&b, "-- [需人工复核] 列类型变更（高风险）：%s · 源 %s → 目标 %s\n", ch.Target, val(ch.Left), val(ch.Right))
		if dialect == sqlident.Postgres {
			fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s TYPE %s;\n", q, sqlident.QuoteIdent(dialect, ch.Target), ch.Right)
		} else {
			fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s %s;\n", q, sqlident.QuoteIdent(dialect, ch.Target), ch.Right)
		}
	case ch.Aspect == schemacmp.SideColumns && ch.Field == "nullable":
		fmt.Fprintf(&b, "-- [需人工复核] 列可空性变更（高风险）：%s · 源 %s → 目标 %s\n", ch.Target, val(ch.Left), val(ch.Right))
		if dialect == sqlident.Postgres {
			if strings.EqualFold(ch.Right, "true") {
				fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s DROP NOT NULL;\n", q, sqlident.QuoteIdent(dialect, ch.Target))
			} else {
				fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s SET NOT NULL;\n", q, sqlident.QuoteIdent(dialect, ch.Target))
			}
		} else {
			fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s %s;\n", q, sqlident.QuoteIdent(dialect, ch.Target), val(ch.Right))
		}
	case ch.Aspect == schemacmp.SideColumns && (ch.Field == "default" || ch.Field == "defaultText" || ch.Field == "defaultKind"):
		fmt.Fprintf(&b, "-- [需人工复核] 列默认值变更：%s · 源 %s → 目标 %s\n", ch.Target, val(ch.Left), val(ch.Right))
		if ch.Right == "" {
			fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s DROP DEFAULT;\n", q, sqlident.QuoteIdent(dialect, ch.Target))
		} else {
			fmt.Fprintf(&b, "-- ALTER TABLE %s ALTER COLUMN %s SET DEFAULT %s;\n", q, sqlident.QuoteIdent(dialect, ch.Target), ch.Right)
		}
	case ch.Aspect == schemacmp.SideColumns && ch.Field == "presence" && ch.Left == "" && ch.Right != "":
		fmt.Fprintf(&b, "-- [需人工复核] 目标存在而源缺失的列（删除列高风险）：%s\n", ch.Target)
		fmt.Fprintf(&b, "-- ALTER TABLE %s DROP COLUMN %s;\n", q, sqlident.QuoteIdent(dialect, ch.Target))
	case ch.Aspect == schemacmp.SideColumns && ch.Field == "presence" && ch.Left != "" && ch.Right == "":
		// 正常新增列由调用方生成可执行 ALTER；这里兜底只给注释。
		fmt.Fprintf(&b, "-- [需人工复核] 列缺失：%s · 源 %s → 目标 %s\n", ch.Target, val(ch.Left), val(ch.Right))
	default:
		fmt.Fprintf(&b, "-- [需人工复核] %s · %s · %s：源 %s → 目标 %s", schemaCompareAspectLabel(ch.Aspect), ch.Target, ch.Field, val(ch.Left), val(ch.Right))
		if ch.Note != "" {
			b.WriteString("（" + ch.Note + "）")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// renderSchemaSyncDDLDraft 生成只读复核用的同步 DDL 草稿。
// 仅「目标缺失的表」与「已有表新增列」生成可执行语句；其余高风险差异一律是注释。
func renderSchemaSyncDDLDraft(dialect string, leftSnap, rightSnap *schemacmp.Snapshot, diff *schemacmp.Diff) string {
	d := sqlident.Normalize(dialect)
	if d == "" && leftSnap != nil {
		d = sqlident.Normalize(string(leftSnap.Source.Driver))
	}
	if d != sqlident.MSSQL && d != sqlident.Postgres {
		d = sqlident.MSSQL
	}
	var b strings.Builder
	b.WriteString(schemaCompareDDLWarning(d, leftSnap, rightSnap))
	if diff == nil {
		b.WriteString("-- 无结构比对结果。\n")
		return b.String()
	}
	for _, rd := range diff.Relations {
		name := schemaCompareRelationName(diff, rd)
		switch rd.Kind {
		case schemacmp.ChangeAdded, schemacmp.ChangeRemoved:
			// 注意：schemacmp 的 ChangeAdded 是「右侧（目标）新增」，
			// ChangeRemoved 是「左侧（源）有而目标没有」。按快照里的实际
			// 存在性判定 DDL，不依赖枚举名称的表面方向。
			leftName := firstNonEmpty(rd.LeftName, rd.Name)
			rightName := firstNonEmpty(rd.RightName, rd.Name)
			leftRel, leftOK := schemaCompareFindRelation(leftSnap, leftName)
			rightRel, rightOK := schemaCompareFindRelation(rightSnap, rightName)
			if leftOK && !rightOK {
				if d == sqlident.MSSQL {
					text, fks, err := renderMSSQLTableStructure(leftRel)
					if err != nil {
						fmt.Fprintf(&b, "-- [需人工复核] 新增表 %s 无法生成：%s\n\n", name, err.Error())
						continue
					}
					b.WriteString(text)
					b.WriteString("\n")
					for _, fk := range fks {
						b.WriteString(fk)
						b.WriteString("\n")
					}
					b.WriteString("\n")
				} else {
					b.WriteString(renderPostgresCreateTableDraft(leftRel))
					b.WriteString("\n\n")
				}
				continue
			}
			if !leftOK && rightOK {
				q := sqlident.QuoteQualified(d, rightRel.Schema, rightRel.Name)
				fmt.Fprintf(&b, "-- [需人工复核] 目标多余表（删除表高风险）：%s\n", name)
				fmt.Fprintf(&b, "-- 如确认不再需要，请先备份：DROP TABLE %s;\n\n", q)
				continue
			}
			fmt.Fprintf(&b, "-- [需人工复核] 表增删差异 %s：缺少一侧快照定义，未生成 DDL\n\n", name)
		case schemacmp.ChangeIndeterminate:
			fmt.Fprintf(&b, "-- [不确定] %s：无法判定，不生成 DDL\n", name)
			for _, reason := range rd.Reasons {
				fmt.Fprintf(&b, "-- 原因：%s\n", reason)
			}
			for _, ev := range rd.Evidence {
				fmt.Fprintf(&b, "-- 证据：%s\n", schemaCompareEvidenceLine(ev))
			}
			b.WriteString("\n")
		case schemacmp.ChangeModified:
			relName := rd.LeftName
			if relName == "" {
				relName = rd.Name
			}
			rel, _ := schemaCompareFindRelation(leftSnap, relName)
			q := sqlident.QuoteQualified(d, rel.Schema, rel.Name)
			if rel.Schema == "" {
				q = sqlident.QuoteQualified(d, diff.Left.Schema, relName)
			}
			for _, ch := range rd.Changes {
				if ch.Aspect == schemacmp.SideColumns && ch.Field == "presence" && ch.Proven && ch.Left != "" && ch.Right == "" {
					col, ok := schemaCompareFindColumn(rel, ch.Target)
					if ok {
						fmt.Fprintf(&b, "ALTER TABLE %s ADD %s;\n", q, schemaCompareColumnDef(d, col))
						continue
					}
				}
				b.WriteString(schemaCompareCommentChange(d, q, ch))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}
