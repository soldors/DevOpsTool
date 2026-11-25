# D30 · 第二轮用户路径复跑 · RESULT

Status: PASS

Evidence: INJECT|checks/D30-e2e.log

## 结论

- 第二轮用户路径 `TestN30Round2E2E` PASS：
  1. 编辑 + 首次失败（失败终态应用）。
  2. 查询恢复：改草稿重跑成功、RunningSession 归属。
  3. 资源树浏览另一连接（不改执行目标）。
  4. 宽表操作：降序排序正确、按 resultRow 身份打开详情。
  5. 关闭重开：新会话 + 新建编辑器 pane(s) HWND 有效。
- 流程内记录/执行目标/RunID 一致；截图/命中见 D14/D28，进程/候选见 D29，真库 D14/D25 LOOPBACK。
- 层级：UI 串联 INJECT；真库 LOOPBACK；候选 BUILD；目标机 D29/D33 PARTIAL。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；mock 执行 + 真实 Scintilla。

## 已验（INJECT，`checks/D30-e2e.log`，1 PASS）

- fail→recover、browse≠target、sort desc、detail、reopen pane。

## 参考（R01/R03/R05 全链路）

- 参考全链路；采纳：编辑/恢复/浏览/宽表/详情/重开一致。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30Round2E2E' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_round2e2e_windows_test.go`（1 用例）。
