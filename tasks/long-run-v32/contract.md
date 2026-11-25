# v32 GLM 执行与交付

## 开工与改动范围

- 核对 `v32-glm` 与 `v32-baseline`，按 G32-01 到 G32-05 依次执行。后包 start 指向前包 end，继续提交在本线当前 HEAD。
- 只改 [所有权清单](ownership.json) 内的非 SQL UI、API、SSH/SFTP、审计、资产、凭据与自有测试夹具。SQL 编辑和结果、共享窗口过程、输入分发、全局状态、依赖及构建配置的缺陷，记录给 Codex，同时继续独立事项。
- 保留默认 GDI、Win7 兼容、只读边界、凭据脱敏和现有文件保护。界面按 [设计规范](../../docs/ui-design-spec.md) 与 [用户原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)。每包给出 [DevTools 参考索引](../long-run-v7/devtools-reference.md) 的实际源码入口和处理理由。
- 复用主线已有回归。v31 的历史分支和封存标签只用来查证。每条旧记录保留原轮次、新覆盖项、实际来源和未验证范围；合成记录用临时数据，回环只使用本次自有夹具。
- 前台步骤仅在独占可操作桌面执行，限定本次测试 PID、HWND、owner 和标题。窗口归属不符、锁屏或桌面被占用时立即停止前台动作，按实际层级记账并继续。像素、输入法、实体按键与读屏按任务书对应环境取证。

## 每五轮交付

先提交本组源码和证据，再提交追加五行的 `PROGRESS.csv`。本组五行引用同一固定证据 SHA，证据路径必须在该提交新增或更新。后组 SHA 应沿提交历史前进。

```csv
Round,Status,Commit,Layer,Evidence,Test,Observation
```

- 状态用 PASS、PARTIAL、BLOCKED。证据层级用 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET。任务注明 LOCAL 或 TARGET 时，PASS 需达到该层级。历史 Win7 x86 用户手测只引用 `a2be99f` 那份候选和确认范围。
- Go 证据执行 `go test -json -count=1` 并引用实际 run/pass 的完整 Test 名。跳过、零匹配、失败与模型抽检分别记录。PARTIAL 给出已覆盖动作、实际缺项和最短复跑条件；同路径与同测试名组合每包只用一次。
- 运行时序用服务端 ACK、真实字节、审计关联 ID 和关闭回执证明。故障回归优先断言原路径、旧文件字节、资源计数与终态；唯一性需要证明预期集合非空且每个 ID 各一次。
- 每组通过 `-Package <ID> -RequireCheckpoint` 后继续。普通进度写入仓库；有环境缺项时保留条件，接着做下一项。会话结束时用 `RESUME.md` 记录下一轮、最近两个检查点 SHA 与复跑命令。

## 包与整线封存

- 每包 `PROGRESS.csv` 恰 50 行，附包 `FINAL.md`、`INTEGRATION.md` 和 `checks/` 或 `shots/`。先提交报告再打 `v32-<包ID>-end`，过包 `-RequireComplete`。
- 最后一包 end 前提交 `reports/glm/v32/FINAL.md`、v31→v32 证据映射以及候选清单。整线 FINAL 的状态计数从 250 行台账生成，标出未达到目标机或真实前台的项。
- 终验运行全量测试、vet、amd64/386 构建与定向回归。候选记录来源 SHA、架构、路径、SHA256、工具链及本机冒烟。用户手工分发，Codex 负责本地审查与合并。
