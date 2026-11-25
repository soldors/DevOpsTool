# v31 执行与交付

## 基线和分工

1. 在任务书指定工作树确认分支、`v31-baseline` 和工作区状态。第一包的 start 等于派发标签，后一包的 start 等于前一包的 end。接力沿用已提交检查点。
2. Core 负责 PostgreSQL 与数据服务、SQL 分词、结果和 CSV。DeepSeek 负责原生外壳、SQL UI、Scintilla 和实验 UIA。GLM 负责 API、SSH/SFTP、审计、追踪及资产。共同窗口过程、公共输入路由、全局状态、构建配置和依赖交 Codex。参照 `ownership.json` 中的实际路径。越界发现附最小复现、接口契约、建议 diff 和影响面，继续其他任务。
3. 保留只读 SQL、凭据脱敏、默认 GDI、实验 UIA 默认状态及现行文件保护。界面按 [设计规范](../../docs/ui-design-spec.md)、[用户指定 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) 和主线裁决。参考已核对的 `D:/Codes/DevTools/db_ops_studio_ui @ 8970b93`，在 FINAL 写具体文件和函数及采用理由。 [参考索引](../long-run-v7/devtools-reference.md)
4. 网络夹具在授权的本地回环，数据用合成样本和独立目录。前台自动化仅操作本次测试进程，验证 PID、HWND、owner 和适用标题。桌面被占用、锁屏、目标不匹配或不可操作时停止前台步骤，改做可独立验证的工作。系统剪贴板、实体按键、实际 IME 与读屏取证使用专用桌面。

## 每 5 轮的证据

- 按逐轮任务执行实际动作与断言。确有缺陷时从正常入口复现、修复并补回归。已有覆盖可复用测试，并在本轮基线复跑对应断言。
- 先提交本组源码和证据，再提交追加五行的 `PROGRESS.csv`。五行引用同一个证据提交，下一组使用更新的提交。每行证据必须在所引用提交新增或更新。同一份 Go JSON 日志可被同组多个不同命名用例引用，逐轮写明输入、观察和对应断言。
- CSV 列为 `Round,Status,Commit,Layer,Evidence,Test,Observation`。状态用 `PASS`、`PARTIAL`、`BLOCKED`。证据层级用 `SOURCE`、`BUILD`、`INJECT`、`LOOPBACK`、`SIM_DPI`、`LOCAL` 或 `TARGET`。路径相对包目录，放在 `checks/` 或 `shots/`。观察字段写实际结果，环境缺项写缺什么、已覆盖到哪一层和如何补测。
- Go 定向测试用 `go test -json -count=1` 保存日志，`Test` 填精确测试或子测试名。收件核对同名测试的 `run` 与 `pass`，零匹配、跳过或失败均不能证明 PASS。实机、构建、指标、源码对照等证据可留空 `Test`，用真实记录支持实际结论。
- 逐轮表标 `LOCAL` 时，PASS 至少需要当前机真实操作；标 `TARGET` 时需要指定目标环境。Win7 SP1 x86 已有用户首轮通过记录，按该候选和确认范围引用。Win7 x64、独立 Win10、异 DPI、RDP、真实 IME、Narrator、原生对话框和实体按键各自取证。

```csv
Round,Status,Commit,Layer,Evidence,Test,Observation
C3101,PARTIAL,实际证据提交,SOURCE,checks/C3101.md,,已定位入口；缺少指定运行环境，记录了复跑命令
```

## 每包与整线收口

- 报告目录 `reports/<agent>/v31/<包ID>/` 保存 `PROGRESS.csv`、`FINAL.md`、`INTEGRATION.md`、`checks/` 或 `shots/`。本包先建 `v31-<包ID>-start`，50 轮及包报告提交后建 `v31-<包ID>-end`。
- 每 5 轮跑 `-Package <包ID> -RequireCheckpoint`。每包尾跑 `-Package <包ID> -RequireComplete`。每条线结束时跑 `-Agent <线路名> -RequireComplete`。整线汇总 `reports/<agent>/v31/FINAL.md` 在第五包 end 前提交。未完成时写 `RESUME.md`，注明下一轮、两个最近 SHA、环境缺项和复跑命令。
- 包报告给出实际修复、证据及剩余项。整线末复跑全量测试、vet、x64/x86 构建及相关回环、探针。可用时保留 Win7 构建，候选带来源提交、架构、SHA256 和当前机冒烟结果。生成物留本地，Git 交接保留可复跑脚本和证据。
- 批次之间根据检查点继续，普通进度记入仓库。环境或权限缺项按事实登记并继续其他轮次。原始证据由 Codex 联审、接线和合并。
