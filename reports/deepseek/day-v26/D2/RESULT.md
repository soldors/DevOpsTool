# D2 · 结果换代与旧行操作 · RESULT

Status: PASS

Evidence: INJECT|checks/D2-resultswap.log

## 结论

- **复现并修复**结果换代后**旧行行动作误作用到新结果同序号行**缺陷（`paint_grid_windows.go` + `interaction_windows.go`，本线所有权—SQL 结果区行动作）：
  - **修前**：`case "row"` 直接 `s.view.selected = a.n`（`a.n=abs` 为旧绘制帧的绝对行号）。结果被同会话**换代**（内容不同、行号重合）后，排队的旧行动作仍按旧行号命中**新结果的同序号行**→ 误开错误行/详情。
  - **修后**：绘制帧行命中登记**结果身份戳** `a.a = resultStamp(res)`（runID + 行数 + 首行内容指纹，在 resultSnapshot 层稳定、无需改 session 结构）；`case "row"` **先校验 `resultStamp(s.result) == a.a`**，不一致（已换代）则 `return` 忽略；并**越界夹紧**（`a.n` 须在 `visibleRowOrder` 范围内）。同结果内行动作正常。
- **实测（INJECT，4 PASS）**：
  - `TestD26StaleRowIgnoredAfterSwap`：旧 stamp 行动作在换代后 → **不打开详情、selection 不变**（修前会 selected=a.n+inspector）。
  - `TestD26SameResultRowApplies`：同 stamp → 正常选中第 2 行+打开详情。
  - `TestD26RowOutOfRangeRejected`：越界 n=99 → 拒绝不越界。
  - `TestD26ResultOrderPreserved`：结果顺序（visibleRowOrder）不变、stamp 稳定。
- 覆盖：同会话换代、越界；结果顺序保持（导出行为未改，Core 排序/CSV 未动）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成结果（无真库依赖）。

## 已验（INJECT，`checks/D2-resultswap.log`，4 PASS）

- 见上：stale 忽略、same 应用、越界拒绝、顺序保持。

## 修复前后

- 修前：旧行动作按旧 abs 行号作用于新结果 → 误开同序号行。
- 修后：resultStamp 身份校验（换代即忽略）+ 越界夹紧；同结果内正常。

## 结果身份口径

- `resultStamp(res)=runID|行数|首行拼接`；在 `resultSnapshot` 层（非 session），换代即变。排队输入（旧帧a.n/旧stamp）与新结果 stamp 不一致→忽略，杜绝误开。翻页/筛选/排序在同 resultSnapshot 内使 visibleRowOrder 变化，`a.n` 经 `visibleRowOrder` 夹紧校验。

## 参考（DevTools R03 宽表、R05 结果）

- 参考 R03 结果行/换代；采纳：行动作绑定结果身份、换代失效旧动作、越界夹紧。实际采用点：`paint_grid_windows.go`（resultStamp + 行命中 a.a）、`interaction_windows.go`（case "row" 身份校验）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD26StaleRowIgnoredAfterSwap|TestD26SameResultRowApplies|TestD26RowOutOfRangeRejected|TestD26ResultOrderPreserved' -v   # 0，4 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权—SQL 结果区行动作）

- `cmd/opstool/paint_grid_windows.go`：行命中登记 `a.a=resultStamp(res)`；新增 `resultStamp/itoaSimpleInt`。
- `cmd/opstool/interaction_windows.go`：`case "row"` 加 resultStamp 身份校验 + 越界夹紧。
- 新增 `cmd/opstool/ui_v26_sql_resultswap_windows_test.go`（4 用例）。
