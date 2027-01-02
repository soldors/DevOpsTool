# RC2 发行准备清单与实机兼容性矩阵

本文记录 `v0.1.0-rc.2` **本地源码候选演练**之后的发行准备状态。它明确区分三个互不推出的状态，任何一项都不能由另一项自动推导：

1. **本地候选自动检查通过**（`local_candidate_automatic_checks_passed`）：在隔离桌面、小型夹具和补丁 SDK 下完成的可重复自动化门禁。
2. **实机证据已收集**（`real_machine_evidence_collected`）：在专用交互式 Windows 实机与真实外设会话中逐条留存的观察记录。
3. **允许公开发行**（`public_release_allowed`）：需要项目所有者完成许可、第三方声明、版本策略、发布仓库、签名与回退决策。

本地 RC2 演练的 `public_release_allowed` **恒为 `false`**；即使将来 13 项实机证据全部齐备且所有者审批齐全，也不能由本地演练脚本自行授权发布。

## 1. 本地候选自动检查通过（本轮状态）

由 `.\scripts\p31-candidate.ps1 -Mode Full -Version v0.1.0-rc.2` 生成 `p31-candidate.json`、`p31-manifest.txt`、`p31-steps.log`、唯一源码 ZIP 与同名 `.sha256`。报告固定标记 `formal_release = false`（布尔值），并记录：

- 源提交 `source_commit`、模块树 `module_tree`、模块布局 `module_layout`（`nested-module` 或 `standalone-root`）、Git 仓库根和模块前缀。
- 冻结基线 `C40893D68BF7D05C57123E6D4D891E8A7A3EA2C6D671BC9C50A8579D85DD156B` 与当前 `docs/REFERENCE.md` 的 SHA256；`api_diff` 必须为纯新增（`ADDED` 数量等于 `changes`，`REMOVED/CHANGED/STRUCT` 均为 0）。
- 归档 `source_zip`、`source_sha256`、`archive_entries`、`archive_source_matches = true`：逐文件 Git blob 身份与提交树一致，且仅含 `winui/` 根模块。
- 两套 SDK（`modern` 与 `win7`）各自独立的 `toolchains.<sdk>.framework_gate = PASS`、真实 `go_version`/`goroot`、双架构 `amd64,386`；`win7.patched_sdk` 为 XTLS/go-win7 补丁标记，**不等于真实 Win7 SP1 实机测试**。
- `example_matrix.<arch>.<name> = PASS` 兼容键；`example_matrix_by_toolchain.<sdk>.<arch>.<name>` 与 `example_runs.<sdk>.<arch>.<name>` 分列两套 SDK × 双架构 × 8 个示例的实际进程状态、烟测参数、耗时步骤与 hello PNG 像素证据。
- 模板 `template.matrix`（Minimal 双架构）与 `template.workbench`：生成器支持 `-Template Workbench` 时自动加入生成/构建/依赖闭包/烟测；本基线生成器不提供该参数时记为 `not_supported_by_baseline_generator`，不冒充通过，也不复制未合并实现。
- `readiness`（`winui.readiness.v1`）三态裁决与失败保护：进程失败、坏归档、脏模块、非空输出目录均不发布成功标记或覆盖已有候选。

自动化只覆盖隔离桌面（`host.RunChecks`）、合成数据与离线缓存；不访问真实剪贴板、真实前台、真实 IME 候选窗、真实文件选窗、真实显示器或交互会话。

## 2. 实机证据已收集（当前全部待测）

下表 13 项与 `readiness.real_machine_evidence.required` 一一对应。当前没有任何实机证据，状态均为**待测**；补丁 SDK 测试、隔离桌面自动化和 CI runner 一律不得记作实机通过。证据 JSON 必须绑定 `candidate_version` 与 `candidate_source_sha256`，每项填写 `id`、`status: "pass"`、`method: "real-machine"`、`real_machine: true`、`environment`、`evidence`、`reviewer`、`date(YYYY-MM-DD)`；`environment` 不得包含 SDK、toolchain、simulated、isolated、CI runner 或虚拟机描述。

| ID | 项目 | 责任角色 | 复核步骤（专用交互会话/实机） | 当前状态 |
| --- | --- | --- | --- | --- |
| `win7-sp1-real-machine` | 真实 Windows 7 SP1 | 兼容性 QA | 在物理 Win7 SP1 安装候选 exe，验证启动、字体回退、中文显示、原生子窗与焦点、GDI/USER 句柄回收 | 待测 |
| `modern-windows-real-machine` | 现代 Windows 10/11 | 兼容性 QA | 在物理现代 Windows 启动，验证双窗口、弹窗遮罩与焦点恢复、深浅色主题 | 待测 |
| `windows-32bit-real-machine` | 32 位 Windows | 兼容性 QA | 在 32 位系统运行 386 产物，检查大地址/内存与渲染一致性 | 待测 |
| `windows-64bit-real-machine` | 64 位 Windows | 兼容性 QA | 在 64 位系统运行 amd64 产物，检查原生子窗和打印/字体 | 待测 |
| `dpi-cross-monitor` | 跨 DPI 与跨显示器 | UI QA | 双屏不同缩放（100%/125%/150%/200%）拖动窗口与弹窗，复核命中、IME 候选位置和资源回收 | 待测 |
| `light-dark-theme` | 浅色/深色主题 | UI QA | 交互切换主题，检查全部语义色、系统暗色模式和原生控件底色一致 | 待测 |
| `high-contrast` | 高对比度 | UI QA / 无障碍 | 开启系统高对比度，验证 `EnableHighContrast`、语义主题映射与焦点框 | 待测 |
| `screen-reader` | 读屏器 / UIA | 无障碍 QA | 使用真实读屏器遍历自绘子树、表格 Grid/GridItem 与原生 Edit，确认不重复代理 | 待测 |
| `chinese-ime` | 中文 IME | 本地化 QA | 真实前台输入法组合、候选窗定位、提交与失焦恢复 | 待测 |
| `rdp-session` | RDP 会话 | 运维 / QA | 远程桌面连接、断连冻结恢复、锁屏/解锁与剪贴板重定向 | 待测 |
| `file-dialogs` | 系统文件选窗 | UI QA | 取消、覆盖确认、Unicode 路径、多选与关闭后焦点恢复 | 待测 |
| `clipboard` | 剪贴板 | UI QA | 真实系统剪贴板复制/粘贴、RDP 延迟与非交互会话行为 | 待测 |
| `long-run-handles` | 长跑与 GDI/USER | 性能 QA | 长时运行与反复开窗/关窗，监测 GDI/USER 句柄净增长与内存 | 待测 |

证据文件模板：

```json
{
  "candidate_version": "v0.1.0-rc.2",
  "candidate_source_sha256": "<与 p31-candidate.json 一致>",
  "items": [
    {
      "id": "win7-sp1-real-machine",
      "status": "pass",
      "method": "real-machine",
      "real_machine": true,
      "environment": "物理 Windows 7 SP1 台式机，交互会话",
      "evidence": "检查记录编号、截图与句柄读数",
      "reviewer": "独立 QA 姓名",
      "date": "2027-01-02"
    }
  ],
  "owner_approvals": {
    "license": false, "third_party_notices": false, "version_policy": false,
    "release_repository": false, "signing": false, "rollback": false
  }
}
```

复核命令：

```powershell
.\scripts\p31-candidate.ps1 -Mode Audit -Audit Readiness -Version v0.1.0-rc.2 -CandidateDir <候选目录> -ModuleDir . -EvidencePath <证据.json>
```

缺项、坏值、工具链冒充或候选绑定不匹配会使 `real_machine_evidence.state` 变为 `missing`/`incomplete`/`invalid`，`real_machine_evidence_collected` 为 `false`；`public_release_allowed` 始终为 `false`。

## 3. 允许公开发行（当前未授权）

以下决策由项目所有者独立完成，本轮**不替所有者决定**，也不执行任何发布动作：

| 待决事项 | 当前状态 | 说明 |
| --- | --- | --- |
| 许可协议 | 待所有者决定 | 当前没有为独立 WinUI 模块指定公开分发许可；不得擅自添加或更改许可 |
| 第三方声明 | 待所有者决定 | 框架仅依赖标准库与 `golang.org/x/sys`；正式分发需统一声明与合规审阅 |
| 版本策略 | 待所有者决定 | 当前仅本地 `v0.1.0-rc.2` 演练；未改应用版本、未打标签 |
| 发布仓库 | 待所有者决定 | 未创建远端、未推送、未打开外部仓库 |
| 签名 | 待所有者决定 | 未签名、未生成正式校验和分发渠道 |
| 回退 | 待所有者决定 | 需确定已发布版本回退路径与通知流程；当前只需回到已核验的旧本地候选 |

只有上述事项全部由所有者书面确认、最终集成候选在干净提交上重做并通过完整门禁后，才可由集成流程考虑公开发行。本目录脚本始终不创建标签、不推送、不签名、不上传、不发布。

## 4. 外部验证入口与缺失证据

- P37 独立外部消费项目不在框架包内，不能塞入 ZIP。集成人须用最终 ZIP 在独立仓库复验依赖闭包、离线构建与 `-smoke`。
- `templates/workbench` 与本基线无关：若最终集成后的生成器支持 `-Template Workbench`，候选 Full 会自动探测并执行生成/构建/依赖/烟测；否则报告 `not_supported_by_baseline_generator`。
- 当前缺失：全部 13 项实机证据、全部 6 项所有者发行决策。
