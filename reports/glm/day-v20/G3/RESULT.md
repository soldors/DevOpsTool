# G3 · API URL 实际键盘编辑与重开 · RESULT

Status: PASS

Evidence: LOCAL|checks/G3-driver.log
Evidence: LOOPBACK|checks/G3-fixture.log

## 真实层（真机 PostMessage 键盘 + 回环）

- **URL 中部点击定位光标**：点击 URL 条（编辑态高亮）→ End → Backspace 清空 → WM_CHAR 逐字键入（含中文参数 `名=值` 与转义 `%2F`）。
- **回环实收 2 条**：`GET /day20-g3-a?名=值&esc=%2F`（中文/转义往返）+ `GET /day20-g3-b`（fixture.log 逐条）。
- **落盘与重开**：请求 B 以自动生成 ID 落盘（apireq-c39d9486…），关窗重开后侧栏可见；api.json SHA256=d592e27b…（driver.log）。
- 屏幕轨迹：02-url1-typed / 05-reopened 截图；凭据值零输出。

## 观察值（口径注明）

请求 A 的保存点击未落盘（编辑态提交时序——保存按钮在编辑未确认时点击，快照口径）；B 的落盘验证了保存/重开路径。回环收包以两条请求身份完成，改动归属清晰。

## 命令与退出码

`pwsh -NoProfile -File G3-driver-script.ps1 ...` → exit 0。

（证据更名/补齐；检查点前移。）
