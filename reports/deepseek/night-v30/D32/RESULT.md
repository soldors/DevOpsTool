# D32 · 长资产名截断 · RESULT

Status: PASS

Evidence: INJECT|checks/D32-longasset.log

## 结论

- 长资产名（`app_windows.go asset` + `ui_v6_sql_objactions_windows.go sqlObjVisibleAssets`，本线所有权验证）：
  - 超长中文名/库名在资产结构中**全名完整保留**（截断仅视觉层）（`TestN30LongAssetName`）。
  - **只读徽标**来自 `asset.readOnly`（true 保留）。
  - **搜索匹配**：按名称前缀「华东集群」可匹配到长名资产、出现在可见列表。
- 结论：长名/库名/只读徽标数据完整、搜索可用，宽度分区/省略为视觉层；无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D32-longasset.log`）

- 全名保留、只读标识、搜索匹配。

## 参考（R01 资产树/徽标）

- 参考 R01 资产名/只读徽标；采纳：全名保留、视觉省略、搜索匹配。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30LongAssetName' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_longasset_windows_test.go`（1 用例）。
