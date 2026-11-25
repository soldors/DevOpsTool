# D31-04 · 实验 UIA、读屏与 GDI 资源 · FINAL

轮次 D3251–D3300 · start `v31-D31-04-start`=`d90c0538`。

## 状态（50/50：38 PASS / 12 PARTIAL / 0 BLOCKED）
- 外部客户端校准 D3251–D3260：D3251/D3257/D3258/D3259 PARTIAL（外部客户端/前台）；D3252/D3253/D3254/D3255/D3256/D3260 PASS。
- 状态通知与生命周期 D3261–D3270：全 PASS（属性/停止/结构父ID/无重复/双实例/关A保B/外部持有/重开/回退GDI/双架构）。
- 读屏焦点与隐私 D3271–D3280：D3271–D3275 PARTIAL（Narrator/Inspect 专用前台）；D3276/D3277 PARTIAL(遮挡)；D3278/D3279/D3280 PASS。
- 多编辑器宽表资源 D3281–D3290：全 PASS（GDI基线/3标签/10k排序/详情选中/主题HWND/循环峰值/中关/重读/空白探针/零值分级）。
- 双架构与交付 D3291–D3300：D3291/D3292 PARTIAL（外部客户端/同DPI屏）；D3293–D3300 PASS（异DPI链接/默认关闭冒烟/实验句柄对照/恢复继续/故障复现/三类证据/曲线口径/复跑索引）。

## 实际修复
- 本包无新增产品缺陷修复（provider 生命周期/事件状态机/焦点回退均为正向回归；实验 UIA 默认关闭保持）。

## 证据
- `checks/`：`go test -json -count=1` 真实 Test 日志、paintprobe、per-round PARTIAL 文档、索引/曲线/分层。
- `PROGRESS.csv` 50 行。

## 门禁
- `go test -count=1 ./cmd/opstool/`=ok；`go vet`=0；x64/386 `go build ./...`=0。

## 实机缺项（PARTIAL 复跑条件）
- 外部 UIA 客户端（事件/Bounds/FromPoint/遮挡）、Narrator + Inspect 实际播报、同/异 DPI 实屏、x64/x86 双架构外部事件：需专用前台与目标环境。

## 参考（db_ops_studio_ui @8970b93）
- R07 无障碍：provider 缓存/事件引用管理、结构事件父ID、FromPoint 命中；GDI 资源口径取 Windows GDI 对象总数差值。

## 交接
- 下一包 D31-05（原生 SQL 候选与手测收口）start = 本包 end。
