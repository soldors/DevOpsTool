# D3874 · 键盘与焦点（真实派发）— PARTIAL
缺项：插入新标签按钮点击后应新建标签并插入 需要 `interaction_windows.go` 的 dispatch 委派（共享入口，DeepSeek 无所有权）。
已验：命中注册（D3861 用例）、动作装配 `v34PreviewAction` 与逻辑函数（D3862–D3864）。
待 Codex 接线后复跑：go test ./cmd/opstool -run 'TestV34PreviewDispatch'。
