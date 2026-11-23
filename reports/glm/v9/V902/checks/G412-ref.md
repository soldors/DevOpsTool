# G412/G756 · DevTools R02 参考（沿用 v7 采纳记录）
- 来源: internal/modules/api_client/{tab_identity_test,view.go switchTab/buildSpec/sendCurrent,favorites.go upsertFavorite,request_builder.go BuildRequest}
- 采纳: ID 唯一键归属工作稿（draftsByID）、发送前快照、显式保存模型
- 未采纳: 按 Name 收藏 upsert（与集合/ID 冲突）、map 去重参数（OpsTool 保序）
- 落点: ui_v7_modules_api_draft_windows.go + api_ops_windows.go + ui_v8_modules_api_url_windows.go
