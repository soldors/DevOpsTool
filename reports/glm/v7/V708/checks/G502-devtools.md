# G502/G515 · DevTools R08 采纳记录

参考：`internal/config/profile.go ProfileStore.Upsert`、`internal/modules/settings/profile_identity_test.go`（IDs unique within a tick / load backfills missing ID / backfilled IDs roundtrip）、`profile_store_guard_test.go`、`test_connection_async_test.go`。

## 采纳方式
1. **稳定 ID upsert**：OpsTool `assets.Save(rec)` 以 AssetID upsert（同 ID 更新不重复）——V708 G511 直测同 ID 双保存计数=1；名称唯一性为既有口径（G515 出证）。
2. **异步测试归属**：DevTools test_connection_async —— OpsTool `testLiveConnection` 以 testID 归属 + saving/testID 防重入 + 编辑即取消（connTypeChar→cancelLiveConnTest），终态按 ID 回投（G508/G518/G364）。
3. **ID 回填**：DevTools load 回填缺失 ID——OpsTool 资产 ID 由 core.NewID 生成且 store 拒绝重名，无缺失场景（不引入迁移）。

## 差异
- DevTools ProfileStore 按名称/类型目录组织；OpsTool assets.json 单文件 + 凭据引用分离（受保护边界不变）。
