# C3597 失败复现脚本

- 脚本：`reports/core/v33/C33-05/fixture/reproduce.ps1`。
- 本次独立输出：`D:/Codes/DevOpsTool/.cache/v33-fixture-independent/C33-05-repro`。
- 当前源码 SHA：`fb1ce312b79ec4604d0ea5bbbabdbde59f07cc88`，原文见 `C3597-source-sha.txt`。
- 启动故障组：6 个命名 pass、0 fail；见 `C3597-startup-failures.jsonl`。
- 生命周期组：6 个命名 pass、0 fail；见 `C3597-lifecycle-terminal-states.jsonl`。
- 权限脱敏组：6 个命名 pass、0 fail；见 `C3597-permission-redaction.jsonl`。
- 运行原文见 `C3597-reproduction-run.txt`。

脚本正常断言错库、断线、角色不符、坏参数、写拒绝、密码脱敏、成功、空结果、失败、取消和超时。这些是被断言的故障场景，不是测试失败。

已知 `connecting` 漏发缺陷：修前源码 `ea43748525f66f103becc34058503cda280a4b0b`，修复提交 `e6b73f815f43762123b6cf1bfc16968acb370f8e`。在只读修前副本中使用 `-ExpectConnectingFailure` 可复现失败；原始修前证据为 `C3561-C3565-lifecycle-matrix-before.jsonl`，修后证据为 `C3561-C3565-lifecycle-matrix.jsonl`。
