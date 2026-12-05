package browse

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"

	"opstool/internal/core"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

// ObjectAction identifies a catalog object and a specific maintenance operation.
// Definition is accepted only for replacement of the verified object.
type ObjectAction struct {
	Verb, Name, Column, ColumnType string
	Entry                          ExplorerEntry
	Definition, Original           string
	WithData                       bool
}

type ObjectActionRunner interface {
	RunObjectAction(context.Context, core.Target, core.Secrets, ObjectAction) (*core.ResultSnapshot, error)
}

func (a ObjectAction) CheckTarget(t core.Target) error {
	if t.ReadOnly {
		return core.NewError(core.ErrPermission, "explorer.write", "当前连接只读", nil)
	}
	e := a.Entry
	if e.Database == "" || e.Database != t.Database || e.Schema == "" || e.Name == "" {
		return core.NewError(core.ErrInvalid, "explorer.write", "无法确认对象所属库和架构，请刷新后重试", nil)
	}
	return nil
}

func ValidObjectName(dialect, name string) bool {
	if strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\x00\r\n") {
		return false
	}
	switch dialect {
	case sqlident.Postgres:
		return len(name) <= 63
	case sqlident.MSSQL:
		return len(utf16.Encode([]rune(name))) <= 128
	case sqlident.Oracle:
		return len(name) <= 128
	default:
		return len([]rune(name)) <= 64
	}
}

// Only type declarations from this allowlist are accepted by the column dialog.
var columnType = regexp.MustCompile(`(?i)^(?:(?:smallint|integer|int|bigint|date|float|real|bit|bool|boolean|text|nvarchar|varchar|varchar2|char|nchar|nvarchar2|numeric|decimal|number|timESTAMP|datetime2|varbinary|binary)(?:\((?:[0-9]{1,4}|max)(?:\s*,\s*[0-9]{1,4})?\))?)$`)

// ObjectStatements builds the operation using only identifiers verified by the
// adapter and a definition obtained from the same catalog object.
func ObjectStatements(dialect string, a ObjectAction, catalogDefinition string) ([]string, error) {
	e := a.Entry
	q := sqlident.QuoteQualified(dialect, e.Schema, e.Name)
	qi := func(name string) string { return sqlident.QuoteIdent(dialect, name) }
	target := sqlident.QuoteQualified(dialect, e.Schema, a.Name)
	parent := sqlident.QuoteQualified(dialect, e.ParentSchema, e.Parent)
	kind := strings.ToUpper(string(e.Kind))
	if e.Kind == ExplorerView && e.RelationKind == ObjectMaterializedView {
		kind = "MATERIALIZED VIEW"
	}
	if e.RelationKind == ObjectForeignTable {
		kind = "FOREIGN TABLE"
	}
	if (a.Verb == "clone" || a.Verb == "rename" || a.Verb == "rename-column") && !ValidObjectName(dialect, a.Name) {
		return nil, core.NewError(core.ErrInvalid, "explorer.write", "新名称无效", nil)
	}
	if a.Verb == "add-column" || a.Verb == "drop-column" || a.Verb == "rename-column" {
		if e.Kind != ExplorerTable || kind != "TABLE" || !ValidObjectName(dialect, a.Column) {
			return nil, core.NewError(core.ErrInvalid, "explorer.write", "列名或表类型不支持此操作", nil)
		}
	}
	var statement string
	switch a.Verb {
	case "clone":
		switch e.Kind {
		case ExplorerTable:
			if dialect == sqlident.MySQL && a.WithData {
				// CREATE TABLE LIKE + INSERT cannot be made atomic on MySQL.
				return []string{"CREATE TABLE " + target + " AS SELECT * FROM " + q}, nil
			}
			return sqlident.CloneTableSQL(dialect, e.Schema, e.Name, a.Name, a.WithData), nil
		case ExplorerFunction:
			definition, err := sqltext.ObjectReplacementSQL(catalogDefinition, catalogDefinition, dialect, kind, e.Schema, e.Name, a.Name, "", "", true)
			return []string{definition}, err
		}
	case "rename":
		if dialect == sqlident.MSSQL {
			statement = "EXEC sys.sp_rename @objname=N'" + sqlident.EscapeLiteral(q) + "', @newname=N'" + sqlident.EscapeLiteral(a.Name) + "', @objtype=N'OBJECT'"
		} else if dialect == sqlident.MySQL && (e.Kind == ExplorerTable || e.Kind == ExplorerView) {
			statement = "RENAME TABLE " + q + " TO " + target
		} else if dialect == sqlident.Oracle && (e.Kind == ExplorerTable || e.Kind == ExplorerView && kind == "VIEW") {
			// The Oracle adapter binds CURRENT_SCHEMA for the duration of the operation.
			statement = "RENAME " + qi(e.Name) + " TO " + qi(a.Name)
		} else if dialect == sqlident.Postgres && e.Kind == ExplorerFunction {
			statement = "ALTER FUNCTION " + q + "(" + e.Signature + ") RENAME TO " + qi(a.Name)
		} else if dialect == sqlident.Postgres && e.Kind == ExplorerTrigger && e.Parent != "" {
			statement = "ALTER TRIGGER " + qi(e.Name) + " ON " + parent + " RENAME TO " + qi(a.Name)
		} else if (e.Kind == ExplorerTable || e.Kind == ExplorerView) || dialect == sqlident.Oracle && e.Kind == ExplorerTrigger {
			statement = "ALTER " + kind + " " + q + " RENAME TO " + qi(a.Name)
		}
	case "drop":
		statement = "DROP " + kind + " " + q
		if dialect == sqlident.Postgres {
			switch e.Kind {
			case ExplorerFunction:
				statement += "(" + e.Signature + ")"
			case ExplorerTrigger:
				if e.Parent == "" {
					return nil, core.NewError(core.ErrInvalid, "explorer.write", "无法确认触发器所属关系", nil)
				}
				statement = "DROP TRIGGER " + qi(e.Name) + " ON " + parent
			}
		}
	case "truncate":
		if e.Kind == ExplorerTable && kind == "TABLE" {
			statement = sqlident.TruncateSQL(dialect, e.Schema, e.Name)
		}
	case "replace":
		if e.Kind == ExplorerView || e.Kind == ExplorerFunction || e.Kind == ExplorerTrigger {
			if a.Original == "" || strings.TrimSpace(a.Original) != strings.TrimSpace(catalogDefinition) {
				return nil, core.NewError(core.ErrState, "explorer.write", "数据库中的定义已变化，请重新读取后编辑", nil)
			}
			if kind != "MATERIALIZED VIEW" {
				definition, err := sqltext.ObjectReplacementSQL(catalogDefinition, a.Definition, dialect, kind, e.Schema, e.Name, e.Name, e.ParentSchema, e.Parent, false)
				return []string{definition}, err
			}
		}
	case "enable", "disable":
		if e.Kind == ExplorerTrigger {
			verb := strings.ToUpper(a.Verb)
			switch dialect {
			case sqlident.Postgres:
				if a.Verb == "enable" {
					switch e.TriggerStatus {
					case "仅复制模式启用", "R":
						verb += " REPLICA"
					case "始终启用", "A":
						verb += " ALWAYS"
					}
				}
				statement = "ALTER TABLE " + parent + " " + verb + " TRIGGER " + qi(e.Name)
			case sqlident.MSSQL:
				statement = verb + " TRIGGER " + q + " ON " + parent
			case sqlident.Oracle:
				statement = "ALTER TRIGGER " + q + " " + verb
			}
		}
	case "refresh":
		if kind == "MATERIALIZED VIEW" && dialect == sqlident.Postgres {
			statement = "REFRESH MATERIALIZED VIEW " + q
		} else if kind == "MATERIALIZED VIEW" && dialect == sqlident.Oracle {
			statement = "BEGIN DBMS_MVIEW.REFRESH('" + sqlident.EscapeLiteral(q) + "'); END;"
		} else if e.Kind == ExplorerView && dialect == sqlident.MSSQL {
			statement = "EXEC sys.sp_refreshview @viewname=N'" + sqlident.EscapeLiteral(q) + "'"
		}
	case "compile":
		if dialect == sqlident.Oracle && (kind == "VIEW" || kind == "FUNCTION" || kind == "TRIGGER") {
			statement = "ALTER " + kind + " " + q + " COMPILE"
		}
	case "add-column":
		if !columnType.MatchString(a.ColumnType) {
			return nil, core.NewError(core.ErrInvalid, "explorer.write", "请选择有效的列类型，支持整数、字符、日期与小数等内置类型", nil)
		}
		statement = "ALTER TABLE " + q + " ADD " + qi(a.Column) + " " + a.ColumnType + " NULL"
	case "rename-column":
		if dialect == sqlident.MSSQL {
			statement = "EXEC sys.sp_rename @objname=N'" + sqlident.EscapeLiteral(q+"."+qi(a.Column)) + "', @newname=N'" + sqlident.EscapeLiteral(a.Name) + "', @objtype=N'COLUMN'"
		} else {
			statement = "ALTER TABLE " + q + " RENAME COLUMN " + qi(a.Column) + " TO " + qi(a.Name)
		}
	case "drop-column":
		statement = "ALTER TABLE " + q + " DROP COLUMN " + qi(a.Column)
	}
	if statement == "" {
		return nil, core.NewError(core.ErrInvalid, "explorer.write", fmt.Sprintf("此对象不支持 %s 操作", a.Verb), nil)
	}
	return []string{statement}, nil
}
