# SQL 原值复制与审计详情联审

从 `4bb178c` 合入 DeepSeek `2cb05c9` 与 GLM `9b54e68`。原结项证据随代码归档。 [DeepSeek 交付](../../reports/deepseek/ui-followup-20261123/FINAL.md) · [GLM 交付](../../reports/glm/ui-followup-20261123/FINAL.md)

- SQL 结果选中行的详情上方提供「复制本行原值」。按钮、Enter 和 `Ctrl+C` 使用同一处理器，按当前会话和筛选排序后的行取已缓存原值。宽表会裁切详情字段，复制入口始终在字段上方。剪贴板初始化或写入失败时返回失败并回收尚未移交的内存。 [Windows 剪贴板内存所有权](https://learn.microsoft.com/en-us/windows/win32/dataxchg/clipboard-operations)
- 审计行可点击或通过 Tab／Enter 打开真实详情。行命中绑定绘制时的记录，后台前插新事件仍打开看到的那一条。关闭后根据新视口恢复到原行，原行已被筛掉时回到搜索。窄窗显示整宽详情，留出搜索和关闭入口。详情仅绘制现有表格元数据，原始摘要留在原数据边界。SQL 执行历史仍使用原鼠标路径。

## 复验

- amd64、386 全量测试通过，默认及 `live` 的 `go vet` 通过。交互回归覆盖 Enter 复制、审计点击前插、筛选收起、同名记录、窄窗键盘关闭及 SQL 历史隔离。
- 标准 x64/x86 和 Win7 SDK x64/x86 均构建成功，四个 EXE 在 Windows 11 通过 GDI 冒烟。D2D 冒烟、键盘、重绘探针通过。200 次空白鼠标移动触发 0 次重绘。
- Windows 11 原生客户区截图使用 Demo 数据与模拟 96 DPI。 [SQL 复制入口](../../reports/codex/ui-followup-20261123/sql-copy-selected.png) · [紧凑深色审计详情](../../reports/codex/ui-followup-20261123/audit-detail-dark.png)
- 本次剪贴板成功和失败反馈由注入写入器测试，真实剪贴板粘贴、Win7 SP1 与真实系统 DPI 待手测。

本地测试包在 `dist/ui-followup-20261123/`，哈希见该目录的 `SHA256SUMS.txt`。
