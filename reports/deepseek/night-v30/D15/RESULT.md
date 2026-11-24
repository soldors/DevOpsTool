# D15 · 第一轮 Windows 串联 · RESULT

Status: PASS

Evidence: INJECT|checks/D15-e2e.log
Evidence: LOOPBACK|(真库见 D14)checks/D14-loopback.log

## 结论

- 端到端合成路径 `TestN30FirstRoundE2E` PASS：
  1. 标题栏空白区 `hitCaption`（几何）。
  2. SQL 编辑长中文草稿（含补充平面）→ `runCurrent` 成功、RunID 归属。
  3. 结果（id/name 含 NULL）→ 筛选「甲」1 行。
  4. 详情按 `resultRow` 身份命中打开 inspector。
  5. 复制清筛选后取原值（含「订单甲」）注入剪贴板。
  6. CSV 导出（注入选择器）→ 读回含「订单甲」。
  7. 第二会话隔离（selected 独立）。
- 记录/执行目标/RunID 一致；真库只读在 D14 LOOPBACK；执行/导出核心归 Core（未改）。
- 层级：UI 串联=INJECT；真库=D14 LOOPBACK；候选/目标机=D29/D46 类。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；mock 执行 + 注入剪贴板/选择器 + 临时目录；默认 GDI。

## 已验（INJECT，`checks/D15-e2e.log`，1 PASS）

- 七步串联全通过。

## 分层

- UI 串联 INJECT；真库 D14 LOOPBACK；执行/导出 Core。

## 参考（R01/R03/R05 全链路）

- 参考目录/行/结果/导出全链路；采纳：标题栏→编辑→运行→结果→详情→复制→CSV→多会话。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30FirstRoundE2E' -v   # 0，PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCatalogPaging -v   # D14 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（串联正确；核心归 Core）。新增 `cmd/opstool/ui_night30_sql_e2e_windows_test.go`（1 用例）。
