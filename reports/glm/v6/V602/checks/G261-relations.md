# G261 · 请求/草稿/环境/发送 关系矩阵（V602 基线）

## 状态关系（集成基线 4bb178c→8ae23c8 实测）

| 状态 | 载体 | 归属 |
| --- | --- | --- |
| 当前编辑 | `apiState.{method,url,body,headers,authStyle,credRef,editField}` | UI 单副本 |
| 请求草稿 | `collections[c].reqs[r]`（指针可变） | 选中请求本身；`rememberAPIDraft()` 在切换/保存时写入 |
| 未选中时的编辑 | `apiState.orphanDraft`（V602/G263 新增） | 无挂靠草稿；`addAPIRequest` 时继承并清空 |
| 环境 | `environments[activeEnv]` | 只在发送时解析（`resolveAPIVars`），不回写草稿 |
| 发送快照 | `snapshotAPIRequest()` + `activeSendID`/`sendViewID`/`viewID` | 发出后与草稿解耦；环境切换/编辑不影响在途 |

## 编辑字段路由（现状）

| editField | 载体 | 打字/退格 |
| --- | --- | --- |
| url | `apiState.url` | apiAppendAPI/apiBackspace（末尾 caret，V602/G266 加光标绘制） |
| body | `apiState.body` | 同上 |
| hkey/hval | `headers[editHeader]` | 同上；删除 = V602/G268 `apiHeaderDeleteAt` |
| pkey/pval | URL 查询参数（`editHeader` 复用为索引） | V602/G267：即时写回 `apiApplyParams`（保序、重复键、转义） |

## 保存路径

- demo：`saveAPIRequest` 校验（受保护头/用户:密码 URL）→ toast；live：`apicfg store.SaveRequest`。
- 保存命中：`unavailable=="" && activeRequestSpec()!=nil && saveR 可见`（窄窗 stacked 方案由集成版提供）。

## G262 · 编辑样本（ui_v6_modules_api_edit_windows_test.go `v6APISamples`）

- 长 URL：24 段路径 + 120 字符查询值
- 重复头：X-Tag ×3（含空值、空键行）
- 秘密引用：Authorization（secret 标记）走 `isProtectedAPIHeader` + `maskedValue`
