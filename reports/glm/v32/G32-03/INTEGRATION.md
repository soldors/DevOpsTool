# G32-03 INTEGRATION · 集成说明

## 交付物

- `tasks/long-run-v32/drivers/glm/v32-local-sftp-dialog.ps1`：LOCAL 原生对话框矩阵驱动
  （取消零文件 / 覆盖拒绝接受 SHA 对照 / Enter 重开口径记录）。
- `tasks/long-run-v32/drivers/glm/v32-local-terminal-ime.ps1`：LOCAL 终端 IME 组合驱动。
- `cmd/opstool/ui_v32_modules_followup_windows_test.go`：NV32 家族断连负例统一门禁修复。
- `reports/glm/v32/G32-03/checks/`：E1–E10 十组证据；`PROGRESS.csv` 50 行
  （49 PASS + 1 PARTIAL）。

## 与前包衔接

- start = v32-G32-02-end；G32-04 起 start = 本包 end（v32-G32-03-end）。
- Enter 键盘路径结论延续 G32-02：应用键盘路径在 WM_KEYDOWN；WM_CHAR 通道
  仅作输入文本，不承担动作派发（防一次按键双发）。
- G3488 的 Enter 重开缺口与 G32-02 修复同属键盘派发主题，均已记 Codex。

## 机检

每五轮 `-RequireCheckpoint` 退出 0；最终 `G32-03: CHECKPOINT 50/50 PASS=49 PARTIAL=1`。
