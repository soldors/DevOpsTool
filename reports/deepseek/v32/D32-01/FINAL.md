# D32-01 · 原生外壳、绘制与 v31 补证 · FINAL

轮次 D3351–D3400 · start `v32-D32-01-start` = `1ca823b1`（`v32-deepseek-baseline`）。

## 状态（50/50：预计 46 PASS / 4 PARTIAL / 0 BLOCKED）
- 旧证据换算 D3351–D3355：全 PASS（v31 账本与标签链冻结、49 项 PARTIAL 映射、三项断言差、修前 panic 复现+修后用例、证据索引）。
- 首帧/负坐标/尺寸 D3356–D3360：D3356 LOCAL 实测居中；其余 INJECT 全 PASS。
- 真实子窗与恢复 D3361–D3365：全 PASS（三真实子窗 HWND、最小化恢复、输入隔离、双尺寸查找恢复、回焦优先级）。
- 标题栏点击拖动 D3366–D3370：D3366–D3368 PASS（INJECT）；**D3369/D3370 PARTIAL**（实体双击/拖动需独占前台）。
- 字体 D3371–D3375：全 PASS（真实族/回退矩阵/文本测量/紧凑省略/缩放）。
- 图标像素与缓存 D3376–D3380：全 PASS（含**主题切换释放图标缓存修复**与修前静态对照）。
- 失败命中与焦点环 D3381–D3385：全 PASS（真实目录失败绘制出的 catalog-retry 命中/分发归属/焦点环/回焦/状态文案）。
- 重绘与裁剪 D3386–D3390：全 PASS（含**修复合并修复 2d550349 引入的重绘回归**、真实双主题截图与 150% 系统缩放记录）。
- 原型与平台 D3391–D3395：D3391/D3393/D3395 PASS，**D3392 PARTIAL**（深色主按钮文字对比 2.27 < 3.0，已交 Codex），**D3394 PARTIAL**（TARGET 缺目标机/双屏）。
- 包验收 D3396–D3400：全 PASS（33 个 v32 用例复跑、台账审计、负例、所有权、包报告）。

## 实际产品改动（2 处，均在 DeepSeek 所有权内）
1. `cmd/opstool/topbar_menu_windows.go setNativeTheme`：主题切换释放 `iconBitmaps`（原仅达 128 上限才回收）。
   - 验证：`TestV32ThemeSwitchReleasesCache`；修前基线 `1ca823b1` 的 `setNativeTheme` 无 `releaseIconBitmaps`。
2. `cmd/opstool/chrome_windows.go paintFrame`：修正 2d550349 在 `hits.reset()` 前读上一帧命中表导致的
   `-paintprobe` 重绘回归（delta=1 → 0），改为绘制后按 `sql-find-input` 动作重新定位焦点。
   - 验证：`-paintprobe` PASS、`TestV31FindCaretAfterMinimizeRestore`、`TestV32ExplicitRefocusAfterLayout`。

## 交 Codex 的发现（未改）
- `cmd/opstool/theme_windows.go` 深色 `PrimaryText` 与 `Accent` 对比度 2.27：建议 `PrimaryText → rgb(0x0B,0x12,0x24)`，
  最小复现 `TestV32ContrastTokens`，见 `checks/D3392-darkprimary.md`。

## 证据
- `checks/`：D3351 冻结、D3352 49 项映射、D3353 断言差、D3354 修前/修后、D3356 实测居中、各组 JSON（`go test -json -count=1`）、
  D3389 回归归因与 paintprobe、D3390 截图与缩放、D3391–D3399 文档。
- `shots/`：`D3390-light-1280x800.png`、`D3390-dark-1280x800.png`。

## 门禁
- `go test ./cmd/opstool/ -run TestV32` 33/33 pass；`go build ./...`、`go vet ./...` = 0。

## 实机缺项
- 实体双击/拖动（D3369/D3370）、独立目标机真实 DPI/双屏（D3394）：需独占前台与目标环境，复跑步骤见对应文档。

## 交接
- 下一包 D32-02（D3401–D3450）start = 本包 end。
