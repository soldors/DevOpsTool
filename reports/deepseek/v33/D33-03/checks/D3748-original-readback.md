# D3748 · 原值回读（可复验样本）
样本：`v33copyWin` 三列（空值/文本/Decimal）+ 两行；
- NULL → `cellOriginal` 返回 `"NULL", true`；空串 → `"", false`；
- 高精度 `12345678901234567890.123456789` 原样；代理对 `甲𝕏😀` 原样；
- 整行 `rowOriginal` 以 `\t` 连接。
复验：`定向运行 ./cmd/opstool -run 'TestV33CopyNullVsEmpty|TestV33CopyCJKSurrogate|TestV33CopyDecimal' -json -count=1`。

<!-- g10b -->
<!-- g10c -->
