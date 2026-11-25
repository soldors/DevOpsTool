# v32 DeepSeek · 追加验证（Addendum）：D3522 / D3523 / D3525 / D3465 / D3579

> 背景：整线已封存（`v32-D32-05-end`、`-Agent DeepSeek -RequireComplete` RC 0）。本文件是对 5 项本机可尝试缺项的**追加验证**，
> **不改动已封存台账的状态**（改状态需重开对应包并重写 start/end 链，属 Codex/用户的验收决策）。

## 结论一览

| 轮次 | 原状态 | 追加验证结果 | 建议 |
| --- | --- | --- | --- |
| D3522 窗口移动后 FromPoint 找到同一节点 | PARTIAL | **已取得完整证据（LOCAL）** | 具备升级为 PASS 的条件 |
| D3523 最小化后 FromPoint 与可见节点归属 | PARTIAL | **已取得完整证据（LOCAL）** | 具备升级为 PASS 的条件 |
| D3525 部分遮挡时 FromPoint 行为 | PARTIAL | 仍 PARTIAL | 非独占桌面下 z 序/命中口径不可控，需人工遮挡 |
| D3465 系统剪贴板独立进程读回 | PARTIAL | 仍 PARTIAL | 需实体复制（或扩展 UIA Invoke 选择行+复制） |
| D3579 系统剪贴板与焦点恢复 | PARTIAL | 仍 PARTIAL | 同上 |

## D3522 证据（PASS 级）
脚本：`tasks/long-run-v32/drivers/deepseek/uia_frompoint_topmost.ps1`（产品置顶后取点，不注入键鼠）
- 产品 pid=50848，窗口 `[287,176,1420,843]`，ROOT `rt=[42,13240590]`。
- 取样点 (472,199) → `from_point pid=50848`，命中 `name="SQL 工作台" ct=50019 rt=[42,13240590,4,1] bounds=[433,176,511,222]`。
- 移动窗口到 `[447,266,1580,933]` 后，新取样点 (632,289) → 同一节点 `rt=[42,13240590,4,1]`，bounds 平移为 `[593,266,671,312]`。
日志：`reports/deepseek/v32/D32-04/checks/D3522-topmost.log`、`D3522-frompoint-topmost.log`、`D3522-frompoint-moved.log`。

## D3523 证据（PASS 级）
- 最小化后对同一屏幕点取点 → 返回 **另一个进程** `pid=52868`（非产品 50848），说明最小化节点不再参与命中；
  产品自身的 `rt` 仍为 `[42,13240590]`（身份未被替换）。
日志：`reports/deepseek/v32/D32-04/checks/D3523-frompoint-minimized.log`。

## D3525 追加尝试（仍 PARTIAL）
- 尝试一（自有 fixture 覆盖）：fixture 置顶且 `visible=True`、矩形 `[347,583,667,803]` 覆盖取样点，但 FromPoint 仍返回产品 A。
- 尝试二（第二产品实例覆盖）：第二个实例 `pid=63404` 置顶、矩形 `[347,583,1107,1103]` 覆盖取样点，FromPoint 仍返回 A（`pid=58796`）。
- 判断：UIA `ElementFromPoint` 在本桌面组合下对“同进程/无 provider 的遮挡窗”不按 z 序返回；遮挡口径需在人工控制的前台桌面复核。
日志：`D3525-occlusion-run.log`、`D3525-covered.log`、`D3525-uncovered.log`、`D3525-uncovered-again.log`、`D3525-fixture.log`、`D3525-second.log`。

## D3465 / D3579 追加尝试（仍 PARTIAL）
- 现有 UIA 外部客户端只实现了 Run/Stop 的 `--invoke`；复制按钮需要“先选中结果行再 Invoke 复制”，
  涉及 SelectionItem/InvokePattern 组合，本轮未实现（属新增驱动能力）。
- 现状证据仍为注入路径：`TestV32OriginalValueKinds`、`TestV32ClipboardFailThenRetry`、`TestV32InterleavedTabsCopyNoCross`、`TestV32CtrlCIsolatedFromInputFocus`。
- 建议：后续为接收器增加 `--invoke-name <name>`（含 SelectionItem），即可在无实体输入条件下完成真实系统剪贴板读回。

## 升级方式（若批准重开封存）
1. 为 D32-04 追加证据提交（本文件所列日志），将 D3522/D3523 行改为 PASS、证据指向该提交；
2. 重打 `v32-D32-04-end` 到新的包尾提交，并顺延 `v32-D32-05-start`；
3. 重跑 `-Package D32-04 -RequireComplete` 与 `-Agent DeepSeek -RequireComplete`。
风险：会改写已交付的封存链（D32-04 end / D32-05 start 标签与后续证据 SHA 引用），故本轮未擅自执行。
