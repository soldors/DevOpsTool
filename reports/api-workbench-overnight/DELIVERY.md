# API 调试工作台 · 夜间交付记录 (codex/api-workbench-overnight, 基线 dfe79816)

## 提交
- 76929cfb 阶段一：窄窗下超时选择器不随 cURL 撤下而消失（纯 apiToolbarRects + 测试）
- 68db5a17 阶段二：集合/请求 重命名/移动/删除（确认弹窗 + 右键菜单 + 重启持久化）
- 14f5b7c8 阶段二：历史单击选中、双击打开独立草稿（快照归属 + 失配提示 + 标签隔离）
- 0bd7d2d5 阶段三：cURL 导入、请求体类型(JSON/Raw/表单/multipart)真实 Content-Type、状态码/请求头/JSON 路径断言

## 验证命令与结果
- go vet ./...                      通过 (0)
- go test ./internal/...            通过
- go test ./internal/core/apicfg    通过
- go test ./internal/core/httpsvc   通过 (含回环 TLS/超时/截断/取消)
- go test ./cmd/opstool -run 'TestAPI|TestV41|TestG91|TestD31|TestD32|TestD33|TestD60|TestParseCurl|TestAPIBody*|TestEvaluateAPIAsserts|...'  通过
- go test ./cmd/opstool (全量)      仅 2 项预先存在的 DIB 排布 flake：
    TestSQLSplittersShareHandleFeedback / TestSnippetManagerKeepsItsWindowDuringAddAndEdit
    —— 二者单独运行通过；在基线 dfe79816 上全量运行同样失败（已核实），与本轮改动无关。
- scripts/build.ps1                x64 + x86 构建成功
- dist\OpsTool-Demo-x64.exe -smoke -render gdi   exit 0
- dist\OpsTool-Demo-x86.exe -smoke -render gdi   exit 0

## 产物
- dist\OpsTool-Demo-x64.exe  36,966,400 B  SHA256 67E405815C4B8EC1BBD33F26BBCFC65363C6E1BCD53DEE4CE8F7677E64B9F094
- dist\OpsTool-Demo-x86.exe  28,758,016 B  SHA256 360A8D9C9746404638466101A8CA7BEA9CEA1FDD46E8B559BF87AB9079FE44D9

## 未完成 / 未验证
- 集合「文件夹（子文件夹）」层级：当前集合为单层（集合 → 请求）；未引入子文件夹节点。
- 原生界面（拖拽/下拉/弹窗）的实机人工验收：本会话无交互式桌面，仅完成单测与 GDI 冒烟；
  亮/暗 ×100%/125% DPI 的真实拖动/弹窗行为待人工复核。
- 断言的可视化编辑入口（增删改断言的 UI）：断言已持久化并在响应底部显示「N/M 通过」汇总，
  但未提供逐条断言的编辑面板（只有存储/评估/显示链路）。
- 用户手动发起的集合顺序批量执行与取消（可选末项）：未实现。
- 迟到响应/切换标签的隔离已由既有 D31/D30 测试覆盖；本轮未改其逻辑。

---
## 复核补做（本轮，2026-12-10）

### 实际新增（此前未完成、本轮补齐）
1. **历史持久化** — `internal/core/apicfg/history.go`（HistoryEntry + `RedactURLForHistory` 去查询值/用户信息 + `AppendHistory`/`ListHistory`，上限 200）
   与 `internal/core/apicfg/store.go`（envelope.History，snapshotEnv 保留）；`cmd/opstool/api_history_persist_windows.go`
   在 `finishLiveSend` 按冻结快照身份写脱敏历史，`loadIntoUI` 重启恢复；`api_history_windows.go` 增 `appendHistoryEntry`/`loadHistoryFromStore`。
   验收：`TestRedactURLForHistory`、`TestHistoryAppendAndPersist`、`TestHistorySurvivesCollectionWrite`、
   `TestAPIHistoryPersistsFromLiveSend`（身份冻结+脱敏+重启恢复）、`TestAPIHistoryNoSensitiveFieldsPersisted`（磁盘无 Authorization/Token/正文）。
2. **集合子文件夹** — `internal/core/apicfg/hierarchy.go`（`IsDescendant`/`MoveFolder` 循环阻止 + `FolderImpact`/`DeleteCollectionTree` 级联）；
   `Collection.ParentID`；`cmd/opstool/api_tree_windows.go`（层级压平 `apiTreeNodes`）、`api_folder_ops_windows.go`（新建/改名/移动/删除，循环与级联确认）、
   `paint_api_windows.go` 两处循环改为层级渲染（深度缩进），右键菜单新增「新建子文件夹/移动文件夹」，`api-folder-move-target` 弹窗。
   验收：`TestFolderHierarchyPersist`、`TestFolderCycleRejected`、`TestFolderDeleteCascadeRules`（含 2 子文件夹/1 请求影响与拒绝）、
   `TestAPITreeNodesHierarchy`、`TestAPITreeCollapsedHidesChildren`、`TestAPIMoveRequestRootToFolder`、`TestAPIMoveFolderCycleBlocked`、`TestAPIFolderImpactAndDelete`。
3. **断言编辑 UI** — 新增第 4 个请求子标签「断言」+ `cmd/opstool/api_assert_ui_windows.go`：
   列表展示（类型/键/比较符/期望）、`＋ 添加断言`（`类型|键|比较符|期望值` 输入弹窗）、逐条删除、`persistAPIAsserts` 写回 store；
   发送时 `freezeAssertionsForSend` 快照随 `apiState.sendAsserts` 冻结，`onLiveAPIResult` 用冻结快照评估（发送后编辑不影响本次结果）。
   验收：`TestParseAPIAssertInput`、`TestAPIAssertAddDeleteUI`、`TestAPIAssertFreezeAtSend`、`TestAPIAssertPersistRoundTrip`；
   既有 `TestEvaluateAPIAsserts*`（截断/非 JSON 明确原因）与底部「N/M 通过」汇总保留。

### 本轮提交
- 5e0f230c 历史持久化；6ac1af83 子文件夹；48a18df8 断言编辑 UI（叠加原有 76929cfb/68db5a17/14f5b7c8/0bd7d2d5/9ed21e20）

### 验证
- go vet ./...  通过
- go test ./internal/...  通过（apicfg 含历史/层级新测试）
- go test ./cmd/opstool  仅 2 项既有 DIB flake：TestSQLSplittersShareHandleFeedback / TestSnippetManagerKeepsItsWindowDuringAddAndEdit
  （单独运行通过；基线 dfe79816 全量同样失败，与本轮无关）
- scripts/build.ps1  x64 + x86 成功；双架构 -smoke -render gdi 均 exit 0

### 本轮产物
- dist\OpsTool-Demo-x64.exe  37,036,032 B  SHA256 671A12AF7257EA882B5A22211125CBCE566A2B9AE5EF604C360D90E75105177A
- dist\OpsTool-Demo-x86.exe  28,814,336 B  SHA256 2CE01635D6F9F0545F541F634883BF78539C46C3E6E41CDD63E48C1F9F1CE1F3

### 仍未完成 / 未验证
- 可选「集合顺序批量执行与取消」：未实现（任务列为可选，前三项必做已完成）。
- 原生界面实机人工验收（亮/暗 ×100%/125% DPI 的实际拖动/下拉/弹窗鼠标操作）：仅有单测与 GDI 冒烟，无交互式桌面实测。
- 拖动/下拉等交互的视觉细节与真实键盘操作需人工复核。

---
## 可选项补做（集合顺序批量执行与取消，2026-12-10）
- 新增 `cmd/opstool/api_batch_windows.go`：`collectAPIBatch`（含子文件夹、按名排序）、`startAPIBatch`/`apiBatchRunNext`/`onAPIBatchResult`/`cancelAPIBatch`/`finishAPIBatch`；
  复用既有发送/断言/审计链路逐条顺序执行，单条失败不中断，成功=2xx/3xx 计数汇总。
- `apiState.batch` 状态；`onLiveAPIResult` 与 Demo `onAPIEvent` 终态后推进队列；请求侧栏新增「批量」按钮（运行中显示「取消」）。
- 验收：`TestAPIBatchCollectIncludesSubfolders`、`TestAPIBatchRunAdvancesAndFinishes`、`TestAPIBatchCancelStops`、`TestAPIBatchEmptyCollection`。
- 提交 02522427。产物：x64 SHA256 F634E6DBEEFEED3E86B29CC005604AA351347FC0373AD4D6E0F0D118581D2D78，
  x86 SHA256 0A7D3DE598BDB007B32C89F3A89AE10DB6F41BA86AD7FF605863510916329DA4。
