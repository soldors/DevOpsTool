# D3528 · 生产只读提示仅公开必要状态 — PASS
`TestV32UIAProdReadOnlyMinimal`：遍历 `buildAccessibleTree()` 全节点名，
- 仅出现「生产环境 / 只读连接 / 执行目标」等状态名（Value 为目标名与库名）；
- 不含 `SELECT` 正文与凭据字面量。
结论：生产只读场景只公开必要状态。
