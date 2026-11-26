# D33-02 · FINAL

轮次 D3651–D3700 · start `v33-D33-02-start` = `7eab9dee`（D33-01 end）。

## 状态（50/50：37 PASS / 13 PARTIAL / 0 BLOCKED）
- 目录身份 D3651–D3655：全 PASS（同名表/视图、跨 schema、旧页、父层刷新、失败重试）。
- 浏览与执行隔离 D3656–D3660：全 PASS（浏览不改目标、只读绑定、空闲换目标重置、运行态拒绝、标签独立目标）。
- 键盘工作流 D3661–D3665：D3661/D3663/D3664/D3665 PASS；**D3662 PARTIAL**（Enter 到 dispatch 需 live）。
- 查找与语句 D3666–D3670：全 PASS（中文循环、反向选区、光标语句、无命中保选区、高亮不被消费）。
- 编辑器生命周期 D3671–D3675：全 PASS（三标签、关中间、换主题、缩短夹紧、重建冷恢复）。
- IME 输入归属 D3676–D3680：D3676–D3678 PASS；**D3679/D3680 PARTIAL**（真实拼音/多标签组合）。
- 执行回投 D3681–D3685：全 PASS（连接中/运行中/取消中、重试新 runID、迟到终态忽略）。
- 前台路径 D3686–D3690：**全 PARTIAL**（实体 F5/Ctrl+Enter/剪贴板/查找回焦 + 异 DPI 候选）。
- 使用状态 D3691–D3695：全 PASS（长标签、空草稿拒绝、多行失败消息、生产/只读徽标、联动字样）。
- 包交接 D3696–D3700：全 PASS（归属接口、快捷键、IME 缺项、六条负例、包报告）。

## 实际产品改动
`cmd/opstool/live_catalog_windows.go` 的 `catalog-up` 增加读取中拒绝（`s.catalog.id != ""`）。
- 修前：目录读取中按“上一层”会把父层出栈，在途响应落到错误层（断言 `busy parent refresh mutated parents: 0`）。
- 修后：`TestV33CatalogParentRefresh` 通过；对照见 `checks/D3654-before-after.md`。

## 证据
- `checks/`：各组 `go test -json` 日志、D3662/D3679/D3680/D3686–D3690 缺项文档、D3654 修前修后、D3696–D3699 交接文档。
- `PROGRESS.csv` 50 行。

## 实机缺项（13 项 PARTIAL）
D3662（live 回环）、D3679/D3680（真实拼音）、D3686–D3689（实体前台）、D3690（异 DPI）。

## 交接
- 下一包 D33-03（D3701–D3750，结果检索、复制、历史与导出反馈）start = 本包 end。
