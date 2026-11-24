# D3 · 真库资源树的过期行与回焦 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-catalog-stale.log

## 结论

- **复现并修复**资源树**过期行动作**缺陷（`live_catalog_windows.go`，本线所有权）：
  - **修前**：`catalogAction` 的 `"catalog-item"` 仅按**旧行号 `a.n`** 解析 `catalogNames(result)[a.n]`。异步分页/筛选/刷新使列表重排后，用户点到旧绘制帧的行号会**打开错误对象**（a.n 指向了已变化的行）。
  - **修后**：绘制帧的 catalog-item 命中登记**稳定身份** `hit.b=名称`（relations 层再加 `hit.a=browse` 资产）；`catalogAction` **优先按身份(名称)在当前结果中定位**——仍匹配才打开详情；**已不在当前可见结果(过期)则 no-op**；无身份时才回退旧行号。
  - **回焦**：详情关闭回焦逻辑（day-v24 已合入 `interaction_windows.go:1190`：`focusAfterPaint=act2("object",objectAsset,object)`，找不到回 `sql-obj-search`）在基线存在，本项核对保留；动作只按身份打开仍匹配对象。
- **实测（INJECT，3 PASS）**：
  - `TestD25StaleRowNoWrongOpen`：过期行(身份 `removed_table` 不在结果, 旧 n=2) → **不打开详情、不设 object**（修前会打开 items 错误对象）。
  - `TestD25IdentityResolvesAfterReorder`：列表重排后身份 `orders`(旧 n=0 现指 customers) → 按身份打开 **orders**；执行目标 assetID/RunID 不变。
  - `TestD25NormalHitByLine`：无身份命中回退行号 → 打开 orders。
- **附带最小加固**：`requestLiveCatalog` 加 `d.live==nil` 早返回（Demo/离线无目录请求，避免空引用；生产始终有 live，无行为变化）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。合成 `browse.BrowseResult` 关系列表（无真库依赖即可复现 reorder/stale）。

## 已验（INJECT，`checks/D3-catalog-stale.log`，3 PASS）

- 见上：过期不误开、reorder 身份解析、行号回退；执行目标/RunID 保持。

## 修复前后

- 修前：按 a.n 行号 → 重排后打开错误对象。
- 修后：按身份(名称)解析 → 仅匹配才开，过期 no-op；回焦按身份回到原行/搜索框。

## 延迟目录回投与真实焦点链

- 真实回环异步回投 + 真库存在性由 Core/live 服务负责（本线不改 Core）。本项以合成 reorder 再现“旧绘制命中 → 当前结果”的身份解析路径；真实绘制焦点链沿用既有 paintLiveCatalog `addFocus`。

## 参考（DevTools R01 对象树）

- 参考 R01 对象树枚举/重展开与身份稳定；采纳：**行列按资产/对象身份解析，过期行不误开，关闭回原行或搜索框**。实际采用点：`cmd/opstool/live_catalog_windows.go catalogAction`（catalog-item 身份解析）+ `paintLiveCatalog`（hit.b 身份）+ 既有回焦（interaction inspector-close）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD25StaleRowNoWrongOpen|TestD25IdentityResolvesAfterReorder|TestD25NormalHitByLine' -v   # 0，3 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- `cmd/opstool/live_catalog_windows.go`：`paintLiveCatalog` catalog-item 命中登记身份(名称)；`catalogAction` 身份优先解析/过期 no-op；`requestLiveCatalog` nil-live 早返回。
- 新增 `cmd/opstool/ui_v25_catalog_stale_windows_test.go`（3 用例）。
