# D4 · 独立 Win7 SP1 x86 启动验证 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D4-win7-x86-candidate.txt

## 结论

- 复用离线候选工具构建 Win7 x86 正式候选（`dist/win7/OpsTool-Win7-x86.exe`，PE=i386，SHA256=`D4A7387F7DF1FEED17344F6A705199F806BB74BC6AAA6495828F79A5E9E2F3FE`）；**当前机（Win11 26300）** `-smoke -render gdi` **exit 0 / PASS**（LOCAL，保持 LOCAL，不顶替目标机）。
- **独立 Win7 SP1 x86 目标机（冷启/主窗/Scintilla/中文标签/关闭再启）真实取证**需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 步骤已给。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300，Arch 64；Win7 补丁 Go。**无独立 Win7 SP1 目标机**。

## 已验（BUILD + LOCAL，`checks/D4-win7-x86-candidate.txt`）

- 候选 `pe=i386`、`sha256=D4A7387F…E9E2F3FE`；当前机 `-smoke -render gdi` exit 0 / `PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`（LOCAL）。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v14/v17/v18 离线候选工具。**本轮新增**：day-v19 集成基线上重建 Win7 x86 候选取新 SHA（源码变化），当前机 LOCAL 冒烟 PASS。

## 预期 vs 实际 / 缺什么

- 预期：授权目标机核对候选 x86 冷启、主窗/Scintilla/中文标签、关闭再启；实机 OS build/SHA/启动退出/目标窗记录。
- 实际：候选 + LOCAL 冒烟 PASS；**目标机实机未取得**。缺：独立 Win7 SP1 x86 目标机。
- 补测：拷候选→`certutil SHA256` 核对 `D4A7387F…`→冷启计时+截图首帧/中文标签/Scintilla→关闭再启→`systeminfo` 记录 build。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
Start-Process dist/win7/OpsTool-Win7-x86.exe -ArgumentList -smoke,-render,gdi -Wait -PassThru   # exit 0 (LOCAL)
```

## 源码改动

- 无产品源码改动。证据 `checks/D4-win7-x86-candidate.txt`。
