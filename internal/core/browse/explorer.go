package browse

import (
	"context"
	"strconv"

	"opstool/internal/core"
)

type ExplorerKind string

const (
	ExplorerDatabase   ExplorerKind = "database"
	ExplorerSchema     ExplorerKind = "schema"
	ExplorerTable      ExplorerKind = "table"
	ExplorerView       ExplorerKind = "view"
	ExplorerFunction   ExplorerKind = "function"
	ExplorerProcedure  ExplorerKind = "procedure"
	ExplorerTrigger    ExplorerKind = "trigger"
	ExplorerSequence   ExplorerKind = "sequence"
	ExplorerSynonym    ExplorerKind = "synonym"
	ExplorerColumn     ExplorerKind = "column"
	ExplorerIndex      ExplorerKind = "index"
	ExplorerConstraint ExplorerKind = "constraint"
	ExplorerPartition  ExplorerKind = "partition"
	ExplorerSearch     ExplorerKind = "search"
	ExplorerDefinition ExplorerKind = "definition"
)

// ExplorerEntry carries the full scope of a row even when it comes from a search.
type ExplorerEntry struct {
	Kind                           ExplorerKind
	Database, Schema, Name, Parent string
	OID                            uint32
	ParentOID                      uint32
	ParentSchema, TriggerStatus    string
	Ordinal                        uint32
	RelationKind                   ObjectKind
	Signature, Detail, Comment     string
}

func (e ExplorerEntry) NameIfRelation() string {
	switch e.Kind {
	case ExplorerTable, ExplorerView, ExplorerPartition:
		return e.Name
	}
	return ""
}

func (e ExplorerEntry) Key(asset core.AssetID) string {
	return identityKey("explorer", string(asset), string(e.Kind), e.Database, e.Schema, e.Name, e.Parent, strconv.FormatUint(uint64(e.OID), 10))
}

// CatalogKey 跨对象树、搜索和补全复用；旧 Key 继续作为树节点兼容键。
func (e ExplorerEntry) CatalogKey(asset core.AssetID) string {
	parent, parentOID, objectID := "", uint32(0), e.OID
	switch e.Kind {
	case ExplorerColumn, ExplorerTrigger, ExplorerIndex, ExplorerConstraint, ExplorerPartition:
		parent, parentOID = e.Parent, e.ParentOID
	}
	if e.Kind == ExplorerColumn {
		objectID = e.Ordinal
	}
	return identityKey("catalog", string(asset), string(e.Kind), e.Database, e.Schema, e.Name, parent,
		strconv.FormatUint(uint64(parentOID), 10), strconv.FormatUint(uint64(objectID), 10))
}

type ExplorerRequest struct {
	Kind       ExplorerKind
	Parent     ExplorerEntry
	Search     string
	Descending bool
}

type ExplorerCatalogReader interface {
	Explore(context.Context, core.Target, core.Secrets, ExplorerRequest, core.Paging) ([]ExplorerEntry, core.Paging, error)
}
