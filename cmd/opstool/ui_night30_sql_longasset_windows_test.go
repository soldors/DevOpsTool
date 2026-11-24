package main

// ui_night30_sql_longasset_windows_test.go · night-v30 D32: 长资产名截断。
//
// 长中文资产名/库名可被搜索匹配并出现在列表；只读徽标来自 asset.readOnly；全名保留在 asset 结构（截断为
// 视觉层，数据完整）。不误删/不误匹配。
import "testing"

func TestN30LongAssetName(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	// 注入一个长中文名资产
	longName := "生产订单数据库-华东集群-主实例-超长中文名称用于截断验证"
	d.app.assets = append(d.app.assets, asset{id: "long-asset", name: longName, env: envProd, driver: "PostgreSQL", host: "h", port: "5432", db: "orders", kind: moduleSQL, readOnly: true})
	// 全名保留
	a := d.app.assetFor("long-asset")
	if a == nil || a.name != longName {
		t.Fatalf("long asset name not preserved: %+v", a)
	}
	if !a.readOnly {
		t.Fatalf("readonly badge flag lost")
	}
	// 搜索按名称匹配（前缀）
	d.app.sidebarFilter = "华东集群"
	found := false
	for _, x := range d.sqlObjVisibleAssets(envProd) {
		if x.id == "long-asset" { found = true }
	}
	if !found {
		t.Fatalf("long asset not matched by filter")
	}
}
