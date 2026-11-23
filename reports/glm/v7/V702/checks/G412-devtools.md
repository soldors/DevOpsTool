# G412/G438 · DevTools R02 采纳记录

参考：D:/Codes/DevTools/db_ops_studio_ui @ 8970b93，`internal/modules/api_client/`。

## 读过的真实代码

| 文件 | 要点 |
| --- | --- |
| `tab_identity_test.go`（77 行） | 页签定位键只有 ID；ID 必须唯一（粗时钟连点 + 会造同 ID 两页 → closeTab 关错页、胶囊互顶）；closeTab 按精确 ID 只带走一页 |
| `view.go switchTab` | 按 ID 切换，活动页即工作稿载体（每页自己的 URL/Body 控件状态） |
| `view.go buildSpec` | 发送前从当前页控件构建 RequestSpec（方法/URL/参数/头/认证）——「发送前读取快照」 |
| `view.go sendCurrent` | running 防重入；结果以 tabID 归属回投 |
| `favorites.go upsertFavorite` | 按 Name upsert + 上限裁剪（收藏语义） |
| `request_builder.go BuildRequest` | 变量解析→URL/参数/头构建；参数经 map（q.Set）会去重——与 OpsTool 保序参数模型不同 |

## 采纳方式

1. **ID 唯一键**：OpsTool 请求 spec 已有稳定 `core.NewID`；新增 `draftsByID`（按 ID 的工作稿，含编辑位），切换 `stashWorkingDraft/loadWorkingDraft`，杜绝跨请求串写（V702 测试 G411/G415）。
2. **发送前快照顺序**：OpsTool `snapshotAPIRequest()` 已先于 send 且 sendID/viewID 归属——保持（D30/D62 套件佐证），未照搬 DevTools channel 回投。
3. **显式保存**：DevTools 收藏按 Name upsert；OpsTool 保留集合 ID + apicfg（受保护/加密），保存成功才 `commitWorkingDraft`（清除工作稿），失败保留重试（G416）。
4. **未采纳**：BuildRequest 的 map 去重参数（OpsTool 参数模型保序保重复键，V602 G267）；按 Name 的收藏 upsert（与集合/ID 语义冲突）。

## OpsTool 落点

- `ui_v7_modules_api_draft_windows.go`（apiWorkingDraft/stash/load/commit/purge）
- `api_ops_windows.go`（selectAPIRequest/saveAPIRequest/addAPIRequest 重接线）
- 测试：`ui_v7_modules_api_draft_windows_test.go`（11 项）+ 更新 `ui_v6_modules_api_edit_windows_test.go` 两处语义断言。
