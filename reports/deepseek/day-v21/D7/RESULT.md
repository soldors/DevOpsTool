# D7 · Win7 x86 目标机验收 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D7-win7-candidate.txt

## 结论

- 用仓库既有 Win7 补丁 Go 生成本线候选 `dist/win7/OpsTool-Win7-x86.exe`（PE=i386，SHA256=`D53EF937884FCB2ABEC2F43810E82831A77F2A80839548D06AB4E40F11EADB44`，构建 Go=`go1.26.1 windows/amd64` Win7 补丁）；在**当前机 Win11 build26300** 运行 `-smoke -render gdi` exit 0 / PASS（按口径记 **LOCAL**）。
- **独立 Win7 SP1 x86 目标机验收（首帧/字体/双编辑器/右区/默认 GDI）** 需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 构建信息 + 步骤已给。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Win7 补丁 Go 1.26.1；无独立 Win7 SP1 目标机。

## 已验（BUILD + LOCAL，`checks/D7-win7-candidate.txt`）

- 候选 PE=i386、SHA256=`D53EF937…11EADB44`、buildGo=go1.26.1 windows/amd64（Win7 补丁）；当前机 `-smoke -render gdi` exit 0 / PASS。

## 保留 / 引用前序 + 本轮新增

- 复用 night/day 离线采集。**本轮新增**：day-v21 基线重建 Win7 x86 候选取新 SHA，构建工具版本记录，当前机 LOCAL 冒烟 PASS。

## 预期 vs 实际 / 缺什么

- 预期：独立 SP1 x86 测首帧/字体/双编辑器/右区/默认 GDI；条件许可补 x64；目标机 OS/架构/显示状态/操作。
- 实际：候选 + 构建信息 + LOCAL 冒烟 PASS；目标机缺 → PARTIAL。
- 补测：拷候选到 Win7 SP1 x86→`certutil SHA256` 核对 `D53EF937…`→冷启计时+首帧/字体/双编辑器/右区→关闭再启→`systeminfo` 记录 build。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
Start-Process dist/win7/OpsTool-Win7-x86.exe -ArgumentList -smoke,-render,gdi -Wait -PassThru   # exit 0 (LOCAL)
```

## 源码改动（本线所有权）

- 无产品源码改动。证据 `checks/D7-win7-candidate.txt`。
