# v13 · 两条线各八包长任务

2026-11-24。共同起点 `68f32bdb2e43cb6748b5e9fa2fe2560e8a30804b`，派发基线 `v13-ui-baseline`。两线各 8 包，每包 50 轮，共 800 个编号工作项。每条线按顺序完成，可分别在自己的工作树执行。 [v12 联审](../long-run-v12/integration-review.md)

| Agent | 隔离工作树 | 分支 | 总提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v13\deepseek-ui` | `v13-deepseek` | [复制整线提示词](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v13\glm-modules` | `v13-glm` | [复制整线提示词](prompt-glm.txt) |

| 包 | Agent | 轮次 | 主题 | 前置 | 入口 |
| --- | --- | --- | --- | --- | --- |
| V1301 | DeepSeek | D1711–D1760 | Windows 实机矩阵与 Win7 兼容收口 | 任务基线 | [逐轮任务](V1301.md) · [单包提示词](prompt-V1301.txt) |
| V1302 | GLM / ZCode | G1711–G1760 | API 请求编辑、草稿归属及实际重开 | 任务基线 | [逐轮任务](V1302.md) · [单包提示词](prompt-V1302.txt) |
| V1303 | DeepSeek | D1761–D1810 | 跨 DPI、原型像素和重绘体验 | V1301 | [逐轮任务](V1303.md) · [单包提示词](prompt-V1303.txt) |
| V1304 | GLM / ZCode | G1761–G1810 | API 受保护请求、响应归属与故障恢复 | V1302 | [逐轮任务](V1304.md) · [单包提示词](prompt-V1304.txt) |
| V1305 | DeepSeek | D1811–D1860 | UIA 读屏、状态通知与窗口生命周期 | V1303 | [逐轮任务](V1305.md) · [单包提示词](prompt-V1305.txt) |
| V1306 | GLM / ZCode | G1811–G1860 | SSH 信任、终端多会话与重连退出 | V1304 | [逐轮任务](V1306.md) · [单包提示词](prompt-V1306.txt) |
| V1307 | DeepSeek | D1861–D1910 | 中文 IME 和原生编辑焦点 | V1305 | [逐轮任务](V1307.md) · [单包提示词](prompt-V1307.txt) |
| V1308 | GLM / ZCode | G1861–G1910 | SFTP 原生另存为、文件原子性与断线恢复 | V1306 | [逐轮任务](V1308.md) · [单包提示词](prompt-V1308.txt) |
| V1309 | DeepSeek | D1911–D1960 | SQL 目标绑定、取消与会话复原 | V1307 | [逐轮任务](V1309.md) · [单包提示词](prompt-V1309.txt) |
| V1310 | GLM / ZCode | G1911–G1960 | 本地审计追踪、旧记录重开与真实剪贴板 | V1308 | [逐轮任务](V1310.md) · [单包提示词](prompt-V1310.txt) |
| V1311 | DeepSeek | D1961–D2010 | 10k 宽表、CSV 原生保存与文件一致性 | V1309 | [逐轮任务](V1311.md) · [单包提示词](prompt-V1311.txt) |
| V1312 | GLM / ZCode | G1961–G2010 | 资产真实连接、数据迁移和故障回滚 | V1310 | [逐轮任务](V1312.md) · [单包提示词](prompt-V1312.txt) |
| V1313 | DeepSeek | D2011–D2060 | 窗口冷启动、恢复与关闭资源清理 | V1311 | [逐轮任务](V1313.md) · [单包提示词](prompt-V1313.txt) |
| V1314 | GLM / ZCode | G2011–G2060 | 六模块并发关窗与故障演练 | V1312 | [逐轮任务](V1314.md) · [单包提示词](prompt-V1314.txt) |
| V1315 | DeepSeek | D2061–D2110 | 标准与 Win7 候选构建和发布验收 | V1313 | [逐轮任务](V1315.md) · [单包提示词](prompt-V1315.txt) |
| V1316 | GLM / ZCode | G2061–G2110 | 非 SQL 发布候选、支持矩阵与最终交接 | V1314 | [逐轮任务](V1316.md) · [单包提示词](prompt-V1316.txt) |

## 收件

实际提交核对及候选结果见 [v13 联审](integration-review.md)。

复制该线总提示词即可开始八包。开工记录实际授权的桌面、独立 Win7/Win10、缩放、读屏/IME 和回环库可用性。缺目标环境的轮次按实际结果标记并继续。

每五轮在自己的工作树提交证据，使用 [台账生成工具](write-progress-group.ps1) 或标准 CSV 追加五行。以 `-Package V1301 -RequireCheckpoint` 检查当前组；该包完成后用 `-Package V1301 -RequireComplete`，通过后进入下一包。单线收件 `pwsh -NoProfile -File .\tasks\long-run-v13\status.ps1 -Agent DeepSeek -RequireComplete`，GLM 将 Agent 改为 `GLM`。两条线交齐后由 Codex 联审复测和本地合并。 [详细所有权与证据格式](contract.md)
