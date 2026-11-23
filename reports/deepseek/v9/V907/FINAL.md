# V907 · 实验性 UIA 原生桥与客户端验证 · FINAL（D861–D910）

## 摘要

- 工作树：`…\long-run-v9\deepseek-ui`，分支 `v9-deepseek`；起始 `v9-V907-start` = `0f5f3b6`（= V905-end）
- 结论：50 轮，PASS 46 / PARTIAL 4（D886 系统客户端、D889 读屏、D890 缺版本复验、D897 Win7 候选）/ BLOCKED 0。
- **环境限制**：桌面锁屏（无 Inspect/Accessibility Insights 前台）；无读屏、无 Win7 实机；真实 COM provider（WM_GETOBJECT）由 Codex 接线。

## 参考出处与采纳（R07）

- v7 R07 `layout/shell.go` `layoutNavItem`（导航可读名）+ `datagrid_focus_test.go`（焦点测试法）。
- OpsTool 落点：v8 `enumerateA11y()`（可枚举语义模型）+ `-uia-probe`；本包加 provider 导航纯逻辑。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v9_a11y_windows.go`（+test）：
  - `a11yParent`/`a11yFindByRuntimeID`/`runtimeIDEq`（Navigate Parent）。
  - `a11yChildCount`/`a11yChildAt`（Navigate children 顺序）。
  - `a11yScreenBounds`（client→屏幕 Bounds）。
  - `a11yVisibleTree`（剔除零矩形隐藏节点 D878）。
  - `a11yScaleRect`（DPI 缩放模拟 D879）。
- 6 项 `TestV907*` 全 PASS。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV907` | 0 | 6 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `go run ./cmd/opstool -uia-probe` | 0 | `UIAutomationCore provider API available: true` |
| `GOARCH=amd64/386 go build` | 0/0 | x64 `A90F48..17B12F`；x86 `CCCE05..84F5DA6` |

## 证据与十组 SHA

`checks/D861-uiaprobe.log`、`D866-D870-lifecycle.txt`…`D906-D910-delivery.txt`。
十组 SHA：`d202a37`(D861-865) `0e4a036`(D866-870) `98649b0`(D871-875) `327d7a8`(D876-880) `1630525`(D881-885) `9028c75`(D886-890) `dbb20d0`(D891-895) `38f499c`(D896-900) `c9d9251`(D901-905) `5e5797f`(D906-910)。

## 验证层级（严格区分）

- **语义模型 + 客户端探测**（`-uia-probe`、`enumerateA11y`）：本机通过。
- **真实 provider（WM_GETOBJECT/IRawElementProviderSimple）**：未实现（Codex 接线，最小 diff 见 D901）。
- **Inspect/Accessibility Insights（D886）/ 读屏（D889）/ Win7（D897）**：PARTIAL（桌面锁屏/无环境）。

## 待验（PARTIAL / 复现）

- **D886/D890**：解锁桌面后用 Inspect/Accessibility Insights 枚举控件树，核对导航/执行/停止/边界的名称/角色/状态。
- **D889**：读屏（Narrator/NVDA）切模块播报。
- **D897**：`scripts\build.ps1 -Win7 -GoExe <patchGo>` 候选 + Win7 SP1 启动。
