package main

import (
	"fmt"
	"strings"

	"opstool/internal/core/schemacmp"
	"opstool/internal/core/sqlident"
)

func renderMSSQLTableStructure(rel schemacmp.Relation) (string, []string, error) {
	if !rel.Readable || len(rel.Columns) == 0 {
		return "", nil, fmt.Errorf("表的列定义不完整")
	}
	const dialect = sqlident.MSSQL
	quote := func(s string) string { return sqlident.QuoteIdent(dialect, s) }
	q := sqlident.QuoteQualified(dialect, rel.Schema, rel.Name)
	var definitions, after, foreignKeys []string
	deferredConstraint := func(name, clause, state string) string {
		validation := " WITH CHECK"
		disabled := strings.Contains(state, "DISABLED")
		if disabled || strings.Contains(state, "NOT TRUSTED") {
			validation = " WITH NOCHECK"
		}
		statement := "ALTER TABLE " + q + validation + " ADD CONSTRAINT " + quote(name) + " " + clause + ";"
		if disabled {
			statement += "\nALTER TABLE " + q + " NOCHECK CONSTRAINT " + quote(name) + ";"
		}
		return statement
	}
	for _, cov := range rel.Coverage {
		if cov.Aspect == schemacmp.AspectExpressions && !cov.Status.Observable() {
			return "", nil, fmt.Errorf("定义文字不完整：%s", cov.Reason)
		}
	}
	for _, c := range rel.Columns {
		if c.StorageState == "expression-truncated" || (c.Generated != "" && c.Computed == "") {
			return "", nil, fmt.Errorf("列 %s 的表达式不完整", c.Name)
		}
		line := quote(c.Name)
		if c.Computed != "" {
			line += " AS " + c.Computed
			if c.Generated == "computed persisted" {
				line += " PERSISTED"
			}
		} else {
			line += " " + c.DataType
			if c.Collation != "" {
				for _, r := range c.Collation {
					if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
						return "", nil, fmt.Errorf("列 %s 的排序规则无法写入", c.Name)
					}
				}
				line += " COLLATE " + c.Collation
			}
			if c.Identity != "" {
				line += " " + c.Identity
			}
			if c.Nullable {
				line += " NULL"
			} else {
				line += " NOT NULL"
			}
			if c.DefaultRaw != "" {
				line += " DEFAULT " + c.DefaultRaw
			}
		}
		definitions = append(definitions, line)
	}
	keyColumns := func(cols []schemacmp.KeyColumn, ordered bool) string {
		names := make([]string, 0, len(cols))
		for _, col := range cols {
			if col.Included {
				continue
			}
			name := quote(col.Name)
			if ordered && col.Descending {
				name += " DESC"
			}
			names = append(names, name)
		}
		return strings.Join(names, ", ")
	}
	constraintNames := make(map[string]bool)
	addKey := func(key schemacmp.Key, kind string) {
		mode := ""
		cols := key.Columns
		for _, index := range rel.Indexes {
			if index.Name == key.Name && (index.Method == "CLUSTERED" || index.Method == "NONCLUSTERED") {
				mode = " " + index.Method
				if len(index.Columns) > 0 {
					cols = index.Columns
				}
				break
			}
		}
		definitions = append(definitions, "CONSTRAINT "+quote(key.Name)+" "+kind+mode+" ("+keyColumns(cols, true)+")")
		constraintNames[key.Name] = true
	}
	if rel.PrimaryKey != nil {
		addKey(*rel.PrimaryKey, "PRIMARY KEY")
	}
	for _, k := range rel.UniqueKeys {
		addKey(k, "UNIQUE")
	}
	for _, c := range rel.Checks {
		if c.Expr == "" {
			return "", nil, fmt.Errorf("CHECK %s 的表达式不可见", c.Name)
		}
		check := "CHECK"
		if strings.Contains(c.Enforced, "NOT FOR REPLICATION") {
			check += " NOT FOR REPLICATION"
		}
		check += " (" + c.Expr + ")"
		if strings.Contains(c.Enforced, "DISABLED") || strings.Contains(c.Enforced, "NOT TRUSTED") {
			after = append(after, deferredConstraint(c.Name, check, c.Enforced))
		} else {
			definitions = append(definitions, "CONSTRAINT "+quote(c.Name)+" "+check)
		}
	}
	for _, i := range rel.Indexes {
		if constraintNames[i.Name] || i.Primary {
			continue
		}
		for _, coverage := range i.Coverage {
			if !coverage.Status.Observable() {
				return "", nil, fmt.Errorf("索引 %s 的定义不完整：%s", i.Name, coverage.Reason)
			}
		}
		if i.Method != "CLUSTERED" && i.Method != "NONCLUSTERED" {
			return "", nil, fmt.Errorf("索引 %s 使用尚未支持的类型 %s", i.Name, i.Method)
		}
		cols := keyColumns(i.Columns, true)
		if cols == "" {
			return "", nil, fmt.Errorf("索引 %s 缺少键列", i.Name)
		}
		unique := ""
		if i.Unique {
			unique = "UNIQUE "
		}
		sql := "CREATE " + unique + i.Method + " INDEX " + quote(i.Name) + " ON " + q + " (" + cols + ")"
		var included []string
		for _, c := range i.Columns {
			if c.Included {
				included = append(included, quote(c.Name))
			}
		}
		if len(included) > 0 {
			sql += " INCLUDE (" + strings.Join(included, ", ") + ")"
		}
		if i.Predicate != "" {
			sql += " WHERE " + i.Predicate
		}
		after = append(after, sql+";")
	}
	for _, f := range rel.ForeignKeys {
		if f.RefSchema == "" || f.RefTable == "" || len(f.Columns) == 0 || len(f.Columns) != len(f.RefColumns) {
			return "", nil, fmt.Errorf("外键 %s 的引用目标不可见", f.Name)
		}
		refs := make([]string, len(f.RefColumns))
		for j, name := range f.RefColumns {
			refs[j] = quote(name)
		}
		sql := "FOREIGN KEY (" + keyColumns(f.Columns, false) + ") REFERENCES " +
			sqlident.QuoteQualified(dialect, f.RefSchema, f.RefTable) + " (" + strings.Join(refs, ", ") + ")"
		if f.OnDelete != "" {
			sql += " ON DELETE " + f.OnDelete
		}
		if f.OnUpdate != "" {
			sql += " ON UPDATE " + f.OnUpdate
		}
		if strings.Contains(f.Enforced, "NOT FOR REPLICATION") {
			sql += " NOT FOR REPLICATION"
		}
		foreignKeys = append(foreignKeys, deferredConstraint(f.Name, sql, f.Enforced))
	}
	text := "CREATE TABLE " + q + " (\n    " + strings.Join(definitions, ",\n    ") + "\n);"
	if len(after) > 0 {
		text += "\n" + strings.Join(after, "\n")
	}
	return text, foreignKeys, nil
}
