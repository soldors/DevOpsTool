# C34-05 · INTEGRATION
- 本包为交付与验收包：无可执行候选（Core 为库代码）；候选由 DeepSeek UI 线从同源构建。
- 对外接口清单：exec.Start/Retry/Cancel/ActiveRun；result.BuildOverview/VisibleOverview；export.Prepare/ClassifyTarget；browse Kind/Page；sqltext.Locate。
- 证据入口：`checks/C3801-C3850-core-suite.jsonl`（离线套件）、`C3838/C3839` 构建日志、`C3841`–`C3845` 兼容证据、`C3846`–`C3850` 交接。
- 环境缺项：PG15、PG16、Win7 x86/x64（C34-04 C3788/C3789）、`-race`（缺 gcc）。
