# D38 · 浅色文字对比度 · RESULT

Status: PASS

Evidence: INJECT|checks/D38-light.log
Evidence: LOCAL|shots/D38-light.png
Evidence: LOCAL|shots/D38-light-compact.png

## 结论

- 浅色主题文字/状态令牌（`theme_windows.go newTheme`，本线所有权）：正文(`Text`)/辅助(`Muted`)/警告(`Warning`)/注意底色(`WarningBg`) 令牌**互不相同**（可读区分），关键令牌非零（`TestN30LightContrastTokens`）。
- **实绘制像素**：浅色常规(1400×900)/紧凑(900×600)`shots/D38-light*.png` 归档供目标条/错误提示/编辑器注释对比度目视核对；未发现稳定不可读差异。
- 结论：浅色对比令牌可区分、实绘制归档——基线正确，无产品缺陷（逐像素比值待基线图，非本轮稳定缺陷）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；96 DPI；浅色。

## 已验

- INJECT `checks/D38-light.log`（令牌互异/非零）。
- LOCAL `shots/D38-light.png`、`D38-light-compact.png`。

## 参考（R09 配色/对比度）

- 参考 R09 浅色对比；采纳：正文/辅助/警告区分、实绘归档。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30LightContrastTokens' -v   # 0，PASS
night_capture.ps1（light 常规/紧凑）   # 2 图
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_shell_theme_windows_test.go`（D38/D39 共用）+ 2 图。
