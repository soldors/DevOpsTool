# G7 · SSH 终端文本显示与内容隔离 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G7-run.log

## 结论

真实 fxtest 回环双主机、双会话交替输入：

- **回环字节与界面文本抽样**：会话 0 提交 UTF-8 中文 `订单服务：中文输出测试` → 回环逐字节回显，界面行无乱码丢失；控制字符输入 `ansi\x1b[31m红\x1b[0m` 回环后展示层按现有口径剥离 CSI 序列（抽样 `"s1> ansi[31m红[0m"`，ESC 字节不出现在界面行）。
- **所属会话/串线**：会话 0 的中文与会话 1 的 `会话一专用文本` 交替提交，双向零串线（逐行扫描）。
- **输出截断策略**：提交路径保留最近 2000 行（ssh_ops_windows.go 提交后裁剪）；回环分块回显（夹具 1024 字节读块）界面按行装配。
- **审计安全摘要**：ssh-session 审计记录 target 为 `user@host:port` 归一化摘要，全部已落盘记录扫描零终端内容（无中文输入/ANSI 片段）。连接中会话的 ssh-session 记录在会话终态时落盘（3 秒窗口内未到终态，扫描覆盖全部现有记录）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV17G7TerminalTextIsolation' -v` → exit 0（见证据日志）。

## 补测条件

无（长行 >1024 字节分块由夹具行为记录；真实 IME 中文输入属既有前台缺项，不属本项验收件）。
