# V804 · G591–G620 最终报告（SSH/SFTP 原生另存为与确认闭环）

## 环境
- 分支 `v8-glm`；起 `v8-V804-start`（= V802-end）→ **终 `v8-V804-end`**；fxtest 授权回环（in-process sshd）
- 30 轮：**29 PASS + 1 PARTIAL（G611 原生对话框前台 E2E）+ 0 BLOCKED**

## 交付
- **真实回环下载 E2E**（fxtest + TransferManager，UI 包测试）：中文/空白远端与本地路径、字节+sha256 一致（G614/G603）、显式覆盖/拒绝/原文件保留（G601）、读相位取消不生成目标文件+新代重试（G607/G599/G608）、错 ID/旧代事件丢弃（G453）。
- **可注入另存为方案**（G593/G616）：saveAnyFileDialog 首部 2 行 hook 补丁（INTEGRATION），接线后 startDownload 全链路无头可跑。
- 既有语义复验：进度/未知总长/0 字节（G604）、抽屉开合（G605）、双击单归属（G606）、断线重试（G608）、双会话取消连接数回落（G609）、信任/阻断/焦点（G610）。

## 命令与退出码
`go test ./cmd/opstool/ -run TestV804` 0（4 项）；全量 16 包 0；探针 PASS（前轮）。

## 待验
- 原生对话框前台 E2E（G611 PARTIAL，复现条件与注入路径见 checks/G593-injection.md）。
- 真实外部主机/授权环境（G615 边界记录）。
