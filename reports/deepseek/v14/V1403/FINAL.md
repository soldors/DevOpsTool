# V1403 · SQL 原生保存对话框与中文输入验收 · FINAL（D2161–D2210）
## 摘要
- 起始 `v14-V1403-start`=V1401-end。结论：50 轮，PASS 41 / PARTIAL 9 / BLOCKED 0。
- 环境 Win11 build26300；真实中文 IME/125%/150%/RDP/前台原生另存为缺 → PARTIAL。
## 结论
- 复用 v7/v8/v9 IME/查找/模态与导出逻辑：组合归属/重复/取消保前缀、代理对、UTF-8 查找边界、覆盖询问/拒绝/同意、per-session 草稿 — 以 **INJECT 30 项定向测试 PASS**（`checks/D2162-ime-save-tests.log`）+ LOCAL(host150 候选) 验证。
- 前台原生另存为对话框/Esc/焦点回焦（D2166/2168/2170/2171/2175）、真实中文 IME（D2176）、真实 125/150 候选（D2196-2198）— PARTIAL。
## 命令与退出码
`go build/vet/test` 0；IME/保存定向 0（30 PASS）；`-keyboardprobe` 0 PASS。
## 十组 SHA
`24fc71f 74bcd9c 4bb6475 97291db 0bc97be 9a187ac afc68f0 b3cf75e 993b019 2366d1e`
