# V610 · 集成契约（G381–G410）

## 范围

- start `v6-V610-start`（= V608-end）→ end `v6-V610-end`；产品代码零改动（纯终验包）。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/ui_v6_modules_final_windows_test.go` | 新增：5 个跨包终验回归 |
| `reports/glm/v6/V610/**` | CSV/FINAL/INTEGRATION/checks(G381 对账)/shots(10) |

## 合并清单（五包顺序与最小接线）

1. V602（API 编辑/参数模型/orphanDraft）→ Codex 接线 G285（4 dispatch case + 打字路由 + Enter api-url）。
2. V604（零产品改动）→ ssh-sess-close Enter 白名单（可选）。
3. V606（追踪详情/分页）→ Codex 接线 G345（trace-row/trace-detail-close/翻页/Esc/histrow addFocus）。
4. V608（connDialogValidate）→ Codex 接线 G374（conn-save demo 分支 + demo 资产 NewID）。
5. V610（终验）→ 接线后重跑五包回放套件 + E2E 截图补拍。

## 后续手测清单

- 鼠标：参数表点击编辑/删除/新增（接线后）；审计/追踪行点击→详情→关闭回焦；资产卡片翻页→详情→打开。
- 键盘：Tab 走五页焦点链；Enter 打开追踪详情/参数编辑；Esc 关闭追踪详情。
- 环境：真实外部主机/数据库、授权桌面另存为、Win7 SP1、真实 125%/150%、IME、读屏（UIA 独立安排）。
