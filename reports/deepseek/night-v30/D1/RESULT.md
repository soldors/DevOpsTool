# D1 · SQL 结果焦点的生命周期 · RESULT

Status: PASS

Evidence: INJECT|checks/D1-focus-copy-review.log

## 结论

- 换页、切消息或关闭详情导致控件减少时，重绘将过界焦点索引夹紧到最后一个有效控件。
- 联审复现了原夹紧实现的回归。鼠标选中结果行后使用 `-1` 表示无 Tab 控件焦点；重绘将其置为 0，复制快捷键因此按顶栏模块焦点处理。当前夹紧保留 `-1`，并沿用现有的 `focusAfterPaint` 回焦。
- 四个 D1 定向用例覆盖焦点链缩短、空链、无控件焦点及有效索引。复制用例从绘制登记的行矩形走鼠标按下和释放，重绘后调用 Ctrl+C 的处理分支，用注入剪贴板断言仅写入一次且内容是该行原值。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；合成焦点链。

## 已验（INJECT，`checks/D1-focus-copy-review.log`）

- 四个 D1 用例及既有 Day26 SQL 结果、行命中与导出定向用例通过。
- 原始夹紧的早期证据留在 `checks/D1-focusclamp.log`。

## 修复前后

- 修前：复制组合用例失败，重绘后的焦点动作是 `module`，剪贴板写入次数为 0。
- 修后：保留无控件焦点，选中结果行在重绘后仍可复制。焦点链缩短的越界保护通过复验。

## 参考（R03/R05 结果焦点）

- 参考 R03/R05 结果焦点/键盘；采纳：重绘后夹紧焦点索引。实际采用点：`cmd/opstool/chrome_windows.go clampFocusIndex`（paint 末调用）。

## 命令与退出码

```
go test ./cmd/opstool -run '^(TestN30FocusClamp|TestN30MouseSelectedRowCopyAfterRepaint|TestDay26Result)' -count=1 -v
```

## 源码改动（本线所有权）

- `cmd/opstool/chrome_windows.go`：保留无控件焦点的约定，并在重绘末修正过界索引。
- `cmd/opstool/ui_night30_sql_focuslifecycle_windows_test.go`：包含点击结果行、重绘与复制组合回归。
