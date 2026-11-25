# DeepSeek v32 · 交付状态（整线完成）

## 结论
- 分支 `v32-deepseek`，基线 `1ca823b1`，**250/250 轮完成**：PASS 207 / PARTIAL 43 / BLOCKED 0；五包均 `READY_WITH_GAPS`。
  PASS 205 / PARTIAL 45 / BLOCKED 0；五包均 `READY_WITH_GAPS`。
- 整线 `-Agent DeepSeek -RequireComplete` **退出码 0**。
- HEAD = `2d2739e8` = `v32-D32-05-end`；工作树干净。

## 包与标签
| 包 | 状态 | start | end |
| --- | --- | --- | --- |
| D32-01 | 46 PASS / 4 PARTIAL | `1ca823b1` | `a587a79e` |
| D32-02 | 42 PASS / 8 PARTIAL | `a587a79e` | `8fcf7bab` |
| D32-03 | 42 PASS / 8 PARTIAL | `8fcf7bab` | `c2417c97` |
| D32-04 | 44 PASS / 6 PARTIAL | `c2417c97` | `c605ea0a` |
| D32-05 | 33 PASS / 17 PARTIAL | `c605ea0a` | `2d2739e8` |

## 产品改动（所有权内，2 处 + 1 处修正）
1. `topbar_menu_windows.go setNativeTheme` 释放图标位图缓存。
2. `chrome_windows.go paintFrame` 改写为绘制后定位查找焦点（修复 `-paintprobe` delta=1 回归）。
3. 其余为新增 `ui_v32_*` 测试与 `tasks/long-run-v32/drivers/deepseek/*` 驱动。

## 交 Codex 的两条跨线发现
- `theme_windows.go` 深色 PrimaryText/Accent 对比 2.27（建议 rgb(0x0B,0x12,0x24)）。
- 内嵌 Scintilla 原生子窗 UIA Pane 名称 = 文档正文（需主窗口结构/原生子窗托管调整）。

## 门禁与候选
- 全量 1444 pass / 0 fail / 10 skip；x64/386 build=0；vet=0；候选 paintprobe PASS、keyboardprobe 六模块 OK。
- 四候选（源码 `ba299bb3`，本地 `dist/cand`）：x64 `508408C5…737ED`、x86 `4F03467C…23554`、
  Win7x64 `63EAFB4F…15F3`、Win7x86 `E3831BA7…5F86`；smoke=0。

## 真实缺项
45 项 PARTIAL 全部为环境缺项（独占前台 24 项、目标机 19 项、回环 2 项），逐项附已验层级与复跑步骤；
v31 49 项映射见 `reports/deepseek/v32/D32-05/checks/D3591-v31-map.md`。

## 复跑命令
```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v32/status.ps1" -Agent DeepSeek -WorktreesRoot "D:/Codes/DevOpsTool/.cache/long-run-v32" -RequireComplete
dist\cand\v32-win-x64.exe -render gdi -paintprobe
dist\drivers\uia_receiver_x64.exe --dump-tree <product-pid>
```
