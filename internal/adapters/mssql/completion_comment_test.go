package mssql

import (
	"strings"
	"testing"

	"opstool/internal/core/browse"
)

func TestCompletionColumnsReadsExtendedPropertyComment(t *testing.T) {
	query, _, err := completionQuery("demo", browse.CompletionRequest{List: browse.CompletionColumns, Schema: "dbo", Table: "biz_visit_info"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "sys.extended_properties") || !strings.Contains(query, "MS_Description") {
		t.Fatalf("列补全查询未读取 MS_Description: %s", query)
	}
}
