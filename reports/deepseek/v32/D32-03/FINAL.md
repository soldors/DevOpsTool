# D32-03 · SQL 结果身份、文件导出和历史 · FINAL

轮次 D3451–D3500 · start `v32-D32-03-start` = `8fcf7bab`（D32-02 end）。

## 状态（50/50：42 PASS / 8 PARTIAL / 0 BLOCKED）
- 宽表与虚拟行 D3451–D3455：全 PASS（10k 行 sourceIndex 身份、水平滚动列一致、筛选+排序按源行 ID、跨页/末页夹紧、紧凑窗三标签）。
- 行身份与换代 D3456–D3460：全 PASS（陈旧 row/copy 拒绝、筛选保留/移除选择、两标签同序号不串、键盘路由隔离、详情不指向越界行）。
- 原值复制 D3461–D3465：D3461–D3464 PASS；**D3465 PARTIAL**（系统剪贴板独立读回需专用会话）。
- CSV 选择与焦点 D3466–D3470：全 PASS（取消零副作用+回焦、冻结快照、切模块不误回焦、关窗无孤儿、排序后独立读回）。
- 原生另存为 D3471–D3475：**全 PARTIAL**（LOCAL，缺独占前台；注入路径已验）。
- 导出文件与状态 D3476–D3480：全 PASS（BOM+CRLF+转义、精度/公式保护/NULL-空串、导出 ID 归属、取消保旧字节、不重跑查询）。
- 执行历史与脱敏 D3481–D3485：全 PASS（四入口、前插/同名身份、删除收起回焦、无草稿/凭据/原始载荷、入口命中）。
- 端到端回环 D3486–D3490：D3489 PASS（Core 回环 CSV 一致性）；D3486/D3487 PARTIAL（UI 回环需 `OPSTOOL_PG_*`）；D3488/D3490 PASS。
- 可见性与性能 D3491–D3495：全 PASS（GDI 峰值有界 + paintprobe delta=0、主题/标签/缩放后焦点保持、Core 复用、原型与 R03 对照）。
- 包验收 D3496–D3500：全 PASS（四类证据索引、失败终态与回放、层级核对、50 轮与回收审计、包报告）。

## 产品改动
本包无产品代码改动（验证包）；D32-01 的两处修复未回归。

## 证据
- `checks/`：各组 `go test -json -count=1` 日志、D3465/D3471–D3475/D3486/D3487 的 LOCAL/LOOPBACK 缺项文档、D3491 paintprobe、
  D3489 回环 CSV 日志、D3496–D3499 索引与审计。
- `PROGRESS.csv` 50 行。全套复跑 `TestV32` 99/99 pass。

## 门禁
- `go build ./...`、`go vet ./...` = 0；`-render gdi -paintprobe` = RESULT=PASS。

## 实机缺项（8 项 PARTIAL）
- 独占前台：原生另存为四路径（取消/拒绝覆盖/接受覆盖/Enter 重开）、对话框归属、系统剪贴板独立读回（D3465/D3471–D3475）。
- 回环：UI 工作台全链路需注入 `OPSTOOL_PG_HOST/PORT/DB/USER/PASS` 后复跑（D3486/D3487）。

## 交接
- 下一包 D32-04（D3501–D3550，实验 UIA、外部客户端与窗口资源）start = 本包 end。
