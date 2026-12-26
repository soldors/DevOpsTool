# OpsTool 发布前实机破坏性验收清单（10–15 分钟）

面向 `D:\Codes\DevOpsTool\dist\` 的发布产物：

- `OpsTool-Demo-x64.exe`、`OpsTool-Demo-x86.exe`
- `REVISION.txt`、`SHA256SUMS.txt`
- 对应发布归档 `D:\Codes\DevOpsTool\dist\releases\<短码>-<时间戳>\`

配套脚本：`scripts\release-real-machine-inspection.ps1`（预检 + 双架构自动 smoke + 逐项计时/记录）。
空白记录模板：`docs\RELEASE_REAL_MACHINE_ACCEPTANCE_RECORD_TEMPLATE.md`。
本清单是**一次性测试机上的破坏性验收**，不要在装有真实凭据/正在跑业务的机器上执行。

```powershell
.\scripts\release-real-machine-inspection.ps1 -PreflightOnly   # 只做 hash/版本硬闸，约 1 秒
.\scripts\release-real-machine-inspection.ps1 -GuideOnly       # 不提示、只打印五段操作/预期/重点
.\scripts\release-real-machine-inspection.ps1                  # 自动 smoke + 逐项计时问 PASS/FAIL，写 record.md/json
.\scripts\release-real-machine-inspection.ps1 -AutoOnly -SkipHashCheck  # 只验证自动部分（诊断，不得签字）
```
默认输出 `reports\release-real-machine\<时间戳>\`（`preflight.log`、`logs\E1-*.out.txt`、`record.md`、`record.json`）；
若没有指定 `-OutDir` 自动生成。**默认 preflight 发现 hash 不一致会 exit 1 并 STOP**；`-SkipHashCheck`
只能用于调试自动 smoke，不能当验收通过依据。

## 0. 安全边界与前置（先读，不占预算外的操作时间）

- 仅用一次性 Windows 10/11 x64 测试机 + 一次性测试账号；先做系统快照/还原点。
- 备份 `%APPDATA%\OpsTool\settings.json` 与 `%LOCALAPPDATA%\OpsTool\workbench`（包括 `history.jsonl`、`api.json`、`assets.json`、`ssh_hosts.json`、`ssh_trust.json`、`credentials.json`、`ssh_logs`、`instances`）。
- 建议加 `-data-dir D:\tmp\opstool-rm-<run>` 启动普通工作台，避免碰到默认工作区；`-smoke`/`-workspace-check` 自己用隔离目录。
- 管理员 PowerShell 用来断/恢复网卡；第二台设备用 RDP/远控接入测试机；关闭系统“自动更新重启”。
- 先记一份 `Get-Process OpsTool-Demo-*` 应为空；保存当前显示器布局和 DPI（`Get-DisplayResolution` 或 设置→显示）。
- **入口硬闸**：`REVISION.txt` 的提交与本次交付一致；`SHA256SUMS.txt` 与 `Get-FileHash` 逐字一致（大小写不敏感）。不一致 => **PREFLIGHT FAIL，停止，不得继续**，重新打包或更新清单。
- 若真实机无法提供第二块物理屏，只允许用 `-forcedpi=120|144|192` 做**替代检查**并在记录写 “forcedpi 替代，非真实跨屏”，不能算跨屏项 PASS。

> **本次整理时（2026-12-27）的实际预检发现**：`dist\REVISION.txt=52df1d11...` 的
> `SHA256SUMS.txt` 写 x64 `3B1B0BC9…`、x86 `9211CEB4…`，但当前文件 `Get-FileHash`
> 为 x64 `AED57AE6…D19C`、x86 `06B76A31…4746`，**两者不一致**（像是本地开发构建覆盖了
> exe 而 manifest 还是旧版本）。这是 PREFLIGHT FAIL，必须重新出包/刷新 `SHA256SUMS.txt`
> 后再做本清单；不要拿现有 hash 当通过依据。
> 核验命令：
> ```powershell
> $dist='D:\Codes\DevOpsTool\dist'
> Get-Content $dist\REVISION.txt
> Get-Content $dist\SHA256SUMS.txt
> Get-FileHash $dist\OpsTool-Demo-x64.exe,$dist\OpsTool-Demo-x86.exe -Algorithm SHA256 |
>   Format-Table Hash,Path -AutoSize
> ```

## 1. 15 分钟时间轴（按此顺序，掐表）

| ID | 时间 | 预算 | 场景 |
|---|---|---:|---|
| A0 | 00:00–01:00 | 1m | 预检/冻结（hash、版本、基线） |
| A1 | 01:00–03:00 | 2m | 跨屏移动 + 100/125/150/200% 缩放切换 |
| B1 | 03:00–05:00 | 2m | 中文 IME 组合/提交/取消（含光标位置） |
| C1 | 05:00–07:00 | 2m | RDP/远控剪贴板争用 + 复制/粘贴 |
| D1 | 07:00–09:00 | 2m | 断网 → 自动重连/手动重连 + 重试 |
| D2 | 09:00–12:00 | 3m | 强杀 → 重启 → 残留清理 |
| E1 | 12:00–14:00 | 2m | 双架构 amd64/386 启动烟雾（自动） |
| F1 | 14:00–15:00 | 1m | 收尾恢复 + 签字/归档 |

超时写法：每项完成立即在记录表填 `结果`/`用时`/`证据`，不要事后补；若一项失败，保留现场并继续记录其余项
（总判定已 FAIL），最后统一归档。

---

## A0 · 预检/冻结（1m）

**操作步骤**
1. `Get-Process OpsTool-Demo-* -ErrorAction SilentlyContinue` 为空；记录本机 OS build、显示器数量、系统缩放、分辨率、语言、是否 RDP。
2. 运行 `.\scripts\release-real-machine-inspection.ps1 -DistDir D:\Codes\DevOpsTool\dist -PreflightOnly`。
3. 核对 `REVISION.txt`、`SHA256SUMS.txt` 与 `Get-FileHash`；分别执行 x64/x86 `-version`。
4. 记录 `%APPDATA%\OpsTool\settings.json`、`%LOCALAPPDATA%\OpsTool\workbench` 文件数/大小/最新时间；备份一份。

**预期结果**
- 两个 exe 都存在、非零字节；`-version` 均输出 `OpsTool v0.9.0`（同版本）。
- `SHA256SUMS.txt` 的两行 hash 与两个文件 `Get-FileHash -Algorithm SHA256` 一致；`REVISION.txt` 是本次候选 40 位提交。
- `PREFLIGHT PASS`，没有其它 OpsTool 进程；记录文件已建立。
- 任何不一致/版本不符 → 立即 STOP，不执行后续项。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：产物目录 + 启动门（`checkWindowsStartupGate`，Win7 SP1 6.1.7601 起）；`-version` 早退不落工作区。
- 日志：脚本 `preflight.log`，原件 `SHA256SUMS.txt`/`REVISION.txt`；Windows Application 无崩溃事件。
- 句柄：启动前 `GetGuiResources(GDI/USER)` 与进程数（应为 0 个 OpsTool 进程）；记录基线到记录表。

---

## A1 · 跨屏与缩放切换（2m）

**操作步骤**
1. `& D:\Codes\DevOpsTool\dist\OpsTool-Demo-x64.exe -theme dark -module sql`（有 `-data-dir` 则加上一次性目录）。
2. 把窗口拖到第二显示器（两屏缩放不同，如主屏 100% 次屏 150%）；停留 2 秒；再跨回。用 `Win+Shift+Left/Right`、拖动标题栏、最大化→还原各一次。
3. 在设置→显示把系统缩放 100→125→150→200→100（或对可重复场景分别 `-forcedpi 120/144/192` 启动），期间拖窗、开 SQL 查找条（Ctrl+F）、打开连接对话框/设置弹窗；在结果区滚动、点列头、拖动分隔条。
4. 六个模块各点一遍：SQL → API → SSH → 追踪 → 审计 → 资产 → 回到 SQL。

**预期结果**
- 跨屏所在屏幕的 DPI 即时生效，无需重启；窗口、顶栏按钮、状态栏、侧栏/分栏线按同一逻辑 DPI 换算（侧栏默认逻辑宽 268，窄窗 208），无黑边/白缝/裁切/重影；顶部图标和文字不模糊、不变形。
- 命中区与所见一致：点到 `×` 才关查找条；拖分隔条跟手；菜单弹窗箭头在屏幕内；在 125/150/200% 下对话框居中且不超出屏幕。
- 切换模块后字体、行高、`SQL 工具栏/查找条/结果网格` 字体不回退宋体；暗色对比度正常；无闪退。
- 运行 `OpsTool-Demo-x64.exe -paintprobe` 输出 `RESULT=PASS` 且 `gdi-handles start=… end=… delta=0`；`-forcedpi` 四种 DPI 启动均 exit 0。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：`顶栏/窗口控制`、`六模块侧栏与分割线`、SQL 查找条浮窗、结果网格列头、连接对话框、设置弹窗、字体（`Microsoft YaHei UI`/等宽）。
- 日志：`-paintprobe` stdout（`full-repaints...paintCount_delta`、`blank-cursor-moves=200 paintCount_delta=0`、`gdi-handles ... delta=0`、`RESULT=PASS`）；`-keyboardprobe` 的焦点链/标签空值统计。
- 句柄：跨屏/缩放前后各用 `GetGuiResources(hProcess,0/1)` 读一次 GDI/USER；逐次回到基线 ±2/±8 内；若只增不回 → FAIL。工具：`Get-Process` 的 `.HandleCount` 是内核句柄，不能当 GDI/USER 用。

---

## B1 · 中英文 IME 组合/取消（2m）

**操作步骤**
1. 系统切换中文输入法（微软拼音或第三方，注：切到“中文”非英文）。SQL 编辑器里输入拼音 `dingdan`，出现候选条，按 1/空格选“订单”，再键入 `编号`；整句如 `SELECT 订单编号 FROM 订单表`。
2. 在 SQL 查找条（Ctrl+F）输入拼音，候选浮在输入框附近，用方向键选词、空格提交；在组合过程中按 **Esc**（应先取消候选，查找条仍开着、已有查询文本保持），再正常关闭查找条。
3. 在 API 的 URL 输入框/响应查找条、SQL 左侧对象搜索框，重复“拼音→候选→空格提交”和“拼音→Esc 取消”各一次。
4. 组合到一半按 `Alt+Tab` 切到别的窗口再回来；组合态时切模块（SQL↔API）后回 SQL。检查 sql 输入没有残留拼音字母、没有重复提交。

**预期结果**
- 候选窗出现在当前输入光标下方（不是屏幕角落/鼠标旁）；中文按正确字号/颜色显示，非方块、非宋体。
- 提交后：每个汉字只出现一次、原选区/光标位置正确、英文 SQL 语法着色不被破坏；中文输入不丢失/不重复。
- **Esc 只取消本次组合**（候选消失，不产生文字）；不关闭查找条/弹窗、不把未提交的拼音写成 SQL。
- 组合中切换窗口或模块后：回来时无幽灵候选/旧组合文字残留，无崩溃、无 `Application Error` 事件。
- `-keyboardprobe` 输出 `RESULT=PASS` 且各模块 `blank_labels=0`。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：Scintilla SQL 编辑器（含 CJK 宽字符与光标对齐）、`sql-find-input` 浮窗、API URL 输入、`api-resp-find`、`sql-obj-search`、SSH 终端输入（如可用）；`WM_IME_STARTCOMPOSITION/WM_IME_COMPOSITION/WM_IME_ENDCOMPOSITION` 路径。
- 日志：`-keyboardprobe` stdout；应用 console stderr 无 WM_IME 异常；`Get-WinEvent -FilterHashtable @{LogName='Application';Level=2} -MaxEvents 20` 无 OpsTool Application Error。
- 句柄：连续 10 次组合→取消后 GDI/USER delta ≤2/≤8；输入法 `ImmGetContext/ImmReleaseContext` 无泄漏；未提交文字不得进入 `history.jsonl`（审计无输入内容）。

---

## C1 · RDP/远控剪贴板争用（2m）

**操作步骤**
1. 用 RDP（或远控）接入测试机，客户端和本机都勾选“剪贴板共享”；`Set-Clipboard 'OPS-SENTINEL-<run>'`。
2. SQL 结果表选中一行→Ctrl+C（或右键复制该行）→`Get-Clipboard -Raw` 比对精确一致（无截断、无额外换行）。到记事本 Ctrl+V 再比对一次。
3. 制造争用：另开一个 PowerShell 运行“持锁 2 秒”的片段（见下）；在 OpsTool 里立刻再点复制（或复制 API cURL / 审计摘要）。重复成功/争用各 3 次。
4. 释放后立刻重试复制；再用远控端连续改写剪贴板（中文、“\\r\\n”、长文本），在 API body/SSH 终端粘贴（不按 Enter）；验证取最新内容。

```powershell
Add-Type @'
using System; using System.Runtime.InteropServices;
public static class ClipHold {
  [DllImport("user32.dll", SetLastError=true)] public static extern bool OpenClipboard(IntPtr h);
  [DllImport("user32.dll")] public static extern bool CloseClipboard();
}
'@
$h=[ClipHold]::OpenClipboard([IntPtr]::Zero); if (-not $h) { throw 'clipboard busy' }
Start-Sleep -Milliseconds 1500; [ClipHold]::CloseClipboard() | Out-Null
```

**预期结果**
- 成功回读内容与选中内容逐字符相同；中文、引号、换行、tail 不丢失，无 NUL 截断。
- 争用期间 OpsTool 的复制操作在 1 秒内返回失败提示：如 `复制失败：剪贴板被占用` / `无法写入剪贴板，请重试`；**不冻结 UI、不崩溃**、不显示“已复制”的假成功、不把原剪贴板吞为空（Open 失败不应 Empty）。
- 释放后一次重试成功；不残留 `OpenClipboard` 未关句柄；远控断开恢复后粘贴能取最新内容。
- 连续 20 次成功/失败复制后 GDI/USER 不持续增长（delta ≤2/≤8）。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：SQL 结果区复制（`copyResultRowAction`）、API cURL/诊断/响应正文复制、审计摘要复制、SSH 终端粘贴、API body 批量粘贴；Toast 文字。
- 日志：console/stderr 无异常；`Get-Clipboard -Raw` 对拍写进记录；Windows Application 无崩溃。
- 句柄：`GetGuiResources` 每次争用循环前后读数；GDI/USER 是否回基线；`Process.HandleCount` 只看趋势；如复制后有残留全局内存，GDI 会涨。

---

## D1 · 断网 → 重连（2m）

**操作步骤**
1. 连一个**授权的测试 SSH 主机**建立会话（工作台开启“设置→SSH→断线重连”，默认开）；终端里执行 `echo begin` 确认。
2. 管理员 PowerShell 记下当前测试网卡名并禁用 8–10 秒（先用 `Get-NetAdapter` 确认是测试用的那块，不影响本机管理链路）：
   `Disable-NetAdapter -Name '<TEST_NIC>' -Confirm:$false; Start-Sleep 8; Enable-NetAdapter -Name '<TEST_NIC>' -Confirm:$false`
3. 断网期间看终端状态；恢复后等 30 秒（重试间隔 1.5 秒、最多 3 次），看是否 `sshConnected` 并可再输入 `echo after`；若失败点“重连”。
4. 同时另开一个 API 到受控超时/不可达地址的请求；断网→恢复后看是否归类失败/超时、停止按钮可用；点重试应可再发。
5. 断网期间做一次新 SQL 连接尝试 → 应返回可读错误（不是无限转圈/崩溃）；恢复后可连。

**预期结果**
- 意外断线后提示 `连接意外中断，正在自动重连（1/3）…`（最多 3 次），不自动重放旧输入；恢复后重连成功且是**新代次**（不把旧代次迟到行画到新屏），可重新输入；手动“重连”可用。
- 用户主动断开/关标签不触发自动重连；认证失败/指纹变化不自动重试（只显示错误）。
- API 挂起请求在断网时能取消/超时并分类（`timeout`/`failed`），UI 不冻结；停止/重试按钮恢复可点。
- `%LOCALAPPDATA%\OpsTool\workbench\ssh_logs\` 的会话日志不产生半截/重复的额外文件；`history.jsonl` 末行是完整 JSON（`Get-Content ... -Tail 1 | ConvertFrom-Json` 成功）。
- 恢复后 `Get-Process OpsTool-Demo-*` 数量与基线一致，无额外僵尸进程；GDI/USER 回到基线±2/±8。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：SSH 终端/状态徽标/自动重连（`ssh_reconnect`）、API 发送/取消/重试、SQL 连接、Toast；`ssh_keepalive` 心跳。
- 日志：`%LOCALAPPDATA%\OpsTool\workbench\ssh_logs\*`（时间戳连续、无 `.tmp` 残留）；`%LOCALAPPDATA%\OpsTool\workbench\history.jsonl` 尾部可解析；`Get-WinEvent Application` 无错误。
- 句柄：断网→恢复每阶段 `GetGuiResources` 读 GDI/USER；恢复后回基线；`Get-Process` check working set not runaway.

---

## D2 · 强杀 → 重启 → 残留清理（3m）

**操作步骤**
1. 在 D1 的会话里开一个 SFTP 下载（选一个大文件到 `D:\tmp\opstool-rm\downloads\`，进度过 10% 即可）。
2. 用任务管理器“结束任务”或 `Stop-Process -Name OpsTool-Demo-x64 -Force`（确认 PID 对）；`Get-Process OpsTool-Demo*` 应为空。
3. **不要手工删** `.opstool-instances`；立即重新启动同一个 exe（同一 `-data-dir`）；看是否成功进入（不是“工作区正在使用”/崩溃），看是否提示恢复/是否出现上次的杂乱状态；再打开 SQL/API/SSH 各一眼。
4. 检查残留：
   - `Get-ChildItem $env:LOCALAPPDATA\OpsTool\workbench -Force` 正常文件：`history.jsonl`,`api.json`,`assets.json`,`credentials.json`,`ssh_hosts.json`,`ssh_trust.json`,`ssh_logs`,`instances`,`tracer`；`.opstool-instances` 是预期的 0 字节共享锁文件（不是残留，不能删）。
   - 在下载目录/工作区递归搜 `*.sftpdl-*`、`.wspstage-*`、`.wspjournal-*`、`.opstool-export-*.tmp`、`.opstool-*.tmp`、`.api-resp-*`、`.settings-*.tmp`、`.opstool-zmodem-*.part`（若有临时文件且无进程占用→FAIL）。
   - `Get-Content ...\history.jsonl -Tail 1 | ConvertFrom-Json`；`-workspace-check` 输出 PASS。
5. 如手工清理：仅删除**本次 run** 的 `D:\tmp\opstool-rm`、明确由本次产生的 `.sftpdl-*`（先确认没有 OpsTool 进程）；清理完再跑一次 `-workspace-check` 必须 PASS。
6. 故意测一次“已有实例”行为：先开正常窗口，再双击同一 exe → 应唤起已有实例；关了后再开 → 正常。若开「允许多开」应看到“独立工作区 N”而不是篡改主工作区（可选 30 秒）。

**预期结果**
- 强杀后锁由 OS 释放：立即重启成功，**不能**报“OpsTool 工作区正在使用”。
- 数据库/历史可读、无半条 JSON/重复记录；上次未完成导入如存在，应出现 `已自动恢复上次中断的工作区导入` 且文件一致。
- 无 `.sftpdl-*` 临时文件残留（旧目标文件要么原样、要么完整）；`-workspace-check` PASS；`Get-Process` 只 1 个新进程。
- 开→关→再开 3 轮后句柄、进程、内存回基线：GDI delta ≤2，USER ≤8，goroutine/内存不持续增长。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：`.opstool-instances` 单实例锁、`workspace.RecoverPending`/`workspace-import.journal`、SFTP `.sftpdl-*` 临时清理/原子提交、`history.jsonl` 尾行、`ssh_logs`、`tracer` 缓存。
- 日志：`history.jsonl` JSON 解析；`Get-WinEvent -FilterHashtable @{LogName='Application'; Level=2} -MaxEvents 20` 无 Application Error；运行 console `-workspace-check` 的 `PASS workspace access and isolated live startup`。
- 句柄：强杀前后和重启后 `GetGuiResources` 读数；`Get-Process` 的 PrivateMemory/WorkingSet 与 `HandleCount`；残留用 `Get-ChildItem ... -Force -Recurse` 列表存档。

---

## E1 · 双架构 amd64/386 启动烟雾（2m，可自动）

**操作步骤（脚本的 `-AutoOnly` 会自动做前 3 步）**
1. 对 `OpsTool-Demo-x64.exe` 与 `OpsTool-Demo-x86.exe` 各运行：
   - `-version` → 必须打印 `OpsTool v0.9.0`
   - `-smoke -render gdi` → 必须 exit 0，且 stdout 含：
     `PASS SQL completion: typed sel, displayed list, accepted SELECT`
     `PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`
   - `-workspace-check` → exit 0 且 stdout `PASS workspace access and isolated live startup`
2. 两条 `-smoke` 后确认 `Get-Process OpsTool-Demo-*` 为空；`%TEMP%\opstool-verification-*` 无本次新增（`-smoke` 用 `useTemporaryUserProfile` 自动清）；`-workspace-check` 不留 `.startup-check-*`。
3. 若 `-smoke` 的 stderr 有例外或 exit≠0 立刻 FAIL，但把 stdout/stderr 全存 `logs\E1-*`。
4. 可选 30 秒：x64 `-keyboardprobe` 与 x64 `-paintprobe` 也应 `RESULT=PASS`（完整门禁）。

**预期结果**
- 架构：x64 在 x64 Windows 原生运行，x86 通过 WOW64 也能启动；两者均能完成上列 3 条，无“不是有效 Win32 应用”/缺失 DLL。
- exit code 0；输出完全匹配上述字符串；无残留进程/临时目录。
- 两版 `-version` 输出一致且与 `REVISION.txt`/发布记录一致。

**重点盯防模块 / 日志 / 句柄检查点**
- 模块：Win32 GDI 启动、SQL 编辑器高亮/标签/3000 UI 回调、workspace 隔离 startup、版本号；32 位地址空间/字体加载。
- 日志：脚本保存 `logs\E1-x64-version.out/.err`、`logs\E1-x64-smoke.out/.err`、`logs\E1-x86-*`、每个 `exit=...`；`-version` 文本。
- 句柄：`-smoke` 结束其进程退出（不要求读其 GDI，进程级已结束）；可选 `-paintprobe` stdout `gdi-handles ... delta=0`。`Get-Process` 确认无残留 `OpsTool-Demo-*`。

---

## F1 · 收尾、恢复、证据与判定（1m）

**操作步骤**
1. 恢复：`Enable-NetAdapter <TEST_NIC>`（若已启用忽略）；显示缩放回原值；删除/恢复系统剪贴板到哨兵或空；关掉所有 OpsTool 窗口。
2. 用 `scripts\release-real-machine-inspection.ps1` 产出的记录（或手填模板）补全每项：`结果（PASS/FAIL/BLOCKED）`、`用时`、`证据文件名`、`GDI/USER 前→后`、`问题号/备注`。
3. 归档：`sha256` 快照、`REVISION.txt`、日志、截图、`longrun`/`paintprobe` stdout 放同一 `D:\Codes\DevOpsTool\reports\real-machine-<date>\`。
4. 签字：操作人 / 复核人 / 时间 / 机器名 / 显示器 / 输入法版本 / OS build / 候选提交。
5. **最终判定**：所有 `必检` 为 PASS 才可放行；任一 FAIL/阻塞、或预检 hash 不一致 = 不放行。`BLOCKED` 不得改写成 PASS。

**重点盯防 / 检查点**
- 恢复后 `Get-Process OpsTool-Demo-*` 无残留；网络可通；剪贴板可被 `Get-Clipboard` 读取；屏幕缩放回原；计划任务/自启无新增。
- 归档目录 include：`preflight.log`、`auto-smoke.log`、`record.md`、`longrun-report.json`（如跑了长跑）、全部 stdout/stderr、截图。
- 清理确认：无 `.sftpdl-*`、`.wspstage-*`、`.wspjournal-*`、`.api-resp-*` 等临时残余；无意外 `opstool-verification-*` 新增（只列不乱删别人旧目录）。

---

## 判定速查（本条清单的硬阈值）

| 项目 | PASS | FAIL（退回） |
|---|---|---|
| 预检 | SHA256 与 SHA256SUMS、REVISION、-version 三者一致；无 OpsTool 旧进程 | 任一不一致、版本不符、旧进程占用 |
| 跨屏/缩放 | 全部模块无裁切/黑区、不重启跟随，`-paintprobe RESULT=PASS` | 画面截断、控件点不中、缩放后字号/行高异常、崩溃 |
| IME | 提交不重/不漏/不乱码，Esc 只取消组合，`-keyboardprobe` PASS | 组合中关窗、残留拼音/方块字、Esc 关错弹窗或提交乱码 |
| 剪贴板 | 成功文本逐字等值；争用≤1s 给失败 toast 不卡；释放后重试成功 | UI 卡死/假成功/清空原剪贴板/文本截断又声称成功 |
| 断网重连 | 1–3 次自动重连能恢复；日志/JSON 完整 | 无提示卡死、旧代次乱入、重复 history、永久无法重连 |
| 强杀 | 立即重启成功、无临时残留、`-workspace-check` PASS | “工作区正在使用”假锁、半条 JSON、`.sftpdl-*` 残留 |
| 双架构 | x64+x86 3 条 smoke 全 exit0 且输出匹配，无残留进程 | 任一 exit≠0、缺 DLL/不是 Win32 应用、输出缺行 |
| 句柄 | 阶段前后 GDI delta≤2、USER delta≤8 并回基线 | 连续两轮仍单向增长；或 GDI 超过基线 +2 |
| 时长 | 记录完整、≤15 分钟 | 超时且未记录原因（仍须完成判定） |

> 句柄读法：`GetGuiResources(GetCurrentProcess,0)=GR_GDIOBJECTS`, `1=GR_USEROBJECTS`；做 3 次采样回
> 到基线才记 PASS。`Get-Process.HandleCount` 只是内核句柄，不能替代这两个计数。
