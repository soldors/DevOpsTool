# 工作区备份、迁移与恢复接线说明（G84–G87）

面向桌面 UI 接线（DeepSeek 维护 cmd/opstool）。实现位于 `internal/core/workspace`，全部入口带定向测试；复跑命令见文末。

## 1. 配置包（里程碑 1）

```
pkg, err := workspace.Snapshot(sourceDir)                     // 只读生成（白名单 + 脱敏）
dest := filepath.Join(outDir, workspace.PackageFileName(pkg.Manifest.GeneratedAt))
err = workspace.WritePackage(pkg, dest)
loaded, err := workspace.LoadPackage(dest)                    // 校验摘要/版本/重复/异常 ID
```

- 包格式：单一 JSON 文件 `*.opsworkspace.json`，`version=1`；未知版本、摘要不一致、重复条目、异常 ID、超限（64MiB）在 `LoadPackage` 拒绝。
- **迁移程度**：资产全部白名单字段完整迁移（含 host/port/database/TLS/只读）；集合/环境/请求的结构与方法完整迁移；明文环境变量值、请求头值、请求正文一律占位（`PendingValue`/空值），URL 去认证信息与查询串；凭据本体与 DPAPI 密文不进包（仅保留 `CredentialRef` 待重绑）；SSH 主机信任批准保持本机归属（包内仅列 `host:port`）。
- **本机归属不迁移**：当前会话、响应正文、审计历史、旧快照、信任指纹。
- 清单：`Manifest.Counts` / `Digests`（节摘要）/ `PackageDigest` / `Pending`（待补字段定位）/ `Notes`（脱敏规则）。

## 2. 预检与应用（里程碑 2）

```
plan, err := workspace.BuildPlan(loaded, targetDir, credLister, trustProbe)  // 只读
report, err := workspace.Apply(loaded, plan, targetDir, workspace.ApplyOptions{Rule: workspace.ConflictSkip})
rec, err := workspace.RecoverPending(targetDir)               // 每次打开前调用（幂等）
```

- 探针适配：凭据列表用 `workspace.RefListerFromEntries(refs)`（或包装 `credentials.Store.List()`）；信任用 `workspace.StoreTrustProbe(sshcfg.Store)`。传 nil 则全部列为需补/需重信任。
- **计划绑定**：`plan.PackageDigest` + 目标三文件摘要；`Apply` 复核，任一变化返回 ErrState"请重新预检"。
- 处置分类：`add / identical / conflict`；同名不同 ID 也计为 conflict（含目标同集合同名请求）。
- 冲突规则：`ConflictSkip`（默认，保留目标）/ `ConflictReplace`（覆盖）/ `ConflictKeepCopy`（副本：新 ID + 名称加"（副本N）"，集合引用自动重映射——`report.Remapped` 返回 old→new）。重复导入同一包：identical 全 no-op，不堆积。
- **单写者前提（G88）**：`Apply` 与 `RecoverPending` 共用**句柄独占锁**（`workspace-import.lock`）——持有者进程保持句柄打开，其他进程/入口打开即共享冲突；持有者进程死亡后操作系统自动关闭句柄，锁立即可接管（崩溃安全，与 PID 复用无关）。所有替换开始前，全部备份先准备并逐字节校验；替换阶段任一失败完整回滚，**回滚失败保留日志/备份/暂存**并显式返回（冷启动可再恢复）。
- **中断恢复（G89 三态机）**：组装全程内存态；导入日志状态 `preparing`（备份未齐、保证未替换任何目标）→ `ready`（全部备份就绪并逐字节校验、替换可能已开始）→ `committed`（新配置完整落盘）。**第一次替换目标文件只允许发生在 ready 状态可靠落盘之后**。
- `RecoverPending`（启动时调用，幂等）按状态处置：
  - **preparing（准备阶段中断）**：原配置完好（状态机保证），仅清理本次导入已确认的暂存材料与预备备份；报告 Notes 标注"准备阶段中断"。
  - **ready / 旧版 staged（恢复未完成）**：可重入回滚——先核验全部必需材料（备份与记载摘要一致；缺失时目标摘要与原始摘要一致），全部恢复并校验成功之前不删除日志与备份；任一次失败都保留全部材料，下一次恢复从中断处继续；全部成功后清理暂存与备份。
  - **committed（已恢复/已提交）**：前滚——保留新配置，清理备份与暂存。
  - **需人工确认（G92 统一规则）**：日志缺失但有遗留材料、日志损坏、日志不可读、版本不受支持、状态未知、含工作区外路径——任一情况一律返回 `ErrStorage`"需人工确认"，目标、备份、暂存与现存日志**全部保持原样**；禁止仅凭备份存在就自动恢复。运维补齐可信恢复证据（有效日志 + 原始摘要）后重试恢复，走完整核验流程。
- **提交标记写入失败**：`Apply` 显式返回 `ErrState`"导入内容已替换，但提交标记写入失败"并保留恢复材料（含暂存目录）——冷启动需人工确认；运维以中断前日志为模板补齐有效日志与原始摘要后，恢复回滚到旧配置，随后可重新导入。
- **备份缺失的证据链（G90/G91）**：替换前每份目标内容的原始摘要记录在日志（`originalSha256`）。恢复前**先核验全部必需材料、不写任何目标**：
  - 备份在场：内容必须与记载的原始摘要**一致**——损坏备份拒绝恢复，目标不被改动；
  - 备份缺失：目标当前摘要与原始摘要**一致**才视为已恢复；
  - **无可信原始摘要证据（旧格式日志或仅有备份）**：返回需**人工确认或补齐恢复材料**的状态——不从待验证的备份自身推断证据，目标与暂存内容不同也不构成恢复证据；文件保持原样；
  - 任一必要材料核验失败 → "恢复未完成"，保留日志、备份与暂存；补齐材料（或修复备份）后重试恢复即续作，全部文件 SHA256 逐项核对。
- **恢复路径策略（G93/G94）**：恢复前按事务用途校验全部路径——暂存目录必须是工作区根目录下 `.wspstage-` 前缀的**直接子目录**且为**真实普通目录**（普通文件、符号链接、目录联接一律拒绝，即使解析目标仍在工作区内）；目标由根目录与允许的配置文件名推导，备份/暂存文件必须与目标同条目；已存在的目标/备份/暂存路径必须为**可信普通文件**（目录、链接、联接、无法确认类型一律拒绝）；Windows 等价路径（分隔符/大小写）合法归一化；缺失文件按事务状态与恢复证据规则处理，不影响已清理事务的幂等续作。校验失败 → "需人工确认"，目标与全部材料原样保留。
- **待恢复事务守卫（G90/G91）**：`Apply` 取得排他锁后、写入任何新暂存/备份/日志**之前**，按与 `BuildPlan` 相同的识别规则检查待恢复事务：**导入日志、遗留备份文件（即使日志已缺失）或孤儿暂存目录任一在位**即返回 `ErrState`"需先恢复上次未完成的导入"，原有材料与目标文件零改动（新导入不得覆盖或清理上一次留下的材料）。日志损坏同样拦截；`RecoverPending` 按备份回退后即可重新预检导入。
- 诊断见 `RecoveryReport.Files`（kept-new / restored-old / removed-partial）。

### 错误处理约定（G88）

| 错误 | 语义 | UI 处理 |
| --- | --- | --- |
| **"工作区忙"**（`Apply`/`RecoverPending` 返回 `ErrState`，含"单写者/工作区忙"） | 另一导入或恢复持锁进行中 | 提示"导入或恢复进行中，请稍候"，不重试轰炸；确认无人操作后（进程死亡会自动释放锁）重试即可成功 |
| **"需补值"**（`apicfg.FreezeRequest/FreezeRequestSecrets` 返回 `ErrInvalid`"变量值待补"） | 请求引用了导入后尚未补值的明文变量 | 冻结即拒绝（发送与重试零出站）；定位 `Manifest.Pending` 的 `env-var-value` 项，引导补值（补后清除 `PendingValue`）；错误只列被引用的待补变量名，未引用的待补变量不阻塞 |
| **"准备阶段中断"**（`RecoveryReport.Notes` 标注） | 导入在备份未齐、未替换任何目标时中断 | 原配置完好无需担心；导入材料已清理，直接重新发起导入即可 |
| **"恢复未完成"**（`RecoverPending` 返回 `ErrStorage`"恢复未完成，已保留导入日志与备份"） | 回滚中途失败，恢复材料在位 | 不删除任何文件；直接重试 `RecoverPending`（可重入，从上次中断处继续）直至成功；每次失败材料均完整保留 |
| **"已恢复"**（`RecoveryReport.RolledForward=true` 或恢复成功且无未完成导入） | 新配置完整保留（前滚）或旧配置完整恢复 | 正常打开工作区；如为新配置完成前滚，按需补凭据/信任 |
| **"需先恢复"**（`Apply` 返回 `ErrState`"需先恢复上次未完成的导入"；`Plan.PendingRecovery=true`） | 目标存在上次导入的日志**或可识别的遗留恢复材料**（备份/暂存目录，即使日志已缺失） | 不发起新导入；先调 `RecoverPending` 完成恢复（或前滚），再重新 `BuildPlan` 并导入 |
| **"需人工确认"**（G92：日志缺失/损坏/不可读、版本不支持、状态未知、含越界路径，或回滚缺少可信摘要证据——恢复返回 `ErrStorage`"需人工确认"） | 缺少可信恢复证据或事务状态无法确认 | **不自动回滚**；目标、备份、暂存与现存日志全部保持原样。运维补齐可信恢复证据（以中断前日志为模板写入有效日志 + 原始摘要）后重试 `RecoverPending` 走完整核验流程；补证前若日志路径被占用需人工移除障碍物 |
- 导入后冷重开经现有 `assets.Open` / `apicfg.Open`；`apicfg.Variable.PendingValue=true` 的明文变量待补值（键与结构已就位），凭据/信任走现有用户流程。

## 3. 旧版受保护变量迁移（里程碑 3）

```
n, err := apiStore.MigrateLegacySecretsChecked(
    func(ref, key, value string) error { return creds.Put(ref, credentials.KindAPIKey, map[string]string{"apiKey": value}) },
    func(ref core.CredentialRef) (bool, error) { return creds.Has(ref) },  // 探针（可由 List 元数据实现）
    apicfg.ConflictReject)   // 冲突拒绝（列出引用）；ConflictOverwrite = 经确认覆盖
```

- 顺序保证：全部凭据完整写入并确认可用 → 才原子提交配置并移除旧明文；配置提交失败时文件保持原样（明文保留、可恢复），凭据写入幂等（重试覆盖同一引用）。
- 冲突：`ConflictReject` 列出冲突引用且零改动；`ConflictOverwrite` 须先经用户确认。既有 `MigrateLegacySecrets` 行为不变（等价于 Overwrite）。
- 中断恢复：提交前崩溃 → 冷重启后待迁移清单完整、已写凭据可解析、重试幂等；提交后崩溃 → 配置完整（无待迁移）。已由真实子进程（`os.Executable` 重执行 + `os.Exit`）与故障注入双重验证。

## 4. 复跑脚本

```
pwsh -NoProfile -File scripts\run-workspace-demo.ps1
```

（内部执行 `go test ./internal/core/workspace -run TestDemoWorkspaceRecoveryRoundTrip -v`，输出三路径演示日志。）

## 5. UI 状态展示建议

- 预检对话框：按 `PlanItem.Action` 分组计数展示，冲突项展开 Detail；`NeedsCredential` / `NeedsTrust` 折叠列出。
- 应用完成：展示 `ApplyReport` 计数与 `Remapped`（副本重映射），提示待补项数（`Manifest.Pending` 或 `NeedsCredential`）。
- 启动时：先 `RecoverPending`，若有恢复动作提示用户"上次导入未完成，已回滚/已完成"。
