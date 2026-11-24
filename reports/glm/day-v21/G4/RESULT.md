# G4 · 同名 API 请求独立编辑、保存和重开 · RESULT

Status: PASS

Evidence: LOCAL|checks/G4-driver.log
Evidence: LOOPBACK|checks/G4-fixture.log
Evidence: LOCAL|checks/G4-api.json

## 结论（真机键盘编辑 + 冷重开回读）

- **两条种子请求独立编辑**：g4-req-1 与 g4-req-2 分别侧栏选择 → URL 中部点击定位光标 → End+Backspace 清空 → WM_CHAR 逐字键入（含中文 `名=值` 与转义 `%2F`）→ 发送 → 保存。
- **落盘摘要**：g4-req-1 URL=`…/day21-g4-a?名=值&esc=%2F`、g4-req-2 URL=`…/day21-g4-b`（G4-api.json 原文），冷重开回读 ID/URL 一致。
- **回环实收 2 条**：各自路径精准命中，响应不串线（fixture 逐条时序）。
- **同名禁令发现**：apicfg 拒绝同名请求（`集合内请求名称 "day21-g4 同名" 已存在`）——G515 唯一名契约同样约束 API 请求，"同名"只能在 UI 展示层实现；store 层为不同名不同 ID。

## 系统与架构

Windows 11 build 26300 x64；键盘输入走测试进程 PostMessage（真机窗口轨迹截图 02-url1-edited / 06-reopened）。

## 命令与退出码

`pwsh -NoProfile -File G4-driver-script.ps1 ...` → exit 0。

## 补测条件

无（同名展示层方案需产品决策——store 唯一名为现行契约，非缺陷）。

（检查点同步：Evidence 层级修正为 LOCAL。）
