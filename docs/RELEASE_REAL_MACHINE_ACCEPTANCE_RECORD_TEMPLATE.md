# OpsTool 发布前实机破坏性验收记录（模板）

> 复制本文件为 `RELEASE_REAL_MACHINE_ACCEPTANCE_<日期>_<机器>.md` 后填写。`<...>` 全部替换；
> 没有证据的 PASS 一律视为未验，必须写 `FAIL` 或 `BLOCKED`。

## 1. 场次与包指纹

| 字段 | 值 |
|---|---|
| 验收日期/时区 | `<YYYY-MM-DD HH:MM (UTC+08)>` |
| 操作人 / 复核人 | `<name / name>` |
| 机器名 / OS build | `<hostname / Windows 11 24H2 build 26100.xxxx>` |
| 架构 / 内存 / CPU | `<x64 或 x86 / xx GB / ...>` |
| 显示器 | `<数量、分辨率、各自缩放%，是否 RDP>` |
| 语言 / 输入法 | `<zh-CN / Microsoft Pinyin 版本>` |
| 候选提交 `REVISION.txt` | `<40 位 commit>` |
| 发布归档目录 | `<dist\releases\<短码>-<时间戳>\>` |
| 包文件名 | `<OpsTool-Demo-x64.exe / OpsTool-Demo-x86.exe>` |
| x64 `Get-FileHash SHA256` 实测 | `<...>` |
| x86 `Get-FileHash SHA256` 实测 | `<...>` |
| `SHA256SUMS.txt` 两行 | `<x64 原文 / x86 原文>` |
| `-version` x64 / x86 | `<OpsTool v0.9.0 / ...>` |
| 启动前基线 GDI / USER | `<n / n>`（`GetGuiResources(h,0/1)`） |
| 证据根目录 | `<D:\Codes\DevOpsTool\reports\real-machine-<date>\>` |

## 2. 结论总览（每行必填）

| ID | 场景 | 结果 PASS/FAIL/BLOCKED | 用时(s) | GDI 前→后 | USER 前→后 | 证据文件（截图/日志） | 问题号/备注 |
|---|---|---|---:|---:|---:|---|---|
| A0 | 预检/冻结 |  |  |  |  | `preflight.log`、`SHA256SUMS.txt` |  |
| A1 | 跨屏与缩放切换 |  |  |  |  |  |  |
| B1 | 中英文 IME 组合/取消 |  |  |  |  |  |  |
| C1 | RDP/远控剪贴板争用 |  |  |  |  |  |  |
| D1 | 断网→重连 |  |  |  |  |  |  |
| D2 | 强杀→重启→残留清理 |  |  |  |  |  |  |
| E1 | 双架构 amd64/386 启动烟雾 |  |  |  |  | `logs\E1-*` |  |
| F1 | 收尾/恢复/归档 |  |  |  |  |  |  |

**最终判定：`<PASS / FAIL>`**　　判定人：`<...>`　　时间：`<...>`
失败项清单：`<ID + 一句话 + 复现步骤位置>`。
若最终 PASS：全部必检 PASS、A0 预检 PASS、无 BLOCKED 未解决。

## 3. 自动 smoke 原始结果（E1）

| 命令 | 退出码 | 用时(s) | stdout 关键行 | 保存日志 |
|---|---:|---:|---|---|
| x64 `-version` |  |  | `OpsTool v0.9.0` | `logs\E1-x64-version.out` |
| x64 `-smoke -render gdi` |  |  | `PASS SQL completion...` / `PASS Win32 GDI...` | `logs\E1-x64-smoke.out` |
| x64 `-workspace-check` |  |  | `PASS workspace access and isolated live startup` | `logs\E1-x64-ws.out` |
| x86 `-version` |  |  | `OpsTool v0.9.0` | `logs\E1-x86-version.out` |
| x86 `-smoke -render gdi` |  |  | 同上 | `logs\E1-x86-smoke.out` |
| x86 `-workspace-check` |  |  | 同上 | `logs\E1-x86-ws.out` |

执行后 `Get-Process OpsTool-Demo-*` 残留：`<0 个 / 见问题>`。
`%TEMP%\opstool-verification-*` 本次新增：`<0 个 / 见问题>`。

## 4. 逐项证据与观察（必填）

### A0 预检/冻结
- SHA256 比对：`<PASS/FAIL — 实测 x64=... x86=...>`；REVISION：`<...>`；`-version`：`<...>`。
- 当前 OpsTool 进程：`<0>`；显示器/缩放快照：`<...>`；settings/workbench 文件快照：`<数量/大小/备份路径>`。

### A1 跨屏与缩放
- 显示器组合与缩放：`<...>`；跨屏操作：`<左/右、几次>`；`-forcedpi` 值：`<120/144/192>`。
- 观察：顶栏/状态栏/侧栏/查找条/结果网格/对话框：`<...>`
- `-paintprobe`：`RESULT=...`，`gdi-handles ... delta=...`；`-keyboardprobe`：`<...>`。
- 失败现象（截图号/日志）：`<...>`。

### B1 IME
- 输入法/版本：`<...>`；测试字段：`<SQL编辑器/查找条/API URL/对象搜索/终端>`。
- 提交结果（重复/丢字/乱码）：`<...>`；Esc 取消结果：`<候选消失? 查找条仍开? 无半拼音?>`。
- 切窗/切模块后组合残留：`<...>`；`-keyboardprobe`：`<...>`；事件日志：`<...>`。

### C1 剪贴板
- `Set-Clipboard` 哨兵 / `Get-Clipboard -Raw` 对比：`<...>`；成功复制文本长度：`<...>`。
- 争用持锁时长 `<1500ms>`、OpsTool 失败提示：`<...>`、是否 ≤1s 返回：`<...>`、原剪贴板是否保留：`<...>`。
- 释放后重试成功：`<...>`；20 次循环 GDI/USER：`<前→后>`。

### D1 断网重连
- 测试网卡：`<name>`；禁用/恢复时间：`<...>`。
- 看到的状态文案：`<连接意外中断，正在自动重连（1/3）…>`；恢复用时：`<...s>`；`echo after`：`<...>`。
- API 挂起请求分类：`<timeout/failed ...>`；SQL 连接错误：`<...>`。
- ssh_logs 文件名/大小：`<...>`；`history.jsonl` 尾行 JSON：`<PASS/FAIL>`；句柄：`<...>`。

### D2 强杀/恢复
- 强杀方式/PID/time：`<...>`；重启结果：`<PASS/进入/工作区正在使用?>`。
- 残留扫描（文件 glob）：`<无 / 列出>`；是否出现“已自动恢复上次中断的工作区导入”：`<...>`。
- `-workspace-check`：`<PASS/FAIL>`；`history.jsonl` 尾行 parse：`<...>`；重启后 GDI/USER：`<...>`。
- 手工清理了哪些（仅本次 run）：`<...>`。

### E1 双架构
见第 3 节；补充 `-paintprobe` / `-keyboardprobe`（可选）：`<...>`。

### F1 收尾
- 网卡恢复：`<YES>`；缩放恢复：`<YES>`；剪贴板恢复：`<YES>`；无 OpsTool 残留：`<YES>`。
- 归档文件列表：`<preflight.log, auto-smoke.log, record.md, ...>`。
- 未决问题/跟进：`<...>`。

## 5. 复现包（FAIL 时必填）

| 项 | 内容 |
|---|---|
| 失败 ID | `<A1/B1/...>` |
| 最小复现步骤 | `<编号步骤，可直接照做>` |
| 预期 vs 实际 | `<一句话 + 截图/日志文件名>` |
| 复现次数/概率 | `<3/3 或 1/5>` |
| 现场日志/截图路径 | `<...>` |
| 句柄快照（GDI/USER） | `<before→after，来源>` |

## 6. 签字

- 操作人：`<name>`　签名/日期：`<...>`
- 复核人：`<name>`　签名/日期：`<...>`
- 结论：`<PASS / FAIL>`　是否可发布：`<YES / NO>`
- 备注：`<...>`
