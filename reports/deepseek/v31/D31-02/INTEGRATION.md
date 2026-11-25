# D31-02 · INTEGRATION
- 公共输入分发/全局状态：归 Codex；本线仅 Scintilla 会话绑定 + 自绘字段 inputTarget 组合归属 + 查找状态机(ui_v6_sql_find)。
- Core：sqltext.Locate 只读使用(D3168/D3169/D3198)，未改。
- GLM：无交互。
- 跨线最小复现：无新增(既有机制覆盖)。真实 IME/前台/异DPI 待环境。
- 产物/候选留本地；下一包 D31-03 从本包 end 继续。
