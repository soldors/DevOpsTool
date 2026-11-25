# OpsTool v32 · DeepSeek 整线 FINAL

- 工作树 `D:\Codes\DevOpsTool\.cache\long-run-v32\deepseek-ui` · 分支 `v32-deepseek` · 基线 `v32-deepseek-baseline` = `1ca823b1`
- 起始标签 `v32-D32-01-start`；构建源提交 **`ba299bb3`**（D32-05 start，四候选均由该提交构建）
- 报告目录 `reports/deepseek/v32/**`（五包各 50 行台账 + FINAL/INTEGRATION + checks）

## 五包 250 轮计数

| 包 | 轮次 | PASS | PARTIAL | BLOCKED | start | end |
| --- | --- | --- | --- | --- | --- | --- |
| D32-01 原生外壳、绘制与 v31 补证 | D3351–D3400 | 46 | 4 | 0 | `1ca823b1` | `a587a79e` |
| D32-02 SQL 编辑、查找与真实 IME | D3401–D3450 | 42 | 8 | 0 | `a587a79e` | `8fcf7bab` |
| D32-03 结果身份、文件导出与历史 | D3451–D3500 | 42 | 8 | 0 | `8fcf7bab` | `c2417c97` |
| D32-04 实验 UIA、外部客户端与资源 | D3501–D3550 | 44 | 6 | 0 | `c2417c97` | `c605ea0a` |
| D32-05 候选、跨屏与整线终验 | D3551–D3600 | 33 | 17 | 0 | `ba299bb3` | 见 `v32-D32-05-end` |
| **合计** | **250** | **207** | **43** | **0** | | |

机检：五包 `-Package <ID> -RequireComplete` 均 `READY_WITH_GAPS`；整线 `-Agent DeepSeek -RequireComplete` 见 D3600。

## 本轮实际产品改动（均在 DeepSeek 所有权内）
1. `cmd/opstool/topbar_menu_windows.go setNativeTheme`：主题切换释放 `iconBitmaps`（原仅达 128 上限才回收）——补 v31 D3127 缺的“真实图标缓存释放”。
2. `cmd/opstool/chrome_windows.go paintFrame`：去掉合并修复 `2d550349` 在 `hits.reset()` 前读上一帧命中表的写法，修复 `-paintprobe` 重绘回归（delta 1→0），查找焦点保持语义不变。
3. 其余为新增 `cmd/opstool/ui_v32_{sql,shell,a11y}_*_windows_test.go` 与驱动/证据，无其他行为变更。

## 交 Codex 的发现（未改，跨线）
- `theme_windows.go` 深色 `PrimaryText`/`Accent` 对比 2.27 < 3.0（建议 `PrimaryText → rgb(0x0B,0x12,0x24)`），见 D32-01 `D3392-darkprimary.md`。
- 内嵌 Scintilla 原生子窗的 UIA **Pane 名称 = 文档正文**（外部 dump 实证），需主窗口结构/原生子窗托管调整，见 D32-04 `D3526-finding-draft-leak.md`。
- 进程外 `GetGuiResources` 对本产品返回 0，资源判定改用进程内 `-paintprobe` 正计数。

## 测试 / 静态检查 / 构建 / 探针
- `go test ./... -count=1`：**1444 pass / 0 fail / 10 skip**（skip 全为环境门控，未计 PASS）
- x64 `go build ./...` = 0；386 `go build ./...` = 0；`go vet ./...` = 0
- 候选 `-paintprobe` = `RESULT=PASS`（delta=0，GDI 104→103）；`-keyboardprobe` = 六模块全 OK
- 外部 UIA 客户端（原生 MTA，x64/x86 各一份）：正向 `prop=2 struct=4 focus=4 NONZERO=1` 退出 0；负向（错误 PID）退出 4

## 候选清单（本地 `dist/cand`，不入 Git）
| 候选 | 架构 | SHA256 | 构建源 | 冒烟 |
| --- | --- | --- | --- | --- |
| v32-win-x64.exe | x86-64 | 508408C50E31BBD9F6C82B04163301F468F9C2F7BE01935D771CBF4BBFE737ED | `ba299bb3` | 0 |
| v32-win-x86.exe | i386 | 4F03467C5BC06105675D08A7D9D5D5C3FB8FECF28730D89F1CD00DE3EF723554 | `ba299bb3` | 0 |
| OpsTool-Win7-x64.exe | x86-64 | 63EAFB4FDD9C472FFD6507721749E84AC9EA2B5AEE00E41528D3A64C85B115F3 | `ba299bb3` | 0 |
| OpsTool-Win7-x86.exe | i386 | E3831BA74C86D87BB50CB9E360899B77C289E7476A94CFB3708C02FC27505F86 | `ba299bb3` | 0 |

## 43 项 PARTIAL（全部环境缺项，非产品缺陷）
- **独占前台（24 项）**：实体双击/拖动、真实微软拼音、实体键、真实剪贴板、原生另存为四路径、FromPoint/最小化/遮挡、Narrator/Inspect/焦点顺序、对话框归属。
- **目标机（19 项）**：Win7 SP1 x64、独立 Win10、异 DPI 双屏、负坐标屏、RDP 重连、异 DPI 读屏。
- **回环（2 项）**：UI 工作台全链路需注入 `OPSTOOL_PG_HOST/PORT/DB/USER/PASS`（Core 回环 CSV 用例已 pass）。
- 每项均附已验层级、缺项说明与逐条复跑步骤；v31 49 项映射见 `reports/deepseek/v32/D32-05/checks/D3591-v31-map.md`。

## 证据索引
- 五包 `PROGRESS.csv`（各 50 行，证据 SHA 组提交递进）
- D32-01 `D3130` 真实截图与双主题截图（`shots/`）
- D32-04 外部接收器/夹具/坐标探针/GDI 采样（`tasks/long-run-v32/drivers/deepseek/`）
- D32-05 候选溯源、运行时、探针、双架构 Invoke、映射与终验（`D3551`–`D3599`）

## 交接
- 代码、证据与候选留本地；Codex 统一联审、共享接线、合并与分发。
- 合并建议：审核 2 个产品文件（`topbar_menu_windows.go`、`chrome_windows.go`）+ 新增 `ui_v32_*` 测试与 `tasks/long-run-v32/drivers/deepseek/*`；
  两条跨线发现（深色对比、Scintilla 名称）由 Codex 在主干裁决。
- Win7 SP1 x86 历史通过记录仅对应 `a2be99f` 候选；本轮新候选需目标机复跑后单独入账。

## 追加验证（本轮重开 D32-04）

- D3522（窗口移动后 FromPoint 同一节点）与 D3523（最小化后命中归属）已由置顶 FromPoint 实测升级为 **PASS(LOCAL)**：
  见 `D32-04/checks/D3522-topmost.log`、`D3522-frompoint-moved.log`、`D3523-frompoint-minimized.log`、`ADDENDUM-D3522-D3523.md`。
- D32-04 因此由 42/8 变为 **44 PASS / 6 PARTIAL**；整线由 205/45 变为 **207 PASS / 43 PARTIAL**。
- 仍未闭环：D3525（遮挡口径需人工前台）、D3465/D3579（系统剪贴板需 SelectionItem+Invoke 驱动能力）。
- 因重开 D32-04，`v32-D32-04-end` 与 `v32-D32-05-start` 已顺延（当前 end04 = start05 = `c605ea0a`），D32-05 的十组证据 SHA 已随之推进。
