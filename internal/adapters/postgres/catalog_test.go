package postgres

import (
	"testing"

	"opstool/internal/core"
)

func TestQuoteIdentifier(t *testing.T) {
	cases := []struct{ in, want string }{
		{"public", `"public"`},
		{`a"b`, `"a""b"`},
		{"中文表", `"中文表"`},
		{"a.b", `"a.b"`},
		{"with space", `"with space"`},
		{`""`, `""""""`},
	}
	for _, c := range cases {
		if got := QuoteIdentifier(c.in); got != c.want {
			t.Fatalf("QuoteIdentifier(%q) = %s, want %s", c.in, got, c.want)
		}
	}
	if got := QuoteQualified("public", `服务"器`); got != `"public"."服务""器"` {
		t.Fatalf("限定名错误: %s", got)
	}
}

func TestRelationKindMapping(t *testing.T) {
	for kind, want := range map[string]core.RelationKind{
		"r": core.RelationTable, "p": core.RelationTable,
		"v": core.RelationView, "m": core.RelationView,
	} {
		if got := relationKind(kind); got != want {
			t.Fatalf("relkind %s 应为 %s: %s", kind, want, got)
		}
	}
}

func TestPageDefaults(t *testing.T) {
	limit, offset := pageOf(core.Paging{})
	if limit != defaultCatalogPage || offset != 0 {
		t.Fatalf("默认分页错误: %d/%d", limit, offset)
	}
	limit, offset = pageOf(core.Paging{Limit: 5, Offset: -3})
	if limit != 5 || offset != 0 {
		t.Fatalf("负偏移应归零: %d/%d", limit, offset)
	}
	limit, offset = pageOf(core.Paging{Limit: maxCatalogPage + 1})
	if limit != maxCatalogPage || offset != 0 {
		t.Fatalf("最大页长应夹紧: %d/%d", limit, offset)
	}
}
