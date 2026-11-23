# DevTools · v7 实现参考

参考目录为 `D:\Codes\DevTools\db_ops_studio_ui`。已核对源码提交 `8970b93a09a03c877a8a8fedff5a75b55bf39013`。以下路径相对于该目录。根目录下的 `db_ops_studio` 是旧实现对照。界面还原使用 [用户指定 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) 和 [精简验收](../long-run-v5/acceptance.md)。

| 参考 | DevTools 文件与入口 | v7 采纳点 |
| --- | --- | --- |
| R01 · 对象树 | `internal/modules/sql_query/schema_refresh.go` 的 `startNodeRefresh`、`resumeSchemaReexpand`，`internal/modules/sql_query/schema_paging.go` 的 `trimSchemaPage`，`internal/modules/sql_query/schema_search.go` 的 `clipSearchUpdates` | 区分局部刷新与全树刷新，分开处理分页截断和搜索结果。适配 OpsTool 的当前层级和会话代次。 |
| R02 · API | `internal/modules/api_client/view.go` 的 `switchTab`、`buildSpec`、`sendCurrent`，`internal/modules/api_client/tab_identity_test.go`，`internal/modules/api_client/request_builder.go` 的 `BuildRequest`，`internal/modules/api_client/favorites.go` 的 `upsertFavorite` | 借请求身份、工作稿归属、发送前读取快照的顺序。保存、模板和受保护发送继续使用 OpsTool 的集合 ID、apicfg 与 httpsvc。 |
| R03 · 宽表与文件 | `internal/ui/components/datagrid_filter.go` 的 `VisibleDataIndices`，`internal/ui/components/datagrid_end_anchor_test.go`，`internal/modules/sql_query/result_nav.go` 的 `shiftResultSet`，`internal/exportio/exportio.go` 的 `WriteAtomic` | 借原始行与可见行分离、列表边界和取消时保留目标文件的用例。OpsTool 按已有结果顺序导出。 |
| R04 · SSH 与 SFTP | `internal/modules/ssh_terminal/workspace.go` 的 `closeTab`、`Shutdown`，`internal/modules/ssh_terminal/sftp_engine.go` 的 `DownloadWithProgress`、`copyAware` | 借会话停机和进度归属，结合 OpsTool 现有下载原子提交、主机信任和代次校验。 |
| R05 · 编辑器 | `internal/modules/sql_query/query_timeout.go` 的 `beginTabRun`、`releaseTimedOutRun`，`internal/modules/sql_query/schema_refresh.go` 的状态恢复 | 借标签与任务归属。查找、UTF-8 选区和 IME 以 OpsTool Scintilla/Win32 桥接和 [v6 联审](../long-run-v6/integration-review.md)为依据。 |
| R06 · 审计与追踪 | `internal/modules/sql_query/history.go` 的 `queryHistoryScopeFor`、`historyStatementPreview`、`historyTimeLabel` | 借冻结数据来源、限长预览与时间格式。详情保留 OpsTool 已脱敏字段。 |
| R07 · 无障碍 | `internal/ui/layout/shell.go` 的 `layoutNavItem`，`internal/ui/components/datagrid_focus_test.go` | 借导航可读名与焦点测试方法。原生 UIA 路径以 OpsTool v6 语义树和可验证的 Windows 客户端能力为依据。 |
| R08 · 资产 | `internal/config/profile.go` 的 `ProfileStore.Upsert`，`internal/modules/settings/profile_identity_test.go`、`internal/modules/settings/profile_store_guard_test.go` 和 `internal/modules/settings/test_connection_async_test.go` | 按稳定 ID 更新，借配置失败与异步测试用例。存储和凭据仍复用本项目路径。 |
| R09 · 窗口视觉 | `internal/ui/theme/palette.go`、`internal/ui/theme/size.go`，`internal/ui/layout/shell.go` 的 `layoutWindowButton`，`cmd/studio/window_transitions_windows_test.go` 的 `TestNativeWindowTransitions` | 借语义令牌、窗口按钮测量和真实窗口转换测试。外观以用户原型为准，继续用 GDI 图标与逻辑 DPI 尺寸。 |
| R10 · 关窗恢复 | `internal/ui/layout/shell.go` 的 `Shell.Shutdown`，`internal/modules/ssh_terminal/workspace.go` 的 `shutdownTabsConcurrently`，`internal/modules/ssh_terminal/workspace_shutdown_test.go` | 借各模块退出预算和多会话退出用例。按 OpsTool 回调代次与唯一审计写入方验收。 |

每包在 `FINAL.md` 给出实现出处、采纳或舍弃的理由、OpsTool 对应代码与证据。DevTools 路径在执行机不可用时仍按本页和本项目开始工作，并记录实际缺少的核查。
