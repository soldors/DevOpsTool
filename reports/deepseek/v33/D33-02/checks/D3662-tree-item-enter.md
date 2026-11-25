# D3662 · 打开资源树项（焦点→实际动作）— PARTIAL(INJECT 上半)
- 已验：目录项的实际打开动作在 D3651 覆盖（`catalogAction` 直接打开关系并置详情）。
- 缺项：Enter 焦点链到 `dispatch("catalog-item")` 的完整链路需要 `d.live != nil`（dispatch 守卫），
  本机无授权回环工作台；注入层只能验证命中项种类与动作参数（`catalog-item` 携带 browse+scope）。
- 复跑：注入 `OPSTOOL_PG_*` 后启动 `-live` → 焦点落在目录项 → Enter → 核对 `s.object` 与详情。
