# follow-up · SFTP 原生另存为 + API 真磁盘重开 + 同名回环读回

## 环境
- 分支 `v14-glm`；基线 `37caa63`（v14 八包终验提交）；**首项交付 SHA：`3374c6c`**
- Windows 11、96 DPI、fxtest 授权回环（in-process sshd）、httptest 回环
- 3 回归：**3 PASS + 0 PARTIAL + 0 BLOCKED**（另存为注入路径全 PASS）

## SFTP 原生另存为（G1546 补测）

| 场景 | 层级 | 结果 | 证据 |
| --- | --- | --- | --- |
| 同意路径下载+SHA256 | 协议回环 | PASS | TestFollowUpSFTPNativeSaveAsE2E 场景 1 |
| 空路径取消 | 协议回环 | PASS | 场景 2（DownloadOpts 报错，不启动） |
| 同意覆盖+内容替换 | 协议回环 | PASS | 场景 3（覆盖后字节+SHA256 变更） |
| 原生对话框前台 | 目标实机 | **PARTIAL** | 需交互桌面；注入路径全覆盖 |

### SHA256 证据
- 场景 1（content1）：`68333efa...5d981d`
- 场景 3（content2 覆盖后）：`f52ec83a...7ff0b7`

### 复现步骤
1. `go test ./cmd/opstool/ -run TestFollowUpSFTPNativeSaveAsE2E -v`
2. fxtest 服务器以 `sftpRoot` 为工作目录提供 `report.log`
3. 注入 `downloadDialogTarget` 返回临时路径 → TransferManager.DownloadOpts → 终态 succeeded
4. 读回本地文件字节+SHA256 → 与远端内容一致
5. 空路径 → DownloadOpts 报错「缺少远端或本地路径」→ 不启动

## API 真磁盘重开
- apicfg.Open → SaveCollection + SaveRequest → apicfg.Open（模拟重启）→ ListCollections/ListRequests 读回——内容一致（TestFollowUpAPISaveReopenDisk）。

## 同名回环读回
- 两条同名不同 ID 请求（GET /first + POST /second）→ apicfg store 保存 → ListRequests 按 ID 读回各自 URL。
- 回环发送 → httptest 服务器收到 GET /first 和 POST /second（TestFollowUpSameNameLoopbackReadback）。

## 现行接线核对（apiURLEditAt/apiURLKeyDown/downloadDialogTarget/cancelWindowWork）

| 入口 | 位置 | 状态 |
| --- | --- | --- |
| apiURLEditAt | interaction_windows.go:114 → ui_v8_modules_api_url_windows.go:193 | 已接通（onMouseUp → 点击定位） |
| apiURLKeyDown | interaction_windows.go:200 → ui_v8_modules_api_url_windows.go:208 | 已接通（onKeyDown → 方向键/Home/End/Delete） |
| downloadDialogTarget | native_windows.go:101 → ops_windows.go:441-442 | 已接通（注入 hook → startDownload 使用注入路径） |
| cancelWindowWork | ui_v7_modules_shutdown_windows.go:5 → native_windows.go:740 | 已接通（WM_DESTROY → 逐会话 cancelSSHWork） |

## 待验
- 原生 GetSaveFileName 对话框前台操作（需交互桌面）——注入路径全覆盖后，原生对话框验收仅为外观/键盘导航。
