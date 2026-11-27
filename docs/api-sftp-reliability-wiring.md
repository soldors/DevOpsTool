# API / SFTP 可靠性接线说明（G77–G79）

本文面向桌面 UI 接线（DeepSeek 维护的 cmd/opstool）。列出发送、取消、重试、下载、覆盖确认、审计查询的调用入口与最小正常调用示例，并界定旧终态隔离、重试许可与覆盖确认的规则。全部入口已带定向测试；示例代码均为可编译调用形状（包内路径见各节）。

## 1. API 发送 / 取消 / 重试（internal/core/httpsvc）

### 1.1 发送（受保护凭据）

```
bridge := httpsvc.NewBridge(svc, creds)                    // svc: *Service, creds: core.CredentialResolver
id, resp, err := bridge.SendProtected(ctx, localTag, frozen, ref, limit)
```

- `id` 是本次发送的运行身份（`core.RequestID`）；事件 `core.EventHTTPRequest` 以 `ev.ID == string(id)` 归属。
- 事件序列：`sending → succeeded / failed / canceled`，每个 RequestID **恰一次终态**。
- 凭据解析、字段校验、HTTPS 门禁（回环豁免）在提交前完成，失败零出站。
- `limit` 传 0 用默认预览上限（1MiB）。

### 1.2 取消

```
svc.Cancel(string(id))    // 或取消派生 ctx；两者都触发 canceled 终态
```

取消后远端结果不确定（副作用请求可能已生效）；迟到响应不会覆盖取消终态。

### 1.3 显式重试

```
prev := httpsvc.OutcomeOf(frozen, id, resp, sendErr, 1)     // 由上次返回值构建摘要
id2, resp2, sum, err := svc.SendRetry(ctx, prev, frozen, secrets, limit,
                                     httpsvc.RetryOptions{ConfirmSideEffect: true})
```

规则（服务端强制，UI 无需自行判断）：

- 每次重试生成**独立 RequestID**；`sum.Attempt = prev.Attempt + 1`；`sum.LogicalID` 关联同一逻辑请求（冻结模板 ID）。
- **重试绑定原始发送（G80）**：`prev.Binding`（冻结内容摘要）必须与 `frozen.Binding()` 一致。换环境、换解析后目标、方法、头、正文或受保护变量使用位置变化的重试一律拒绝（**零出站**）。`prev` 必须经 `OutcomeOf` 构建（手工构造的摘要因缺失 Binding 一律拒绝）。UI 语义：重试按钮只能对"上一次原样发送"生效；修改请求后重新发送要走新发送。
- 副作用方法（POST/PUT/PATCH/DELETE）必须 `ConfirmSideEffect: true`（用户显式动作）；上次终态为取消/超时/失败时，错误文案自带"远端结果不确定"警示——UI 直接展示 `err.Error()` 即可。
- `prev.LogicalID != frozen.RequestID` 时拒绝（防跨请求误重试）。

### 1.4 结果摘要与比较

```
sum := httpsvc.OutcomeOf(frozen, id, resp, err, attempt)    // 稳定摘要：Outcome/StatusCode/Truncated/Elapsed…
sum.RemoteStateUncertain()                                  // 副作用请求"结果不确定"提示依据
httpSvcCanCompare := httpsvc.CanCompare(a, b)               // 比较许可
```

- `Outcome` 五分类：`succeeded`（2xx）/ `status-error`（非 2xx 完整响应）/ `timeout` / `canceled` / `failed`；截断用 `sum.Truncated` 单独标记。
- **比较许可**：同 `LogicalID` 且同 `EnvironmentID`，且双方 `Outcome ∈ {succeeded, status-error}`。换环境、取消、超时、网络失败一律不可比较。

### 1.5 UI 隔离规则

- 每个标签页/发送卡片以 RequestID 为准归属事件与响应；重试产生新 RequestID 后，旧卡片的终态**不迁移**，保持只读。
- 允许重试的状态：`status-error / timeout / canceled / failed`；`succeeded` 后如需再次发送按新发送处理（副作用仍走确认）。
- 关闭服务（`svc.Close()`）后所有入口返回 ErrState；标签页销毁时应先 Cancel 再 Close。

## 2. SFTP 下载任务与重试（internal/adapters/ssh）

### 2.1 提交任务（冻结资产/远端/目标/覆盖授权）

```
spec := ssh.NewTransferTaskSpec(assetID, target, remotePath, localPath, overwrite)
xferID, err := mgr.DownloadTask(ctx, spec, secrets, onProgress)   // 第 1 次尝试
```

- `spec.TaskID` 是逻辑任务身份；每次尝试独立 `TransferID`，`mgr.TaskAttempts(taskID)` 返回整链。
- 目标存在且 `overwrite=false` 时**同步拒绝**（ErrState，原文件保留），任务状态 `target-conflict`。
- 事件 `core.EventSFTP` 载荷 `*TransferProgress` / `*TransferOutcome` 携带 `TaskID` + `AttemptIndex`（独立下载为空，不计入任务链）。

### 2.2 重试（从头交付）

```
xferID2, err := mgr.RetryTask(ctx, spec.TaskID, secrets, onProgress)
state, attempts, lastErr := mgr.TaskState(spec.TaskID)
```

- 仅允许从 `canceled / failed / target-conflict` 重试；在途拒绝重复提交，成功后无需重试。并发重试恰有一次被接受。
- **终态回调内可立即重试（G80）**：任务聚合状态在终态事件发布**之前**标记——订阅者在 `failed/canceled/succeeded` 回调内调用 `TaskState` 已读到终态，回调内 `RetryTask` 可行；旧尝试的后续清理不再改写任务状态。
- 重试永远从头下载（临时文件 + 原子提交，无续传）。
- **覆盖授权绑定目标内容（G81）**：提交时把授权绑定到目标当前内容指纹（SHA256；目标不存在绑定为空）。每次尝试提交前与提交边界（rename 前）复核：目标被外部新建/替换 → 明确冲突（"目标文件已变化，超出原覆盖授权"），**保留现有文件**，旧授权不覆盖新内容。同目标并发下载因此恰一成功、另一方 target-conflict。
- **新建目标的原子拒绝覆盖（G83）**：授权时目标不存在（空指纹）的任务即使携带 Overwrite=true，提交也走 `commitNewFile` 原子拒绝覆盖路径——最终核验通过后、提交前被其他写者抢先创建的目标会得到明确冲突（"目标已被其他程序创建，超出本次授权（授权时目标不存在）"，`ErrState`，任务置 target-conflict，对方文件保留），绝不覆盖；无竞争时提交成功、允许覆盖的提交函数零调用。只有授权时目标确已存在（绑定非空指纹）且当前指纹仍匹配，才进入允许覆盖路径（`replaceFile` 原子替换）。临时文件清理与"目标已存在"错误映射均以实际选择的提交方式为准（非 Windows 硬链接成功后仍会移除临时名）。
- **原链重新确认**：`mgr.ReconfirmOverwrite(taskID)` 把授权重新绑定到目标当前内容（仅终态可调用），随后 `RetryTask` 完整提交；UI 在 `target-conflict` 后的覆盖确认对话框应调用它而不是另建任务——包括"授权时不存在、提交时被抢先创建"的场景（重新确认即把授权绑定到对方文件，再次重试经已授权替换覆盖）。
- **已存在文件的已授权替换边界（G83）**：仅当授权时目标存在、当前指纹与授权时一致时才执行 `replaceFile` 替换；替换与外部写者的竞争边界见提交边界并发保证（TOCTOU 窗口内不承诺拦截外部写者）。
- **提交边界并发保证（如实说明）**：同一管理器内按**归一化目标路径**（分隔符与盘符大小写等价形式合并）串行化"最终指纹核验 + 提交"（G82）——同目标并发下载恰一成功、其余 target-conflict；不同目标互不阻塞；下载过程不经门控。核验与 rename 之间的 TOCTOU 窗口仍存在，本边界保证"同路径提交互斥 + 授权后内容变化即不提交 + rename 原子性"；与外部进程竞争时只保证 rename 原子性与提交前一刻的核验，不承诺拦截外部写者。
- **无法核验目标状态时中止（G82）**：目标出现访问拒绝、共享冲突、读取失败等"无法验证"情形（区别于"目标不存在"的合法空指纹）时，提交函数不被调用，本次尝试以明确存储错误终态结束（"无法验证目标文件状态，已中止覆盖提交，原文件未改动"——沿用既有"原文件未改动"承诺），原文件保留、临时文件清理。

### 2.3 状态与验收

`mgr.TaskState` 五态：`in-flight / canceled / failed（断连等）/ target-conflict / succeeded`。终态保证：临时文件零残留（`.sftpdl-*` 前缀）、目标文件要么保持原样要么完整替换（原子提交）、每次尝试恰一次终态事件。

## 3. 审计对账（internal/core/audit）

### 3.1 记录

```
// HTTP/SFTP 终态事件 → 记录（G80：服务产生的失败/取消终态自带 CorrID/Attempt，
// 现有映射函数直接可用，无需按终态类型区分）
rec, ok := audit.RecordForHTTP(ev, requestURL, started)
written, err := svc.RecordOnce(rec)                        // Module+RefID 幂等
// SFTP 同理：audit.RecordForSFTP(ev, target, started)
// 兼容保留：RecordForHTTPCorrelated / RecordForSFTPCorrelated（合成事件仍可用）
```

- `RefID` = 运行身份（RequestID / TransferID）；`CorrID` = 逻辑身份（冻结请求 ID / TaskID）；`Counts["attempt"]` = 链内序号。
- `core.Event` 新增 `CorrID` / `Attempt` 字段（omitempty）：HTTP 与 SFTP 服务产生的**全部终态**（含失败/取消/超时/断线）自带归属，UI 也可直接按 `ev.CorrID` 分组重试链。
- 每次尝试只记一条终态；重复终态被幂等去重。

### 3.2 查询（对账）

```
recs, total, err := store.Query(audit.Filter{CorrIDs: []string{logicalID}}, audit.QueryPage{Limit: 50})
detail, found, _ := store.Get(rec.ID)
```

- `Filter.CorrIDs` 取回重试链全部尝试；`NewestFirst` 控制排序。
- **注意**：`QueryPage.Limit <= 0` 时返回 nil 行集（仅 total 有意义）；要取行必须传 `Limit > 0`。
- 查询/详情在应用冷重启后一致（JSONL 落盘 + 重开扫描）；旧版本记录（无 corrId）永久保留、可按既有维度查询。

### 3.3 脱敏保证（已回归覆盖）

审计落盘不含：URL 查询参数（`?(query-omitted)` 标记）、Authorization/Cookie 等敏感头、错误文案中的秘密（httpsvc/ssh 已脱敏后写入）、凭据存储与信任存储的本地路径。UI 不得把未脱敏字段拼入 `Target` / `Message`。

## 4. 测试与验收命令

```
go test ./internal/core/apicfg/ ./internal/core/httpsvc/ ./internal/core/sshcfg/ ./internal/adapters/ssh/ ./internal/core/audit/ -count=1
```

关键用例：`httpsvc.TestRetry*`（重试/摘要/比较/压测/迟到响应）、`ssh.TestTask*`（真实回环：SHA256 一致、临时零残留、每次尝试恰一终态、目标冲突保旧、提交故障注入后重试成功）、`audit.Test*Reconciliation / TestAuditColdRestart* / TestAuditRedactionOnDisk / TestRecordOnceConcurrentDedup`。
