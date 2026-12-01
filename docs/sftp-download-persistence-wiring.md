# SFTP 下载任务持久化与冷启动恢复接线说明（G-SFTP-M1–M4 + G-SFTP-FIX + G111）

面向桌面 UI 接线（DeepSeek 维护 cmd/opstool）。实现位于 `internal/adapters/ssh`（taskstore*.go、taskstore_m2_test.go 等），全部入口带定向测试。

## 1. 持久化存储（M1）

```
store, _ := ssh.OpenTaskStore(filepath.Join(dataDir, "sftp-downloads"))
defer store.Close()
mgr, _ := ssh.NewTransferManagerWithStore(trust, dispatcher, store)
```

- 同目录只允许一个活跃写者（句柄独占锁）；Close 后旧实例拒绝写入（ErrState）。
- 每任务一个版本化 JSON 记录（`tasks/<taskID>.json`，原子发布，1MiB 上限）。
- 冷重开：`NewTransferManagerWithStore` 加载任务登记（原 TaskID、顺序、尝试链保留）；查询零网络。
- 登记持久化失败 → 明确失败（ErrStorage），不启动无身份的后台传输。

## 2. 提交边界与中断判定（M2）

| 阶段证据 | 中断判定 | 用户可见 |
| --- | --- | --- |
| `downloading`（临时路径已登记） | 中断（目标不存在，临时保留——尚无摘要） | failed，可重试 |
| `commit-prepared`（临时 SHA256 已落盘） | 目标不存在 → 中断；目标 SHA256 一致但无发布证据 → commit-unknown | failed / commit-unknown |
| `published` + TransferID 绑定（G111） | 目标 SHA256 一致 → 已提交；目标缺失 → commit-unknown（G111：不降级为中断） | succeeded / commit-unknown |
| SHA 不一致或无法核验 | 提交状态未知 | commit-unknown，可重试 |

- commit-prepared 落盘失败 → 中止发布（原文件保留）。
- 清理只操作 SHA256 与预备摘要一致的本尝试临时文件；同名替换保留现场。

## 3. 审计对账（M3）

```
mgr.AttachAudit(func(req ssh.TaskAuditRequest) (bool, error) {
    ev := core.Event{Kind: core.EventSFTP, ID: req.TransferID, State: req.State,
        CorrID: req.TaskID, Attempt: req.Attempt}
    outcome := &ssh.TransferOutcome{...}
    ev.Payload = outcome
    rec, ok := audit.RecordForSFTPCorrelated(ev, req.Target, req.TaskID, req.StartedAt)
    if !ok { return false, nil }
    return auditSvc.RecordOnce(rec)
})
```

- RefID=TransferID、CorrID=TaskID、AttemptIndex 为尝试序号。
- 终态先可读 → 再写审计；审计不可用 → 待对账状态持久化。
- G114：`AttachAudit` 回调在 `m.mu` 内捕获副本、解锁后调用——捕获后
  替换回调不影响本次审计，下一次终态使用新回调。
- G114：`AuditWritten=true` 仅在审计实际写入后设置（不预置）——崩溃
  路径（空阶段/downloading/commit-prepared 目标缺失）为真实失败终态，
  `ReconcileAudit` 如实补写失败记录；commit-unknown 不编造终态（不写
  审计、不标记）。
- 冷重开 `ReconcileAudit(fn)` 幂等补写；重复对账零写入。
- 记录只含脱敏显示摘要（无凭据与原始连接串）。

## 4. 最小接线示例（DeepSeek）

| 场景 | 入口 | 用户可见 |
| --- | --- | --- |
| 启动 | `OpenTaskStore(dataDir/sftp-downloads)` + `NewTransferManagerWithStore` | 单写者冲突 → 已有实例 |
| 只读列表 | `store.ListTasks()` | 原 TaskID/顺序/尝试链 |
| 冷重开状态 | `mgr.TaskState(taskID)` / `mgr.TaskAttempts(taskID)` | 零网络 |
| 需要核对的提交状态 | state=commit-unknown | "提交状态未知"提示 |
| 显式重试 | `mgr.RetryTask(ctx, taskID, secrets, onProgress)` | 新 TransferID、尝试递增 |
| 重新确认 | `mgr.ReconfirmOverwrite(taskID)` | 绑定目标当前内容 |
| 取消 | `mgr.Cancel(transferID)` | canceled 终态 |
| 对账 | `mgr.ReconcileAudit(fn)` | 幂等补写 |
| 关闭 | `mgr.Close()` + `store.Close()` | 释放锁，可重开 |

## 5. DownloadOpts 迁移

旧 `mgr.DownloadOpts(ctx, target, secrets, remote, local, opts, onProgress)` → 新 `mgr.DownloadTask(ctx, spec, secrets, onProgress)`（spec 冻结资产/远端/目标/覆盖授权）。`DownloadOpts` 的直接路径保留不动。

## 6. 复跑命令

```
go test ./internal/adapters/ssh -run 'TestTaskStore|TestPersistentManager|TestM1|TestM2|TestM3|TestM4|TestExternalAuditConsumer' -count=1 -v
go test ./internal/adapters/ssh -count=1
go vet ./...
```
