# D3647 · 焦点事件表（可复跑输入与可见行为）
| 场景 | 输入/动作 | 期望焦点 | 证据用例 |
| 切标签返回 | Ctrl+Tab→Ctrl+Tab | 该会话记忆动作（如 result-grid） | TestV33SessionStableFocusRestore |
| 模块往返 | 切资产→切 SQL | 原 SQL 动作（如 run） | TestV33ModuleSwitchRestoresFocus |
| 状态提示 | 点目标胶囊 | 仍停 sql-target-info | TestV33TargetInfoKeepsFocus |
| 详情关闭 | 关闭右侧详情 | 对象相关控件 | TestV33DetailCloseRefocusSessionSafe |
| 查找关闭 | Esc | 离开 sql-find-input | TestV33FindCloseRefocus |
| 模态退出 | 连接选择器 Esc | conn-open | TestV33ModalExitRefocus |
| 重排 | 1280→900→1280 | run 保持 | TestV33ReflowKeepsFocus |
复跑：按本表逐行运行对应 TestV33 用例（命令见 FINAL 门禁段）

<!-- group10 -->
