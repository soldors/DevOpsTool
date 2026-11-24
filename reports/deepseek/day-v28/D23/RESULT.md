# D23 · 宽表绘制与内存开销 · RESULT

Status: PASS

Evidence: INJECT|checks/D23-perf.log

## 结论

- **宽表(20 列 × 2000 行)热点纯函数分配基线**（`result_cell/paint_grid` 显示层，本线所有权）：
  - `visibleRowOrder`（排序/筛选可见顺序）≈ **3 allocs/op**（不随总行数爆炸，远 < 2000）。
  - `rowOriginal`（复制/详情原值）≈ **2 allocs/op**（线性于列数）。
  - `cellText`（格绘制）≈ **0 allocs/op**（纯读）。
  - `buildExportSnapshot` ≈ **4 allocs/op**。
- 结论：宽表显示/复制/导出热点分配低且不随数据量爆炸；**未发现稳定复现需优化的持续热点**，故仅记录基线、不改界面层（避免无据优化）。空白悬停零重绘/句柄回落由 D13 paintprobe（200 空白移动 delta=0、GDI 104→103）覆盖。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成 20×2000 宽表。

## 已验（INJECT，`checks/D23-perf.log`）

- allocs/op 基线：visibleRowOrder=3、rowOriginal=2、cellText=0、buildExportSnapshot=4。

## 口径

- `testing.AllocsPerRun` 测纯函数分配；无爆炸阈值（记录项）。绘制红绘/悬停/句柄由 D13 paintprobe 实测（00 悬停 0 重绘、GDI 无增长）。

## 参考（R03 宽表性能）

- 参考宽表可见索引/行绘制；采纳：纯读 cellText 零分配、可见顺序低分配；无持续热点不优化。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD23WideAllocs' -v   # 0，PASS（基线记录）
go run ./cmd/opstool -render gdi -paintprobe         # D13：200 悬停 0 重绘，GDI 104→103
```

## 源码改动（本线所有权）

- 无产品源码改动（无热点需优化）。新增 `cmd/opstool/ui_v28_sql_perf_windows_test.go`（1 用例）。
