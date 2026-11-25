# D3654 修前/修后对照（目录读取中禁止弹层）
- 修前：`catalog-up` 不检查 `s.catalog.id`，读取中按“上一层”会把父层出栈，导致在途响应落到错误层
  （测试断言 `busy parent refresh mutated parents: 0`）。
- 修后：`live_catalog_windows.go` 的 `catalog-up` 增加 `if s.catalog.id != "" { return }`；
  `TestV33CatalogParentRefresh` 通过（读取中 parents 保持 1）。
- 修前复现：`go test ./cmd/opstool -run TestV33CatalogParentRefresh`（未打补丁时代码路径触发上述断言失败）。
