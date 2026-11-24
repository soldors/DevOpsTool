# D12 · 字体回退与关键图标 · RESULT

Status: PASS

Evidence: INJECT|checks/D12-fonticon.log
Evidence: LOCAL|shots/D12-96.png
Evidence: SIM_DPI|shots/D12-120.png
Evidence: SIM_DPI|shots/D12-144.png

## 结论

- **字体回退**（`font_windows.go`/`theme_windows.go`，本线所有权）：
  - UI 栈中文优先 `Microsoft YaHei UI → Microsoft YaHei → Segoe UI`；brand `Segoe UI → YaHei UI`；mono `Consolas → Courier New`；`pickAvailable` 仅在**已安装族**中选（`TestN30FontStacks` 验证三栈均解析为已安装族 + UI 含 CJK）。
- **关键图标边界**：`newIcon` 居中正方形、24 网格换算在 96/120/144 均落在矩形内（含非正方形裁剪）（`TestN30IconBounds`）。
- **96/120/144 裁剪图**归档（`shots/D12-96/120/144.png`，浅色）供标题栏/表头/动作图标目视对照；未见稳定复现缺字/裁剪。
- 结论：字体回退与图标边界正确——无产品缺陷（视觉逐像素基线待基线图，非本轮稳定缺陷）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；已装 YaHei/Consolas；96 实机 + 120/144 forcedpi。

## 已验

- INJECT `checks/D12-fonticon.log`（三字体栈/图标边界）。
- LOCAL/SIM_DPI `shots/D12-{96,120,144}.png`。

## 口径

- `makeStackFont(fontStack*)` 经 `pickAvailable(loadInstalledFonts())`；图标短边居中正方形 + 24 网格线性换算。

## 参考（R09 字体/图标）

- 参考字体族与图标网格；采纳：CJK 优先栈、图标居中正方形。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30FontStacks|TestN30IconBounds' -v   # 0，2 PASS
night_capture.ps1（96/120/144）   # 3 图
```

## 源码改动（本线所有权）

- 无产品源码改动（正确）。新增 `cmd/opstool/ui_night30_shell_fonticon_windows_test.go`（2 用例）+ 3 截图。
