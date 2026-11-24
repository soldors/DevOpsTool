# D7 · Win7 x86 独立目标机补测 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D7-win7-candidate.txt

## 结论

- 复用离线采集工具，在 day-v20 集成基线构建 Win7 x86 候选（`dist/win7/OpsTool-Win7-x86.exe`，PE=i386，SHA256=`8F4EFC8FE81EB7B2180EC5209D8B1B7493AD19BDB6D9B71DB3D37A92363B58B7`）；**当前机 Win11 build26300** `-smoke -render gdi` exit 0 / PASS（LOCAL，不顶替目标机）。
- **独立 Win7 SP1 测试机真实冷启/编辑/关闭再启、补丁与模块加载核对**需可用目标机；本会话无 → **PARTIAL**。候选 SHA + 步骤已给。

## 实际环境

- 构建/当前机：Windows 11 专业版 build 26300；Win7 补丁 Go；无独立 Win7 SP1 目标机。

## 已验（BUILD + LOCAL，`checks/D7-win7-candidate.txt`）

- 候选 PE=i386、SHA256=`8F4EFC8F…3B58B7`；当前机 `-smoke -render gdi` exit 0 / PASS。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v14/v17/v18/v19 离线采集。**本轮新增**：day-v20 基线重建 Win7 x86 候选取新 SHA（含 day-v19 修正与 day-v20 UIA 改动），当前机 LOCAL 冒烟 PASS。

## 预期 vs 实际 / 缺什么

- 预期：有 Win7 SP1 测试机时执行合并候选冷启、编辑、关闭再启，核对适用补丁与模块加载（目标 OS/位数/完整 SHA/首帧）。
- 实际：候选 + LOCAL 冒烟 PASS；目标机缺 → PARTIAL。
- 补测：拷候选到 Win7 SP1 x86→`certutil SHA256` 核对 `8F4EFC8F…`→冷启计时+首帧/中文标签/Scintilla→关闭再启→`systeminfo` 记录 build；对照当前机 LOCAL。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
Start-Process dist/win7/OpsTool-Win7-x86.exe -ArgumentList -smoke,-render,gdi -Wait -PassThru   # exit 0 (LOCAL)
```

## 源码改动

- 无产品源码改动。证据 `checks/D7-win7-candidate.txt`。
