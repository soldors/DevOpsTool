# D3392 · 深色主题主按钮文字对比度 — 已登记缺项（交 Codex）
最小复现：`go test ./cmd/opstool/ -run TestV32ContrastTokens -v`
观察：dark=true 时 `PrimaryText(0xFFFFFF)` 与 `Accent(0x91A8FF)` 的 WCAG 对比度 = 2.27 < 3.0。
影响：深色主题下使用强调色底的主按钮（保存/发送/确定等 `c.PrimaryText`）文字可读性不足。
现有通过项：明暗两主题正文/面板 ≥4.5、浅色主按钮 ≥3.0、警示 ≥3.0、禁用 ≥1.8。
建议 diff（`cmd/opstool/theme_windows.go` 深色块，属 Codex/共享主题配置）：
  PrimaryText: rgb(0xFF,0xFF,0xFF) → rgb(0x0B,0x12,0x24)
  验证：`TestV32ContrastTokens` 深色主按钮对比度升至约 8.4。
本包未改该文件（不在 DeepSeek 所有权内），仅记录缺项。
