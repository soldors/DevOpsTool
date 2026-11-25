# D3355 · 测试证据索引（可复用 / 需增强 / 需目标环境）
## 可直接复用（v31 已达标，本轮复跑即可）
- 几何/DPI 模型：`TestV31SQLFirstScreenAnchors`、`TestV31InitialPosition96`、`TestV31CompactMainOps`、`TestV31MinWidthReachable`、`TestV31NegativeCoordInvariant`、`TestV31DPISameFrame`（D32-01 D3356–D3359 复用）。
- 标题栏命中：`TestV31BrandBlankDrag`、`TestV31ThemeSettingsNoDrag`、`TestV31WindowButtonsInBar`、`TestV31MaximizedNoBorder`（D3366–D3368 复用）。
- 字体回退：`TestV31EmptyFontStackUsesDefaultFace`（修后，D3371/D3372 复用）。
- 结果区/历史/导出注入：D31-03 各组（D32-03 复用）。
- provider 生命周期/事件：D31-04 各组（D32-04 复用）。
## 需增强（v31 只有模型层）
- 真实编辑器 HWND：D3361/D3362/D3363（v31 仅布局矩形）。
- 图标缓存资源：D3377–D3380（v31 仅令牌比较）。
- 失败动作命中：D3381/D3382（v31 仅矩形非空）。
- 查找焦点显式回焦优先级：D3364/D3365（v31 覆盖 clamp，本轮加紧凑/常规双尺寸）。
## 需目标环境（本轮标 PARTIAL，附条件）
- 实体双击/拖动（D3369/D3370，LOCAL 需独占前台）。
- 真实异 DPI/双屏（D3394，TARGET）。
- 真实 IME、Narrator/Inspect、RDP、Win7x64/Win10（D32-02/D32-04/D32-05 对应轮次）。
- 原生另存为四路径、系统剪贴板独立读回（D32-03）。
