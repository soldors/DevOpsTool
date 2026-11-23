# D5 · Win7 x86 冷启动真实取证 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D5-current-smoke.txt
Evidence: BUILD|checks/D5-candidates-sha.txt

## 结论

- 复用 night-v14 候选采集方式，构建 Win7 x86 候选（`dist/win7/OpsTool-Win7-x86.exe`，PE=i386，SHA256=`D8E9CD82A631FD08A760148F7A276CC154279A481EBAE0EF1B0141EDAFCA2E4C`）与 x64（`7A75D80F…9A9422D18DF9E503`）；**当前机（Win11 build26300）**LOCAL 冒烟 `-smoke -render gdi` exit 0（x86/x64 均 PASS）。
- **独立 Win7 SP1 x86 目标机冷启动真实取证（首帧/Scintilla 加载/字体回退/关闭再启 + 目标系统截图）需可用的 Win7 SP1 目标机**；本会话无该目标机，故真实取证 **PARTIAL**（当前机冒烟按 LOCAL 单列，不顶替目标机）。可复跑工具/步骤已给。

## 实际环境

- 构建机/当前机：Windows 11 专业版 build 26300，Arch 64 位；Win7 补丁 Go `go-win7-local-1.26.1`（go1.26.1）。**无独立 Win7 SP1 目标机**。

## 已验（LOCAL/BUILD，`checks/D5-current-smoke.txt`、`checks/D5-candidates-sha.txt`）

- 候选：Win7-x86 `arch=i386 sha256=D8E9CD82…FCA2E4C`；Win7-x64 `arch=x86-64 sha256=7A75D80F…8DF9E503`；标准 x86 `arch=i386 sha256=E65FEF90…BD3E0422`。
- 当前机（Win11）逐个 `-smoke -render gdi`：Win7-x86 exit=0、Win7-x64 exit=0、std-x86 exit=0（冒烟 PASS，属当前机 LOCAL，**非** Win7 目标机）。

## 保留 / DevTools 适配（R09）

- 参考 DevTools R09。候选采集工具见 night-v14 `candidate-acceptance.ps1` 模式（采集 OS/架构/PE/SHA/exit），本项用等效内联命令产出 `D5-candidates-sha.txt`。

## 预期 vs 实际

- 预期：独立 Win7 SP1 目标机检查 x86 首帧、Scintilla 加载、字体回退、关闭再启；真实目标系统、候选 SHA256、冷启/再启时间、首屏截图。
- 实际：候选已构建 + 当前机 LOCAL 冒烟 PASS；**目标机真实冷启取证未取得**（无 Win7 SP1）。

## 失败条件 / 缺什么

- 缺：**独立 Win7 SP1 x86 目标机**（可通过 RDP/物理机访问），用于冷启动首帧截图、Scintilla 加载、字体回退、关闭后再启动计时。

## 补测步骤（交测试员，目标机）

1. 拷贝 `OpsTool-Win7-x86.exe` 到目标机独立目录；`certutil -hashfile OpsTool-Win7-x86.exe SHA256` 与 `D8E9CD82…FCA2E4C` 核对。
2. 冷启动计时（进程启动→首帧可见，用录屏/日志时间戳）；截图首帧（含顶栏/编辑器/结果区）。
3. 检查 Scintilla 加载（编辑器渲染 SQL 高亮）、字体回退（中文顶栏/等宽数字）；关闭→再次启动计时与首帧。
4. `systeminfo` 记录 OS/SP/架构；对照当前机 LOCAL 冒烟结论。

## 命令与退出码

```
$env:GOARCH=386; go build -o dist/opstool-v17-x86.exe ./cmd/opstool                 # 0
scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe   # 0
Start-Process dist/win7/OpsTool-Win7-x86.exe -ArgumentList -smoke,-render,gdi -Wait -PassThru   # exit 0 (LOCAL)
```

## 源码改动（本线所有权内）

- 无产品源码改动。证据：`checks/D5-candidates-sha.txt`、`checks/D5-current-smoke.txt`。
