# V708 · 集成契约（G501–G530）

## 范围

- start `v7-V708-start`（= V706-end）→ end `v7-V708-end`；产品代码零改动（验证主导包）。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/ui_v7_modules_assets_conn_windows_test.go` | 新增：7 回归（按 ID 编辑/测试快照/失败保留重试/防重入/边界） |
| `reports/glm/v7/V708/**` | CSV/FINAL/INTEGRATION/checks(G502)/shots(4) |

## 关键语义（复用确认）

- `editLiveConnection(AssetID)`：按 ID 加载表单（同名不串）。
- `testLiveConnection`：saving/testID 防重入；`connTypeChar` 编辑即 `cancelLiveConnTest`（旧结果过期）；终态按 testID 回投。
- `saveLiveConnection`：校验失败 → tested 反馈 + 草稿保留；成功 → reload + 关弹窗 + 密码清空；失败回滚（凭据删除）。
- store：AssetID upsert、名称唯一（G515 既有口径）。

## 共享接线（Codex）

1. `connDialogValidate` 接入 demo conn-save（V608 G374 清单沿用）。
2. 弹窗关闭/模块切换时调 `cancelLiveConnTest`（回收进行中测试）——建议 chrome popup close 处 1 行。

## 后续重测

连接测试终态 E2E（真实窗体）→ 成功→保存→重开；中文 IME；真实 DPI。
