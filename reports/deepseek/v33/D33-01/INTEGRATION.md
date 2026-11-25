# D33-01 · INTEGRATION

## 所有权与改动
- 改动文件：`cmd/opstool/ui_v33_shell_focus_windows.go`（新增，所有权内）、`cmd/opstool/chrome_windows.go`（所有权内，paintFrame 焦点解析接入）。
- 未改共享入口（`native_windows.go` activateSession、`interaction_windows.go` 分发、全局状态、依赖）。
- 新增测试：`cmd/opstool/ui_v33_shell_{focus,focus2,compact,chrome,font2,icons2,modal,recover}_windows_test.go`。
- 驱动：`tasks/long-run-v33/drivers/deepseek/candidate_runtime.ps1`（自 v32 复用）。

## 与主线的接口
- 焦点记忆表 `v33FocusMemo` 以 (hwnd, module, session) 为键，读取 `d.hits`/`d.sessionID()`/`d.app.module`，均为既有只读接口。
- 若 Codex 后续在 `activateSession` 或 `switchModule` 加入自己的回焦逻辑，注意与本文件顺序：本文件仅在 `focusAfterPaint` 为空时接管，
  显式目标优先，可通过清空 memo（`clear(v33FocusMemo)`）或移除 paintFrame 调用点停用。

## 建议
- 焦点记忆目前不落盘；冷重开后不恢复（符合现行“草稿不持久化”契约）。
- 若后续引入多窗口共用进程，键中的 hwnd 已隔离不同实例。

## 交接
- 下一包 D33-02 从本包 end 继续；候选四份统一在 D33-05 产出。
