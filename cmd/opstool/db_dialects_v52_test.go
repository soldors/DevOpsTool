package main

import (
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func browseEntryForTest(db, schema, name string) browse.ExplorerEntry {
	return browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: db, Schema: schema, Name: name, RelationKind: browse.ObjectTable}
}

func TestConnectionDriverOptionsAndPortLinking(t *testing.T) {
	c := newConnDialog()
	connSelectDriver(c, "MySQL")
	if c.port != "3306" || connDefaultPort(c.driver) != "3306" || connDefaultDatabase("MySQL") != "" {
		t.Fatalf("mysql defaults=%+v", c)
	}
	connSelectDriver(c, "Oracle")
	if c.port != "1521" || connDatabaseLabel(c) != "服务名" ||
		!strings.Contains(connDatabasePlaceholder(c), "Service Name") {
		t.Fatalf("oracle defaults=%+v", c)
	}
	c.oracleMode = "sid"
	if connDatabaseLabel(c) != "实例名" || !strings.Contains(connDatabasePlaceholder(c), "SID") {
		t.Fatalf("oracle sid label=%q", connDatabaseLabel(c))
	}
	c.port = "1544"
	connSelectDriver(c, "PostgreSQL")
	if c.port != "1544" {
		t.Fatalf("manual port changed: %s", c.port)
	}
	fields := connFields(c)
	var hasMode, hasRole bool
	for _, f := range fields {
		if f.key == "oracleMode" {
			hasMode = true
		}
		if f.key == "oracleRole" {
			hasRole = true
		}
	}
	if hasMode || hasRole {
		t.Fatal("oracle fields leaked into postgres")
	}
}

func TestOracleConnectionDialogHeightGrows(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	c := newConnDialog()
	c.live = true
	s.assetID = ""
	d.conn = c
	pg := d.px(connDialogHeight(c))
	connSelectDriver(c, "Oracle")
	oracle := d.px(connDialogHeight(c))
	if oracle <= pg {
		t.Fatalf("oracle height=%d pg=%d", oracle, pg)
	}
	if len(connFields(c)) <= len(connFields(&connDialogState{live: true, driver: "PostgreSQL"})) {
		t.Fatal("oracle fields not added")
	}
}

func TestExplorerTemplatesForMySQLAndOracle(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.assets = []asset{{id: "my", name: "my", driver: "MySQL", db: "shop"}}
	s.assetID = "my"
	entry := browseEntryForTest("shop", "", "orders")
	if got := d.explorerSQLTemplateFor("my", entry, "open"); !strings.Contains(got, "`shop`.`orders`") ||
		!strings.Contains(got, "LIMIT 100") {
		t.Fatalf("mysql template=%q", got)
	}
	if driver := d.explorerDriver("my"); driver != core.DriverMySQL {
		t.Fatalf("mysql driver=%s", driver)
	}
	d.app.assets = []asset{{id: "ora", name: "ora", driver: "Oracle", db: "ORCL"}}
	s.assetID = "ora"
	entry = browseEntryForTest("ORCL", "SCOTT", "EMP")
	if got := d.explorerSQLTemplateFor("ora", entry, "open"); !strings.Contains(got, `"SCOTT"."EMP"`) ||
		!strings.Contains(got, "ROWNUM <= 100") {
		t.Fatalf("oracle template=%q", got)
	}
}
