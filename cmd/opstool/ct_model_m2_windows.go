package main

// ct_model_m2_windows.go · 新建表设计器 M2：索引/外键/触发器/预设/复制字段的模型操作。

import (
	"fmt"
	"strings"

	"opstool/internal/core/sqlident"
)

// ctColumnNames 返回当前字段名（引用选择器用）。
func (dr *ctDraft) ctColumnNames() []string {
	out := make([]string, 0, len(dr.Fields))
	for _, f := range dr.Fields {
		if strings.TrimSpace(f.Name) != "" {
			out = append(out, f.Name)
		}
	}
	return out
}

// ctUniqueName 生成不与已有名称冲突的名称。
func ctUniqueName(taken map[string]bool, base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "item"
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if !taken[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

// ctAddIndex 追加一个索引（名称默认 ix_<table>），返回下标。
func (dr *ctDraft) ctAddIndex() int {
	taken := map[string]bool{}
	for _, idx := range dr.Indexes {
		taken[strings.ToLower(idx.Name)] = true
	}
	base := "ix_" + firstNonEmptyStr(dr.TableName, "table")
	dr.Indexes = append(dr.Indexes, ctIndex{Name: ctUniqueName(taken, base)})
	return len(dr.Indexes) - 1
}

// ctAddForeignKey 追加一个外键（名称默认 fk_<table>）。
func (dr *ctDraft) ctAddForeignKey() int {
	taken := map[string]bool{}
	for _, fk := range dr.FKs {
		taken[strings.ToLower(fk.Name)] = true
	}
	base := "fk_" + firstNonEmptyStr(dr.TableName, "table")
	dr.FKs = append(dr.FKs, ctForeignKey{Name: ctUniqueName(taken, base),
		OnDelete: "NO ACTION", OnUpdate: "NO ACTION"})
	return len(dr.FKs) - 1
}

// ctAddTrigger 追加一个触发器草稿（默认 AFTER INSERT）。
func (dr *ctDraft) ctAddTrigger() int {
	taken := map[string]bool{}
	for _, tr := range dr.Triggers {
		taken[strings.ToLower(tr.Name)] = true
	}
	base := ctTriggerDraft(dr.Target.Dialect, dr)
	base.Name = ctUniqueName(taken, base.Name)
	dr.Triggers = append(dr.Triggers, base)
	return len(dr.Triggers) - 1
}

// ctSetIndexColumns 设置索引列（顺序即索引顺序）。
func (dr *ctDraft) ctSetIndexColumns(index int, cols []string) {
	if index < 0 || index >= len(dr.Indexes) {
		return
	}
	dr.Indexes[index].Columns = append([]string(nil), cols...)
}

// ctSetFKLocalColumns 设置外键本地列，并按列数对齐引用列。
func (dr *ctDraft) ctSetFKLocalColumns(index int, cols []string) {
	if index < 0 || index >= len(dr.FKs) {
		return
	}
	dr.FKs[index].Columns = append([]string(nil), cols...)
	ref := dr.FKs[index].RefColumns
	for len(ref) < len(cols) {
		ref = append(ref, "")
	}
	dr.FKs[index].RefColumns = ref[:len(cols)]
}

// ctSetFKRefColumns 设置外键引用列。
func (dr *ctDraft) ctSetFKRefColumns(index int, cols []string) {
	if index < 0 || index >= len(dr.FKs) {
		return
	}
	dr.FKs[index].RefColumns = append([]string(nil), cols...)
}

// ctRenameFieldRefs 字段改名时同步更新索引列与外键本地列。
func (dr *ctDraft) ctRenameFieldRefs(oldName, newName string) {
	if strings.TrimSpace(oldName) == "" || strings.TrimSpace(newName) == "" ||
		strings.EqualFold(oldName, newName) {
		return
	}
	for i := range dr.Indexes {
		for j, c := range dr.Indexes[i].Columns {
			if strings.EqualFold(c, oldName) {
				dr.Indexes[i].Columns[j] = newName
			}
		}
	}
	for i := range dr.FKs {
		for j, c := range dr.FKs[i].Columns {
			if strings.EqualFold(c, oldName) {
				dr.FKs[i].Columns[j] = newName
			}
		}
	}
}

// ctRenameField 改名并同步所有引用。
func (dr *ctDraft) ctRenameField(index int, newName string) {
	if index < 0 || index >= len(dr.Fields) {
		return
	}
	old := dr.Fields[index].Name
	dr.Fields[index].Name = newName
	dr.ctRenameFieldRefs(old, newName)
}

// ctCopyFieldDefs 追加一组字段定义（只复制定义，不带主键顺序与标识列）。
func (dr *ctDraft) ctCopyFieldDefs(fields []ctField) []int {
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		f.Name = dr.ctUniqueFieldName(f.Name)
		f.PKOrder = 0
		f.Identity = false
		out = append(out, dr.ctAddField(f))
	}
	return out
}

// ctPreset 是一组可插入的预设字段。
type ctPreset struct {
	Name   string
	Fields []ctField
}

// ctPresetsFor 返回按方言生成的预设字段组。
func ctPresetsFor(dialect string) []ctPreset {
	now := "CURRENT_TIMESTAMP"
	idType, idLen := "BIGINT", ""
	strType, strLen := "VARCHAR", "200"
	tsType := "TIMESTAMP"
	switch ctDialectKey(dialect) {
	case sqlident.MSSQL:
		now, idType, strType, strLen, tsType = "SYSUTCDATETIME()", "BIGINT", "NVARCHAR", "200", "DATETIME2"
	case sqlident.MySQL:
		now, idType, strType, strLen, tsType = "CURRENT_TIMESTAMP", "BIGINT", "VARCHAR", "200", "DATETIME"
	case sqlident.Oracle:
		now, idType, idLen, strType, strLen, tsType = "SYSTIMESTAMP", "NUMBER", "19", "VARCHAR2", "200", "TIMESTAMP"
	}
	return []ctPreset{
		{Name: "主键 id", Fields: []ctField{{Name: "id", Type: idType, Length: idLen, PKOrder: 1}}},
		{Name: "审计列", Fields: []ctField{
			{Name: "created_at", Type: tsType, Default: now},
			{Name: "updated_at", Type: tsType, Default: now},
			{Name: "created_by", Type: strType, Length: strLen, Nullable: true},
			{Name: "updated_by", Type: strType, Length: strLen, Nullable: true},
		}},
		{Name: "软删除", Fields: []ctField{
			{Name: "is_deleted", Type: "SMALLINT", Length: "1", Default: "0"},
			{Name: "deleted_at", Type: tsType, Nullable: true},
		}},
		{Name: "通用业务列", Fields: []ctField{
			{Name: "name", Type: strType, Length: strLen},
			{Name: "code", Type: strType, Length: strLen + "0", Nullable: true},
			{Name: "remark", Type: strType, Length: "500", Nullable: true},
			{Name: "sort_order", Type: "INT", Default: "0"},
		}},
	}
}

// ctInsertPreset 插入预设组，返回新增字段下标。
func (dr *ctDraft) ctInsertPreset(p ctPreset) []int { return dr.ctCopyFieldDefs(p.Fields) }

// ctFieldByRef 按引用名查找字段（大小写不敏感）。
func (dr *ctDraft) ctFieldByRef(name string) *ctField { return dr.ctFieldByName(name) }

// ctCycleAction 在外键动作列表里循环取值。
func ctCycleAction(cur string) string {
	for i, a := range ctFKActions {
		if strings.EqualFold(a, cur) {
			return ctFKActions[(i+1)%len(ctFKActions)]
		}
	}
	return ctFKActions[0]
}

// ctCycleTiming 在触发器时间点里循环取值。
func ctCycleTiming(cur string) string {
	for i, t := range ctTriggerTimings {
		if strings.EqualFold(t, cur) {
			return ctTriggerTimings[(i+1)%len(ctTriggerTimings)]
		}
	}
	return ctTriggerTimings[0]
}
