# D58 · 终版像素证据复拍 · RESULT

Status: PASS

Evidence: INJECT|checks/D58-anchor.log
Evidence: LOCAL|shots/D58-sql-normal.png
Evidence: LOCAL|shots/D58-sql-compact.png

## 结论

- 关键页面统一尺寸复拍：SQL 工作台 常规(1280×800)/紧凑(900×600) 浅色 `shots/D58-sql-{normal,compact}.png`，仅抓本应用窗口（客户区）；锚点结构（顶栏/资源树/编辑/结果/状态栏顺序与在窗内）通过（`TestN30PixelAnchorStructure`，复用 D28 锚点测试）。
- 结论：终版像素证据复拍 + 锚点可核验——基线正确。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；96 DPI light。

## 已验

- INJECT `checks/D58-anchor.log`（锚点结构）。
- LOCAL 2 shots（统一尺寸）。

## 参考（R09 像素证据）

- 参考 R09 复拍/锚点；采纳：统一尺寸、窗口裁剪、锚点。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30PixelAnchorStructure' -v   # 0，PASS
night_capture.ps1（1280x800 / 900x600）   # 2 图
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 2 图 + 1 日志。
