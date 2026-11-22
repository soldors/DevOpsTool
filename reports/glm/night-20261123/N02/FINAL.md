# N02 · G111–G140 最终报告（v5 五页交接收口与交互差异修整）

## 环境与摘要

- Agent：GLM / ZCode（夜间线）；工作目录：`D:\Codes\DevOpsTool\.cache\night-20261123\glm-ui`
- 分支：`night-20261123-glm`；start 引用：`night-20261123-N02-start` = `953467d`；**end 引用：`night-20261123-N02-end`**（SHA 见 CSV 尾行提交）
- 30 轮：**29 PASS + 1 PARTIAL（G132）+ 0 BLOCKED**
- 摘要：采纳 v5 快照与快照后新增；修 3 处真实交互差异（API 请求行窄窗阶梯、URL 压缩间隙、追踪/审计工具条省略优先级）；复核五页门禁/覆盖/可达/截断语义；深色 paintprobe 在夜间 HEAD 由基线 FAIL 转 PASS（3/3 稳定）。

## 30 轮一览

| 轮次 | 状态 | 证据 |
| --- | --- | --- |
| G111 | PASS | checks/G111-snapshot-registry.md（快照/种子/快照后新增逐项登记） |
| G112 | PASS | 采纳 `2027cae` 两文件；go build=0；cmd/opstool 全 ok |
| G113 | PASS | shots/before-{api,ssh,trace,audit,assets}.png（浅色 1440×900 DPI96） |
| G114 | PASS | TestN02G114RequestRowOrderAndFocus + URLZeroWidthDropped；发现 <268 保存不可达→修复 |
| G115 | PASS | TestN02G115SaveAvailabilityGate/SaveFocusLabel；保存可达下探至 196lp（阶梯收缩=后备入口） |
| G116 | PASS | TestN02G116EnvSelectLongNameAndFixed |
| G117 | PASS | TestN02G117DetailsToggleAndClose（单入口保持；重复按钮试验撤销）+ after-api-details-open.png |
| G118 | PASS | TestN02G118LongURLAndSidebarRowsClipped |
| G119 | PASS | TestN02G119APIStateRendering（缺变量/超时/取消/证书） |
| G120 | PASS | URL 压缩间隙修复提交 2fe1ccb |
| G121 | PASS | TestN02G121SSHBodyAnchorsAndMinInput（1440+800） |
| G122 | PASS | TestN02G122LiveGateWithdrawsActions（门禁态 0 命中） |
| G123 | PASS | TestN02G123FingerprintCardLayering（深色+窄窗+多会话置顶） |
| G124 | PASS | TestN02G124SFTPDrawerCoVisible（1440+800 同屏 7 类命中） |
| G125 | PASS | after-ssh{,-dark,-compact,-prompt,-sftp}.png；keyboardprobe SSH 13 区 0 空标签 |
| G126 | PASS | TestN02G126TraceToolbarPriority（<624 标注隐藏/搜索 120..300/门槛 120） |
| G127 | PASS | TestN02G127TraceAuditDetailExposure（detail=脱敏审计消息，无凭据串） |
| G128 | PASS | TestN02G128AuditFilterAndEmptyRecovery |
| G129 | PASS | TestN02G129CompactListFocus（800×600 行命中+选择开 inspector） |
| G130 | PASS | after-trace{,-dark,-compact,-narrow600}.png、after-audit{,-dark,-compact}.png |
| G131 | PASS | TestN02G131AssetFilterActionsUnwired（4+3 行命中；no-op 复现） |
| G132 | **PARTIAL** | TestN02G132AssetFilterEquivalentPath：既有 cycle 本地可用；直接设置语义无本方等效动作，需 Codex 2 case（INTEGRATION 最小补丁） |
| G133 | PASS | TestN02G133AssetCardsBeyondFirstScreen（24 项截断=网格容量；筛选恢复） |
| G134 | PASS | TestN02G134AssetSelectEditNew（6 卡详情/打开/新建；选择语义） |
| G135 | PASS | TestN02G135AssetCardOverflowBounds + after-assets-{wide,compact,narrow}.png |
| G136 | PASS | checks/G136-layout-diff-stats.md（逐页差异统计+共享裁决） |
| G137 | PASS | dpi120-{api,assets,trace-dark}、dpi144-{api,ssh}.png（模拟 DPI，1700×1000 客户区） |
| G138 | PASS | smoke/paintprobe/keyboardprobe PASS；深色 paintprobe 3/3 PASS（delta=0，基线 FAIL 已消除）；go test ./... 16 包 ok；go vet 干净 |
| G139 | PASS | checks/G139-harvest-status.md（采收路径/来源提交/剩余变更） |
| G140 | PASS | 本报告 + INTEGRATION.md + PROGRESS.csv + 29 张截图；N02-end 标签 |

## 测试命令与退出码（G138 实测，夜间 HEAD）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | 干净 |
| `go test ./...` | 0 | 16 包 ok（cmd/opstool 含 14 个新夜间测试） |
| `-render gdi -smoke` | 0 | PASS |
| `-render gdi -paintprobe` | 0 | RESULT=PASS（句柄 delta=-1） |
| `-render gdi -keyboardprobe` | 0 | RESULT=PASS（六模块 0 空标签） |
| `-render gdi -theme dark -paintprobe` ×3 | 0 | RESULT=PASS ×3（blank-cursor delta=0） |

## 截图与样本条件

- 全部为 Demo 数据；捕获脚本沿用 `reports/codex/v4/capture.ps1`；每张输出行标注 模块/主题/客户区/DPI；Windows 11 宿主，96 DPI 实机 + `-forcedpi` 模拟 120/144（模拟缩放，实机待验）。
- 改前 5 张（G113）→ 改后 24 张（五页浅色/深色/紧凑/窄窗/状态/DPI）。

## 待验与影响

| 项 | 状态 | 影响 |
| --- | --- | --- |
| G132 资产分类/环境行点击 | PARTIAL | Codex 合并 2 个 dispatch case 后可用；不影响其余资产交互 |
| 资产卡片滚轮滚动 | 建议已登记 | 超首屏用筛选或收窄范围；wheel 路由待 Codex |
| 实机 Win7/10/11、RDP、IME、真实 DPI | 待实机 | 模拟 DPI 锚点计算已验证；Win7 需 Win7 SDK 包构建复验 |
| 深色 paintprobe 归因 | 提请复核 | 基线 FAIL → 夜间 PASS，归因于页头移除；Codex 复核确认 |
