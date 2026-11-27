package sqltext

import (
	"strings"
	"testing"
)

func TestValidateReadOnlySelectAndCTE(t *testing.T) {
	ok := []string{
		"SELECT * FROM biz_visit_info",
		"select top 100 * from [dbo].[x];",
		"WITH t AS (SELECT 1 AS a) SELECT * FROM t",
		"SELECT '--not comment', '/*x*/' FROM t",
		"-- comment\nSELECT 1",
		"/* multi\nline */ SELECT 1",
		"SELECT 1;",
		"SELECT 1\nGO\n",
		"VALUES (1)",
	}
	for _, sql := range ok {
		if err := ValidateReadOnly(sql); err != nil {
			t.Fatalf("应允许 %q: %v", sql, err)
		}
	}
	bad := []string{
		"UPDATE t SET a=1",
		"delete from t",
		"INSERT INTO t VALUES (1)",
		"MERGE t USING s ON 1=1 WHEN MATCHED THEN DELETE",
		"DROP TABLE t",
		"EXEC sp_who",
		"SELECT * INTO newtable FROM t",
		"WITH t AS (SELECT 1) DELETE FROM t",
		"SELECT 1; SELECT 2",
		"TRUNCATE TABLE t",
		"GRANT SELECT ON t TO u",
	}
	for _, sql := range bad {
		err := ValidateReadOnly(sql)
		if err == nil {
			t.Fatalf("应拒绝 %q", sql)
		}
		if !strings.Contains(err.Error(), "只读保护") {
			t.Fatalf("错误信息缺少只读保护: %v", err)
		}
	}
}

func TestStripSQLNoiseRemovesCommentsAndStrings(t *testing.T) {
	code := StripSQLNoise("SELECT 'UPDATE' FROM t -- DELETE\n/* DROP */ WHERE a=1")
	upper := strings.ToUpper(code)
	for _, kw := range []string{"UPDATE", "DELETE", "DROP"} {
		if strings.Contains(upper, kw) {
			t.Fatalf("噪声未清除: %q -> %q", kw, code)
		}
	}
}
