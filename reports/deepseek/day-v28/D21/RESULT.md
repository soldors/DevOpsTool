# D21 · 对象详情失效与回焦 · RESULT

Status: PASS

Evidence: INJECT|checks/D21-dismiss.log

## 结论

- 对象详情关闭回焦（`interaction_windows.go closeInspector` + `chrome_windows.go applyFocusAfterPaint`，本线所有权）：
  - 关闭置 `focusAfterPaint=act2("object",objectAsset,object)`；重绘后 `applyFocusAfterPaint` 恢复：
    - **原对象仍在可见目录**（直接 action 命中 或 relations 行按资产+对象名身份匹配）→ 焦点回该行（`TestD21DismissRefocusObject`）。
    - **对象已移出目录**（筛选/刷新/对象消失/切 Schema 后）且存在搜索框 → **回退资源搜索框**（`TestD21DismissFallbackSearch`）。
    - 两者皆无 → **焦点不变**（不误跳，`TestD21DismissNoTargetKeepsFocus`）。
  - `closeInspector` 关闭 inspector、**执行目标不变**（assetID orders-prod）、旧详情失效（`TestD21DismissInvalidates`）。
- 重构：把内联的 focusAfterPaint 应用循环抽为 `applyFocusAfterPaint()` 方法（行为等价，全 `cmd/opstool` 回归 23.8s 通过）以便定向测试。
- 结论：回焦优先原对象、其次目录合法入口/搜索框、旧详情失效、执行目标不漂移——正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D21-dismiss.log`，4 PASS）

- 见上：回原对象、回退搜索框、无目标不变、失效+目标不变。

## 回焦优先级口径

- `focusAfterPaint` 应用：精确命中 → 对象身份(catalog relation a=资产,b=对象名) → `sql-obj-search` 回退 → 否则不变。执行目标/对象身份不在关闭路径变动。

## 参考（R01 对象树/回焦）

- 参考 R01 对象详情回焦；采纳：原对象→搜索框回退、旧详情失效。实际采用点：`interaction_windows.go closeInspector`、`chrome_windows.go applyFocusAfterPaint`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD21DismissRefocusObject|TestD21DismissFallbackSearch|TestD21DismissNoTargetKeepsFocus|TestD21DismissInvalidates' -v   # 0，4 PASS
go test ./cmd/opstool/   # 0，ok 23.8s（重构无回归）
```

## 源码改动（本线所有权）

- `cmd/opstool/chrome_windows.go`：内联 focusAfterPaint 应用抽为 `applyFocusAfterPaint()` 方法（等价）。
- 新增 `cmd/opstool/ui_v28_sql_inspector_dismiss_windows_test.go`（4 用例）。
