# night-v15 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `night-v15-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\night-v15\deepseek-ui`。
- 源码起 SHA：`night-v15-follow-up-base` = `166c72a61c76fd798959979f1c66202da89358e4`。
- 源码止 SHA（本线 HEAD）：`ea9f4516c7863860abbb625aaa4a727a37be2411`（+本 FINAL 提交后）。
- 实际环境：Windows 11 专业版 build 26300，Arch 64 位，DPI≈150%；Go go1.26.1；嵌入式 PostgreSQL 16 回环可用；**无独占授权前台、无真实中文 IME**。

## 各项结果（6/6 交付，结构机检全 READY）

| 任务 | 结果 | 检查点 SHA | 证据路径（`reports/deepseek/night-v15/<任务>/`） |
| --- | --- | --- | --- |
| D1 对象树分页、搜索与局部刷新 | **PARTIAL** | `ee7f2a3` | checks/D1-loopback-catalog.log、D1-paging-search-refresh-tests.log、shots/D1-object-tree.png |
| D2 编辑器查找、选区与语句执行 | **PARTIAL** | `6103c10` | checks/D2-find-selection-tests.log |
| D3 紧凑 SQL 工作区与详情焦点 | **PARTIAL** | `00a8eba` | checks/D3-compact-focus-tests.log、shots/D3-1000-compact.png、D3-760-compact.png、D3-1000-dark.png |
| D4 宽表排序、筛选与行身份 | **PASS** | `f15d048` | checks/D4-row-identity-tests.log、D4-loopback-wide.log |
| D5 分栏失捕获及子窗绘制 | **PASS** | `6098149` | checks/D5-splitter-tests.log、D5-paintprobe.log |
| D6 连接选择与执行态边界 | **PASS** | `ea9f451` | checks/D6-connexec-tests.log、D6-loopback-readonly.log |

- 每任务独立提交、独立检查点过检（`check-follow-up.ps1 -Queue night-v15 -Agent DeepSeek -Task D1..D6` 全 READY）。

## 源码改动（仅本线所有权；无共享入口 diff）

- 新增 owned 测试（不改产品行为、不改共享路由）：
  - `cmd/opstool/ui_v15_sql_catalogpaging_windows_test.go`（D1）
  - `cmd/opstool/ui_v15_sql_findexec_windows_test.go`（D2）
  - `cmd/opstool/ui_v15_sql_wideidentity_windows_test.go`（D4）
  - `cmd/opstool/ui_v15_sql_splitter_windows_test.go`（D5）
  - `cmd/opstool/ui_v15_sql_connexec_windows_test.go`（D6）
- D3 无产品源码改动（紧凑布局/详情抽屉按既有实现符合原型）。**无需交 Codex 的共享最小 diff**。

## 关键真实实证

- **D1（LOOPBACK+INJECT）**：回环真库 61 表分页/越界空页（8.34s）；分页回退夹取、局部刷新去重且执行目标不变、中文搜索、旧 BrowseID 迟到响应丢弃。
- **D4（INJECT+LOOPBACK）**：绝对行身份在排序/筛选/清筛稳定；同键稳定排序；NULL/空串区分；真库 10k 宽表重试（10.36s）。
- **D5（INJECT+paintprobe）**：拖拽比例钳制、失捕获幂等恢复、键盘边界不重排；paintprobe blank 0 / GDI 104→103 无泄漏。
- **D6（INJECT+LOOPBACK）**：浏览/执行分离绑定、活动期冻结、停止后重绑、终态标签互异；真库只读 SELECT + 写拒绝。
- **D2/D3**：查找环绕/UTF-8 边界/语句定位/跨会话归属（INJECT）；紧凑两栏+详情抽屉+深色截图与焦点/对比度测试（LOCAL/INJECT）。

## 剩余环境缺项（决定 PARTIAL，均含复测步骤见各 RESULT）

- **独占授权前台**：D1 对象树真实展开/翻页/中文检索/收起/刷新本层；D2 真实 Ctrl+F/↑↓匹配/Esc/Ctrl+Enter 键盘走查；D3 真实 Tab 遍历与打开/关闭详情回焦序列；D5 连续拖动/切标签实拍。
- **真实中文 IME**：D2 组合中 Enter 与执行分离。
- **双屏 / 真实 125%/150% / RDP**：D3 跨屏与真实缩放实拍。
- 待 Codex 联审：以上均为前台/环境缺项，非逻辑缺陷；D1/D2/D3 底层逻辑已以回环/INJECT/探针充分验证。

## 复跑命令汇总（退出码）

```
# D1
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCatalogPaging -v ; go test ./cmd/opstool/ -run 'TestD1Paging|TestD1Search|TestD1LateBrowse|TestV701ClampCatalogOffset' -v   # 0/0
# D2
go test ./cmd/opstool/ -run 'TestD2FindWrapAndUTF8|TestD2StatementAtCursor|TestD2TwoSessionAttribution|TestV705FindMatchesUTF8ByteRange' -v   # 0
# D3（截图）+ 紧凑/焦点
go test ./cmd/opstool/ -run 'TestD54CompactLayoutAt1024x768|TestD54EditorRectProportionalAcrossDpi|TestD53ModalFocusScopeTrapsTab|TestD55FocusContrastBothThemes' -v   # 0；night_capture.ps1 三图
# D4
go test ./cmd/opstool/ -run 'TestD4SelectionTracks|TestD4FilterHides|TestD4StableSort|TestD4NullVsEmpty' -v ; OPSTOOL_PG_LIVE=1 go test -tags live ... -run TestLiveLoopbackWideAndRetry   # 0/0
# D5
go test ./cmd/opstool/ -run 'TestD5DragRatioClamp|TestD5CaptureLoss|TestD5KeyboardSplitter|TestD23Splitter' -v ; go run ./cmd/opstool -render gdi -paintprobe   # 0/0
# D6
go test ./cmd/opstool/ -run 'TestD6BrowseExecBindingSeparate|TestD6FrozenWhileActive|TestD6RebindAfterStop|TestD6TerminalStatesDistinct|TestV601ConnPicker' -v ; OPSTOOL_PG_LIVE=1 go test -tags live ... -run 'TestLiveLoopbackReadOnlySelect|TestLiveLoopbackWriteDenied'   # 0/0
```

## 待 Codex

- 六项均独立提交、过检；代码与证据留本地分支 `night-v15-deepseek`（HEAD `ea9f451`），未推送/未发布。
- 优先补测：D1/D2/D3/D5 前台实机走查；D2 真实中文 IME；D3 双屏/真实缩放。
