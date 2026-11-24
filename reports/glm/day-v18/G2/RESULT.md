# G2 · API 窗口真实编辑、认证与送达 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G2-run.log
Evidence: LOOPBACK|checks/G2-run.log
Evidence: LOCAL|checks/G2-driver.log

## 层级说明（注入选址与原生操作区分）

- **LOOPBACK**：认证绑定经真实回环 httptest 送达，两条独立请求 ID（GET r1 / POST r2 体长 7）次序一致；认证头仅记 `Bearer ***（已脱敏）`，保护值不进日志。
- **INJECT**：两条请求落盘（apicfg Store，磁盘真实写入）+ 重开读回，`api.json` 无秘密明文，SHA256 摘要记录（G2-run.log）。
- **LOCAL/真机**：驱动脚本（checks/G2-driver-script.ps1，随证据交付可复跑）启动真实应用 -module api，回环 echo 夹具就绪、应用重启重开截图完成（07-reopened.png）。

## 本轮新增实际观察

- 共用授权桌面冲突实证：真机驱动期间截图捕获到用户正在使用的报表设计器窗口覆盖目标窗（01-api-start/02-url-typed 被前台窗口污染），键盘编辑未落盘（api.json 仅种子数据）——前台操作与用户实机工作互扰，按队列规则转回环/注入层。
- 真机磁盘摘要：`api.json sha256=4ed570f4…44ff4f`（driver.log，种子态基线）。

## 未完成 → PARTIAL

真实键盘逐字编辑 URL、认证弹窗前台绑定、保存按钮前台落盘——需独占桌面复跑（脚本就绪）。

## 补测条件

独占授权前台后复跑 `checks/G2-driver-script.ps1`：URL 条点击聚焦 → WM_CHAR 逐字输入两条 URL → 发送 → 保存 → 杀进程重开校验。回环 echo 夹具（TestDayV18G2Serve）已随本线交付。

（证据补遗：driver.log 更名 G2-driver.log 并补 03-sent 截图。）
