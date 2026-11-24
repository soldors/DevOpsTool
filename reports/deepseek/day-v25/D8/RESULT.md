# D8 · 独立 Win7/Win10 候选 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D8-candidates.txt

## 结论

- 用现行补丁 Go/脚本构建本线候选并取 SHA + LOCAL 冒烟：
  - **Win7 x86（优先）**：`dist/win7/OpsTool-Win7-x86.exe` PE=i386，SHA256=`38040F743706F59DCADA5F519B0A635FB70D8379596AFE1550F82A0F8405BCDE`，当前机 `-smoke` exit 0（LOCAL）。
  - **Win7 x64**：`dist/win7/OpsTool-Win7-x64.exe` PE=x86-64，SHA256=`87FC596C499C8E407BFA516EE384F0C085F91B2AF4EF143389404C56B690BEAF`，当前机 exit 0（LOCAL）。
  - **Win10/x64（标准 GDI）**：`dist/win10-x64.exe` PE=x86-64，SHA256=`031FD6A4757EE646192C225124FDFCA05AEE04894BF4EDB194C666DBDF3EDF6A`，当前机 exit 0（LOCAL）。
  - 构建工具 `go1.26.1 windows/amd64`（Win7 用对应补丁 Go）。
- **独立 Win7 SP1 x86（优先）/Win10 目标机首帧、输入、焦点、关窗重开**需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 手测路线已给；当前机冒烟与独立实机逐条区分。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Go 1.26.1 + Win7 补丁；无独立 Win7/Win10 目标机。

## 已验（BUILD + LOCAL，`checks/D8-candidates.txt`）

- 三候选（Win7 x86/x64 + Win10 x64）：真实 SHA256 + 架构 + 当前机冒烟 exit 0。

## 手测路线（目标机）

- 拷候选 → `certutil SHA256` 核对（Win7 x86 `38040F74…05BCDE`、Win7 x64 `87FC596C…90BEAF`、Win10 x64 `031FD6A4…3EDF6A`）→ 冷启首帧/字体/图标/窗口按钮/编辑器首帧/中文文本/焦点/关窗重开 → `systeminfo` 记录 OS/架构/DPI。优先 Win7 SP1 x86。

## 参考（R09 窗口）

- 复用现行 Win7 构建脚本与 LOCAL 冒烟入口。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
go build -o dist/win10-x64.exe ./cmd/opstool                                                 # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru                        # exit 0 (LOCAL, 3 cands)
```

## 源码改动

- 无产品源码改动。证据 `checks/D8-candidates.txt`。
