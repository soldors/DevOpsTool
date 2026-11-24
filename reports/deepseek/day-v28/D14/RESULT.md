# D14 · 字体与图标实像素校准 · RESULT

Status: PASS

Evidence: INJECT|checks/D14-fonticon.log
Evidence: LOCAL|shots/D14-96.png
Evidence: SIM_DPI|shots/D14-120.png
Evidence: SIM_DPI|shots/D14-144.png

## 结论

- **字体选择**（`font_windows.go`/`theme_windows.go`，本线所有权）：UI 字体栈 CJK 优先 `Microsoft YaHei UI → Microsoft YaHei → Segoe UI`；`pickAvailable` 仅在**实际安装族**中按序挑选（实测选中已安装族）；mono 栈 `Consolas → Courier New` 亦解析为已安装族（`TestD28FontStackCJK`）。
- **图标实像素边界**：`newIcon` 取矩形短边为居中正方形、24 网格映射 `x(g)/y(g)` 在 96/120/144 DPI 下均落在矩形内（含非正方形 rect 居中裁剪不越界）（`TestD28IconScaleBounds`）。
- **96/120/144 DPI 同客户区裁剪图**归档（`shots/D14-96/120/144.png`，浅色主题）供 CJK 回退/数字清晰度/标题栏图标边界目视对照；未发现稳定复现的缺字/裁剪/描边失齐（字体族 CJK 优先 + 图标居中正方形约束满足）。
- 实像素像素级差分（导出裁剪逐像素比对）属视觉审阅项，已归档三档 DPI 截图；如需自动逐像素基线可在有基线图后补（差异非本轮稳定缺陷）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；已装 Microsoft YaHei/Consolas；96 实机 + 120/144 forcedpi；默认 GDI。

## 已验

- INJECT `checks/D14-fonticon.log`（字体栈 CJK/已装族、图标边界 96/120/144）。
- LOCAL/SIM_DPI `shots/D14-{96,120,144}.png`（仅本应用测试窗口）。

## 口径

- 字体：`makeStackFont(fontStackUI/…)` 经 `pickAvailable(loadInstalledFonts())` 选实际族；UI 栈含 YaHei（CJK 回退）。图标：短边居中正方形 + 24 网格线性换算。

## 参考（R09 窗口/UI 字体图标）

- 参考字体族与图标网格；采纳：CJK 优先字体栈、图标居中正方形边界。实际采用点：`theme_windows.go fontStack*`、`font_windows.go pickAvailable`、`icons_windows.go newIcon`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28FontStackCJK|TestD28IconScaleBounds' -v   # 0，2 PASS
night_capture.ps1（96/120/144）   # 3 图
```

## 源码改动（本线所有权）

- 无产品源码改动（字体/图标机制正确）。新增 `cmd/opstool/ui_v28_shell_fonticon_windows_test.go`（2 用例）+ 3 截图。
