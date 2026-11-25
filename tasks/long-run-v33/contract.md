# v33 三线执行约定

## 启用与分工

- Core 的前置是 v31 Core 五包。DeepSeek 的前置是 v32 DeepSeek 五包。GLM 的前置是 v32 独立修复仓库五包。Codex 核对前置 `-RequireComplete` 和联审结论，再从审定主线建立该线工作树。
- 首包 start 等于 `v33-<线路>-baseline`，后包 start 等于前包 end。公共窗口过程、共享输入路由、全局状态和依赖由 Codex 处理。按 [所有权](ownership.json) 工作，跨线缺口提供最小复现。其余线路尚未交付时继续使用已公开的现有接口。
- 原型和样式按 [界面规范](../../docs/ui-design-spec.md) 与 [用户指定原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)，沿用默认 GDI、实验 UIA 默认关闭、只读执行、凭据脱敏和现有文件保护。前台操作限定本次自有窗口和独占环境，协议使用合成数据与授权回环。

## 交付与收件

- 每包交付用户可观察的功能或恢复路径。已具备的行为可复用真实入口与现有测试，并记录实际断言。发现缺陷时交最小复现、修复、反例和回归。工作区、证据和候选都应对应实际源码与操作。
- 先提交五轮源码与证据，再提交追加五行的 `PROGRESS.csv`。字段为 `Round,Status,Commit,Layer,Evidence,Test,Observation`。同组引用固定证据 SHA，证据文件在该提交内新增或更新。
- Go 证据使用 `go test -json -count=1` 的实际 `run`／`pass` 和精确用例名。证据层级用 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET。要求 LOCAL 或 TARGET 的轮次按真实环境分类。环境缺失标 PARTIAL，写已验证范围和复跑条件。
- 每五轮通过 `-RequireCheckpoint` 后继续。完成 50 轮并提交 FINAL、INTEGRATION 后打 end，再过包 `-RequireComplete`。会话到边界时写 RESUME，记录最后两个检查点、当前 SHA 和下一轮。末包 end 前提交整线 FINAL。
- 整线验收包含全量测试、vet、双架构和适用回环及探针。候选记录源码 SHA、架构、完整 SHA256、工具链和冒烟退出码。分发由用户处理。
