package main

import (
	"strings"
	"testing"

	"opstool/internal/core/sqlident"
)

func TestV27MaintenanceSQL(t *testing.T) {
	// 特殊表名：数字开头/连字符/中文。
	table := "2023年明细1"
	if got := sqlident.TruncateSQL(sqlident.MSSQL, "dbo", table); got != "TRUNCATE TABLE [dbo].[2023年明细1];" {
		t.Fatalf("truncate=%q", got)
	}
	if got := sqlident.DropSQL(sqlident.MSSQL, "table", "dbo", table); got != "DROP TABLE [dbo].[2023年明细1];" {
		t.Fatalf("drop=%q", got)
	}
	rename := sqlident.RenameSQL(sqlident.MSSQL, "dbo", table, "新表")
	if !strings.Contains(rename, "sp_rename") || !strings.Contains(rename, "N'dbo.2023年明细1'") {
		t.Fatalf("rename=%q", rename)
	}
	pg := sqlident.RenameSQL(sqlident.Postgres, "public", "t", "t2")
	if !strings.Contains(pg, `ALTER TABLE "public"."t" RENAME TO "t2";`) {
		t.Fatalf("pg rename=%q", pg)
	}
	clone := sqlident.CloneTableSQL(sqlident.MSSQL, "dbo", table, "bak1", true)
	if len(clone) != 1 || !strings.Contains(clone[0], "SELECT * INTO [dbo].[bak1] FROM [dbo].[2023年明细1];") {
		t.Fatalf("clone=%q", clone)
	}
	cloneNoData := sqlident.CloneTableSQL(sqlident.Postgres, "public", "t", "t_bak", false)
	if !strings.Contains(cloneNoData[0], "INCLUDING ALL") {
		t.Fatalf("pg clone=%q", cloneNoData)
	}
	mysqlClone := sqlident.CloneTableSQL(sqlident.MySQL, "db", "t", "t_bak", true)
	if len(mysqlClone) != 2 || !strings.Contains(mysqlClone[1], "INSERT INTO") {
		t.Fatalf("mysql clone=%q", mysqlClone)
	}
	// 单引号转义（MSSQL 重命名）。
	esc := sqlident.RenameSQL(sqlident.MSSQL, "d'bo", "t'1", "t'2")
	if !strings.Contains(esc, "N'd''bo.t''1'") {
		t.Fatalf("escape=%q", esc)
	}
	if got := sqlident.CreateDatabaseSQL(sqlident.MSSQL, "库'名"); got != "CREATE DATABASE [库'名];" {
		t.Fatalf("create db=%q", got)
	}
}

func TestV27StrongNameMatch(t *testing.T) {
	if strongNameMatches("2023年明细1", "2023年明细1") != true {
		t.Fatal("完全匹配应解锁")
	}
	if strongNameMatches("2023年明细", "2023年明细1") || strongNameMatches("", "t") {
		t.Fatal("不匹配不应解锁")
	}
}
