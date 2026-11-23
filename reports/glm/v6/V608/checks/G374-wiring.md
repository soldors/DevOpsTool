# G374 · 跨线路由必做与可晚接事项（V608）

## 必做（合并时随本包 diff 审阅）

| # | 项 | 归属 | 说明 |
| --- | --- | --- | --- |
| 1 | `connDialogValidate` 接入 Demo 保存路径 | chrome_windows.go `conn-save`（Codex） | demo 分支在 `d.setToast("已保存连接")` 前调用 `if msg := connDialogValidate(cd); msg != "" { cd.tested = msg; break }`；同时 demo 保存的资产 id 建议改用 `core.NewID("asset")`（现 name+"-new" 同名冲突） |
| 2 | `connDialogSummary/ProdHint` 可选用于表单摘要行 | chrome/conn_dialog 绘制 | 口径统一（只读/生产/TLS） |

## 允许晚接

| # | 项 | 说明 |
| --- | --- | --- |
| 1 | `asset-page` 已接线 ✓ | 集成版已提供（上一屏/下一屏资产） |
| 2 | 卡片 wheel 翻页 | 可见翻页入口已满足可达性 |
| 3 | 连接弹窗 Tab 循环（popupFocus 环绕） | 现为线性+Enter 提交；环绕为增强 |
| 4 | UIA 名称/角色暴露 | 按 Codex 裁决独立安排 |

## 状态

- 本包处理器/绘制均直测（ui_v6_modules_assets_forms_windows_test.go，10 回归）。
- assets.Validate（live）断言在 internal/core/assets 套件中维持绿色。
