# D1 · 对象树权限失败与原地重试 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D1-catalog-retry-tests.log
Evidence: LOOPBACK|checks/D1-loopback-catalog.log

## 结论

- 对象树目录状态机与失败重试以 INJECT 实测 PASS：**加载中(`id!=""`)/错误(`result==nil` 且 message 非空、可重试)/空集合(`result` 非空且 `names==0`)/已加载(`names>0`)** 四态清晰区分；列元数据拒绝(`ErrPermission`)、连接暂不可用(`ErrAddress`) 均呈现为可重试错误；**浏览失败不改变执行目标(assetID)/浏览上下文(browse)/当前层 req**（重试从同一层重发）。底层真库分页/越界空页以 LOOPBACK 实测 PASS。
- 真实前台在授权窗口用鼠标点出权限失败→重试的实拍需独占授权前台；本机共用桌面未取得独占，该前台路径 **PARTIAL**（状态逻辑与回环已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1；嵌入式 PostgreSQL 16 回环（`OPSTOOL_PG_LIVE=1`）；合成数据/临时回环。

## 已验（INJECT，`checks/D1-catalog-retry-tests.log`，2 PASS）

- `TestD1CatalogStatesDistinct`：loading(id 非空)→error(ErrPermission "permission denied for schema…"→id 清空/result nil/message 非空=可重试)→empty(KindRelations 空, Total0)→loaded(2 关系) 四态逐一成立。
- `TestD1BrowseFailureKeepsExecTargetAndLayer`：关系层 `ErrAddress`（连接暂不可用）→ 可重试错误；**assetID/browse/当前层 req 全部保持**（重试不会离开当前层）。

## 真实真库（LOOPBACK，`checks/D1-loopback-catalog.log`）

`TestLiveLoopbackCatalogPaging` PASS（8.01s）：60 表分页遍历合计 61、total 不漂移、offset=500 越界空页；只读角色合成数据。

## 保留 / DevTools 适配（R01）

- 参考 DevTools R01。
- 本线落点：`live_catalog_windows.go onLiveBrowse`（按 sessionID+BrowseID 归属、error→message、空集/加载态渲染）、`paintLiveCatalog`（`catalog-retry`/`catalog-refresh`/`catalog-up`/`catalog-page` 行状态）、`ui_v7_sql_catalogrefresh_windows.go refreshCatalogLevel/clampCatalogOffset`（保执行目标+末页回退）。错误提示与重试命中现有实现符合预期，未发现需修缺陷。

## 预期 vs 实际

- 预期：区分错误/空态/加载中/已加载，恢复后从同层重试，浏览失败时执行目标保持原绑定。
- 实际：四态区分、错误可重试、执行目标/层保持（INJECT）+ 真库分页/空页（LOOPBACK）全部成立；真实前台点出失败/重试实拍待独占前台。

## 失败条件 / 缺什么

- 缺：**独占授权前台**，在授权 PostgreSQL 回环上用正常入口制造列元数据拒绝/连接暂不可用（可用只读角色访问未授权 schema 触发 permission denied），点「重试」从同层恢复，实拍状态与恢复值。

## 补测步骤

1. 独占前台 `dist/opstool -live`（授权回环），展开到某 schema 触发 `permission denied`（只读角色无 USAGE 的 schema）。
2. 截图错误态（message 文本）；点「↻ 刷新本层 / 重试」→ 恢复后同层重列；核对执行 chip/连接未变。
3. 空 schema（有 USAGE 无表）→「没有可显示的对象」；再展开有表 schema→列表。
4. 断开连接→「连接暂不可用」错误→恢复后重试成功。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD1CatalogStatesDistinct|TestD1BrowseFailureKeepsExecTargetAndLayer' -v   # exit 0，2 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCatalogPaging -count=1 -v   # exit 0，PASS(8.01s)
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v17_sql_catalogretry_windows_test.go`（2 用例）。无产品源码改动、无共享改动。
