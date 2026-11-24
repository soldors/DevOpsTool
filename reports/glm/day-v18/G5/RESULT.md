# G5 · 实际审计检索与系统摘要复制 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G5-driver.log
Evidence: LOCAL|checks/G5-clipboard.txt
Evidence: INJECT|checks/G5-inject-run.log

## 真实层（真机 + 回环 + 独立进程读回）

- **回环操作生成审计**：真实应用连 fxtest 回环 SSH → 真实 SFTP 下载完成 → history.jsonl 落 2 条：`sftp-download/succeeded`（refId=xfers-…，bytes=19）+ `ssh-session/closed`（G5 驱动日志与 history.jsonl 逐条对照）。
- **重开**：实例 1 WM_CLOSE 退出 code 0 → 实例 2 以 audit 模块重开同数据目录（02-audit-reopened.png）。
- **检索**：点击搜索框 → 键入 `sftp` → 列表过滤命中（03-searched.png）。
- **窗口选择 + 复制**：点击首行 → 详情抽屉（04-detail-open.png）→ 复制摘要按钮。
- **独立进程读回系统剪贴板**：`Get-Clipboard` = `审计 11:24:07 · SFTP · sftp-download · 127.0.0.1:6357 · 成功 · 11 ms`（clipboard.txt）——与 history.jsonl 事件归属一致（target/动作/状态/耗时），格式与注入层一致，无秘密字段。

## 注入层

`TestNV18G5AuditCopySummaryMasked`：注入剪贴板捕获 → 摘要格式（审计 时间·模块·动作·目标·状态·耗时）+ 控制字符清洗 + 无 password/secret 字段 + 检索命中 1 条。

## 补测条件

无（真机对话框出现时由 UIA 驱动"保存"完成真实下载；复跑脚本 checks/G5-driver-script.ps1）。

（证据补遗：日志更名对齐 Evidence 引用。）

（证据补遗：clipboard.txt 补交。）

（检查点前移至当前 HEAD：全部 Evidence 文件就位。）

（检查点：G5-clipboard.txt 同步更新。）
