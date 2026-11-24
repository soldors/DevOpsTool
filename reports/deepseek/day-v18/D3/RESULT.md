# D3 · Win7 SP1 x86 首帧与编辑器 · RESULT

Status: PARTIAL

Evidence: BUILD|checks/D3-win7-candidate.txt

## 结论

- 复用 night-v14 D6 离线采集方式，构建 Win7 x86 正式候选（`dist/win7/OpsTool-Win7-x86.exe`，PE=i386，SHA256=`285A565AF5D6E7286715721191D845746C2C1054B5224DA30BE724443ADB7562`）；在**当前机（Win11 build26300）** `-smoke -render gdi` **exit 0 / PASS**（LOCAL，不顶替目标机）。
- **独立 Win7 SP1 x86 目标机（或目标镜像）冷启/再启、DLL 加载、Scintilla 首帧、字体与程序操作的真实取证**需可用目标机；本会话无该目标机 → **PARTIAL**。采集工具/步骤已给。

## 实际环境

- 构建机/当前机：Windows 11 专业版 build 26300，Arch 64；Win7 补丁 Go `go-win7-local-1.26.1`（go1.26.1）。**无独立 Win7 SP1 目标机**。

## 已验（BUILD + LOCAL，`checks/D3-win7-candidate.txt`）

- 候选：`dist/win7/OpsTool-Win7-x86.exe`，`pe=i386`，`sha256=285A565A…ADB7562`。
- 当前机（Win11）`-smoke -render gdi`：`currentMachineSmokeExit=0`、`PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`（LOCAL）。

## 保留 / DevTools 适配（R09）；引用前序 + 本轮新增

- 复用 night-v14 D6 候选采集工具（candidate-acceptance 模式）。**本轮新增**：在 day-v18 合并基线上重建 Win7 x86 候选并取新 SHA256（本基线源码与 night-v14 不同，SHA 已变化），当前机 LOCAL 冒烟 PASS。

## 预期 vs 实际

- 预期：授权独立 Win7 SP1 x86 冷启+再启，检查 DLL 加载/Scintilla 首帧/字体/程序操作；真实 OS build/架构/候选 SHA256/退出与首帧证据。
- 实际：候选构建 + SHA256 + 当前机 LOCAL 冒烟 PASS；**目标机真实首帧/再启取证未取得**。

## 失败条件 / 缺什么 / 补测步骤

- 缺：**独立 Win7 SP1 x86 目标机或目标镜像**（RDP/物理机可访问）。补测：
  1. 拷 `OpsTool-Win7-x86.exe` 到目标机独立目录；`certutil -hashfile … SHA256` 与 `285A565A…ADB7562` 核对。
  2. 冷启计时（进程→首帧可见）并截图首帧；检查 DLL 加载（无缺失错误）、Scintilla 高亮、字体回退。
  3. 关闭→再启计时与首帧；`systeminfo` 记录 OS build/架构。
  4. 对照当前机 LOCAL 冒烟结论。

## 命令与退出码

```
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
Start-Process dist/win7/OpsTool-Win7-x86.exe -ArgumentList -smoke,-render,gdi -Wait -PassThru   # exit 0 (LOCAL)
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据 `checks/D3-win7-candidate.txt`。
