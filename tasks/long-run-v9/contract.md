# v9 · 交付与文件所有权

源代码基线为 `0defea0`，任务标签为 `v9-ui-baseline`。v8 已接通的 URL 编辑、IME 归属、SFTP 下载入口与审计摘要复制作为产品起点。窗口、密度与交互继续按 [用户指定的 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) 和 [UI 规范](../../docs/ui-design-spec.md) 验收。 [v8 联审](../long-run-v8/integration-review.md) · [DevTools 源码对照](../long-run-v7/devtools-reference.md)

| 所有者 | 维护范围 |
| --- | --- |
| DeepSeek | SQL 页、公共窗口绘制、Scintilla、自绘输入宿主和实验 UIA。复用原本归属的实现，新文件使用 `ui_v9_sql_`、`ui_v9_shell_`、`ui_v9_a11y_`。 |
| GLM / ZCode | API、SSH/SFTP、追踪、审计、资产与连接表单。复用原本归属的实现，新文件使用 `ui_v9_modules_`。 |
| Codex | 主窗共享交互和状态 `app_windows.go`、`interaction_windows.go`、`main_windows.go`、`ime_windows.go`、`hit_windows.go`、`ops_windows.go`，以及核心服务、适配层、构建、依赖和主程序集成。 |

按 [ownership.json](ownership.json) 检查具体文件。SQL 与 SFTP 各自验收导出和下载，通用对话框归 Codex。SQL 输入与 API 光标各自验证，IME 消息路由归 Codex。新增 UIA provider 需能独立实验和回退，默认保持现有 GDI。共享接线交付包括实际入口最小 diff、字段、事件归属和接线前后的验证。

## 50 轮交付

- 两条线各用自己的工作树、临时配置和回环环境。前台截图、剪贴板与键盘走查错开。真实目标使用现有授权环境。沿用只读 SQL、认证保护、主机指纹校验与文件覆盖确认。
- 开始时创建 `v9-<包ID>-start`，每完成 5 轮签入一组实际实现、回归或证据。每包 10 组 SHA，均可解析、可排序、属于本包。证据先提交，再填写台账，便于接续和复验。
- 在 `reports/<线路>/v9/<包ID>/` 保存 `PROGRESS.csv`、`FINAL.md`、`INTEGRATION.md` 和证据。CSV 为 UTF-8 的固定四列 `Round,Status,Commit,Evidence`，50 轮各一行，Evidence 用 CSV 序列化器正确转义。测试具体路径和证据位置写在记录里。
- PASS 对应本轮实际验收，PARTIAL 对应还需接线、前台或真机的轮次，BLOCKED 对应具体阻塞。每组都注明测试在编译、注入、协议回环、实际桌面、模拟 DPI 或目标机器中的哪一层完成。
- 完成本包的代码、证据和报告后创建 `v9-<包ID>-end`，核对结束标签包含本包两份报告。收件脚本对照本包范围、组别和证据。下一包 start 应等于前包 end。避免把较早报告、借用 SHA 或占位数据放进后包。
- Codex 等两条线交齐后统一复核、联调和合并。候选产物留在本地忽略目录，用户负责发送提示词与发布。
