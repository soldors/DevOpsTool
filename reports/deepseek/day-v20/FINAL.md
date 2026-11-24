# day-v20 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `day-v20-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\day-v20\deepseek-ui`。
- 源码起 SHA：`day-v20-follow-up-base` = `a5b2af6`（基于 day-v19 集成 `901fbe6`）。
- 源码止 SHA（HEAD）：`4334aa6`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + VS2022 MSVC（原生对照）；嵌入式 PG16 回环；外部 UIA 客户端。**缺：独占授权前台、真实交互焦点终端（阳性对照）、独立 Win7 SP1/Win10 目标机**。实验 UIA 默认关。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | UIA 属性通知双架构调用验证 | **PASS** | `8f43047` | 原生 C++ 对照(x64/x86 S_OK) + Go 双架构 S_OK；VARIANT 按值/VARIANT_TRUE=-1/结构4参 |
| D2 | 事件 provider 引用与窗口结束 | **PASS** | `07e6016` | 20 轮开/关 pinned 基线 0→0 无泄漏；外部持有正确 |
| D3 | 结构事件与重复通知处理 | **PASS** | `3fd068a` | 专用 4 参 + 父 provider + RuntimeID + 零重复；双架构 S_OK |
| D4 | UIA 真实接收双架构矩阵 | PARTIAL | `802bb11` | 双架构订阅 ok；plan/no-op PASS；接收 0 无阳性对照 |
| D5 | SQL 导出真实对话框与关闭回焦 | PARTIAL | `3b05c68` | 导出管道 4 用例+回环+锚点；原生前台缺 |
| D6 | UIA API 不可用与 GDI 回退 | **PASS** | `f51273e` | 不可用返回 E_INVALIDARG 安全；默认不触发；GDI 104→103 无回归 |
| D7 | Win7 x86 独立目标机补测 | PARTIAL | `78977c0` | Win7 x86 候选 SHA+LOCAL 冒烟；目标机缺 |
| D8 | IME 与焦点竞争回归 | PARTIAL | `deb286c` | 提交一次/失焦不提交/连续单次提交 INJECT；真实 IME 前台缺 |
| D9 | 高精度数值排序与结果显示对照 | **PASS** | `f15e16e` | 显示精确；**共有 CompareCells float64 精度丢失复现交 Codex** |
| D10 | SQL 历史详情与主题工作区 | **PASS** | `4334aa6` | 浅深主题+紧凑+键盘关闭+长文本前插 INJECT + 浅深截图 |

**6 PASS / 4 PARTIAL / 0 BLOCKED。**

## 真实缺陷 / 修复（本线所有权）

- **D1 修复 day-v19 ABI 三处缺陷**（联审）：①VARIANT 按值调用（原传指针）——x64 用指针到拷贝、x86 用 `syscall.SyscallN` 4+4 dword 还原 stdcall 按值压栈；②BOOL 用 `VARIANT_TRUE=-1`（原写 1）；③结构事件改专用 4 参 `UiaRaiseStructureChangedEvent`。**原生 C++ 对照 + Go 双架构实测均 S_OK**。文件：`ui_v20_a11y_notify_windows.go` + `_variant_{amd64,386}.go` + `_call_{amd64,386}.go`。
- **D2 修复 provider 缓存泄漏**：事件 provider 缓存显式引用，关窗 `closeUIARoot` 释放；20 轮基线无泄漏。文件：`ui_v20_a11y_provider_windows.go` + `ui_v11/u_v10` 接入。
- **D3 结构事件专用 API**：父 provider 归属 + RuntimeID + 零重复。文件：`ui_v20_a11y_structure_windows.go`。
- **D4 接线**：`ui_v20_a11y_publish_windows.go` + `ui_v11 publish` 钩子（UiaClientsAreListening 门禁 + recover，默认关）。

## 交 Codex（共享 / 最小复现）

- **D9 共有 result 比较精度缺陷**（`internal/core/result.CompareCells`→`parseNumeric` 用 `strconv.ParseFloat(...,64)`）：`CompareCells("9007199254740993","9007199254740992")==0`（2^53+1==2^53）、`("0.10000000000000001","0.1")==0`。复现：`go test ./cmd/opstool/ -run TestD20SharedCompareBigIntPrecisionRepro -v`。建议改精确十进制（big.Rat/big.Float/apd）比较。**本线未改共有代码**。
- 无其他共享路由/状态/核心服务改动。

## 待实机 / 环境缺项（决定 PARTIAL）

- **交互终端阳性对照**（D4 接收矩阵：真实焦点迁移 + `UiaClientsAreListening=true`，接线已完成、脚本 `D4/checks/D4-reception.ps1` 可复跑）。
- **独占授权前台**（D5 原生另存为模态+回焦；D8 真实微软拼音前台组合）。
- **独立 Win7 SP1 / Win10 目标机**（D7 冷启/编辑/关闭再启）。
- 系统剪贴板仅授权独占显式启用；仅测本测试窗口/合成数据。

## 命令与退出码（抽）

```
GOARCH=amd64 go test ./cmd/opstool/ -run 'TestD20VariantLayoutMatchesNative|TestD20RaisePropertyBoolSOK|TestD20RaiseStructureFromRootSOK|TestD20EventProviderCacheReleasesOnClose|TestD20NotifyUnavailableSafe|TestD20SharedCompareNormalOk' -v   # 0
GOARCH=386   go test ./cmd/opstool/ -run 'TestD20VariantLayoutMatchesNative|TestD20RaisePropertyNameSOK|TestD20RaiseStructureSOK' -v   # 0
GOARCH=amd64/386 go build ./...                                                                                                    # 0
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency                            # 0
```

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v20 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据留本地分支 `day-v20-deepseek`（HEAD `4334aa6`），未推送/未发布；由 Codex 本地联审合并、用户转发。
