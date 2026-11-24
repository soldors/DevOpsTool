# D3 · SQL 资源树键盘可达与目标隔离 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-tree-keyboard.log

## 结论

- **复现并修复**资源树键盘可达缺口：资源树连接/对象行本已 `addFocus(browse/object)` 可进入 Tab 焦点链，但 `onKeyDown` 的 **Enter（vkReturn）分发列表不包含 `"browse"`/`"object"`** —— 焦点到连接/对象行按 Enter **无反应**（键盘无法激活）。修复：在 Enter 分发列表加入 `"browse"`、`"object"`（`interaction_windows.go`，D3 资源树按键入口，符合所有权限制）。
- **实测**（`TestD23TreeEnterBrowseKeepsTarget` 等 3 PASS）：
  - 焦点到连接行 Enter → `dispatch("browse")`→`browseAsset`：**`s.browse` 改变**（浏览上下文），**`s.assetID` 与 `s.runID` 不变**（执行目标与 RunID 保持——浏览与执行目标分离）。
  - 焦点到对象行 Enter → `dispatch("object")`：`s.object` 打开、执行目标不变。
  - Tab 焦点链 `moveFocus` 前进落到 `browse` 行（键盘可达）。
- **目标隔离**：`browseAsset` 仅改 `s.browse`（不触碰 `assetID`/`runID`）；页/刷新/返回（catalog-page/refresh/up）已在 Enter 分发列表，刷新后焦点仍在命中区可定位。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。键盘经 `onKeyDown(vkReturn)` 真实分发路径 + 手动登记资源树命中（模拟真实绘制后焦点链）。

## 已验（INJECT，`checks/D3-tree-keyboard.log`，3 PASS）

- `TestD23TreeEnterBrowseKeepsTarget`：Enter browse → browse 变、assetID/RunID 不变。
- `TestD23TreeEnterObjectKeepsTarget`：Enter object → object 打开、assetID 不变。
- `TestD23TreeRowsInFocusChain`：Tab 焦点链到达 browse 行（index 1）。

## 修复前后

- 修前：Enter 焦点在 `browse`/`object` 行 → 进入 `vkReturn` 分支但 `case` 未含 browse/object → 不 dispatch、返 false（键盘无法激活连接/对象）。
- 修后：Enter 分发 browse/object → 浏览上下文/对象详情激活，执行目标与 RunID 保持。

## 参考（DevTools R01 / 键盘可达）

- 参考 DevTools 对象树（`internal/modules/sql_query/postgres.go`）枚举与选择语义；采纳：**键盘 Enter 激活树项，浏览/展开只改浏览上下文，执行目标独立绑定**。实际采用点：`cmd/opstool/interaction_windows.go onKeyDown`（Enter 分发）+ 既有 `browseAsset`（浏览/执行分离）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD23TreeEnterBrowseKeepsTarget|TestD23TreeEnterObjectKeepsTarget|TestD23TreeRowsInFocusChain' -v   # 0，3 PASS
```

## 源码改动（本线所有权，符合限制）

- `cmd/opstool/interaction_windows.go`：`onKeyDown` vkReturn 分发列表加 `"browse","object"`（仅 D3 资源树按键入口，符合限制）。
- 新增 `cmd/opstool/ui_v23_sql_tree_keyboard_windows_test.go`（3 用例）。
