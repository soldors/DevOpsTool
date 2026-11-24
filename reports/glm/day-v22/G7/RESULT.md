# G7 · 非 SQL 紧凑页实际键盘触发 · RESULT

Status: PASS

Evidence: INJECT|checks/G7-run.log

## 结论（紧凑 760px，实际 onKeyDown 按键入口）

- **sftp-download Enter 派发**（97cc80c 修复复验）：焦点链定位 → WM_KEYDOWN VK_RETURN → startDownload 真实调用（选址注入命中）。
- **ssh-toggle 缺口复现**：Enter 白名单无 ssh-toggle/sftp-toggle → 不派发（共享入口 interaction_windows.go——最小建议：case 加入 "ssh-toggle","sftp-toggle"，交 Codex）。
- **审计 Esc 回焦**：详情关闭正常。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G7CompactKeyboardDispatch' -v` → exit 0。

## 共享入口建议

interaction_windows.go（Codex 所有权）onKeyDown Enter 白名单补 "ssh-toggle","sftp-toggle"——复现=TestNV22G7CompactKeyboardDispatch (b) 段。
