# OpsTool v31 · DeepSeek 整线 FINAL

工作树 `D:\Codes\DevOpsTool\.cache\long-run-v31\deepseek-ui` · 分支 `v31-deepseek`
派发标签 `v31-baseline` = `5e55a30b` · 产品基线 `bf5bc4961321e0f62b6f4bdccc79f4013960603c`

## 五包 250 轮状态（201 PASS / 49 PARTIAL / 0 BLOCKED）

| 包 | 轮次 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| D31-01 Windows 原生外壳、首帧与视觉对齐 | D3101–D3150 | 38 | 12 | 0 |
| D31-02 SQL 编辑工作流、查找与真实 IME | D3151–D3200 | 40 | 10 | 0 |
| D31-03 SQL 结果导航、原生导出与历史 | D3201–D3250 | 43 | 7 | 0 |
| D31-04 实验 UIA、读屏与 GDI 资源 | D3251–D3300 | 38 | 12 | 0 |
| D31-05 原生 SQL 候选与手测收口 | D3301–D3350 | 42 | 8 | 0 |
| **合计** | **250** | **201** | **49** | **0** |

## 实际产品改动（2 处，均有修前复现）
1. `cmd/opstool/font_windows.go pickAvailable`：installed 非空且 stack 为空时 `stack[len-1]` 越界 panic；
   增加 `len(stack)==0 → "Segoe UI"` 守卫。（D31-01 D3122）
2. `cmd/opstool/chrome_windows.go paintFrame`：缩放重排后焦点区顺序变化导致打开查找时键盘焦点离开
   `sql-find-input`；改为在无 focusAfterPaint 且查找打开时保留前一帧查找输入焦点。（D31-01 D3118–D3120）

其余为新增测试（`cmd/opstool/ui_v31_sql_*`、`ui_v31_shell_*`、`ui_v31_a11y_*`）与报告证据，无其他行为变更。

## 测试 / 静态检查 / 构建
- `go test ./... -count=1` = ok（exit 0）
- `go vet ./...` = 0
- x64 `go build ./...` = 0；x86 `go build ./...` = 0
- `go run ./cmd/opstool -render gdi -paintprobe` = RESULT=PASS（空白悬停 delta=0，GDI 无泄漏）
- `-keyboardprobe` = RESULT=PASS

## 候选（源码 SHA `bf5bc496`，二进制留本地 dist，不进 Git）
| 候选 | 架构 | SHA256 | 当前机冒烟 |
| --- | --- | --- | --- |
| v31-win-x64.exe | x86-64 | 7375A45980A8C71EAAD09808A4D8D10565063F26C04A74EFDD0EC6BC74BFE855 | exit0 |
| v31-win-x86.exe | i386 | C8FD107CB4184486D2E57B06065969E93F27FA26C6F66E3F55D1CFBA83AEB41E | exit0 |
| OpsTool-Win7-x64.exe | x86-64 | 94DE295219CF75F5FB834A4DD1ACCBE593AD671FDD76BBB402F6CE2E261A32D6 | exit0 |
| OpsTool-Win7-x86.exe | i386 | F56FBF7C23CA98F2BB4F9E2F9FEA4D4A1ACE396842117D4B88FB2CFF637DB31F | exit0 |

离线校验脚本：`tasks/long-run-v31/drivers/deepseek/verify_candidate.ps1`
（OK=0 / MISSING=3 / HASH_MISMATCH=4 / ARCH_MISMATCH=5 / SMOKE_FAIL=6 / SMOKE_TIMEOUT=7）

## 实机缺项（49 项 PARTIAL，全部为环境缺项，非产品缺陷）
- 独立目标机：Win7 SP1 x64、Win10（Win7 SP1 x86 仅沿用用户首轮记录，新 SHA 待复跑）。
- 原生前台：另存为四路径（取消/拒绝/接受/Enter 重开）、系统剪贴板独立读回、实体键。
- 真实 IME（微软拼音）候选锚点与提交；Narrator / Inspect 实际播报。
- 异 DPI 双屏拖动、RDP 断开重连、外部 UIA 客户端 Bounds/FromPoint/遮挡场景。
- 复跑条件与手册见 D31-05 `checks/D3347-gaps-retry.md`、`D3311`–`D3319`。

## 参考实现（db_ops_studio_ui @ 8970b93）
- R01 资源树/目录身份；R03 宽表与行身份/可见索引；R05 编辑器状态与查找恢复；R07 无障碍 provider 与事件；R09 窗口/标题栏/DPI。
- 具体采用点见各包 FINAL 与 `D3345-prototype-diff.md`。

## 交接
- 五包 start/end 标签：`v31-D31-01-start`=`5e55a30b` … `v31-D31-05-end`（见 `D3342-chain.log`）。
- 代码、证据、候选留本地；Codex 统一审核、共享接线、合并与回归；分发由用户处理。
- 合并建议：仅需审核 2 个产品文件 + 新增 `ui_v31_*` 测试；reports 全量保留。
