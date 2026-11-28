package mssql

import (
	"strings"
	"testing"

	"opstool/internal/core/browse"
)

func TestCompletionColumnsCommentQueryShape(t *testing.T) {
	q, _, err := completionQueryWithComments("demo", browse.CompletionRequest{List: browse.CompletionColumns, Schema: "dbo", Table: "biz_visit_info"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sys.extended_properties", "MS_Description", "ep.class = 1", "ISNULL(CONVERT(nvarchar(4000), ep.value), N''"} {
		if !strings.Contains(q, want) {
			t.Fatalf("列补全查询缺少 %q:\n%s", want, q)
		}
	}
	base, _, err := completionQueryWithComments("demo", browse.CompletionRequest{List: browse.CompletionColumns, Schema: "dbo", Table: "biz_visit_info"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(base, "extended_properties") {
		t.Fatalf("降级查询仍包含扩展属性 JOIN:\n%s", base)
	}
	if !strings.Contains(base, "CAST(N'' AS nvarchar(4000))") {
		t.Fatalf("降级查询未保留空注释列:\n%s", base)
	}
}
