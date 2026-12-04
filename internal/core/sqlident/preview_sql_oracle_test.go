package sqlident

// preview_sql_oracle_test.go · 预览 SQL 的四方言契约与 Oracle 11g 兼容性回归。
//
// 背景：Oracle 12c 才引入的分页子句在 11g 上会抛 ORA-00933，
// 现场大量 Oracle 11g，因此预览必须使用 ROWNUM 包裹写法。

import (
	"strings"
	"testing"
)

func TestPreviewSQLDialectContract(t *testing.T) {
	cases := []struct {
		dialect, schema, name string
		limit                 int
		want                  string
	}{
		{
			"postgres", "public", "biz_visit_info", 100,
			`SELECT * FROM "public"."biz_visit_info" LIMIT 100;`,
		},
		{
			"mysql", "demo", "orders", 100,
			"SELECT * FROM `demo`.`orders` LIMIT 100;",
		},
		{
			"mssql", "dbo", "orders", 100,
			"SELECT TOP (100) * FROM [dbo].[orders];",
		},
		{
			// Oracle：精确匹配 11g 兼容写法。
			"oracle", "SCHEMA", "TABLE", 100,
			`SELECT * FROM (SELECT * FROM "SCHEMA"."TABLE") WHERE ROWNUM <= 100`,
		},
		{
			// 无 Schema：单层限定，同样 ROWNUM 包裹。
			"oracle", "", "TABLE", 100,
			`SELECT * FROM (SELECT * FROM "TABLE") WHERE ROWNUM <= 100`,
		},
	}
	for _, tc := range cases {
		got := PreviewSQL(tc.dialect, tc.schema, tc.name, tc.limit)
		if got != tc.want {
			t.Fatalf("%s preview=%q want %q", tc.dialect, got, tc.want)
		}
		// Oracle 12c+ 专属分页子句在 11g 上会 ORA-00933，绝不能出现。
		if up := strings.ToUpper(got); strings.Contains(up, "FETCH FIRST") || strings.Contains(up, "OFFSET ") {
			t.Fatalf("%s preview uses 12c-only paging: %q", tc.dialect, got)
		}
	}
}

// Oracle 分支不得出现 LIMIT / FETCH / 末尾分号（go-ora 直接下发分号会 ORA-00911）。
func TestPreviewSQLOracleIsElevenGCompatible(t *testing.T) {
	for _, limit := range []int{1, 100, 1000} {
		sql := PreviewSQL("oracle", "IcsHis6", "biz_visit_info", limit)
		up := strings.ToUpper(sql)
		if strings.Contains(up, "FETCH FIRST") {
			t.Fatalf("limit=%d still uses FETCH FIRST: %q", limit, sql)
		}
		if strings.Contains(up, "LIMIT ") {
			t.Fatalf("limit=%d uses LIMIT (invalid on Oracle): %q", limit, sql)
		}
		if strings.HasSuffix(strings.TrimSpace(sql), ";") {
			t.Fatalf("limit=%d must not end with ';' (ORA-00911 risk): %q", limit, sql)
		}
		if !strings.Contains(up, "ROWNUM <= ") {
			t.Fatalf("limit=%d missing ROWNUM guard: %q", limit, sql)
		}
		if !strings.Contains(sql, `"ICS"`[:1]) { // 至少是双引号标识符风格
			t.Fatalf("limit=%d identifier not quoted: %q", limit, sql)
		}
		if !strings.Contains(sql, `"IcsHis6"."biz_visit_info"`) {
			t.Fatalf("limit=%d qualified identifier wrong: %q", limit, sql)
		}
	}
}

// 标识符内的双引号必须转义为两个双引号。
func TestPreviewSQLOracleEscapesQuotes(t *testing.T) {
	sql := PreviewSQL("oracle", `we"ird`, `tab"le`, 100)
	if !strings.Contains(sql, `"we""ird"."tab""le"`) {
		t.Fatalf("oracle escaping broken: %q", sql)
	}
	if strings.Count(sql, `"`)%2 != 0 {
		t.Fatalf("unbalanced quotes: %q", sql)
	}
}

// limit <= 0 回退为 100。
func TestPreviewSQLNonPositiveLimitDefaultsTo100(t *testing.T) {
	for _, limit := range []int{0, -1, -100} {
		if sql := PreviewSQL("oracle", "S", "T", limit); !strings.Contains(sql, "ROWNUM <= 100") {
			t.Fatalf("oracle limit=%d should default to 100: %q", limit, sql)
		}
		if sql := PreviewSQL("postgres", "s", "t", limit); !strings.Contains(sql, "LIMIT 100") {
			t.Fatalf("pg limit=%d should default to 100: %q", limit, sql)
		}
		if sql := PreviewSQL("mssql", "s", "t", limit); !strings.Contains(sql, "TOP (100)") {
			t.Fatalf("mssql limit=%d should default to 100: %q", limit, sql)
		}
		if sql := PreviewSQL("mysql", "s", "t", limit); !strings.Contains(sql, "LIMIT 100") {
			t.Fatalf("mysql limit=%d should default to 100: %q", limit, sql)
		}
	}
}
