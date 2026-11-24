# D8 · Win7/Win10 候选首帧与输入复验 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D8-candidates.txt

## 结论

- 用现行补丁 Go/脚本构建本线候选并取 SHA + LOCAL 冒烟：
  - **Win7 x86**：`dist/win7/OpsTool-Win7-x86.exe` PE=i386，SHA256=`591DB88F86ACF4639EF9B4661A2E076BB46A05E1960BCC666105DC1AF60B30DB`，当前机 `-smoke` exit 0（LOCAL）。
  - **Win7 x64**：`dist/win7/OpsTool-Win7-x64.exe` PE=x86-64，SHA256=`4A5E4527CF9FB734BCD66A922C983402C73BB1B889FA516EF51E37263589AB3F`，当前机 exit 0（LOCAL）。
  - **Win10/x64（标准 GDI）**：`dist/win10-x64.exe` PE=x86-64，SHA256=`CB7563A9FC47A170A2B44F4C7DB9DE28FFCC41243D24E66ED6BF86FD31777FDB`，当前机 exit 0（LOCAL）。
  - 构建工具 `go1.26.1 windows/amd64`（Win7 用对应补丁 Go）。
- **独立 Win7 SP1 x86（优先）/Win10 目标机首帧、字体、图标、窗口按钮、编辑器首帧、中文文本、关窗重开**需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 手测路线已给；当前机冒烟与独立实机逐条区分。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Go 1.26.1 + Win7 补丁；无独立 Win7/Win10 目标机。

## 已验（BUILD + LOCAL，`checks/D8-candidates.txt`）

- 三候选（Win7 x86/x64 + Win10 x64）：真实 SHA256 + 架构 + 当前机冒烟 exit 0。

## 手测路线（目标机）

- 拷候选到目标机 → `certutil SHA256` 核对（Win7 x86 `591DB88F…B30DB`、Win7 x64 `4A5E4527…89AB3F`、Win10 x64 `CB7563A9…777FDB`）→ 冷启首帧/字体/图标/窗口按钮/编辑器首帧/中文文本/关窗重开 → `systeminfo` 记录 OS/架构/DPI。优先 Win7 SP1 x86。

## 参考

- 复用现行 Win7 构建脚本与 LOCAL 冒烟入口。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
go build -o dist/win10-x64.exe ./cmd/opstool                                                 # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru                        # exit 0 (LOCAL, 3 cands)
```

## 源码改动

- 无产品源码改动。证据 `checks/D8-candidates.txt`。
