# D31-02 · SQL 编辑工作流、查找与真实 IME · FINAL

轮次 D3151–D3200 · 分支 `v31-deepseek` · start `v31-D31-02-start`=`4a968944`。

## 状态（50/50：40 PASS / 10 PARTIAL / 0 BLOCKED）
- 编辑器选区/视口/标签 D3151–D3160：全 PASS（3 标签 CJK/方向/首可见/中关/主题/重建/夹紧/多行/模块返回/隐藏不接收）。
- 查找与光标语句 D3161–D3170：全 PASS（保存光标/中文多匹配/环绕上一个/无命中保选区/关闭恢复反向/用户编辑不覆盖/高亮vs选区/跨行字节/运行抓取/两会话隔离）。
- 自绘输入与组合 D3171–D3180：全 PASS（搜索不选行/过滤上下键边界/组合归属/去重/空组合/取消不吞字/Esc/详情回焦/关停安全/代理对）。
- 真实中文输入与键盘 D3181–D3190：**全 PARTIAL**（真实前台/微软拼音/异DPI 缺；注入状态机已覆盖）。
- 只读执行工作区 D3191–D3200：全 PASS（F5目标/正反选区/失败保留/取消归属/只读独立/过期忽略/空可编辑/语料偏移/重开草稿/证据矩阵）。

## 实际修复
- 本包无新增产品缺陷修复（既有 findHighlightPane 三重校验、inputTarget 组合归属、lateEventBelongsTo 已覆盖；均为正向回归）。

## 证据
- `checks/`：各组 `go test -json -count=1` 日志（真实 Test run+pass）、真实输入/目标 per-round md、D3200 证据矩阵。
- `PROGRESS.csv` 50 行。

## 门禁
- `go test -count=1 ./cmd/opstool/`=ok；`go vet`=0；x64/386 `go build ./...`=0。

## 实机缺项（PARTIAL 复跑条件）
- 专用前台 + 微软拼音：真实 Scintilla/查找/搜索组合提交与候选锚点、实体 Ctrl+Enter、按键切模块；异DPI 候选锚点需异DPI屏。

## 参考（db_ops_studio_ui @8970b93）
- R05 编辑器状态：`SelectionEndpoints`/`FirstVisibleLine` 会话绑定；查找 `findHighlightPane`/`restoreFindView` 三重校验(同 pane+选区+文档)。

## 交接
- 下一包 D31-03（SQL 结果导航、原生导出与历史）start=本包 end。
