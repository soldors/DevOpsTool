# D6 · 目标机离线验收工具 · RESULT

Status: PASS

Evidence: TARGET|checks/acceptance-opstool-night-x64-20261123T180158Z.json
Evidence: TARGET|checks/acceptance-OpsTool-Win7-x64-20261123T180159Z.json
Evidence: INJECT|checks/candidate-acceptance.ps1

## 结论

- 交付一键离线验收脚本 `candidate-acceptance.ps1`（本任务 checks/ 内，测试员可直接运行），采集：实际 OS(Caption+build)、host 架构与 DPI、候选 PE 架构、候选完整 SHA256、大小、启动退出码、耗时、`-smoke` 结果与末行。
- 在当前机用 **两个真实候选各运行一次**，均 exit 0 / smoke PASS（TARGET 层，当前机实跑）；独立 Win7 SP1 / Win10 的线下取证步骤见下（目标实跑缺失，单列 PARTIAL，见 FINAL）。

## 当前机实跑（`checks/acceptance-*.json`）

| 候选 | host OS | PE | SHA256 | exit | DPI | smoke |
| --- | --- | --- | --- | --- | --- | --- |
| std x64 | Win11 专业版 build 26300 | x86-64 | F0C707E01AAEB4B643EC9FCE5276865E7C44E88062F39B900AB07154F4E735A6 | 0 | 96 | PASS |
| Win7 x64（当前机运行） | Win11 专业版 build 26300 | x86-64 | 7A75D80FCF445BD71803DC639A23B2805A7EEC311EC4A93E9A9422D18DF9E503 | 0 | 96 | PASS |

（另 dev 侧构建还有 std x86 `…x86.exe`、Win7 x86 `…Win7-x86.exe`，工具同样适用，本次按要求取两个真实候选实跑记录。）

## 工具用法（测试员）

```
pwsh -NoProfile -File candidate-acceptance.ps1 -Exe <candidate.exe> [-Render gdi] [-OutDir <dir>]
# 输出 record(JSON) 到 stdout 并写 acceptance-<name>-<utc>.json；PASS 退出 0，FAIL 退出 1
```

要点：GUI 子系统 exe 用 `Start-Process -Wait -PassThru` + 重定向取真实退出码（`&`/`$LASTEXITCODE` 对 WINDOWS 子系统返回 null 会误判）。

## 独立 Win7 SP1 / Win10 线下取证步骤（目标实跑，本次缺，单列）

Win7 SP1（x64/x86）：
1. 拷贝 `OpsTool-Win7-<arch>.exe` 到目标机独立目录；`certutil -hashfile <exe> SHA256` 与上表核对。
2. `pwsh -File candidate-acceptance.ps1 -Exe OpsTool-Win7-<arch>.exe`（目标机若有 PowerShell）；无则手测：
   `OpsTool-Win7-<arch>.exe -smoke -render gdi` → 期望末行 `PASS Win32 GDI: ...` 且 `%ERRORLEVEL%=0`。
3. `systeminfo | findstr /B /C:"OS 名称" /C:"OS 版本"` 记录 build；截图首帧，核对顶栏图标/字体回退/编辑器高度。

Win10（x64）：
1. 同上核对 `opstool-night-x64.exe` SHA256。
2. `-smoke -render gdi/d2d` 各一次，记录退出码；`winver`/`Get-ComputerInfo` 记录 build 与缩放。
3. 切浅/深主题截同尺寸前台图；核对 Scintilla 子窗与结果区。

## 命令与退出码

```
pwsh -NoProfile -File checks/candidate-acceptance.ps1 -Exe dist/opstool-night-x64.exe -OutDir checks        # exit 0，PASS
pwsh -NoProfile -File checks/candidate-acceptance.ps1 -Exe dist/win7/OpsTool-Win7-x64.exe -OutDir checks   # exit 0，PASS
```

## 源码改动

- 无产品源码改动；工具为 PowerShell 脚本，置于本任务 checks/ 供测试员直接运行。候选构建与当前机冒烟分别标注（编译=BUILD/本地构建，冒烟=TARGET 当前机）。

## 证据

- `checks/candidate-acceptance.ps1`（工具）
- `checks/acceptance-opstool-night-x64-20261123T180158Z.json`
- `checks/acceptance-OpsTool-Win7-x64-20261123T180159Z.json`
