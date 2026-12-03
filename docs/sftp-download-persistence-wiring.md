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

## 7. 下载任务中心接线（G-TC-M1/M2）

- 生产入口 `startDownload` → `sshLive.downloadTask`：另存为/取消/覆盖
  确认保留，归属复核（会话代次+目录代次+路径）通过后用
  `DownloadTask` 登记并启动；`sftpTransfer.taskID` 与 `transferOwner.taskID`
  承载 TaskID/TransferID 关联。
- 任务库位于应用数据目录 `sftp-downloads`；初始化失败（含单写者冲突）
  → `sshLive.taskCenterErr`：下载入口明确提示并阻止本次传输，SSH 终端
  与远端目录浏览独立可用。
- 生命周期：`openSSHLive` 打开、`sshLive.close()` 释放写者锁（生产与
  测试清理共用 `closeLiveBoth`）；关闭后重开离线读回任务、顺序与尝试链。
- 只读投影：`mgr.TaskView(taskID)` / `mgr.TaskViews()`（按 Seq 升序），
  脱敏 DTO（状态中文说明、尝试链、审计状态、在途 TransferID、恢复材料
  提示）；任务中心列表/详情零拨号，重启后只查本地记录。
- 持久任务的审计走 `AttachAudit` 单一路径（桌面侧包装 `RecordForSFTPAsset
  + RecordOnce`，资产/环境按登记主机归属）；事件分发对 taskID 非空的
  传输跳过旧审计写入，避免双写。

## 8. 联审修复（G-TC-FIX1–3）

- FIX1：`sshHostForTask` 冻结资产 ID 严格匹配——原 ID 缺失即拒绝重试
  （同地址/同用户名新资产不得接管），归属不明确拒绝；无资产 ID 的历史
  记录保留 host:port:user 兼容匹配。拒绝发生在解析凭据/拨号/新尝试登记
  之前。
- FIX2：覆盖授权绑定用户确认时看到的文件——桌面在确认弹框前用
  `ssh.FingerprintTarget` 读取指纹；首次下载经
  `downloadTaskWithFingerprint`（内核提交前复核），重新确认经
  `ReconfirmOverwriteConfirmed`（确认期间内容变化/被替换/由无到有/无法
  核验 → 保留原授权与现有文件，提示重新确认）。
  `ReconfirmOverwrite(taskID)` 保留为内核直接重绑入口（调用方自行确认）。
- FIX3：登记时冻结审计环境归属（`TransferTaskSpec.Environment` 随 spec
  持久化）；即时审计与冷重开补写均依据该归属，不依赖 UI 主机清单，也不
  随主机编辑改写历史。缺少环境证据的旧记录保留待对账并返回明确原因
  （审计模型无未知环境值，不默认记为测试环境）。
