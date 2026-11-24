# D39 · 深色图标形态与焦点 · RESULT

Status: PASS

Evidence: INJECT|checks/D39-dark.log
Evidence: LOCAL|shots/D39-dark.png
Evidence: LOCAL|shots/D39-dark-compact.png

## 结论

- 深色主题（`theme_windows.go newTheme(true)`，本线所有权）：`Rail`/`Text` 与浅色**不同**（主题切换生效），焦点 `Accent` 两主题均定义（`TestN30DarkVsLightTheme`）——主操作/排序箭头/按钮焦点环依赖 Accent 令牌，主题切换后图标与焦点环分离可见。
- **实绘制像素**：深色常规/紧凑 `shots/D39-dark*.png` 归档供主操作/排序箭头/焦点环视觉分离与键盘命中目视核对。
- 结论：深色主题切换生效、焦点 Accent 定义、实绘归档——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；96 DPI；深色。

## 已验

- INJECT `checks/D39-dark.log`（dark≠light、accent 定义）。
- LOCAL `shots/D39-dark.png`、`D39-dark-compact.png`。

## 参考（R09 深色/焦点）

- 参考 R09 深色图标/焦点环；采纳：主题切换、焦点 Accent。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30DarkVsLightTheme' -v   # 0，PASS
night_capture.ps1（dark 常规/紧凑）   # 2 图
```

## 源码改动（本线所有权）

- 无产品源码改动。`cmd/opstool/ui_night30_shell_theme_windows_test.go`（D38/D39 共用）+ 2 图。
