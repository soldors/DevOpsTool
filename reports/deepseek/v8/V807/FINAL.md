# V807 · 实验性原生 UIA provider · FINAL（D651–D680）

## 摘要

- 工作树：`…\long-run-v8\deepseek-ui`，分支 `v8-deepseek`；起始 `v8-V807-start` = `03d7626`（= V805-end）
- 结论：30 轮，PASS 27 / PARTIAL 3（D667 Inspect、D668 读屏、D675 Win7）/ BLOCKED 0。

## 参考出处（R07）

- v7 R07（`layout/shell.go` `layoutNavItem` 导航可读名 + `datagrid_focus_test.go` 焦点测试法）；本线以 OpsTool v6/v7 语义树（`ui_v6_a11y_windows.go` `buildAccessibleTree`）+ `probeUIAutomationCore()` 与 `-uia-probe` 为依据。真实 COM provider/WM_GETOBJECT = Codex 共享接线。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v8_a11y_windows.go`（+test）：
  - `enumerateA11y()`：从语义树构建 **provider 形状可枚举节点**（根 runtimeID `[42]`、子 `[42,i...]`、Name/Role/Enabled/Selected/Focused/bounds）。
  - `sanitizeA11yName`：过滤 `password/secret/token/postgres:///sslmode=` → `（已隐藏）`。
  - `a11yProviderEnabled`/`setUIAExperimental`/`uiaExperimentalEnabled`：实验开关，**默认关闭走 GDI**。
  - `dumpEnum()` 客户端探测文本。
- `cmd/opstool/native_windows.go`：新增 `uiaExperimental bool` 字段（默认 false）。
- 复用：`probeUIAutomationCore() bool`（v7）、`-uia-probe`（main，Codex）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV807` | 0 | 5 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `go run ./cmd/opstool -uia-probe` | 0 | `UIAutomationCore provider API available: true` |
| `GOARCH=amd64/386 go build` | 0/0 | x64 `4A241C..6203`；x86 `EFC10B..A7375` |

## 客户端探测证据

- `checks/D651-uiaprobe.log`：`UIAutomationCore provider API available: true`
- `checks/D651-D660-enumdump.log`：枚举树（根 `[42] OpsTool 工作台 (Group)` → 模块导航 6 Tab + 查询操作 执行/停止 + 生产/只读/执行目标 Text，带 runtimeID/rect/state）。

## 验证层级（严格区分）

- **模型/客户端探测**：`-uia-probe` + `dumpEnum`（本机通过）。
- **真实 provider（IRawElementProviderSimple/WM_GETOBJECT）**：未实现（Codex 接线，最小 diff 见 `checks/D661-D665-wmgetobject.txt`）。
- **Inspect/Accessibility Insights（D667）/ 真实读屏（D668）/ Win7（D675）**：未验证（PARTIAL）。

## 待验（PARTIAL / 复现）

- **D667**：Inspect/Accessibility Insights——启动 OpsTool 后枚举控件树，核对导航/执行/停止的名称/角色/边界（实验开关开启时）。
- **D668**：读屏（Narrator/NVDA）——切模块核对语音与焦点。
- **D675**：Win7 SP1 候选默认启动（`build.ps1 -Win7`）。
