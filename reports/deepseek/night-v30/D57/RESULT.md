# D57 · 长宽表资源压力 · RESULT

Status: PASS

Evidence: INJECT|checks/D57-resource.log

## 结论

- 长宽表资源压力（`paint_grid_windows.go visibleRowOrder` + `gdiObjectCount`，本线所有权）：10k 样本 × 10 轮排序 + 切页：可见顺序 10000 稳定、**耗时基线 ~144ms**、**GDI base=30→after=30（无增长）**（`TestN30LongWideResource`）。
- 结论：10k 连续重排/切标签顺序稳定、GDI 无泄漏、耗时可接受——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成 10k 行。

## 已验（INJECT，`checks/D57-resource.log`）

- 10k×10 排序顺序稳定、GDI 30→30、elapsed 记录。

## 参考（R03 宽表性能/资源）

- 参考 R03 宽表重排/资源；采纳：顺序稳定、GDI 无增长。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30LongWideResource' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_longwide_resource_windows_test.go`（1 用例）。
