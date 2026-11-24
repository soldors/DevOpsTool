# G1 · 统一前台驱动的动作门禁 · RESULT

Status: PASS

Evidence: INJECT|checks/G1-gate-run.log
Evidence: LOCAL|checks/G1-crosspid-driver.ps1

## 结论（可复用 Go 门禁模块 day22Gate + 真实顶级窗口）

`day22Gate`（本线 ui_v22 测试文件内可复用模块）：四级检查（对话框标题族/独占许可/可见性/PID/owner 根/挂起）+ 精确标题干扰窗拒绝 + **接受/拒绝计数与拒绝原因全记录** + **输入门禁**（拒绝分支零输入；成功分支必须经 PermitAction 计数入口）。

复演矩阵（真实 CreateWindowExW 顶级窗，本测试进程所有）：

- 许可缺失 → 全拒绝（permission-missing）。
- 独占许可 → 目标窗放行 + PermitAction 计数（accepted=input=1）。
- 同名干扰窗（day22-B）→ title-not-target 拒绝。
- 隐藏窗 → invisible-lock-or-hidden 拒绝（模拟锁屏/不可确认独占；真实锁屏引用 day-v19 08C 截图分列）。
- 非目标窗 → title-not-target 拒绝。
- **跨 PID 场景**：双独立进程同名窗的 PID 拒绝由 v21 双进程驱动（G1-crosspid-driver.ps1，day-v21 已实证 5 场景）承载。

同进程无消息泵窗口的 GetWindowTextW 会阻塞——标题经创建登记表读取（本轮实证并固化为模块口径）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G1UnifiedActionGate' -v` → exit 0。

## 补测条件

真实锁屏下的门禁分支（锁屏模拟已覆盖 invisible 分支）。

（检查点同步：testMode 口径。）
