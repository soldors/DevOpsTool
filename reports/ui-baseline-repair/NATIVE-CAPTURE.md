# 框选作废后残留 Win32 鼠标捕获 · 修复记录

- 分支：`codex/deepseek-ui-baseline-repair`
- 修复前基线：`737ecf2ebd412f55869168c2e50149dcb62ae947`
- 修复提交：`4253f744c2ba3dde4ba1145a5c0a03193a50a8b1`

## 1. 复现

按要求先原样复跑：

```powershell
go test -overlay "D:/Codes/DevOpsTool/.cache/deepseek-ui-baseline-repair/review-737ecf2e/overlay.json" `
  ./cmd/opstool -run '^TestUIBaselineSecondReviewInvalidatedSelectionReleasesNativeCapture$' -v -count=1 -timeout 35s
```

修复前两个子用例均失败：手势已作废但窗口仍持有真实 HWND 的捕获。

```text
--- FAIL: .../replacement-result
    invalidated gesture retained native capture: selecting=false after-change=0x9513d2 after-button-up=0x9513d2
--- FAIL: .../view-switch
    invalidated gesture retained native capture: selecting=false after-change=0x9613d2 after-button-up=0x9613d2
```

修复后同一命令 2/2 通过（`GetCapture` 在作废后与抬起后均为 0）。

## 2. 根因

上一版把“作废手势”和“释放捕获”拆成了两个动作：`endGridSelection(true)` 只有鼠标抬起路径使用，
而结果替换、切标签/视图、排序、关标签、切模块等**主动作废**路径调用 `endGridSelection(false)`，
只清状态不清捕获。Win32 的鼠标捕获因此残留到后续事件：旧手势的抬起被抑制标记吞掉了，但捕获一直
属于本窗口，下一次点击/框选之外的其他窗口交互都可能被错误路由，直到另一次显式 SetCapture/Release。

## 3. 修复

- `interaction_windows.go` 新增 `getCapture` 绑定和 `releaseGridSelectionCapture()`：
  - 仅当 `GetCapture() == d.hwnd`（窗口仍是本次手势的捕获持有者）时调用 `ReleaseCapture()`；
  - 释放成功后置 `gridReleaseSuppress`，让旧手势随后到达的 `WM_LBUTTONUP` 被消费；
  - 捕获已转给其他窗口（弹窗、右键菜单、其他应用）时直接返回，不代其释放。
- `endGridSelection(release=true)` 改为走上述检查，不再无条件 `ReleaseCapture`。
- `WM_CAPTURECHANGED` 仍只清理状态（`endGridSelection(false)`），不调用任何释放，避免释放已转给
  其他窗口的捕获；同时抑制旧手势的抬起。
- 所有主动作废路径改为 `release=true`：

| 路径 | 位置 |
| --- | --- |
| 结果替换 | `onRunEvent` `evtResult` → `cancelGridSelectionForSession` |
| 切换标签 | `activateSession`（index 变化） |
| 切换结果视图 | `dispatch("restab")` 页签变化 |
| 切换模块 | `switchModule` |
| 排序/筛选重排 | `updateResultOrder` |
| 关闭标签 | `closeQuerySession` → `cancelGridSelectionForSession` |
| 鼠标移动/抬起发现归属不符 | `onMouseMove` / `onMouseUp` |

正常路径（同一结果内点击/框选）仍在抬起时释放捕获；抑制标记在下一次 `WM_LBUTTONDOWN` 清除，因此
下一次正常点击与框选不受影响。

## 4. 常规回归（真实 HWND + GetCapture）

新增 `cmd/opstool/ui_baseline_native_capture_review_test.go`，使用 `v22CreateParent` 创建真实 HWND、
`GetCapture`/`SetCapture`/`ReleaseCapture` 断言：

- `TestUIBaselineSecondReviewInvalidatedSelectionReleasesNativeCapture` 子用例：
  - `replacement-result`、`view-switch`（评审原始两例）；
  - `tab-switch`（真实 Scintilla 面板）、`sort-reorder`、`module-switch`、`close-session`。
  - 每个用例都断言：按下后 `GetCapture == d.hwnd`；作废后捕获为 0 且手势结束；旧手势的移动/抬起被
    消费、捕获仍为 0、不改变新结果选区。
- `TestUIBaselineSecondReviewNextClickAndDragAfterInvalidation`：作废并消费旧抬起后，下一次正常点击
  能重新取得捕获并选中行 1；下一次正常框选得到 `selRange/selected=2/anchor=0`，结束后捕获为 0。
- `TestUIBaselineSecondReviewCaptureChangedKeepsForeignCapture`：手势进行中把捕获转给另一窗口，
  手动投递 `WM_CAPTURECHANGED` 后手势结束，但 `GetCapture` 仍是另一窗口；随后旧手势抬起也不会
  释放/扰动该捕获。

## 5. 复跑结果

| 项 | 结果 |
| --- | --- |
| 评审 overlay 命令 | 2/2 PASS |
| 第 1 轮框选回归（5 子用例 + 同结果框选） | 全部 PASS |
| 新增真实捕获回归 | 6 子用例 + 2 项独立用例全部 PASS |
| 原 15 项目标用例 ×3 | 45/45 PASS，0 超时 |
| 框选/滚动条回归 13 项 | 13/13 PASS（含 `TestSlimPolishReviewGrid*`、`TestResultGrid*Scrollbar*`、`TestV10GridVirtualScrollbars`、`TestV10DragRangeSelection`、`TestV24Drag*`） |
| 全量 `cmd/opstool`（基线 known-hangs 选择器） | 仅 4 项基线同样失败的 NV31 审计单写者用例 |
| `go vet ./...` | 0 |
| `scripts/build.ps1 -Arch all` | amd64/386 均成功 |
| 双产物 `-smoke -render gdi` | x64/x86 均 exit 0，GDI 自检 PASS |

新产物（源码 HEAD `4253f744…`）：

| 产物 | SHA256 |
| --- | --- |
| `dist/OpsTool-Demo-x64.exe` | `A6E3E290372EADFB97C7C4BCA92E06D0C6C12C6AD24859475EF18B8361632DCA` |
| `dist/OpsTool-Demo-x86.exe` | `B1AC990A64D48A82FDB59FC106FD9DE17446EECCCC323FECC3269136B7D873DB` |

## 6. 证据

- `artifacts/ui-baseline-repair/capture-full-suite.log`
- `artifacts/ui-baseline-repair/vet-capture.log`、`build-capture.log`
- `artifacts/ui-baseline-repair/smoke-capture-x64.out`、`smoke-capture-x86.out`
- 精简副本：`reports/ui-baseline-repair/evidence/capture-*`
