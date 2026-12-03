package sqltext

import "testing"

func TestMySQLAndOracleCompletionIdentifiers(t *testing.T) {
	mysqlSQL := "SELECT * FROM `shop`.`ord"
	site, ok := CompletionAtDialect(mysqlSQL, len(mysqlSQL), DialectMySQL)
	if !ok || site.Prefix != "ord" || len(site.Qualifiers) != 1 || site.Qualifiers[0] != "shop" {
		t.Fatalf("mysql site=%+v ok=%v", site, ok)
	}
	oracleSQL := `SELECT * FROM "SCOTT"."EMP`
	site, ok = CompletionAtDialect(oracleSQL, len(oracleSQL), DialectOracle)
	if !ok || site.Prefix != "EMP" || len(site.Qualifiers) != 1 || site.Qualifiers[0] != "SCOTT" {
		t.Fatalf("oracle site=%+v ok=%v", site, ok)
	}
}
