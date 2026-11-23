# V608 · 集成契约（G351–G380）

## 范围

- start `v6-V608-start`（= V606-end）→ end `v6-V608-end`。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/ui_v6_modules_assets_forms_windows.go` | 新增：connDialogValidate/Summary/ProdHint |
| `cmd/opstool/ui_v6_modules_assets_forms_windows_test.go` | 新增：10 回归 |
| `reports/glm/v6/V608/**` | CSV/FINAL/INTEGRATION/checks(G374)/shots(4) |

## 关键接口

- `connDialogValidate(c) string`：Demo 保存路径统一反馈（Codex 在 chrome `conn-save` demo 分支调用）；live 路径继续 assets.Validate 兜底。
- `connDialogSummary/ProdHint`：只读/生产口径与资产徽标一致的摘要文本。
- 卡片分页沿用集成版 `asset-page`（已接线），本包未重复实现。

## 共享接线（Codex）

G374 清单：#1 必做（conn-save demo 分支调 validate + demo 资产 id 改 NewID）；#2 可选；其余晚接。

## 后续重测

1. conn-save 接线后：demo 保存→资产出现（NewID）→同名/长名卡片标签。
2. 连接弹窗 E2E（真实窗体）：Tab 环绕、IME 中文、测试中关闭。
3. 实机：真实 DPI/深色重绘、真实连接。
