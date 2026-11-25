# v32 DeepSeek 执行与交付

## 开工和所有权

- 核对 DeepSeek 专用工作树和 `v32-deepseek-baseline`。五包连续，同一线路后包的 start 等于前包的 end。
- 按 [文件所有权](ownership.json) 修改原生外壳、SQL UI、Scintilla 和实验 UIA。窗口公共过程、公共输入路由、Core SQL／CSV、GLM 模块和依赖配置的跨线问题附最小复现交 Codex。
- 沿用默认 GDI、实验 UIA 默认关闭、只读目标与凭据脱敏。界面对照 [设计规范](../../docs/ui-design-spec.md) 和 [用户指定原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)。参考 [DevTools](../long-run-v7/devtools-reference.md) 的 R01/R03/R05/R07/R09，记录文件和采用理由。
- 自有回环和临时数据用于 SQL 及自动化。前台操作限定本次测试 PID、HWND、owner 与可操作桌面。窗口失配、锁屏或桌面占用时停止前台操作，继续可执行项。

## 状态和取证

- 每五轮提交证据后再追加 `PROGRESS.csv`。列为 `Round,Status,Commit,Layer,Evidence,Test,Observation`。五行引用同一个递进证据 SHA，证据在该提交新增或更新。
- 证据层级沿用 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET。注明 LOCAL 或 TARGET 的轮次至少达到对应实测层级才标 PASS。PARTIAL 写明已经运行的层级、缺项和重跑条件。
- Go 定向证据使用 `go test -json -count=1` 的精确 Test 名。没有 run/pass、跳过或零匹配的用例按实际情况记录。对同一日志使用不同命名用例引用；模型缓存和布局实验注明实际断言。
- v31 的 49 项 PARTIAL 和联审缺项保留原始状态。建立旧轮次、本次证据、实际层级与待验条件的对应表；只有实际复跑证据支持时才更新本轮结论。
- 外部 UIA 证据注明订阅成功、向外部投递、实际接收和事件来源。进程资源采样为零或不可用时记录工具缺项。标准与 Win7 构建、当前机器冒烟以及目标机实跑使用独立结果。

## 封存和交接

- 按 [机检命令](README-deepseek.md) 每五轮过 checkpoint，环境缺项登记后继续。会话结束于中途时保存 `RESUME.md`，记录下一轮、两个最近提交和最短重跑路径。
- 每包交 50 行台账、`FINAL.md`、`INTEGRATION.md` 和对应证据，提交后打 `v32-D32-0N-end`。末包 end 之前提交 `reports/deepseek/v32/FINAL.md`，再过整线 `-RequireComplete`。
- 候选从干净源码构建。清单列出源码 SHA、报告 SHA、架构、完整 SHA256、工具链、文件位置及实际冒烟退出码。保留 Win7 x86 已通过的历史候选范围。代码与证据留本地，Codex 统一联审，用户手工分发。
