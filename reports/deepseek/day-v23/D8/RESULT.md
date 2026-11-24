# D8 · Win7 SP1 和 Win10 独立验收 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D8-candidates.txt

## 结论

- 用现有补丁 Go/候选脚本构建本线候选并取 SHA + LOCAL 冒烟：
  - **Win7 x86**：`dist/win7/OpsTool-Win7-x86.exe` PE=i386，SHA256=`57F763E929E94E7D6ABAE34D31756FED2EC901E5C0C3C415D3ABDC38F6A1ACEC`，当前机 `-smoke` exit 0（**LOCAL**）。
  - **Win7 x64**：`dist/win7/OpsTool-Win7-x64.exe` PE=x86-64，SHA256=`AEBB2C31D4C1FBACBD6A14E06266F5F43B57E97D4A0E903AE4918BE99B1E0541`，当前机 exit 0（LOCAL）。
  - **Win10/x64（标准 GDI）**：`dist/win10-x64.exe` PE=x86-64，SHA256=`06E50D0BEC808449962AA8D71EC0E09819D137C96C3899A22ED997E973A03A98`，当前机 exit 0（LOCAL）。
  - 构建工具 `go1.26.1 windows/amd64`（Win7 用对应补丁 Go）。
- **独立 Win7 SP1 x86/x64、Win10 目标机的首帧/自绘外壳/SQL 焦点/原生 Scintilla/重启** 需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 手测条件已给；当前机冒烟与独立实机逐条区分。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Go 1.26.1 + Win7 补丁；无独立 Win7/Win10 目标机。

## 已验（BUILD + LOCAL，`checks/D8-candidates.txt`）

- 三候选（Win7 x86/x64 + Win10 x64）：真实 SHA256 + 架构 + 当前机冒烟 exit 0。

## 分层（当前机 vs 独立目标机）

- 当前机 Win11 冒烟：LOCAL PASS（三候选）。
- 独立 Win7 SP1 x86/x64、Win10：**缺**（PARTIAL）。

## 缺什么 / 补测（手测条件）

- 拷候选到目标机 → `certutil SHA256` 核对（Win7 x86 `57F763E9…A1ACEC`、Win7 x64 `AEBB2C31…B1E0541`、Win10 x64 `06E50D0B…3A03A98`）→ 冷启首帧/自绘外壳/SQL 焦点/原生 Scintilla/重启 → `systeminfo` 记录 OS build/架构/显示状态。优先 Win7 SP1 x86。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
go build -o dist/win10-x64.exe ./cmd/opstool                                                 # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru                        # exit 0 (LOCAL, 3 cands)
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 `checks/D8-candidates.txt`。
