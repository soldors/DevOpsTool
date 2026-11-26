# D33-04 · FINAL
轮次 D3751–D3800 · start `v33-D33-04-start` = `c4998c7d`（D33-03 end）。
## 状态（50/50：35 PASS / 15 PARTIAL / 0 BLOCKED）
- 控件语义 D3751–D3755：全 PASS（外部枚举语义，来源 v32 D3507 真实 dump）。
- 身份与事件 D3756–D3760：全 PASS（RuntimeID/ChildAdded/ChildRemoved/IsEnabled/FocusChanged 计划断言）。
- 隐私回归 D3761–D3765：D3761 PARTIAL（原生 Scintilla 子窗名暴露正文，跨线）；D3762–D3765 PASS。
- 屏幕坐标 D3766–D3770：D3766–D3769 PASS（含 LOCAL：v32 置顶 FromPoint 实测）；D3770 PARTIAL（异 DPI）。
- 真实读屏 D3771–D3775：全 PARTIAL（Narrator 需独占桌面）。
- 事件时序 D3776–D3780：全 PASS（同帧合并/启停/重复属性/切页/销毁）。
- 双实例 D3781–D3785：全 PASS（PID 过滤/交错 Invoke/关 A/B 继续/重开旧引用）。
- 架构与回退 D3786–D3790：D3786–D3789 PASS；D3790 PARTIAL（Win7）。
- 资源稳定 D3791–D3795：全 PASS（峰值/翻页/刷新/释放/循环关闭）。
- 包交接 D3796–D3800：全 PASS（接收器/日志/发布范围/缺项/包摘要）。
## 产品改动
无（验证包）；D3761 的跨线问题沿用 v32 结论交 Codex（Scintilla 原生子窗托管）。
## 实机缺项（15 项 PARTIAL）
D3761（跨线）、D3770（异 DPI）、D3771–D3775（Narrator）、D3790（Win7）。
## 交接
- 下一包 D33-05（D3801–D3850）start = 本包 end。
