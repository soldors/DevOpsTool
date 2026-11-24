# D7 · 独立 Win7 SP1 x86 与 Win10 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D7-candidates.txt

## 结论

- 用现行补丁 Go/脚本构建候选并取 SHA + LOCAL 冒烟：
  - **Win7 x86（优先）**：`dist/win7/OpsTool-Win7-x86.exe` PE=i386，SHA256=`9ECC5B4C20E159738F9F2D2D2BA1EAC644340D3B609F974BF56B193B72D06CA3`，当前机 `-smoke` exit 0（LOCAL）。
  - **Win7 x64**：`dist/win7/OpsTool-Win7-x64.exe` PE=x86-64，SHA256=`D2CC56BD77D66CB0A66A61E15AB5A9DF2D1525054EF1695FFAAC6BADE679AB52`，当前机 exit 0（LOCAL）。
  - **Win10/x64（标准 GDI）**：`dist/win10-x64.exe` PE=x86-64，SHA256=`7B03EFFB769DCC55F8C6421C8122DBD27B1FD6D926DF61A40E68A5BC3877979E`，当前机 exit 0（LOCAL）。
  - 构建工具 `go1.26.1 windows/amd64`（Win7 用对应补丁 Go）。
- **独立 Win7 SP1 x86（优先）/Win10 目标机首帧、字体/图标、编辑器、保存对话框、关闭重开**需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 手测路线已给；当前机冒烟与独立实机逐条区分。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Go 1.26.1 + Win7 补丁；无独立 Win7/Win10 目标机。

## 已验（BUILD + LOCAL，`checks/D7-candidates.txt`）

- 三候选（Win7 x86/x64 + Win10 x64）：真实 SHA256 + 架构 + 当前机冒烟 exit 0。

## 手测路线（目标机）

- 拷候选 → `certutil SHA256` 核对（Win7 x86 `9ECC5B4C…D06CA3`、Win7 x64 `D2CC56BD…79AB52`、Win10 x64 `7B03EFFB…77979E`）→ 冷启首帧/字体/图标/编辑器/保存对话框/关窗重开 → `systeminfo` 记录 OS/架构/DPI。优先 Win7 SP1 x86。

## 参考（R09 窗口）

- 复用现行 Win7 构建脚本与 LOCAL 冒烟入口。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
go build -o dist/win10-x64.exe ./cmd/opstool                                                 # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru                        # exit 0 (LOCAL, 3 cands)
```

## 源码改动

- 无产品源码改动。证据 `checks/D7-candidates.txt`。
