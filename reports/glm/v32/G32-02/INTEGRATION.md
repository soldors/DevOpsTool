# G32-02 INTEGRATION · 集成说明

## 交付物

- `cmd/opstool/ui_v32_modules_api_enter_windows_test.go`：Enter 发送接线回归
  （keydown 通道发送 + WM_CHAR 双发防回归负例）。
- `cmd/opstool/ui_v8_modules_api_url_windows.go`：`apiURLKeyDown` 增加 vkReturn
  分支（所有权范围内），`apiURLEnterSend` 助手；未编辑态交回派发链聚焦。
- `tasks/long-run-v32/drivers/glm/v32-local-api-keyboard.ps1`：LOCAL 光标/键盘驱动。
- `tasks/long-run-v32/drivers/glm/v32-local-api-enter-send.ps1`：LOCAL Enter 发送驱动
  （回环 echo 夹具 + keyboardprobe 焦点链导出）。
- `tasks/long-run-v32/drivers/glm/v32-local-api-ime.ps1`：LOCAL 中文组合驱动。
- `reports/glm/v32/G32-02/checks/`：E1–E10 十组证据（JSON 事件流 + 真机转录）。
- `reports/glm/v32/G32-02/PROGRESS.csv`：G3401–G3450 共 50 行。

## 与前包衔接

- start = v32-G32-01-end；G32-03 起 start = 本包 end（v32-G32-02-end）。
- 回环 echo 夹具（V32_SERVE + TestNight31G2Serve）与 keyboardprobe 组合可复用于
  后续包的 API 相关 LOCAL 轮次。
- URL 编辑态 Enter 发送为修后新行为；键盘-only 用户路径：Enter 聚焦 → 输入 →
  Enter 发送；鼠标用户路径不变。

## 机检

每五轮 `-RequireCheckpoint` 退出 0，最终 50/50：`G32-02: CHECKPOINT 50/50 PASS=50`。
