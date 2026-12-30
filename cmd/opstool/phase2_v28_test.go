package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core/browse"
)

func TestV28CatalogSQLVariants(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	for _, driver := range []string{"SQL Server", "PostgreSQL", "MySQL", "Oracle"} {
		assetID := "phase2-" + driver
		d.app.assets = append(d.app.assets, asset{id: assetID, name: driver, driver: driver, db: "db"})
		n := &explorerNode{id: "n", asset: assetID, entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "db"}}
		for _, kind := range []string{"server-status", "process-list", "tablespace", "dependencies"} {
			if sql := d.catalogSQL(n, kind); sql == "" {
				t.Fatalf("%s/%s 缺少目录查询", driver, kind)
			}
		}
	}
}

func TestV28XLSXWriter(t *testing.T) {
	res := &resultSnapshot{columns: []column{{key: "a", label: "列A"}, {key: "b", label: "列B"}}}
	res.rows = []cellRow{{"a": "v1", "b": "v2"}, {"a": "值<&", "b": "3"}}
	view := defaultView()
	path := filepath.Join(t.TempDir(), "out.xlsx")
	if err := writeSimpleXLSX(path, res, view); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	want := map[string]bool{"xl/worksheets/sheet1.xml": false, "xl/workbook.xml": false, "[Content_Types].xml": false}
	for _, f := range zr.File {
		if _, ok := want[f.Name]; ok {
			want[f.Name] = true
		}
	}
	for name, ok := range want {
		if !ok {
			t.Fatalf("xlsx 缺少 %s", name)
		}
	}
}

func TestV28Phase2MenuItemsEnabled(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	root := &explorerNode{id: explorerRootID("pg1"), asset: "pg1", label: "1"}
	s.explorer.nodes[root.id] = root
	items := d.explorerMenuItems(s, root)
	for _, it := range items {
		if it.kind == "run-sql-file" && it.disabled {
			t.Fatal("运行 SQL 文件不应禁用")
		}
	}
	_ = os.Remove("nothing")
}
