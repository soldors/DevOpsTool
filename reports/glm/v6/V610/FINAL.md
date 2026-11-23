# V610 · G381–G410 最终报告（非 SQL 并发恢复与交付验收）

## 环境

- 分支 `v6-glm`；起 `v6-V610-start`（= V608-end 38ab48b）→ **终 `v6-V610-end`**；Windows 11、96 DPI 实机 + 模拟 120/144、Demo/回环数据
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**
- 本包产品代码零改动（纯终验）；新增 `ui_v6_modules_final_windows_test.go`（5 个跨包终验回归）

## 30 轮要点

- G381–G385：五包对齐、同条件五页对照截图（10 张）、完成条件、状态影响（切模块/缩放/主题不破坏草稿与筛选——新回归）、动作/数据归属矩阵
- G386–G390：API 重放（编辑/保存/受保护/取消全绿）、**发送中切页+切环境+返回**（pending 保持、取消/重发走新环境、草稿不被改写）、失败/超时/取消/成功可见区分、长输入键盘路径（750 字打字 + 120 退格 + 裁剪绘制）、无新增缺陷
- G391–G395：SSH 重放（信任/阻断/重连/多会话）、SFTP 重放（目录/异常/取消/覆盖/结束态）、跨模块会话绑定、门禁提示、回环 vs 外部归档
- G396–G400：追踪/审计翻页/筛选/详情/回焦重放、前插不串行、资产重放、窄窗一致、无跨页回退
- G401–G405：两主题 + 模拟 96/120/144 可读性、重复关闭/窗口关闭异步资源安全（新回归）、凭据屏障（D62/followup/assets.Validate）、零资源路径（新回归）、Codex 优先顺序
- G406–G410：全量门禁（16 包 + 探针 ×4 + 双架构）、150 轮对账（对 tag 核验）、合并清单、结项

## 命令与退出码（G406/G407 实测）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go test ./...` | 0 | 16 包 ok |
| `go vet ./...` | 0 | 干净 |
| `-smoke` / `-paintprobe` / `-keyboardprobe` / `-theme dark -keyboardprobe` / `-theme dark -paintprobe` | 0 | 全 PASS |
| `CGO_ENABLED=0 GOARCH=amd64 / 386 go build` | 0 | X64_OK / X86_OK |
| 五包回放套件合跑（TestV602/604/606/608/610/Followup/D60/D62/D31/D32） | 0 | ok |

## 截图

shots/final-{api,ssh,trace,audit,assets}-light.png、final-{api,assets}-dark.png、final-api-dpi120.png、final-ssh-dpi144.png、final-api-compact.png + batch.ps1。

## 待验（真实环境边界）

| 项 | 复验方式 |
| --- | --- |
| 真实外部 SSH/PostgreSQL 主机 | 授权环境（回环已全覆盖） |
| 下载原生另存为 | 授权桌面（G310） |
| Win7 SP1 实跑 / RDP / 真实 DPI / IME 实输 / 读屏 | 目标设备（双架构产物已建） |
| 跨线 dispatch 接线后 E2E | 见各包 INTEGRATION（V602 G285 / V606 G345 / V608 G374） |
