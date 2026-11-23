# V707 · 原生无障碍最小验证 · FINAL（D501–D530）

## 摘要

- 工作树：`…\long-run-v7\deepseek-ui`，分支 `v7-deepseek`；起始 `v7-V707-start` = `0f32f04`（= V705-end）
- 结论：30 轮，PASS 26 / PARTIAL 4（D517 详情节点映射、D518 Inspect/Accessibility Insights、D519 真实读屏、D523 Win7 客户端步骤）/ BLOCKED 0。

## 参考出处与采纳（R07）

- DevTools `8970b93`：`internal/ui/layout/shell.go` 的 `layoutNavItem`（导航可读名）与 `datagrid_focus_test.go`（焦点测试方法）——**采纳方法**：导航可读名 + 焦点验证方式；**缺失**：真实 UIA provider（源为 Gio，非 Win32 UIA），本线以 OpsTool v6 语义树 + Windows 客户端能力为落点。

## 本线实现（可独立测试，可隔离回退）

- `cmd/opstool/ui_v7_a11y_windows.go`（新增）：
  - `setUIAExperimental` / `uiaExperimentalEnabled`：实验入口开关，**默认关闭 → 走原生 GDI**。
  - `probeUIAutomationCore()`：`LoadLibraryW`/`GetModuleHandleW`/`FreeLibrary` 探测 `UIAutomationCore.dll`（**不注册 provider、不创建 COM**；失败安全返回 false 回退 GDI）。
  - `a11yInvokeAction(name)` / `a11yInvokeAllowed`：仅映射导航（模块标签）与非破坏控件（执行/停止）到既有 `act`，不新增行为。
  - `a11yCoverage()`：可/不可暴露控件清单（明确 Scintilla 正文不在本模型）。
- `cmd/opstool/native_windows.go`：新增 `uiaExperimental` 字段（默认 false）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV707` | 0 | 5 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` | 0 | PASS |

## 客户端探针证据

`shots/D507-probe.log`：`UIAutomationCore available=true freshlyLoaded=true`；语义树 dump：
```
OpsTool 工作台 (Group)
  模块导航 (Group)
    SQL 工作台 (Tab) [selected] ...
  执行查询 (Button)
  停止 (Button) [disabled]
```

## 验证层级（严格区分）

- **语义快照 + 客户端 dump**：已验证（本机）。
- **UIAutomationCore 加载探针**：本机 available=true（能力探测，非 provider）。
- **键盘探针**：`-keyboardprobe` PASS（操作路径，非读屏）。
- **真实读屏 / Accessibility Insights / Inspect**：**未验证**（PARTIAL，需交互桌面+客户端）。
- **真实 UIA provider（WM_GETOBJECT/IRawElementProviderSimple）**：未实现（Codex 接线）。

## 待验

- **D517**：详情抽屉为自绘，未映射 UIA 节点（焦点由键盘探针覆盖）。
- **D518**：Inspect/Accessibility Insights 需交互桌面运行。
- **D519**：真实读屏播报需读屏环境。
- **D523**：Win7 SP1 客户端枚举/安装步骤——复现：Win7 SP1 安装 .NET/Accessibility Insights 或 UIAVerify → 启动 OpsTool → 枚举控件树核对导航/执行/停止。
