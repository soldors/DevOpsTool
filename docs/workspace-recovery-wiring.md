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
- **单写者前提**：应用期间持 `workspace-import.lock`（新鲜锁拒绝、陈旧锁接管）；UI 应在离线维护/单写者场景调用。
- **中断恢复**：组装全程内存态，暂存目录 + 日志 + 逐文件原子替换；`RecoverPending` 在启动时调用——staged 残留回滚（备份还原），committed 残留前滚；日志损坏按备份恢复。诊断见 `RecoveryReport.Files`（kept-new / restored-old / removed-partial）。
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
