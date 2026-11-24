# D8 · Win7/Win10 候选独立目标机取证 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D8-candidates.txt

## 结论

- 用现有构建流程出**本线候选**并取 SHA + LOCAL 冒烟：
  - **Win7 x86**：`dist/win7/OpsTool-Win7-x86.exe`，PE=i386，SHA256=`FA2895455B6410096EA48749E464521E5265DAABEAECBB8C244829E2CC53B792`，当前机 `-smoke -render gdi` exit 0 / PASS（**LOCAL**）。
  - **标准 x64（Win10/11 通用 GDI）**：`dist/win10-x64.exe`，PE=x86-64，SHA256=`9CE1D53DA63CF8E4223C530E309F5AE28590AB80832403013D159ED38263B505`，当前机 `-smoke` exit 0 / PASS（**LOCAL**）。
  - 构建工具：`go1.26.1 windows/amd64`（Win7 用对应补丁 Go）。
- **独立 Win7 SP1 x86 / Win10 目标机首帧、原生编辑、重开** 需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 手测条件已给。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Go 1.26.1 + Win7 补丁；无独立 Win7/Win10 目标机。

## 已验（BUILD + LOCAL，`checks/D8-candidates.txt`）

- Win7 x86 `sha256=FA289545…CC53B792`、exit 0；标准 x64 `sha256=9CE1D53D…8263B505`、exit 0；buildGo 记录。

## 分层（当前机 vs 独立目标机）

- 当前机 Win11 冒烟：LOCAL PASS（两候选）。
- 独立 Win7 SP1 x86 / Win10 目标机：**缺**（PARTIAL）。

## 保留 / 引用前序 + 本轮新增

- 复用 night/day 离线采集。**本轮新增**：day-v22 基线重建 Win7 x86 与标准 x64 候选取新 SHA，构建工具记录，当前机 LOCAL 冒烟 PASS。

## 缺什么 / 补测（手测条件）

- 独立目标机：拷候选→`certutil SHA256` 核对（Win7 `FA289545…`、x64 `9CE1D53D…`）→冷启计时+首帧/原生编辑/重开→`systeminfo` 记录 OS build/架构/显示状态。Win7 使用 Win7 补丁 Go 构建（已）；Win10 用标准 x64。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
go build -o dist/win10-x64.exe ./cmd/opstool                                                 # 0
Start-Process <cand> -ArgumentList -smoke,-render,gdi -Wait -PassThru                        # exit 0 (LOCAL, both)
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 `checks/D8-candidates.txt`。
