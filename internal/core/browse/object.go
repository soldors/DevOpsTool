package browse

import (
	"context"
	"strconv"
	"strings"

	"opstool/internal/core"
)

type ObjectKind string

const (
	ObjectTable            ObjectKind = "table"
	ObjectView             ObjectKind = "view"
	ObjectMaterializedView ObjectKind = "materialized-view"
	ObjectForeignTable     ObjectKind = "foreign-table"
	ObjectPartitionedTable ObjectKind = "partitioned-table"
)

type ObjectRef struct {
	AssetID  core.AssetID `json:"assetId"`
	Driver   core.Driver  `json:"driver"`
	Database string       `json:"database"`
	Schema   string       `json:"schema"`
	Relation string       `json:"relation"`
	Kind     ObjectKind   `json:"kind"`
	OID      uint32       `json:"oid,omitempty"`
}

func (r ObjectRef) Key() string {
	if r.OID != 0 {
		return identityKey("object", string(r.AssetID), string(r.Driver), r.Database, r.Schema, r.Relation, string(r.Kind), strconv.FormatUint(uint64(r.OID), 10))
	}
	return identityKey("object", string(r.AssetID), string(r.Driver), r.Database, r.Schema, r.Relation, string(r.Kind))
}

func (r ObjectRef) Validate() *core.Error {
	switch {
	case r.AssetID == "":
		return core.NewError(core.ErrInvalid, "browse.columns", "对象缺少资产标识", nil)
	case r.Driver == "":
		return core.NewError(core.ErrInvalid, "browse.columns", "对象缺少驱动标识", nil)
	case r.Database == "" || r.Schema == "" || r.Relation == "":
		return core.NewError(core.ErrInvalid, "browse.columns", "对象引用不完整", nil)
	case strings.IndexByte(r.Database, 0) >= 0 || strings.IndexByte(r.Schema, 0) >= 0 || strings.IndexByte(r.Relation, 0) >= 0:
		return core.NewError(core.ErrInvalid, "browse.columns", "对象名称包含非法字符", nil)
	}
	switch r.Kind {
	case ObjectTable, ObjectView, ObjectMaterializedView, ObjectForeignTable, ObjectPartitionedTable:
		return nil
	default:
		return core.NewError(core.ErrInvalid, "browse.columns", "对象类型不支持列预览", nil)
	}
}

type ColumnDetail struct {
	core.ColumnInfo
	Object       ObjectRef `json:"object"`
	RawTypeName  string    `json:"rawTypeName"`
	BaseTypeName string    `json:"baseTypeName"`
	TypeOID      uint32    `json:"typeOid"`
	BaseTypeOID  uint32    `json:"baseTypeOid"`
	TypeModifier int32     `json:"typeModifier"`
	TypeCategory string    `json:"typeCategory"`
	Generated    bool      `json:"generated"`
	PrimaryKey   bool      `json:"primaryKey,omitempty"`
}

func (c ColumnDetail) Key() string {
	return identityKey("column", c.Object.Key(), strconv.Itoa(c.Position), c.Name)
}

type ColumnPage struct {
	BrowseID   core.BrowseID  `json:"browseId,omitempty"`
	SessionID  core.SessionID `json:"sessionId,omitempty"`
	Generation uint64         `json:"generation,omitempty"`
	Target     core.Target    `json:"target"`
	Object     ObjectRef      `json:"object"`
	Columns    []ColumnDetail `json:"columns,omitempty"`
	Page       core.Paging    `json:"page"`
}

type ColumnCatalogReader interface {
	ColumnsForRef(context.Context, core.Target, core.Secrets, ObjectRef, core.Paging) (ColumnPage, error)
}
