# night-v30 执行约定

1. 从派发标签开工，先核对分支、HEAD、工作树及 `ownership.json`。三线均使用 `f210da4` 产品版本。day-v28、day-v29 的后续提交还在各自分支，夜间直接使用新工作树；按需只读查阅原始证据。
2. 一条线路两轮连续执行，两轮各 15 主、15 候补。每 5 个实际处理的任务留一个批次索引，并复用同批夹具及相应测试。前五个主任务优先，能独立做的候补可以填补环境等待时间。已取得足够证据的正常行为用定向复跑结项；确有缺陷才增加产品改动与回归。
3. 先完成可操作的工作，再登记缺口。目标机、专用前台、授权、工具链或跨线产品选择暂不可用时，记录 `PARTIAL` 或 `BLOCKED`、适用范围、复现、下次所需条件，继续下一个独立任务。正常的本线实现取既有契约；涉及产品语义变化、越界或需要人类确认的动作留给 Codex。
4. 全程静默交付。进度、错误、问题、建议与每次接力都写入 `reports/<agent>/night-v30/`。后台夹具仅使用本应用自有进程、临时目录、合成数据与授权本地回环。公共桌面被占用、锁定或归属无法确认时，结束前台步骤。保留审计数据脱敏，只使用本地 Git 提交交接。
5. 每项独立提交 `<ID>/RESULT.md` 和该项新增证据。状态行使用 `Status: PASS`、`Status: PARTIAL` 或 `Status: BLOCKED`。证据行用 `Evidence: 层级|checks/文件` 或 `Evidence: 层级|shots/文件`，层级为 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET。每项的证据写清实际命令、退出码、环境与断言。机器检查的 READY 专指可收件。
6. 一轮结束时提交 `ROUND-1.md` 或 `ROUND-2.md`，列起止 SHA、实际进度、测试与下一任务。每轮末运行 `go test ./...`、`go vet ./...` 和 x64/x86 构建；未做到的检查单独登记。夜间可继续时从实际 HEAD 原地进入下一轮。
7. 收尾写 `FINAL.md`，列每项状态与 SHA、累积实际改动、失败及缺项、跨线事项与复跑方式。受会话预算限制时写 `RESUME.md`，至少列最后已验证提交、下一未完成任务、剩余工作与当前环境。尚未执行的任务留在计划和续跑清单。

参考用户提供的 `D:/Codes/DevTools/db_ops_studio_ui`。按 [参考索引](../long-run-v7/devtools-reference.md) 选对应源码，报告记具体参考的文件或函数。界面以本项目的 [设计规范](../../docs/ui-design-spec.md) 与指定原型为准。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue night-v30 -Agent Core -Task C1
```

GLM 换为 `-Agent GLM -Task G1`，DeepSeek 换为 `-Agent DeepSeek -Task D1`。
