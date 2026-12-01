# 结果集框选串到新结果 · 修复记录

- 分支：`codex/deepseek-ui-baseline-repair`
- 修复前基线：`05604b3fba1b835adde55bbab0643dd3490fb4cf`
- 修复提交：`cc5e114d57f5523fd343fbe33b0ba0840064da43`

## 1. 复现

按要求先原样复跑：

```powershell
go test -overlay "D:/Codes/DevOpsTool/.cache/deepseek-ui-baseline-repair/review-05604b3f/overlay.json" `
  ./cmd/opstool -run '^TestUIBaselineReviewGridSelectionCaptureCannotRetarget$' -v -count=1 -timeout 35s
```

修复前两个子用例均复现：

```text
--- FAIL: TestUIBaselineReviewGridSelectionCaptureCannotRetarget/replacement-result
    previous result drag selected a new result: selected=2 mode=3
--- FAIL: TestUIBaselineReviewGridSelectionCaptureCannotRetarget/tab-switch
    previous result drag selected a new result: selected=2 mode=3
```

修复后同一命令 2/2 通过。

## 2. 根因

`gridSelecting` 只是窗口级布尔量，框选手势没有记录发起时的会话、结果快照和结果视图。`onMouseMove`
在 `gridSelecting` 为真时直接读取“当前会话”，按下旧结果后切换标签或等后台结果替换、重绘，再移动
鼠标就会把 `selRange/selRow/selCol/selected` 写到新结果的视图上；`onMouseUp` 也只清布尔量。

## 3. 修复

`cmd/opstool/interaction_windows.go` 新增手势归属与生命周期：

- `gridSelectionCapture{session, snapshot, resultTab, filter, sortKey, sortAsc, page}`，在单元格按下时
  由 `beginGridSelection` 记录。
- `gridSelectionMatches()` 在每次 `onMouseMove` 和 `onMouseUp` 前复核：当前会话、结果快照、结果视图
  （结果子标签/筛选/排序/页码）任一不符即视为旧手势。
- `endGridSelection(release)` 只结束手势并归还捕获，**不改动任何会话的选区**，因此不存在“清旧手势时
  误清新结果选区”的副作用。
- `cancelGridSelectionForSession` 用于指定会话的结果替换或关标签。

手势结束点：

| 触发 | 位置 |
| --- | --- |
| 切换标签 | `activateSession`（index 变化） |
| 替换结果 | `onRunEvent` `evtResult` |
| 切换结果视图 | `dispatch("restab")` 切页签；`switchModule` 离开/进入模块 |
| 排序/筛选重排 | `updateResultOrder` |
| 关闭标签 | `closeQuerySession` |
| 丢失鼠标捕获 | `WM_CAPTURECHANGED` |

捕获丢失时额外设置 `gridReleaseSuppress`：随后到达的抬起属于已作废的旧手势，直接吞掉，不再按
“release-only 点击”落到新结果；下一次 `WM_LBUTTONDOWN` 会清除该标记，不会吞掉后续正常点击。

同一结果内的正常框选保持原路径：按下锚点、移动写入矩形选区、抬起结束手势，重绘后选区保留。

## 4. 回归用例

新增 `cmd/opstool/ui_baseline_repair_review_test.go`（常规 `go test ./cmd/opstool` 即覆盖）：

- `TestUIBaselineReviewGridSelectionCaptureCannotRetarget`
  - `replacement-result` / `tab-switch`：评审原始两例，逐字保留断言。
  - `view-switch`：结果 → 消息切页签会结束手势；切回结果后旧手势不得改动选区。
  - `capture-lost`：`WM_CAPTURECHANGED` 结束手势；随后到达的移动/抬起不得选中新结果。
- `TestUIBaselineReviewGridSelectionWithinSameResult`：同一结果内从第 0 行拖到第 2 行得到
  `selRange`、`selected=2`、锚点 0，抬起与重绘后保持。

同文件保留 `baselineRepairReviewCell` 辅助函数，与评审夹具一致。

## 5. 复跑结果

| 项 | 结果 |
| --- | --- |
| 评审 overlay 命令（两子用例） | 2/2 PASS |
| 新增回归用例（5 个子用例 + 同结果框选） | 全部 PASS |
| 原 15 项目标用例 ×3 | 45/45 PASS（0 失败、0 超时） |
| 结果集滚动条/框选回归 | 13/13 PASS（含 `TestSlimPolishReviewGrid*`、`TestResultGrid*Scrollbar*`、`TestV10GridVirtualScrollbars`、`TestV10DragRangeSelection`、`TestV24DragSelectsRectangle`、`TestV24ClickSelectsImmediately`） |
| 全量 `cmd/opstool`（基线 known-hangs 选择器） | 仅 4 项基线同样失败的 NV31 审计单写者用例；其余 PASS/SKIP 与修复前一致 |
| `go vet ./...` | 0 |
| `scripts/build.ps1 -Arch all` | amd64/386 均成功 |
| 双产物 `-smoke -render gdi` | x64/x86 均 exit 0，GDI 自检 PASS |

新产物（源码 HEAD `cc5e114d…`）：

| 产物 | SHA256 |
| --- | --- |
| `dist/OpsTool-Demo-x64.exe` | `63AC9B79EB8BA46D0C3B2B8CCD3FEFE504239E3B43F75DF1D5D2264FC7E04A8B` |
| `dist/OpsTool-Demo-x86.exe` | `036814784F7CE2AAFE9DB2E937F6B9F51B09F34A8BF05E9ADA96939CBCDA009C` |

## 6. 证据

- `artifacts/ui-baseline-repair/selection-full-suite.log`（全量）
- `artifacts/ui-baseline-repair/selection-scrollbar-regression.log`（滚动条/框选）
- `artifacts/ui-baseline-repair/vet-selection.log`、`build-selection.log`
- `artifacts/ui-baseline-repair/smoke-selection-x64.out`、`smoke-selection-x86.out`
- 精简副本：`reports/ui-baseline-repair/evidence/selection-*`
