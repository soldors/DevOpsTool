# D1 · SQL 资源栏文字与徽标分区 · RESULT

Status: PASS

Evidence: INJECT|checks/D1-resbar-geometry-tests.log
Evidence: LOCAL|shots/D1-96-light.png
Evidence: LOCAL|shots/D1-96-dark.png
Evidence: SIM_DPI|shots/D1-120-light.png
Evidence: SIM_DPI|shots/D1-144-light.png
Evidence: LOCAL|shots/D1-96-compact.png

## 结论

- **复现并修复** SQL 资源栏（`paintSidebar` 连接行）**文字与徽标布局竞争**：旧实现文字区只 reserve 固定 `px(30)`，而「已绑定」徽标占 `px(46)`、「只读」占 `px(36)`（右对齐），长连接名/驱动库名被 `DT_END_ELLIPSIS` 省略后其右界仍**越过徽标左界 → 落入徽标区域重叠**。
  - **修前复现**：`TestD23ResBarOldLayoutReproducesOverlap` 旧几何在 96/120/144 × 常规/紧凑共 **6 组配置重叠**（修前失败）。
  - **修后成功**：`TestD23ResBarTextBadgeNoOverlap` 新几何在 96/120/144 × {360,240} 宽 × {已绑定,只读,无徽标} **全部 `textRight ≤ badgeLeft` 不重叠**（修后成功）；文字区宽度为正。
- **修复点**（`paint_sql_windows.go` `paintSidebar`，本线所有权）：按行动态计算 `badgeW`（已绑定 `px(46)+px(10)` / 只读 `px(36)+px(10)`），文字/副标题右界预留 `badgeW`；徽标右对齐到 `row.Right-px(8)-badgeW`；长名按可用宽度省略（复用 `drawNativeText` 的 `DT_END_ELLIPSIS`）；**完整资产名仍保留于 hit 标签**（`act2("browse", a.id, "")` 的 label = `a.name`）供详情/交互。
- **绘制与命中分别断言**：绘制几何（text/badge 矩形不重叠）由几何测试断言；命中区域 `row` 仍整行 `addFocus(browse)`（未缩小，长名命中不变）。浅/深、96/120/144、常规/紧凑截图归档，资源栏徽标与文字分区清晰。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；96 实机 + 120/144 forcedpi 模拟（SIM_DPI 单列）。

## 已验

- INJECT `checks/D1-resbar-geometry-tests.log`：`TestD23ResBarTextBadgeNoOverlap` PASS（3 DPI × 2 宽 × 3 徽标态不重叠）；`TestD23ResBarOldLayoutReproducesOverlap` PASS（旧布局 6 组重叠=修前失败复现）。
- LOCAL/SIM_DPI 截图：`D1-96-light`(1280×800)、`D1-96-dark`、`D1-120-light`(1100×700)、`D1-144-light`(1000×640)、`D1-96-compact`(1024×680)——`orders-prod / PostgreSQL·orders`+「已绑定」、`analytics-prod`+「只读」分区清晰。

## 修复前后证据（长中文样本）

- 修前：旧 reserve(30) 下长名（如「生产环境订单核心数据库主连接-华东区…」）省略后右界 > 徽标左界（6/… 配置重叠）。
- 修后：新几何文字右界 ≤ 徽标左界，长名在徽标左侧省略，徽标完整显示。

## 参考（DevTools R01）

- 参考 DevTools `internal/modules/sql_query/postgres.go`（对象树枚举/标识符）与 UI 规范对树项「名称+元数据+状态徽标」布局；采纳做法：**状态徽标右对齐 + 名称按可用宽度省略**，完整名保留于交互身份。实际采用点：`cmd/opstool/paint_sql_windows.go paintSidebar`（本线）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD23ResBarTextBadgeNoOverlap|TestD23ResBarOldLayoutReproducesOverlap' -v   # 0，2 PASS
night_capture.ps1（96x2/120/144/紧凑）   # 5 图
```

## 源码改动（本线所有权）

- `cmd/opstool/paint_sql_windows.go` `paintSidebar`：文字/徽标共用布局（动态 badgeW 预留 + 徽标右对齐 + 省略，完整名留 hit 标签）。
- 新增 `cmd/opstool/ui_v23_sql_resbar_windows_test.go`（2 用例）。
