# G285 · 需共享接线的动作/字段清单（V602）

| # | 动作/字段 | 所属 | 现状 | 最小变更 | 复现 |
| --- | --- | --- | --- | --- | --- |
| 1 | `api-pkey` / `api-pval` / `api-pdel` / `api-padd` | GLM 注册（paint_api）；dispatch 缺 | 命中/焦点已登记，点击 no-op（不崩溃） | interaction_windows.go dispatch 加 4 case，分别调用 `d.apiParamEditBegin("pkey"/"pval", a.n)`、`d.apiParamDeleteAt(a.n)`、`d.apiParamAddRow()` | 资产—API 页参数表点击键/值/删/新增 |
| 2 | 打字路由 pkey/pval | interaction `applyTextToFocus`/`applyBackspaceToFocus` 的 case 列表 | `apiAppendAPI/apiBackspace` 已支持 pkey/pval（本线），但路由 case 未包含 → 聚焦参数行打字无效 | 两个 case 列表各加 `"api-pkey", "api-pval"`（复用 apiAppendAPI/apiBackspace） | Tab 到参数行打字 |
| 3 | Enter 聚焦 URL 直接进入编辑 | interaction onKeyDown | 现语义=先点击设 editField 再打字；仅聚焦时打字静默丢弃 | Enter 白名单加 `api-url` → 设 editField="url" | Tab 到 URL 后直接打字 |
| 4 | 鼠标定位 URL 光标（点击位置插入） | interaction + 绘制 | 现为末尾插入+末尾光标绘制 | 需命中点击 x→rune 偏移映射（跨线输入改动较大，列为后续） | 点击 URL 中间打字 |
| 5 | `orphanDraft` 字段 | app_windows.go apiState（共享结构） | 本线新增 1 字段 + remember/add 两处使用 | 合并时随本线 diff 审阅 | 未选请求打字后切走→新建请求继承 |

## 状态
- 1/2/3/4 为跨线（Codex）；5 为本线已用字段（随包 diff 审阅）。
- 以上接线缺失时，本线路径均以处理器直测覆盖（ui_v6_modules_api_edit_windows_test.go，15 测试）。
